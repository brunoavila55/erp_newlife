// Package stc é o cliente da API (não oficial) da STC, o rastreador contratado.
// É o único pacote que conhece o formato da STC; o resto do código usa os tipos
// Veiculo e Posicao daqui.
package stc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Config do cliente. Só BaseURL, Username, Password e ClientSlug são
// obrigatórios.
type Config struct {
	BaseURL    string // ex.: https://ap3.stc.srv.br/integration/prod/sys/
	Username   string
	Password   string
	ClientSlug string         // "dfensul": vai no campo key de toda chamada
	Location   *time.Location // fuso das datas da STC (padrão America/Sao_Paulo)

	HTTPClient     *http.Client
	RequestTimeout time.Duration // padrão 10s
	// A STC limita a ~120 requisições por janela de ~5 min (X-Ratelimit-Limit,
	// visto em 2026-10-06); 0,35 req/s dá ~105 e não toma 429.
	RatePerSecond float64       // padrão 0.35
	MaxAttempts   int           // padrão 4 (falhas de rede e 5xx)
	BaseBackoff   time.Duration // padrão 500ms
	// A STC devolve 429 com uso contínuo. Nesses casos espera Retry-After ou
	// RateLimitBackoff dobrando a cada vez (30s, 1min, 2min, 4min).
	RateLimitWaits   int           // padrão 4
	RateLimitBackoff time.Duration // padrão 30s
	Logger           *slog.Logger
	// Antes é chamada antes de cada requisição, login incluso. Se devolver
	// erro, a requisição não sai e o erro volta para quem chamou, sem nova
	// tentativa (o rastreador usa para pausar a coleta).
	Antes func(context.Context) error
}

// Cliente fala com a STC. É seguro para uso concorrente: todas as chamadas
// passam pelo mesmo rate limiter e compartilham a sessão.
type Cliente struct {
	cfg     Config
	http    *http.Client
	limiter *rate.Limiter
	log     *slog.Logger
	now     func() time.Time

	loginMu sync.Mutex // serializa logins
	mu      sync.RWMutex
	sess    *session
}

type session struct {
	token     string
	userID    int
	expiresAt time.Time
	variables json.RawMessage // preferências do usuário; o report/get exige o objeto completo
}

// Renova a sessão quando faltar menos que isso para o token expirar.
const refreshBefore = 10 * time.Minute

// ErrAutenticacao indica que a STC recusou as credenciais ou o token.
var ErrAutenticacao = errors.New("stc: falha de autenticação")

// ErrLimiteRequisicoes indica que a STC continuou devolvendo 429 mesmo depois das

// rateLimitError é um 429, com o Retry-After (se veio) e os cabeçalhos de
// rate limit, para descobrirmos o limite real da STC.
type rateLimitError struct {
	retryAfter time.Duration
	headers    string
}

func (e *rateLimitError) Error() string {
	return "HTTP 429 " + e.headers
}

func (e *rateLimitError) Unwrap() error { return ErrLimiteRequisicoes }

// ErroAPI é uma resposta com success=false.
type ErroAPI struct {
	Path      string
	Msg       string
	Exception string
}

func (e *ErroAPI) Error() string {
	if e.Exception != "" {
		return fmt.Sprintf("stc %s: %s (%s)", e.Path, e.Msg, e.Exception)
	}
	return fmt.Sprintf("stc %s: %s", e.Path, e.Msg)
}

