// Package pdf gera a proposta comercial em PDF, no visual da marca New Life
// (cabeçalho em degradê azul, cartões e tabela de itens).
//
// Há dois layouts. O espaçoso é usado quando tudo cabe numa folha com folga
// (poucos itens). O compacto junta as datas numa faixa, põe o cliente em três
// colunas e usa linhas mais baixas; se ainda assim os itens não couberem, a
// tabela continua nas folhas seguintes e o resumo fica no final.
//
// As medidas são em pontos (A4 = 595 × 842), as mesmas do modelo desenhado.
package pdf

import (
	"bytes"
	"embed"
	"fmt"
	"math"
	"strings"

	"github.com/go-pdf/fpdf"

	"newlife-erp/internal/pricing"
)

//go:embed assets/*.ttf assets/*.png
var assets embed.FS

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
	// Descriptions traz a descrição cadastrada de cada produto (por id), que
	// aparece em cinza abaixo do nome do item.
	Descriptions map[int64]string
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

// ---------------------------------------------------------------------------
// Paleta, fontes e medidas

type rgb struct{ r, g, b int }

func hex(s string) rgb {
	var c rgb
	fmt.Sscanf(s, "%02x%02x%02x", &c.r, &c.g, &c.b)
	return c
}

var (
	cNavy    = hex("0A2463")
	cBlue    = hex("1554C8")
	cSky     = hex("2E8BFF")
	cCyan    = hex("29B6F6")
	cWhite   = hex("FFFFFF")
	cInk     = hex("0F1B33")
	cMuted   = hex("6B7A93")
	cBody    = hex("3E4C66")
	cFaint   = hex("9AA7BC")
	cBorder  = hex("DCE5F2")
	cDivider = hex("E3EAF5")
	cRowLine = hex("E8EEF7")
	cRule    = hex("C9D6EA")
	cSoft    = hex("F3F7FD")
	cGreen   = hex("16A34A")
	cOnBlue  = hex("CFE2FF")
	cOnBlue2 = hex("D6E6FF")
	cFootSub = hex("BFD6FF")
)

const (
	fInter   = "inter"
	fInterMd = "inter-md"
	fInterSb = "inter-sb"
	fSoraSb  = "sora-sb"
	fSoraB   = "sora-b"
)

const (
	pageW    = 595.28
	xL       = 40.0
	xR       = 555.0
	contentW = xR - xL
	footerY  = 798.0
	// limit é até onde o conteúdo pode descer (acima do aviso e do rodapé).
	limit = 772.0
)

// ---------------------------------------------------------------------------
// Desenho

type renderer struct {
	p     *fpdf.Fpdf
	d     Document
	multi bool // mais de uma folha: o rodapé mostra a numeração
}

func Render(d Document) ([]byte, error) {
	p := fpdf.New("P", "pt", "A4", "")
	p.SetMargins(0, 0, 0)
	p.SetAutoPageBreak(false, 0)
	p.SetCreator("New Life ERP", true)
	p.SetTitle("Orçamento "+d.Code, true)
	for _, f := range []struct{ name, file string }{
		{fInter, "Inter-Regular.ttf"}, {fInterMd, "Inter-Medium.ttf"}, {fInterSb, "Inter-SemiBold.ttf"},
		{fSoraSb, "Sora-SemiBold.ttf"}, {fSoraB, "Sora-Bold.ttf"},
	} {
		b, err := assets.ReadFile("assets/" + f.file)
		if err != nil {
			return nil, err
		}
		p.AddUTF8FontFromBytes(f.name, "", b)
	}
	logo, err := assets.ReadFile("assets/logo-branca.png")
	if err != nil {
		return nil, err
	}
	p.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(logo))
	p.AliasNbPages("{nb}")

	r := &renderer{p: p, d: d}
	p.SetFooterFunc(r.footer)
	r.body()

	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// clipEnd fecha o recorte. O "Q" do PDF desfaz as cores definidas dentro dele,
