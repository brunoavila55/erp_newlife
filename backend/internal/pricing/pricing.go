// Package pricing calcula o orçamento a partir do catálogo configurado pelo
// admin e das escolhas do vendedor. É puro (sem banco), para que a prévia ao
// vivo e o orçamento salvo usem exatamente a mesma regra.
//
// Valores monetários são sempre centavos (int64) e percentuais são pontos-base
// (1% = 100), para não haver erro de arredondamento com float.
package pricing

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	KindLine     = "line"
	KindQuantity = "quantity"
	KindSingle   = "single"
	KindMulti    = "multi"
	KindBoolean  = "boolean"
)

type Price struct {
	PFMonthly int64 `json:"pf_monthly"`
	PJMonthly int64 `json:"pj_monthly"`
	PFOnce    int64 `json:"pf_once"`
	PJOnce    int64 `json:"pj_once"`
}

// For devolve (mensal, único) para o tipo de cliente.
func (p Price) For(customerType string) (int64, int64) {
	if customerType == "pj" {
		return p.PJMonthly, p.PJOnce
	}
	return p.PFMonthly, p.PFOnce
}

// Cost é o custo interno de uma unidade para a empresa (igual para PF e PJ).
// Só gerente e admin enxergam; nunca vai para o PDF do cliente.
type Cost struct {
	Monthly int64 `json:"monthly"`
	Once    int64 `json:"once"`
}

type Option struct {
	ID    int64
	Name  string
	Price Price
	Cost  Cost
}

type Product struct {
	ID           int64
	Name         string
	Kind         string
	CustomerType string // ambos | pf | pj
	Required     bool
	MinQty       int
	MaxQty       int // 0 = sem limite
	IncludedQty  int // quantidade inclusa sem custo (franquia)
	Price        Price
	Cost         Cost
	Options      []Option
}

type Charge struct {
	ID           int64
	Name         string
	Kind         string // percent | fixed
	Base         string // monthly | once
	Value        int64  // pontos-base se percent, centavos se fixed
	CustomerType string
}

type SaleType struct {
	ID                   int64
	Name                 string
	FidelityMonths       *int
	FidelityPenaltyCents *int64
	FidelityNotes        string
}

type Catalog struct {
	SaleType SaleType
	Products []Product
	Charges  []Charge
}

type Selection struct {
	ProductID int64   `json:"product_id"`
	Qty       int     `json:"qty"`
	OptionIDs []int64 `json:"option_ids"`
	LineIDs   []int64 `json:"line_ids"`
	Checked   bool    `json:"checked"`
}

type Input struct {
	CustomerType   string
	Selections     []Selection
	DiscountBP     int
	ActivationDate time.Time // zero = não informada
	DueDay         int
	Prorata        bool
	LineLabels     map[int64]string
}

type Item struct {
	ProductID   int64  `json:"product_id"`
	OptionID    int64  `json:"option_id,omitempty"`
	Name        string `json:"name"`
	Detail      string `json:"detail,omitempty"`
	Qty         int    `json:"qty"`
	BillableQty int    `json:"billable_qty"`
	UnitMonthly int64  `json:"unit_monthly"`
	UnitOnce    int64  `json:"unit_once"`
	Monthly     int64  `json:"monthly"`
	Once        int64  `json:"once"`
	CostMonthly int64  `json:"cost_monthly,omitempty"`
	CostOnce    int64  `json:"cost_once,omitempty"`
}

// CostSummary compara o custo com a receita, como na planilha de orçamento:
// receita mensal é a mensalidade com desconto e antes dos encargos.
type CostSummary struct {
	Monthly        int64 `json:"monthly"`
	Once           int64 `json:"once"`
	RevenueMonthly int64 `json:"revenue_monthly"`
	RevenueOnce    int64 `json:"revenue_once"`
	MarginMonthly  int64 `json:"margin_monthly"`
	MarginBP       int   `json:"margin_bp"` // margem sobre a receita mensal; 0 sem receita
}

type ChargeLine struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Base   string `json:"base"`
	Value  int64  `json:"value"`
	Amount int64  `json:"amount"`
}

type Prorata struct {
	Days         int    `json:"days"`
	FirstDueDate string `json:"first_due_date"`
	Amount       int64  `json:"amount"`
}

type Fidelity struct {
	Months       int    `json:"months"`
	PenaltyCents *int64 `json:"penalty_cents,omitempty"`
	Notes        string `json:"notes,omitempty"`
}

type Issue struct {
	ProductID int64  `json:"product_id,omitempty"`
	Message   string `json:"message"`
}