func Novo(cfg Config) *Cliente {
	if cfg.Location == nil {
		loc, err := time.LoadLocation("America/Sao_Paulo")
		if err != nil {
			loc = time.FixedZone("-03", -3*3600)
		}
		cfg.Location = loc
	}
	if cfg.RequestTimeout == 0 {
		cfg.RequestTimeout = 10 * time.Second
	}
	if cfg.RatePerSecond == 0 {
		cfg.RatePerSecond = 0.35
	}
	if cfg.MaxAttempts == 0 {
		cfg.MaxAttempts = 4
	}
	if cfg.BaseBackoff == 0 {
		cfg.BaseBackoff = 500 * time.Millisecond
	}
	if cfg.RateLimitWaits == 0 {
		cfg.RateLimitWaits = 4
	}
	if cfg.RateLimitBackoff == 0 {
		cfg.RateLimitBackoff = 30 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if !strings.HasSuffix(cfg.BaseURL, "/") {
		cfg.BaseURL += "/"
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	return &Cliente{
		cfg:     cfg,
		http:    hc,
		limiter: rate.NewLimiter(rate.Limit(cfg.RatePerSecond), 1),
		log:     cfg.Logger.With("component", "stc"),
		now:     time.Now,
	}
}

// envelope é o formato comum das respostas da STC. O campo error às vezes
// vem como número, às vezes como string vazia.
type envelope struct {
	Success   bool            `json:"success"`
	Error     json.RawMessage `json:"error"`
	Msg       string          `json:"msg"`
	Exception string          `json:"exception"`
	Data      json.RawMessage `json:"data"`
	Token     string          `json:"token"`
}

// Mensagens de erro que tratamos como sessão inválida. A STC não documenta
// isso; a lista é defensiva.
var authMsg = regexp.MustCompile(`(?i)token|auth|unauthori|expir|jwt|sess|login|logged`)

// Login autentica e guarda a sessão. Normalmente não precisa ser chamado:
// as outras chamadas fazem login sob demanda.
func (c *Cliente) Login(ctx context.Context) error {
	_, err := c.login(ctx, nil)
	return err
}

// login faz login a menos que outra goroutine já tenha renovado a sessão
// desde que stale foi lida.
func (c *Cliente) login(ctx context.Context, stale *session) (*session, error) {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()

	if cur := c.current(); cur != nil && cur != stale && c.fresh(cur) {
		return cur, nil
	}

	body := map[string]any{
		"key":       c.cfg.ClientSlug,
		"user":      c.cfg.Username,
		"pass":      c.cfg.Password,
		"locale":    "pt",
		"variables": map[string]any{},
	}
	env, raw, err := c.post(ctx, "api/user/login", "", body)
	if err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	if !env.Success || env.Token == "" {
		return nil, fmt.Errorf("%w: login recusado: %s", ErrAutenticacao, env.Msg)
	}
	var data struct {
		ID        int             `json:"id"`
		Variables json.RawMessage `json:"variables"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil || data.ID == 0 {
		return nil, fmt.Errorf("login: resposta inesperada (%d bytes): %v", len(raw), err)
	}
	if len(data.Variables) == 0 || string(data.Variables) == "null" {
		data.Variables = json.RawMessage(`{"timeZone":-3}`)
	}
	s := &session{
		token:     env.Token,
		userID:    data.ID,
		expiresAt: jwtExpiry(env.Token, c.now()),
		variables: data.Variables,
	}
	c.mu.Lock()
	c.sess = s
	c.mu.Unlock()
	c.log.Info("login na STC", "user_id", s.userID, "expires_at", s.expiresAt)
	return s, nil
}

// DefinirTaxa muda o limite de requisições por segundo (cargas longas usam
// menos que o coletor, para não tomar 429).
func (c *Cliente) DefinirTaxa(perSecond float64) {
	c.limiter.SetLimit(rate.Limit(perSecond))
}

func (c *Cliente) current() *session {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sess
}

func (c *Cliente) fresh(s *session) bool {
	return s != nil && c.now().Add(refreshBefore).Before(s.expiresAt)
}

// jwtExpiry lê o exp do JWT sem validar a assinatura. Se não conseguir,
// assume 23h (o token da STC dura 24h).
func jwtExpiry(token string, now time.Time) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) == 3 {
		if b, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			var claims struct {
				Exp int64 `json:"exp"`
			}
			if json.Unmarshal(b, &claims) == nil && claims.Exp > 0 {
				return time.Unix(claims.Exp, 0)
			}
		}
	}
	return now.Add(23 * time.Hour)
}

// call faz uma chamada autenticada. build recebe a sessão para montar o body
// (userId, key e variables dependem dela). Se a STC recusar o token, faz
// login de novo e repete uma vez.
func (c *Cliente) call(ctx context.Context, path string, build func(*session) map[string]any) (*envelope, []byte, error) {
	s := c.current()
	if !c.fresh(s) {
		var err error
		if s, err = c.login(ctx, s); err != nil {
			return nil, nil, err
		}
	}
	for attempt := 0; ; attempt++ {
		env, raw, err := c.post(ctx, path, s.token, build(s))
		authFail := errors.Is(err, ErrAutenticacao) || (err == nil && !env.Success && authMsg.MatchString(env.Msg+" "+env.Exception))
		if authFail && attempt == 0 {
			c.log.Warn("sessão recusada pela STC, fazendo login de novo", "path", path)
			if s, err = c.login(ctx, s); err != nil {
				return nil, nil, err
			}
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if !env.Success {
			apiErr := &ErroAPI{Path: path, Msg: env.Msg, Exception: env.Exception}
			if authFail {
				return nil, nil, fmt.Errorf("%w: %v", ErrAutenticacao, apiErr)
			}
			return nil, nil, apiErr
		}
		return env, raw, nil
	}
}

// post faz o POST com rate limit, timeout e retry com backoff exponencial e
// jitter. Repete só falhas transitórias (rede, 429, 5xx).
func (c *Cliente) post(ctx context.Context, path, token string, body any) (*envelope, []byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	failures, limited := 0, 0
	for {
		if err := c.limiter.Wait(ctx); err != nil {
			return nil, nil, err
		}
		if c.cfg.Antes != nil {
			if err := c.cfg.Antes(ctx); err != nil {
				return nil, nil, err
			}
		}
		env, raw, retry, err := c.do(ctx, path, token, payload)
		if err == nil {
			return env, raw, nil
		}
		if !retry || ctx.Err() != nil {
			return nil, nil, err
		}

		var wait time.Duration
		var rl *rateLimitError
		if errors.As(err, &rl) {
			limited++
			if limited > c.cfg.RateLimitWaits {
				return nil, nil, fmt.Errorf("stc %s: desistindo após %d esperas: %w", path, c.cfg.RateLimitWaits, err)
			}
			wait = max(rl.retryAfter, jitter(c.cfg.RateLimitBackoff<<(limited-1)))
			c.log.Warn("STC limitou as requisições, esperando", "path", path, "wait", wait.String(), "err", err)
		} else {
			failures++
			if failures >= c.cfg.MaxAttempts {
				return nil, nil, fmt.Errorf("stc %s: desistindo após %d tentativas: %w", path, c.cfg.MaxAttempts, err)
			}
			wait = jitter(min(c.cfg.BaseBackoff<<(failures-1), 30*time.Second))
			c.log.Warn("falha transitória na STC", "path", path, "attempt", failures, "err", err)
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, nil, err
		}
	}
}

func (c *Cliente) do(ctx context.Context, path, token string, payload []byte) (env *envelope, raw []byte, retry bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, true, err
	}
	defer resp.Body.Close()
	raw, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, true, err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, nil, false, fmt.Errorf("%w: HTTP %d", ErrAutenticacao, resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, nil, true, rateLimited(resp.Header)
	case resp.StatusCode >= 500:
		return nil, nil, true, fmt.Errorf("HTTP %d", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, nil, false, fmt.Errorf("stc %s: HTTP %d", path, resp.StatusCode)
	}
	env = &envelope{}
	if err := json.Unmarshal(raw, env); err != nil {
		return nil, nil, false, fmt.Errorf("stc %s: JSON inválido: %w", path, err)
	}
	return env, raw, false, nil
}

// jitter espera um tempo aleatório entre d/2 e d.
func jitter(d time.Duration) time.Duration {
	return d/2 + rand.N(d/2+1)
}

func rateLimited(h http.Header) *rateLimitError {
	e := &rateLimitError{}
	if secs, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil && secs > 0 {
		e.retryAfter = time.Duration(secs) * time.Second
	}
	var parts []string
	for k, v := range h {
		if lk := strings.ToLower(k); lk == "retry-after" || strings.Contains(lk, "ratelimit") {
			parts = append(parts, k+"="+strings.Join(v, ","))
		}
	}
	sort.Strings(parts)
	e.headers = strings.Join(parts, " ")
	return e
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
