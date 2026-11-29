package comercial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"newlife-erp/internal/db"
	"newlife-erp/internal/document"
	"newlife-erp/internal/erp"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/pricing"
	"newlife-erp/internal/web"
)

type quoteInput struct {
	SaleTypeID     int64               `json:"sale_type_id"`
	CustomerType   string              `json:"customer_type"`
	CustomerData   map[string]string   `json:"customer_data"`
	Selections     []pricing.Selection `json:"selections"`
	DiscountBP     int                 `json:"discount_bp"`
	ActivationDate string              `json:"activation_date"`
	DueDay         int                 `json:"due_day"`
	Notes          string              `json:"notes"`
}

type quoteRow struct {
	ID           int64
	Code         string
	SellerID     int64
	SaleTypeID   int64
	CustomerType string
	Status       string
	DiscountBP   int
	CustomerData map[string]string
	Calc         pricing.Result
}

func loadQuoteRow(ctx context.Context, q db.Querier, id int64, forUpdate bool) (quoteRow, error) {
	sql := `select id, coalesce(code,''), seller_id, sale_type_id, customer_type, status, discount_bp, customer_data, calc from quotes where id=$1`
	if forUpdate {
		sql += ` for update`
	}
	var row quoteRow
	var data, calc []byte
	err := q.QueryRow(ctx, sql, id).Scan(&row.ID, &row.Code, &row.SellerID, &row.SaleTypeID, &row.CustomerType, &row.Status, &row.DiscountBP, &data, &calc)
	if err != nil {
		return row, err
	}
	_ = json.Unmarshal(data, &row.CustomerData)
	_ = json.Unmarshal(calc, &row.Calc)
	return row, nil
}

func canAccess(u User, row quoteRow) bool { return u.IsManager() || row.SellerID == u.ID }

