package comercial

import (
	"context"
	"log/slog"
	"net/http"
	"newlife-erp/internal/web"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PhoneLine struct {
	ID            int64      `json:"id"`
	Number        string     `json:"number"`
	Area          string     `json:"area"`
	Notes         string     `json:"notes"`
	Status        string     `json:"status"`
	QuoteID       *int64     `json:"quote_id"`
	QuoteCode     *string    `json:"quote_code"`
	SellerName    *string    `json:"seller_name"`
	ReservedUntil *time.Time `json:"reserved_until"`
}

// listLines: ?status=, ?q=, ?for_quote=ID (disponíveis + as reservadas para esse orçamento).
func (a *App) listLines(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	forQuote, _ := strconv.ParseInt(q.Get("for_quote"), 10, 64)
	picker := q.Get("picker") == "1"
	u := a.user(r)
	rows, err := a.DB.Query(r.Context(), `select l.id, l.number, l.area, l.notes, l.status, l.quote_id, qt.code, us.name, l.reserved_until
		from phone_lines l
		left join quotes qt on qt.id = l.quote_id
		left join users us on us.id = qt.seller_id
		where ($1 = '' or l.status = $1)
		  and ($2 = '' or l.number ilike '%' || $2 || '%' or l.area ilike '%' || $2 || '%')
		  and (not $3 or l.status = 'disponivel' or (l.status = 'reservado' and l.quote_id = $4))
		order by l.status = 'disponivel' desc, l.number
		limit 500`, q.Get("status"), strings.TrimSpace(q.Get("q")), picker, forQuote)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []PhoneLine{}
	for rows.Next() {
		var l PhoneLine
		if err := rows.Scan(&l.ID, &l.Number, &l.Area, &l.Notes, &l.Status, &l.QuoteID, &l.QuoteCode, &l.SellerName, &l.ReservedUntil); err != nil {
			web.Internal(w, r, err)
			return
		}
		// Vendedor não precisa ver de quem é a reserva de outro orçamento.
		if !u.IsManager() && (l.QuoteID == nil || *l.QuoteID != forQuote) {
			l.SellerName = nil
		}
		list = append(list, l)
	}
	web.JSON(w, http.StatusOK, list)
}

// createLines cadastra várias linhas de uma vez (uma por linha do texto).
func (a *App) createLines(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Numbers string `json:"numbers"`
		Area    string `json:"area"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	created, skipped := 0, []string{}
	for _, raw := range strings.FieldsFunc(in.Numbers, func(c rune) bool { return c == '\n' || c == ',' || c == ';' }) {
		number := strings.TrimSpace(raw)
		if number == "" {
			continue
		}
		tag, err := a.DB.Exec(r.Context(), `insert into phone_lines (number, area) values ($1, $2) on conflict (number) do nothing`,
			number, strings.TrimSpace(in.Area))
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		if tag.RowsAffected() == 1 {
			created++
		} else {
			skipped = append(skipped, number)
		}
	}
	web.JSON(w, http.StatusOK, map[string]any{"created": created, "skipped": skipped})
}

// updateLine edita dados da linha. Status manual só entre disponível e inativo,
// ou "liberar" uma reserva (volta para disponível).
func (a *App) updateLine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number string `json:"number"`
		Area   string `json:"area"`
		Notes  string `json:"notes"`
		Status string `json:"status"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Number = strings.TrimSpace(in.Number)
	if in.Number == "" {
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Informe o número.")
		return
	}
	var current string
	if err := a.DB.QueryRow(r.Context(), `select status from phone_lines where id=$1`, web.PathID(r)).Scan(&current); err != nil {
		web.Error(w, http.StatusNotFound, "nao_encontrado", "Linha não encontrada.")
		return
	}
	status := current
	if in.Status != "" && in.Status != current {
		switch {
		case current == "vendido":
			web.Error(w, http.StatusConflict, "linha_vendida", "Linha vendida não pode mudar de status por aqui.")
			return
		case in.Status != "disponivel" && in.Status != "inativo":
			web.Error(w, http.StatusBadRequest, "dados_invalidos", "Status manual só pode ser disponível ou inativo.")
			return
		}
		status = in.Status
	}
	_, err := a.DB.Exec(r.Context(), `update phone_lines set number=$2, area=$3, notes=$4, status=$5,
		quote_id = case when $5 = 'reservado' or $5 = 'vendido' then quote_id else null end,
		reserved_until = case when $5 = 'reservado' then reserved_until else null end
		where id=$1`, web.PathID(r), in.Number, strings.TrimSpace(in.Area), in.Notes, status)
	if err != nil {
		if strings.Contains(err.Error(), "phone_lines_number_key") {
			web.Error(w, http.StatusConflict, "numero_em_uso", "Este número já está cadastrado.")
			return
		}
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) deleteLine(w http.ResponseWriter, r *http.Request) {
	tag, err := a.DB.Exec(r.Context(), `delete from phone_lines where id=$1 and status in ('disponivel','inativo')`, web.PathID(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Error(w, http.StatusConflict, "linha_em_uso", "Só é possível excluir linhas disponíveis ou inativas.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ReleaseExpiredReservations devolve ao estoque as linhas cuja reserva venceu
// em orçamentos ainda não aprovados.
func ReleaseExpiredReservations(ctx context.Context, pool *pgxpool.Pool, every time.Duration) {
	run := func() {
		tag, err := pool.Exec(ctx, `update phone_lines l set status='disponivel', quote_id=null, reserved_until=null
			where l.status='reservado' and l.reserved_until < now()`)
		if err != nil {
			slog.Error("liberar reservas", "erro", err)
			return
		}
		if n := tag.RowsAffected(); n > 0 {
			slog.Info("reservas de linha expiradas liberadas", "quantidade", n)
		}
	}
	run()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
