// Package plataforma é o núcleo do ERP: sessões, pessoas, setores, cidades,
// módulos por setor e a guarda de acesso usada por todos os módulos.
package plataforma

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/config"
	"newlife-erp/internal/db"
	"newlife-erp/internal/modulos"
	"newlife-erp/internal/web"
)

type Server struct {
	DB      *pgxpool.Pool
	Cfg     config.Config
	Mux     *http.ServeMux
	Ganchos Ganchos
	limiter *limiter
}

func New(pool *pgxpool.Pool, cfg config.Config) *Server {
	s := &Server{DB: pool, Cfg: cfg, Mux: http.NewServeMux(), limiter: newLimiter(10, 15*time.Minute)}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return web.Recoverer(web.LogRequests(s.Mux))
}

// Acesso descreve quem pode chamar uma rota.
type Acesso struct {
	// Modulo exigido (chave do catálogo). Vazio: basta estar autenticado.
	Modulo string
	// Papel mínimo (usuario, admin, superadmin). Vazio = usuario.
	Papel string
	// Funcoes: a pessoa precisa ter uma delas (admin dispensa).
	Funcoes []string
	// Leitura marca rotas que não alteram dados mesmo sendo POST (ex.: prévia),
	// liberadas em módulos somente leitura.
	Leitura bool
	// LiberadaNaTrocaDeSenha permite a rota enquanto a troca de senha é obrigatória.
	LiberadaNaTrocaDeSenha bool
}

type User struct {
	ID                 int64     `json:"id"`
	Login              string    `json:"login"`
	Name               string    `json:"name"`
	Email              string    `json:"email"`
	Role               string    `json:"role"`
	SectorID           int64     `json:"sector_id"`
	SectorName         string    `json:"sector_name"`
	CityID             *int64    `json:"city_id"`
	CityName           string    `json:"city_name"`
	WhatsApp           string    `json:"whatsapp"`
	Functions          []string  `json:"functions"`
	Active             bool      `json:"active"`
	MustChangePassword bool      `json:"must_change_password"`
	CreatedAt          time.Time `json:"created_at"`
}

func (u User) IsSuperadmin() bool { return u.Role == modulos.PapelSuperadmin }
func (u User) IsAdmin() bool      { return modulos.AlcancaPapel(u.Role, modulos.PapelAdmin) }
func (u User) Has(fn string) bool { return slices.Contains(u.Functions, fn) }

// HasAny diz se a pessoa tem uma das funções; admin sempre tem.
func (u User) HasAny(fns ...string) bool {
	return modulos.AtendeFuncoes(u.Role, u.Functions, fns)
}

const userColumns = `u.id, u.login, u.name, u.email, u.role, u.sector_id, s.name, u.city_id, coalesce(c.name, ''),
	u.whatsapp, u.functions, u.active, u.must_change_password, u.created_at`

const userFrom = ` from users u join sectors s on s.id = u.sector_id left join cities c on c.id = u.city_id `

func scanUser(row pgx.Row) (User, error) { return scanUserWith(row) }

type ctxKey int

const (
	userKey ctxKey = iota
)

// Usuario devolve a pessoa autenticada da requisição.
func Usuario(r *http.Request) User { return r.Context().Value(userKey).(User) }

// Rota registra um handler protegido pela guarda de acesso.
func (s *Server) Rota(pattern string, ac Acesso, h http.HandlerFunc) {
	s.Mux.HandleFunc(pattern, s.guard(ac, h))
}

// Publica registra uma rota sem autenticação.
func (s *Server) Publica(pattern string, h http.HandlerFunc) {
	s.Mux.HandleFunc(pattern, h)
}

func mutating(r *http.Request) bool {
	return r.Method != http.MethodGet && r.Method != http.MethodHead
}

