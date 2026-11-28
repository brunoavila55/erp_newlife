package monitor

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"newlife-erp/internal/web"
)

type userErr struct{ msg string }

func (e *userErr) Error() string { return e.msg }

type Map struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Position    int    `json:"position"`
	Nodes       int    `json:"nodes"`
	Offline     int    `json:"offline"`
}

func (a *App) maps(ctx context.Context) ([]Map, error) {
	rows, err := a.DB.Query(ctx, `select p.id, p.name, p.description, p.position,
		(select count(*) from monitor_map_nodes n where n.map_id=p.id),
		(select count(*) from monitor_map_nodes n join monitors m on m.id=n.monitor_id
			where n.map_id=p.id and m.status='offline' and m.active and not m.archived
			and (m.maintenance_until is null or m.maintenance_until <= now()))
		from monitor_maps p order by p.position, p.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Map{}
	for rows.Next() {
		var m Map
		rows.Scan(&m.ID, &m.Name, &m.Description, &m.Position, &m.Nodes, &m.Offline)
		list = append(list, m)
	}
	return list, rows.Err()
}

func (a *App) listMaps(w http.ResponseWriter, r *http.Request) {
	list, err := a.maps(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list)
}

type Link struct {
	ID        int64 `json:"id"`
	Source    int64 `json:"source"`
	Target    int64 `json:"target"`
	Hierarchy bool  `json:"hierarchy"`
}

// mapData: nós (só dados operacionais, sem credenciais) e enlaces do mapa.
func (a *App) mapData(ctx context.Context, id int64) (map[string]any, error) {
	var m Map
	if err := a.DB.QueryRow(ctx, `select id, name, description, position from monitor_maps where id=$1`, id).Scan(&m.ID, &m.Name, &m.Description, &m.Position); err != nil {
		return nil, err
	}
	nodes, err := a.equipments(ctx, "m.id in (select monitor_id from monitor_map_nodes where map_id=$1)", id)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `select id, source_id, target_id, hierarchy from monitor_links where map_id=$1 order by id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []Link{}
	for rows.Next() {
		var l Link
		rows.Scan(&l.ID, &l.Source, &l.Target, &l.Hierarchy)
		links = append(links, l)
	}
	return map[string]any{"map": m, "nodes": nodes, "links": links}, rows.Err()
}

func (a *App) mapView(w http.ResponseWriter, r *http.Request) {
	data, err := a.mapData(r.Context(), web.PathID(r))
	if web.IsNoRows(err) {
		web.NotFound(w, "Mapa não encontrado.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, data)
}

func (a *App) saveMap(w http.ResponseWriter, r *http.Request) {
	var in Map
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(in.Name, 120)
	if in.Name == "" {
		web.BadRequest(w, "Informe o nome do mapa.")
		return
	}
	id := web.PathID(r)
	var err error
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into monitor_maps (name, description, position) values ($1,$2,$3) returning id`,
			in.Name, web.Trim(in.Description, 1000), in.Position).Scan(&id)
	} else {
		_, err = a.DB.Exec(r.Context(), `update monitor_maps set name=$2, description=$3, position=$4, updated_at=now() where id=$1`,
			id, in.Name, web.Trim(in.Description, 1000), in.Position)
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe um mapa com esse nome.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

// deleteMap preserva os equipamentos (só os nós e enlaces somem).
func (a *App) deleteMap(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from monitor_maps where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ensureNode inclui o equipamento no mapa, se ainda não estiver.
func ensureNode(ctx context.Context, tx pgx.Tx, mapID, monitorID int64) error {
	var archived bool
	if err := tx.QueryRow(ctx, `select archived from monitors where id=$1`, monitorID).Scan(&archived); err != nil {
		return &userErr{"Equipamento não encontrado."}
	}
	if archived {
		return &userErr{"Equipamento arquivado não entra em mapas."}
	}
	_, err := tx.Exec(ctx, `insert into monitor_map_nodes (map_id, monitor_id) values ($1,$2) on conflict do nothing`, mapID, monitorID)
	if err != nil && isFK(err) {
		return &userErr{"Mapa não encontrado."}
	}
	return err
}

func isFK(err error) bool { return web.IsForeignKeyViolation(err) }

// setParent troca o pai hierárquico do nó no mapa, recusando ciclos.
func setParent(ctx context.Context, tx pgx.Tx, mapID, child, parent int64) error {
	if child == parent {
		return &userErr{"Um equipamento não pode ser pai dele mesmo."}
	}
	// Sobe a partir do pai: se chegar no filho, formaria ciclo.
	cur := parent
	for i := 0; i < 10000; i++ {
		var up int64
		err := tx.QueryRow(ctx, `select source_id from monitor_links where map_id=$1 and target_id=$2 and hierarchy`, mapID, cur).Scan(&up)
		if web.IsNoRows(err) {
			break
		}
		if err != nil {
			return err
		}
		if up == child {
			return &userErr{"Esse pai criaria um ciclo na hierarquia. Use um enlace adicional para anéis."}
		}
		cur = up
	}
	if _, err := tx.Exec(ctx, `delete from monitor_links where map_id=$1 and target_id=$2 and hierarchy`, mapID, child); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `insert into monitor_links (map_id, source_id, target_id, hierarchy) values ($1,$2,$3,true)
		on conflict (map_id, source_id, target_id) do update set hierarchy=true`, mapID, parent, child)
	return err
}

// placeInMap inclui o equipamento (e o pai, se vier de fora) e liga os dois.
func placeInMap(ctx context.Context, tx pgx.Tx, mapID, monitorID int64, parent *int64) error {
	if err := ensureNode(ctx, tx, mapID, monitorID); err != nil {
		return err
	}
	if parent == nil || *parent == 0 {
		return nil
	}
	if err := ensureNode(ctx, tx, mapID, *parent); err != nil {
		return err
	}
	return setParent(ctx, tx, mapID, monitorID, *parent)
}

func (a *App) withTx(w http.ResponseWriter, r *http.Request, fn func(pgx.Tx) error) {
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if err := fn(tx); err != nil {
		if ue, ok := err.(*userErr); ok {
			web.BadRequest(w, ue.msg)
			return
		}
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) addNode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MonitorID int64  `json:"monitor_id"`
		ParentID  *int64 `json:"parent_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	a.withTx(w, r, func(tx pgx.Tx) error { return placeInMap(r.Context(), tx, web.PathID(r), in.MonitorID, in.ParentID) })
}

func (a *App) removeNode(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from monitor_map_nodes where map_id=$1 and monitor_id=$2`, web.PathID(r), web.PathInt(r, "monitor"))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) addLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source    int64 `json:"source"`
		Target    int64 `json:"target"`
		Hierarchy bool  `json:"hierarchy"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	mapID := web.PathID(r)
	a.withTx(w, r, func(tx pgx.Tx) error {
		var n int
		tx.QueryRow(r.Context(), `select count(*) from monitor_map_nodes where map_id=$1 and monitor_id in ($2,$3)`, mapID, in.Source, in.Target).Scan(&n)
		if n != 2 || in.Source == in.Target {
			return &userErr{"Os dois equipamentos precisam estar no mapa e ser diferentes."}
		}
		if in.Hierarchy {
			return setParent(r.Context(), tx, mapID, in.Target, in.Source)
		}
		_, err := tx.Exec(r.Context(), `insert into monitor_links (map_id, source_id, target_id, hierarchy) values ($1,$2,$3,false) on conflict do nothing`,
			mapID, in.Source, in.Target)
		return err
	})
}

func (a *App) deleteLink(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from monitor_links where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
