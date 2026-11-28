// Package rastreador coleta as posições da frota da STC para o banco: a
// leitura ao vivo (grid a cada intervalo), a carga incremental pelo cursor
// (relatório) e a re-varredura diária do dia anterior.
package rastreador

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"newlife-erp/internal/rastreador/stc"
)

// Fonte é a STC (implementada por *stc.Cliente).
type Fonte interface {
	Grid(ctx context.Context) ([]stc.Veiculo, []stc.Posicao, error)
	Relatorio(ctx context.Context, v stc.Veiculo, de, ate time.Time) ([]stc.Posicao, error)
}

// Armazem é o banco (implementado por armazemSQL, sobre o sqlc).
type Armazem interface {
	SalvarVeiculos(ctx context.Context, vs []stc.Veiculo) error
	Veiculos(ctx context.Context) ([]stc.Veiculo, error)
	InserirPosicoes(ctx context.Context, ps []stc.Posicao) (int, error)
	Cursor(ctx context.Context, veiculoID int) (time.Time, bool, error)
	AvancarCursor(ctx context.Context, veiculoID int, em time.Time) error
}

type Config struct {
	IntervaloLive   time.Duration
	IntervaloCarga  time.Duration
	DiasIniciais    int // primeira carga de cada veículo: hoje - N dias
	HoraRevarredura int // hora local em que o dia anterior é refeito
	Local           *time.Location
}

// ErrPausada: a coleta foi pausada pelo app (veja PausaNoBanco) e a
// requisição à STC não saiu.
var ErrPausada = errors.New("coleta da STC pausada")

// Margem da carga incremental: pede de novo os minutos antes do cursor para
// pegar pontos que chegaram atrasados.
const margemCursor = 10 * time.Minute

type Coletor struct {
	fonte   Fonte
	armazem Armazem
	cfg     Config
	log     *slog.Logger
	agora   func() time.Time

	ultimoLive  atomic.Int64 // unix nano do último ciclo bem-sucedido
	ultimaCarga atomic.Int64

	revarreduraMu sync.Mutex
	revarrido     string // dia local (2006-01-02) já re-varrido
}

func NovoColetor(fonte Fonte, armazem Armazem, cfg Config) *Coletor {
	return &Coletor{fonte: fonte, armazem: armazem, cfg: cfg, log: slog.Default().With("modulo", "rastreador"), agora: time.Now}
}

// Saude devolve o horário do último ciclo bem-sucedido de cada coleta (zero
// se ainda não houve).
func (c *Coletor) Saude() (live, carga time.Time) {
	return deUnixNano(c.ultimoLive.Load()), deUnixNano(c.ultimaCarga.Load())
}

func deUnixNano(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// Rodar coleta até o contexto acabar.
func (c *Coletor) Rodar(ctx context.Context) {
	c.log.Info("coletor do rastreador iniciado")
	// A primeira leitura ao vivo cadastra os veículos, que a carga precisa.
	c.rodarLive(ctx)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); c.repetir(ctx, c.cfg.IntervaloLive, c.rodarLive) }()
	go func() {
		defer wg.Done()
		c.rodarCarga(ctx)
		c.repetir(ctx, c.cfg.IntervaloCarga, c.rodarCarga)
	}()
	wg.Wait()
}

func (c *Coletor) repetir(ctx context.Context, cada time.Duration, fn func(context.Context)) {
	t := time.NewTicker(cada)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn(ctx)
		}
	}
}

func (c *Coletor) rodarLive(ctx context.Context) {
	if err := c.Live(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, ErrPausada) {
		c.log.Error("leitura ao vivo falhou", "erro", err)
	}
}

func (c *Coletor) rodarCarga(ctx context.Context) {
	if err := c.Incremental(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, ErrPausada) {
		c.log.Error("carga incremental falhou", "erro", err)
	}
	if err := c.Revarrer(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, ErrPausada) {
		c.log.Error("re-varredura falhou", "erro", err)
	}
}

// Live lê o grid, atualiza os veículos e grava a última posição de cada um.
func (c *Coletor) Live(ctx context.Context) error {
	veiculos, posicoes, err := c.fonte.Grid(ctx)
	if err != nil {
		return err
	}
	if err := c.armazem.SalvarVeiculos(ctx, veiculos); err != nil {
		return err
	}
	if _, err := c.armazem.InserirPosicoes(ctx, posicoes); err != nil {
		return err
	}
	c.ultimoLive.Store(c.agora().UnixNano())
	return nil
}

