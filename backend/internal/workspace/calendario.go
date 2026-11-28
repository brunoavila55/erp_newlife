package workspace

import (
	"net/http"
	"slices"
	"time"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Event struct {
	ID              int64     `json:"id"`
	OccurrenceKey   string    `json:"key"`
	Title           string    `json:"title"`
	Description     string    `json:"description"`
	StartsAt        time.Time `json:"starts_at"`
	EndsAt          time.Time `json:"ends_at"`
	AllDay          bool      `json:"all_day"`
	Recurrence      string    `json:"recurrence"`
	RecurrenceUntil *string   `json:"recurrence_until"`
	CreatedBy       int64     `json:"created_by"`
	CreatedName     string    `json:"created_name"`
	Participants    []person  `json:"participants"`
	CanEdit         bool      `json:"can_edit"`
}

// listEvents devolve as ocorrências entre de e ate (eventos recorrentes são
// expandidos). Período máximo de 400 dias.
func (a *App) listEvents(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	from, err1 := time.Parse(time.RFC3339, r.URL.Query().Get("de"))
	to, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("ate"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 400*24*time.Hour {
		web.BadRequest(w, "Período inválido.")
		return
	}
	rows, err := a.DB.Query(r.Context(), `select e.id, e.title, e.description, e.starts_at, e.ends_at, e.all_day, e.recurrence,
		to_char(e.recurrence_until, 'YYYY-MM-DD'), e.created_by, u.name
		from events e join users u on u.id=e.created_by
		where e.sector_id=$1 and e.starts_at <= $3
		  and (e.ends_at >= $2 or (e.recurrence <> 'nenhuma' and (e.recurrence_until is null or e.recurrence_until >= $2::date)))
		order by e.starts_at`, a.P.Setor(r), from, to)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	var base []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Title, &e.Description, &e.StartsAt, &e.EndsAt, &e.AllDay, &e.Recurrence, &e.RecurrenceUntil, &e.CreatedBy, &e.CreatedName); err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		e.CanEdit = u.IsAdmin() || e.CreatedBy == u.ID
		e.Participants = []person{}
		base = append(base, e)
	}
	rows.Close()
	if len(base) > 0 {
		ids := make([]int64, len(base))
		for i, e := range base {
			ids[i] = e.ID
		}
		prow, err := a.DB.Query(r.Context(), `select p.event_id, u.id, u.name from event_participants p join users u on u.id=p.user_id
			where p.event_id = any($1) order by u.name`, ids)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		for prow.Next() {
			var eid int64
			var p person
			prow.Scan(&eid, &p.ID, &p.Name)
			for i := range base {
				if base[i].ID == eid {
					base[i].Participants = append(base[i].Participants, p)
				}
			}
		}
		prow.Close()
	}
	out := []Event{}
	for _, e := range base {
		out = append(out, expand(e, from, to)...)
	}
	slices.SortFunc(out, func(x, y Event) int { return x.StartsAt.Compare(y.StartsAt) })
	web.JSON(w, http.StatusOK, out)
}

// expand gera as ocorrências de um evento dentro do período.
func expand(e Event, from, to time.Time) []Event {
	dur := e.EndsAt.Sub(e.StartsAt)
	var until time.Time
	if e.RecurrenceUntil != nil {
		until, _ = time.ParseInLocation("2006-01-02", *e.RecurrenceUntil, saoPaulo)
		until = until.Add(24*time.Hour - time.Second)
	}
	out := []Event{}
	start := e.StartsAt
	for i := 0; i < 1000; i++ {
		end := start.Add(dur)
		if start.After(to) || (!until.IsZero() && start.After(until)) {
			break
		}
		if !end.Before(from) {
			occ := e
			occ.StartsAt, occ.EndsAt = start, end
			occ.OccurrenceKey = web.Itoa(e.ID) + "-" + start.Format("20060102")
			out = append(out, occ)
		}
		switch e.Recurrence {
		case "semanal":
			start = start.AddDate(0, 0, 7)
		case "mensal":
			start = e.StartsAt.AddDate(0, i+1, 0)
		default:
			return out
		}
	}
	return out
}

