// Package web reúne os helpers HTTP usados por todos os módulos: respostas
// JSON, erros no formato {"erro":{"codigo","mensagem"}}, leitura de corpo e
// middlewares de log e recuperação.
package web

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type apiError struct {
	Code    string `json:"codigo"`
	Message string `json:"mensagem"`
	Details any    `json:"detalhes,omitempty"`
}

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]apiError{"erro": {Code: code, Message: message}})
}

// ErrorWith devolve um erro com detalhes estruturados (ex.: itens recusados).
func ErrorWith(w http.ResponseWriter, status int, code, message string, details any) {
	JSON(w, status, map[string]apiError{"erro": {Code: code, Message: message, Details: details}})
}

func Internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("erro interno", "rota", r.URL.Path, "erro", err)
	Error(w, http.StatusInternalServerError, "erro_interno", "Erro interno. Tente novamente.")
}

func BadRequest(w http.ResponseWriter, message string) {
	Error(w, http.StatusBadRequest, "invalido", message)
}

func NotFound(w http.ResponseWriter, message string) {
	Error(w, http.StatusNotFound, "nao_encontrado", message)
}

func Conflict(w http.ResponseWriter, message string) {
	Error(w, http.StatusConflict, "conflito", message)
}

func Forbidden(w http.ResponseWriter, message string) {
	if message == "" {
		message = "Você não tem permissão para esta ação."
	}
	Error(w, http.StatusForbidden, "sem_permissao", message)
}

// Decode lê o corpo JSON com limite de 1 MiB.
func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return DecodeLimit(w, r, v, 1<<20)
}

func DecodeLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			Error(w, http.StatusRequestEntityTooLarge, "muito_grande", "O envio passou do tamanho permitido.")
			return false
		}
		Error(w, http.StatusBadRequest, "json_invalido", "Requisição inválida.")
		return false
	}
	return true
}

func PathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func PathInt(r *http.Request, name string) int64 {
	id, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id
}

func QueryInt(r *http.Request, name string, def int64) int64 {
	v, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	if err != nil {
		return def
	}
	return v
}

func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// IsUniqueViolation indica violação de unicidade (23505), opcionalmente de
// uma constraint específica.
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return constraint == "" || pgErr.ConstraintName == constraint
	}
	return false
}

func IsForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// Trim limita o texto a n runas depois de remover espaços das pontas.
func Trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---------- middlewares ----------

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func LogRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if r.URL.Path != "/health" {
			// Só o caminho: nunca a query string, que pode ter dados pessoais.
			slog.Info("http", "metodo", r.Method, "rota", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
		}
	})
}

func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("panic", "rota", r.URL.Path, "valor", v)
				Error(w, http.StatusInternalServerError, "erro_interno", "Erro interno.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func Itoa(id int64) string { return strconv.FormatInt(id, 10) }
