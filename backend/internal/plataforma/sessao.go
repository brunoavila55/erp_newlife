package plataforma

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"newlife-erp/internal/web"
)

const (
	cookieName = "erp_sessao"
	// A sessão vence após 7 dias sem uso e, de qualquer forma, após 30 dias.
	sessionIdle     = 7 * 24 * time.Hour
	sessionAbsolute = 30 * 24 * time.Hour
	minPassword     = 8
)

func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) setCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

var errNoSession = errors.New("sem sessão")

// sessionUser valida o cookie, renova a validade (no máximo uma vez por hora)
// e recarrega a pessoa do banco, para que desativação e troca de papel valham
// na hora.
func (s *Server) sessionUser(w http.ResponseWriter, r *http.Request) (User, error) {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return User{}, errNoSession
	}
	hash := tokenHash(c.Value)
	var expires, renewUntil time.Time
	u, err := scanUserWith(s.DB.QueryRow(r.Context(), `select `+userColumns+`, se.expires_at, se.renew_until
		from sessions se join users u on u.id = se.user_id
		join sectors s on s.id = u.sector_id left join cities c on c.id = u.city_id
		where se.token_hash = $1`, hash), &expires, &renewUntil)
	now := time.Now()
	if err != nil || !u.Active || now.After(expires) {
		if err == nil {
			s.DB.Exec(r.Context(), `delete from sessions where token_hash=$1`, hash)
		}
		s.clearCookie(w)
		return User{}, errNoSession
	}
	if next := minTime(now.Add(sessionIdle), renewUntil); next.Sub(expires) > time.Hour {
		if _, err := s.DB.Exec(r.Context(), `update sessions set expires_at=$2 where token_hash=$1`, hash, next); err == nil {
			s.setCookie(w, c.Value, next)
		}
	}
	return u, nil
}

func scanUserWith(row interface{ Scan(...any) error }, extra ...any) (User, error) {
	var u User
	dest := []any{&u.ID, &u.Login, &u.Name, &u.Email, &u.Role, &u.SectorID, &u.SectorName, &u.CityID, &u.CityName,
		&u.WhatsApp, &u.Functions, &u.Active, &u.MustChangePassword, &u.CreatedAt}
	err := row.Scan(append(dest, extra...)...)
	if u.Functions == nil {
		u.Functions = []string{}
	}
	return u, err
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func clientIP(r *http.Request) string {
	// O proxy (nginx) define X-Real-IP; sem ele, usa o endereço da conexão.
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-ERP") != "1" {
		web.Forbidden(w, "Requisição recusada.")
		return
	}
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	login := strings.ToLower(strings.TrimSpace(in.Login))
	key := clientIP(r) + "|" + login
	if !s.limiter.allow(key) {
		web.Error(w, http.StatusTooManyRequests, "muitas_tentativas", "Muitas tentativas. Aguarde alguns minutos e tente de novo.")
		return
	}
	var hash string
	u, err := scanUserWith(s.DB.QueryRow(r.Context(), `select `+userColumns+`, u.password_hash`+userFrom+
		`where u.login = $1 and u.deleted_at is null`, login), &hash)
	if err != nil || !u.Active || !CheckPassword(hash, in.Password) {
		if err != nil {
			// Mantém o tempo de resposta parecido com o de uma senha errada.
			CheckPassword("$2a$10$7EqJtq98hPqEX7fNZaFWoO5rUnfM1fYxH1jKuhkSDtFzHq8wVnXbS", in.Password)
		}
		web.Error(w, http.StatusUnauthorized, "credenciais_invalidas", "Login ou senha incorretos.")
		return
	}
	s.limiter.reset(key)
	token := newToken()
	now := time.Now()
	expires := now.Add(sessionIdle)
	if _, err := s.DB.Exec(r.Context(), `insert into sessions (token_hash, user_id, expires_at, renew_until, user_agent) values ($1,$2,$3,$4,$5)`,
		tokenHash(token), u.ID, expires, now.Add(sessionAbsolute), web.Trim(r.UserAgent(), 200)); err != nil {
		web.Internal(w, r, err)
		return
	}
	s.DB.Exec(r.Context(), `delete from sessions where user_id=$1 and expires_at < now()`, u.ID)
	s.setCookie(w, token, expires)
	web.JSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
		s.DB.Exec(r.Context(), `delete from sessions where token_hash=$1`, tokenHash(c.Value))
	}
	s.clearCookie(w)
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func validPassword(p string) string {
	if len([]rune(p)) < minPassword {
		return "A senha precisa ter pelo menos 8 caracteres."
	}
	if len(p) > 72 {
		return "A senha pode ter no máximo 72 caracteres."
	}
	return ""
}

// changeOwnPassword confere a senha atual, grava a nova e encerra as demais sessões.
func (s *Server) changeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	u := Usuario(r)
	var hash string
	if err := s.DB.QueryRow(r.Context(), `select password_hash from users where id=$1`, u.ID).Scan(&hash); err != nil {
		web.Internal(w, r, err)
		return
	}
	if !CheckPassword(hash, in.Current) {
		web.BadRequest(w, "A senha atual não confere.")
		return
	}
	if msg := validPassword(in.New); msg != "" {
		web.BadRequest(w, msg)
		return
	}
	if in.New == in.Current {
		web.BadRequest(w, "A nova senha precisa ser diferente da atual.")
		return
	}
	newHash, err := HashPassword(in.New)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	c, _ := r.Cookie(cookieName)
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `update users set password_hash=$2, must_change_password=false where id=$1`, u.ID, newHash); err != nil {
		web.Internal(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `delete from sessions where user_id=$1 and token_hash <> $2`, u.ID, tokenHash(c.Value)); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := Auditar(r.Context(), tx, u.ID, "senha.trocada", "user", itoa(u.ID), nil); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// EnsureAdmin cria o primeiro superadmin quando ainda não há ninguém cadastrado.
func (s *Server) EnsureAdmin(ctx context.Context) error {
	var count int
	if err := s.DB.QueryRow(ctx, `select count(*) from users`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	if s.Cfg.AdminLogin == "" || s.Cfg.AdminPassword == "" {
		slog.Warn("nenhuma pessoa cadastrada: defina ADMIN_LOGIN e ADMIN_PASSWORD para criar o primeiro superadmin")
		return nil
	}
	hash, err := HashPassword(s.Cfg.AdminPassword)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `insert into users (login, name, password_hash, role, sector_id, must_change_password)
		values ($1, $2, $3, 'superadmin', (select min(id) from sectors), true)`, s.Cfg.AdminLogin, s.Cfg.AdminName, hash)
	if err == nil {
		slog.Info("primeiro superadmin criado", "login", s.Cfg.AdminLogin)
	}
	return err
}

// ---------- limite de tentativas de login ----------

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string][]time.Time{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	if len(l.hits) > 10000 {
		l.hits = map[string][]time.Time{}
	}
	return true
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}

// CleanupSessions remove periodicamente as sessões vencidas.
func CleanupSessions(ctx context.Context, s *Server, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := s.DB.Exec(ctx, `delete from sessions where expires_at < now() or renew_until < now()`); err != nil {
				slog.Warn("limpeza de sessões", "erro", err)
			}
		}
	}
}