// mas o fpdf continua achando que elas valem e deixa de reemiti-las (o texto
// sumia quando tinha a mesma cor do último preenchimento). Reaplicar as cores
// deixa o arquivo e o fpdf de acordo.
func (r *renderer) clipEnd() {
	r.p.ClipEnd()
	r.p.SetFillColor(r.p.GetFillColor())
	r.p.SetDrawColor(r.p.GetDrawColor())
}

func (r *renderer) setFill(c rgb) { r.p.SetFillColor(c.r, c.g, c.b) }
func (r *renderer) setDraw(c rgb) { r.p.SetDrawColor(c.r, c.g, c.b) }

func (r *renderer) font(f string, size float64, c rgb) {
	r.p.SetFont(f, "", size)
	r.p.SetTextColor(c.r, c.g, c.b)
}

// text escreve s com a linha de base em y. align: 'L', 'C' ou 'R' (em x).
func (r *renderer) text(x, y float64, s, f string, size float64, c rgb, align byte) {
	r.font(f, size, c)
	switch align {
	case 'C':
		x -= r.p.GetStringWidth(s) / 2
	case 'R':
		x -= r.p.GetStringWidth(s)
	}
	r.p.Text(x, y, s)
}

// fit corta s com reticências para caber em w, com a fonte atual.
func (r *renderer) fit(s string, f string, size float64, w float64) string {
	r.p.SetFont(f, "", size)
	if r.p.GetStringWidth(s) <= w {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		t := strings.TrimRight(string(runes), " ·,-") + "…"
		if r.p.GetStringWidth(t) <= w {
			return t
		}
	}
	return ""
}

// textFit escreve s reduzindo a fonte até 80% se precisar caber em w; se nem
// assim couber, corta com reticências.
func (r *renderer) textFit(x, y float64, s, f string, size, w float64, c rgb, align byte) {
	k := size
	for k > size*0.8 && r.textWidth(s, f, k) > w {
		k -= size * 0.05
	}
	r.text(x, y, r.fit(s, f, k, w), f, k, c, align)
}

func (r *renderer) rect(x, y, w, h float64, fill rgb) {
	r.setFill(fill)
	r.p.Rect(x, y, w, h, "F")
}

func (r *renderer) card(x, y, w, h, rad float64, fill rgb, border *rgb) {
	r.setFill(fill)
	style := "F"
	if border != nil {
		r.setDraw(*border)
		r.p.SetLineWidth(0.8)
		style = "FD"
	}
	r.p.RoundedRect(x, y, w, h, rad, "1234", style)
}

func (r *renderer) line(x1, y1, x2, y2 float64, c rgb, w float64) {
	r.setDraw(c)
	r.p.SetLineWidth(w)
	r.p.Line(x1, y1, x2, y2)
}

// gradient pinta o degradê da marca (marinho → azul → azul claro) da esquerda
// para a direita em x..x+w, com o azul do meio em mid (0..1). Deve ser chamado
// dentro de um recorte (ClipRect/ClipRoundedRect/ClipPolygon).
func (r *renderer) gradient(x, y, w, h, mid float64) {
	w1 := w * mid
	r.p.LinearGradient(x, y, w1+0.5, h, cNavy.r, cNavy.g, cNavy.b, cBlue.r, cBlue.g, cBlue.b, 0, 0.5, 1, 0.5)
	r.p.LinearGradient(x+w1, y, w-w1, h, cBlue.r, cBlue.g, cBlue.b, cSky.r, cSky.g, cSky.b, 0, 0.5, 1, 0.5)
}

func (r *renderer) gradientCard(x, y, w, h, rad, mid float64) {
	r.p.ClipRoundedRect(x, y, w, h, rad, false)
	r.gradient(x, y, w, h, mid)
	r.clipEnd()
}

