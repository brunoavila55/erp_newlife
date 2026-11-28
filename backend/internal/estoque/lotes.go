package estoque

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Batch struct {
	ID           int64      `json:"id"`
	Number       int64      `json:"number"`
	TechnicianID int64      `json:"technician_id"`
	Technician   string     `json:"technician"`
	Status       string     `json:"status"`
	Notes        string     `json:"notes"`
	ReceiptID    *int64     `json:"receipt_id"`
	CreatedAt    time.Time  `json:"created_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	Items        int        `json:"items"`
	Photos       int        `json:"photos"`
	Received     int        `json:"received"`
}

const batchCols = `b.id, b.number, b.technician_id, u.name, b.status, b.notes, b.receipt_id, b.created_at, b.finished_at,
	(select count(*) from delivery_batch_items where batch_id=b.id and item_id is not null),
	(select count(*) from delivery_batch_items where batch_id=b.id and capture_id is not null),
	(select count(*) from receipt_items where receipt_id=b.receipt_id and confirmed_at is not null)`

func scanBatch(row interface{ Scan(...any) error }) (Batch, error) {
	var b Batch
	err := row.Scan(&b.ID, &b.Number, &b.TechnicianID, &b.Technician, &b.Status, &b.Notes, &b.ReceiptID, &b.CreatedAt, &b.FinishedAt,
		&b.Items, &b.Photos, &b.Received)
	return b, err
}

// createBatch: o técnico monta o lote com o que vai entregar. O lote só
// declara a intenção; a custódia muda item a item na conferência.
func (a *App) createBatch(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	var in struct {
		ItemIDs    []int64 `json:"item_ids"`
		CaptureIDs []int64 `json:"capture_ids"`
		Notes      string  `json:"notes"`
		ClientKey  string  `json:"client_key"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if u.CityID == nil {
		web.BadRequest(w, "Sua conta não tem cidade definida.")
		return
	}
	if len(in.ItemIDs)+len(in.CaptureIDs) == 0 {
		web.BadRequest(w, "Escolha pelo menos um equipamento ou foto.")
		return
	}
	key, err := uuid.Parse(in.ClientKey)
	if err != nil {
		key = uuid.New()
	}
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	// Repetição do mesmo envio (rede caiu depois de gravar).
	if b, err := scanBatch(tx.QueryRow(r.Context(), `select `+batchCols+` from delivery_batches b join users u on u.id=b.technician_id
		where b.technician_id=$1 and b.client_key=$2`, u.ID, key)); err == nil {
		web.JSON(w, http.StatusOK, b)
		return
	}
	// Coletas já identificadas entram pelo equipamento.
	items := map[int64]bool{}
	for _, id := range in.ItemIDs {
		items[id] = true
	}
	captures := []int64{}
	for _, cid := range in.CaptureIDs {
		var status string
		var itemID *int64
		err := tx.QueryRow(r.Context(), `select status, item_id from captures where id=$1 and technician_id=$2 for update`, cid, u.ID).Scan(&status, &itemID)
		if err != nil {
			web.Conflict(w, "Uma das fotos não é sua ou não existe mais. Atualize a tela.")
			return
		}
		switch {
		case itemID != nil:
			items[*itemID] = true
		case status == "DESCARTADA":
			web.Conflict(w, "Uma das fotos foi descartada pela revisão. Atualize a tela.")
			return
		default:
			captures = append(captures, cid)
		}
	}
	for id := range items {
		var ok bool
		tx.QueryRow(r.Context(), `select exists(select 1 from stock_items where id=$1 and technician_id=$2 and kind='roteador')`, id, u.ID).Scan(&ok)
		if !ok {
			web.Conflict(w, "Um dos equipamentos não está mais com você. Atualize a tela.")
			return
		}
	}
	var batchID, number int64
	if err := tx.QueryRow(r.Context(), `insert into delivery_batches (technician_id, city_id, notes, client_key) values ($1,$2,$3,$4) returning id, number`,
		u.ID, *u.CityID, web.Trim(in.Notes, 500), key).Scan(&batchID, &number); err != nil {
		web.Internal(w, r, err)
		return
	}
	for id := range items {
		if _, err := tx.Exec(r.Context(), `insert into delivery_batch_items (batch_id, item_id) values ($1,$2)`, batchID, id); err != nil {
			if web.IsUniqueViolation(err, "") {
				web.Conflict(w, "Um dos equipamentos já está em outro lote aberto.")
				return
			}
			web.Internal(w, r, err)
			return
		}
	}
	for _, cid := range captures {
		if _, err := tx.Exec(r.Context(), `insert into delivery_batch_items (batch_id, capture_id) values ($1,$2)`, batchID, cid); err != nil {
			if web.IsUniqueViolation(err, "") {
				web.Conflict(w, "Uma das fotos já está em outro lote aberto.")
				return
			}
			web.Internal(w, r, err)
			return
		}
	}
	if !commit(w, r, tx) {
		return
	}
	b, err := scanBatch(a.DB.QueryRow(r.Context(), `select `+batchCols+` from delivery_batches b join users u on u.id=b.technician_id where b.id=$1`, batchID))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusCreated, b)
}

