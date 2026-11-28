package rastreador

import (
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

// API expõe o rastreador (só admin) e as notificações de chegada e saída nos POPs.
type API struct {
	DB      *pgxpool.Pool
	MapFile string // arquivo .pmtiles do mapa de fundo (opcional)
	Coletor *Coletor
	Ativo   bool // coleta ligada neste ambiente
	local   *time.Location
}

func Register(p *plataforma.Server, mapFile string, c *Coletor, ativo bool) *API {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*3600)
	}
	a := &API{DB: p.DB, MapFile: mapFile, Coletor: c, Ativo: ativo, local: loc}
	adm := plataforma.Acesso{Modulo: modulos.Rastreador, Papel: modulos.PapelAdmin}
	not := plataforma.Acesso{Modulo: modulos.Notificacoes, Papel: modulos.PapelAdmin}
	p.Rota("GET /api/rastreador/veiculos", adm, a.vehicles)
	p.Rota("GET /api/rastreador/posicoes", adm, a.positions)
	p.Rota("GET /api/rastreador/resumo", adm, a.summary)
	p.Rota("GET /api/rastreador/status", adm, a.status)
	p.Rota("PUT /api/rastreador/coleta", adm, a.pause)
	p.Rota("GET /api/rastreador/mapa.pmtiles", adm, a.mapTiles)
	p.Rota("GET /api/rastreador/pops", adm, a.listPops)
	p.Rota("POST /api/rastreador/pops", adm, a.savePop)
	p.Rota("PUT /api/rastreador/pops/{id}", adm, a.savePop)
	p.Rota("GET /api/notificacoes", not, a.notifications)
	p.Rota("GET /api/notificacoes/nao-lidas", not, a.unread)
	p.Rota("POST /api/notificacoes/vistas", not, a.markSeen)
	return a
}

type vehicle struct {
	ID    int    `json:"id"`
	Plate string `json:"plate"`
	Label string `json:"label"`
	Model string `json:"model"`
	Color string `json:"color"`
	Last  *struct {
		At       time.Time `json:"at"`
		Lat      float64   `json:"lat"`
		Lon      float64   `json:"lon"`
		Speed    *int      `json:"speed"`
		Ignition *bool     `json:"ignition"`
		Address  string    `json:"address"`
	} `json:"last"`
}

