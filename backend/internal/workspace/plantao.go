package workspace

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

const (
	dayFmt      = "2006-01-02"
	maxRotation = 104
	maxSpanDays = 731
	maxRestDays = 7
	kindInterno = "interno"
	kindNoturno = "noturno"
	kindDomingo = "domingo"
)

var periodName = map[string]string{"manha": "manhã", "tarde": "tarde"}

// ---------- feriados ----------

type Holiday struct {
	Day  string `json:"day"`
	Name string `json:"name"`
}

// Feriados cobertos pelo plantão interno (além dos domingos): os nacionais,
// a Sexta-feira Santa e o 20 de setembro do RS. Carnaval, Corpus Christi e
// feriados municipais ficam de fora.
var fixedHolidays = []struct {
	m    time.Month
	d    int
	name string
}{
	{time.January, 1, "Confraternização Universal"},
	{time.April, 21, "Tiradentes"},
	{time.May, 1, "Dia do Trabalho"},
	{time.September, 7, "Independência"},
	{time.September, 20, "Revolução Farroupilha"},
	{time.October, 12, "Nossa Senhora Aparecida"},
	{time.November, 2, "Finados"},
	{time.November, 15, "Proclamação da República"},
	{time.November, 20, "Consciência Negra"},
	{time.December, 25, "Natal"},
}

// easter: domingo de Páscoa (algoritmo de Meeus/Jones/Butcher).
func easter(y int) time.Time {
	a := y % 19
	b, c := y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func holidaysOf(y int) map[time.Time]string {
	res := map[time.Time]string{}
	for _, f := range fixedHolidays {
		res[time.Date(y, f.m, f.d, 0, 0, 0, 0, time.UTC)] = f.name
	}
	res[easter(y).AddDate(0, 0, -2)] = "Sexta-feira Santa"
	return res
}

func isHoliday(d time.Time) bool { _, ok := holidaysOf(d.Year())[d]; return ok }

// internalDay: o plantão interno é aos domingos e feriados.
func internalDay(d time.Time) bool { return d.Weekday() == time.Sunday || isHoliday(d) }

func holidaysBetween(from, to time.Time) []Holiday {
	res := []Holiday{}
	for y := from.Year(); y <= to.Year(); y++ {
		for d, n := range holidaysOf(y) {
			if !d.Before(from) && !d.After(to) {
				res = append(res, Holiday{d.Format(dayFmt), n})
			}
		}
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Day < res[j].Day })
	return res
}

// rotationDay: os dias em que a escala acontece (nil = todo dia, no noturno).
func rotationDay(kind string) func(time.Time) bool {
	switch kind {
	case kindDomingo:
		return func(d time.Time) bool { return d.Weekday() == time.Sunday }
	case kindInterno:
		return internalDay
	}
	return nil
}

func rotationStarts(start time.Time, daysPerShift, shifts int, day func(time.Time) bool) []time.Time {
	res := make([]time.Time, 0, shifts)
	for d := start; len(res) < shifts; {
		if day == nil {
			res = append(res, d)
			d = d.AddDate(0, 0, daysPerShift)
			continue
		}
		if day(d) {
			res = append(res, d)
		}
		d = d.AddDate(0, 0, 1)
	}
	return res
}

// ---------- turnos ----------

type Shift struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	CityID    *int64  `json:"city_id"`
	City      string  `json:"city"`
	Period    *string `json:"period"`
	StartDate string  `json:"start_date"`
	EndDate   string  `json:"end_date"`
	RestStart *string `json:"rest_start"`
	RestEnd   *string `json:"rest_end"`
	Notes     string  `json:"notes"`
}

type shift struct {
	name, kind, period, notes string
	cityID                    *int64
	start, end                time.Time
	restStart, restEnd        time.Time
}

func (s shift) hasRest() bool { return !s.restStart.IsZero() }

func parseDay(s, field string) (time.Time, error) {
	t, err := time.Parse(dayFmt, s)
	if err != nil {
		return t, fmt.Errorf("%s inválido", field)
	}
	return t, nil
}

func normName(n string) string { return strings.Join(strings.Fields(n), " ") }

func shortDay(t time.Time) string { return t.Format("02/01") }

func (a *App) label(ctx context.Context, kind string, cityID *int64, period string) string {
	switch kind {
	case kindNoturno, kindDomingo:
		var city string
		if cityID != nil {
			a.DB.QueryRow(ctx, `select name from cities where id=$1`, *cityID).Scan(&city)
		}
		return map[string]string{kindNoturno: "plantão noturno", kindDomingo: "plantão de domingo"}[kind] + " de " + city
	}
	return "plantão interno da " + periodName[period]
}

