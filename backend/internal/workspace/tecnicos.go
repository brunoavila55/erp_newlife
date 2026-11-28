package workspace

import (
	"net/http"
	"strings"
	"time"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type FieldTech struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Company   string     `json:"company"`
	Active    bool       `json:"active"`
	OpenVisit *int64     `json:"open_visit"`
	InSince   *time.Time `json:"in_since"`
}

// listTechs: técnicos externos do setor e quem está dentro agora.
func (a *App) listTechs(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select t.id, t.name, t.company, t.active, v.id, v.check_in
		from field_technicians t left join technician_visits v on v.technician_id=t.id and v.check_out is null
		where t.sector_id=$1 order by t.active desc, v.id is null, t.name`, a.P.Setor(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []FieldTech{}
	for rows.Next() {
		var t FieldTech
		rows.Scan(&t.ID, &t.Name, &t.Company, &t.Active, &t.OpenVisit, &t.InSince)
		list = append(list, t)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) saveTech(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string `json:"name"`
		Company string `json:"company"`
		Active  *bool  `json:"active"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(normName(in.Name), 120)
	in.Company = web.Trim(in.Company, 120)
	if in.Name == "" {
		web.BadRequest(w, "Informe o nome do técnico.")
		return
	}
	sector := a.P.Setor(r)
	id := web.PathID(r)
	var err error
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into field_technicians (sector_id, name, company) values ($1,$2,$3) returning id`, sector, in.Name, in.Company).Scan(&id)
	} else {
		active := true
		if in.Active != nil {
			active = *in.Active
		}
		var tag interface{ RowsAffected() int64 }
		tag, err = a.DB.Exec(r.Context(), `update field_technicians set name=$3, company=$4, active=$5 where id=$1 and sector_id=$2`, id, sector, in.Name, in.Company, active)
		if err == nil && tag.RowsAffected() == 0 {
			web.NotFound(w, "Técnico não encontrado.")
			return
		}
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe um técnico com esse nome no setor.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (a *App) checkIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		At    string `json:"at"`
		Notes string `json:"notes"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	at := time.Now()
	if t, err := parseTime(in.At); err == nil && t != nil {
		at = *t
	}
	if at.After(time.Now().Add(5 * time.Minute)) {
		web.BadRequest(w, "A entrada não pode ser no futuro.")
		return
	}
	var active bool
	if err := a.DB.QueryRow(r.Context(), `select active from field_technicians where id=$1 and sector_id=$2`, web.PathID(r), a.P.Setor(r)).Scan(&active); err != nil {
		web.NotFound(w, "Técnico não encontrado.")
		return
	}
	if !active {
		web.Conflict(w, "Este técnico está desativado.")
		return
	}
	var id int64
	err := a.DB.QueryRow(r.Context(), `insert into technician_visits (technician_id, check_in, notes, in_by) values ($1,$2,$3,$4) returning id`,
		web.PathID(r), at, web.Trim(in.Notes, 500), plataforma.Usuario(r).ID).Scan(&id)
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Este técnico já está com a entrada marcada. Marque a saída antes.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *App) checkOut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		At         string `json:"at"`
		Activities string `json:"activities"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	at := time.Now()
	if t, err := parseTime(in.At); err == nil && t != nil {
		at = *t
	}
	tag, err := a.DB.Exec(r.Context(), `update technician_visits v set check_out=$3, activities=case when $4='' then v.activities else $4 end, out_by=$5, updated_at=now()
		from field_technicians t where v.id=$1 and t.id=v.technician_id and t.sector_id=$2 and v.check_out is null and v.check_in <= $3`,
		web.PathID(r), a.P.Setor(r), at, web.Trim(in.Activities, 2000), plataforma.Usuario(r).ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Conflict(w, "Não foi possível marcar a saída: a entrada já foi fechada ou a saída é antes da entrada.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// editVisit: atividades e observação podem ser anotadas por qualquer um;
// horários só o admin corrige.
func (a *App) editVisit(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var in struct {
		CheckIn    string `json:"check_in"`
		CheckOut   string `json:"check_out"`
		Notes      string `json:"notes"`
		Activities string `json:"activities"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	id, sector := web.PathID(r), a.P.Setor(r)
	var cin time.Time
	var cout *time.Time
	if err := a.DB.QueryRow(r.Context(), `select v.check_in, v.check_out from technician_visits v join field_technicians t on t.id=v.technician_id
		where v.id=$1 and t.sector_id=$2`, id, sector).Scan(&cin, &cout); err != nil {
		web.NotFound(w, "Registro não encontrado.")
		return
	}
	if u.IsAdmin() {
		if t, err := parseTime(in.CheckIn); err == nil && t != nil {
			cin = *t
		}
		if in.CheckOut != "" {
			if t, err := parseTime(in.CheckOut); err == nil && t != nil {
				cout = t
			}
		}
		if cout != nil && cout.Before(cin) {
			web.BadRequest(w, "A saída não pode ser antes da entrada.")
			return
		}
	}
	if _, err := a.DB.Exec(r.Context(), `update technician_visits set check_in=$2, check_out=$3, notes=$4, activities=$5, updated_at=now() where id=$1`,
		id, cin, cout, web.Trim(in.Notes, 500), web.Trim(in.Activities, 2000)); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) deleteVisit(w http.ResponseWriter, r *http.Request) {
	tag, err := a.DB.Exec(r.Context(), `delete from technician_visits v using field_technicians t where v.id=$1 and t.id=v.technician_id and t.sector_id=$2`,
		web.PathID(r), a.P.Setor(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.NotFound(w, "Registro não encontrado.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type Visit struct {
	ID           int64      `json:"id"`
	TechnicianID int64      `json:"technician_id"`
	Technician   string     `json:"technician"`
	Company      string     `json:"company"`
	CheckIn      time.Time  `json:"check_in"`
	CheckOut     *time.Time `json:"check_out"`
	Notes        string     `json:"notes"`
	Activities   string     `json:"activities"`
	InBy         string     `json:"in_by"`
	OutBy        string     `json:"out_by"`
	Minutes      *int       `json:"minutes"`
}

// listVisits: registros de entrada e saída no período, com o total por técnico.
func (a *App) listVisits(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, err1 := time.ParseInLocation(dayFmt, q.Get("de"), saoPaulo)
	to, err2 := time.ParseInLocation(dayFmt, q.Get("ate"), saoPaulo)
	if err1 != nil || err2 != nil || to.Before(from) {
		web.BadRequest(w, "Período inválido.")
		return
	}
	to = to.AddDate(0, 0, 1)
	where := []string{"t.sector_id=$1", "v.check_in >= $2", "v.check_in < $3"}
	args := []any{a.P.Setor(r), from, to}
	if id := web.QueryInt(r, "tecnico", 0); id > 0 {
		args = append(args, id)
		where = append(where, "v.technician_id=$4")
	}
	rows, err := a.DB.Query(r.Context(), `select v.id, v.technician_id, t.name, t.company, v.check_in, v.check_out, v.notes, v.activities,
		ui.name, coalesce(uo.name,''), (extract(epoch from (v.check_out - v.check_in)) / 60)::int
		from technician_visits v join field_technicians t on t.id=v.technician_id join users ui on ui.id=v.in_by left join users uo on uo.id=v.out_by
		where `+strings.Join(where, " and ")+` order by v.check_in desc limit 2000`, args...)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Visit{}
	type total struct {
		TechnicianID int64  `json:"technician_id"`
		Technician   string `json:"technician"`
		Company      string `json:"company"`
		Visits       int    `json:"visits"`
		Minutes      int    `json:"minutes"`
		Open         int    `json:"open"`
	}
	totals := map[int64]*total{}
	order := []int64{}
	for rows.Next() {
		var v Visit
		if err := rows.Scan(&v.ID, &v.TechnicianID, &v.Technician, &v.Company, &v.CheckIn, &v.CheckOut, &v.Notes, &v.Activities, &v.InBy, &v.OutBy, &v.Minutes); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, v)
		t := totals[v.TechnicianID]
		if t == nil {
			t = &total{TechnicianID: v.TechnicianID, Technician: v.Technician, Company: v.Company}
			totals[v.TechnicianID] = t
			order = append(order, v.TechnicianID)
		}
		t.Visits++
		if v.Minutes != nil {
			t.Minutes += *v.Minutes
		} else {
			t.Open++
		}
	}
	report := []total{}
	for _, id := range order {
		report = append(report, *totals[id])
	}
	web.JSON(w, http.StatusOK, map[string]any{"visits": list, "report": report})
}