type Result struct {
	CustomerType    string       `json:"customer_type"`
	Items           []Item       `json:"items"`
	SubtotalMonthly int64        `json:"subtotal_monthly"`
	SubtotalOnce    int64        `json:"subtotal_once"`
	DiscountBP      int          `json:"discount_bp"`
	DiscountCents   int64        `json:"discount_cents"`
	Charges         []ChargeLine `json:"charges"`
	TotalMonthly    int64        `json:"total_monthly"`
	TotalOnce       int64        `json:"total_once"`
	Prorata         *Prorata     `json:"prorata,omitempty"`
	FirstInvoice    int64        `json:"first_invoice"`
	Fidelity        *Fidelity    `json:"fidelity,omitempty"`
	Issues          []Issue      `json:"issues"`
	LineIDs         []int64      `json:"line_ids"`
	Cost            *CostSummary `json:"cost,omitempty"`
}

// WithoutCost devolve uma cópia sem os custos, para quem não é gerente.
func (r Result) WithoutCost() Result {
	r.Cost = nil
	items := make([]Item, len(r.Items))
	for i, it := range r.Items {
		it.CostMonthly, it.CostOnce = 0, 0
		items[i] = it
	}
	r.Items = items
	return r
}

// Visible indica se o produto aparece para o tipo de cliente.
func (p Product) Visible(customerType string) bool {
	return p.CustomerType == "" || p.CustomerType == "ambos" || p.CustomerType == customerType
}

func chargeApplies(c Charge, customerType string) bool {
	return c.CustomerType == "" || c.CustomerType == "ambos" || c.CustomerType == customerType
}

// percentOf aplica pontos-base com arredondamento meio-para-cima.
func percentOf(amount int64, bp int64) int64 {
	if amount <= 0 || bp <= 0 {
		return 0
	}
	return (amount*bp + 5000) / 10000
}