func pct(bp int) string {
	s := strconv.FormatFloat(float64(bp)/100, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return strings.Replace(s, ".", ",", 1) + "%"
}

// prepare calcula o orçamento e acrescenta as validações que dependem do
// usuário e das configurações (limite de desconto, dia de vencimento).
func (a *App) prepare(ctx context.Context, q db.Querier, u User, in quoteInput, existing *quoteRow) (pricing.Result, Settings, error) {
	settings, err := loadSettings(ctx, q)
	if err != nil {
		return pricing.Result{}, settings, err
	}
	types, err := loadSaleTypes(ctx, q, in.SaleTypeID, false)
	if err != nil {
		return pricing.Result{}, settings, err
	}
	if len(types) == 0 {
		return pricing.Result{Issues: []pricing.Issue{{Message: "Escolha o tipo de venda."}}, Items: []pricing.Item{}, Charges: []pricing.ChargeLine{}, LineIDs: []int64{}}, settings, nil
	}
	st := types[0]
	charges, err := loadCharges(ctx, q, st.ID, true)
	if err != nil {
		return pricing.Result{}, settings, err
	}

	lineIDs := []int64{}
	for _, s := range in.Selections {
		lineIDs = append(lineIDs, s.LineIDs...)
	}
	labels := map[int64]string{}
	if len(lineIDs) > 0 {
		rows, err := q.Query(ctx, `select id, number from phone_lines where id = any($1)`, lineIDs)
		if err != nil {
			return pricing.Result{}, settings, err
		}
		for rows.Next() {
			var id int64
			var number string
			if err := rows.Scan(&id, &number); err != nil {
				rows.Close()
				return pricing.Result{}, settings, err
			}
			labels[id] = number
		}
		rows.Close()
	}

	input := pricing.Input{
		CustomerType: in.CustomerType, Selections: in.Selections, DiscountBP: in.DiscountBP,
		DueDay: in.DueDay, Prorata: settings.ProrataEnabled, LineLabels: labels,
	}
	var dateIssue string
	if in.ActivationDate != "" {
		if d, err := time.Parse("2006-01-02", in.ActivationDate); err == nil {
			input.ActivationDate = d
		} else {
			dateIssue = "Data de ativação inválida."
		}
	}
	res := pricing.Calculate(toPricingCatalog(st, charges), input)

	if !st.Active && (existing == nil || existing.SaleTypeID != st.ID) {
		res.Issues = append(res.Issues, pricing.Issue{Message: "Este tipo de venda está desativado."})
	}
	for _, id := range lineIDs {
		if _, ok := labels[id]; !ok {
			res.Issues = append(res.Issues, pricing.Issue{Message: "Uma das linhas escolhidas não existe mais."})
			break
		}
	}
	if dateIssue != "" {
		res.Issues = append(res.Issues, pricing.Issue{Message: dateIssue})
	}
	keepsDiscount := existing != nil && in.DiscountBP == existing.DiscountBP
	if max := u.MaxDiscount(); in.DiscountBP > max && !keepsDiscount {
		msg := "Você não tem permissão para dar desconto."
		if max > 0 {
			msg = "Seu limite de desconto é " + pct(max) + "."
		}
		res.Issues = append(res.Issues, pricing.Issue{Message: msg})
	}
	if in.DueDay != 0 && len(settings.DueDays) > 0 {
		ok := false
		for _, d := range settings.DueDays {
			ok = ok || d == in.DueDay
		}
		if !ok {
			res.Issues = append(res.Issues, pricing.Issue{Message: "Dia de vencimento não permitido."})
		}
	}
	return res, settings, nil
}

// validateCustomer limpa os dados do cliente e devolve problemas. strict exige
// os campos obrigatórios (para enviar/aprovar); sem strict, só valida formato.
func validateCustomer(fields []CustomerField, data map[string]string, strict bool) (map[string]string, string, string, []string) {
	clean := map[string]string{}
	var issues []string
	name, doc, anyDoc := "", "", ""
	for _, f := range fields {
		v := strings.TrimSpace(data[f.FieldKey])
		if v == "" {
			if strict && f.Required {
				issues = append(issues, f.Label+" é obrigatório.")
			}
			continue
		}
		switch f.FieldType {
		case "cpf":
			if !document.ValidCPF(v) {
				issues = append(issues, f.Label+" inválido.")
			}
		case "cnpj":
			if !document.ValidCNPJ(v) {
				issues = append(issues, f.Label+" inválido.")
			}
		case "email":
			if !strings.Contains(v, "@") || strings.ContainsAny(v, " ,;") {
				issues = append(issues, f.Label+" inválido.")
			}
		case "date":
			if _, err := time.Parse("2006-01-02", v); err != nil {
				issues = append(issues, f.Label+" inválida.")
			}
		case "number":
			if _, err := strconv.ParseFloat(strings.Replace(v, ",", ".", 1), 64); err != nil {
				issues = append(issues, f.Label+" deve ser um número.")
			}
		case "select":
			if len(f.Options) > 0 && !contains(f.Options, v) {
				issues = append(issues, f.Label+": opção inválida.")
			}
		}
		if len(v) > 2000 {
			v = v[:2000]
		}
		clean[f.FieldKey] = v
		if name == "" && f.FieldType != "cpf" && f.FieldType != "cnpj" {
			name = v
		}
		isMainDoc := (f.CustomerType == "pf" && f.FieldType == "cpf") || (f.CustomerType == "pj" && f.FieldType == "cnpj")
		if isMainDoc && doc == "" {
			doc = v
		}
		if anyDoc == "" && (f.FieldType == "cpf" || f.FieldType == "cnpj") {
			anyDoc = v
		}
	}
	if doc == "" {
		doc = anyDoc
	}
	return clean, name, doc, issues
}

type issuesResponse struct {
	Erro   apiError       `json:"erro"`
	Issues []string       `json:"issues"`
	Calc   pricing.Result `json:"calc"`
}

func writeIssues(w http.ResponseWriter, calc pricing.Result, issues []string) {
	msg := "Revise o orçamento."
	if len(issues) > 0 {
		msg = issues[0]
	}
	web.JSON(w, http.StatusUnprocessableEntity, issuesResponse{
		Erro: apiError{Code: "orcamento_invalido", Message: msg}, Issues: issues, Calc: calc,
	})
}

func issueMessages(res pricing.Result) []string {
	out := []string{}
	for _, i := range res.Issues {
		out = append(out, i.Message)
	}
	return out
}

func (a *App) previewQuote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		quoteInput
		QuoteID int64 `json:"quote_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	u := a.user(r)
	var existing *quoteRow
	if in.QuoteID > 0 {
		row, err := loadQuoteRow(r.Context(), a.DB, in.QuoteID, false)
		if err == nil && canAccess(u, row) {
			existing = &row
		}
	}
	res, _, err := a.prepare(r.Context(), a.DB, u, in.quoteInput, existing)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, visibleCalc(u, res))
}

func (a *App) createQuote(w http.ResponseWriter, r *http.Request) { a.saveQuote(w, r, 0) }
func (a *App) updateQuote(w http.ResponseWriter, r *http.Request) { a.saveQuote(w, r, web.PathID(r)) }

func (a *App) saveQuote(w http.ResponseWriter, r *http.Request, id int64) {
	var in quoteInput
	if !web.Decode(w, r, &in) {
		return
	}
	u := a.user(r)
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	var existing *quoteRow
	sellerID := u.ID
	if id > 0 {
		row, err := loadQuoteRow(ctx, tx, id, true)
		if err != nil || !canAccess(u, row) {
			web.Error(w, http.StatusNotFound, "nao_encontrado", "Orçamento não encontrado.")
			return
		}
		if row.Status != "rascunho" && row.Status != "enviado" {
			web.Error(w, http.StatusConflict, "orcamento_fechado", "Orçamento aprovado ou perdido não pode ser editado.")
			return
		}
		existing = &row
		sellerID = row.SellerID
	}

	res, settings, err := a.prepare(ctx, tx, u, in, existing)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	fields, err := loadCustomerFields(ctx, tx, in.CustomerType, true)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	strict := existing != nil && existing.Status == "enviado"
	data, name, doc, custIssues := validateCustomer(fields, in.CustomerData, strict)
	issues := append(issueMessages(res), custIssues...)
	if len(issues) > 0 {
		writeIssues(w, visibleCalc(u, res), issues)
		return
	}

	var activation *string
	if in.ActivationDate != "" {
		activation = &in.ActivationDate
	}
	var dueDay *int
	if in.DueDay > 0 {
		dueDay = &in.DueDay
	}
	dataJSON, _ := json.Marshal(data)
	selJSON, _ := json.Marshal(in.Selections)
	calcJSON, _ := json.Marshal(res)

	if id == 0 {
		// A cidade em que o orçamento nasce define o endereço do cabeçalho da
		// proposta. Sem cidade (admin sem cidade escolhida), usa o endereço padrão.
		var cityID *int64
		if c, cerr := a.P.Cidade(r); cerr == nil {
			cityID = &c
		} else if !errors.Is(cerr, plataforma.ErrSemCidade) {
			web.Internal(w, r, cerr)
			return
		}
		err = tx.QueryRow(ctx, `insert into quotes (seller_id, sale_type_id, customer_type, customer_name, customer_doc, customer_data,
			selections, calc, discount_bp, subtotal_monthly_cents, discount_cents, total_monthly_cents, total_once_cents, first_invoice_cents,
			activation_date, due_day, notes, valid_until, city_id)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17, current_date + $18::int, $19) returning id`,
			sellerID, in.SaleTypeID, in.CustomerType, name, doc, dataJSON, selJSON, calcJSON, res.DiscountBP, res.SubtotalMonthly,
			res.DiscountCents, res.TotalMonthly, res.TotalOnce, res.FirstInvoice, activation, dueDay, in.Notes, settings.QuoteValidityDays, cityID).Scan(&id)
		if err == nil {
			_, err = tx.Exec(ctx, `update quotes set code = 'ORC-' || to_char(created_at at time zone 'America/Sao_Paulo', 'YYYY') || '-' || lpad(id::text, 5, '0') where id=$1`, id)
		}
	} else {
		_, err = tx.Exec(ctx, `update quotes set sale_type_id=$2, customer_type=$3, customer_name=$4, customer_doc=$5, customer_data=$6,
			selections=$7, calc=$8, discount_bp=$9, subtotal_monthly_cents=$10, discount_cents=$11, total_monthly_cents=$12, total_once_cents=$13,
			first_invoice_cents=$14, activation_date=$15, due_day=$16, notes=$17, valid_until=current_date + $18::int, updated_at=now() where id=$1`,
			id, in.SaleTypeID, in.CustomerType, name, doc, dataJSON, selJSON, calcJSON, res.DiscountBP, res.SubtotalMonthly,
			res.DiscountCents, res.TotalMonthly, res.TotalOnce, res.FirstInvoice, activation, dueDay, in.Notes, settings.QuoteValidityDays)
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}

	if msg, err := reserveLines(ctx, tx, id, res.LineIDs, settings.LineReservationDays); err != nil {
		web.Internal(w, r, err)
		return
	} else if msg != "" {
		web.Error(w, http.StatusConflict, "linha_indisponivel", msg)
		return
	}

	if err := tx.Commit(ctx); err != nil {
		web.Internal(w, r, err)
		return
	}
	a.writeQuoteDetail(w, r, id)
}

// reserveLines trava as linhas escolhidas, confere disponibilidade, libera as
// que saíram do orçamento e renova a reserva das escolhidas.
func reserveLines(ctx context.Context, q db.Querier, quoteID int64, lineIDs []int64, days int) (string, error) {
	rows, err := q.Query(ctx, `select id, number, status, coalesce(quote_id, 0) from phone_lines where id = any($1) order by id for update`, lineIDs)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var id, owner int64
		var number, status string
		if err := rows.Scan(&id, &number, &status, &owner); err != nil {
			rows.Close()
			return "", err
		}
		if status != "disponivel" && !(status == "reservado" && owner == quoteID) {
			rows.Close()
			return fmt.Sprintf("A linha %s não está mais disponível. Escolha outra.", number), nil
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	if _, err := q.Exec(ctx, `update phone_lines set status='disponivel', quote_id=null, reserved_until=null
		where quote_id=$1 and status='reservado' and not (id = any($2))`, quoteID, lineIDs); err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `update phone_lines set status='reservado', quote_id=$1, reserved_until=now() + make_interval(days => $3)
		where id = any($2)`, quoteID, lineIDs, days)
	return "", err
}

func (a *App) changeQuoteStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status     string `json:"status"`
		LostReason string `json:"lost_reason"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	u := a.user(r)
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	row, err := loadQuoteRow(ctx, tx, web.PathID(r), true)
	if err != nil || !canAccess(u, row) {
		web.Error(w, http.StatusNotFound, "nao_encontrado", "Orçamento não encontrado.")
		return
	}
	if row.Status == "aprovado" || row.Status == "perdido" {
		web.Error(w, http.StatusConflict, "orcamento_fechado", "Este orçamento já foi encerrado.")
		return
	}

	requireCustomer := func() bool {
		fields, err := loadCustomerFields(ctx, tx, row.CustomerType, true)
		if err != nil {
			web.Internal(w, r, err)
			return false
		}
		if _, _, _, issues := validateCustomer(fields, row.CustomerData, true); len(issues) > 0 {
			writeIssues(w, visibleCalc(u, row.Calc), issues)
			return false
		}
		if len(row.Calc.Issues) > 0 {
			writeIssues(w, visibleCalc(u, row.Calc), issueMessages(row.Calc))
			return false
		}
		return true
	}

	switch in.Status {
	case "enviado":
		if row.Status != "rascunho" {
			web.Error(w, http.StatusConflict, "transicao_invalida", "Só rascunhos podem ser marcados como enviados.")
			return
		}
		if !requireCustomer() {
			return
		}
		_, err = tx.Exec(ctx, `update quotes set status='enviado', sent_at=now(), updated_at=now() where id=$1`, row.ID)

	case "aprovado":
		if !requireCustomer() {
			return
		}
		lineIDs := row.Calc.LineIDs
		if lineIDs == nil {
			lineIDs = []int64{}
		}
		msg, lerr := reserveLines(ctx, tx, row.ID, lineIDs, 1)
		if lerr != nil {
			web.Internal(w, r, lerr)
			return
		}
		if msg != "" {
			web.Error(w, http.StatusConflict, "linha_indisponivel", msg+" Edite o orçamento antes de aprovar.")
			return
		}
		if _, err = tx.Exec(ctx, `update phone_lines set status='vendido', reserved_until=null where quote_id=$1`, row.ID); err != nil {
			web.Internal(w, r, err)
			return
		}
		if _, err = tx.Exec(ctx, `update quotes set status='aprovado', closed_at=now(), sent_at=coalesce(sent_at, now()), updated_at=now() where id=$1`, row.ID); err != nil {
			web.Internal(w, r, err)
			return
		}
		payload, perr := buildERPPayload(ctx, tx, row.ID)
		if perr != nil {
			web.Internal(w, r, perr)
			return
		}
		raw, _ := json.Marshal(payload)
		_, err = tx.Exec(ctx, `insert into erp_outbox (quote_id, provider, event, payload) values ($1,$2,'quote.approved',$3)`, row.ID, a.ERP.Name(), raw)

	case "perdido":
		reason := strings.TrimSpace(in.LostReason)
		if reason == "" {
			web.Error(w, http.StatusBadRequest, "dados_invalidos", "Informe o motivo da perda.")
			return
		}
		if _, err = tx.Exec(ctx, `update phone_lines set status='disponivel', quote_id=null, reserved_until=null where quote_id=$1 and status='reservado'`, row.ID); err != nil {
			web.Internal(w, r, err)
			return
		}
		_, err = tx.Exec(ctx, `update quotes set status='perdido', lost_reason=$2, closed_at=now(), updated_at=now() where id=$1`, row.ID, reason)

	default:
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Status inválido.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		web.Internal(w, r, err)
		return
	}
	a.writeQuoteDetail(w, r, row.ID)
}

