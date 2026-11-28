package estoque

import (
	"context"
	"net/http"
	"strings"
	"time"

	"newlife-erp/internal/db"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Ident struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type ItemSummary struct {
	ID             int64     `json:"id"`
	Kind           string    `json:"kind"`
	Serial         string    `json:"serial"`
	MAC            string    `json:"mac"`
	ICCID          string    `json:"iccid"`
	Model          string    `json:"model"`
	Manufacturer   string    `json:"manufacturer"`
	Carrier        string    `json:"carrier"`
	MVNODisplay    string    `json:"mvno_display"`
	OperatorStatus string    `json:"operator_status"`
	Subscriber     string    `json:"subscriber"`
	Holder         Holder    `json:"holder"`
	HolderLabel    string    `json:"holder_label"`
	HolderSince    time.Time `json:"holder_since"`
}

const itemCols = `i.id, i.kind, coalesce(i.serial,''), coalesce(i.mac,''), coalesce(i.iccid,''), i.model, i.manufacturer,
	i.carrier, i.mvno_display, i.operator_status, i.subscriber, i.city_id, i.technician_id, i.shipment_id, i.holder_since,
	case when i.city_id is not null then 'Estoque · ' || c.name
	     when i.technician_id is not null then 'Técnico · ' || u.name
	     else 'Em trânsito · remessa ' || lpad(s.number::text, 4, '0') end`

const itemFrom = ` from stock_items i left join cities c on c.id = i.city_id left join users u on u.id = i.technician_id
	left join stock_shipments s on s.id = i.shipment_id `

func scanItem(row interface{ Scan(...any) error }, extra ...any) (ItemSummary, error) {
	var it ItemSummary
	dest := []any{&it.ID, &it.Kind, &it.Serial, &it.MAC, &it.ICCID, &it.Model, &it.Manufacturer, &it.Carrier, &it.MVNODisplay,
		&it.OperatorStatus, &it.Subscriber, &it.Holder.CityID, &it.Holder.TechnicianID, &it.Holder.ShipmentID, &it.HolderSince, &it.HolderLabel}
	err := row.Scan(append(dest, extra...)...)
	return it, err
}

func (a *App) loadItem(ctx context.Context, id int64) (ItemSummary, error) {
	return scanItem(a.DB.QueryRow(ctx, `select `+itemCols+itemFrom+`where i.id=$1`, id))
}

func queryItems(ctx context.Context, q db.Querier, where string, args ...any) ([]ItemSummary, error) {
	rows, err := q.Query(ctx, `select `+itemCols+itemFrom+`where `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ItemSummary{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, it)
	}
	return list, rows.Err()
}

type MovementView struct {
	ID        int64     `json:"id"`
	Type      string    `json:"type"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	RefType   string    `json:"ref_type"`
	RefID     *int64    `json:"ref_id"`
	Notes     string    `json:"notes"`
	Actor     string    `json:"actor"`
	CreatedAt time.Time `json:"created_at"`
}

const holderLabelSQL = `case when %[1]s_city_id is not null then (select 'Estoque · ' || name from cities where id = %[1]s_city_id)
	when %[1]s_technician_id is not null then (select 'Técnico · ' || name from users where id = %[1]s_technician_id)
	when %[1]s_shipment_id is not null then (select 'Remessa ' || lpad(number::text, 4, '0') from stock_shipments where id = %[1]s_shipment_id)
	else '' end`

func (a *App) movements(ctx context.Context, itemID int64) ([]MovementView, error) {
	from := strings.ReplaceAll(holderLabelSQL, "%[1]s", "m.from")
	to := strings.ReplaceAll(holderLabelSQL, "%[1]s", "m.to")
	rows, err := a.DB.Query(ctx, `select m.id, m.type, `+from+`, `+to+`, m.ref_type, m.ref_id, m.notes, u.name, m.created_at
		from stock_movements m join users u on u.id = m.actor_id where m.item_id=$1 order by m.id desc`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []MovementView{}
	for rows.Next() {
		var m MovementView
		if err := rows.Scan(&m.ID, &m.Type, &m.From, &m.To, &m.RefType, &m.RefID, &m.Notes, &m.Actor, &m.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// itemDetail: dados, identificadores, histórico de custódia e fotos.
func (a *App) itemDetail(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	it, err := a.loadItem(r.Context(), id)
	if web.IsNoRows(err) {
		web.NotFound(w, "Item não encontrado.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	idents := []Ident{}
	rows, err := a.DB.Query(r.Context(), `select kind, value from stock_identifiers where item_id=$1 order by kind, value`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var x Ident
		rows.Scan(&x.Kind, &x.Value)
		idents = append(idents, x)
	}
	rows.Close()
	movs, err := a.movements(r.Context(), id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	captures := []Capture{}
	crow, err := a.DB.Query(r.Context(), `select `+captureCols+captureFrom+`where c.item_id=$1 order by c.received_at desc`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for crow.Next() {
		c, err := scanCapture(crow)
		if err == nil {
			captures = append(captures, c)
		}
	}
	crow.Close()
	web.JSON(w, http.StatusOK, map[string]any{"item": it, "identifiers": idents, "movements": movs, "captures": captures})
}

// track busca por serial, MAC, ICCID ou código de barras em todas as cidades.
func (a *App) track(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 3 {
		web.JSON(w, http.StatusOK, []ItemSummary{})
		return
	}
	ids, err := lookupItems(r.Context(), a.DB, q)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	// Também aceita parte do código (ex.: últimos dígitos do serial).
	like := "%" + strings.ToUpper(q) + "%"
	rows, err := a.DB.Query(r.Context(), `select distinct item_id from stock_identifiers where upper(value) like $1 limit 20`, like)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		dup := false
		for _, x := range ids {
			dup = dup || x == id
		}
		if !dup {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		web.JSON(w, http.StatusOK, []ItemSummary{})
		return
	}
	list, err := queryItems(r.Context(), a.DB, `i.id = any($1) order by i.id`, ids)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list)
}

// overview: números da cidade em operação e, para o admin, de todas as cidades.
func (a *App) overview(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	type cityStats struct {
		CityID          int64  `json:"city_id"`
		City            string `json:"city"`
		RoutersInStock  int    `json:"routers_in_stock"`
		RoutersWithTech int    `json:"routers_with_tech"`
		SimsInStock     int    `json:"sims_in_stock"`
		SimsWithTech    int    `json:"sims_with_tech"`
		InboundTransit  int    `json:"inbound_transit"`
		OutboundTransit int    `json:"outbound_transit"`
		BatchesWaiting  int    `json:"batches_waiting"`
		PhotosPending   int    `json:"photos_pending"`
		OldItems        int    `json:"old_items"`
		LowMaterials    int    `json:"low_materials"`
	}
	where := `c.id = $1`
	args := []any{cityID}
	if plataforma.Usuario(r).IsAdmin() {
		where = `c.active`
		args = nil
	}
	rows, err := a.DB.Query(r.Context(), `select c.id, c.name,
		(select count(*) from stock_items where kind='roteador' and city_id=c.id),
		(select count(*) from stock_items i join users u on u.id=i.technician_id where i.kind='roteador' and u.city_id=c.id),
		(select count(*) from stock_items where kind='chip' and city_id=c.id),
		(select count(*) from stock_items i join users u on u.id=i.technician_id where i.kind='chip' and u.city_id=c.id),
		(select count(*) from stock_items i join stock_shipments s on s.id=i.shipment_id where s.to_city_id=c.id),
		(select count(*) from stock_items i join stock_shipments s on s.id=i.shipment_id where s.from_city_id=c.id),
		(select count(*) from delivery_batches where city_id=c.id and status in ('ENVIADO','CONFERINDO')),
		(select count(*) from captures where city_id=c.id and status not in ('IDENTIFICADA','DESCARTADA')),
		(select count(*) from stock_items i join users u on u.id=i.technician_id where i.kind='roteador' and u.city_id=c.id
			and i.holder_since < now() - interval '7 days'),
		(select count(*) from materials m left join material_balances b on b.material_id=m.id and b.city_id=c.id
			where m.active and m.min_stock > 0 and coalesce(b.quantity,0) < m.min_stock)
		from cities c where `+where+` order by c.position, c.name`, args...)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []cityStats{}
	for rows.Next() {
		var s cityStats
		if err := rows.Scan(&s.CityID, &s.City, &s.RoutersInStock, &s.RoutersWithTech, &s.SimsInStock, &s.SimsWithTech,
			&s.InboundTransit, &s.OutboundTransit, &s.BatchesWaiting, &s.PhotosPending, &s.OldItems, &s.LowMaterials); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, s)
	}
	web.JSON(w, http.StatusOK, map[string]any{"city_id": cityID, "cities": list})
}

type techRow struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	WhatsApp    string     `json:"whatsapp"`
	Active      bool       `json:"active"`
	Routers     int        `json:"routers"`
	Sims        int        `json:"sims"`
	Photos      int        `json:"photos"`
	OpenBatches int        `json:"open_batches"`
	OldestSince *time.Time `json:"oldest_since"`
}

// technicians: saldo de cada técnico da cidade.
func (a *App) technicians(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `select u.id, u.name, u.whatsapp, u.active,
		(select count(*) from stock_items where technician_id=u.id and kind='roteador'),
		(select count(*) from stock_items where technician_id=u.id and kind='chip'),
		(select count(*) from captures where technician_id=u.id and status not in ('IDENTIFICADA','DESCARTADA')),
		(select count(*) from delivery_batches where technician_id=u.id and status in ('ENVIADO','CONFERINDO')),
		(select min(holder_since) from stock_items where technician_id=u.id and kind='roteador')
		from users u where u.city_id=$1 and u.deleted_at is null and 'tecnico_campo' = any(u.functions)
		order by u.active desc, u.name`, cityID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []techRow{}
	for rows.Next() {
		var t techRow
		if err := rows.Scan(&t.ID, &t.Name, &t.WhatsApp, &t.Active, &t.Routers, &t.Sims, &t.Photos, &t.OpenBatches, &t.OldestSince); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, t)
	}
	web.JSON(w, http.StatusOK, list)
}

// technicianDetail: o que está com o técnico agora e o que ele já entregou.
func (a *App) technicianDetail(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	id := web.PathID(r)
	var name, whatsapp string
	var techCity *int64
	err := a.DB.QueryRow(r.Context(), `select name, whatsapp, city_id from users where id=$1`, id).Scan(&name, &whatsapp, &techCity)
	if err != nil || techCity == nil || *techCity != cityID {
		web.NotFound(w, "Técnico não encontrado nesta cidade.")
		return
	}
	held, err := queryItems(r.Context(), a.DB, `i.technician_id=$1 order by i.kind, i.holder_since`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	photos := []Capture{}
	prow, err := a.DB.Query(r.Context(), `select `+captureCols+captureFrom+`where c.technician_id=$1 and c.status not in ('IDENTIFICADA','DESCARTADA')
		order by c.received_at`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	for prow.Next() {
		if c, err := scanCapture(prow); err == nil {
			photos = append(photos, c)
		}
	}
	prow.Close()
	type delivered struct {
		ItemID     int64     `json:"item_id"`
		Kind       string    `json:"kind"`
		Code       string    `json:"code"`
		Model      string    `json:"model"`
		Type       string    `json:"type"`
		City       string    `json:"city"`
		ReceivedAt time.Time `json:"received_at"`
	}
	drows, err := a.DB.Query(r.Context(), `select i.id, i.kind, coalesce(i.serial, i.mac, i.iccid, ''), i.model, m.type, coalesce(c.name,''), m.created_at
		from stock_movements m join stock_items i on i.id=m.item_id left join cities c on c.id=m.to_city_id
		where m.from_technician_id=$1 order by m.id desc limit 300`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	given := []delivered{}
	for drows.Next() {
		var d delivered
		drows.Scan(&d.ItemID, &d.Kind, &d.Code, &d.Model, &d.Type, &d.City, &d.ReceivedAt)
		given = append(given, d)
	}
	drows.Close()
	web.JSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "whatsapp": whatsapp, "held": held, "photos": photos, "delivered": given})
}

// myHoldings: a aba "Comigo" do técnico.
func (a *App) myHoldings(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	type held struct {
		ItemSummary
		BatchNumber *int64 `json:"batch_number"`
	}
	rows, err := a.DB.Query(r.Context(), `select `+itemCols+`, (select b.number from delivery_batch_items bi join delivery_batches b on b.id=bi.batch_id
		where bi.active and (bi.item_id=i.id or bi.capture_id in (select id from captures where item_id=i.id)) limit 1)`+itemFrom+
		`where i.technician_id=$1 order by i.kind, i.holder_since`, u.ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	items := []held{}
	for rows.Next() {
		var h held
		it, err := scanItem(rows, &h.BatchNumber)
		if err != nil {
			rows.Close()
			web.Internal(w, r, err)
			return
		}
		h.ItemSummary = it
		items = append(items, h)
	}
	rows.Close()
	type photo struct {
		Capture
		BatchNumber *int64 `json:"batch_number"`
	}
	prow, err := a.DB.Query(r.Context(), `select `+captureCols+`, (select b.number from delivery_batch_items bi join delivery_batches b on b.id=bi.batch_id
		where bi.active and bi.capture_id=c.id limit 1)`+captureFrom+`where c.technician_id=$1 and c.status not in ('IDENTIFICADA','DESCARTADA')
		order by c.received_at`, u.ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	photos := []photo{}
	for prow.Next() {
		var p photo
		var c Capture
		err := prow.Scan(&c.ID, &c.ClientID, &c.TechnicianID, &c.Technician, &c.Status, &c.CapturedAt, &c.ReceivedAt, &c.TypedCode,
			&c.BarcodeCode, &c.ServiceOrder, &c.ReportedModel, &c.Condition, &c.Accessories, &c.TechNotes, &c.ItemID, &c.ReviewIssue, &c.ReviewedAt, &p.BatchNumber)
		if err != nil {
			prow.Close()
			web.Internal(w, r, err)
			return
		}
		if c.Accessories == nil {
			c.Accessories = []string{}
		}
		p.Capture = c
		photos = append(photos, p)
	}
	prow.Close()
	web.JSON(w, http.StatusOK, map[string]any{"items": items, "photos": photos})
}