func (a *App) saveEvent(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var in struct {
		Title           string  `json:"title"`
		Description     string  `json:"description"`
		StartsAt        string  `json:"starts_at"`
		EndsAt          string  `json:"ends_at"`
		AllDay          bool    `json:"all_day"`
		Recurrence      string  `json:"recurrence"`
		RecurrenceUntil string  `json:"recurrence_until"`
		Participants    []int64 `json:"participants"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Title = web.Trim(in.Title, 200)
	in.Description = web.Trim(in.Description, 4000)
	start, err1 := time.Parse(time.RFC3339, in.StartsAt)
	end, err2 := time.Parse(time.RFC3339, in.EndsAt)
	switch {
	case in.Title == "":
		web.BadRequest(w, "Informe o título.")
		return
	case err1 != nil || err2 != nil:
		web.BadRequest(w, "Data ou hora inválida.")
		return
	case end.Before(start):
		web.BadRequest(w, "O fim não pode ser antes do início.")
		return
	}
	if in.Recurrence == "" {
		in.Recurrence = "nenhuma"
	}
	if !slices.Contains([]string{"nenhuma", "semanal", "mensal"}, in.Recurrence) {
		web.BadRequest(w, "Recorrência inválida.")
		return
	}
	var until *string
	if in.Recurrence != "nenhuma" && in.RecurrenceUntil != "" {
		if _, err := time.Parse("2006-01-02", in.RecurrenceUntil); err != nil {
			web.BadRequest(w, "Data final da repetição inválida.")
			return
		}
		until = &in.RecurrenceUntil
	}
	sector := a.P.Setor(r)
	for _, p := range in.Participants {
		if !a.inSector(r, p, sector) {
			web.BadRequest(w, "Os participantes precisam ser do setor.")
			return
		}
	}
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	id := web.PathID(r)
	if id == 0 {
		err = tx.QueryRow(r.Context(), `insert into events (sector_id, title, description, starts_at, ends_at, all_day, recurrence, recurrence_until, created_by)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9) returning id`, sector, in.Title, in.Description, start, end, in.AllDay, in.Recurrence, until, u.ID).Scan(&id)
	} else {
		var author int64
		if err := tx.QueryRow(r.Context(), `select created_by from events where id=$1 and sector_id=$2`, id, sector).Scan(&author); err != nil {
			web.NotFound(w, "Evento não encontrado.")
			return
		}
		if author != u.ID && !u.IsAdmin() {
			web.Forbidden(w, "Só quem criou o evento ou um admin pode editar.")
			return
		}
		_, err = tx.Exec(r.Context(), `update events set title=$2, description=$3, starts_at=$4, ends_at=$5, all_day=$6, recurrence=$7, recurrence_until=$8,
			updated_at=now() where id=$1`, id, in.Title, in.Description, start, end, in.AllDay, in.Recurrence, until)
		if err == nil {
			_, err = tx.Exec(r.Context(), `delete from event_participants where event_id=$1`, id)
		}
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for _, p := range in.Participants {
		if _, err := tx.Exec(r.Context(), `insert into event_participants (event_id, user_id) values ($1,$2) on conflict do nothing`, id, p); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (a *App) deleteEvent(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var author int64
	if err := a.DB.QueryRow(r.Context(), `select created_by from events where id=$1 and sector_id=$2`, web.PathID(r), a.P.Setor(r)).Scan(&author); err != nil {
		web.NotFound(w, "Evento não encontrado.")
		return
	}
	if author != u.ID && !u.IsAdmin() {
		web.Forbidden(w, "Só quem criou o evento ou um admin pode excluir.")
		return
	}
	a.DB.Exec(r.Context(), `delete from events where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
