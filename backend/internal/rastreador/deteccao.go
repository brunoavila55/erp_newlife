package rastreador

import (
	"math"
	"time"
)

// Regras de quando um veículo está num POP. O raio de entrada é de cada POP
// (padrão 100 m: os POPs da cidade ficam a ~220 m um do outro, BARÃO e ANÃO,
// e um ponto nunca entra em dois). A saída é 1,5x o raio, para o GPS
// oscilando na borda não gerar várias chegadas e saídas.
const (
	FolgaSaidaPOP = 1.5
	// Tempo dentro do raio para virar visita: quem só passa na rua não conta.
	TempoMinimoPOP = 2 * time.Minute
)

type POP struct {
	ID       string
	Nome     string
	Lat, Lon float64
	RaioM    float64 // entrada, em metros
	Ativo    bool    // inativo não recebe visita nova; a aberta termina normalmente
}

// Ponto é uma posição com GPS válido de um veículo.
type Ponto struct {
	Em       time.Time
	Lat, Lon float64
}

// Visita é uma parada num POP. ID vazio: ainda não está no banco.
type Visita struct {
	ID           string
	PopID        string
	ChegouEm     time.Time
	UltimoDentro time.Time
	SaiuEm       *time.Time // nil enquanto o veículo está no POP
}

// Candidato é o POP em que o veículo entrou mas ainda não ficou TempoMinimoPOP.
type Candidato struct {
	PopID         string
	Desde, Ultimo time.Time
}

// EstadoDeteccao é o que fica guardado por veículo entre uma rodada e outra.
type EstadoDeteccao struct {
	Aberta    *Visita
	Candidato *Candidato
}

// Avancar lê os pontos (em ordem de horário) a partir do estado e devolve o
// novo estado e as visitas que terminaram. horizonte é até quando há dado do
// veículo: se o último ponto está dentro do raio e o rastreador não mandou
// nada depois (ignição desligada), o veículo continua lá.
func Avancar(estado EstadoDeteccao, pops []POP, pontos []Ponto, horizonte time.Time) (EstadoDeteccao, []Visita) {
	// cópias: o estado de quem chamou não muda
	if estado.Aberta != nil {
		v := *estado.Aberta
		estado.Aberta = &v
	}
	if estado.Candidato != nil {
		c := *estado.Candidato
		estado.Candidato = &c
	}
	porID := make(map[string]POP, len(pops))
	for _, p := range pops {
		porID[p.ID] = p
	}
	var encerradas []Visita
	for _, pt := range pontos {
		if v := estado.Aberta; v != nil {
			pop, ok := porID[v.PopID]
			if ok && pop.dentroNaSaida(pt) {
				v.UltimoDentro = pt.Em
				continue
			}
			// Saiu: o horário é o da última posição dentro do raio
			saiu := v.UltimoDentro
			v.SaiuEm = &saiu
			encerradas = append(encerradas, *v)
			estado.Aberta = nil
		}
		if c := estado.Candidato; c != nil {
			if pop, ok := porID[c.PopID]; ok && pop.dentroNaSaida(pt) {
				c.Ultimo = pt.Em
				estado = confirmar(estado, pt.Em)
				continue
			}
			estado.Candidato = nil
		}
		if pop, ok := maisProximo(pops, pt); ok {
			estado.Candidato = &Candidato{PopID: pop.ID, Desde: pt.Em, Ultimo: pt.Em}
		}
	}
	if estado.Candidato != nil {
		estado = confirmar(estado, horizonte)
	}
	return estado, encerradas
}

// confirmar vira visita o candidato que já está há TempoMinimoPOP no POP.
func confirmar(estado EstadoDeteccao, em time.Time) EstadoDeteccao {
	c := estado.Candidato
	if em.Sub(c.Desde) < TempoMinimoPOP {
		return estado
	}
	estado.Aberta = &Visita{PopID: c.PopID, ChegouEm: c.Desde, UltimoDentro: c.Ultimo}
	estado.Candidato = nil
	return estado
}

// dentroNaSaida: o ponto ainda está no POP para quem já entrou.
func (p POP) dentroNaSaida(pt Ponto) bool {
	return Distancia(pt.Lat, pt.Lon, p.Lat, p.Lon) <= p.RaioM*FolgaSaidaPOP
}

// maisProximo devolve o POP ativo mais perto do ponto dentro do raio de entrada.
func maisProximo(pops []POP, pt Ponto) (POP, bool) {
	var (
		melhor POP
		menor  = math.Inf(1)
	)
	for _, p := range pops {
		if !p.Ativo {
			continue
		}
		if d := Distancia(pt.Lat, pt.Lon, p.Lat, p.Lon); d <= p.RaioM && d < menor {
			melhor, menor = p, d
		}
	}
	return melhor, !math.IsInf(menor, 1)
}

// Distancia em metros entre dois pontos (haversine): nas distâncias de um POP
// o erro é de centímetros.
func Distancia(lat1, lon1, lat2, lon2 float64) float64 {
	const raioTerra = 6_371_000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * raioTerra * math.Asin(math.Sqrt(a))
}
