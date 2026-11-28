package rastreador

import (
	"math"
	"testing"
	"time"
)

// POPs reais, a 219 m um do outro
var (
	barao = POP{ID: "barao", Nome: "POP BARÃO", Lat: -30.3413166, Lon: -54.3161227, RaioM: 100, Ativo: true}
	anao  = POP{ID: "anao", Nome: "POP ANÃO", Lat: -30.3393727, Lon: -54.3164831, RaioM: 100, Ativo: true}
	pops  = []POP{barao, anao}
	t0    = time.Date(2026, 10, 7, 14, 0, 0, 0, time.UTC)
)

// perto devolve um ponto a d metros ao norte do POP.
func perto(p POP, d float64, min float64) Ponto {
	return Ponto{Em: t0.Add(time.Duration(min * float64(time.Minute))), Lat: p.Lat + d/111_195, Lon: p.Lon}
}

func longe(min float64) Ponto {
	return Ponto{Em: t0.Add(time.Duration(min * float64(time.Minute))), Lat: -30.30, Lon: -54.30}
}

func TestDistancia(t *testing.T) {
	if d := Distancia(barao.Lat, barao.Lon, anao.Lat, anao.Lon); math.Abs(d-219) > 2 {
		t.Fatalf("BARÃO-ANÃO: %.1f m, esperado ~219", d)
	}
}

func TestAvancar_PassagemNaoConta(t *testing.T) {
	// Passa em frente por 1 min e segue
	pts := []Ponto{perto(barao, 30, 0), perto(barao, 20, 0.5), perto(barao, 40, 1), longe(1.5)}
	e, fim := Avancar(EstadoDeteccao{}, pops, pts, t0.Add(10*time.Minute))
	if e.Aberta != nil || e.Candidato != nil || len(fim) != 0 {
		t.Fatalf("passagem virou visita: %+v %+v %v", e.Aberta, e.Candidato, fim)
	}
}

func TestAvancar_ChegadaESaida(t *testing.T) {
	pts := []Ponto{longe(0), perto(barao, 50, 1), perto(barao, 60, 2), perto(barao, 40, 3), perto(barao, 30, 10)}
	e, fim := Avancar(EstadoDeteccao{}, pops, pts, t0.Add(10*time.Minute))
	if len(fim) != 0 || e.Aberta == nil || e.Aberta.PopID != "barao" {
		t.Fatalf("esperava visita aberta no BARÃO: %+v %v", e, fim)
	}
	if !e.Aberta.ChegouEm.Equal(t0.Add(time.Minute)) || !e.Aberta.UltimoDentro.Equal(t0.Add(10*time.Minute)) {
		t.Fatalf("horários: %+v", e.Aberta)
	}

	// Oscila até 140 m (folga da saída) e depois vai embora
	e, fim = Avancar(e, pops, []Ponto{perto(barao, 140, 11), perto(barao, 30, 12), longe(13)}, t0.Add(13*time.Minute))
	if e.Aberta != nil || len(fim) != 1 {
		t.Fatalf("esperava uma visita encerrada: %+v %v", e, fim)
	}
	if fim[0].SaiuEm == nil || !fim[0].SaiuEm.Equal(t0.Add(12*time.Minute)) {
		t.Fatalf("saída deveria ser a última posição dentro: %+v", fim[0])
	}
}

func TestAvancar_SemSinalContinuaNoPOP(t *testing.T) {
	// Entra e desliga: o rastreador para de mandar, o horizonte anda
	pts := []Ponto{perto(barao, 20, 0), perto(barao, 25, 0.5)}
	e, _ := Avancar(EstadoDeteccao{}, pops, pts, t0.Add(time.Minute))
	if e.Aberta != nil || e.Candidato == nil {
		t.Fatalf("com 1 min ainda é candidato: %+v", e)
	}
	e, _ = Avancar(e, pops, nil, t0.Add(3*time.Minute))
	if e.Aberta == nil || !e.Aberta.ChegouEm.Equal(t0) {
		t.Fatalf("parado sem sinal por 3 min deveria virar visita: %+v", e)
	}
	// Uma hora sem posição não encerra
	e, fim := Avancar(e, pops, nil, t0.Add(time.Hour))
	if e.Aberta == nil || len(fim) != 0 {
		t.Fatalf("ficar sem posição não encerra a visita: %+v %v", e, fim)
	}
}

