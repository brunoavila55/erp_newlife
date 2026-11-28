package workspace

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Task struct {
	ID           int64      `json:"id"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Status       string     `json:"status"`
	Priority     string     `json:"priority"`
	DueAt        *time.Time `json:"due_at"`
	CreatedBy    int64      `json:"created_by"`
	CreatedName  string     `json:"created_name"`
	AssigneeID   *int64     `json:"assignee_id"`
	AssigneeName string     `json:"assignee_name"`
	CompletedAt  *time.Time `json:"completed_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	Comments     int        `json:"comments"`
	TicketNumber *int64     `json:"ticket_number"`
	CanEdit      bool       `json:"can_edit"`
}

const taskCols = `t.id, t.title, t.description, t.status, t.priority, t.due_at, t.created_by, c.name, t.assignee_id, coalesce(a.name,''),
	t.completed_at, t.created_at, t.updated_at, (select count(*) from task_comments where task_id=t.id),
	(select number from tickets where task_id=t.id limit 1)`
const taskFrom = ` from tasks t join users c on c.id=t.created_by left join users a on a.id=t.assignee_id `

func scanTask(row interface{ Scan(...any) error }, u plataforma.User) (Task, error) {
	var t Task
	err := row.Scan(&t.ID, &t.Title, &t.Description, &t.Status, &t.Priority, &t.DueAt, &t.CreatedBy, &t.CreatedName, &t.AssigneeID,
		&t.AssigneeName, &t.CompletedAt, &t.CreatedAt, &t.UpdatedAt, &t.Comments, &t.TicketNumber)
	t.CanEdit = canEditTask(u, t)
	return t, err
}

// Quem edita: o autor, o responsável ou um admin.
func canEditTask(u plataforma.User, t Task) bool {
	return u.IsAdmin() || t.CreatedBy == u.ID || (t.AssigneeID != nil && *t.AssigneeID == u.ID)
}

// listTasks: admin vê as tarefas do setor; os demais, as que criaram ou de
// que são responsáveis. "minhas" restringe também para o admin.
func (a *App) listTasks(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	q := r.URL.Query()
	where := []string{"t.sector_id = $1"}
	args := []any{a.P.Setor(r)}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+web.Itoa(int64(len(args)))))
	}
	if !u.IsAdmin() || q.Get("escopo") == "minhas" {
		add("(t.created_by = ? or t.assignee_id = ?)", u.ID)
	}
	switch q.Get("status") {
	case "abertas", "":
		where = append(where, "t.status <> 'concluida'")
	case "concluidas":
		where = append(where, "t.status = 'concluida'")
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		add("(busca_normalizada(t.title) like '%' || busca_normalizada(?) || '%' or busca_normalizada(t.description) like '%' || busca_normalizada(?) || '%')", s)
	}
	if v := web.QueryInt(r, "responsavel", 0); v > 0 {
		add("t.assignee_id = ?", v)
	}
	rows, err := a.DB.Query(r.Context(), `select `+taskCols+taskFrom+`where `+strings.Join(where, " and ")+`
		order by t.status = 'concluida', case t.priority when 'alta' then 0 when 'media' then 1 else 2 end, t.due_at nulls last, t.created_at desc
		limit 500`, args...)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Task{}
	for rows.Next() {
		t, err := scanTask(rows, u)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, t)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) loadTask(r *http.Request, id int64) (Task, error) {
	return scanTask(a.DB.QueryRow(r.Context(), `select `+taskCols+taskFrom+`where t.id=$1 and t.sector_id=$2`, id, a.P.Setor(r)), plataforma.Usuario(r))
}