func buildERPPayload(ctx context.Context, q db.Querier, quoteID int64) (erp.QuotePayload, error) {
	var p erp.QuotePayload
	var data, calc []byte
	var activation *time.Time
	var dueDay *int
	err := q.QueryRow(ctx, `select q.id, q.code, u.name, st.name, st.mk_code, q.customer_type, q.customer_name, q.customer_doc, q.customer_data,
		q.calc, q.total_monthly_cents, q.total_once_cents, q.due_day, q.activation_date
		from quotes q join users u on u.id=q.seller_id join sale_types st on st.id=q.sale_type_id where q.id=$1`, quoteID).
		Scan(&p.QuoteID, &p.Code, &p.SellerName, &p.SaleType, &p.SaleTypeMK, &p.CustomerType, &p.CustomerName, &p.CustomerDoc, &data,
			&calc, &p.TotalMonthly, &p.TotalOnce, &dueDay, &activation)
	if err != nil {
		return p, err
	}
	_ = json.Unmarshal(data, &p.CustomerData)
	var res pricing.Result
	_ = json.Unmarshal(calc, &res)
	if dueDay != nil {
		p.DueDay = *dueDay
	}
	if activation != nil {
		p.ActivationDay = activation.Format("2006-01-02")
	}

	codes := map[string]string{}
	rows, err := q.Query(ctx, `select 'p' || id, mk_code from products where sale_type_id=(select sale_type_id from quotes where id=$1)
		union all select 'o' || o.id, o.mk_code from product_options o join products p on p.id=o.product_id
		where p.sale_type_id=(select sale_type_id from quotes where id=$1)`, quoteID)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return p, err
		}
		codes[k] = v
	}
	rows.Close()

	for _, it := range res.Items {
		code := codes[fmt.Sprintf("p%d", it.ProductID)]
		if it.OptionID > 0 {
			code = codes[fmt.Sprintf("o%d", it.OptionID)]
		}
		p.Items = append(p.Items, erp.PayloadItem{Name: it.Name, Detail: it.Detail, MKCode: code, Qty: it.Qty, Monthly: it.Monthly, Once: it.Once})
	}
	lrows, err := q.Query(ctx, `select number from phone_lines where quote_id=$1 order by number`, quoteID)
	if err != nil {
		return p, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var n string
		if err := lrows.Scan(&n); err != nil {
			return p, err
		}
		p.Lines = append(p.Lines, n)
	}
	return p, lrows.Err()
}

