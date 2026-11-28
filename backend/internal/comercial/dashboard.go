package comercial

import (
	"net/http"
	"strconv"
	"time"

	"newlife-erp/internal/erp"
	"newlife-erp/internal/web"
)

// dashboard: contagens de funil usam a data de criação do orçamento; vendas
// (aprovados) e perdas usam a data de fechamento. Vendedor só vê os próprios.
func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	u := a.user(r)
	q := r.URL.Query()
	sellerID, _ := strconv.ParseInt(q.Get("seller_id"), 10, 64)
	if !u.IsManager() {
		sellerID = u.ID
	}
	from, to, err := parseRange(q.Get("from"), q.Get("to"), true)
	if err != nil || !from.Before(*to) || to.Sub(*from) > 400*24*time.Hour {
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Período inválido (máximo de 400 dias).")
		return
	}
	ctx := r.Context()

	type kpis struct {
		Created         int   `json:"created"`
		Drafts          int   `json:"drafts"`
		Sent            int   `json:"sent"`
		Won             int   `json:"won"`
		Lost            int   `json:"lost"`
		WonMonthly      int64 `json:"won_monthly"`
		WonOnce         int64 `json:"won_once"`
		AvgTicket       int64 `json:"avg_ticket"`
		AvgDiscountBP   int   `json:"avg_discount_bp"`
		PipelineMonthly int64 `json:"pipeline_monthly"`
		ConversionBP    int   `json:"conversion_bp"`
	}
	var k kpis
	err = a.DB.QueryRow(ctx, `select
		count(*) filter (where created_at >= $1 and created_at < $2),
		count(*) filter (where created_at >= $1 and created_at < $2 and status = 'rascunho'),
		count(*) filter (where created_at >= $1 and created_at < $2 and status = 'enviado'),
		count(*) filter (where status = 'aprovado' and closed_at >= $1 and closed_at < $2),
		count(*) filter (where status = 'perdido' and closed_at >= $1 and closed_at < $2),
		coalesce(sum(total_monthly_cents) filter (where status = 'aprovado' and closed_at >= $1 and closed_at < $2), 0),
		coalesce(sum(total_once_cents) filter (where status = 'aprovado' and closed_at >= $1 and closed_at < $2), 0),
		coalesce(avg(total_monthly_cents) filter (where status = 'aprovado' and closed_at >= $1 and closed_at < $2), 0)::bigint,
		coalesce(avg(discount_bp) filter (where status = 'aprovado' and closed_at >= $1 and closed_at < $2), 0)::int,
		coalesce(sum(total_monthly_cents) filter (where status in ('rascunho','enviado')), 0)
		from quotes where ($3 = 0 or seller_id = $3)`, from, to, sellerID).
		Scan(&k.Created, &k.Drafts, &k.Sent, &k.Won, &k.Lost, &k.WonMonthly, &k.WonOnce, &k.AvgTicket, &k.AvgDiscountBP, &k.PipelineMonthly)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if k.Won+k.Lost > 0 {
		k.ConversionBP = k.Won * 10000 / (k.Won + k.Lost)
	}

	type sellerRow struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		Created       int    `json:"created"`
		Open          int    `json:"open"`
		Won           int    `json:"won"`
		Lost          int    `json:"lost"`
		WonMonthly    int64  `json:"won_monthly"`
		WonOnce       int64  `json:"won_once"`
		AvgTicket     int64  `json:"avg_ticket"`
		AvgDiscountBP int    `json:"avg_discount_bp"`
		ConversionBP  int    `json:"conversion_bp"`
	}
	sellers := []sellerRow{}
	rows, err := a.DB.Query(ctx, `select u.id, u.name,
		count(q.*) filter (where q.created_at >= $1 and q.created_at < $2),
		count(q.*) filter (where q.status in ('rascunho','enviado')),
		count(q.*) filter (where q.status = 'aprovado' and q.closed_at >= $1 and q.closed_at < $2),
		count(q.*) filter (where q.status = 'perdido' and q.closed_at >= $1 and q.closed_at < $2),
		coalesce(sum(q.total_monthly_cents) filter (where q.status = 'aprovado' and q.closed_at >= $1 and q.closed_at < $2), 0),
		coalesce(sum(q.total_once_cents) filter (where q.status = 'aprovado' and q.closed_at >= $1 and q.closed_at < $2), 0),
		coalesce(avg(q.total_monthly_cents) filter (where q.status = 'aprovado' and q.closed_at >= $1 and q.closed_at < $2), 0)::bigint,
		coalesce(avg(q.discount_bp) filter (where q.status = 'aprovado' and q.closed_at >= $1 and q.closed_at < $2), 0)::int
		from users u left join quotes q on q.seller_id = u.id
		where ($3 = 0 or u.id = $3) and ('vendedor' = any(u.functions) or q.id is not null)
		group by u.id, u.name
		having u.id in (select id from users where active and deleted_at is null) or count(q.*) > 0
		order by 7 desc, 5 desc, u.name`, from, to, sellerID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var s sellerRow
		if err := rows.Scan(&s.ID, &s.Name, &s.Created, &s.Open, &s.Won, &s.Lost, &s.WonMonthly, &s.WonOnce, &s.AvgTicket, &s.AvgDiscountBP); err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		if s.Won+s.Lost > 0 {
			s.ConversionBP = s.Won * 10000 / (s.Won + s.Lost)
		}
		sellers = append(sellers, s)
	}
	rows.Close()

	type dayRow struct {
		Day        string `json:"day"`
		Created    int    `json:"created"`
		Won        int    `json:"won"`
		WonMonthly int64  `json:"won_monthly"`
	}
	series := []dayRow{}
	rows, err = a.DB.Query(ctx, `with days as (
			select generate_series(($1::timestamptz at time zone 'America/Sao_Paulo')::date,
			                       ($2::timestamptz at time zone 'America/Sao_Paulo')::date - 1, interval '1 day')::date as d
		), c as (
			select (created_at at time zone 'America/Sao_Paulo')::date as d, count(*) as n
			from quotes where created_at >= $1 and created_at < $2 and ($3 = 0 or seller_id = $3) group by 1
		), wn as (
			select (closed_at at time zone 'America/Sao_Paulo')::date as d, count(*) as n, sum(total_monthly_cents) as m
			from quotes where status = 'aprovado' and closed_at >= $1 and closed_at < $2 and ($3 = 0 or seller_id = $3) group by 1
		)
		select to_char(days.d, 'YYYY-MM-DD'), coalesce(c.n, 0), coalesce(wn.n, 0), coalesce(wn.m, 0)
		from days left join c on c.d = days.d left join wn on wn.d = days.d order by days.d`, from, to, sellerID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var d dayRow
		if err := rows.Scan(&d.Day, &d.Created, &d.Won, &d.WonMonthly); err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		series = append(series, d)
	}
	rows.Close()

	type typeRow struct {
		Name       string `json:"name"`
		Won        int    `json:"won"`
		WonMonthly int64  `json:"won_monthly"`
	}
	byType := []typeRow{}
	rows, err = a.DB.Query(ctx, `select st.name, count(*), coalesce(sum(q.total_monthly_cents), 0)
		from quotes q join sale_types st on st.id = q.sale_type_id
		where q.status = 'aprovado' and q.closed_at >= $1 and q.closed_at < $2 and ($3 = 0 or q.seller_id = $3)
		group by st.name order by 3 desc`, from, to, sellerID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var t typeRow
		if err := rows.Scan(&t.Name, &t.Won, &t.WonMonthly); err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		byType = append(byType, t)
	}
	rows.Close()

	type reasonRow struct {
		Reason string `json:"reason"`
		Count  int    `json:"count"`
	}
	reasons := []reasonRow{}
	rows, err = a.DB.Query(ctx, `select lost_reason, count(*) from quotes
		where status = 'perdido' and closed_at >= $1 and closed_at < $2 and ($3 = 0 or seller_id = $3)
		group by lost_reason order by 2 desc limit 8`, from, to, sellerID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var rr reasonRow
		if err := rows.Scan(&rr.Reason, &rr.Count); err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		reasons = append(reasons, rr)
	}
	rows.Close()

	lines := map[string]int{"disponivel": 0, "reservado": 0, "vendido": 0, "inativo": 0}
	rows, err = a.DB.Query(ctx, `select status, count(*) from phone_lines group by status`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		lines[s] = n
	}
	rows.Close()

	web.JSON(w, http.StatusOK, map[string]any{
		"from":         from.Format("2006-01-02"),
		"to":           to.AddDate(0, 0, -1).Format("2006-01-02"),
		"kpis":         k,
		"sellers":      sellers,
		"series":       series,
		"by_sale_type": byType,
		"lost_reasons": reasons,
		"lines":        lines,
	})
}

