package monitor

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type App struct {
	DB     *pgxpool.Pool
	P      *plataforma.Server
	Key    string // MONITOR_KEY: 64 hex (AES-256) para cifrar as senhas
	Pinger func(context.Context, string) (time.Duration, error)
}

func Register(p *plataforma.Server, key string) *App {
	a := &App{DB: p.DB, P: p, Key: key, Pinger: Ping}
	read := plataforma.Acesso{Modulo: modulos.Monitor}
	admin := plataforma.Acesso{Modulo: modulos.Monitor, Papel: modulos.PapelAdmin}

	p.Rota("GET /api/monitor/equipamentos", read, a.list)
	p.Rota("GET /api/monitor/equipamentos/{id}", read, a.detail)
	p.Rota("POST /api/monitor/equipamentos/{id}/senha", read, a.revealPassword)
	p.Rota("GET /api/monitor/equipamentos/{id}/backup.txt", read, a.downloadBackup)
	p.Rota("GET /api/monitor/equipamentos/{id}/historico", read, a.history)
	p.Rota("GET /api/monitor/fotos/{id}", read, a.photo)
	p.Rota("POST /api/monitor/equipamentos", admin, a.save)
	p.Rota("PUT /api/monitor/equipamentos/{id}", admin, a.save)
	p.Rota("POST /api/monitor/equipamentos/{id}/arquivar", admin, a.archive)
	p.Rota("POST /api/monitor/equipamentos/{id}/manutencao", admin, a.maintenance)
	p.Rota("POST /api/monitor/equipamentos/{id}/verificar", read, a.checkNow)
	p.Rota("POST /api/monitor/equipamentos/{id}/fotos", admin, a.uploadPhoto)
	p.Rota("DELETE /api/monitor/fotos/{id}", admin, a.deletePhoto)

	p.Rota("GET /api/monitor/mapas", read, a.listMaps)
	p.Rota("GET /api/monitor/mapas/{id}", read, a.mapView)
	p.Rota("POST /api/monitor/mapas", admin, a.saveMap)
	p.Rota("PUT /api/monitor/mapas/{id}", admin, a.saveMap)
	p.Rota("DELETE /api/monitor/mapas/{id}", admin, a.deleteMap)
	p.Rota("POST /api/monitor/mapas/{id}/nos", admin, a.addNode)
	p.Rota("DELETE /api/monitor/mapas/{id}/nos/{monitor}", admin, a.removeNode)
	p.Rota("POST /api/monitor/mapas/{id}/enlaces", admin, a.addLink)
	p.Rota("DELETE /api/monitor/enlaces/{id}", admin, a.deleteLink)

	p.Rota("GET /api/monitor/problemas", read, a.problems)
	p.Rota("GET /api/monitor/setores-ticket", admin, a.ticketSectors)

	a.registerTV()
	return a
}

// ---------- senhas cifradas ----------

func (a *App) aead() (cipher.AEAD, error) {
	k, err := hex.DecodeString(a.Key)
	if err != nil || len(k) != 32 {
		return nil, errors.New("Configure MONITOR_KEY (64 caracteres hexadecimais) no servidor para guardar senhas.")
	}
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func (a *App) encrypt(plain string, id int64) ([]byte, error) {
	if plain == "" {
		return []byte{}, nil
	}
	c, err := a.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, c.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return c.Seal(nonce, nonce, []byte(plain), []byte(web.Itoa(id))), nil
}

func (a *App) decrypt(data []byte, id int64) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	c, err := a.aead()
	if err != nil {
		return "", err
	}
	if len(data) < c.NonceSize() {
		return "", errors.New("credencial inválida")
	}
	p, err := c.Open(nil, data[:c.NonceSize()], data[c.NonceSize():], []byte(web.Itoa(id)))
	return string(p), err
}

// ---------- listagem ----------

type Equipment struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Target          string     `json:"target"`
	Manufacturer    string     `json:"manufacturer"`
	Model           string     `json:"model"`
	Status          string     `json:"status"`
	State           string     `json:"state"` // online, offline, latencia, atrasado, manutencao, desligado, pendente
	Degraded        bool       `json:"degraded"`
	LatencyMS       *int       `json:"latency_ms"`
	LastError       string     `json:"last_error"`
	CheckedAt       *time.Time `json:"checked_at"`
	StatusSince     time.Time  `json:"status_since"`
	MaintenanceTill *time.Time `json:"maintenance_until"`
	Active          bool       `json:"active"`
	Archived        bool       `json:"archived"`
	OpenTicket      bool       `json:"open_ticket"`
	TicketSectorID  *int64     `json:"ticket_sector_id"`
	Interval        int        `json:"interval_s"`
	Timeout         int        `json:"timeout_s"`
	LatencyLimit    int        `json:"latency_limit_ms"`
	Maps            []int64    `json:"maps"`
}

