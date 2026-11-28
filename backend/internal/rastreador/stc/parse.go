package stc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// flexString aceita string, número, bool ou null: a STC manda o mesmo campo
// com tipos diferentes em endpoints diferentes (speed é número no grid e
// string no relatório).
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case bytes.Equal(b, []byte("null")):
		*f = ""
	case len(b) > 0 && b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
	default:
		*f = flexString(b) // número ou bool, como texto
	}
	return nil
}

func (f flexString) str() *string {
	s := strings.TrimSpace(string(f))
	if s == "" {
		return nil
	}
	return &s
}

func (f flexString) float() *float64 {
	s := strings.TrimSpace(string(f))
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func (f flexString) int16() *int16 {
	v := f.float()
	if v == nil || *v < math.MinInt16 || *v > math.MaxInt16 {
		return nil
	}
	n := int16(math.Round(*v))
	return &n
}

// flexInt aceita número ou string numérica.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	var s flexString
	if err := s.UnmarshalJSON(b); err != nil {
		return err
	}
	if s == "" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(string(s), 10, 64)
	if err != nil {
		return fmt.Errorf("inteiro inválido %q", string(s))
	}
	*f = flexInt(n)
	return nil
}

// reportItem é um item de data.data[] do report/get (tabela do §4.3).
type reportItem struct {
	NSU            flexInt    `json:"nsu"`
	VehicleID      flexInt    `json:"vehicleId"`
	Date           string     `json:"date"`
	Latitude       flexString `json:"latitude"`
	Longitude      flexString `json:"longitude"`
	Speed          flexString `json:"speed"`
	Ignition       flexString `json:"ignition"`
	Direction      flexString `json:"direction"`
	Odometer       flexString `json:"odometer"`
	Hourmeter      flexString `json:"hourmeter"`
	Voltage        flexString `json:"voltage"`
	Battery        flexString `json:"battery"`
	GPSFix         flexString `json:"gpsFix"`
	OriginPosition flexString `json:"originPosition"`
	Address        flexString `json:"address"`
	DriverName     flexString `json:"driverName"`
}

// parseReportItem converte um item do relatório. Devolve nil (sem erro) para
// pontos sem coordenada válida, que são descartados.
func parseReportItem(raw json.RawMessage, loc *time.Location) (*Posicao, error) {
	var it reportItem
	if err := json.Unmarshal(raw, &it); err != nil {
		return nil, err
	}
	if it.NSU == 0 {
		return nil, fmt.Errorf("posição sem nsu: %s", truncate(raw))
	}
	lat, lon, ok := coords(it.Latitude, it.Longitude)
	if !ok {
		return nil, nil
	}
	ts, err := parseLocal(it.Date, loc)
	if err != nil {
		return nil, fmt.Errorf("nsu %d: %w", it.NSU, err)
	}
	return &Posicao{
		NSU:           int64(it.NSU),
		VeiculoID:     int(it.VehicleID),
		Em:            ts,
		Lat:           lat,
		Lon:           lon,
		VelocidadeKmh: it.Speed.int16(),
		Direcao:       it.Direction.int16(),
		Ignicao:       onOff(it.Ignition),
		HodometroKm:   it.Odometer.float(),
		Tensao:        it.Voltage.float(),
		Bateria:       it.Battery.str(),
		Horimetro:     it.Hourmeter.str(),
		GPSValido:     onOff(it.GPSFix),
		Fonte:         it.OriginPosition.str(),
		Endereco:      it.Address.str(),
		Motorista:     driver(it.DriverName),
		Origem:        OrigemRelatorio,
		Bruto:         raw,
	}, nil
}

