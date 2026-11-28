package pdf

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"newlife-erp/internal/pricing"
)

// Dados sintéticos. Com PDF_OUT=<pasta> o teste grava os PDFs para conferência visual.
func sampleDoc(items []pricing.Item) Document {
	c := pricing.Result{CustomerType: "pj", Items: items}
	for _, it := range items {
		c.SubtotalMonthly += it.Monthly
		c.TotalOnce += it.Once
	}
	c.DiscountBP = 500
	c.DiscountCents = c.SubtotalMonthly * 5 / 100
	c.TotalMonthly = c.SubtotalMonthly - c.DiscountCents
	c.Prorata = &pricing.Prorata{Days: 20, FirstDueDate: "2026-12-10", Amount: c.TotalMonthly * 20 / 30}
	c.FirstInvoice = c.Prorata.Amount + c.TotalOnce
	penalty := int64(60000)
	c.Fidelity = &pricing.Fidelity{Months: 12, PenaltyCents: &penalty}
	return Document{
		CompanyName: "Empresa Exemplo Ltda", CompanyDoc: "00.000.000/0001-00", CompanyAddress: "Rua Exemplo, 123 · Cidade - RS",
		CompanyPhone: "WhatsApp 0800 000 0000", CompanyEmail: "contato@exemplo.com.br",
		Footer: "Proposta sujeita à viabilidade técnica no endereço de instalação.",
		Code:   "ORC-2026-0001", CreatedAt: "28/11/2026", ValidUntil: "2026-12-05", SellerName: "Vendedora Exemplo",
		SaleType: "Nova instalação", CustomerType: "pj",
		Customer: []Field{
			{"Razão social", "Cliente Exemplo Ltda"}, {"CNPJ", "00.000.000/0001-00"},
			{"Responsável", "Fulano de Tal"}, {"Telefone", "(00) 90000-0000"},
			{"E-mail", "cliente@exemplo.com.br"}, {"Endereço de instalação", "Rua Teste, 1 · Centro"},
		},
		Calc: c, DueDay: 10, Activation: "2026-12-02",
		Notes:        "Instalação agendada conforme disponibilidade técnica.",
		Descriptions: map[int64]string{1: "Upload 100% · Wi-Fi incluso", 3: "Ligação gratuita para os seus clientes"},
	}
}

func item(id int64, name, detail string, qty int, unitM, unitO int64) pricing.Item {
	return pricing.Item{ProductID: id, Name: name, Detail: detail, Qty: qty, BillableQty: qty,
		UnitMonthly: unitM, UnitOnce: unitO, Monthly: unitM * int64(qty), Once: unitO * int64(qty)}
}

func TestRender(t *testing.T) {
	few := []pricing.Item{
		item(1, "Internet Fibra", "1 Giga", 1, 16990, 0),
		item(2, "TV", "New Life Play", 1, 2990, 0),
		item(9, "Taxa de instalação", "", 1, 0, 0),
	}
	many := []pricing.Item{
		item(1, "Internet Fibra", "800 Mega", 1, 12990, 0),
		item(2, "IP Fixo", "", 1, 3990, 0),
		item(3, "Número 0800", "", 1, 4990, 0),
		item(4, "Linha telefônica fixa", "", 1, 2990, 0),
		item(5, "Ramais", "", 5, 990, 0),
		item(6, "Configuração dos ramais", "", 1, 0, 15000),
		item(7, "Linha móvel", "25 GB", 2, 4990, 0),
		item(8, "TV", "Família+", 1, 3990, 0),
		item(10, "Globoplay", "", 1, 2490, 0),
	}
	var huge []pricing.Item
	for i := 0; i < 22; i++ {
		huge = append(huge, item(int64(100+i), fmt.Sprintf("Serviço adicional %d", i+1), "", 1, 1990, 0))
	}
	cases := []struct {
		name  string
		items []pricing.Item
		pages int
	}{{"poucos-itens", few, 1}, {"muitos-itens", many, 1}, {"varias-folhas", huge, 2}}
	for _, tc := range cases {
		out, err := Render(sampleDoc(tc.items))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !bytes.HasPrefix(out, []byte("%PDF")) {
			t.Fatalf("%s: saída não é PDF", tc.name)
		}
		if got := bytes.Count(out, []byte("/Type /Page\n")); got != tc.pages {
			t.Errorf("%s: %d folha(s), esperado %d", tc.name, got, tc.pages)
		}
		if dir := os.Getenv("PDF_OUT"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, tc.name+".pdf"), out, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMoney(t *testing.T) {
	for cents, want := range map[int64]string{0: "R$ 0,00", 19773: "R$ 197,73", 123456789: "R$ 1.234.567,89", -2197: "- R$ 21,97"} {
		if got := Money(cents); got != want {
			t.Errorf("Money(%d) = %q, esperado %q", cents, got, want)
		}
	}
}
