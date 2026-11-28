package workspace

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Notice struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Message     string     `json:"message"`
	Level       string     `json:"level"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedBy   int64      `json:"created_by"`
	CreatedName string     `json:"created_name"`
	CreatedAt   time.Time  `json:"created_at"`
	CanEdit     bool       `json:"can_edit"`
}

func (a *App) notices(r *http.Request, sector int64, includeExpired bool) ([]Notice, error) {
	u := plataforma.Usuario(r)
	rows, err := a.DB.Query(r.Context(), `select n.id, n.title, n.message, n.level, n.expires_at, n.created_by, u.name, n.created_at
		from notices n join users u on u.id=n.created_by
		where n.sector_id=$1 and ($2 or n.expires_at is null or n.expires_at > now())
		order by case n.level when 'critico' then 0 when 'atencao' then 1 else 2 end, n.created_at desc`, sector, includeExpired)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Notice{}
	for rows.Next() {
		var n Notice
		rows.Scan(&n.ID, &n.Title, &n.Message, &n.Level, &n.ExpiresAt, &n.CreatedBy, &n.CreatedName, &n.CreatedAt)
		n.CanEdit = u.IsAdmin() || n.CreatedBy == u.ID
		list = append(list, n)
	}
	return list, rows.Err()
}

func (a *App) listNotices(w http.ResponseWriter, r *http.Request) {
	list, err := a.notices(r, a.P.Setor(r), r.URL.Query().Get("vencidos") == "1")
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list)
}

// canChange: o autor ou um admin altera e exclui avisos e links.
func (a *App) canChange(r *http.Request, table string, id int64) (bool, bool) {
	u := plataforma.Usuario(r)
	var author int64
	if err := a.DB.QueryRow(r.Context(), `select created_by from `+table+` where id=$1 and sector_id=$2`, id, a.P.Setor(r)).Scan(&author); err != nil {
		return false, false
	}
	return true, u.IsAdmin() || author == u.ID
}

func (a *App) saveNotice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title     string `json:"title"`
		Message   string `json:"message"`
		Level     string `json:"level"`
		ExpiresAt string `json:"expires_at"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Title = web.Trim(in.Title, 200)
	in.Message = web.Trim(in.Message, 4000)
	if in.Title == "" {
		web.BadRequest(w, "Informe o título do aviso.")
		return
	}
	if in.Level == "" {
		in.Level = "info"
	}
	if !slices.Contains([]string{"info", "atencao", "critico"}, in.Level) {
		web.BadRequest(w, "Nível inválido.")
		return
	}
	exp, err := parseTime(in.ExpiresAt)
	if err != nil {
		web.BadRequest(w, "Data de expiração inválida.")
		return
	}
	id := web.PathID(r)
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into notices (sector_id, title, message, level, expires_at, created_by) values ($1,$2,$3,$4,$5,$6) returning id`,
			a.P.Setor(r), in.Title, in.Message, in.Level, exp, plataforma.Usuario(r).ID).Scan(&id)
	} else {
		found, ok := a.canChange(r, "notices", id)
		if !found {
			web.NotFound(w, "Aviso não encontrado.")
			return
		}
		if !ok {
			web.Forbidden(w, "Só quem publicou o aviso ou um admin pode alterar.")
			return
		}
		_, err = a.DB.Exec(r.Context(), `update notices set title=$2, message=$3, level=$4, expires_at=$5, updated_at=now() where id=$1`, id, in.Title, in.Message, in.Level, exp)
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (a *App) deleteNotice(w http.ResponseWriter, r *http.Request) {
	found, ok := a.canChange(r, "notices", web.PathID(r))
	if !found {
		web.NotFound(w, "Aviso não encontrado.")
		return
	}
	if !ok {
		web.Forbidden(w, "Só quem publicou o aviso ou um admin pode excluir.")
		return
	}
	a.DB.Exec(r.Context(), `delete from notices where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type Link struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Category    string `json:"category"`
	CanEdit     bool   `json:"can_edit"`
}

func (a *App) listLinks(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	rows, err := a.DB.Query(r.Context(), `select id, title, url, description, category, created_by from links where sector_id=$1
		order by category = '', category, title`, a.P.Setor(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Link{}
	for rows.Next() {
		var l Link
		var author int64
		rows.Scan(&l.ID, &l.Title, &l.URL, &l.Description, &l.Category, &author)
		l.CanEdit = u.IsAdmin() || author == u.ID
		list = append(list, l)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) saveLink(w http.ResponseWriter, r *http.Request) {
	var in Link
	if !web.Decode(w, r, &in) {
		return
	}
	in.Title = web.Trim(in.Title, 120)
	in.URL = web.Trim(in.URL, 2000)
	in.Description = web.Trim(in.Description, 300)
	in.Category = web.Trim(in.Category, 60)
	if in.Title == "" {
		web.BadRequest(w, "Informe o nome do link.")
		return
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		web.BadRequest(w, "Endereço inválido. Use http:// ou https://.")
		return
	}
	id := web.PathID(r)
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into links (sector_id, title, url, description, category, created_by) values ($1,$2,$3,$4,$5,$6) returning id`,
			a.P.Setor(r), in.Title, in.URL, in.Description, in.Category, plataforma.Usuario(r).ID).Scan(&id)
	} else {
		found, ok := a.canChange(r, "links", id)
		if !found {
			web.NotFound(w, "Link não encontrado.")
			return
		}
		if !ok {
			web.Forbidden(w, "Só quem cadastrou o link ou um admin pode alterar.")
			return
		}
		_, err = a.DB.Exec(r.Context(), `update links set title=$2, url=$3, description=$4, category=$5, updated_at=now() where id=$1`,
			id, in.Title, in.URL, in.Description, in.Category)
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (a *App) deleteLink(w http.ResponseWriter, r *http.Request) {
	found, ok := a.canChange(r, "links", web.PathID(r))
	if !found {
		web.NotFound(w, "Link não encontrado.")
		return
	}
	if !ok {
		web.Forbidden(w, "Só quem cadastrou o link ou um admin pode excluir.")
		return
	}
	a.DB.Exec(r.Context(), `delete from links where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