func (a *App) validateKind(ctx context.Context, kind string, cityID *int64, period string) error {
	switch kind {
	case kindInterno:
		if cityID != nil {
			return errors.New("O plantão interno não tem cidade.")
		}
		if periodName[period] == "" {
			return errors.New("Escolha o período do plantão interno (manhã ou tarde).")
		}
	case kindNoturno, kindDomingo:
		if period != "" {
			return errors.New("Só o plantão interno tem período.")
		}
		var ok bool
		if cityID != nil {
			a.DB.QueryRow(ctx, `select exists(select 1 from cities where id=$1 and active)`, *cityID).Scan(&ok)
		}
		if !ok {
			return errors.New("Escolha a cidade do plantão.")
		}
	default:
		return errors.New("Tipo de plantão inválido.")
	}
	return nil
}

type shiftInput struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	CityID    *int64 `json:"city_id"`
	Period    string `json:"period"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	RestStart string `json:"rest_start"`
	RestEnd   string `json:"rest_end"`
	Notes     string `json:"notes"`
}

func (a *App) validateShift(ctx context.Context, in shiftInput) (shift, error) {
	var s shift
	var err error
	if in.Kind == kindInterno {
		in.CityID = nil
	} else {
		in.Period = ""
	}
	if err = a.validateKind(ctx, in.Kind, in.CityID, in.Period); err != nil {
		return s, err
	}
	s.kind, s.cityID, s.period = in.Kind, in.CityID, in.Period
	if s.name = web.Trim(normName(in.Name), 80); s.name == "" {
		return s, errors.New("Informe quem fica de plantão.")
	}
	if s.start, err = parseDay(in.StartDate, "Primeiro dia"); err != nil {
		return s, err
	}
	s.end = s.start
	if in.EndDate != "" {
		if s.end, err = parseDay(in.EndDate, "Último dia"); err != nil {
			return s, err
		}
	}
	if s.end.Before(s.start) {
		return s, errors.New("O último dia não pode ser antes do primeiro.")
	}
	if s.end.Sub(s.start) > maxSpanDays*24*time.Hour {
		return s, errors.New("Um turno não pode passar de 2 anos.")
	}
	s.notes = web.Trim(in.Notes, 300)
	if in.RestStart == "" {
		return s, nil
	}
	if s.restStart, err = parseDay(in.RestStart, "Primeiro dia de folga"); err != nil {
		return s, err
	}
	s.restEnd = s.restStart
	if in.RestEnd != "" {
		if s.restEnd, err = parseDay(in.RestEnd, "Último dia de folga"); err != nil {
			return s, err
		}
	}
	if s.restEnd.Before(s.restStart) {
		return s, errors.New("O último dia de folga não pode ser antes do primeiro.")
	}
	if s.restEnd.Sub(s.restStart) >= maxRestDays*24*time.Hour {
		return s, fmt.Errorf("A folga pode ter no máximo %d dias.", maxRestDays)
	}
	if !s.restEnd.Before(s.start) && !s.restStart.After(s.end) {
		return s, errors.New("A folga não pode cair nos dias do próprio turno.")
	}
	return s, nil
}

var errConflict = errors.New("conflito de escala")

func nullDate(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// checkShift barra turno do mesmo tipo e período sobreposto para a mesma
// pessoa (mesmo em outra cidade) e trabalho em dia de folga.
func (a *App) checkShift(ctx context.Context, tx pgx.Tx, sector int64, s shift, ignore int64) (string, error) {
	var c struct {
		name, kind string
		city       *int64
		period     *string
		start, end time.Time
	}
	err := tx.QueryRow(ctx, `select name, kind, city_id, period, start_date, end_date from oncall_shifts
		where sector_id=$1 and lower(name)=lower($2) and kind=$3 and period is not distinct from $4
		  and start_date <= $6 and end_date >= $5 and id <> $7 limit 1`,
		sector, s.name, s.kind, nullStr(s.period), s.start, s.end, ignore).Scan(&c.name, &c.kind, &c.city, &c.period, &c.start, &c.end)
	if err == nil {
		p := ""
		if c.period != nil {
			p = *c.period
		}
		return fmt.Sprintf("%s já está no %s de %s a %s.", c.name, a.label(ctx, c.kind, c.city, p), shortDay(c.start), shortDay(c.end)), errConflict
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	var rs, re *time.Time
	err = tx.QueryRow(ctx, `select name, kind, city_id, period, start_date, end_date, rest_start, rest_end from oncall_shifts
		where sector_id=$1 and lower(name)=lower($2) and id <> $3 and (
		  (rest_start is not null and rest_start <= $5 and rest_end >= $4)
		  or ($6::date is not null and start_date <= $7 and end_date >= $6)
		) limit 1`, sector, s.name, ignore, s.start, s.end, nullDate(s.restStart), nullDate(s.restEnd)).
		Scan(&c.name, &c.kind, &c.city, &c.period, &c.start, &c.end, &rs, &re)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if rs != nil && !re.Before(s.start) && !rs.After(s.end) {
		return fmt.Sprintf("%s está de folga de %s a %s.", s.name, shortDay(*rs), shortDay(*re)), errConflict
	}
	p := ""
	if c.period != nil {
		p = *c.period
	}
	return fmt.Sprintf("A folga de %s cai no %s de %s a %s.", s.name, a.label(ctx, c.kind, c.city, p), shortDay(c.start), shortDay(c.end)), errConflict
}

// saveShifts grava tudo ou nada.
func (a *App) saveShifts(ctx context.Context, sector int64, shifts []shift, actor, updateID int64) (string, error) {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	// Serializa gravações da escala do setor para a checagem de conflito valer.
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(5520000 + $1)`, sector); err != nil {
		return "", err
	}
	for _, s := range shifts {
		if msg, err := a.checkShift(ctx, tx, sector, s, updateID); err != nil {
			return msg, err
		}
		if updateID > 0 {
			_, err = tx.Exec(ctx, `update oncall_shifts set name=$2, kind=$3, city_id=$4, period=$5, start_date=$6, end_date=$7, rest_start=$8, rest_end=$9,
				notes=$10, updated_at=now() where id=$1`, updateID, s.name, s.kind, s.cityID, nullStr(s.period), s.start, s.end, nullDate(s.restStart), nullDate(s.restEnd), s.notes)
		} else {
			_, err = tx.Exec(ctx, `insert into oncall_shifts (sector_id, name, kind, city_id, period, start_date, end_date, rest_start, rest_end, notes, created_by)
				values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, sector, s.name, s.kind, s.cityID, nullStr(s.period), s.start, s.end, nullDate(s.restStart), nullDate(s.restEnd), s.notes, actor)
		}
		if err != nil {
			return "", err
		}
	}
	return "", tx.Commit(ctx)
}

func respondSave(w http.ResponseWriter, r *http.Request, msg string, err error, body any) {
	switch {
	case errors.Is(err, errConflict):
		web.Conflict(w, msg)
	case err != nil:
		web.Internal(w, r, err)
	default:
		web.JSON(w, http.StatusOK, body)
	}
}

func (a *App) listShifts(w http.ResponseWriter, r *http.Request) {
	from, err1 := parseDay(r.URL.Query().Get("de"), "início")
	to, err2 := parseDay(r.URL.Query().Get("ate"), "fim")
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 800*24*time.Hour {
		web.BadRequest(w, "Período inválido.")
		return
	}
	list, err := a.shiftsBetween(r.Context(), a.P.Setor(r), from, to)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]any{"shifts": list, "holidays": holidaysBetween(from, to)})
}

func (a *App) shiftsBetween(ctx context.Context, sector int64, from, to time.Time) ([]Shift, error) {
	rows, err := a.DB.Query(ctx, `select s.id, s.name, s.kind, s.city_id, coalesce(c.name,''), s.period, to_char(s.start_date,'YYYY-MM-DD'),
		to_char(s.end_date,'YYYY-MM-DD'), to_char(s.rest_start,'YYYY-MM-DD'), to_char(s.rest_end,'YYYY-MM-DD'), s.notes
		from oncall_shifts s left join cities c on c.id=s.city_id
		where s.sector_id=$1 and ((s.start_date <= $3 and s.end_date >= $2) or (s.rest_start <= $3 and s.rest_end >= $2))
		order by s.start_date, s.kind, s.period`, sector, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Shift{}
	for rows.Next() {
		var s Shift
		if err := rows.Scan(&s.ID, &s.Name, &s.Kind, &s.CityID, &s.City, &s.Period, &s.StartDate, &s.EndDate, &s.RestStart, &s.RestEnd, &s.Notes); err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
}

func (a *App) saveShift(w http.ResponseWriter, r *http.Request) {
	var in shiftInput
	if !web.Decode(w, r, &in) {
		return
	}
	s, err := a.validateShift(r.Context(), in)
	if err != nil {
		web.BadRequest(w, err.Error())
		return
	}
	sector := a.P.Setor(r)
	id := web.PathID(r)
	if id > 0 {
		var ok bool
		a.DB.QueryRow(r.Context(), `select exists(select 1 from oncall_shifts where id=$1 and sector_id=$2)`, id, sector).Scan(&ok)
		if !ok {
			web.NotFound(w, "Turno não encontrado.")
			return
		}
	}
	msg, err := a.saveShifts(r.Context(), sector, []shift{s}, plataforma.Usuario(r).ID, id)
	respondSave(w, r, msg, err, map[string]bool{"ok": true})
}

// rotation monta um rodízio: cada pessoa fica com um turno, na ordem. No
// interno e no domingo cada turno é um dia (domingos/feriados ou domingos);
// no noturno, turnos seguidos de N dias. A folga opcional fica N dias antes.
func (a *App) rotation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		People       []string `json:"people"`
		Kind         string   `json:"kind"`
		CityID       *int64   `json:"city_id"`
		Period       string   `json:"period"`
		StartDate    string   `json:"start_date"`
		DaysPerShift int      `json:"days_per_shift"`
		Shifts       int      `json:"shifts"`
		Notes        string   `json:"notes"`
		RestDays     int      `json:"rest_days_before"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if in.Kind == kindInterno {
		in.CityID = nil
	} else {
		in.Period = ""
	}
	if err := a.validateKind(r.Context(), in.Kind, in.CityID, in.Period); err != nil {
		web.BadRequest(w, err.Error())
		return
	}
	start, err := parseDay(in.StartDate, "Primeiro dia")
	if err != nil {
		web.BadRequest(w, err.Error())
		return
	}
	if len(in.People) == 0 {
		web.BadRequest(w, "Informe quem entra no rodízio.")
		return
	}
	day := rotationDay(in.Kind)
	if day != nil || in.DaysPerShift == 0 {
		in.DaysPerShift = 1
	}
	if in.DaysPerShift < 1 || in.DaysPerShift > 31 {
		web.BadRequest(w, "Cada turno deve durar de 1 a 31 dias.")
		return
	}
	if in.Shifts < 1 || in.Shifts > maxRotation {
		web.BadRequest(w, "O rodízio deve ter de 1 a 104 turnos.")
		return
	}
	if in.RestDays < 0 || in.RestDays > maxRestDays {
		web.BadRequest(w, fmt.Sprintf("A folga deve ficar de 1 a %d dias antes do turno.", maxRestDays))
		return
	}
	starts := rotationStarts(start, in.DaysPerShift, in.Shifts, day)
	if starts[len(starts)-1].Sub(start) >= maxSpanDays*24*time.Hour {
		web.BadRequest(w, "O rodízio pode cobrir no máximo 2 anos.")
		return
	}
	people := []string{}
	seen := map[string]bool{}
	for _, n := range in.People {
		n = web.Trim(normName(n), 80)
		if n == "" {
			continue
		}
		if seen[strings.ToLower(n)] {
			web.BadRequest(w, n+" aparece duas vezes no rodízio.")
			return
		}
		seen[strings.ToLower(n)] = true
		people = append(people, n)
	}
	if len(people) == 0 {
		web.BadRequest(w, "Informe quem entra no rodízio.")
		return
	}
	shifts := make([]shift, 0, len(starts))
	for i, st := range starts {
		s := shift{name: people[i%len(people)], kind: in.Kind, cityID: in.CityID, period: in.Period,
			start: st, end: st.AddDate(0, 0, in.DaysPerShift-1), notes: web.Trim(in.Notes, 300)}
		if in.RestDays > 0 {
			s.restStart = st.AddDate(0, 0, -in.RestDays)
			s.restEnd = s.restStart
		}
		shifts = append(shifts, s)
	}
	msg, err := a.saveShifts(r.Context(), a.P.Setor(r), shifts, plataforma.Usuario(r).ID, 0)
	respondSave(w, r, msg, err, map[string]int{"created": len(shifts)})
}

func (a *App) deleteShift(w http.ResponseWriter, r *http.Request) {
	tag, err := a.DB.Exec(r.Context(), `delete from oncall_shifts where id=$1 and sector_id=$2`, web.PathID(r), a.P.Setor(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.NotFound(w, "Turno não encontrado.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) shiftPeople(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select distinct on (lower(name)) name from oncall_shifts where sector_id=$1 order by lower(name), id desc`, a.P.Setor(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	web.JSON(w, http.StatusOK, names)
}

func (a *App) holidays(w http.ResponseWriter, r *http.Request) {
	from, err1 := parseDay(r.URL.Query().Get("de"), "início")
	to, err2 := parseDay(r.URL.Query().Get("ate"), "fim")
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 800*24*time.Hour {
		web.BadRequest(w, "Período inválido.")
		return
	}
	web.JSON(w, http.StatusOK, holidaysBetween(from, to))
}

// todaySP: hoje em São Paulo, à meia-noite UTC (como as datas da escala).
func todaySP() time.Time {
	n := time.Now().In(saoPaulo)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}