func (a *App) deleteQuote(w http.ResponseWriter, r *http.Request) {
	u := a.user(r)
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	row, err := loadQuoteRow(ctx, tx, web.PathID(r), true)
	if err != nil || !canAccess(u, row) {
		web.Error(w, http.StatusNotFound, "nao_encontrado", "Orçamento não encontrado.")
		return
	}
	if row.Status != "rascunho" {
		web.Error(w, http.StatusConflict, "transicao_invalida", "Só rascunhos podem ser excluídos. Marque como perdido.")
		return
	}
	if _, err := tx.Exec(ctx, `update phone_lines set status='disponivel', quote_id=null, reserved_until=null where quote_id=$1`, row.ID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, `delete from quotes where id=$1`, row.ID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- leitura ----------

type QuoteSummary struct {
	ID             int64      `json:"id"`
	Code           string     `json:"code"`
	Status         string     `json:"status"`
	SellerID       int64      `json:"seller_id"`
	SellerName     string     `json:"seller_name"`
	SaleTypeID     int64      `json:"sale_type_id"`
	SaleTypeName   string     `json:"sale_type_name"`
	CustomerType   string     `json:"customer_type"`
	CustomerName   string     `json:"customer_name"`
	CustomerDoc    string     `json:"customer_doc"`
	DiscountBP     int        `json:"discount_bp"`
	TotalMonthly   int64      `json:"total_monthly"`
	TotalOnce      int64      `json:"total_once"`
	FirstInvoice   int64      `json:"first_invoice"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	SentAt         *time.Time `json:"sent_at"`
	ClosedAt       *time.Time `json:"closed_at"`
	ValidUntil     *string    `json:"valid_until"`
	ActivationDate *string    `json:"activation_date"`
	DueDay         *int       `json:"due_day"`
	Notes          string     `json:"notes"`
	LostReason     string     `json:"lost_reason"`
}

const summaryColumns = `q.id, coalesce(q.code,''), q.status, q.seller_id, u.name, q.sale_type_id, st.name, q.customer_type, q.customer_name, q.customer_doc,
	q.discount_bp, q.total_monthly_cents, q.total_once_cents, q.first_invoice_cents, q.created_at, q.updated_at, q.sent_at, q.closed_at,
	to_char(q.valid_until, 'YYYY-MM-DD'), to_char(q.activation_date, 'YYYY-MM-DD'), q.due_day, q.notes, q.lost_reason`

func scanSummary(row interface{ Scan(...any) error }, s *QuoteSummary, extra ...any) error {
	dest := []any{&s.ID, &s.Code, &s.Status, &s.SellerID, &s.SellerName, &s.SaleTypeID, &s.SaleTypeName, &s.CustomerType, &s.CustomerName,
		&s.CustomerDoc, &s.DiscountBP, &s.TotalMonthly, &s.TotalOnce, &s.FirstInvoice, &s.CreatedAt, &s.UpdatedAt, &s.SentAt, &s.ClosedAt,
		&s.ValidUntil, &s.ActivationDate, &s.DueDay, &s.Notes, &s.LostReason}
	return row.Scan(append(dest, extra...)...)
}

func (a *App) listQuotes(w http.ResponseWriter, r *http.Request) {
	u := a.user(r)
	q := r.URL.Query()
	sellerID, _ := strconv.ParseInt(q.Get("seller_id"), 10, 64)
	saleTypeID, _ := strconv.ParseInt(q.Get("sale_type_id"), 10, 64)
	if !u.IsManager() {
		sellerID = u.ID
	}
	from, to, err := parseRange(q.Get("from"), q.Get("to"), false)
	if err != nil {
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Período inválido.")
		return
	}
	rows, err := a.DB.Query(r.Context(), `select `+summaryColumns+`
		from quotes q join users u on u.id=q.seller_id join sale_types st on st.id=q.sale_type_id
		where ($1 = 0 or q.seller_id = $1) and ($2 = '' or q.status = $2) and ($3 = 0 or q.sale_type_id = $3)
		  and ($4::timestamptz is null or q.created_at >= $4) and ($5::timestamptz is null or q.created_at < $5)
		  and ($6 = '' or q.customer_name ilike '%' || $6 || '%' or q.customer_doc ilike '%' || $6 || '%' or q.code ilike '%' || $6 || '%')
		order by q.created_at desc limit 500`,
		sellerID, q.Get("status"), saleTypeID, from, to, strings.TrimSpace(q.Get("q")))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []QuoteSummary{}
	for rows.Next() {
		var s QuoteSummary
		if err := scanSummary(rows, &s); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, s)
	}
	web.JSON(w, http.StatusOK, list)
}

type QuoteDetail struct {
	QuoteSummary
	CustomerData map[string]string   `json:"customer_data"`
	Selections   []pricing.Selection `json:"selections"`
	Calc         pricing.Result      `json:"calc"`
	Lines        []PhoneLine         `json:"lines"`
	ERP          []map[string]any    `json:"erp"`
	CanEdit      bool                `json:"can_edit"`
}

func (a *App) loadQuoteDetail(ctx context.Context, id int64) (QuoteDetail, error) {
	var d QuoteDetail
	var data, sel, calc []byte
	err := scanSummary(a.DB.QueryRow(ctx, `select `+summaryColumns+`, q.customer_data, q.selections, q.calc
		from quotes q join users u on u.id=q.seller_id join sale_types st on st.id=q.sale_type_id where q.id=$1`, id),
		&d.QuoteSummary, &data, &sel, &calc)
	if err != nil {
		return d, err
	}
	_ = json.Unmarshal(data, &d.CustomerData)
	_ = json.Unmarshal(sel, &d.Selections)
	_ = json.Unmarshal(calc, &d.Calc)
	if d.CustomerData == nil {
		d.CustomerData = map[string]string{}
	}
	if d.Selections == nil {
		d.Selections = []pricing.Selection{}
	}

	d.Lines = []PhoneLine{}
	ids := d.Calc.LineIDs
	if ids == nil {
		ids = []int64{}
	}
	rows, err := a.DB.Query(ctx, `select id, number, area, notes, status, quote_id, reserved_until from phone_lines where id = any($1) or quote_id=$2 order by number`, ids, id)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var l PhoneLine
		if err := rows.Scan(&l.ID, &l.Number, &l.Area, &l.Notes, &l.Status, &l.QuoteID, &l.ReservedUntil); err != nil {
			rows.Close()
			return d, err
		}
		d.Lines = append(d.Lines, l)
	}
	rows.Close()

	d.ERP = []map[string]any{}
	erows, err := a.DB.Query(ctx, `select status, attempts, last_error, external_ref, created_at, processed_at from erp_outbox where quote_id=$1 order by id`, id)
	if err != nil {
		return d, err
	}
	defer erows.Close()
	for erows.Next() {
		var status, lastErr, ref string
		var attempts int
		var created time.Time
		var processed *time.Time
		if err := erows.Scan(&status, &attempts, &lastErr, &ref, &created, &processed); err != nil {
			return d, err
		}
		d.ERP = append(d.ERP, map[string]any{"status": status, "attempts": attempts, "last_error": lastErr, "external_ref": ref, "created_at": created, "processed_at": processed})
	}
	return d, erows.Err()
}

func (a *App) writeQuoteDetail(w http.ResponseWriter, r *http.Request, id int64) {
	d, err := a.loadQuoteDetail(r.Context(), id)
	if err != nil {
		if web.IsNoRows(err) {
			web.Error(w, http.StatusNotFound, "nao_encontrado", "Orçamento não encontrado.")
			return
		}
		web.Internal(w, r, err)
		return
	}
	u := a.user(r)
	if !u.IsManager() && d.SellerID != u.ID {
		web.Error(w, http.StatusNotFound, "nao_encontrado", "Orçamento não encontrado.")
		return
	}
	d.CanEdit = d.Status == "rascunho" || d.Status == "enviado"
	d.Calc = visibleCalc(u, d.Calc)
	web.JSON(w, http.StatusOK, d)
}

func (a *App) getQuote(w http.ResponseWriter, r *http.Request) {
	a.writeQuoteDetail(w, r, web.PathID(r))
}

// parseRange converte datas YYYY-MM-DD (horário de Brasília) em [início, fim).
// Com defaultMonth, sem datas devolve o mês corrente.
func parseRange(fromStr, toStr string, defaultMonth bool) (*time.Time, *time.Time, error) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*3600)
	}
	var from, to *time.Time
	if fromStr != "" {
		t, err := time.ParseInLocation("2006-01-02", fromStr, loc)
		if err != nil {
			return nil, nil, err
		}
		from = &t
	}
	if toStr != "" {
		t, err := time.ParseInLocation("2006-01-02", toStr, loc)
		if err != nil {
			return nil, nil, err
		}
		t = t.AddDate(0, 0, 1)
		to = &t
	}
	if defaultMonth {
		now := time.Now().In(loc)
		if from == nil {
			t := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
			from = &t
		}
		if to == nil {
			t := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
			to = &t
		}
	}
	return from, to, nil
}