func TestAvancar_POPVizinho(t *testing.T) {
	// Sai do BARÃO direto para o ANÃO (219 m): uma visita em cada
	pts := []Ponto{perto(barao, 0, 0), perto(barao, 0, 3), perto(anao, 0, 4), perto(anao, 10, 7)}
	e, fim := Avancar(EstadoDeteccao{}, pops, pts, t0.Add(7*time.Minute))
	if len(fim) != 1 || fim[0].PopID != "barao" {
		t.Fatalf("esperava BARÃO encerrado: %v", fim)
	}
	if e.Aberta == nil || e.Aberta.PopID != "anao" || !e.Aberta.ChegouEm.Equal(t0.Add(4*time.Minute)) {
		t.Fatalf("esperava ANÃO aberto: %+v", e.Aberta)
	}
}

func TestAvancar_VisitaInteiraNumaRodada(t *testing.T) {
	// Depois de uma pausa a carga traz a visita toda de uma vez
	pts := []Ponto{perto(barao, 10, 0), perto(barao, 10, 5), longe(6)}
	e, fim := Avancar(EstadoDeteccao{}, pops, pts, t0.Add(6*time.Minute))
	if e.Aberta != nil || len(fim) != 1 || fim[0].ID != "" || !fim[0].ChegouEm.Equal(t0) {
		t.Fatalf("esperava visita nova já encerrada: %+v %v", e, fim)
	}
}

func TestAvancar_POPInativo(t *testing.T) {
	inativo := barao
	inativo.Ativo = false
	pts := []Ponto{perto(barao, 0, 0), perto(barao, 0, 5)}
	if e, _ := Avancar(EstadoDeteccao{}, []POP{inativo}, pts, t0.Add(5*time.Minute)); e.Aberta != nil || e.Candidato != nil {
		t.Fatalf("POP inativo não recebe visita: %+v", e)
	}
	// Visita aberta antes da desativação termina normalmente
	aberta := EstadoDeteccao{Aberta: &Visita{ID: "v1", PopID: "barao", ChegouEm: t0, UltimoDentro: t0}}
	e, fim := Avancar(aberta, []POP{inativo}, []Ponto{perto(barao, 0, 1), longe(2)}, t0.Add(2*time.Minute))
	if e.Aberta != nil || len(fim) != 1 || fim[0].ID != "v1" {
		t.Fatalf("visita aberta deveria encerrar: %+v %v", e, fim)
	}
	if aberta.Aberta.UltimoDentro != t0 {
		t.Fatal("Avancar mudou o estado de quem chamou")
	}
}

func TestAvancar_RaioDoPOP(t *testing.T) {
	// ANÃO com 20 m: parado a 50 m (o carro na rua ao lado) não conta
	pequeno := anao
	pequeno.RaioM = 20
	pts := []Ponto{perto(pequeno, 50, 0), perto(pequeno, 50, 5)}
	if e, _ := Avancar(EstadoDeteccao{}, []POP{pequeno}, pts, t0.Add(5*time.Minute)); e.Aberta != nil || e.Candidato != nil {
		t.Fatalf("a 50 m de um POP de 20 m não é visita: %+v", e)
	}
	// Dentro dos 20 m conta; a 40 m (mais que 1,5x) já saiu
	pts = []Ponto{perto(pequeno, 10, 0), perto(pequeno, 15, 3), perto(pequeno, 40, 4)}
	e, fim := Avancar(EstadoDeteccao{}, []POP{pequeno}, pts, t0.Add(4*time.Minute))
	if e.Aberta != nil || len(fim) != 1 || !fim[0].SaiuEm.Equal(t0.Add(3*time.Minute)) {
		t.Fatalf("esperava visita de 0 a 3 min: %+v %v", e, fim)
	}
}