func Calculate(catalog Catalog, in Input) Result {
	res := Result{
		CustomerType: in.CustomerType,
		Items:        []Item{},
		Charges:      []ChargeLine{},
		Issues:       []Issue{},
		LineIDs:      []int64{},
	}
	if in.CustomerType != "pf" && in.CustomerType != "pj" {
		res.Issues = append(res.Issues, Issue{Message: "Informe se o cliente é PF ou PJ."})
		return res
	}

	selections := map[int64]Selection{}
	for _, s := range in.Selections {
		selections[s.ProductID] = s
	}
	seenLines := map[int64]bool{}

	for _, p := range catalog.Products {
		if !p.Visible(in.CustomerType) {
			continue
		}
		sel, chosen := selections[p.ID]
		unitM, unitO := p.Price.For(in.CustomerType)

		switch p.Kind {
		case KindLine, KindQuantity:
			qty := sel.Qty
			var labels []string
			if p.Kind == KindLine {
				qty = 0
				for _, id := range sel.LineIDs {
					if seenLines[id] {
						res.Issues = append(res.Issues, Issue{ProductID: p.ID, Message: "A mesma linha foi escolhida duas vezes."})
						continue
					}
					seenLines[id] = true
					qty++
					res.LineIDs = append(res.LineIDs, id)
					if label, ok := in.LineLabels[id]; ok {
						labels = append(labels, label)
					} else {
						labels = append(labels, fmt.Sprintf("#%d", id))
					}
				}
			}
			if qty < 0 {
				qty = 0
			}
			minQty := p.MinQty
			if p.Required && minQty < 1 {
				minQty = 1
			}
			if qty < minQty {
				res.Issues = append(res.Issues, Issue{ProductID: p.ID, Message: fmt.Sprintf("%s: mínimo de %d.", p.Name, minQty)})
			}
			if p.MaxQty > 0 && qty > p.MaxQty {
				res.Issues = append(res.Issues, Issue{ProductID: p.ID, Message: fmt.Sprintf("%s: máximo de %d.", p.Name, p.MaxQty)})
			}
			if qty == 0 {
				continue
			}
			billable := qty - p.IncludedQty
			if billable < 0 {
				billable = 0
			}
			detail := strings.Join(labels, ", ")
			if p.IncludedQty > 0 {
				inc := fmt.Sprintf("%d incluso(s)", min(p.IncludedQty, qty))
				if detail != "" {
					detail += " · "
				}
				detail += inc
			}
			res.Items = append(res.Items, Item{
				ProductID: p.ID, Name: p.Name, Detail: detail,
				Qty: qty, BillableQty: billable,
				UnitMonthly: unitM, UnitOnce: unitO,
				Monthly: unitM * int64(billable), Once: unitO * int64(billable),
				// O custo vale para todas as unidades, inclusive as inclusas.
				CostMonthly: p.Cost.Monthly * int64(qty), CostOnce: p.Cost.Once * int64(qty),
			})

		case KindBoolean:
			if !chosen || !sel.Checked {
				continue
			}
			res.Items = append(res.Items, Item{
				ProductID: p.ID, Name: p.Name, Qty: 1, BillableQty: 1,
				UnitMonthly: unitM, UnitOnce: unitO, Monthly: unitM, Once: unitO,
				CostMonthly: p.Cost.Monthly, CostOnce: p.Cost.Once,
			})

		case KindSingle, KindMulti:
			picked := map[int64]bool{}
			for _, id := range sel.OptionIDs {
				picked[id] = true
			}
			count := 0
			for _, opt := range p.Options {
				if !picked[opt.ID] {
					continue
				}
				if p.Kind == KindSingle && count == 1 {
					res.Issues = append(res.Issues, Issue{ProductID: p.ID, Message: p.Name + ": escolha apenas uma opção."})
					break
				}
				count++
				m, o1 := opt.Price.For(in.CustomerType)
				res.Items = append(res.Items, Item{
					ProductID: p.ID, OptionID: opt.ID, Name: p.Name, Detail: opt.Name,
					Qty: 1, BillableQty: 1, UnitMonthly: m, UnitOnce: o1, Monthly: m, Once: o1,
					CostMonthly: opt.Cost.Monthly, CostOnce: opt.Cost.Once,
				})
			}
			if p.Required && count == 0 {
				res.Issues = append(res.Issues, Issue{ProductID: p.ID, Message: p.Name + ": escolha uma opção."})
			}
		}
	}

	for _, it := range res.Items {
		res.SubtotalMonthly += it.Monthly
		res.SubtotalOnce += it.Once
	}

	if in.DiscountBP < 0 || in.DiscountBP > 10000 {
		res.Issues = append(res.Issues, Issue{Message: "Desconto inválido."})
	} else {
		res.DiscountBP = in.DiscountBP
		res.DiscountCents = percentOf(res.SubtotalMonthly, int64(in.DiscountBP))
	}

	monthlyBase := res.SubtotalMonthly - res.DiscountCents
	onceBase := res.SubtotalOnce

	cost := &CostSummary{RevenueMonthly: monthlyBase, RevenueOnce: onceBase}
	for _, it := range res.Items {
		cost.Monthly += it.CostMonthly
		cost.Once += it.CostOnce
	}
	cost.MarginMonthly = monthlyBase - cost.Monthly
	if monthlyBase > 0 {
		cost.MarginBP = int(cost.MarginMonthly * 10000 / monthlyBase)
	}
	res.Cost = cost

	res.TotalMonthly = monthlyBase
	res.TotalOnce = onceBase

	for _, c := range catalog.Charges {
		if !chargeApplies(c, in.CustomerType) {
			continue
		}
		base := monthlyBase
		if c.Base == "once" {
			base = onceBase
		}
		amount := c.Value
		if c.Kind == "percent" {
			amount = percentOf(base, c.Value)
		}
		// Encargo fixo único só faz sentido se houver algo cobrado uma vez,
		// e encargo mensal só se houver mensalidade.
		if c.Kind == "fixed" && base == 0 {
			continue
		}
		if amount == 0 {
			continue
		}
		res.Charges = append(res.Charges, ChargeLine{Name: c.Name, Kind: c.Kind, Base: c.Base, Value: c.Value, Amount: amount})
		if c.Base == "once" {
			res.TotalOnce += amount
		} else {
			res.TotalMonthly += amount
		}
	}

	res.FirstInvoice = res.TotalMonthly + res.TotalOnce
	if in.Prorata && !in.ActivationDate.IsZero() && in.DueDay >= 1 && in.DueDay <= 28 {
		a := in.ActivationDate
		a = time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
		due := time.Date(a.Year(), a.Month(), in.DueDay, 0, 0, 0, 0, time.UTC)
		if !due.After(a) {
			due = due.AddDate(0, 1, 0)
		}
		days := int(due.Sub(a).Hours() / 24)
		if days > 30 {
			days = 30
		}
		amount := (res.TotalMonthly*int64(days) + 15) / 30
		res.Prorata = &Prorata{Days: days, FirstDueDate: due.Format("2006-01-02"), Amount: amount}
		res.FirstInvoice = amount + res.TotalOnce
	}

	if st := catalog.SaleType; st.FidelityMonths != nil && *st.FidelityMonths > 0 {
		res.Fidelity = &Fidelity{Months: *st.FidelityMonths, PenaltyCents: st.FidelityPenaltyCents, Notes: st.FidelityNotes}
	}

	sort.Slice(res.LineIDs, func(i, j int) bool { return res.LineIDs[i] < res.LineIDs[j] })
	return res
}
