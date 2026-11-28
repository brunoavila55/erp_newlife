package monitor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

// Modo TV: telão do NOC. Abre com a sessão de quem está logado ou, sem
// login, pela chave de uma tela cadastrada (só leitura, sem credenciais nem
// backups, revogável excluindo a tela).

func (a *App) registerTV() {
	admin := plataforma.Acesso{Modulo: modulos.TV, Papel: modulos.PapelAdmin}
	a.P.Rota("GET /api/tv/telas", admin, a.listScreens)
	a.P.Rota("POST /api/tv/telas", admin, a.createScreen)
	a.P.Rota("DELETE /api/tv/telas/{id}", admin, a.deleteScreen)
	a.P.Rota("GET /api/tv/dados", plataforma.Acesso{Modulo: modulos.TV}, a.tvSession)
	a.P.Publica("GET /api/tv/publico", a.tvPublic)
}

type Screen struct {
	ID         int64           `json:"id"`
	Name       string          `json:"name"`
	View       string          `json:"view"`
	Options    json.RawMessage `json:"options"`
	CreatedAt  time.Time       `json:"created_at"`
	LastSeenAt *time.Time      `json:"last_seen_at"`
	LastIP     string          `json:"last_ip"`
}

func keyHash(k string) []byte {
	s := sha256.Sum256([]byte(k))
	return s[:]
}

func (a *App) listScreens(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select id, name, view, options, created_at, last_seen_at, last_ip from tv_screens where sector_id=$1 order by name`, a.P.Setor(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Screen{}
	for rows.Next() {
		var s Screen
		rows.Scan(&s.ID, &s.Name, &s.View, &s.Options, &s.CreatedAt, &s.LastSeenAt, &s.LastIP)
		list = append(list, s)
	}
	web.JSON(w, http.StatusOK, list)
}

// createScreen gera a chave e devolve uma única vez.
func (a *App) createScreen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		View   string `json:"view"`
		MapID  int64  `json:"map_id"`
		Rotate int    `json:"rotate_s"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(in.Name, 80)
	if in.Name == "" {
		web.BadRequest(w, "Dê um nome para a tela (ex.: Telão do NOC).")
		return
	}
	switch in.View {
	case "painel", "problemas", "topologia", "plantao":
	default:
		web.BadRequest(w, "Escolha o que a tela mostra.")
		return
	}
	if in.Rotate != 0 && (in.Rotate < 10 || in.Rotate > 600) {
		web.BadRequest(w, "A rotação deve ficar entre 10 e 600 segundos.")
		return
	}
	opts, _ := json.Marshal(map[string]any{"map_id": in.MapID, "rotate_s": in.Rotate})
	b := make([]byte, 24)
	rand.Read(b)
	key := base64.RawURLEncoding.EncodeToString(b)
	var id int64
	if err := a.DB.QueryRow(r.Context(), `insert into tv_screens (sector_id, name, key_hash, created_by, view, options) values ($1,$2,$3,$4,$5,$6) returning id`,
		a.P.Setor(r), in.Name, keyHash(key), plataforma.Usuario(r).ID, in.View, opts).Scan(&id); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, map[string]any{"id": id, "key": key})
}

