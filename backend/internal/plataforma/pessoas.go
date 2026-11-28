package plataforma

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/web"
)

var loginRe = regexp.MustCompile(`^[a-z0-9_.-]{3,64}$`)

// Bloqueio é uma verificação que um módulo registra para impedir uma ação
// sobre uma pessoa (ex.: trocar a cidade de um técnico com equipamentos).
// Devolve a mensagem de bloqueio, ou "" quando a ação pode seguir.
type Bloqueio func(ctx context.Context, q pgx.Tx, userID int64) (string, error)

// Ganchos registrados pelos módulos.
type Ganchos struct {
	TrocaDeCidade []Bloqueio
	Desativacao   []Bloqueio
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

type userInput struct {
	Login              string   `json:"login"`
	Name               string   `json:"name"`
	Email              string   `json:"email"`
	Role               string   `json:"role"`
	SectorID           int64    `json:"sector_id"`
	CityID             *int64   `json:"city_id"`
	WhatsApp           string   `json:"whatsapp"`
	Functions          []string `json:"functions"`
	Active             *bool    `json:"active"`
	Password           string   `json:"password"`
	MustChangePassword *bool    `json:"must_change_password"`
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// normalizeWhatsApp guarda só dígitos e acrescenta o 55 quando o número veio
// sem código do país (DDD + número).
func normalizeWhatsApp(s string) string {
	d := onlyDigits(s)
	if len(d) == 10 || len(d) == 11 {
		d = "55" + d
	}
	return d
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	u := Usuario(r)
	if !peopleAccess(w, u) {
		return
	}
	q := `select ` + userColumns + userFrom + `where u.deleted_at is null`
	args := []any{}
	if isCityTeamLead(u) {
		q += ` and u.city_id = $1 and u.role = 'usuario' and u.functions = array['tecnico_campo']`
		args = append(args, *u.CityID)
	} else if !u.IsSuperadmin() {
		q += ` and u.sector_id = $1`
		args = append(args, u.SectorID)
	} else if sid := web.QueryInt(r, "setor", 0); sid > 0 {
		q += ` and u.sector_id = $1`
		args = append(args, sid)
	}
	q += ` order by u.active desc, u.name`
	rows, err := s.DB.Query(r.Context(), q, args...)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []User{}
	for rows.Next() {
		item, err := scanUser(rows)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, item)
	}
	web.JSON(w, http.StatusOK, list)
}

// validateUser confere e normaliza os campos comuns a criação e edição.
func (s *Server) validateUser(ctx context.Context, actor User, in *userInput) string {
	in.Login = strings.ToLower(strings.TrimSpace(in.Login))
	in.Name = web.Trim(in.Name, 120)
	in.Email = strings.ToLower(web.Trim(in.Email, 200))
	in.WhatsApp = normalizeWhatsApp(in.WhatsApp)
	if !loginRe.MatchString(in.Login) {
		return "O login precisa ter de 3 a 64 caracteres: letras minúsculas, números, ponto, hífen ou sublinhado."
	}
	if in.Name == "" {
		return "Informe o nome."
	}
	if in.WhatsApp != "" && (len(in.WhatsApp) < 12 || len(in.WhatsApp) > 15) {
		return "WhatsApp inválido. Use DDD e número, por exemplo (55) 99999-0000."
	}
	if in.Role == "" {
		in.Role = modulos.PapelUsuario
	}
	if !slices.Contains([]string{modulos.PapelUsuario, modulos.PapelAdmin, modulos.PapelSuperadmin}, in.Role) {
		return "Papel inválido."
	}
	if in.Role == modulos.PapelSuperadmin && !actor.IsSuperadmin() {
		return "Só um superadmin pode criar outro superadmin."
	}
	if !actor.IsSuperadmin() || in.SectorID == 0 {
		in.SectorID = actor.SectorID
	}
	fns := []string{}
	for _, f := range in.Functions {
		if !modulos.FuncaoValida(f) {
			return "Função inválida: " + f + "."
		}
		if !slices.Contains(fns, f) {
			fns = append(fns, f)
		}
	}
	in.Functions = fns
	needsCity := slices.Contains(fns, modulos.FuncTecnico) || slices.Contains(fns, modulos.FuncEstoquista)
	if needsCity && in.CityID == nil {
		return "Técnicos e estoquistas precisam de uma cidade."
	}
	if slices.Contains(fns, modulos.FuncTecnico) && in.WhatsApp == "" {
		return "Técnicos precisam de WhatsApp: os comprovantes de entrega vão para esse número."
	}
	if in.CityID != nil {
		var ok bool
		s.DB.QueryRow(ctx, `select exists(select 1 from cities where id=$1)`, *in.CityID).Scan(&ok)
		if !ok {
			return "Cidade inválida."
		}
	}
	var ok bool
	s.DB.QueryRow(ctx, `select exists(select 1 from sectors where id=$1)`, in.SectorID).Scan(&ok)
	if !ok {
		return "Setor inválido."
	}
	return ""
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	actor := Usuario(r)
	if !peopleAccess(w, actor) {
		return
	}
	var in userInput
	if !web.Decode(w, r, &in) {
		return
	}
	if isCityTeamLead(actor) {
		restrictToTeam(actor, &in)
	}
	if msg := s.validateUser(r.Context(), actor, &in); msg != "" {
		web.BadRequest(w, msg)
		return
	}
	if msg := validPassword(in.Password); msg != "" {
		web.BadRequest(w, msg)
		return
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	must := in.MustChangePassword == nil || *in.MustChangePassword
	var id int64
	err = s.DB.QueryRow(r.Context(), `insert into users (login, name, email, password_hash, role, sector_id, city_id, whatsapp, functions, must_change_password)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) returning id`,
		in.Login, in.Name, in.Email, hash, in.Role, in.SectorID, in.CityID, in.WhatsApp, in.Functions, must).Scan(&id)
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe uma conta com esse login.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	Auditar(r.Context(), s.DB, actor.ID, "pessoa.criada", "user", itoa(id), map[string]any{"login": in.Login, "role": in.Role, "functions": in.Functions})
	created, _ := s.loadUser(r.Context(), id)
	web.JSON(w, http.StatusCreated, created)
}

func (s *Server) loadUser(ctx context.Context, id int64) (User, error) {
	return scanUser(s.DB.QueryRow(ctx, `select `+userColumns+userFrom+`where u.id=$1`, id))
}

// canManage diz se o ator pode alterar a pessoa: superadmin altera todos;
// admin altera quem é do próprio setor e não é superadmin.
func canManage(actor, target User) bool {
	if actor.IsSuperadmin() {
		return true
	}
	if actor.IsAdmin() {
		return target.SectorID == actor.SectorID && !target.IsSuperadmin()
	}
	return isCityTeamLead(actor) && isCityTech(target, *actor.CityID)
}

// isCityTeamLead: o estoquista (sem ser admin) gerencia só os técnicos da
// própria cidade: cria, edita nome/login/WhatsApp, redefine senha e desativa.
// Papel, cidade, funções e exclusão continuam com o admin.
func isCityTeamLead(u User) bool {
	return !u.IsAdmin() && u.Has(modulos.FuncEstoquista) && u.CityID != nil
}

func isCityTech(t User, cityID int64) bool {
	return t.Role == modulos.PapelUsuario && t.CityID != nil && *t.CityID == cityID &&
		slices.Equal(t.Functions, []string{modulos.FuncTecnico})
}

// peopleAccess barra quem não é admin nem estoquista com cidade.
func peopleAccess(w http.ResponseWriter, actor User) bool {
	if actor.IsAdmin() || isCityTeamLead(actor) {
		return true
	}
	web.Forbidden(w, "")
	return false
}

// restrictToTeam força os campos que o estoquista não pode mudar.
func restrictToTeam(actor User, in *userInput) {
	in.Role = modulos.PapelUsuario
	in.Functions = []string{modulos.FuncTecnico}
	in.CityID = actor.CityID
	in.SectorID = actor.SectorID
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	actor := Usuario(r)
	id := web.PathID(r)
	target, err := s.loadUser(r.Context(), id)
	if web.IsNoRows(err) {
		web.NotFound(w, "Pessoa não encontrada.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if !canManage(actor, target) {
		web.Forbidden(w, "")
		return
	}
	var in userInput
	if !web.Decode(w, r, &in) {
		return
	}
	if isCityTeamLead(actor) {
		restrictToTeam(actor, &in)
	}
	if msg := s.validateUser(r.Context(), actor, &in); msg != "" {
		web.BadRequest(w, msg)
		return
	}
	if !actor.IsSuperadmin() {
		in.SectorID = target.SectorID
	}
	active := target.Active
	if in.Active != nil {
		active = *in.Active
	}
	if id == actor.ID && (!active || in.Role != actor.Role) {
		web.BadRequest(w, "Você não pode desativar a própria conta nem mudar o próprio papel.")
		return
	}

	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `select 1 from users where id=$1 for update`, id); err != nil {
		web.Internal(w, r, err)
		return
	}
	cityChanged := !sameCity(target.CityID, in.CityID)
	if cityChanged {
		for _, check := range s.Ganchos.TrocaDeCidade {
			if msg, err := check(r.Context(), tx, id); err != nil {
				web.Internal(w, r, err)
				return
			} else if msg != "" {
				web.Conflict(w, msg)
				return
			}
		}
	}
	if target.Active && !active {
		for _, check := range s.Ganchos.Desativacao {
			if msg, err := check(r.Context(), tx, id); err != nil {
				web.Internal(w, r, err)
				return
			} else if msg != "" {
				web.Conflict(w, msg)
				return
			}
		}
	}
	_, err = tx.Exec(r.Context(), `update users set login=$2, name=$3, email=$4, role=$5, sector_id=$6, city_id=$7,
		whatsapp=$8, functions=$9, active=$10 where id=$1`,
		id, in.Login, in.Name, in.Email, in.Role, in.SectorID, in.CityID, in.WhatsApp, in.Functions, active)
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe uma conta com esse login.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	// Desativar, trocar de cidade, de setor ou de papel encerra as sessões.
	if !active || cityChanged || in.SectorID != target.SectorID || in.Role != target.Role {
		if _, err := tx.Exec(r.Context(), `delete from sessions where user_id=$1`, id); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	if err := Auditar(r.Context(), tx, actor.ID, "pessoa.alterada", "user", itoa(id), map[string]any{
		"antes":  map[string]any{"role": target.Role, "sector_id": target.SectorID, "city_id": target.CityID, "functions": target.Functions, "active": target.Active},
		"depois": map[string]any{"role": in.Role, "sector_id": in.SectorID, "city_id": in.CityID, "functions": in.Functions, "active": active},
	}); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	updated, _ := s.loadUser(r.Context(), id)
	web.JSON(w, http.StatusOK, updated)
}

func sameCity(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// resetPassword define uma senha nova e encerra as sessões da pessoa.
func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	actor := Usuario(r)
	id := web.PathID(r)
	target, err := s.loadUser(r.Context(), id)
	if web.IsNoRows(err) {
		web.NotFound(w, "Pessoa não encontrada.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if !canManage(actor, target) {
		web.Forbidden(w, "")
		return
	}
	var in struct {
		Password           string `json:"password"`
		MustChangePassword bool   `json:"must_change_password"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if msg := validPassword(in.Password); msg != "" {
		web.BadRequest(w, msg)
		return
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `update users set password_hash=$2, must_change_password=$3 where id=$1`, id, hash, in.MustChangePassword); err != nil {
		web.Internal(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `delete from sessions where user_id=$1`, id); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := Auditar(r.Context(), tx, actor.ID, "senha.redefinida", "user", itoa(id), nil); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// deleteUser apaga a conta. Se ela tem histórico (orçamentos, movimentos de
// estoque...), a linha fica preservada como excluída para manter a cadeia.
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	actor := Usuario(r)
	id := web.PathID(r)
	target, err := s.loadUser(r.Context(), id)
	if web.IsNoRows(err) {
		web.NotFound(w, "Pessoa não encontrada.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if !canManage(actor, target) || id == actor.ID || !actor.IsAdmin() {
		web.Forbidden(w, "Você não pode excluir esta conta. Desative-a ou peça ao administrador.")
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	for _, check := range s.Ganchos.Desativacao {
		if msg, err := check(r.Context(), tx, id); err != nil {
			web.Internal(w, r, err)
			return
		} else if msg != "" {
			web.Conflict(w, msg)
			return
		}
	}
	if _, err := tx.Exec(r.Context(), `delete from sessions where user_id=$1`, id); err != nil {
		web.Internal(w, r, err)
		return
	}
	mode := "apagada"
	if _, err := tx.Exec(r.Context(), `savepoint del`); err != nil {
		web.Internal(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `delete from users where id=$1`, id); err != nil {
		if !web.IsForeignKeyViolation(err) {
			web.Internal(w, r, err)
			return
		}
		mode = "preservada"
		if _, err := tx.Exec(r.Context(), `rollback to savepoint del`); err != nil {
			web.Internal(w, r, err)
			return
		}
		// Libera o login para reuso mantendo a linha para o histórico.
		if _, err := tx.Exec(r.Context(), `update users set active=false, deleted_at=now(),
			login = left(login, 40) || '.excluido' || id where id=$1`, id); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	if err := Auditar(r.Context(), tx, actor.ID, "pessoa.excluida", "user", itoa(id), map[string]any{"login": target.Login, "modo": mode}); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]string{"modo": mode})
}