func (r *renderer) polygon(pts []fpdf.PointType, fill rgb, alpha float64) {
	r.p.SetAlpha(alpha, "Normal")
	r.setFill(fill)
	r.p.Polygon(pts, "F")
	r.p.SetAlpha(1, "Normal")
}

// bezier devolve pontos da curva cúbica (sem o ponto inicial).
func bezier(x0, y0, x1, y1, x2, y2, x3, y3 float64) []fpdf.PointType {
	const n = 32
	pts := make([]fpdf.PointType, 0, n)
	for i := 1; i <= n; i++ {
		t := float64(i) / n
		u := 1 - t
		pts = append(pts, fpdf.PointType{
			X: u*u*u*x0 + 3*u*u*t*x1 + 3*u*t*t*x2 + t*t*t*x3,
			Y: u*u*u*y0 + 3*u*u*t*y1 + 3*u*t*t*y2 + t*t*t*y3,
		})
	}
	return pts
}

// sectionTitle desenha a barrinha em degradê e o título; aside vai à direita.
func (r *renderer) sectionTitle(y float64, title, aside string) {
	r.p.ClipRoundedRect(xL, y, 4, 15, 2, false)
	r.p.LinearGradient(xL, y, 4, 15, cSky.r, cSky.g, cSky.b, cNavy.r, cNavy.g, cNavy.b, 0, 0, 0, 1)
	r.clipEnd()
	r.text(xL+12, y+12, title, fSoraSb, 13, cNavy, 'L')
	if aside != "" {
		r.text(xR, y+11, aside, fInterMd, 8, cMuted, 'R')
	}
}

// ---------------------------------------------------------------------------
// Cabeçalho e rodapé

