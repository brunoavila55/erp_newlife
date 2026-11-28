// Package monitor implementa o módulo Monitor: disponibilidade ICMP dos
// equipamentos, mapas de topologia, problemas, histórico e os atendimentos
// automáticos (tickets) das quedas. Também serve as telas do modo TV.
package monitor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"newlife-erp/internal/modulos"
)

const (
	StatusPendente = "pendente"
	StatusOnline   = "online"
	StatusOffline  = "offline"

	cycle    = time.Second
	parallel = 64
	// Resultado com mais de 60 s é considerado atrasado na interface.
	StaleAfter = 60 * time.Second
)

// State distingue pacotes perdidos de uma nova ocorrência: 3 falhas seguidas
// derrubam, 2 sucessos recuperam; 3 latências altas marcam degradado e 2
// normais limpam.
type State struct {
	Status                           string
	Fails, Successes, Highs, Normals int
	Degraded                         bool
}

func Next(e State, ok bool, latency, limit int) State {
	if !ok {
		e.Fails = min(e.Fails+1, 3)
		e.Successes, e.Highs, e.Normals = 0, 0, 0
		if e.Fails >= 3 {
			e.Status = StatusOffline
			e.Degraded = false
		}
		return e
	}
	e.Fails = 0
	e.Successes = min(e.Successes+1, 2)
	if e.Status == StatusOnline || e.Successes >= 2 {
		e.Status = StatusOnline
	}
	if latency > limit {
		e.Highs = min(e.Highs+1, 3)
		e.Normals = 0
		if e.Highs >= 3 {
			e.Degraded = true
		}
	} else {
		e.Highs = 0
		e.Normals = min(e.Normals+1, 2)
		if e.Normals >= 2 {
			e.Degraded = false
		}
	}
	return e
}

// ErrPingUnavailable: o servidor não permite ICMP sem privilégio. Nesse caso
// nada é gravado (coletor parado não cria quedas fictícias).
var ErrPingUnavailable = errors.New("ping indisponível neste servidor")

// Ping envia até 3 ecos ICMP pelo socket sem privilégio (udp4).
func Ping(ctx context.Context, host string) (time.Duration, error) {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return 0, translate(err)
	}
	if len(ips) == 0 {
		return 0, errors.New("host sem endereço IPv4")
	}
	ip := ips[0]
	conn, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrPingUnavailable, err)
	}
	defer conn.Close()
	buf := make([]byte, 1500)
	for seq := 1; seq <= 3; seq++ {
		msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: 1, Seq: seq, Data: []byte("newlife-erp")}}
		pkt, err := msg.Marshal(nil)
		if err != nil {
			return 0, err
		}
		start := time.Now()
		if _, err := conn.WriteTo(pkt, &net.UDPAddr{IP: ip}); err != nil {
			return 0, translate(err)
		}
		deadline := start.Add(2 * time.Second)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		conn.SetReadDeadline(deadline)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				break
			}
			resp, err := icmp.ParseMessage(ipv4.ICMPTypeEcho.Protocol(), buf[:n])
			if err != nil || resp.Type != ipv4.ICMPTypeEchoReply {
				continue
			}
			echo, ok := resp.Body.(*icmp.Echo)
			udp, okAddr := from.(*net.UDPAddr)
			if ok && okAddr && echo.Seq == seq && udp.IP.Equal(ip) {
				return time.Since(start), nil
			}
		}
		if ctx.Err() != nil {
			break
		}
	}
	return 0, errors.New("sem resposta ao ping")
}

func translate(err error) error {
	var dnsErr *net.DNSError
	var netErr net.Error
	switch {
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		return errors.New("nome não encontrado no DNS")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return errors.New("sem resposta (tempo esgotado)")
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return errors.New("host inalcançável")
	}
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return errors.New(msg)
}

// ValidTarget aceita host ou IP (sem porta, caminho ou espaços).
func ValidTarget(t string) bool {
	return t != "" && len(t) <= 253 && !strings.ContainsAny(t, " /\\?#@:")
}

// ---------- laço do coletor ----------

type due struct {
	id           int64
	name, target string
	timeout      int
	checkedAt    *time.Time
}