type comment struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	UserName  string    `json:"user_name"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func (a *App) getTask(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	t, err := a.loadTask(r, web.PathID(r))
	if err != nil || (!u.IsAdmin() && t.CreatedBy != u.ID && (t.AssigneeID == nil || *t.AssigneeID != u.ID)) {
		web.NotFound(w, "Tarefa não encontrada.")
		return
	}
	rows, err := a.DB.Query(r.Context(), `select c.id, c.user_id, u.name, c.body, c.created_at from task_comments c join users u on u.id=c.user_id
		where c.task_id=$1 order by c.id`, t.ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	comments := []comment{}
	for rows.Next() {
		var c comment
		rows.Scan(&c.ID, &c.UserID, &c.UserName, &c.Body, &c.CreatedAt)
		comments = append(comments, c)
	}
	web.JSON(w, http.StatusOK, map[string]any{"task": t, "comments": comments})
}

var priorities = []string{"baixa", "media", "alta"}
var statuses = []string{"pendente", "em_andamento", "concluida"}

func (a *App) saveTask(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var in struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Priority    string `json:"priority"`
		Status      string `json:"status"`
		DueAt       string `json:"due_at"`
		AssigneeID  *int64 `json:"assignee_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Title = web.Trim(in.Title, 200)
	in.Description = web.Trim(in.Description, 8000)
	if in.Title == "" {
		web.BadRequest(w, "Informe o título.")
		return
	}
	if in.Priority == "" {
		in.Priority = "media"
	}
	if !slices.Contains(priorities, in.Priority) {
		web.BadRequest(w, "Prioridade inválida.")
		return
	}
	if in.Status == "" {
		in.Status = "pendente"
	}
	if !slices.Contains(statuses, in.Status) {
		web.BadRequest(w, "Situação inválida.")
		return
	}
	due, err := parseTime(in.DueAt)
	if err != nil {
		web.BadRequest(w, "Prazo inválido.")
		return
	}
	sector := a.P.Setor(r)
	if in.AssigneeID != nil && !a.inSector(r, *in.AssigneeID, sector) {
		web.BadRequest(w, "O responsável precisa ser do setor.")
		return
	}
	id := web.PathID(r)
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into tasks (sector_id, title, description, priority, status, due_at, created_by, assignee_id, completed_at)
			values ($1,$2,$3,$4,$5,$6,$7,$8, case when $5='concluida' then now() end) returning id`,
			sector, in.Title, in.Description, in.Priority, in.Status, due, u.ID, in.AssigneeID).Scan(&id)
	} else {
		t, lerr := a.loadTask(r, id)
		if lerr != nil {
			web.NotFound(w, "Tarefa não encontrada.")
			return
		}
		if !t.CanEdit {
			web.Forbidden(w, "Só o autor, o responsável ou um admin podem editar esta tarefa.")
			return
		}
		_, err = a.DB.Exec(r.Context(), `update tasks set title=$2, description=$3, priority=$4, status=$5, due_at=$6, assignee_id=$7,
			completed_at = case when $5='concluida' then coalesce(completed_at, now()) end, updated_at=now() where id=$1`,
			id, in.Title, in.Description, in.Priority, in.Status, due, in.AssigneeID)
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	t, _ := a.loadTask(r, id)
	web.JSON(w, http.StatusOK, t)
}

func (a *App) taskStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if !slices.Contains(statuses, in.Status) {
		web.BadRequest(w, "Situação inválida.")
		return
	}
	t, err := a.loadTask(r, web.PathID(r))
	if err != nil {
		web.NotFound(w, "Tarefa não encontrada.")
		return
	}
	if !t.CanEdit {
		web.Forbidden(w, "Só o autor, o responsável ou um admin podem mudar esta tarefa.")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `update tasks set status=$2, completed_at = case when $2='concluida' then coalesce(completed_at, now()) end,
		updated_at=now() where id=$1`, t.ID, in.Status); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) deleteTask(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	t, err := a.loadTask(r, web.PathID(r))
	if err != nil {
		web.NotFound(w, "Tarefa não encontrada.")
		return
	}
	if !u.IsAdmin() && t.CreatedBy != u.ID {
		web.Forbidden(w, "Só o autor ou um admin podem excluir esta tarefa.")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `delete from tasks where id=$1`, t.ID); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) addComment(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var in struct {
		Body string `json:"body"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Body = web.Trim(in.Body, 4000)
	if in.Body == "" {
		web.BadRequest(w, "Escreva o comentário.")
		return
	}
	t, err := a.loadTask(r, web.PathID(r))
	if err != nil || (!u.IsAdmin() && t.CreatedBy != u.ID && (t.AssigneeID == nil || *t.AssigneeID != u.ID)) {
		web.NotFound(w, "Tarefa não encontrada.")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `insert into task_comments (task_id, user_id, body) values ($1,$2,$3)`, t.ID, u.ID, in.Body); err != nil {
		web.Internal(w, r, err)
		return
	}
	a.DB.Exec(r.Context(), `update tasks set updated_at=now() where id=$1`, t.ID)
	web.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (a *App) deleteComment(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var author int64
	err := a.DB.QueryRow(r.Context(), `select c.user_id from task_comments c join tasks t on t.id=c.task_id
		where c.id=$1 and c.task_id=$2 and t.sector_id=$3`, web.PathInt(r, "cid"), web.PathID(r), a.P.Setor(r)).Scan(&author)
	if err != nil {
		web.NotFound(w, "Comentário não encontrado.")
		return
	}
	if author != u.ID && !u.IsAdmin() {
		web.Forbidden(w, "Só o autor ou um admin podem excluir este comentário.")
		return
	}
	a.DB.Exec(r.Context(), `delete from task_comments where id=$1`, web.PathInt(r, "cid"))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