const eqCols = `m.id, m.name, m.target, m.manufacturer, m.model, m.status, m.degraded, m.latency_ms, m.last_error, m.checked_at,
	m.status_since, m.maintenance_until, m.active, m.archived, m.open_ticket, m.ticket_sector_id, m.interval_s, m.timeout_s, m.latency_limit_ms,
	coalesce((select array_agg(map_id order by map_id) from monitor_map_nodes where monitor_id=m.id), '{}')`

func scanEq(row interface{ Scan(...any) error }) (Equipment, error) {
	var e Equipment
	err := row.Scan(&e.ID, &e.Name, &e.Target, &e.Manufacturer, &e.Model, &e.Status, &e.Degraded, &e.LatencyMS, &e.LastError, &e.CheckedAt,
		&e.StatusSince, &e.MaintenanceTill, &e.Active, &e.Archived, &e.OpenTicket, &e.TicketSectorID, &e.Interval, &e.Timeout, &e.LatencyLimit, &e.Maps)
	e.State = stateOf(e)
	return e, err
}

// stateOf resume o que a interface mostra (cores do mapa e filtros).
func stateOf(e Equipment) string {
	switch {
	case !e.Active || e.Archived:
		return "desligado"
	case e.MaintenanceTill != nil && e.MaintenanceTill.After(time.Now()):
		return "manutencao"
	case e.Status == StatusPendente:
		return "pendente"
	case e.CheckedAt != nil && time.Since(*e.CheckedAt) > StaleAfter+time.Duration(e.Interval)*time.Second:
		return "atrasado"
	case e.Status == StatusOffline:
		return "offline"
	case e.Degraded:
		return "latencia"
	}
	return "online"
}

func (a *App) equipments(ctx context.Context, where string, args ...any) ([]Equipment, error) {
	rows, err := a.DB.Query(ctx, `select `+eqCols+` from monitors m where `+where+` order by m.name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Equipment{}
	for rows.Next() {
		e, err := scanEq(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

func (a *App) list(w http.ResponseWriter, r *http.Request) {
	where := "not m.archived"
	if r.URL.Query().Get("arquivados") == "1" {
		where = "true"
	}
	list, err := a.equipments(r.Context(), where)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list)
}

type photoInfo struct {
	ID       int64  `json:"id"`
	Category string `json:"category"`
	Position int    `json:"position"`
	Name     string `json:"name"`
}

func (a *App) detail(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	list, err := a.equipments(r.Context(), "m.id=$1", id)
	if err != nil || len(list) == 0 {
		web.NotFound(w, "Equipamento não encontrado.")
		return
	}
	var user, notes string
	var hasPassword, hasBackup bool
	a.DB.QueryRow(r.Context(), `select access_user, notes, length(backup_text) > 0, octet_length(password_enc) > 0 from monitors where id=$1`, id).
		Scan(&user, &notes, &hasBackup, &hasPassword)
	rows, err := a.DB.Query(r.Context(), `select id, category, position, name from monitor_photos where monitor_id=$1 order by category, position`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	photos := []photoInfo{}
	for rows.Next() {
		var p photoInfo
		rows.Scan(&p.ID, &p.Category, &p.Position, &p.Name)
		photos = append(photos, p)
	}
	rows.Close()
	var openTicket *int64
	a.DB.QueryRow(r.Context(), `select k.number from tickets k left join tasks t on t.id=k.task_id where k.monitor_id=$1
		and (k.status='aberto' or (k.status='resgatado' and coalesce(t.status,'') <> 'concluida')) order by k.created_at desc limit 1`, id).Scan(&openTicket)
	web.JSON(w, http.StatusOK, map[string]any{
		"equipment": list[0], "access_user": user, "has_password": hasPassword, "has_backup": hasBackup, "notes": notes,
		"photos": photos, "open_ticket_number": openTicket,
	})
}

// revealPassword devolve a senha decifrada e registra quem viu.
func (a *App) revealPassword(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	var enc []byte
	if err := a.DB.QueryRow(r.Context(), `select password_enc from monitors where id=$1`, id).Scan(&enc); err != nil {
		web.NotFound(w, "Equipamento não encontrado.")
		return
	}
	pass, err := a.decrypt(enc, id)
	if err != nil {
		web.Error(w, http.StatusConflict, "senha_indisponivel", "Não foi possível abrir a senha: "+err.Error())
		return
	}
	plataforma.Auditar(r.Context(), a.DB, plataforma.Usuario(r).ID, "monitor.senha.vista", "monitor", web.Itoa(id), nil)
	web.JSON(w, http.StatusOK, map[string]string{"password": pass})
}

func (a *App) downloadBackup(w http.ResponseWriter, r *http.Request) {
	var name, text string
	if err := a.DB.QueryRow(r.Context(), `select name, backup_text from monitors where id=$1`, web.PathID(r)).Scan(&name, &text); err != nil || text == "" {
		web.NotFound(w, "Sem backup cadastrado.")
		return
	}
	safe := strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			return c
		}
		return '_'
	}, name)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="backup-%s.txt"`, safe))
	io.WriteString(w, text)
}

