package workspace

import (
	"net/http"
	"time"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

// dashboard monta o painel inicial com o que pede atenção, só dos módulos
// liberados para a pessoa: avisos, tarefas, tickets, agenda, plantão de hoje,
// técnicos presentes e os números do estoque e do comercial.
func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	ctx := r.Context()
	sector := a.P.Setor(r)
	can := func(m string) bool {
		cfg, err := a.P.Modulo(ctx, u, m)
		return err == nil && cfg.Enabled
	}
	out := map[string]any{}

	if can(modulos.Avisos) {
		list, err := a.notices(r, sector, false)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		out["notices"] = list
	}
	if can(modulos.Tarefas) {
		rows, err := a.DB.Query(ctx, `select `+taskCols+taskFrom+`where t.sector_id=$1 and t.status <> 'concluida' and t.assignee_id=$2
			order by t.due_at nulls last, case t.priority when 'alta' then 0 when 'media' then 1 else 2 end limit 8`, sector, u.ID)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		tasks := []Task{}
		for rows.Next() {
			t, err := scanTask(rows, u)
			if err == nil {
				tasks = append(tasks, t)
			}
		}
		rows.Close()
		var open, overdue int
		a.DB.QueryRow(ctx, `select count(*), count(*) filter (where due_at < now()) from tasks
			where sector_id=$1 and status <> 'concluida' and assignee_id=$2`, sector, u.ID).Scan(&open, &overdue)
		out["tasks"] = map[string]any{"items": tasks, "open": open, "overdue": overdue}
	}
	if can(modulos.Tickets) {
		rows, err := a.DB.Query(ctx, `select `+ticketCols+ticketFrom+`where k.sector_id=$1 and k.status='aberto' order by k.created_at desc limit 5`, sector)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		tickets := []Ticket{}
		for rows.Next() {
			if k, err := scanTicket(rows); err == nil {
				tickets = append(tickets, k)
			}
		}
		rows.Close()
		var open int
		a.DB.QueryRow(ctx, `select count(*) from tickets where sector_id=$1 and status='aberto'`, sector).Scan(&open)
		out["tickets"] = map[string]any{"items": tickets, "open": open}
	}
	if can(modulos.Calendario) {
		now := time.Now().In(saoPaulo)
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, saoPaulo)
		end := start.AddDate(0, 0, 7)
		rows, err := a.DB.Query(ctx, `select e.id, e.title, e.description, e.starts_at, e.ends_at, e.all_day, e.recurrence,
			to_char(e.recurrence_until, 'YYYY-MM-DD'), e.created_by, u.name from events e join users u on u.id=e.created_by
			where e.sector_id=$1 and e.starts_at <= $3 and (e.ends_at >= $2 or (e.recurrence <> 'nenhuma' and (e.recurrence_until is null or e.recurrence_until >= $2::date)))`,
			sector, start, end)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		events := []Event{}
		for rows.Next() {
			var e Event
			rows.Scan(&e.ID, &e.Title, &e.Description, &e.StartsAt, &e.EndsAt, &e.AllDay, &e.Recurrence, &e.RecurrenceUntil, &e.CreatedBy, &e.CreatedName)
			e.Participants = []person{}
			events = append(events, expand(e, start, end)...)
		}
		rows.Close()
		sortEvents(events)
		if len(events) > 8 {
			events = events[:8]
		}
		out["agenda"] = events
	}
	if can(modulos.Plantao) {
		today := todaySP()
		list, err := a.shiftsBetween(ctx, sector, today, today)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		onDuty := []Shift{}
		for _, s := range list {
			if s.StartDate <= today.Format(dayFmt) && s.EndDate >= today.Format(dayFmt) {
				onDuty = append(onDuty, s)
			}
		}
		out["oncall"] = map[string]any{"today": onDuty, "is_internal_day": internalDay(today)}
	}
	if can(modulos.Tecnicos) {
		var inside int
		a.DB.QueryRow(ctx, `select count(*) from technician_visits v join field_technicians t on t.id=v.technician_id
			where t.sector_id=$1 and v.check_out is null`, sector).Scan(&inside)
		out["techs_inside"] = inside
	}
	if can(modulos.Estoque) {
		st := map[string]int{}
		if u.Has(modulos.FuncTecnico) {
			var items, photos int
			a.DB.QueryRow(ctx, `select (select count(*) from stock_items where technician_id=$1),
				(select count(*) from captures where technician_id=$1 and status not in ('IDENTIFICADA','DESCARTADA'))`, u.ID).Scan(&items, &photos)
			st["with_me"], st["photos_pending"] = items, photos
		}
		if u.HasAny(modulos.FuncEstoquista) && u.CityID != nil {
			var batches int
			a.DB.QueryRow(ctx, `select count(*) from delivery_batches where city_id=$1 and status in ('ENVIADO','CONFERINDO')`, *u.CityID).Scan(&batches)
			st["batches_waiting"] = batches
		}
		if u.IsAdmin() {
			var review int
			a.DB.QueryRow(ctx, `select count(*) from captures where status in ('REVISAR','OCR_FALHOU')`).Scan(&review)
			st["photos_to_review"] = review
		}
		out["stock"] = st
	}
	if can(modulos.Comercial) && u.HasAny(modulos.FuncVendedor, modulos.FuncGerenteCom) {
		var drafts, sent int
		q := `select count(*) filter (where status='rascunho'), count(*) filter (where status='enviado') from quotes`
		if !u.IsAdmin() && !u.Has(modulos.FuncGerenteCom) {
			q += ` where seller_id=$1`
			a.DB.QueryRow(ctx, q, u.ID).Scan(&drafts, &sent)
		} else {
			a.DB.QueryRow(ctx, q).Scan(&drafts, &sent)
		}
		out["sales"] = map[string]int{"drafts": drafts, "sent": sent}
	}
	web.JSON(w, http.StatusOK, out)
}

func sortEvents(e []Event) {
	for i := 1; i < len(e); i++ {
		for j := i; j > 0 && e[j].StartsAt.Before(e[j-1].StartsAt); j-- {
			e[j], e[j-1] = e[j-1], e[j]
		}
	}
}