// ---------- integração ERP ----------

func (a *App) erpStatus(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select o.id, o.quote_id, coalesce(q.code,''), o.event, o.status, o.attempts, o.last_error, o.external_ref, o.created_at, o.processed_at
		from erp_outbox o join quotes q on q.id = o.quote_id order by o.id desc limit 100`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type item struct {
		ID          int64      `json:"id"`
		QuoteID     int64      `json:"quote_id"`
		QuoteCode   string     `json:"quote_code"`
		Event       string     `json:"event"`
		Status      string     `json:"status"`
		Attempts    int        `json:"attempts"`
		LastError   string     `json:"last_error"`
		ExternalRef string     `json:"external_ref"`
		CreatedAt   time.Time  `json:"created_at"`
		ProcessedAt *time.Time `json:"processed_at"`
	}
	list := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.ID, &it.QuoteID, &it.QuoteCode, &it.Event, &it.Status, &it.Attempts, &it.LastError, &it.ExternalRef, &it.CreatedAt, &it.ProcessedAt); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, it)
	}
	web.JSON(w, http.StatusOK, map[string]any{"status": a.ERP.Status(), "outbox": list})
}

func (a *App) erpTest(w http.ResponseWriter, r *http.Request) {
	if err := a.ERP.Check(r.Context()); err != nil {
		web.JSON(w, http.StatusOK, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	web.JSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Autenticação no MK funcionando."})
}

func (a *App) erpRetry(w http.ResponseWriter, r *http.Request) {
	tag, err := a.DB.Exec(r.Context(), `update erp_outbox set status='pendente', attempts=0, last_error='' where id=$1 and status='erro'`, web.PathID(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Error(w, http.StatusConflict, "transicao_invalida", "Só eventos com erro podem ser reenviados.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

var _ erp.Provider = erp.Noop{}