func (a *API) vehicles(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select v.id, coalesce(v.plate,''), coalesce(v.label,''), coalesce(v.model,''), v.color,
		p.recorded_at, p.lat, p.lon, p.speed_kmh, p.ignition, coalesce(p.address,'')
		from tracker_vehicles v left join lateral (select * from tracker_positions where vehicle_id=v.id order by recorded_at desc limit 1) p on true
		order by coalesce(v.label, v.plate)`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []vehicle{}
	for rows.Next() {
		var v vehicle
		var at *time.Time
		var lat, lon *float64
		var speed *int
		var ign *bool
		var addr string
		rows.Scan(&v.ID, &v.Plate, &v.Label, &v.Model, &v.Color, &at, &lat, &lon, &speed, &ign, &addr)
		if at != nil {
			v.Last = &struct {
				At       time.Time `json:"at"`
				Lat      float64   `json:"lat"`
				Lon      float64   `json:"lon"`
				Speed    *int      `json:"speed"`
				Ignition *bool     `json:"ignition"`
				Address  string    `json:"address"`
			}{*at, *lat, *lon, speed, ign, addr}
		}
		list = append(list, v)
	}
	web.JSON(w, http.StatusOK, list)
}

// period lê ?dia=AAAA-MM-DD (dia local) ou ?de=&ate= (RFC 3339), até 31 dias.
func (a *API) period(r *http.Request) (time.Time, time.Time, error) {
	q := r.URL.Query()
	if d := q.Get("dia"); d != "" {
		t, err := time.ParseInLocation("2006-01-02", d, a.local)
		if err != nil {
			return t, t, errors.New("Dia inválido.")
		}
		return t, t.AddDate(0, 0, 1), nil
	}
	de, err1 := time.Parse(time.RFC3339, q.Get("de"))
	ate, err2 := time.Parse(time.RFC3339, q.Get("ate"))
	if err1 != nil || err2 != nil || !ate.After(de) || ate.Sub(de) > 31*24*time.Hour {
		return de, ate, errors.New("Período inválido (até 31 dias).")
	}
	return de, ate, nil
}

// positions: trilha de um veículo no período (para o mapa e o replay).
func (a *API) positions(w http.ResponseWriter, r *http.Request) {
	de, ate, err := a.period(r)
	if err != nil {
		web.BadRequest(w, err.Error())
		return
	}
	rows, err := a.DB.Query(r.Context(), `select recorded_at, lat, lon, speed_kmh, heading, ignition, odometer_km::float8, coalesce(address,''), gps_valid
		from tracker_positions where vehicle_id=$1 and recorded_at >= $2 and recorded_at < $3 order by recorded_at limit 20000`,
		web.QueryInt(r, "veiculo", 0), de, ate)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type pt struct {
		At       time.Time `json:"t"`
		Lat      float64   `json:"lat"`
		Lon      float64   `json:"lon"`
		Speed    *int      `json:"v"`
		Heading  *int      `json:"h"`
		Ignition *bool     `json:"ign"`
		Odometer *float64  `json:"odo"`
		Address  string    `json:"addr"`
		GPS      *bool     `json:"gps"`
	}
	list := []pt{}
	for rows.Next() {
		var p pt
		rows.Scan(&p.At, &p.Lat, &p.Lon, &p.Speed, &p.Heading, &p.Ignition, &p.Odometer, &p.Address, &p.GPS)
		list = append(list, p)
	}
	web.JSON(w, http.StatusOK, list)
}

// EscolherKm usa o hodômetro do rastreador quando ele é coerente com a
// distância pelo GPS; senão (reset, salto), a do GPS.
func EscolherKm(hodometro, gps float64) (float64, string) {
	if hodometro > 0 && hodometro >= 0.8*gps-1 && hodometro <= 2*gps+20 {
		return hodometro, "hodometro"
	}
	return gps, "gps"
}

func (a *API) summary(w http.ResponseWriter, r *http.Request) {
	de, ate, err := a.period(r)
	if err != nil {
		web.BadRequest(w, err.Error())
		return
	}
	rows, err := a.DB.Query(r.Context(), `with p as (
		select vehicle_id, recorded_at, lat, lon, speed_kmh, ignition, odometer_km, gps_valid,
			lag(lat) over w as lat0, lag(lon) over w as lon0, lag(recorded_at) over w as at0,
			lag(ignition) over w as ign0, lag(gps_valid) over w as gps0
		from tracker_positions where recorded_at >= $1 and recorded_at < $2
		window w as (partition by vehicle_id order by recorded_at))
		select vehicle_id, count(*)::int, coalesce(max(speed_kmh), 0)::int,
			coalesce(max(odometer_km) - min(odometer_km), 0)::float8,
			(coalesce(sum(haversine_m(lat0, lon0, lat, lon)) filter (where lat0 is not null and gps_valid is not false and gps0 is not false), 0) / 1000)::float8,
			coalesce(extract(epoch from sum(recorded_at - at0) filter (where ign0 and recorded_at - at0 < interval '15 minutes')), 0)::float8
		from p group by vehicle_id order by vehicle_id`, de, ate)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type sum struct {
		VehicleID int     `json:"vehicle_id"`
		Points    int     `json:"points"`
		MaxSpeed  int     `json:"max_speed"`
		Km        float64 `json:"km"`
		KmSource  string  `json:"km_source"`
		IgnitionS int     `json:"ignition_s"`
	}
	list := []sum{}
	for rows.Next() {
		var s sum
		var odo, gps, ign float64
		rows.Scan(&s.VehicleID, &s.Points, &s.MaxSpeed, &odo, &gps, &ign)
		km, src := EscolherKm(odo, gps)
		s.Km, s.KmSource, s.IgnitionS = math.Round(km*10)/10, src, int(ign)
		list = append(list, s)
	}
	web.JSON(w, http.StatusOK, map[string]any{"from": de, "to": ate, "vehicles": list})
}

func (a *API) status(w http.ResponseWriter, r *http.Request) {
	var paused bool
	var changedAt *time.Time
	var changedBy string
	a.DB.QueryRow(r.Context(), `select c.paused, c.changed_at, coalesce(u.name,'') from tracker_collect c left join users u on u.id=c.changed_by`).Scan(&paused, &changedAt, &changedBy)
	var positions int64
	var oldest, newest *time.Time
	a.DB.QueryRow(r.Context(), `select count(*), min(recorded_at), max(recorded_at) from tracker_positions`).Scan(&positions, &oldest, &newest)
	out := map[string]any{"enabled": a.Ativo, "paused": paused, "changed_at": changedAt, "changed_by": changedBy,
		"positions": positions, "oldest": oldest, "newest": newest, "has_map": a.hasMap()}
	if a.Coletor != nil {
		live, load := a.Coletor.Saude()
		out["last_live"], out["last_load"] = nullTime(live), nullTime(load)
	}
	web.JSON(w, http.StatusOK, out)
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (a *API) pause(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paused bool `json:"paused"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	a.DB.Exec(r.Context(), `update tracker_collect set paused=$1, changed_at=now(), changed_by=$2`, in.Paused, plataforma.Usuario(r).ID)
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) hasMap() bool {
	if a.MapFile == "" {
		return false
	}
	st, err := os.Stat(a.MapFile)
	return err == nil && !st.IsDir()
}