// gridItem é um item do loadGridTracker: dados do veículo + última posição.
// Atenção: id é o índice da linha no grid, NÃO o id do veículo.
type gridItem struct {
	VehicleID      flexInt    `json:"vehicleId"`
	DeviceID       flexString `json:"deviceId"`
	LicensePlate   flexString `json:"licensePlate"`
	Label          flexString `json:"label"`
	Model          flexString `json:"model"`
	NSU            flexInt    `json:"nsu"`
	Date           string     `json:"date"`
	Latitude       flexString `json:"latitude"`
	Longitude      flexString `json:"longitude"`
	Speed          flexString `json:"speed"`
	Ign            flexString `json:"ign"`
	Direction      flexString `json:"direction"`
	Odometer       flexString `json:"odometer"`
	Hourmeter      flexString `json:"hourmeter"`
	Battery        flexString `json:"battery"`
	GPSFix         flexString `json:"gpsFix"`
	OriginPosition flexString `json:"originPosition"`
	Address        flexString `json:"address"`
	VehicleDriver  flexString `json:"vehicleDriver"`
}

func parseGridItem(raw json.RawMessage, loc *time.Location) (Veiculo, *Posicao, error) {
	var it gridItem
	if err := json.Unmarshal(raw, &it); err != nil {
		return Veiculo{}, nil, err
	}
	if it.VehicleID == 0 {
		return Veiculo{}, nil, fmt.Errorf("item do grid sem vehicleId: %s", truncate(raw))
	}
	v := Veiculo{
		ID:          int(it.VehicleID),
		Dispositivo: string(it.DeviceID),
		Placa:       string(it.LicensePlate),
		Rotulo:      string(it.Label),
		Modelo:      string(it.Model),
		Bruto:       raw,
	}
	lat, lon, ok := coords(it.Latitude, it.Longitude)
	if it.NSU == 0 || !ok {
		return v, nil, nil
	}
	ts, err := parseLocal(it.Date, loc)
	if err != nil {
		return v, nil, fmt.Errorf("veículo %d: %w", v.ID, err)
	}
	return v, &Posicao{
		NSU:           int64(it.NSU),
		VeiculoID:     v.ID,
		Em:            ts,
		Lat:           lat,
		Lon:           lon,
		VelocidadeKmh: it.Speed.int16(),
		Direcao:       it.Direction.int16(),
		Ignicao:       onOff(it.Ign),
		HodometroKm:   it.Odometer.float(),
		Bateria:       it.Battery.str(),
		Horimetro:     it.Hourmeter.str(),
		GPSValido:     onOff(it.GPSFix),
		Fonte:         it.OriginPosition.str(),
		Endereco:      it.Address.str(),
		Motorista:     driver(it.VehicleDriver),
		Origem:        OrigemGrid,
		Bruto:         raw,
	}, nil
}

// parseLocal lê "2026-10-06 08:24:16" no fuso local da STC e devolve em UTC.
func parseLocal(s string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation(dateLayout, strings.TrimSpace(s), loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("data inválida %q", s)
	}
	return t.UTC(), nil
}

// coords descarta coordenadas vazias, zeradas ou fora do globo.
func coords(latS, lonS flexString) (lat, lon float64, ok bool) {
	la, lo := latS.float(), lonS.float()
	if la == nil || lo == nil || *la == 0 || *lo == 0 {
		return 0, 0, false
	}
	if math.Abs(*la) > 90 || math.Abs(*lo) > 180 {
		return 0, 0, false
	}
	return *la, *lo, true
}

// onOff entende "ON"/"OFF", "1"/"0" e true/false.
func onOff(f flexString) *bool {
	var v bool
	switch strings.ToUpper(strings.TrimSpace(string(f))) {
	case "ON", "1", "TRUE":
		v = true
	case "OFF", "0", "FALSE":
		v = false
	default:
		return nil
	}
	return &v
}

// driver trata "" e "None" como sem motorista.
func driver(f flexString) *string {
	s := f.str()
	if s == nil || strings.EqualFold(*s, "none") {
		return nil
	}
	return s
}

func truncate(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "…"
	}
	return string(b)
}
