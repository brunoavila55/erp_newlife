// Package pdf gera a proposta comercial em PDF.
package pdf

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"

	"newlife-erp/internal/pricing"
)

type Field struct {
	Label string
	Value string
}

type Document struct {
	CompanyName    string
	CompanyDoc     string
	CompanyAddress string
	CompanyPhone   string
	CompanyEmail   string
	Footer         string

	Code         string
	CreatedAt    string
	ValidUntil   string
	SellerName   string
	SaleType     string
	CustomerType string
	Customer     []Field
	Calc         pricing.Result
	DueDay       int
	Activation   string
	Notes        string
}

// Money formata centavos como R$ 1.234,56.
func Money(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	reais := fmt.Sprintf("%d", cents/100)
	var b strings.Builder
	for i, c := range reais {
		if i > 0 && (len(reais)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	s := fmt.Sprintf("R$ %s,%02d", b.String(), cents%100)
	if neg {
		s = "- " + s
	}
	return s
}

func pct(bp int64) string {
	s := fmt.Sprintf("%.2f", float64(bp)/100)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return strings.Replace(s, ".", ",", 1) + "%"
}

func brDate(iso string) string {
	if len(iso) != 10 {
		return iso
	}
	return iso[8:10] + "/" + iso[5:7] + "/" + iso[0:4]
}

func Render(d Document) ([]byte, error) {
	p := fpdf.New("P", "mm", "A4", "")
	tr := p.UnicodeTranslatorFromDescriptor("")
	p.SetMargins(15, 15, 15)
	p.SetAutoPageBreak(true, 18)
	p.SetFooterFunc(func() {
		p.SetY(-13)
		p.SetFont("Helvetica", "", 8)
		p.SetTextColor(120, 120, 120)
		p.CellFormat(0, 5, tr(d.Footer), "", 0, "L", false, 0, "")
		p.CellFormat(0, 5, fmt.Sprintf("%d", p.PageNo()), "", 0, "R", false, 0, "")
	})
	p.AddPage()
	const width = 180.0

	// Cabeçalho
	p.SetFillColor(18, 52, 86)
	p.Rect(0, 0, 210, 30, "F")
	p.SetTextColor(255, 255, 255)
	p.SetXY(15, 8)
	p.SetFont("Helvetica", "B", 16)
	p.CellFormat(110, 8, tr(d.CompanyName), "", 0, "L", false, 0, "")
	p.SetFont("Helvetica", "B", 12)
	p.CellFormat(70, 8, tr("Proposta "+d.Code), "", 1, "R", false, 0, "")
	p.SetFont("Helvetica", "", 8)
	contact := strings.Join(nonEmpty(d.CompanyDoc, d.CompanyPhone, d.CompanyEmail), "  ·  ")
	p.SetX(15)
	p.CellFormat(110, 4, tr(contact), "", 0, "L", false, 0, "")
	p.CellFormat(70, 4, tr("Emitida em "+d.CreatedAt), "", 1, "R", false, 0, "")
	p.SetX(15)
	p.CellFormat(110, 4, tr(d.CompanyAddress), "", 0, "L", false, 0, "")
	if d.ValidUntil != "" {
		p.CellFormat(70, 4, tr("Válida até "+brDate(d.ValidUntil)), "", 1, "R", false, 0, "")
	}
	p.SetY(36)
	p.SetTextColor(30, 30, 30)

	section := func(title string) {
		p.Ln(2)
		p.SetFont("Helvetica", "B", 10)
		p.SetTextColor(18, 52, 86)
		p.CellFormat(width, 6, tr(strings.ToUpper(title)), "B", 1, "L", false, 0, "")
		p.SetTextColor(30, 30, 30)
		p.Ln(1)
	}

	// Cliente
	tipo := "Pessoa física"
	if d.CustomerType == "pj" {
		tipo = "Pessoa jurídica"
	}
	section("Cliente · " + tipo)
	p.SetFont("Helvetica", "", 9)
	for i := 0; i < len(d.Customer); i += 2 {
		for j := i; j < i+2 && j < len(d.Customer); j++ {
			f := d.Customer[j]
			x := 15 + float64(j-i)*90
			y := p.GetY()
			p.SetXY(x, y)
			p.SetFont("Helvetica", "B", 8)
			p.SetTextColor(110, 110, 110)
			p.CellFormat(88, 4, tr(f.Label), "", 2, "L", false, 0, "")
			p.SetFont("Helvetica", "", 9)
			p.SetTextColor(30, 30, 30)
			p.MultiCell(88, 4.5, tr(f.Value), "", "L", false)
			if j == i && i+1 < len(d.Customer) {
				p.SetY(y)
			}
		}
		p.Ln(1.5)
	}

	// Itens
	section(d.SaleType)
	cols := []float64{78, 16, 30, 28, 28}
	p.SetFont("Helvetica", "B", 8)
	p.SetFillColor(236, 240, 245)
	for i, h := range []string{"Item", "Qtd", "Unitário mensal", "Mensal", "Único"} {
		align := "R"
		if i == 0 {
			align = "L"
		}
		p.CellFormat(cols[i], 6, tr(h), "", 0, align, true, 0, "")
	}
	p.Ln(-1)
	p.SetFont("Helvetica", "", 9)
	for _, it := range d.Calc.Items {
		label := it.Name
		if it.Detail != "" {
			label += " - " + it.Detail
		}
		lines := p.SplitLines([]byte(tr(label)), cols[0]-2)
		h := float64(len(lines)) * 5
		if h < 6 {
			h = 6
		}
		y := p.GetY()
		if y+h > 279 {
			p.AddPage()
			y = p.GetY()
		}
		p.MultiCell(cols[0], 5, tr(label), "", "L", false)
		p.SetXY(15+cols[0], y)
		p.CellFormat(cols[1], 5, fmt.Sprintf("%d", it.Qty), "", 0, "R", false, 0, "")
		p.CellFormat(cols[2], 5, tr(Money(it.UnitMonthly)), "", 0, "R", false, 0, "")
		p.CellFormat(cols[3], 5, tr(Money(it.Monthly)), "", 0, "R", false, 0, "")
		p.CellFormat(cols[4], 5, tr(Money(it.Once)), "", 0, "R", false, 0, "")
		p.SetY(y + h)
		p.SetDrawColor(225, 225, 225)
		p.Line(15, p.GetY(), 195, p.GetY())
	}

	// Totais
	p.Ln(3)
	row := func(label, value string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		p.SetFont("Helvetica", style, 9)
		p.SetX(95)
		p.CellFormat(60, 5.5, tr(label), "", 0, "L", false, 0, "")
		p.CellFormat(40, 5.5, tr(value), "", 1, "R", false, 0, "")
	}
	c := d.Calc
	row("Subtotal mensal", Money(c.SubtotalMonthly), false)
	if c.DiscountCents > 0 {
		row("Desconto ("+pct(int64(c.DiscountBP))+" na mensalidade)", "- "+Money(c.DiscountCents), false)
	}
	for _, ch := range c.Charges {
		label := ch.Name
		if ch.Kind == "percent" {
			label += " (" + pct(ch.Value) + ")"
		}
		if ch.Base == "once" {
			label += " · único"
		}
		row(label, Money(ch.Amount), false)
	}
	p.SetFillColor(236, 240, 245)
	p.SetX(95)
	p.SetFont("Helvetica", "B", 11)
	p.CellFormat(60, 8, tr("Mensalidade"), "", 0, "L", true, 0, "")
	p.CellFormat(40, 8, tr(Money(c.TotalMonthly)), "", 1, "R", true, 0, "")
	if c.TotalOnce > 0 {
		row("Valores únicos (instalação/adesão)", Money(c.TotalOnce), true)
	}

	// Fatura
	section("Fatura")
	p.SetFont("Helvetica", "", 9)
	if c.Prorata != nil {
		p.MultiCell(width, 5, tr(fmt.Sprintf("Primeira fatura (vencimento %s): %s — pró-rata de %d dia(s) da mensalidade (%s) + valores únicos (%s).",
			brDate(c.Prorata.FirstDueDate), Money(c.FirstInvoice), c.Prorata.Days, Money(c.Prorata.Amount), Money(c.TotalOnce))), "", "L", false)
	} else {
		p.MultiCell(width, 5, tr("Primeira fatura: "+Money(c.FirstInvoice)+" (mensalidade + valores únicos)."), "", "L", false)
	}
	recurring := "Demais faturas: " + Money(c.TotalMonthly) + " por mês"
	if d.DueDay > 0 {
		recurring += fmt.Sprintf(", com vencimento todo dia %d", d.DueDay)
	}
	p.MultiCell(width, 5, tr(recurring+"."), "", "L", false)
	if d.Activation != "" {
		p.MultiCell(width, 5, tr("Ativação prevista: "+brDate(d.Activation)+"."), "", "L", false)
	}

	if f := c.Fidelity; f != nil {
		section("Fidelidade")
		text := fmt.Sprintf("Contrato com fidelidade de %d meses.", f.Months)
		if f.PenaltyCents != nil && *f.PenaltyCents > 0 {
			text += " Multa por cancelamento antecipado: até " + Money(*f.PenaltyCents) + ", proporcional ao período restante."
		}
		if f.Notes != "" {
			text += " " + f.Notes
		}
		p.SetFont("Helvetica", "", 9)
		p.MultiCell(width, 5, tr(text), "", "L", false)
	}

	if strings.TrimSpace(d.Notes) != "" {
		section("Observações")
		p.SetFont("Helvetica", "", 9)
		p.MultiCell(width, 5, tr(d.Notes), "", "L", false)
	}

	p.Ln(4)
	p.SetFont("Helvetica", "", 8)
	p.SetTextColor(110, 110, 110)
	p.MultiCell(width, 4, tr("Consultor(a): "+d.SellerName), "", "L", false)

	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func nonEmpty(values ...string) []string {
	out := []string{}
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}
