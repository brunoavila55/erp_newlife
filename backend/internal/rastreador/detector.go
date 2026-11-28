package rastreador

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// Carga do relatório mais atrasada que isso (pausa, STC fora): a detecção
	// espera ela preencher o buraco em vez de pular para a leitura ao vivo.
	atrasoMaximoCarga = 15 * time.Minute
	// Posições lidas por veículo numa rodada; o resto fica para a próxima.
	loteDeteccao = 5000
)

// Detector registra as visitas dos veículos aos POPs a partir das posições já
// gravadas pela coleta, sempre para frente.
type Detector struct {
	db  *pgxpool.Pool
	log *slog.Logger
}

func NovoDetector(db *pgxpool.Pool) *Detector {
	return &Detector{db: db, log: slog.Default().With("modulo", "rastreador", "parte", "deteccao")}
}

// Rodar detecta a cada intervalo. ultimoLive é o horário da última leitura ao
// vivo bem-sucedida: até ali há posição de todo veículo.
func (d *Detector) Rodar(ctx context.Context, cada time.Duration, ultimoLive func() time.Time) {
	t := time.NewTicker(cada)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := d.Detectar(ctx, ultimoLive()); err != nil && ctx.Err() == nil {
				d.log.Error("detecção de visitas aos POPs falhou", "erro", err)
			}
		}
	}
}

func (d *Detector) Detectar(ctx context.Context, live time.Time) error {
	if live.IsZero() {
		return nil
	}
	pops, err := d.pops(ctx)
	if err != nil {
		return err
	}
	rows, err := d.db.Query(ctx, `select vehicle_id, last_at from tracker_cursor`)
	if err != nil {
		return fmt.Errorf("ler os cursores: %w", err)
	}
	type cur struct {
		id int
		at time.Time
	}
	var cursores []cur
	for rows.Next() {
		var c cur
		rows.Scan(&c.id, &c.at)
		cursores = append(cursores, c)
	}
	rows.Close()
	var erros []error
	for _, c := range cursores {
		horizonte := live
		if c.at.Before(live.Add(-atrasoMaximoCarga)) {
			horizonte = c.at
		}
		if err := d.veiculo(ctx, c.id, pops, horizonte); err != nil {
			erros = append(erros, fmt.Errorf("veículo %d: %w", c.id, err))
		}
	}
	return errors.Join(erros...)
}

func (d *Detector) pops(ctx context.Context) ([]POP, error) {
	rows, err := d.db.Query(ctx, `select id, name, lat, lon, radius_m, active from tracker_pops`)
	if err != nil {
		return nil, fmt.Errorf("ler os POPs: %w", err)
	}
	defer rows.Close()
	var out []POP
	for rows.Next() {
		var p POP
		var id int64
		var raio int
		rows.Scan(&id, &p.Nome, &p.Lat, &p.Lon, &raio, &p.Ativo)
		p.ID, p.RaioM = strconv.FormatInt(id, 10), float64(raio)
		out = append(out, p)
	}
	return out, rows.Err()
}

func idOf(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

// veiculo roda uma rodada para um veículo, numa transação.
func (d *Detector) veiculo(ctx context.Context, veiculoID int, pops []POP, horizonte time.Time) error {
	tx, err := d.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var processed time.Time
	var candPop *int64
	var candSince, candLast *time.Time
	err = tx.QueryRow(ctx, `select processed_until, candidate_pop_id, candidate_since, candidate_last from tracker_detection where vehicle_id=$1 for update`, veiculoID).
		Scan(&processed, &candPop, &candSince, &candLast)
	if errors.Is(err, pgx.ErrNoRows) {
		// Primeira vez: começa daqui, sem reprocessar o histórico.
		if _, err := tx.Exec(ctx, `insert into tracker_detection (vehicle_id, processed_until) values ($1,$2)`, veiculoID, horizonte.UTC()); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	if !horizonte.After(processed) {
		return nil
	}
	var estado EstadoDeteccao
	if candPop != nil {
		estado.Candidato = &Candidato{PopID: strconv.FormatInt(*candPop, 10), Desde: *candSince, Ultimo: *candLast}
	}
	var openID, openPop int64
	var arrived, lastInside time.Time
	err = tx.QueryRow(ctx, `select id, pop_id, arrived_at, last_inside from tracker_visits where vehicle_id=$1 and left_at is null`, veiculoID).
		Scan(&openID, &openPop, &arrived, &lastInside)
	switch {
	case err == nil:
		estado.Aberta = &Visita{ID: strconv.FormatInt(openID, 10), PopID: strconv.FormatInt(openPop, 10), ChegouEm: arrived, UltimoDentro: lastInside}
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	rows, err := tx.Query(ctx, `select recorded_at, lat, lon from tracker_positions
		where vehicle_id=$1 and recorded_at > $2 and recorded_at <= $3 and gps_valid is not false
		order by recorded_at limit $4`, veiculoID, processed, horizonte.UTC(), loteDeteccao)
	if err != nil {
		return err
	}
	var pontos []Ponto
	for rows.Next() {
		var p Ponto
		rows.Scan(&p.Em, &p.Lat, &p.Lon)
		pontos = append(pontos, p)
	}
	rows.Close()
	if len(pontos) == loteDeteccao {
		horizonte = pontos[len(pontos)-1].Em
	}
	novo, encerradas := Avancar(estado, pops, pontos, horizonte)
	for _, v := range encerradas {
		if err := salvarVisita(ctx, tx, veiculoID, v); err != nil {
			return err
		}
	}
	if novo.Aberta != nil {
		if err := salvarVisita(ctx, tx, veiculoID, *novo.Aberta); err != nil {
			return err
		}
	}
	var cp *int64
	var cs, cl *time.Time
	if c := novo.Candidato; c != nil {
		id := idOf(c.PopID)
		cp, cs, cl = &id, &c.Desde, &c.Ultimo
	}
	if _, err := tx.Exec(ctx, `update tracker_detection set processed_until=$2, candidate_pop_id=$3, candidate_since=$4, candidate_last=$5 where vehicle_id=$1`,
		veiculoID, horizonte.UTC(), cp, cs, cl); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	for _, v := range encerradas {
		d.log.Info("veículo saiu do POP", "veiculo", veiculoID, "pop", v.PopID, "chegou", v.ChegouEm, "saiu", v.SaiuEm)
	}
	if novo.Aberta != nil && novo.Aberta.ID == "" {
		d.log.Info("veículo chegou no POP", "veiculo", veiculoID, "pop", novo.Aberta.PopID, "chegou", novo.Aberta.ChegouEm)
	}
	return nil
}

func salvarVisita(ctx context.Context, tx pgx.Tx, veiculoID int, v Visita) error {
	if v.ID != "" {
		_, err := tx.Exec(ctx, `update tracker_visits set last_inside=$2, left_at=$3, closed_at = case when $3::timestamptz is not null then coalesce(closed_at, now()) end
			where id=$1`, idOf(v.ID), v.UltimoDentro.UTC(), v.SaiuEm)
		return err
	}
	_, err := tx.Exec(ctx, `insert into tracker_visits (vehicle_id, pop_id, arrived_at, last_inside, left_at, closed_at)
		values ($1,$2,$3,$4,$5, case when $5::timestamptz is not null then now() end)`, veiculoID, idOf(v.PopID), v.ChegouEm.UTC(), v.UltimoDentro.UTC(), v.SaiuEm)
	return err
}