func (r *renderer) header(subtitle string) {
	p := r.p
	wave := append([]fpdf.PointType{{X: 0, Y: 0}, {X: pageW, Y: 0}, {X: pageW, Y: 138}},
		bezier(pageW, 138, 480, 176, 330, 118, 0, 176)...)
	p.ClipPolygon(wave, false)
	r.gradient(0, 0, pageW, 176, 0.55)
	r.polygon([]fpdf.PointType{{X: 330, Y: 0}, {X: 470, Y: 0}, {X: 395, Y: 150}}, cWhite, 0.07)
	r.polygon([]fpdf.PointType{{X: 430, Y: 0}, {X: pageW, Y: 0}, {X: pageW, Y: 70}, {X: 470, Y: 160}}, cWhite, 0.06)
	band := append([]fpdf.PointType{{X: 0, Y: 150}}, bezier(0, 150, 150, 128, 320, 150, pageW, 118)...)
	band = append(band, fpdf.PointType{X: pageW, Y: 138})
	band = append(band, bezier(pageW, 138, 480, 176, 330, 118, 0, 176)...)
	r.polygon(band, cCyan, 0.35)
	r.clipEnd()

	p.ImageOptions("logo", 40, 34, 150, 0, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
	r.text(xR, 78, "ORÇAMENTO", fSoraB, 30, cWhite, 'R')
	if r.d.Code != "" {
		r.text(xR, 99, "Nº "+r.d.Code, fInterMd, 10.5, cOnBlue2, 'R')
	}
	if subtitle != "" {
		r.text(xR, 114, subtitle, fInter, 9, cOnBlue2, 'R')
	}
}

// continuation abre uma nova folha com um cabeçalho reduzido e devolve o y
// onde o conteúdo começa.
func (r *renderer) continuation() float64 {
	r.multi = true
	r.p.AddPage()
	r.p.ClipRect(0, 0, pageW, 64, false)
	r.gradient(0, 0, pageW, 64, 0.55)
	r.polygon([]fpdf.PointType{{X: 430, Y: 0}, {X: pageW, Y: 0}, {X: pageW, Y: 30}, {X: 470, Y: 64}}, cWhite, 0.06)
	r.clipEnd()
	r.p.ImageOptions("logo", 40, 12, 72, 0, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
	r.text(xR, 32, "ORÇAMENTO "+r.d.Code, fSoraSb, 12, cWhite, 'R')
	r.text(xR, 46, "continuação", fInter, 8.5, cOnBlue2, 'R')
	return 88
}

func (r *renderer) footer() {
	d := r.d
	r.p.ClipRect(0, footerY, pageW, 44, false)
	r.gradient(0, footerY, pageW, 44, 0.55)
	r.clipEnd()
	r.rect(0, footerY, pageW, 2.5, cCyan)

	line1 := strings.Join(nonEmpty(d.CompanyPhone, d.CompanyEmail), "   ·   ")
	line2 := nonEmpty(d.CompanyName)
	if d.CompanyDoc != "" {
		line2 = append(line2, "CNPJ "+d.CompanyDoc)
	}
	line2 = append(line2, nonEmpty(d.CompanyAddress)...)
	if line1 == "" && len(line2) > 0 {
		line1, line2 = line2[0], line2[1:]
	}
	r.text(pageW/2, 817, r.fit(line1, fInterSb, 8.5, 440), fInterSb, 8.5, cWhite, 'C')
	r.text(pageW/2, 831, r.fit(strings.Join(line2, "  ·  "), fInter, 7, 440), fInter, 7, cFootSub, 'C')
	if r.multi {
		r.text(xR, 831, fmt.Sprintf("%d/{nb}", r.p.PageNo()), fInter, 7, cFootSub, 'R')
	}
}

// ---------------------------------------------------------------------------
// Conteúdo

type cell struct {
	label, value string
	accent       bool // valor em azul (condições)
}

type summaryRow struct {
	label, value string
	color        rgb
}

func (r *renderer) customerKind() string {
	if r.d.CustomerType == "pj" {
		return "Pessoa jurídica"
	}
	return "Pessoa física"
}

func (r *renderer) conditions() []cell {
	d := r.d
	var out []cell
	if d.DueDay > 0 {
		out = append(out, cell{"VENCIMENTO", fmt.Sprintf("Dia %d", d.DueDay), true})
	}
	if d.Activation != "" {
		out = append(out, cell{"ATIVAÇÃO", brDate(d.Activation), true})
	}
	if f := d.Calc.Fidelity; f != nil && f.Months > 0 {
		out = append(out, cell{"FIDELIDADE", fmt.Sprintf("%d meses", f.Months), true})
	}
	return out
}

func (r *renderer) summary() []summaryRow {
	c := r.d.Calc
	rows := []summaryRow{{"Subtotal mensal", Money(c.SubtotalMonthly), cInk}}
	if c.DiscountCents > 0 {
		rows = append(rows, summaryRow{"Desconto (" + pct(int64(c.DiscountBP)) + ")", "− " + Money(c.DiscountCents), cGreen})
	}
	for _, ch := range c.Charges {
		label := ch.Name
		if ch.Kind == "percent" {
			label += " (" + pct(ch.Value) + ")"
		}
		if ch.Base == "once" {
			label += " · único"
		}
		rows = append(rows, summaryRow{label, Money(ch.Amount), cInk})
	}
	if c.TotalOnce > 0 {
		rows = append(rows, summaryRow{"Valores únicos", Money(c.TotalOnce), cInk})
	}
	first := "1ª fatura"
	if c.Prorata != nil {
		first = "1ª fatura (pró-rata)"
	}
	return append(rows, summaryRow{first, Money(c.FirstInvoice), cInk})
}

// notes junta o texto da fidelidade e as observações do orçamento.
func (r *renderer) notes() string {
	var parts []string
	if f := r.d.Calc.Fidelity; f != nil && f.Months > 0 {
		t := fmt.Sprintf("Fidelidade de %d meses.", f.Months)
		if f.PenaltyCents != nil && *f.PenaltyCents > 0 {
			t += " Multa por cancelamento antecipado de até " + Money(*f.PenaltyCents) + ", proporcional ao período restante."
		}
		if s := strings.TrimSpace(f.Notes); s != "" {
			t += " " + s
		}
		parts = append(parts, t)
	}
	if s := strings.TrimSpace(r.d.Notes); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n")
}

func (r *renderer) wrap(s, f string, size, w float64) []string {
	r.p.SetFont(f, "", size)
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if strings.TrimSpace(para) == "" {
			continue
		}
		out = append(out, r.p.SplitText(para, w)...)
	}
	return out
}

type itemRow struct {
	title, sub      string
	qty             string
	monthly, once   string
	monthlyC, onceC rgb
}

func (r *renderer) items() []itemRow {
	var out []itemRow
	for _, it := range r.d.Calc.Items {
		row := itemRow{title: it.Name, qty: fmt.Sprintf("%d", it.Qty), monthlyC: cInk, onceC: cInk}
		if it.Detail != "" {
			row.title += " · " + it.Detail
		}
		var sub []string
		if desc := strings.TrimSpace(r.d.Descriptions[it.ProductID]); desc != "" {
			sub = append(sub, strings.Join(strings.Fields(desc), " "))
		}
		if it.Qty > 1 && it.UnitMonthly > 0 {
			sub = append(sub, Money(it.UnitMonthly)+" cada")
		}
		if free := it.Qty - it.BillableQty; free > 0 && it.Qty > 0 {
			sub = append(sub, fmt.Sprintf("%d incluso(s) sem custo", free))
		}
		row.sub = strings.Join(sub, " · ")
		row.monthly, row.once = "—", "—"
		row.monthlyC, row.onceC = cFaint, cFaint
		if it.Monthly != 0 {
			row.monthly, row.monthlyC = Money(it.Monthly), cInk
		}
		if it.Once != 0 {
			row.once, row.onceC = Money(it.Once), cInk
		}
		if it.Monthly == 0 && it.Once == 0 {
			row.monthly, row.monthlyC = "Incluso", cBlue
		}
		out = append(out, row)
	}
	return out
}

// Colunas da tabela (x da direita, exceto a descrição).
const (
	colDesc  = xL + 16
	colQty   = 345.0
	colMonth = 445.0
	colOnce  = xR - 16
	descW    = colQty - 30 - colDesc
)

func (r *renderer) tableHeader(y, h float64) {
	r.gradientCard(xL, y, contentW, h, 8, 0.6)
	ty := y + h/2 + 2.7
	r.text(colDesc, ty, "DESCRIÇÃO", fInterSb, 7.5, cWhite, 'L')
	r.text(colQty, ty, "QTD", fInterSb, 7.5, cWhite, 'C')
	r.text(colMonth, ty, "MENSAL", fInterSb, 7.5, cWhite, 'R')
	r.text(colOnce, ty, "VALOR ÚNICO", fInterSb, 7.5, cWhite, 'R')
}

func itemsLabel(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d itens", n)
}

func (r *renderer) body() {
	r.p.AddPage()
	if r.spaciousHeight() <= limit {
		r.spacious()
	} else {
		r.compact()
	}
	if s := strings.TrimSpace(r.d.Footer); s != "" {
		r.text(pageW/2, 787, r.fit(s, fInter, 7.5, contentW), fInter, 7.5, cMuted, 'C')
	}
}

// --- Layout espaçoso -------------------------------------------------------

const (
	spInfoY    = 196.0
	spRowH     = 34.0
	spGap      = 16.0
	spLeftW    = 255.0
	spSummaryX = 310.0
	spSummaryW = xR - spSummaryX
)

func (r *renderer) spaciousClientH() float64 {
	n := len(r.d.Customer)
	if n == 0 {
		return 0
	}
	rows := (n + 1) / 2
	return 30*float64(rows) + 10
}

func (r *renderer) spaciousBottomH() float64 {
	right := 80 + 17*float64(len(r.summary()))
	left := 0.0
	if len(r.conditions()) > 0 {
		left += 62
	}
	if n := r.notes(); n != "" {
		if left > 0 {
			left += 10
		}
		left += 34 + 11*float64(len(r.wrap(n, fInter, 8.5, spLeftW-28)))
	}
	return math.Max(left, right)
}

func (r *renderer) spaciousHeight() float64 {
	y := spInfoY + 52 + 22 // fim dos cartões + respiro até o título
	if h := r.spaciousClientH(); h > 0 {
		y += 23 + h + 18
	}
	y += 49 + spRowH*float64(len(r.d.Calc.Items))
	return y + spGap + r.spaciousBottomH()
}

func (r *renderer) spacious() {
	d := r.d
	r.header("")

	// Cartões de informação
	info := []cell{{"EMISSÃO", d.CreatedAt, false}}
	if d.ValidUntil != "" {
		info = append(info, cell{"VÁLIDO ATÉ", brDate(d.ValidUntil), false})
	}
	info = append(info, cell{"CONSULTOR(A)", d.SellerName, false}, cell{"TIPO DE VENDA", d.SaleType, false})
	w := (contentW - 10*float64(len(info)-1)) / float64(len(info))
	for i, c := range info {
		x := xL + float64(i)*(w+10)
		r.card(x, spInfoY, w, 52, 10, cWhite, &cBorder)
		r.p.ClipRoundedRect(x, spInfoY, w, 52, 10, false)
		r.rect(x, spInfoY+12, 3, 28, cBlue)
		r.clipEnd()
		r.text(x+14, spInfoY+19, c.label, fInterSb, 7, cMuted, 'L')
		r.textFit(x+14, spInfoY+38, c.value, fSoraSb, 11, w-24, cInk, 'L')
	}
	y := spInfoY + 52 + 22

	// Cliente
	if h := r.spaciousClientH(); h > 0 {
		r.sectionTitle(y, "Dados do cliente", r.customerKind())
		top := y + 23
		r.card(xL, top, contentW, h, 12, cSoft, nil)
		r.line(xL+contentW/2, top+14, xL+contentW/2, top+h-14, cBorder, 0.8)
		colW := contentW/2 - 32
		for i, f := range d.Customer {
			x := xL + 16 + float64(i%2)*(contentW/2)
			ly := top + 18 + 30*float64(i/2)
			r.text(x, ly, r.fit(strings.ToUpper(f.Label), fInterSb, 7, colW), fInterSb, 7, cMuted, 'L')
			r.text(x, ly+13, r.fit(oneLine(f.Value), fInterMd, 10, colW), fInterMd, 10, cInk, 'L')
		}
		y = top + h + 18
	}

	// Itens
	rows := r.items()
	r.sectionTitle(y, "Itens do orçamento", itemsLabel(len(rows)))
	r.tableHeader(y+23, 26)
	y += 49
	for i, it := range rows {
		if i%2 == 1 {
			r.rect(xL, y, contentW, spRowH, cSoft)
		}
		vy, ty := y+21, y+15
		if it.sub == "" {
			ty = vy
		}
		r.text(colDesc, ty, r.fit(it.title, fInterSb, 9.5, descW), fInterSb, 9.5, cInk, 'L')
		if it.sub != "" {
			r.text(colDesc, y+26, r.fit(it.sub, fInter, 7.5, descW), fInter, 7.5, cMuted, 'L')
		}
		r.text(colQty, vy, it.qty, fInterMd, 9.5, cInk, 'C')
		r.text(colMonth, vy, it.monthly, fInterMd, 9.5, it.monthlyC, 'R')
		r.text(colOnce, vy, it.once, fInterMd, 9.5, it.onceC, 'R')
		y += spRowH
	}
	r.line(xL, y, xR, y, cRule, 0.8)

	r.bottomBlock(y + spGap)
}

// bottomBlock desenha condições e observações à esquerda e o resumo à direita.
func (r *renderer) bottomBlock(y float64) {
	ly := y
	if conds := r.conditions(); len(conds) > 0 {
		r.card(xL, ly, spLeftW, 62, 12, cWhite, &cBorder)
		w := spLeftW / float64(len(conds))
		for i, c := range conds {
			x := xL + float64(i)*w
			if i > 0 {
				r.line(x, ly+14, x, ly+48, cDivider, 0.8)
			}
			r.text(x+14, ly+23, c.label, fInterSb, 7, cMuted, 'L')
			r.textFit(x+14, ly+43, c.value, fSoraSb, 12, w-20, cBlue, 'L')
		}
		ly += 72
	}
	if n := r.notes(); n != "" {
		lines := r.wrap(n, fInter, 8.5, spLeftW-28)
		h := 34 + 11*float64(len(lines))
		r.card(xL, ly, spLeftW, h, 12, cSoft, nil)
		r.text(xL+14, ly+18, "OBSERVAÇÕES", fInterSb, 7, cMuted, 'L')
		for i, l := range lines {
			r.text(xL+14, ly+32+11*float64(i), l, fInter, 8.5, cBody, 'L')
		}
	}

	rows := r.summary()
	h := 80 + 17*float64(len(rows))
	r.card(spSummaryX, y, spSummaryW, h, 12, cWhite, &cBorder)
	for i, s := range rows {
		ry := y + 20 + 17*float64(i)
		vw := r.textWidth(s.value, fInterMd, 9)
		r.text(spSummaryX+16, ry, r.fit(s.label, fInter, 9, spSummaryW-40-vw), fInter, 9, cMuted, 'L')
		r.text(xR-16, ry, s.value, fInterMd, 9, s.color, 'R')
	}
	by := y + 20 + 17*float64(len(rows)-1) + 11
	r.totalBox(spSummaryX+8, by, spSummaryW-16, 58)
}

func (r *renderer) textWidth(s, f string, size float64) float64 {
	r.p.SetFont(f, "", size)
	return r.p.GetStringWidth(s)
}

func (r *renderer) totalBox(x, y, w, h float64) {
	r.p.ClipRoundedRect(x, y, w, h, 10, false)
	r.gradient(x, y, w, h, 0.6)
	r.polygon([]fpdf.PointType{{X: x + w - 67, Y: y}, {X: x + w, Y: y}, {X: x + w, Y: y + h}, {X: x + w - 47, Y: y + h}}, cWhite, 0.08)
	r.clipEnd()
	r.text(x+14, y+19, "TOTAL MENSAL", fInterSb, 7.5, cOnBlue, 'L')
	r.text(x+14, y+h-12, Money(r.d.Calc.TotalMonthly), fSoraB, 22, cWhite, 'L')
	r.text(x+w-14, y+h-12, "/mês", fInterMd, 9, cOnBlue, 'R')
}

// --- Layout compacto -------------------------------------------------------

const (
	cpInfoY = 192.0
	cpRowH  = 26.0
)

func (r *renderer) compact() {
	d := r.d
	r.header(strings.Join(nonEmpty(d.SaleType, r.customerKind()), " · "))

	// Faixa de informações
	info := []cell{{"EMISSÃO", d.CreatedAt, false}}
	if d.ValidUntil != "" {
		info = append(info, cell{"VÁLIDO ATÉ", brDate(d.ValidUntil), false})
	}
	info = append(info, cell{"CONSULTOR(A)", d.SellerName, false})
	info = append(info, r.conditions()...)
	r.card(xL, cpInfoY, contentW, 46, 10, cWhite, &cBorder)
	r.p.ClipRoundedRect(xL, cpInfoY, contentW, 46, 10, false)
	r.rect(xL, cpInfoY+11, 3, 24, cBlue)
	r.clipEnd()
	w := contentW / float64(len(info))
	for i, c := range info {
		x := xL + float64(i)*w
		if i > 0 {
			r.line(x, cpInfoY+10, x, cpInfoY+36, cDivider, 0.8)
		}
		color := cInk
		if c.accent {
			color = cBlue
		}
		r.text(x+14, cpInfoY+18, c.label, fInterSb, 6.5, cMuted, 'L')
		r.textFit(x+14, cpInfoY+35, c.value, fSoraSb, 10, w-20, color, 'L')
	}
	y := cpInfoY + 46 + 14

	// Cliente em três colunas
	if n := len(d.Customer); n > 0 {
		r.sectionTitle(y, "Dados do cliente", "")
		top := y + 22
		rows := (n + 2) / 3
		h := 28*float64(rows) + 8
		r.card(xL, top, contentW, h, 12, cSoft, nil)
		colW := contentW / 3
		for i := 1; i < 3 && i < n; i++ {
			x := xL + float64(i)*colW
			r.line(x, top+12, x, top+h-12, cBorder, 0.8)
		}
		for i, f := range d.Customer {
			x := xL + 16 + float64(i%3)*colW
			ly := top + 16 + 28*float64(i/3)
			r.text(x, ly, r.fit(strings.ToUpper(f.Label), fInterSb, 6.5, colW-28), fInterSb, 6.5, cMuted, 'L')
			r.text(x, ly+12, r.fit(oneLine(f.Value), fInterMd, 9.5, colW-28), fInterMd, 9.5, cInk, 'L')
		}
		y = top + h + 14
	}

	// Itens, com quebra de folha se preciso
	rows := r.items()
	r.sectionTitle(y, "Itens do orçamento", itemsLabel(len(rows)))
	r.tableHeader(y+20, 24)
	y += 44
	for i, it := range rows {
		if y+cpRowH > limit {
			y = r.continuation()
			r.sectionTitle(y, "Itens do orçamento", "")
			r.tableHeader(y+20, 24)
			y += 44
		} else if i > 0 {
			r.line(colDesc, y, colOnce, y, cRowLine, 0.7)
		}
		ty, vy := y+12, y+16
		if it.sub == "" {
			ty = vy + 0.5
		}
		r.text(colDesc, ty, r.fit(it.title, fInterSb, 9, descW), fInterSb, 9, cInk, 'L')
		if it.sub != "" {
			r.text(colDesc, y+21.5, r.fit(it.sub, fInter, 7, descW), fInter, 7, cMuted, 'L')
		}
		r.text(colQty, vy, it.qty, fInterMd, 9, cInk, 'C')
		r.text(colMonth, vy, it.monthly, fInterMd, 9, it.monthlyC, 'R')
		r.text(colOnce, vy, it.once, fInterMd, 9, it.onceC, 'R')
		y += cpRowH
	}
	r.line(xL, y+1, xR, y+1, cRule, 0.8)
	y += 13

	// Resumo: faixa horizontal quando cabe; senão, o bloco do layout espaçoso
	sum := r.summary()
	if len(sum) > 4 {
		if y+r.spaciousBottomH() > limit {
			y = r.continuation()
		}
		r.bottomBlock(y)
		return
	}
	notes := r.wrap(r.notes(), fInter, 7.5, contentW)
	need := 62.0
	if len(notes) > 0 {
		need += 8 + 10*float64(len(notes))
	}
	if y+need > limit {
		y = r.continuation()
	}
	const bandW = 302.0
	r.card(xL, y, bandW, 62, 12, cWhite, &cBorder)
	cw := (bandW - 14) / float64(len(sum))
	for i, s := range sum {
		x := xL + 14 + float64(i)*cw
		r.textFit(x, y+23, strings.ToUpper(s.label), fInterSb, 6.5, cw-6, cMuted, 'L')
		r.textFit(x, y+41, s.value, fInterSb, 10, cw-6, s.color, 'L')
	}
	r.totalBox(xL+bandW+10, y, contentW-bandW-10, 62)
	y += 62 + 16
	for i, l := range notes {
		r.text(xL, y+10*float64(i), l, fInter, 7.5, cMuted, 'L')
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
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