func (a *App) myBatches(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	rows, err := a.DB.Query(r.Context(), `select `+batchCols+` from delivery_batches b join users u on u.id=b.technician_id
		where b.technician_id=$1 order by b.created_at desc limit 50`, u.ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type batchView struct {
		Batch
		Lines []batchLine `json:"lines"`
	}
	list := []batchView{}
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, batchView{Batch: b})
	}
	rows.Close()
	for i := range list {
		lines, err := a.batchLines(r, list[i].ID, list[i].ReceiptID)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list[i].Lines = lines
	}
	web.JSON(w, http.StatusOK, list)
}

type batchLine struct {
	ItemID    *int64 `json:"item_id"`
	CaptureID *int64 `json:"capture_id"`
	Code      string `json:"code"`
	Model     string `json:"model"`
	Received  bool   `json:"received"`
}

func (a *App) batchLines(r *http.Request, batchID int64, receiptID *int64) ([]batchLine, error) {
	rows, err := a.DB.Query(r.Context(), `select bi.item_id, bi.capture_id,
		coalesce(i.serial, i.mac, nullif(c.typed_code,''), nullif(c.barcode_code,''), 'Foto sem identificação'),
		coalesce(i.model, c.reported_model, ''),
		exists(select 1 from receipt_items ri where ri.receipt_id=$2 and ri.item_id=bi.item_id and ri.confirmed_at is not null)
		from delivery_batch_items bi left join stock_items i on i.id=bi.item_id left join captures c on c.id=bi.capture_id
		where bi.batch_id=$1 order by bi.item_id nulls last`, batchID, receiptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := []batchLine{}
	for rows.Next() {
		var l batchLine
		if err := rows.Scan(&l.ItemID, &l.CaptureID, &l.Code, &l.Model, &l.Received); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
}

func (a *App) cancelBatch(w http.ResponseWriter, r *http.Request) {
	u := plataforma.Usuario(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `update delivery_batches set status='CANCELADO', finished_at=now()
		where id=$1 and technician_id=$2 and status='ENVIADO'`, web.PathID(r), u.ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Conflict(w, "Só é possível cancelar lotes que o estoque ainda não começou a conferir.")
		return
	}
	if _, err := tx.Exec(r.Context(), `update delivery_batch_items set active=false where batch_id=$1`, web.PathID(r)); err != nil {
		web.Internal(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// batchQueue: lotes aguardando ou em conferência na cidade.
func (a *App) batchQueue(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := a.DB.Query(r.Context(), `select `+batchCols+` from delivery_batches b join users u on u.id=b.technician_id
		where b.city_id=$1 and b.status in ('ENVIADO','CONFERINDO')
		and ($2 = '' or b.number::text = ltrim($2, '0') or busca_normalizada(u.name) like '%' || busca_normalizada($2) || '%')
		order by b.created_at`, cityID, q)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Batch{}
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, b)
	}
	web.JSON(w, http.StatusOK, list)
}