// Run verifica os monitores vencidos a cada segundo, entrega atendimentos
// pendentes e aplica a retenção de 30 dias.
func (a *App) Run(ctx context.Context) {
	slog.Info("monitor de disponibilidade iniciado")
	lastCleanup := time.Time{}
	warned := false
	t := time.NewTicker(cycle)
	defer t.Stop()
	for {
		if err := a.checkDue(ctx); err != nil && ctx.Err() == nil {
			if errors.Is(err, ErrPingUnavailable) {
				if !warned {
					slog.Error("ping ICMP indisponível: libere net.ipv4.ping_group_range no container", "erro", err)
					warned = true
				}
			} else {
				slog.Error("monitor: verificação", "erro", err)
			}
		}
		if err := a.deliverAll(ctx); err != nil && ctx.Err() == nil {
			slog.Error("monitor: entrega de atendimentos", "erro", err)
		}
		if time.Since(lastCleanup) >= time.Hour {
			a.DB.Exec(ctx, `delete from monitor_checks where created_at < now() - interval '30 days'`)
			a.DB.Exec(ctx, `delete from monitor_drops where ended_at < now() - interval '30 days'`)
			lastCleanup = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *App) checkDue(ctx context.Context) error {
	rows, err := a.DB.Query(ctx, `select id, name, target, timeout_s, checked_at from monitors
		where active and not archived and (checked_at is null or checked_at <= now() - make_interval(secs => interval_s))
		order by checked_at nulls first limit 500`)
	if err != nil {
		return err
	}
	var list []due
	for rows.Next() {
		var d due
		rows.Scan(&d.id, &d.name, &d.target, &d.timeout, &d.checkedAt)
		list = append(list, d)
	}
	rows.Close()
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	var unavailable error
	var mu sync.Mutex
	for _, d := range list {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			if err := a.CheckAndSave(ctx, d.id); err != nil && ctx.Err() == nil {
				if errors.Is(err, ErrPingUnavailable) {
					mu.Lock()
					unavailable = err
					mu.Unlock()
					return
				}
				slog.Error("monitor: gravar verificação", "monitor", d.name, "erro", err)
			}
		}()
	}
	wg.Wait()
	return unavailable
}

// CheckAndSave pinga o alvo fora da transação e grava o resultado travando a
// linha, partindo do estado atual (verificação manual concorrente não abre
// queda em dobro).
func (a *App) CheckAndSave(ctx context.Context, id int64) error {
	var target string
	var timeout int
	var checkedAt *time.Time
	if err := a.DB.QueryRow(ctx, `select target, timeout_s, checked_at from monitors where id=$1`, id).Scan(&target, &timeout, &checkedAt); err != nil {
		return err
	}
	pctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second+3*time.Second)
	latency, perr := a.Pinger(pctx, target)
	cancel()
	if perr != nil && errors.Is(perr, ErrPingUnavailable) {
		return perr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return a.saveResult(ctx, id, target, checkedAt, latency, perr)
}

func (a *App) saveResult(ctx context.Context, id int64, target string, prevChecked *time.Time, latency time.Duration, perr error) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var cur struct {
		name, target, status        string
		active, archived            bool
		fails, succ, highs, normals int
		degraded, maintPending      bool
		limit                       int
		checkedAt, maintUntil       *time.Time
	}
	err = tx.QueryRow(ctx, `select name, target, status, active, archived, fails, successes, highs, normals, degraded, maintenance_pending,
		latency_limit_ms, checked_at, maintenance_until from monitors where id=$1 for update`, id).
		Scan(&cur.name, &cur.target, &cur.status, &cur.active, &cur.archived, &cur.fails, &cur.succ, &cur.highs, &cur.normals, &cur.degraded,
			&cur.maintPending, &cur.limit, &cur.checkedAt, &cur.maintUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Alvo trocado, monitor desligado ou outra verificação gravada no meio: descarta.
	if !cur.active || cur.archived || cur.target != target || (cur.checkedAt != nil && prevChecked != nil && cur.checkedAt.After(*prevChecked)) ||
		(cur.checkedAt != nil && prevChecked == nil) {
		return nil
	}
	maintenance := cur.maintUntil != nil && cur.maintUntil.After(time.Now())
	if cur.maintPending && !maintenance {
		// A manutenção terminou: recomeça do zero para confirmar a situação.
		if _, err := tx.Exec(ctx, `update monitor_drops set ended_at=now() where monitor_id=$1 and ended_at is null`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update monitors set maintenance_pending=false, maintenance_until=null where id=$1`, id); err != nil {
			return err
		}
		cur.status, cur.fails, cur.succ, cur.highs, cur.normals, cur.degraded = StatusPendente, 0, 0, 0, 0, false
	}
	lat := int(max(latency.Milliseconds(), 1))
	st := Next(State{cur.status, cur.fails, cur.succ, cur.highs, cur.normals, cur.degraded}, perr == nil, lat, cur.limit)
	var latPtr *int
	errText := ""
	if perr == nil {
		latPtr = &lat
	} else {
		errText = perr.Error()
	}
	if _, err := tx.Exec(ctx, `insert into monitor_checks (monitor_id, ok, latency_ms, error) values ($1,$2,$3,$4)`, id, perr == nil, latPtr, errText); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update monitors set status=$2, fails=$3, successes=$4, highs=$5, normals=$6, degraded=$7,
		latency_ms=$8, last_error=$9, checked_at=now(), status_since = case when status <> $2 then now() else status_since end where id=$1`,
		id, st.Status, st.Fails, st.Successes, st.Highs, st.Normals, st.Degraded, latPtr, errText); err != nil {
		return err
	}
	switch {
	case st.Status == StatusOffline && cur.status != StatusOffline:
		var openTicket bool
		tx.QueryRow(ctx, `select open_ticket from monitors where id=$1`, id).Scan(&openTicket)
		notify := openTicket && !maintenance
		if _, err := tx.Exec(ctx, `insert into monitor_drops (monitor_id, error, notify) values ($1,$2,$3)`, id, errText, notify); err != nil {
			return err
		}
		if notify {
			if _, err := tx.Exec(ctx, `update monitors set pending_drops = pending_drops + 1, first_pending = coalesce(first_pending, now()),
				last_pending = now() where id=$1`, id); err != nil {
				return err
			}
		}
		slog.Warn("monitor fora do ar", "monitor", cur.name, "alvo", cur.target, "erro", errText)
	case st.Status == StatusOnline && cur.status == StatusOffline:
		if _, err := tx.Exec(ctx, `update monitor_drops set ended_at=now() where monitor_id=$1 and ended_at is null`, id); err != nil {
			return err
		}
		slog.Info("monitor voltou", "monitor", cur.name)
	}
	if !maintenance {
		if err := a.deliver(ctx, tx, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// deliver entrega as quedas pendentes num atendimento: o ticket aberto do
// equipamento (ou resgatado com a tarefa ainda não concluída) acumula o
// contador; sem ele, abre um novo. Se o setor de destino não aceita tickets,
// as quedas continuam pendentes até ele voltar.
func (a *App) deliver(ctx context.Context, tx pgx.Tx, id int64) error {
	var name, target string
	var pending int64
	var first, last *time.Time
	var openTicket bool
	var sector *int64
	if err := tx.QueryRow(ctx, `select name, target, pending_drops, first_pending, last_pending, open_ticket, ticket_sector_id from monitors where id=$1`, id).
		Scan(&name, &target, &pending, &first, &last, &openTicket, &sector); err != nil {
		return err
	}
	if pending == 0 || !openTicket || sector == nil {
		return nil
	}
	cfg, err := a.P.ModuloDoSetor(ctx, *sector, modulos.Tickets)
	if err != nil || !cfg.Enabled || cfg.ReadOnly {
		return err
	}
	var ticketID int64
	err = tx.QueryRow(ctx, `select k.id from tickets k left join tasks t on t.id=k.task_id
		where k.monitor_id=$1 and (k.status='aberto' or (k.status='resgatado' and coalesce(t.status,'') <> 'concluida'))
		order by k.created_at desc limit 1`, id).Scan(&ticketID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `insert into tickets (sector_id, kind, requester_name, title, description, priority, monitor_id, drop_count, first_drop, last_drop)
			values ($1,'monitor','Monitor',$2,$3,'alta',$4,$5,$6,$7) returning id`, *sector, "Fora do ar: "+name,
			fmt.Sprintf("Equipamento %s (%s). Atendimento automático do Monitor: o contador acumula as quedas até a tarefa ser concluída.", name, target),
			id, pending, first, last).Scan(&ticketID)
	} else if err == nil {
		_, err = tx.Exec(ctx, `update tickets set drop_count = drop_count + $2, last_drop = $3 where id=$1`, ticketID, pending, last)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update monitor_drops set ticket_id=$2 where monitor_id=$1 and notify and ticket_id is null`, id, ticketID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update monitors set pending_drops=0, first_pending=null, last_pending=null where id=$1`, id)
	return err
}

// deliverAll entrega pendências que sobraram (setor voltou, manutenção acabou).
func (a *App) deliverAll(ctx context.Context) error {
	rows, err := a.DB.Query(ctx, `select id from monitors where pending_drops > 0 and open_ticket
		and (maintenance_until is null or maintenance_until <= now())`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		tx, err := a.DB.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `select 1 from monitors where id=$1 for update`, id); err == nil {
			err = a.deliver(ctx, tx, id)
		}
		if err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}
