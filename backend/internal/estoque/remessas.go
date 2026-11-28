package estoque

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Shipment struct {
	ID         int64     `json:"id"`
	Number     int64     `json:"number"`
	FromCityID int64     `json:"from_city_id"`
	FromCity   string    `json:"from_city"`
	ToCityID   int64     `json:"to_city_id"`
	ToCity     string    `json:"to_city"`
	Sender     string    `json:"sender"`
	Notes      string    `json:"notes"`
	CreatedAt  time.Time `json:"created_at"`
	Total      int       `json:"total"`
	Pending    int       `json:"pending"`
	Received   int       `json:"received"`
	Returned   int       `json:"returned"`
}

const shipmentCols = `s.id, s.number, s.from_city_id, fc.name, s.to_city_id, tc.name, u.name, s.notes, s.created_at,
	(select count(*) from stock_movements where type='ENVIO' and to_shipment_id=s.id),
	(select count(*) from stock_items where shipment_id=s.id),
	(select count(*) from stock_movements where type='CHEGADA' and from_shipment_id=s.id),
	(select count(*) from stock_movements where type='RETORNO' and from_shipment_id=s.id)`
const shipmentFrom = ` from stock_shipments s join cities fc on fc.id=s.from_city_id join cities tc on tc.id=s.to_city_id join users u on u.id=s.sender_id `

func scanShipment(row interface{ Scan(...any) error }) (Shipment, error) {
	var s Shipment
	err := row.Scan(&s.ID, &s.Number, &s.FromCityID, &s.FromCity, &s.ToCityID, &s.ToCity, &s.Sender, &s.Notes, &s.CreatedAt,
		&s.Total, &s.Pending, &s.Received, &s.Returned)
	return s, err
}

// resolveCode encontra um chip (ICCID) ou roteador (serial/MAC) pelo bipe.
func (a *App) resolveCode(r *http.Request, code string) (ItemSummary, string) {
	if LooksLikeICCID(code) {
		return resolveSim(r.Context(), a.DB, code)
	}
	ids, err := lookupItems(r.Context(), a.DB, code)
	if err != nil {
		return ItemSummary{}, "Erro ao buscar o código."
	}
	switch len(ids) {
	case 0:
		return ItemSummary{}, "Código não cadastrado."
	case 1:
		it, err := a.loadItem(r.Context(), ids[0])
		if err != nil {
			return ItemSummary{}, "Erro ao buscar o item."
		}
		return it, ""
	}
	return ItemSummary{}, "Este código aparece em mais de um equipamento. Bipe o MAC ou o serial."
}

