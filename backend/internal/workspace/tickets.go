package workspace

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Ticket struct {
	ID            int64      `json:"id"`
	Number        int64      `json:"number"`
	Kind          string     `json:"kind"`
	RequesterName string     `json:"requester_name"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	Priority      string     `json:"priority"`
	Status        string     `json:"status"`
	TaskID        *int64     `json:"task_id"`
	TaskStatus    string     `json:"task_status"`
	HandledBy     string     `json:"handled_by"`
	HandledAt     *time.Time `json:"handled_at"`
	DiscardReason string     `json:"discard_reason"`
	CreatedAt     time.Time  `json:"created_at"`
}

const ticketCols = `k.id, k.number, k.kind, k.requester_name, k.title, k.description, k.priority, k.status, k.task_id,
	coalesce(t.status,''), coalesce(u.name,''), k.handled_at, k.discard_reason, k.created_at`
const ticketFrom = ` from tickets k left join tasks t on t.id=k.task_id left join users u on u.id=k.handled_by `

func scanTicket(row interface{ Scan(...any) error }) (Ticket, error) {
	var k Ticket
	err := row.Scan(&k.ID, &k.Number, &k.Kind, &k.RequesterName, &k.Title, &k.Description, &k.Priority, &k.Status, &k.TaskID,
		&k.TaskStatus, &k.HandledBy, &k.HandledAt, &k.DiscardReason, &k.CreatedAt)
	return k, err
}

func (a *App) listTickets(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "aberto"
	}
	where := `k.sector_id=$1 and k.status=$2`
	if status == "todos" {
		where = `k.sector_id=$1 and $2 = 'todos'`
	}
	rows, err := a.DB.Query(r.Context(), `select `+ticketCols+ticketFrom+`where `+where+`
		order by case k.priority when 'alta' then 0 when 'media' then 1 else 2 end, k.created_at desc limit 300`, a.P.Setor(r), status)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Ticket{}
	for rows.Next() {
		k, err := scanTicket(rows)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, k)
	}
	web.JSON(w, http.StatusOK, list)
}

// rescueTicket: quem resgata vira responsável por uma tarefa criada a partir
// do ticket. Exige Tarefas liberado para escrita no setor.
func (a *App) rescueTicket(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	cfg, err := a.P.Modulo(r.Context(), u, modulos.Tarefas)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if !cfg.Enabled || (cfg.ReadOnly && !u.IsAdmin()) {
		web.Forbidden(w, "Para resgatar tickets, o módulo Tarefas precisa estar liberado para escrita no seu setor.")
		return
	}
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var k Ticket
	var sector int64
	err = tx.QueryRow(r.Context(), `select id, number, sector_id, requester_name, title, description, priority, status, created_at
		from tickets where id=$1 and sector_id=$2 for update`, web.PathID(r), a.P.Setor(r)).
		Scan(&k.ID, &k.Number, &sector, &k.RequesterName, &k.Title, &k.Description, &k.Priority, &k.Status, &k.CreatedAt)
	if err != nil {
		web.NotFound(w, "Ticket não encontrado.")
		return
	}
	if k.Status != "aberto" {
		web.Conflict(w, "Este ticket já foi tratado por outra pessoa.")
		return
	}
	desc := fmt.Sprintf("Ticket #%d aberto por %s em %s.\n\n%s", k.Number, k.RequesterName, k.CreatedAt.In(saoPaulo).Format("02/01/2006 15:04"), k.Description)
	var taskID int64
	if err := tx.QueryRow(r.Context(), `insert into tasks (sector_id, title, description, priority, created_by, assignee_id) values ($1,$2,$3,$4,$5,$5) returning id`,
		sector, fmt.Sprintf("Ticket #%d: %s", k.Number, k.Title), desc, k.Priority, u.ID).Scan(&taskID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `update tickets set status='resgatado', task_id=$2, handled_by=$3, handled_at=now() where id=$1`, k.ID, taskID, u.ID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"task_id": taskID, "number": k.Number})
}

func (a *App) discardTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Reason = web.Trim(in.Reason, 300)
	if in.Reason == "" {
		web.BadRequest(w, "Informe o motivo do descarte.")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `update tickets set status='descartado', handled_by=$3, handled_at=now(), discard_reason=$4
		where id=$1 and sector_id=$2 and status='aberto'`, web.PathID(r), a.P.Setor(r), plataforma.Usuario(r).ID, in.Reason)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Conflict(w, "Este ticket já foi tratado.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- tela de acesso (sem login) ----------

// ticketSectors: setores que aceitam pedidos e têm Tickets liberado para escrita.
func (a *App) ticketSectors(ctx context.Context) ([]person, error) {
	rows, err := a.DB.Query(ctx, `select id, name from sectors where accepts_tickets order by name`)
	if err != nil {
		return nil, err
	}
	var all []person
	for rows.Next() {
		var p person
		rows.Scan(&p.ID, &p.Name)
		all = append(all, p)
	}
	rows.Close()
	out := []person{}
	for _, s := range all {
		cfg, err := a.P.ModuloDoSetor(ctx, s.ID, modulos.Tickets)
		if err != nil {
			return nil, err
		}
		if cfg.Enabled && !cfg.ReadOnly {
			out = append(out, s)
		}
	}
	return out, nil
}

// publicSectors: o que a tela de acesso oferece sem login.
func (a *App) publicSectors(w http.ResponseWriter, r *http.Request) {
	sectors, err := a.ticketSectors(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	plans, err := a.planSector(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	cities := []map[string]any{}
	rows, err := a.DB.Query(r.Context(), `select id, name from cities where active and abbreviation <> '' order by position, name`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var id int64
		var name string
		rows.Scan(&id, &name)
		cities = append(cities, map[string]any{"id": id, "name": name})
	}
	rows.Close()
	web.JSON(w, http.StatusOK, map[string]any{"tickets": sectors, "plans": plans != nil, "plan_cities": cities})
}

func (a *App) publicTicket(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-ERP") != "1" {
		web.Forbidden(w, "Requisição recusada.")
		return
	}
	var in struct {
		SectorID      int64  `json:"sector_id"`
		RequesterName string `json:"requester_name"`
		Title         string `json:"title"`
		Description   string `json:"description"`
		Priority      string `json:"priority"`
	}
	if !web.DecodeLimit(w, r, &in, 16<<10) {
		return
	}
	in.RequesterName = web.Trim(in.RequesterName, 120)
	in.Title = web.Trim(in.Title, 200)
	in.Description = web.Trim(in.Description, 4000)
	if in.RequesterName == "" || in.Title == "" || in.Description == "" {
		web.BadRequest(w, "Preencha seu nome, o assunto e a descrição.")
		return
	}
	if !slices.Contains(priorities, in.Priority) {
		in.Priority = "media"
	}
	sectors, err := a.ticketSectors(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if len(sectors) == 1 {
		in.SectorID = sectors[0].ID
	}
	if !slices.ContainsFunc(sectors, func(p person) bool { return p.ID == in.SectorID }) {
		web.BadRequest(w, "Escolha o setor que vai receber o pedido.")
		return
	}
	ip := plataforma.ClientIP(r)
	if !a.ticketLimit.Permite(ip) {
		web.Error(w, http.StatusTooManyRequests, "muitas_tentativas", "Muitos tickets abertos deste computador. Aguarde alguns minutos.")
		return
	}
	var number int64
	if err := a.DB.QueryRow(r.Context(), `insert into tickets (sector_id, requester_name, title, description, priority, origin_ip)
		values ($1,$2,$3,$4,$5,$6) returning number`, in.SectorID, in.RequesterName, in.Title, in.Description, in.Priority, ip).Scan(&number); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, map[string]int64{"number": number})
}

// ---------- pedidos de criação de plano ----------

func (a *App) planSector(ctx context.Context) (*person, error) {
	var p person
	err := a.DB.QueryRow(ctx, `select id, name from sectors where receives_plans`).Scan(&p.ID, &p.Name)
	if web.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cfg, err := a.P.ModuloDoSetor(ctx, p.ID, modulos.Tickets)
	if err != nil || !cfg.Enabled || cfg.ReadOnly {
		return nil, err
	}
	return &p, nil
}

var clientTypes = map[string]string{"fisica": "Pessoa física", "juridica": "Pessoa jurídica", "outro": "Outro"}

func brl(cents int64) string { return fmt.Sprintf("%d,%02d", cents/100, cents%100) }

// physicalSuffix: os adicionais do plano de pessoa física dependem do valor.
func physicalSuffix(cents int64) string {
	switch {
	case cents < 8990:
		return ""
	case cents < 10500:
		return "COMBO"
	case cents < 12990:
		return "COMBO + EDU"
	default:
		return "COMBO + EDU + YOUPLAY"
	}
}

// PlanName monta o nome no padrão do sistema de cobrança:
// "SGB 600MB 24 MESES 169,90 + IP FIXO - COMBO".
func PlanName(abbr string, mb, months int, cents int64, fixedIP bool, clientType, other string) string {
	period := "MESES"
	if months == 1 {
		period = "MÊS"
	}
	name := fmt.Sprintf("%s %dMB %d %s %s", abbr, mb, months, period, brl(cents))
	if fixedIP {
		name += " + IP FIXO"
	}
	suffix := ""
	switch clientType {
	case "fisica":
		suffix = physicalSuffix(cents)
	case "juridica":
		suffix = "PES JUR"
	case "outro":
		suffix = strings.ToUpper(other)
	}
	if suffix != "" {
		name += " - " + suffix
	}
	return name
}

func (a *App) publicPlan(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-ERP") != "1" {
		web.Forbidden(w, "Requisição recusada.")
		return
	}
	var in struct {
		RequesterName string `json:"requester_name"`
		CityID        int64  `json:"city_id"`
		SpeedMB       int    `json:"speed_mb"`
		Months        int    `json:"months"`
		ValueCents    int64  `json:"value_cents"`
		FixedIP       bool   `json:"fixed_ip"`
		ClientType    string `json:"client_type"`
		ClientOther   string `json:"client_other"`
	}
	if !web.DecodeLimit(w, r, &in, 16<<10) {
		return
	}
	in.RequesterName = web.Trim(in.RequesterName, 120)
	in.ClientOther = web.Trim(in.ClientOther, 40)
	var cityName, abbr string
	a.DB.QueryRow(r.Context(), `select name, abbreviation from cities where id=$1 and active`, in.CityID).Scan(&cityName, &abbr)
	switch {
	case in.RequesterName == "":
		web.BadRequest(w, "Informe seu nome.")
		return
	case abbr == "":
		web.BadRequest(w, "Escolha a cidade.")
		return
	case in.SpeedMB < 1 || in.SpeedMB > 100000:
		web.BadRequest(w, "Velocidade inválida.")
		return
	case in.Months < 1 || in.Months > 120:
		web.BadRequest(w, "Meses de contrato inválidos.")
		return
	case in.ValueCents < 1 || in.ValueCents > 100_000_000:
		web.BadRequest(w, "Valor inválido.")
		return
	case clientTypes[in.ClientType] == "":
		web.BadRequest(w, "Escolha o tipo de cliente.")
		return
	case in.ClientType == "outro" && in.ClientOther == "":
		web.BadRequest(w, "Descreva o tipo de cliente.")
		return
	}
	sector, err := a.planSector(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if sector == nil {
		web.Error(w, http.StatusServiceUnavailable, "indisponivel", "Nenhum setor está recebendo pedidos de plano no momento.")
		return
	}
	ip := plataforma.ClientIP(r)
	if !a.planLimit.Permite(ip) {
		web.Error(w, http.StatusTooManyRequests, "muitas_tentativas", "Muitos planos pedidos deste computador. Aguarde alguns minutos.")
		return
	}
	name := PlanName(abbr, in.SpeedMB, in.Months, in.ValueCents, in.FixedIP, in.ClientType, in.ClientOther)
	client := clientTypes[in.ClientType]
	if in.ClientType == "outro" {
		client = in.ClientOther
	}
	ipText := map[bool]string{true: "Sim", false: "Não"}[in.FixedIP]
	desc := fmt.Sprintf("Criação de plano.\n\nPlano: %s\nCidade: %s\nVelocidade: %d MB\nContrato: %d meses\nValor: R$ %s\nIP fixo: %s\nCliente: %s",
		name, cityName, in.SpeedMB, in.Months, brl(in.ValueCents), ipText, client)
	var number int64
	if err := a.DB.QueryRow(r.Context(), `insert into tickets (sector_id, kind, requester_name, title, description, origin_ip)
		values ($1,'plano',$2,$3,$4,$5) returning number`, sector.ID, in.RequesterName, name, desc, ip).Scan(&number); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, map[string]any{"number": number, "plan": name})
}

// publicPlans: histórico público dos pedidos de plano, com a situação.
func (a *App) publicPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select k.number, k.title, k.requester_name, k.status, coalesce(t.status,''), coalesce(u.name,''), k.created_at
		from tickets k left join tasks t on t.id=k.task_id left join users u on u.id=k.handled_by
		where k.kind='plano' order by k.created_at desc limit 200`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type plan struct {
		Number    int64     `json:"number"`
		Plan      string    `json:"plan"`
		Requester string    `json:"requester"`
		Situation string    `json:"situation"`
		HandledBy string    `json:"handled_by"`
		CreatedAt time.Time `json:"created_at"`
	}
	list := []plan{}
	for rows.Next() {
		var p plan
		var status, taskStatus string
		rows.Scan(&p.Number, &p.Plan, &p.Requester, &status, &taskStatus, &p.HandledBy, &p.CreatedAt)
		switch {
		case status == "descartado":
			p.Situation = "descartado"
		case status == "resgatado" && taskStatus == "concluida":
			p.Situation = "feito"
		case status == "resgatado":
			p.Situation = "andamento"
		default:
			p.Situation = "aguardando"
		}
		list = append(list, p)
	}
	web.JSON(w, http.StatusOK, list)
}
