// Package erp define o ponto de integração com o ERP (MK Solutions).
//
// Fluxo: ao aprovar um orçamento, o sistema grava um evento em erp_outbox.
// O Worker consome a fila apenas quando o provider está habilitado, então dá
// para ligar a integração depois sem perder nada do que foi vendido antes.
package erp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotImplemented = errors.New("operação ainda não mapeada para o MK")

// QuotePayload é o que vai para o ERP quando um orçamento é aprovado.
type QuotePayload struct {
	QuoteID       int64             `json:"quote_id"`
	Code          string            `json:"code"`
	SellerName    string            `json:"seller_name"`
	SaleType      string            `json:"sale_type"`
	SaleTypeMK    string            `json:"sale_type_mk_code"`
	CustomerType  string            `json:"customer_type"`
	CustomerName  string            `json:"customer_name"`
	CustomerDoc   string            `json:"customer_doc"`
	CustomerData  map[string]string `json:"customer_data"`
	Items         []PayloadItem     `json:"items"`
	Lines         []string          `json:"lines"`
	TotalMonthly  int64             `json:"total_monthly_cents"`
	TotalOnce     int64             `json:"total_once_cents"`
	DueDay        int               `json:"due_day"`
	ActivationDay string            `json:"activation_date"`
}

type PayloadItem struct {
	Name    string `json:"name"`
	Detail  string `json:"detail"`
	MKCode  string `json:"mk_code"`
	Qty     int    `json:"qty"`
	Monthly int64  `json:"monthly_cents"`
	Once    int64  `json:"once_cents"`
}

type Status struct {
	Provider   string `json:"provider"`
	Enabled    bool   `json:"enabled"`
	Configured bool   `json:"configured"`
}

type Provider interface {
	Name() string
	Status() Status
	// Check testa a conexão/credenciais com o ERP.
	Check(ctx context.Context) error
	// PushApprovedQuote cadastra cliente/contrato no ERP e devolve uma
	// referência externa (ex.: código do cliente ou contrato).
	PushApprovedQuote(ctx context.Context, payload QuotePayload) (string, error)
}

// Noop é usado quando não há ERP configurado: nada sai do sistema.
type Noop struct{}

func (Noop) Name() string   { return "mk" }
func (Noop) Status() Status { return Status{Provider: "mk"} }
func (Noop) Check(context.Context) error {
	return errors.New("integração com o MK desabilitada (MK_ENABLED=false)")
}
func (Noop) PushApprovedQuote(context.Context, QuotePayload) (string, error) {
	return "", errors.New("integração desabilitada")
}

// Worker processa a fila erp_outbox periodicamente.
type Worker struct {
	DB       *pgxpool.Pool
	Provider Provider
	Interval time.Duration
}

const maxAttempts = 5

func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if w.Provider.Status().Enabled {
				w.processBatch(ctx)
			}
		}
	}
}

func (w Worker) processBatch(ctx context.Context) {
	for i := 0; i < 20; i++ {
		done, err := w.processOne(ctx)
		if err != nil {
			slog.Error("erp worker", "erro", err)
			return
		}
		if !done {
			return
		}
	}
}

// processOne trata um evento; devolve false quando a fila está vazia.
func (w Worker) processOne(ctx context.Context) (bool, error) {
	tx, err := w.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var id int64
	var raw []byte
	err = tx.QueryRow(ctx, `select id, payload from erp_outbox
		where status in ('pendente','erro') and attempts < $1
		order by id limit 1 for update skip locked`, maxAttempts).Scan(&id, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var payload QuotePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false, err
	}

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	ref, pushErr := w.Provider.PushApprovedQuote(callCtx, payload)
	cancel()

	if pushErr != nil {
		_, err = tx.Exec(ctx, `update erp_outbox set status='erro', attempts=attempts+1, last_error=$2, processed_at=now() where id=$1`, id, pushErr.Error())
	} else {
		_, err = tx.Exec(ctx, `update erp_outbox set status='enviado', attempts=attempts+1, last_error='', external_ref=$2, processed_at=now() where id=$1`, id, ref)
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