type eqInput struct {
	Name           string  `json:"name"`
	Target         string  `json:"target"`
	Manufacturer   string  `json:"manufacturer"`
	Model          string  `json:"model"`
	AccessUser     string  `json:"access_user"`
	Password       *string `json:"password"`    // nil = não muda; "" = apaga
	BackupText     *string `json:"backup_text"` // nil = mantém o atual
	Notes          string  `json:"notes"`
	Interval       int     `json:"interval_s"`
	Timeout        int     `json:"timeout_s"`
	LatencyLimit   int     `json:"latency_limit_ms"`
	OpenTicket     bool    `json:"open_ticket"`
	TicketSectorID *int64  `json:"ticket_sector_id"`
	Active         *bool   `json:"active"`
	MapID          int64   `json:"map_id"`
	ParentID       *int64  `json:"parent_id"`
}

// save cadastra ou altera. No cadastro, o mapa é obrigatório e o pai é
// opcional: se o pai não está no mapa, ele entra junto. Tudo numa transação.
func (a *App) save(w http.ResponseWriter, r *http.Request) {
	var in eqInput
	if !web.DecodeLimit(w, r, &in, 400<<10) {
		return
	}
	in.Name = web.Trim(in.Name, 120)
	in.Target = strings.TrimSpace(in.Target)
	switch {
	case in.Name == "":
		web.BadRequest(w, "Informe o nome do equipamento.")
		return
	case !ValidTarget(in.Target):
		web.BadRequest(w, "Informe só o IP ou o nome do host (ex.: 10.0.0.1).")
		return
	case in.BackupText != nil && len(*in.BackupText) > 262144:
		web.BadRequest(w, "O backup passou de 256 KB.")
		return
	}
	if in.Interval == 0 {
		in.Interval = 15
	}
	if in.Timeout == 0 {
		in.Timeout = 3
	}
	if in.LatencyLimit == 0 {
		in.LatencyLimit = 100
	}
	if in.Interval < 15 || in.Interval > 3600 || in.Timeout < 1 || in.Timeout > 60 || in.LatencyLimit < 1 {
		web.BadRequest(w, "Intervalo (15 a 3600 s), tempo limite (1 a 60 s) ou latência inválidos.")
		return
	}
	if in.OpenTicket && in.TicketSectorID == nil {
		web.BadRequest(w, "Escolha o setor que recebe os tickets de queda.")
		return
	}
	u := plataforma.Usuario(r)
	id := web.PathID(r)
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	backup := ""
	if in.BackupText != nil {
		backup = *in.BackupText
	}
	if id == 0 {
		if in.MapID == 0 {
			web.BadRequest(w, "Escolha o mapa do equipamento. Cadastre um mapa antes, em Configurações.")
			return
		}
		err = tx.QueryRow(r.Context(), `insert into monitors (name, target, manufacturer, model, access_user, backup_text, notes, interval_s, timeout_s,
			latency_limit_ms, open_ticket, ticket_sector_id, active, created_by) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) returning id`,
			in.Name, in.Target, web.Trim(in.Manufacturer, 120), web.Trim(in.Model, 120), web.Trim(in.AccessUser, 120), backup, web.Trim(in.Notes, 10000),
			in.Interval, in.Timeout, in.LatencyLimit, in.OpenTicket, in.TicketSectorID, active, u.ID).Scan(&id)
		if err == nil {
			err = placeInMap(r.Context(), tx, in.MapID, id, in.ParentID)
		}
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = tx.Exec(r.Context(), `update monitors set name=$2, target=$3, manufacturer=$4, model=$5, access_user=$6, backup_text=coalesce($7, backup_text), notes=$8,
			interval_s=$9, timeout_s=$10, latency_limit_ms=$11, open_ticket=$12, ticket_sector_id=$13, active=$14, updated_at=now(),
			status = case when target <> $3 then 'pendente' else status end, fails = case when target <> $3 then 0 else fails end
			where id=$1`, id, in.Name, in.Target, web.Trim(in.Manufacturer, 120), web.Trim(in.Model, 120), web.Trim(in.AccessUser, 120), in.BackupText,
			web.Trim(in.Notes, 10000), in.Interval, in.Timeout, in.LatencyLimit, in.OpenTicket, in.TicketSectorID, active)
		if err == nil && tag.RowsAffected() == 0 {
			web.NotFound(w, "Equipamento não encontrado.")
			return
		}
	}
	if err != nil {
		var ue *userErr
		if errors.As(err, &ue) {
			web.BadRequest(w, ue.msg)
			return
		}
		web.Internal(w, r, err)
		return
	}
	if in.Password != nil {
		enc, err := a.encrypt(*in.Password, id)
		if err != nil {
			web.BadRequest(w, err.Error())
			return
		}
		if _, err := tx.Exec(r.Context(), `update monitors set password_enc=$2 where id=$1`, id, enc); err != nil {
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

func (a *App) archive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Archived bool `json:"archived"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	id := web.PathID(r)
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `update monitors set archived=$2, updated_at=now(), status = case when $2 then 'pendente' else status end where id=$1`, id, in.Archived); err != nil {
		web.Internal(w, r, err)
		return
	}
	if in.Archived {
		// Sai dos mapas; tickets e histórico ficam.
		tx.Exec(r.Context(), `delete from monitor_map_nodes where monitor_id=$1`, id)
		tx.Exec(r.Context(), `update monitor_drops set ended_at=now() where monitor_id=$1 and ended_at is null`, id)
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// maintenance suspende tickets e contadores até a data; a coleta continua.
func (a *App) maintenance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Until string `json:"until"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	var until *time.Time
	if in.Until != "" {
		t, err := time.Parse(time.RFC3339, in.Until)
		if err != nil || t.Before(time.Now()) {
			web.BadRequest(w, "Informe uma data futura para o fim da manutenção.")
			return
		}
		until = &t
	}
	if _, err := a.DB.Exec(r.Context(), `update monitors set maintenance_until=$2, maintenance_pending=($2 is not null) where id=$1`, web.PathID(r), until); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) checkNow(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	if err := a.CheckAndSave(r.Context(), id); err != nil {
		if errors.Is(err, ErrPingUnavailable) {
			web.Error(w, http.StatusServiceUnavailable, "ping_indisponivel", "O servidor não tem permissão para enviar ping. Avise o administrador do sistema.")
			return
		}
		web.Internal(w, r, err)
		return
	}
	list, _ := a.equipments(r.Context(), "m.id=$1", id)
	if len(list) == 0 {
		web.NotFound(w, "Equipamento não encontrado.")
		return
	}
	web.JSON(w, http.StatusOK, list[0])
}

// history: verificações e quedas dos últimos dias (máximo 30).
func (a *App) history(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	hours := web.QueryInt(r, "horas", 24)
	if hours < 1 || hours > 720 {
		hours = 24
	}
	rows, err := a.DB.Query(r.Context(), `select ok, latency_ms, error, created_at from monitor_checks
		where monitor_id=$1 and created_at > now() - make_interval(hours => $2) order by created_at`, id, hours)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	type check struct {
		OK        bool      `json:"ok"`
		LatencyMS *int      `json:"latency_ms"`
		Error     string    `json:"error"`
		At        time.Time `json:"at"`
	}
	checks := []check{}
	for rows.Next() {
		var c check
		rows.Scan(&c.OK, &c.LatencyMS, &c.Error, &c.At)
		checks = append(checks, c)
	}
	rows.Close()
	drows, err := a.DB.Query(r.Context(), `select d.started_at, d.ended_at, d.error, k.number from monitor_drops d left join tickets k on k.id=d.ticket_id
		where d.monitor_id=$1 order by d.started_at desc limit 200`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	type drop struct {
		Start  time.Time  `json:"started_at"`
		End    *time.Time `json:"ended_at"`
		Error  string     `json:"error"`
		Ticket *int64     `json:"ticket_number"`
	}
	drops := []drop{}
	for drows.Next() {
		var d drop
		drows.Scan(&d.Start, &d.End, &d.Error, &d.Ticket)
		drops = append(drops, d)
	}
	drows.Close()
	web.JSON(w, http.StatusOK, map[string]any{"checks": checks, "drops": drops})
}

// problems: equipamentos fora do ar, com latência alta, atrasados ou em
// manutenção, com o mapa de cada um.
func (a *App) problems(w http.ResponseWriter, r *http.Request) {
	data, err := a.problemsData(r.Context(), web.QueryInt(r, "mapa", 0))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, data)
}

func (a *App) problemsData(ctx context.Context, mapID int64) (map[string]any, error) {
	where := "not m.archived and m.active"
	args := []any{}
	if mapID > 0 {
		where += " and m.id in (select monitor_id from monitor_map_nodes where map_id=$1)"
		args = append(args, mapID)
	}
	list, err := a.equipments(ctx, where, args...)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	problems := []Equipment{}
	for _, e := range list {
		counts[e.State]++
		if e.State != "online" {
			problems = append(problems, e)
		}
	}
	order := map[string]int{"offline": 0, "atrasado": 1, "latencia": 2, "manutencao": 3, "pendente": 4, "desligado": 5}
	for i := 1; i < len(problems); i++ {
		for j := i; j > 0 && (order[problems[j].State] < order[problems[j-1].State] ||
			(order[problems[j].State] == order[problems[j-1].State] && problems[j].StatusSince.Before(problems[j-1].StatusSince))); j-- {
			problems[j], problems[j-1] = problems[j-1], problems[j]
		}
	}
	return map[string]any{"total": len(list), "counts": counts, "problems": problems, "at": time.Now()}, nil
}

func (a *App) ticketSectors(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select id, name from sectors order by name`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type s struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	list := []s{}
	for rows.Next() {
		var x s
		rows.Scan(&x.ID, &x.Name)
		cfg, err := a.P.ModuloDoSetor(r.Context(), x.ID, modulos.Tickets)
		if err == nil && cfg.Enabled && !cfg.ReadOnly {
			list = append(list, x)
		}
	}
	web.JSON(w, http.StatusOK, list)
}

// ---------- fotos ----------

func (a *App) uploadPhoto(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		web.Error(w, http.StatusRequestEntityTooLarge, "muito_grande", "A imagem precisa ter até 5 MB.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	category := r.FormValue("category")
	if category != "principal" && category != "geral" && category != "backup" {
		web.BadRequest(w, "Categoria de foto inválida.")
		return
	}
	file, hdr, err := r.FormFile("foto")
	if err != nil {
		web.BadRequest(w, "Envie a imagem.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, 5<<20+1))
	file.Close()
	if err != nil || len(data) == 0 || len(data) > 5<<20 {
		web.BadRequest(w, "A imagem precisa ter até 5 MB.")
		return
	}
	mime := http.DetectContentType(data)
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		mime = "image/webp"
	}
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		web.BadRequest(w, "Use PNG, JPEG ou WebP.")
		return
	}
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	pos := 1
	if category == "principal" {
		tx.Exec(r.Context(), `delete from monitor_photos where monitor_id=$1 and category='principal'`, id)
	} else {
		err := tx.QueryRow(r.Context(), `select p from generate_series(1,5) p where p not in
			(select position from monitor_photos where monitor_id=$1 and category=$2) order by p limit 1`, id, category).Scan(&pos)
		if err != nil {
			web.Conflict(w, "Já há 5 imagens nessa categoria. Exclua uma antes.")
			return
		}
	}
	if _, err := tx.Exec(r.Context(), `insert into monitor_photos (monitor_id, category, position, name, mime, data) values ($1,$2,$3,$4,$5,$6)`,
		id, category, pos, web.Trim(hdr.Filename, 200), mime, data); err != nil {
		if web.IsForeignKeyViolation(err) {
			web.NotFound(w, "Equipamento não encontrado.")
			return
		}
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (a *App) photo(w http.ResponseWriter, r *http.Request) {
	var mime string
	var data []byte
	if err := a.DB.QueryRow(r.Context(), `select mime, data from monitor_photos where id=$1`, web.PathID(r)).Scan(&mime, &data); err != nil {
		web.NotFound(w, "Imagem não encontrada.")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(data)
}

func (a *App) deletePhoto(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from monitor_photos where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
