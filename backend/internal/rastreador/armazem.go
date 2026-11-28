package rastreador

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/rastreador/stc"
)

// Cores das trilhas, atribuídas na criação do veículo (id % 8): tons médios,
// legíveis sobre o mapa, com matizes vizinhos distantes.
var cores = []string{"#5c677d", "#1d5bbf", "#2b8a3e", "#a16207", "#d9480f", "#7048e8", "#c2255c", "#0b7285"}

type armazemSQL struct{ db *pgxpool.Pool }

// NovoArmazem grava a coleta no banco do ERP.
func NovoArmazem(db *pgxpool.Pool) Armazem { return &armazemSQL{db: db} }

func nul(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (a *armazemSQL) SalvarVeiculos(ctx context.Context, vs []stc.Veiculo) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, v := range vs {
		if _, err := tx.Exec(ctx, `insert into tracker_vehicles (id, device, plate, label, model, color, stc_raw) values ($1,$2,$3,$4,$5,$6,$7)
			on conflict (id) do update set device=excluded.device, plate=excluded.plate, label=excluded.label, model=excluded.model,
			stc_raw=excluded.stc_raw, updated_at=now()`,
			v.ID, nul(v.Dispositivo), nul(v.Placa), nul(v.Rotulo), nul(v.Modelo), cores[v.ID%len(cores)], v.Bruto); err != nil {
			return fmt.Errorf("veículo %d: %w", v.ID, err)
		}
	}
	return tx.Commit(ctx)
}

func (a *armazemSQL) Veiculos(ctx context.Context) ([]stc.Veiculo, error) {
	rows, err := a.db.Query(ctx, `select id, coalesce(device,''), coalesce(plate,''), coalesce(label,''), coalesce(model,''), stc_raw from tracker_vehicles order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stc.Veiculo
	for rows.Next() {
		var v stc.Veiculo
		if err := rows.Scan(&v.ID, &v.Dispositivo, &v.Placa, &v.Rotulo, &v.Modelo, &v.Bruto); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// InserirPosicoes grava num batch e devolve quantas entraram: novas, ou a
// versão do relatório (mais completa) substituindo a lida ao vivo.
func (a *armazemSQL) InserirPosicoes(ctx context.Context, ps []stc.Posicao) (int, error) {
	if len(ps) == 0 {
		return 0, nil
	}
	b := &pgx.Batch{}
	for _, p := range ps {
		b.Queue(`insert into tracker_positions (nsu, vehicle_id, recorded_at, lat, lon, speed_kmh, heading, ignition, odometer_km, voltage, battery,
			hourmeter, gps_valid, source, address, driver, origin, raw) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
			on conflict (nsu) do update set recorded_at=excluded.recorded_at, lat=excluded.lat, lon=excluded.lon, speed_kmh=excluded.speed_kmh,
			heading=excluded.heading, ignition=excluded.ignition, odometer_km=excluded.odometer_km, voltage=excluded.voltage, battery=excluded.battery,
			hourmeter=excluded.hourmeter, gps_valid=excluded.gps_valid, source=excluded.source, address=excluded.address, driver=excluded.driver,
			origin=excluded.origin, raw=excluded.raw
			where tracker_positions.origin = 'grid' and excluded.origin = 'relatorio'
			returning nsu`,
			p.NSU, p.VeiculoID, p.Em.UTC(), p.Lat, p.Lon, p.VelocidadeKmh, p.Direcao, p.Ignicao, p.HodometroKm, p.Tensao, p.Bateria,
			p.Horimetro, p.GPSValido, p.Fonte, p.Endereco, p.Motorista, string(p.Origem), p.Bruto)
	}
	br := a.db.SendBatch(ctx, b)
	defer br.Close()
	n := 0
	var errOut error
	for range ps {
		var nsu int64
		err := br.QueryRow().Scan(&nsu)
		switch {
		case err == nil:
			n++
		case errors.Is(err, pgx.ErrNoRows):
		case errOut == nil:
			errOut = err
		}
	}
	return n, errOut
}

func (a *armazemSQL) Cursor(ctx context.Context, veiculoID int) (time.Time, bool, error) {
	var t time.Time
	err := a.db.QueryRow(ctx, `select last_at from tracker_cursor where vehicle_id=$1`, veiculoID).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return t, err == nil, err
}

func (a *armazemSQL) AvancarCursor(ctx context.Context, veiculoID int, em time.Time) error {
	_, err := a.db.Exec(ctx, `insert into tracker_cursor (vehicle_id, last_at) values ($1,$2)
		on conflict (vehicle_id) do update set last_at = greatest(tracker_cursor.last_at, excluded.last_at)`, veiculoID, em.UTC())
	return err
}

// PausaNoBanco é o stc.Config.Antes da coleta: devolve ErrPausada enquanto um
// admin deixar a coleta pausada.
func PausaNoBanco(db *pgxpool.Pool) func(context.Context) error {
	return func(ctx context.Context) error {
		var paused bool
		if err := db.QueryRow(ctx, `select paused from tracker_collect`).Scan(&paused); err != nil {
			return fmt.Errorf("ler a pausa da coleta: %w", err)
		}
		if paused {
			return ErrPausada
		}
		return nil
	}
}