// mapTiles serve o arquivo .pmtiles com suporte a Range (o mapa pede pedaços).
func (a *API) mapTiles(w http.ResponseWriter, r *http.Request) {
	if !a.hasMap() {
		web.NotFound(w, "Mapa de fundo não instalado.")
		return
	}
	f, err := os.Open(a.MapFile)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, filepath.Base(a.MapFile), st.ModTime(), f)
}

type pop struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	RadiusM int     `json:"radius_m"`
	Active  bool    `json:"active"`
	Visits  int     `json:"visits_30d"`
}

func (a *API) listPops(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select p.id, p.name, p.lat, p.lon, p.radius_m, p.active,
		(select count(*) from tracker_visits v where v.pop_id=p.id and v.arrived_at > now() - interval '30 days')
		from tracker_pops p order by p.active desc, p.name`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []pop{}
	for rows.Next() {
		var p pop
		rows.Scan(&p.ID, &p.Name, &p.Lat, &p.Lon, &p.RadiusM, &p.Active, &p.Visits)
		list = append(list, p)
	}
	web.JSON(w, http.StatusOK, list)
}

// savePop: POP não é apagado, só desativado (some do mapa e não recebe visitas novas).
func (a *API) savePop(w http.ResponseWriter, r *http.Request) {
	var in pop
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(in.Name, 80)
	if in.Name == "" || in.Lat < -90 || in.Lat > 90 || in.Lon < -180 || in.Lon > 180 || (in.Lat == 0 && in.Lon == 0) {
		web.BadRequest(w, "Informe o nome e a posição do POP (clique no mapa).")
		return
	}
	if in.RadiusM == 0 {
		in.RadiusM = 100
	}
	if in.RadiusM < 10 || in.RadiusM > 500 {
		web.BadRequest(w, "O raio vai de 10 a 500 metros.")
		return
	}
	id := web.PathID(r)
	var err error
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into tracker_pops (name, lat, lon, radius_m) values ($1,$2,$3,$4) returning id`, in.Name, in.Lat, in.Lon, in.RadiusM).Scan(&id)
	} else {
		_, err = a.DB.Exec(r.Context(), `update tracker_pops set name=$2, lat=$3, lon=$4, radius_m=$5, active=$6, updated_at=now() where id=$1`,
			id, in.Name, in.Lat, in.Lon, in.RadiusM, in.Active)
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe um POP com esse nome.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

// ---------- notificações ----------

type notification struct {
	VisitID int64      `json:"visit_id"`
	Kind    string     `json:"kind"` // chegada ou saida
	Vehicle string     `json:"vehicle"`
	Color   string     `json:"color"`
	Pop     string     `json:"pop"`
	At      time.Time  `json:"at"`
	Arrived time.Time  `json:"arrived_at"`
	Left    *time.Time `json:"left_at"`
	Unread  bool       `json:"unread"`
}

// notifications: chegadas e saídas dos últimos dias, mais recentes primeiro.
func (a *API) notifications(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	days := web.QueryInt(r, "dias", 7)
	if days < 1 || days > 90 {
		days = 7
	}
	var seen time.Time
	a.DB.QueryRow(r.Context(), `select seen_at from notifications_seen where user_id=$1`, u.ID).Scan(&seen)
	rows, err := a.DB.Query(r.Context(), `select v.id, 'chegada', coalesce(t.label, t.plate, t.id::text), t.color, p.name, v.arrived_at, v.created_at, v.arrived_at, v.left_at
		from tracker_visits v join tracker_vehicles t on t.id=v.vehicle_id join tracker_pops p on p.id=v.pop_id
		where v.created_at > now() - make_interval(days => $1)
		union all
		select v.id, 'saida', coalesce(t.label, t.plate, t.id::text), t.color, p.name, v.left_at, v.closed_at, v.arrived_at, v.left_at
		from tracker_visits v join tracker_vehicles t on t.id=v.vehicle_id join tracker_pops p on p.id=v.pop_id
		where v.closed_at > now() - make_interval(days => $1)
		order by 6 desc limit 500`, days)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []notification{}
	for rows.Next() {
		var n notification
		var created time.Time
		rows.Scan(&n.VisitID, &n.Kind, &n.Vehicle, &n.Color, &n.Pop, &n.At, &created, &n.Arrived, &n.Left)
		n.Unread = created.After(seen)
		list = append(list, n)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *API) unread(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var n int
	a.DB.QueryRow(r.Context(), `select
		(select count(*) from tracker_visits where created_at > coalesce((select seen_at from notifications_seen where user_id=$1), now() - interval '7 days'))
		+ (select count(*) from tracker_visits where closed_at > coalesce((select seen_at from notifications_seen where user_id=$1), now() - interval '7 days'))`, u.ID).Scan(&n)
	web.JSON(w, http.StatusOK, map[string]int{"unread": n})
}

func (a *API) markSeen(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `insert into notifications_seen (user_id, seen_at) values ($1, now()) on conflict (user_id) do update set seen_at=now()`, plataforma.Usuario(r).ID)
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