func (a *App) deleteScreen(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from tv_screens where id=$1 and sector_id=$2`, web.PathID(r), a.P.Setor(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) tvSession(w http.ResponseWriter, r *http.Request) {
	view := r.URL.Query().Get("tela")
	data, err := a.tvData(r.Context(), a.P.Setor(r), view, web.QueryInt(r, "mapa", 0))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, data)
}

func (a *App) tvPublic(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("chave")
	if key == "" {
		web.Error(w, http.StatusUnauthorized, "nao_autenticado", "Tela sem chave.")
		return
	}
	var id, sector int64
	var view string
	var opts json.RawMessage
	err := a.DB.QueryRow(r.Context(), `update tv_screens set last_seen_at=now(), last_ip=$2 where key_hash=$1 returning id, sector_id, view, options`,
		keyHash(key), plataforma.ClientIP(r)).Scan(&id, &sector, &view, &opts)
	if err != nil {
		web.Error(w, http.StatusUnauthorized, "nao_autenticado", "Esta tela foi removida ou a chave está errada.")
		return
	}
	var o struct {
		MapID  int64 `json:"map_id"`
		Rotate int   `json:"rotate_s"`
	}
	json.Unmarshal(opts, &o)
	mapID := o.MapID
	if m := web.QueryInt(r, "mapa", 0); m > 0 && o.MapID == 0 {
		mapID = m
	}
	data, err := a.tvData(r.Context(), sector, view, mapID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	data["screen"] = map[string]any{"view": view, "map_id": o.MapID, "rotate_s": o.Rotate}
	web.JSON(w, http.StatusOK, data)
}

// tvData monta só dados operacionais.
func (a *App) tvData(ctx context.Context, sector int64, view string, mapID int64) (map[string]any, error) {
	out := map[string]any{"view": view, "at": time.Now()}
	switch view {
	case "problemas":
		d, err := a.problemsData(ctx, mapID)
		if err != nil {
			return nil, err
		}
		out["problems"] = d
		maps, err := a.maps(ctx)
		if err != nil {
			return nil, err
		}
		out["maps"] = maps
	case "topologia":
		maps, err := a.maps(ctx)
		if err != nil {
			return nil, err
		}
		out["maps"] = maps
		if mapID == 0 && len(maps) > 0 {
			mapID = maps[0].ID
		}
		if mapID > 0 {
			d, err := a.mapData(ctx, mapID)
			if err != nil && !web.IsNoRows(err) {
				return nil, err
			}
			out["map"] = d
		}
	case "plantao":
		shifts, err := a.oncall(ctx, sector, 8)
		if err != nil {
			return nil, err
		}
		out["oncall"] = shifts
	default: // painel do NOC
		d, err := a.problemsData(ctx, 0)
		if err != nil {
			return nil, err
		}
		out["problems"] = d
		shifts, err := a.oncall(ctx, sector, 1)
		if err != nil {
			return nil, err
		}
		out["oncall"] = shifts
		type tk struct {
			Number    int64     `json:"number"`
			Title     string    `json:"title"`
			Requester string    `json:"requester"`
			Priority  string    `json:"priority"`
			CreatedAt time.Time `json:"created_at"`
		}
		rows, err := a.DB.Query(ctx, `select number, title, requester_name, priority, created_at from tickets where sector_id=$1 and status='aberto'
			order by case priority when 'alta' then 0 when 'media' then 1 else 2 end, created_at limit 12`, sector)
		if err != nil {
			return nil, err
		}
		tickets := []tk{}
		for rows.Next() {
			var t tk
			rows.Scan(&t.Number, &t.Title, &t.Requester, &t.Priority, &t.CreatedAt)
			tickets = append(tickets, t)
		}
		rows.Close()
		out["tickets"] = tickets
		type notice struct {
			Title   string `json:"title"`
			Message string `json:"message"`
			Level   string `json:"level"`
		}
		nrows, err := a.DB.Query(ctx, `select title, message, level from notices where sector_id=$1 and (expires_at is null or expires_at > now())
			order by case level when 'critico' then 0 when 'atencao' then 1 else 2 end, created_at desc limit 6`, sector)
		if err != nil {
			return nil, err
		}
		notices := []notice{}
		for nrows.Next() {
			var n notice
			nrows.Scan(&n.Title, &n.Message, &n.Level)
			notices = append(notices, n)
		}
		nrows.Close()
		out["notices"] = notices
	}
	return out, nil
}

type tvShift struct {
	Day    string  `json:"day"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	City   string  `json:"city"`
	Period *string `json:"period"`
}

// oncall: escala do setor dia a dia, a partir de hoje.
func (a *App) oncall(ctx context.Context, sector int64, days int) ([]tvShift, error) {
	rows, err := a.DB.Query(ctx, `select to_char(d, 'YYYY-MM-DD'), s.name, s.kind, coalesce(c.name,''), s.period
		from generate_series((now() at time zone 'America/Sao_Paulo')::date, (now() at time zone 'America/Sao_Paulo')::date + ($2::int - 1), interval '1 day') d
		join oncall_shifts s on s.sector_id=$1 and d between s.start_date and s.end_date
		left join cities c on c.id=s.city_id
		order by d, s.kind, s.period, c.name`, sector, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []tvShift{}
	for rows.Next() {
		var s tvShift
		rows.Scan(&s.Day, &s.Name, &s.Kind, &s.City, &s.Period)
		list = append(list, s)
	}
	return list, rows.Err()
}