// Incremental pede, para cada veículo, o relatório do cursor (menos a margem)
// até agora e avança o cursor. Sem cursor, começa em hoje - DiasIniciais:
// é assim que a carga histórica acontece, retomando de onde parou.
func (c *Coletor) Incremental(ctx context.Context) error {
	veiculos, err := c.armazem.Veiculos(ctx)
	if err != nil {
		return err
	}
	agora := c.agora()
	var erros []error
	for _, v := range veiculos {
		de := agora.AddDate(0, 0, -c.cfg.DiasIniciais)
		cur, ok, err := c.armazem.Cursor(ctx, v.ID)
		if err != nil {
			return err
		}
		if ok {
			de = cur.Add(-margemCursor)
		}
		if _, err := c.buscar(ctx, v, de, agora, true); err != nil {
			erros = append(erros, fmt.Errorf("veículo %d: %w", v.ID, err))
			if errors.Is(err, stc.ErrLimiteRequisicoes) || errors.Is(err, ErrPausada) {
				break // o próximo ciclo continua de onde o cursor parou
			}
		}
	}
	if err := errors.Join(erros...); err != nil {
		return err
	}
	c.ultimaCarga.Store(agora.UnixNano())
	return nil
}

// Revarrer refaz o dia anterior inteiro, uma vez por dia a partir de
// HoraRevarredura: pega pontos que o rastreador descarregou com atraso maior
// que a margem do cursor (o nsu da STC não segue a ordem das datas).
func (c *Coletor) Revarrer(ctx context.Context) error {
	agora := c.agora().In(c.cfg.Local)
	if agora.Hour() < c.cfg.HoraRevarredura {
		return nil
	}
	hoje := inicioDoDia(agora)
	ontem := hoje.AddDate(0, 0, -1)
	chave := ontem.Format(time.DateOnly)

	c.revarreduraMu.Lock()
	defer c.revarreduraMu.Unlock()
	if c.revarrido == chave {
		return nil
	}
	veiculos, err := c.armazem.Veiculos(ctx)
	if err != nil {
		return err
	}
	total := 0
	for _, v := range veiculos {
		n, err := c.buscar(ctx, v, ontem, hoje, false)
		total += n
		if err != nil {
			return fmt.Errorf("veículo %d: %w", v.ID, err)
		}
	}
	c.revarrido = chave
	c.log.Info("re-varredura do dia anterior", "dia", chave, "novas", total)
	return nil
}

// buscar baixa [de, ate) em janelas de um dia local e grava. Com
// avancarCursor, o cursor anda até o fim de cada janela concluída.
func (c *Coletor) buscar(ctx context.Context, v stc.Veiculo, de, ate time.Time, avancarCursor bool) (int, error) {
	total := 0
	for _, j := range JanelasDiarias(de, ate, c.cfg.Local) {
		ps, err := c.fonte.Relatorio(ctx, v, j.De, j.Ate)
		if err != nil {
			return total, fmt.Errorf("%s: %w", j.De.In(c.cfg.Local).Format(time.DateOnly), err)
		}
		n, err := c.armazem.InserirPosicoes(ctx, ps)
		if err != nil {
			return total, err
		}
		total += n
		if avancarCursor {
			if err := c.armazem.AvancarCursor(ctx, v.ID, j.Ate); err != nil {
				return total, err
			}
		}
		if n > 0 {
			c.log.Info("posições gravadas", "veiculo", v.ID, "dia", j.De.In(c.cfg.Local).Format(time.DateOnly), "recebidas", len(ps), "novas", n)
		}
	}
	return total, nil
}

// Janela é um intervalo [De, Ate).
type Janela struct{ De, Ate time.Time }

// JanelasDiarias quebra [de, ate) nas meias-noites locais: o relatório da STC
// estoura o tempo com períodos longos.
func JanelasDiarias(de, ate time.Time, local *time.Location) []Janela {
	var out []Janela
	for de.Before(ate) {
		prox := inicioDoDia(de.In(local)).AddDate(0, 0, 1)
		if prox.After(ate) {
			prox = ate
		}
		out = append(out, Janela{De: de, Ate: prox})
		de = prox
	}
	return out
}

func inicioDoDia(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
