package rastreador

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"newlife-erp/internal/rastreador/stc"
)

var sp, _ = time.LoadLocation("America/Sao_Paulo")

type call struct {
	vehicle  int
	from, to time.Time
}

type fakeSource struct {
	mu    sync.Mutex
	calls []call
	err   error
}

func (f *fakeSource) Grid(context.Context) ([]stc.Veiculo, []stc.Posicao, error) {
	return []stc.Veiculo{{ID: 1}, {ID: 2}}, []stc.Posicao{{NSU: 99, VeiculoID: 1}}, nil
}

func (f *fakeSource) Relatorio(_ context.Context, v stc.Veiculo, from, to time.Time) ([]stc.Posicao, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{v.ID, from, to})
	if f.err != nil {
		return nil, f.err
	}
	return []stc.Posicao{{NSU: int64(len(f.calls)), VeiculoID: v.ID}}, nil
}

type fakeStore struct {
	vehicles  []stc.Veiculo
	cursors   map[int]time.Time
	positions map[int64]bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{cursors: map[int]time.Time{}, positions: map[int64]bool{}}
}

func (s *fakeStore) SalvarVeiculos(_ context.Context, vs []stc.Veiculo) error {
	s.vehicles = vs
	return nil
}
func (s *fakeStore) Veiculos(context.Context) ([]stc.Veiculo, error) { return s.vehicles, nil }
func (s *fakeStore) InserirPosicoes(_ context.Context, ps []stc.Posicao) (int, error) {
	n := 0
	for _, p := range ps {
		if !s.positions[p.NSU] {
			s.positions[p.NSU] = true
			n++
		}
	}
	return n, nil
}
func (s *fakeStore) Cursor(_ context.Context, id int) (time.Time, bool, error) {
	t, ok := s.cursors[id]
	return t, ok, nil
}
func (s *fakeStore) AvancarCursor(_ context.Context, id int, ts time.Time) error {
	if ts.After(s.cursors[id]) {
		s.cursors[id] = ts
	}
	return nil
}

func newTest(now time.Time) (*Coletor, *fakeSource, *fakeStore) {
	src, st := &fakeSource{}, newFakeStore()
	c := NovoColetor(src, st, Config{DiasIniciais: 7, HoraRevarredura: 3, Local: sp})
	c.agora = func() time.Time { return now }
	return c, src, st
}

func TestJanelasDiarias(t *testing.T) {
	from := time.Date(2026, 10, 4, 22, 0, 0, 0, sp)
	to := time.Date(2026, 10, 6, 9, 30, 0, 0, sp)
	got := JanelasDiarias(from.UTC(), to.UTC(), sp)
	want := []Janela{
		{from, time.Date(2026, 10, 5, 0, 0, 0, 0, sp)},
		{time.Date(2026, 10, 5, 0, 0, 0, 0, sp), time.Date(2026, 10, 6, 0, 0, 0, 0, sp)},
		{time.Date(2026, 10, 6, 0, 0, 0, 0, sp), to},
	}
	if len(got) != len(want) {
		t.Fatalf("janelas: %v", got)
	}
	for i := range want {
		if !got[i].De.Equal(want[i].De) || !got[i].Ate.Equal(want[i].Ate) {
			t.Errorf("janela %d: %v, esperava %v", i, got[i], want[i])
		}
	}
	if w := JanelasDiarias(to, to, sp); len(w) != 0 {
		t.Errorf("intervalo vazio deveria dar 0 janelas: %v", w)
	}
}

