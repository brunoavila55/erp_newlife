package plataforma

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/web"
)

type Sector struct {
	ID             int64          `json:"id"`
	Name           string         `json:"name"`
	AcceptsTickets bool           `json:"accepts_tickets"`
	ReceivesPlans  bool           `json:"receives_plans"`
	People         int            `json:"people"`
	Modules        []ModuleConfig `json:"modules"`
}

type City struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Abbreviation string `json:"abbreviation"`
	Active       bool   `json:"active"`
	Position     int    `json:"position"`
}

func (s *Server) listSectors(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `select s.id, s.name, s.accepts_tickets, s.receives_plans,
		(select count(*) from users u where u.sector_id = s.id and u.deleted_at is null)
		from sectors s order by s.name`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	list := []Sector{}
	for rows.Next() {
		var sec Sector
		if err := rows.Scan(&sec.ID, &sec.Name, &sec.AcceptsTickets, &sec.ReceivesPlans, &sec.People); err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		list = append(list, sec)
	}
	rows.Close()
	cfgRows, err := s.DB.Query(r.Context(), `select sector_id, module_key, enabled, read_only, data_scope from sector_modules`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	stored := map[int64]map[string]ModuleConfig{}
	for cfgRows.Next() {
		var sid int64
		var c ModuleConfig
		if err := cfgRows.Scan(&sid, &c.Key, &c.Enabled, &c.ReadOnly, &c.DataScope); err != nil {
			cfgRows.Close()
			web.Internal(w, r, err)
			return
		}
		if stored[sid] == nil {
			stored[sid] = map[string]ModuleConfig{}
		}
		stored[sid][c.Key] = c
	}
	cfgRows.Close()
	for i := range list {
		list[i].Modules = []ModuleConfig{}
		for _, d := range modulos.Definicoes {
			c, ok := stored[list[i].ID][d.Key]
			if !ok {
				c = ModuleConfig{Key: d.Key, Enabled: true, DataScope: d.Escopos[0]}
			}
			list[i].Modules = append(list[i].Modules, c)
		}
	}
	web.JSON(w, http.StatusOK, list)
}

func (s *Server) saveSector(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name           string         `json:"name"`
		AcceptsTickets bool           `json:"accepts_tickets"`
		ReceivesPlans  bool           `json:"receives_plans"`
		Modules        []ModuleConfig `json:"modules"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(in.Name, 80)
	if in.Name == "" {
		web.BadRequest(w, "Informe o nome do setor.")
		return
	}
	for _, m := range in.Modules {
		d, ok := modulos.Buscar(m.Key)
		if !ok {
			web.BadRequest(w, "Módulo desconhecido: "+m.Key+".")
			return
		}
		if !slices.Contains(d.Escopos, m.DataScope) {
			web.BadRequest(w, "Escopo inválido para "+d.Nome+".")
			return
		}
		if d.Fixo && !m.Enabled {
			web.BadRequest(w, d.Nome+" não pode ser desligado.")
			return
		}
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	id := web.PathID(r)
	if in.ReceivesPlans {
		// Só um setor recebe os pedidos de plano: os outros deixam de receber.
		if _, err := tx.Exec(r.Context(), `update sectors set receives_plans=false where receives_plans and id <> $1`, id); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	if id == 0 {
		err = tx.QueryRow(r.Context(), `insert into sectors (name, accepts_tickets, receives_plans) values ($1,$2,$3) returning id`, in.Name, in.AcceptsTickets, in.ReceivesPlans).Scan(&id)
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = tx.Exec(r.Context(), `update sectors set name=$2, accepts_tickets=$3, receives_plans=$4 where id=$1`, id, in.Name, in.AcceptsTickets, in.ReceivesPlans)
		if err == nil && tag.RowsAffected() == 0 {
			web.NotFound(w, "Setor não encontrado.")
			return
		}
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe um setor com esse nome.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for _, m := range in.Modules {
		if _, err := tx.Exec(r.Context(), `insert into sector_modules (sector_id, module_key, enabled, read_only, data_scope, updated_at)
			values ($1,$2,$3,$4,$5,now()) on conflict (sector_id, module_key) do update
			set enabled=excluded.enabled, read_only=excluded.read_only, data_scope=excluded.data_scope, updated_at=now()`,
			id, m.Key, m.Enabled, m.ReadOnly, m.DataScope); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	if err := Auditar(r.Context(), tx, Usuario(r).ID, "setor.salvo", "sector", itoa(id), in); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (s *Server) deleteSector(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	var people int
	s.DB.QueryRow(r.Context(), `select count(*) from users where sector_id=$1`, id).Scan(&people)
	if people > 0 {
		web.Conflict(w, "O setor ainda tem pessoas. Mova-as para outro setor antes de excluir.")
		return
	}
	_, err := s.DB.Exec(r.Context(), `delete from sectors where id=$1`, id)
	if web.IsForeignKeyViolation(err) {
		web.Conflict(w, "O setor tem registros vinculados e não pode ser excluído.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) listCities(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `select id, name, abbreviation, active, position from cities order by position, name`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []City{}
	for rows.Next() {
		var c City
		if err := rows.Scan(&c.ID, &c.Name, &c.Abbreviation, &c.Active, &c.Position); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, c)
	}
	web.JSON(w, http.StatusOK, list)
}

func (s *Server) saveCity(w http.ResponseWriter, r *http.Request) {
	var in City
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(in.Name, 80)
	in.Abbreviation = strings.ToUpper(web.Trim(in.Abbreviation, 5))
	if in.Name == "" {
		web.BadRequest(w, "Informe o nome da cidade.")
		return
	}
	id := web.PathID(r)
	var err error
	if id == 0 {
		err = s.DB.QueryRow(r.Context(), `insert into cities (name, abbreviation, active, position) values ($1, $2, true, $3) returning id`, in.Name, in.Abbreviation, in.Position).Scan(&id)
	} else {
		if !in.Active {
			var people int
			s.DB.QueryRow(r.Context(), `select count(*) from users where city_id=$1 and active`, id).Scan(&people)
			if people > 0 {
				web.Conflict(w, "Ainda há pessoas ativas nesta cidade. Mude a cidade delas antes de desativar.")
				return
			}
		}
		_, err = s.DB.Exec(r.Context(), `update cities set name=$2, active=$3, position=$4, abbreviation=$5 where id=$1`, id, in.Name, in.Active, in.Position, in.Abbreviation)
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe uma cidade com esse nome.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

// ---------- contexto ----------

type navItem struct {
	modulos.Item
	Modulo   string `json:"modulo"`
	ReadOnly bool   `json:"read_only"`
}

type navGroup struct {
	Key   string    `json:"key"`
	Nome  string    `json:"nome"`
	Icone string    `json:"icone"`
	Itens []navItem `json:"itens"`
}

// contexto devolve tudo que a interface precisa para montar a navegação:
// a pessoa, os módulos liberados (com somente leitura), as cidades e,
// para o superadmin, os setores que ele pode visualizar.
func (s *Server) contexto(w http.ResponseWriter, r *http.Request) {
	u := Usuario(r)
	// groups é o menu lateral (uso diário); config, a tela de Configurações.
	groups := []navGroup{}
	config := []navGroup{}
	enabled := map[string]ModuleConfig{}
	for _, cat := range modulos.Categorias {
		g := navGroup{Key: cat.Key, Nome: cat.Nome, Icone: cat.Icone, Itens: []navItem{}}
		c := navGroup{Key: cat.Key, Nome: cat.Nome, Icone: cat.Icone, Itens: []navItem{}}
		for _, d := range modulos.Definicoes {
			if d.Categoria != cat.Key {
				continue
			}
			cfg, err := s.moduleConfig(r.Context(), u, d.Key)
			if err != nil {
				web.Internal(w, r, err)
				return
			}
			if !cfg.Enabled {
				continue
			}
			enabled[d.Key] = cfg
			for _, it := range d.Itens {
				if !modulos.AlcancaPapel(u.Role, it.Papel) || !modulos.AtendeFuncoes(u.Role, u.Functions, it.Funcoes) {
					continue
				}
				ni := navItem{Item: it, Modulo: d.Key, ReadOnly: cfg.ReadOnly && !u.IsAdmin()}
				if it.Config {
					c.Itens = append(c.Itens, ni)
				} else {
					g.Itens = append(g.Itens, ni)
				}
			}
		}
		if len(g.Itens) > 0 {
			groups = append(groups, g)
		}
		if len(c.Itens) > 0 {
			config = append(config, c)
		}
	}
	cities := []City{}
	rows, err := s.DB.Query(r.Context(), `select id, name, abbreviation, active, position from cities where active order by position, name`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var c City
		rows.Scan(&c.ID, &c.Name, &c.Abbreviation, &c.Active, &c.Position)
		cities = append(cities, c)
	}
	rows.Close()
	sectors := []map[string]any{}
	if u.IsSuperadmin() {
		rows, err := s.DB.Query(r.Context(), `select id, name from sectors order by name`)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		for rows.Next() {
			var id int64
			var name string
			rows.Scan(&id, &name)
			sectors = append(sectors, map[string]any{"id": id, "name": name})
		}
		rows.Close()
	}
	web.JSON(w, http.StatusOK, map[string]any{
		"user":        u,
		"navegacao":     groups,
		"configuracoes": config,
		"modulos":       enabled,
		"cidades":       cities,
		"setores":       sectors,
		"funcoes":       modulos.Funcoes,
		"servidor_em":   time.Now(),
	})
}

// catalogo devolve as definições de módulos para a tela de setores.
func (s *Server) catalogo(w http.ResponseWriter, r *http.Request) {
	web.JSON(w, http.StatusOK, map[string]any{"categorias": modulos.Categorias, "modulos": modulos.Definicoes, "funcoes": modulos.Funcoes})
}

func (s *Server) routes() {
	m := s.Mux
	m.HandleFunc("GET /health", s.health)
	s.Publica("POST /api/auth/login", s.login)
	s.Publica("POST /api/auth/logout", s.logout)
	s.Rota("GET /api/contexto", Acesso{LiberadaNaTrocaDeSenha: true}, s.contexto)
	s.Rota("POST /api/auth/senha", Acesso{LiberadaNaTrocaDeSenha: true}, s.changeOwnPassword)

	// Admin gerencia o setor; estoquista gerencia os técnicos da própria
	// cidade (a checagem fina fica em cada handler).
	people := Acesso{}
	s.Rota("GET /api/pessoas", people, s.listUsers)
	s.Rota("POST /api/pessoas", people, s.createUser)
	s.Rota("PUT /api/pessoas/{id}", people, s.updateUser)
	s.Rota("POST /api/pessoas/{id}/senha", people, s.resetPassword)
	s.Rota("DELETE /api/pessoas/{id}", Acesso{Modulo: modulos.Pessoas, Papel: modulos.PapelAdmin}, s.deleteUser)

	super := Acesso{Modulo: modulos.Setores, Papel: modulos.PapelSuperadmin}
	s.Rota("GET /api/modulos", Acesso{Papel: modulos.PapelAdmin}, s.catalogo)
	s.Rota("GET /api/setores", Acesso{Papel: modulos.PapelAdmin}, s.listSectors)
	s.Rota("POST /api/setores", super, s.saveSector)
	s.Rota("PUT /api/setores/{id}", super, s.saveSector)
	s.Rota("DELETE /api/setores/{id}", super, s.deleteSector)
	s.Rota("GET /api/cidades", Acesso{}, s.listCities)
	s.Rota("POST /api/cidades", super, s.saveCity)
	s.Rota("PUT /api/cidades/{id}", super, s.saveCity)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.Ping(r.Context()); err != nil {
		web.Error(w, http.StatusServiceUnavailable, "banco_indisponivel", "Banco indisponível.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