// checkShipmentItems confere um bipe para envio (item no estoque da cidade)
// ou chegada (item em trânsito nesta remessa).
func (a *App) checkShipmentItems(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		Code       string `json:"code"`
		ShipmentID int64  `json:"shipment_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	it, msg := a.resolveCode(r, web.Trim(in.Code, 128))
	if msg == "" {
		if in.ShipmentID == 0 {
			if it.Holder.CityID == nil || *it.Holder.CityID != cityID {
				msg = "Só sai na remessa o que está no estoque desta cidade. Este item está " + lowerLabel(it.HolderLabel) + "."
			}
		} else if it.Holder.ShipmentID == nil || *it.Holder.ShipmentID != in.ShipmentID {
			msg = "Este item não faz parte desta remessa (" + lowerLabel(it.HolderLabel) + ")."
		}
	}
	if msg != "" {
		web.JSON(w, http.StatusOK, map[string]any{"ok": false, "message": msg, "item": nilIfEmpty(it)})
		return
	}
	web.JSON(w, http.StatusOK, map[string]any{"ok": true, "item": it})
}

func lowerLabel(s string) string {
	if s == "" {
		return s
	}
	return "em " + s
}

func (a *App) createShipment(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		ToCityID  int64   `json:"to_city_id"`
		ItemIDs   []int64 `json:"item_ids"`
		Notes     string  `json:"notes"`
		ClientKey string  `json:"client_key"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if in.ToCityID == cityID || in.ToCityID == 0 {
		web.BadRequest(w, "Escolha uma cidade de destino diferente da origem.")
		return
	}
	if len(in.ItemIDs) == 0 {
		web.BadRequest(w, "Bipe pelo menos um item.")
		return
	}
	key, err := uuid.Parse(in.ClientKey)
	if err != nil {
		key = uuid.New()
	}
	u := plataforma.Usuario(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `select id from stock_items where id = any($1) order by id for update`, in.ItemIDs); err != nil {
		web.Internal(w, r, err)
		return
	}
	var existing int64
	if err := tx.QueryRow(r.Context(), `select id from stock_shipments where client_key=$1`, key).Scan(&existing); err == nil {
		web.JSON(w, http.StatusOK, map[string]int64{"id": existing})
		return
	}
	items, err := queryItems(r.Context(), tx, `i.id = any($1)`, in.ItemIDs)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	bad := []map[string]any{}
	for _, it := range items {
		if it.Holder.CityID == nil || *it.Holder.CityID != cityID {
			bad = append(bad, map[string]any{"item_id": it.ID, "message": "Não está mais no estoque desta cidade (" + it.HolderLabel + ")."})
		}
	}
	if len(items) != len(in.ItemIDs) || len(bad) > 0 {
		web.ErrorWith(w, http.StatusConflict, "itens_mudaram", "Alguns itens mudaram de situação. Nada foi enviado: remova os marcados e confirme de novo.", bad)
		return
	}
	var id int64
	err = tx.QueryRow(r.Context(), `insert into stock_shipments (from_city_id, to_city_id, sender_id, notes, client_key) values ($1,$2,$3,$4,$5) returning id`,
		cityID, in.ToCityID, u.ID, web.Trim(in.Notes, 500), key).Scan(&id)
	if web.IsForeignKeyViolation(err) {
		web.BadRequest(w, "Cidade de destino inválida.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := move(r.Context(), tx, in.ItemIDs, Movement{Type: "ENVIO", From: AtCity(cityID), To: InShipment(id), RefType: "remessa", RefID: id, Actor: u.ID}); err != nil {
		fail(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusCreated, map[string]int64{"id": id})
	}
}

func (a *App) listShipments(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	where := `(s.from_city_id=$1 or s.to_city_id=$1)`
	switch r.URL.Query().Get("filtro") {
	case "receber":
		where = `s.to_city_id=$1 and exists(select 1 from stock_items where shipment_id=s.id)`
	case "enviadas":
		where = `s.from_city_id=$1`
	case "transito":
		where = `(s.from_city_id=$1 or s.to_city_id=$1) and exists(select 1 from stock_items where shipment_id=s.id)`
	}
	rows, err := a.DB.Query(r.Context(), `select `+shipmentCols+shipmentFrom+`where `+where+` order by s.created_at desc limit 200`, cityID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Shipment{}
	for rows.Next() {
		s, err := scanShipment(rows)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, s)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) getShipment(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	id := web.PathID(r)
	s, err := scanShipment(a.DB.QueryRow(r.Context(), `select `+shipmentCols+shipmentFrom+`where s.id=$1 and (s.from_city_id=$2 or s.to_city_id=$2)`, id, cityID))
	if err != nil {
		web.NotFound(w, "Remessa não encontrada para esta cidade.")
		return
	}
	type line struct {
		ItemSummary
		State string `json:"state"` // em_transito, recebido, retornado
	}
	rows, err := a.DB.Query(r.Context(), `select `+itemCols+`,
		case when i.shipment_id = $1 then 'em_transito'
		     when exists(select 1 from stock_movements where item_id=i.id and from_shipment_id=$1 and type='CHEGADA') then 'recebido'
		     else 'retornado' end`+itemFrom+`
		where i.id in (select item_id from stock_movements where type='ENVIO' and to_shipment_id=$1) order by i.kind, i.id`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	lines := []line{}
	for rows.Next() {
		var l line
		it, err := scanItem(rows, &l.State)
		if err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		l.ItemSummary = it
		lines = append(lines, l)
	}
	rows.Close()
	type event struct {
		Kind      string    `json:"kind"`
		Actor     string    `json:"actor"`
		Notes     string    `json:"notes"`
		Count     int       `json:"count"`
		CreatedAt time.Time `json:"created_at"`
	}
	erows, err := a.DB.Query(r.Context(), `select e.kind, u.name, e.notes,
		(select count(*) from stock_movements where ref_type='evento_remessa' and ref_id=e.id), e.created_at
		from shipment_events e join users u on u.id=e.actor_id where e.shipment_id=$1 order by e.id`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	events := []event{}
	for erows.Next() {
		var e event
		erows.Scan(&e.Kind, &e.Actor, &e.Notes, &e.Count, &e.CreatedAt)
		events = append(events, e)
	}
	erows.Close()
	web.JSON(w, http.StatusOK, map[string]any{"shipment": s, "items": lines, "events": events})
}

// receiveShipment: o destino bipa o que chegou. Só os itens bipados entram
// no estoque; o resto continua em trânsito e pode ser conferido depois.
func (a *App) receiveShipment(w http.ResponseWriter, r *http.Request) {
	a.landShipment(w, r, "CHEGADA")
}

// returnShipment: a origem traz de volta os itens que não chegaram.
func (a *App) returnShipment(w http.ResponseWriter, r *http.Request) {
	a.landShipment(w, r, "RETORNO")
}

func (a *App) landShipment(w http.ResponseWriter, r *http.Request, kind string) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		ItemIDs   []int64 `json:"item_ids"`
		Notes     string  `json:"notes"`
		ClientKey string  `json:"client_key"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Notes = web.Trim(in.Notes, 500)
	id := web.PathID(r)
	u := plataforma.Usuario(r)
	key, err := uuid.Parse(in.ClientKey)
	if err != nil {
		key = uuid.New()
	}
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	var from, to int64
	if err := tx.QueryRow(r.Context(), `select from_city_id, to_city_id from stock_shipments where id=$1 for update`, id).Scan(&from, &to); err != nil {
		web.NotFound(w, "Remessa não encontrada.")
		return
	}
	if kind == "CHEGADA" && to != cityID {
		web.Conflict(w, "A remessa só é recebida na cidade de destino. Troque a cidade no topo da tela.")
		return
	}
	if kind == "RETORNO" {
		if from != cityID {
			web.Conflict(w, "Só a cidade de origem pode trazer os itens de volta.")
			return
		}
		if in.Notes == "" {
			web.BadRequest(w, "Explique por que os itens estão voltando (extravio, envio por engano...).")
			return
		}
		// Retorno leva todos os pendentes.
		rows, err := tx.Query(r.Context(), `select id from stock_items where shipment_id=$1 order by id for update`, id)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		in.ItemIDs = nil
		for rows.Next() {
			var x int64
			rows.Scan(&x)
			in.ItemIDs = append(in.ItemIDs, x)
		}
		rows.Close()
	} else if _, err := tx.Exec(r.Context(), `select id from stock_items where id = any($1) order by id for update`, in.ItemIDs); err != nil {
		web.Internal(w, r, err)
		return
	}
	if len(in.ItemIDs) == 0 {
		web.BadRequest(w, "Nenhum item pendente para registrar.")
		return
	}
	var existing int64
	if err := tx.QueryRow(r.Context(), `select id from shipment_events where client_key=$1`, key).Scan(&existing); err == nil {
		web.JSON(w, http.StatusOK, map[string]int64{"id": existing})
		return
	}
	var eventID int64
	if err := tx.QueryRow(r.Context(), `insert into shipment_events (shipment_id, kind, city_id, actor_id, notes, client_key) values ($1,$2,$3,$4,$5,$6) returning id`,
		id, kind, cityID, u.ID, in.Notes, key).Scan(&eventID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := move(r.Context(), tx, in.ItemIDs, Movement{Type: kind, From: InShipment(id), To: AtCity(cityID), RefType: "evento_remessa", RefID: eventID,
		Notes: in.Notes, Actor: u.ID}); err != nil {
		fail(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]int64{"id": eventID})
	}
}