func TestIncrementalFirstStart(t *testing.T) {
	now := time.Date(2026, 10, 6, 9, 30, 0, 0, sp)
	c, src, st := newTest(now)
	if err := c.Live(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Incremental(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 7 dias atrás até agora: 8 janelas diárias por veículo.
	if len(src.calls) != 16 {
		t.Fatalf("esperava 16 chamadas, foram %d", len(src.calls))
	}
	if first := src.calls[0]; !first.from.Equal(now.AddDate(0, 0, -7)) {
		t.Errorf("primeiro start deveria começar em now-7d: %v", first.from)
	}
	for _, id := range []int{1, 2} {
		if !st.cursors[id].Equal(now) {
			t.Errorf("cursor do veículo %d = %v, esperava %v", id, st.cursors[id], now)
		}
	}
	if live, backfill := c.Saude(); live.IsZero() || backfill.IsZero() {
		t.Errorf("health não marcou sucesso")
	}
}

// Derrubar o app por 2h: o próximo ciclo pede do cursor (menos a margem) até agora.
func TestIncrementalAfterDowntime(t *testing.T) {
	now := time.Date(2026, 10, 6, 15, 0, 0, 0, sp)
	c, src, st := newTest(now)
	st.vehicles = []stc.Veiculo{{ID: 1}}
	st.cursors[1] = now.Add(-2 * time.Hour)
	if err := c.Incremental(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(src.calls) != 1 {
		t.Fatalf("chamadas: %+v", src.calls)
	}
	got := src.calls[0]
	if !got.from.Equal(now.Add(-2*time.Hour-margemCursor)) || !got.to.Equal(now) {
		t.Errorf("janela pedida %v → %v", got.from, got.to)
	}
}

func TestResweepOncePerDay(t *testing.T) {
	ctx := context.Background()

	early := time.Date(2026, 10, 6, 2, 59, 0, 0, sp)
	c, src, st := newTest(early)
	st.vehicles = []stc.Veiculo{{ID: 1}}
	if err := c.Revarrer(ctx); err != nil || len(src.calls) != 0 {
		t.Fatalf("não deveria re-varrer antes de RESWEEP_HOUR: %v %v", src.calls, err)
	}

	c.agora = func() time.Time { return early.Add(time.Minute) }
	for range 3 {
		if err := c.Revarrer(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(src.calls) != 1 {
		t.Fatalf("deveria re-varrer uma vez, foram %d", len(src.calls))
	}
	got := src.calls[0]
	if !got.from.Equal(time.Date(2026, 10, 5, 0, 0, 0, 0, sp)) || !got.to.Equal(time.Date(2026, 10, 6, 0, 0, 0, 0, sp)) {
		t.Errorf("re-varredura pediu %v → %v", got.from, got.to)
	}
	if _, ok := st.cursors[1]; ok {
		t.Errorf("re-varredura não deveria mexer no cursor")
	}
}

// Com 429, parar o ciclo em vez de martelar os próximos veículos.
func TestParaNoLimiteDeRequisicoes(t *testing.T) {
	c, src, st := newTest(time.Date(2026, 10, 6, 9, 0, 0, 0, sp))
	st.vehicles = []stc.Veiculo{{ID: 1}, {ID: 2}, {ID: 3}}
	src.err = fmt.Errorf("stc: %w", stc.ErrLimiteRequisicoes)
	if err := c.Incremental(context.Background()); !errors.Is(err, stc.ErrLimiteRequisicoes) || len(src.calls) != 1 {
		t.Errorf("incremental: err=%v chamadas=%d", err, len(src.calls))
	}
	if _, carga := c.Saude(); !carga.IsZero() {
		t.Errorf("ciclo com erro não pode contar como sucesso")
	}
}

// Pausada no meio do ciclo: para nos próximos veículos e não avança o cursor.
func TestParaNaPausa(t *testing.T) {
	c, src, st := newTest(time.Date(2026, 10, 6, 9, 0, 0, 0, sp))
	st.vehicles = []stc.Veiculo{{ID: 1}, {ID: 2}, {ID: 3}}
	src.err = fmt.Errorf("stc: %w", ErrPausada)
	if err := c.Incremental(context.Background()); !errors.Is(err, ErrPausada) || len(src.calls) != 1 {
		t.Errorf("incremental: err=%v chamadas=%d", err, len(src.calls))
	}
	if len(st.cursors) != 0 {
		t.Errorf("cursor andou durante a pausa: %v", st.cursors)
	}
}
