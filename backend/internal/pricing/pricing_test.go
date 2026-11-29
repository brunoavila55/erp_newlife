package pricing

import (
	"testing"
	"time"
)

func telefonia() Catalog {
	twelve := 12
	penalty := int64(30000)
	return Catalog{
		SaleType: SaleType{ID: 1, Name: "Telefonia", FidelityMonths: &twelve, FidelityPenaltyCents: &penalty},
		Products: []Product{
			{ID: 1, Name: "Linha", Kind: KindLine, Required: true, Price: Price{PFMonthly: 4990, PJMonthly: 5990, PFOnce: 9900, PJOnce: 9900}},
			{ID: 2, Name: "Ramais", Kind: KindQuantity, IncludedQty: 1, MaxQty: 10, Price: Price{PFMonthly: 1500, PJMonthly: 2000}},
			{ID: 3, Name: "Minutos", Kind: KindSingle, Required: true, Options: []Option{
				{ID: 31, Name: "500 min", Price: Price{PFMonthly: 2990, PJMonthly: 3990}},
				{ID: 32, Name: "1000 min", Price: Price{PFMonthly: 4990, PJMonthly: 5990}},
			}},
			{ID: 4, Name: "Gravação", Kind: KindBoolean, CustomerType: "pj", Price: Price{PJMonthly: 2990}},
		},
	}
}

func TestCalculatePJ(t *testing.T) {
	cat := telefonia()
	cat.Charges = []Charge{{Name: "Imposto", Kind: "percent", Base: "monthly", Value: 1000, CustomerType: "pj"}}
	res := Calculate(cat, Input{
		CustomerType: "pj",
		Selections: []Selection{
			{ProductID: 1, LineIDs: []int64{10, 11}},
			{ProductID: 2, Qty: 3},
			{ProductID: 3, OptionIDs: []int64{32}},
			{ProductID: 4, Checked: true},
		},
		DiscountBP: 1000,
		LineLabels: map[int64]string{10: "(55) 3000-0001", 11: "(55) 3000-0002"},
	})
	if len(res.Issues) != 0 {
		t.Fatalf("issues inesperados: %+v", res.Issues)
	}
	// linhas 2*5990 + ramais (3-1)*2000 + 5990 + 2990
	wantSub := int64(2*5990 + 2*2000 + 5990 + 2990)
	if res.SubtotalMonthly != wantSub {
		t.Fatalf("subtotal mensal = %d, quer %d", res.SubtotalMonthly, wantSub)
	}
	if res.SubtotalOnce != 2*9900 {
		t.Fatalf("subtotal único = %d", res.SubtotalOnce)
	}
	disc := percentOf(wantSub, 1000)
	tax := percentOf(wantSub-disc, 1000)
	if res.TotalMonthly != wantSub-disc+tax {
		t.Fatalf("total mensal = %d, quer %d", res.TotalMonthly, wantSub-disc+tax)
	}
	if res.Fidelity == nil || res.Fidelity.Months != 12 {
		t.Fatalf("fidelidade ausente")
	}
}

func TestCalculatePFHidesPJProductsAndValidates(t *testing.T) {
	res := Calculate(telefonia(), Input{
		CustomerType: "pf",
		Selections:   []Selection{{ProductID: 4, Checked: true}, {ProductID: 2, Qty: 20}},
	})
	for _, it := range res.Items {
		if it.ProductID == 4 {
			t.Fatal("produto só-PJ apareceu para PF")
		}
	}
	// linha obrigatória, minutos obrigatório, ramais acima do máximo
	if len(res.Issues) != 3 {
		t.Fatalf("esperava 3 issues, veio %+v", res.Issues)
	}
}

func TestDuplicateLine(t *testing.T) {
	res := Calculate(telefonia(), Input{
		CustomerType: "pf",
		Selections:   []Selection{{ProductID: 1, LineIDs: []int64{5, 5}}, {ProductID: 3, OptionIDs: []int64{31}}},
	})
	if len(res.Issues) != 1 || len(res.LineIDs) != 1 {
		t.Fatalf("issues=%+v lines=%v", res.Issues, res.LineIDs)
	}
}

func TestProrata(t *testing.T) {
	res := Calculate(telefonia(), Input{
		CustomerType:   "pf",
		Selections:     []Selection{{ProductID: 1, LineIDs: []int64{1}}, {ProductID: 3, OptionIDs: []int64{31}}},
		ActivationDate: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
		DueDay:         10,
		Prorata:        true,
	})
	if res.Prorata == nil || res.Prorata.Days != 20 || res.Prorata.FirstDueDate != "2026-12-10" {
		t.Fatalf("prorata = %+v", res.Prorata)
	}
	monthly := int64(4990 + 2990)
	want := (monthly*20+15)/30 + 9900
	if res.FirstInvoice != want {
		t.Fatalf("primeira fatura = %d, quer %d", res.FirstInvoice, want)
	}
}

func TestNoChargesWhenNoneRegistered(t *testing.T) {
	res := Calculate(telefonia(), Input{CustomerType: "pf", Selections: []Selection{{ProductID: 1, LineIDs: []int64{1}}, {ProductID: 3, OptionIDs: []int64{31}}}})
	if len(res.Charges) != 0 {
		t.Fatalf("encargos não cadastrados apareceram: %+v", res.Charges)
	}
}

func TestCostAndMargin(t *testing.T) {
	cat := Catalog{Products: []Product{
		{ID: 1, Name: "Número por minutagem", Kind: KindQuantity, IncludedQty: 1, Price: Price{PFMonthly: 990}, Cost: Cost{Monthly: 580}},
		{ID: 2, Name: "Instalação", Kind: KindSingle, Required: true, Options: []Option{
			{ID: 21, Name: "Residencial", Price: Price{PFOnce: 9000}, Cost: Cost{Once: 25000}},
		}},
	}}
	res := Calculate(cat, Input{CustomerType: "pf", DiscountBP: 1000, Selections: []Selection{
		{ProductID: 1, Qty: 3},
		{ProductID: 2, OptionIDs: []int64{21}},
	}})
	if len(res.Issues) != 0 {
		t.Fatalf("issues inesperados: %+v", res.Issues)
	}
	c := res.Cost
	// 3 números custam 3*5,80 (a unidade inclusa também custa); receita (3-1)*9,90 - 10%.
	if c == nil || c.Monthly != 3*580 || c.Once != 25000 {
		t.Fatalf("custo = %+v", c)
	}
	revenue := int64(2*990) - percentOf(2*990, 1000)
	if c.RevenueMonthly != revenue || c.MarginMonthly != revenue-3*580 || c.RevenueOnce != 9000 {
		t.Fatalf("receita/margem = %+v", c)
	}
	if c.MarginBP != int((revenue-3*580)*10000/revenue) {
		t.Fatalf("margem %% = %d", c.MarginBP)
	}

	hidden := res.WithoutCost()
	if hidden.Cost != nil || hidden.Items[0].CostMonthly != 0 || hidden.Items[1].CostOnce != 0 {
		t.Fatalf("custo vazou: %+v", hidden)
	}
	if res.Items[0].CostMonthly != 3*580 {
		t.Fatal("WithoutCost alterou o original")
	}
}