func (s *Server) guard(ac Acesso, next http.HandlerFunc) http.HandlerFunc {
	papel := ac.Papel
	if papel == "" {
		papel = modulos.PapelUsuario
	}
	return func(w http.ResponseWriter, r *http.Request) {
		// Defesa contra CSRF: o cookie é SameSite=Strict e toda escrita exige
		// um cabeçalho que formulários de outros sites não conseguem enviar.
		if mutating(r) && r.Header.Get("X-ERP") != "1" {
			web.Forbidden(w, "Requisição recusada.")
			return
		}
		u, err := s.sessionUser(w, r)
		if err != nil {
			web.Error(w, http.StatusUnauthorized, "nao_autenticado", "Sua sessão terminou. Entre novamente.")
			return
		}
		if u.MustChangePassword && !ac.LiberadaNaTrocaDeSenha {
			web.Error(w, http.StatusForbidden, "troca_de_senha", "Crie uma senha nova para continuar.")
			return
		}
		if !modulos.AlcancaPapel(u.Role, papel) || !modulos.AtendeFuncoes(u.Role, u.Functions, ac.Funcoes) {
			web.Forbidden(w, "")
			return
		}
		if ac.Modulo != "" {
			cfg, err := s.moduleConfig(r.Context(), u, ac.Modulo)
			if err != nil {
				web.Internal(w, r, err)
				return
			}
			if !cfg.Enabled {
				web.Error(w, http.StatusForbidden, "modulo_desligado", "Este módulo não está disponível para o seu setor.")
				return
			}
			if cfg.ReadOnly && mutating(r) && !ac.Leitura && !u.IsAdmin() {
				web.Error(w, http.StatusForbidden, "somente_leitura", "Este módulo está em modo somente leitura para o seu setor.")
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	}
}

type ModuleConfig struct {
	Key       string `json:"key"`
	Enabled   bool   `json:"enabled"`
	ReadOnly  bool   `json:"read_only"`
	DataScope string `json:"data_scope"`
}

// moduleConfig resolve a configuração do módulo para o setor da pessoa.
// Módulo inexistente ou ainda não implementado falha fechado.
func (s *Server) moduleConfig(ctx context.Context, u User, key string) (ModuleConfig, error) {
	def, ok := modulos.Buscar(key)
	if !ok || !def.Pronto {
		return ModuleConfig{Key: key}, nil
	}
	if !modulos.AlcancaPapel(u.Role, def.Papel) || !modulos.AtendeFuncoes(u.Role, u.Functions, def.Funcoes) {
		return ModuleConfig{Key: key}, nil
	}
	cfg := ModuleConfig{Key: key, Enabled: true, DataScope: def.Escopos[0]}
	if u.IsSuperadmin() || def.Fixo {
		return cfg, nil
	}
	err := s.DB.QueryRow(ctx, `select enabled, read_only, data_scope from sector_modules where sector_id=$1 and module_key=$2`,
		u.SectorID, key).Scan(&cfg.Enabled, &cfg.ReadOnly, &cfg.DataScope)
	if errors.Is(err, pgx.ErrNoRows) {
		return cfg, nil
	}
	return cfg, err
}

// ErrSemCidade indica que a operação exige uma cidade e nenhuma foi escolhida.
var ErrSemCidade = errors.New("sem cidade")

// Cidade resolve a cidade em que a pessoa está operando. Quem não é admin
// opera sempre na própria cidade, mesmo que envie outra. Admin escolhe pelo
// cabeçalho X-Cidade e, sem ele, usa a cidade da própria conta.
func (s *Server) Cidade(r *http.Request) (int64, error) {
	u := Usuario(r)
	if !u.IsAdmin() {
		if u.CityID == nil {
			return 0, ErrSemCidade
		}
		return *u.CityID, nil
	}
	if raw := r.Header.Get("X-Cidade"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err == nil {
			var ok bool
			if err := s.DB.QueryRow(r.Context(), `select exists(select 1 from cities where id=$1 and active)`, id).Scan(&ok); err != nil {
				return 0, err
			}
			if ok {
				return id, nil
			}
		}
		return 0, ErrSemCidade
	}
	if u.CityID != nil {
		return *u.CityID, nil
	}
	return 0, ErrSemCidade
}

// CidadeOuErro escreve a resposta de erro quando não há cidade e devolve false.
func (s *Server) CidadeOuErro(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := s.Cidade(r)
	if errors.Is(err, ErrSemCidade) {
		web.Error(w, http.StatusBadRequest, "sem_cidade", "Escolha a cidade no topo da tela para continuar.")
		return 0, false
	}
	if err != nil {
		web.Internal(w, r, err)
		return 0, false
	}
	return id, true
}

// Setor resolve o setor cujos dados a pessoa está vendo. O superadmin pode
// trocar pelo cabeçalho X-Setor; os demais veem sempre o próprio setor.
func (s *Server) Setor(r *http.Request) int64 {
	u := Usuario(r)
	if u.IsSuperadmin() {
		if id, err := strconv.ParseInt(r.Header.Get("X-Setor"), 10, 64); err == nil && id > 0 {
			return id
		}
	}
	return u.SectorID
}

// Auditar grava um evento de auditoria. Falhas são devolvidas ao chamador
// para que a ação e o registro fiquem na mesma transação quando preciso.
func Auditar(ctx context.Context, q db.Querier, actor int64, action, entityType, entityID string, data any) error {
	_, err := q.Exec(ctx, `insert into audit_events (actor_id, action, entity_type, entity_id, data) values ($1,$2,$3,$4,$5)`,
		actor, action, entityType, entityID, data)
	return err
}

// Modulo devolve a configuração de um módulo para a pessoa (habilitado,
// somente leitura), já considerando papel, funções e setor.
func (s *Server) Modulo(ctx context.Context, u User, key string) (ModuleConfig, error) {
	return s.moduleConfig(ctx, u, key)
}

// ModuloDoSetor devolve a configuração de um módulo pronto para um setor,
// sem considerar a pessoa (usado nas rotas públicas).
func (s *Server) ModuloDoSetor(ctx context.Context, sectorID int64, key string) (ModuleConfig, error) {
	def, ok := modulos.Buscar(key)
	if !ok || !def.Pronto {
		return ModuleConfig{Key: key}, nil
	}
	cfg := ModuleConfig{Key: key, Enabled: true, DataScope: def.Escopos[0]}
	err := s.DB.QueryRow(ctx, `select enabled, read_only, data_scope from sector_modules where sector_id=$1 and module_key=$2`,
		sectorID, key).Scan(&cfg.Enabled, &cfg.ReadOnly, &cfg.DataScope)
	if errors.Is(err, pgx.ErrNoRows) {
		return cfg, nil
	}
	return cfg, err
}

// ClientIP devolve o IP do cliente (X-Real-IP do proxy ou a conexão).
func ClientIP(r *http.Request) string { return clientIP(r) }

// Limitador conta eventos por chave numa janela de tempo (ex.: tickets por IP).
type Limitador struct{ l *limiter }

func NovoLimitador(max int, janela time.Duration) Limitador {
	return Limitador{newLimiter(max, janela)}
}

func (l Limitador) Permite(chave string) bool { return l.l.allow(chave) }
