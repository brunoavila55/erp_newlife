package stc

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const dateLayout = "2006-01-02 15:04:05"

// page é a paginação padrão da STC (estilo Laravel).
type page struct {
	Total       int               `json:"total"`
	PerPage     flexInt           `json:"per_page"`
	CurrentPage flexInt           `json:"current_page"`
	LastPage    int               `json:"last_page"`
	Data        []json.RawMessage `json:"data"`
}

func (c *Cliente) baseBody(s *session) map[string]any {
	return map[string]any{
		"userId":    s.userID,
		"key":       c.cfg.ClientSlug,
		"locale":    "pt",
		"variables": s.variables,
	}
}

// Grid devolve os veículos da frota e a última posição de cada
// um (veículos sem posição válida não geram Position).
func (c *Cliente) Grid(ctx context.Context) ([]Veiculo, []Posicao, error) {
	items, err := c.gridRaw(ctx)
	if err != nil {
		return nil, nil, err
	}
	var (
		vehicles  []Veiculo
		positions []Posicao
	)
	for _, raw := range items {
		v, p, err := parseGridItem(raw, c.cfg.Location)
		if err != nil {
			return nil, nil, fmt.Errorf("grid: %w", err)
		}
		vehicles = append(vehicles, v)
		if p != nil {
			positions = append(positions, *p)
		}
	}
	return vehicles, positions, nil
}

func (c *Cliente) gridRaw(ctx context.Context) ([]json.RawMessage, error) {
	var all []json.RawMessage
	for n := 1; ; n++ {
		env, _, err := c.call(ctx, "grid/loadGridTracker", func(s *session) map[string]any {
			b := c.baseBody(s)
			b["page"] = n
			b["perPage"] = 100
			b["search"] = nil
			b["sort"] = map[string]any{}
			return b
		})
		if err != nil {
			return nil, err
		}
		var p page
		if err := json.Unmarshal(env.Data, &p); err != nil {
			return nil, fmt.Errorf("grid: paginação inesperada: %w", err)
		}
		all = append(all, p.Data...)
		if n >= p.LastPage || len(p.Data) == 0 {
			return all, nil
		}
	}
}

// Relatorio devolve todas as posições de um veículo em [from, to),
// paginando o relatório. Use janelas de no máximo 1 dia: períodos longos
// estouram o tempo da STC.
func (c *Cliente) Relatorio(ctx context.Context, v Veiculo, from, to time.Time) ([]Posicao, error) {
	var out []Posicao
	err := c.reportPages(ctx, v, from, to, func(items []json.RawMessage) error {
		for _, raw := range items {
			p, err := parseReportItem(raw, c.cfg.Location)
			if err != nil {
				return fmt.Errorf("report/get veículo %d: %w", v.ID, err)
			}
			if p != nil {
				out = append(out, *p)
			}
		}
		return nil
	})
	return out, err
}

func (c *Cliente) reportPages(ctx context.Context, v Veiculo, from, to time.Time, fn func([]json.RawMessage) error) error {
	device, err := reportDevice(v)
	if err != nil {
		return err
	}
	for n := 1; ; n++ {
		env, _, err := c.call(ctx, "report/get", func(s *session) map[string]any {
			return c.reportBody(s, device, from, to, n)
		})
		if err != nil {
			return err
		}
		var p page
		// Sem posições no período a STC às vezes manda data: [].
		if len(env.Data) > 0 && env.Data[0] == '{' {
			if err := json.Unmarshal(env.Data, &p); err != nil {
				return fmt.Errorf("report/get: paginação inesperada: %w", err)
			}
		}
		if err := fn(p.Data); err != nil {
			return err
		}
		if n >= p.LastPage || len(p.Data) == 0 {
			return nil
		}
	}
}

// reportDevice monta o objeto de devices[]: o objeto completo do grid com id
// trocado pelo vehicleId. Mandar só {id} dá "Undefined index: deviceId".
func reportDevice(v Veiculo) (map[string]any, error) {
	var device map[string]any
	if err := json.Unmarshal(v.Bruto, &device); err != nil || device == nil {
		return nil, fmt.Errorf("veículo %d sem objeto do grid (stc_raw): %v", v.ID, err)
	}
	device["id"] = v.ID
	return device, nil
}

func (c *Cliente) reportBody(s *session, device map[string]any, from, to time.Time, pageN int) map[string]any {
	// A STC trata o fim do range como inclusivo, com resolução de segundos.
	start := from.In(c.cfg.Location)
	end := to.Add(-time.Second).In(c.cfg.Location)
	b := c.baseBody(s)
	b["perPage"] = 5000
	b["page"] = pageN
	b["type"] = "position"
	b["reportType"] = "page"
	b["report"] = map[string]any{"id": "position", "value": "position", "label": "Posições", "hasMap": true, "multiSelect": true}
	b["interval"] = map[string]any{"id": "0", "value": "0", "label": "Todas Posições"}
	b["period"] = map[string]any{
		"period": map[string]any{"id": "choose", "value": "choose", "label": "Escolher"},
		"range": map[string]any{
			"startDate": start.Format(dateLayout), "startTime": start.Format("15:04:05"),
			"endDate": end.Format(dateLayout), "endTime": end.Format("15:04:05"),
		},
	}
	b["technology"] = map[string]any{"id": "0", "value": "0", "label": "Todos", "show": true}
	b["devices"] = []any{device}
	b["userCollumns"] = []string{"date", "driverName", "label", "ignition", "speed", "in1", "in2", "in3", "ibutton", "odometer", "hourmeter", "voltage", "battery", "mode", "locked", "alert", "rpm", "latitude", "longitude", "originPosition", "address", "realTime"}
	b["motorists"] = []any{}
	b["events"] = []any{}
	b["filter"] = map[string]any{}
	b["inputValues"] = []any{}
	b["groupBy"] = "AllPeriod"
	return b
}
