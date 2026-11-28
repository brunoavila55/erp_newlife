package estoque

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

// Inspeção padrão aplicada no bipe; exceções são ajustadas com um clique.
var defaultInspection = map[string]any{"fonte": true, "cabos": true, "estado": "bom", "obs": ""}

type Receipt struct {
	ID            int64      `json:"id"`
	TechnicianID  int64      `json:"technician_id"`
	Technician    string     `json:"technician"`
	TechWhatsApp  string     `json:"technician_whatsapp"`
	CityID        int64      `json:"city_id"`
	City          string     `json:"city"`
	ClerkID       int64      `json:"clerk_id"`
	Clerk         string     `json:"clerk"`
	BatchID       *int64     `json:"batch_id"`
	BatchNumber   *int64     `json:"batch_number"`
	OpenedAt      time.Time  `json:"opened_at"`
	ClosedAt      *time.Time `json:"closed_at"`
	ClosingReason string     `json:"closing_reason"`
	Expected      int        `json:"expected"`
	Confirmed     int        `json:"confirmed"`
}

const receiptCols = `r.id, r.technician_id, t.name, t.whatsapp, r.city_id, c.name, r.clerk_id, k.name, r.batch_id, b.number,
	r.opened_at, r.closed_at, r.closing_reason,
	(select count(*) from receipt_items where receipt_id=r.id),
	(select count(*) from receipt_items where receipt_id=r.id and confirmed_at is not null)`

const receiptFrom = ` from receipts r join users t on t.id=r.technician_id join cities c on c.id=r.city_id join users k on k.id=r.clerk_id
	left join delivery_batches b on b.id=r.batch_id `

func scanReceipt(row interface{ Scan(...any) error }) (Receipt, error) {
	var x Receipt
	err := row.Scan(&x.ID, &x.TechnicianID, &x.Technician, &x.TechWhatsApp, &x.CityID, &x.City, &x.ClerkID, &x.Clerk, &x.BatchID, &x.BatchNumber,
		&x.OpenedAt, &x.ClosedAt, &x.ClosingReason, &x.Expected, &x.Confirmed)
	return x, err
}

// openReceipt abre a conferência de um lote ou, sem lote, de tudo que está
// com o técnico. Se o técnico já tem uma conferência aberta, ela é retomada.
func (a *App) openReceipt(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	u := plataforma.Usuario(r)
	var in struct {
		BatchID      int64 `json:"batch_id"`
		TechnicianID int64 `json:"technician_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	techID := in.TechnicianID
	var batchStatus string
	if in.BatchID > 0 {
		var bCity int64
		err := tx.QueryRow(r.Context(), `select technician_id, city_id, status from delivery_batches where id=$1 for update`, in.BatchID).
			Scan(&techID, &bCity, &batchStatus)
		if err != nil {
			web.NotFound(w, "Lote não encontrado.")
			return
		}
		if bCity != cityID {
			web.Conflict(w, "Este lote é de outra cidade. Troque a cidade no topo da tela para conferir.")
			return
		}
		if batchStatus == "ENCERRADO" || batchStatus == "CANCELADO" {
			web.Conflict(w, "Este lote já foi encerrado ou cancelado.")
			return
		}
	}
	if techID == 0 {
		web.BadRequest(w, "Escolha o lote ou o técnico.")
		return
	}
	if ok, err := a.technicianInCity(r.Context(), techID, cityID); err != nil {
		web.Internal(w, r, err)
		return
	} else if !ok {
		web.Conflict(w, "O técnico não pertence à cidade em operação.")
		return
	}
	// Retoma a conferência aberta do técnico, se houver.
	var openID int64
	var openBatch *int64
	err := tx.QueryRow(r.Context(), `select id, batch_id from receipts where technician_id=$1 and closed_at is null for update`, techID).Scan(&openID, &openBatch)
	if err == nil {
		if in.BatchID > 0 && (openBatch == nil || *openBatch != in.BatchID) {
			web.Conflict(w, "Este técnico já tem outra conferência aberta. Encerre-a antes de abrir esta.")
			return
		}
		tx.Commit(r.Context())
		web.JSON(w, http.StatusOK, map[string]int64{"id": openID})
		return
	} else if !web.IsNoRows(err) {
		web.Internal(w, r, err)
		return
	}
	var batch *int64
	if in.BatchID > 0 {
		batch = &in.BatchID
	}
	var id int64
	if err := tx.QueryRow(r.Context(), `insert into receipts (technician_id, city_id, clerk_id, batch_id) values ($1,$2,$3,$4) returning id`,
		techID, cityID, u.ID, batch).Scan(&id); err != nil {
		web.Internal(w, r, err)
		return
	}
	// Itens previstos: os do lote (inclusive fotos já identificadas) ou tudo com o técnico.
	expected := `select id from stock_items where technician_id=$2 and kind='roteador'`
	if batch != nil {
		expected = `select i.id from stock_items i where i.technician_id=$2 and i.kind='roteador' and i.id in (
			select item_id from delivery_batch_items where batch_id=$3 and active and item_id is not null
			union select c.item_id from delivery_batch_items bi join captures c on c.id=bi.capture_id
			where bi.batch_id=$3 and bi.active and c.item_id is not null)`
		if _, err := tx.Exec(r.Context(), `update delivery_batches set status='CONFERINDO', receipt_id=$2 where id=$1`, in.BatchID, id); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	args := []any{id, techID}
	if batch != nil {
		args = append(args, *batch)
	}
	if _, err := tx.Exec(r.Context(), `insert into receipt_items (receipt_id, item_id) select $1, x.id from (`+expected+`) x`, args...); err != nil {
		web.Internal(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusCreated, map[string]int64{"id": id})
	}
}

type receiptLine struct {
	ItemSummary
	Expected    bool            `json:"expected"`
	ConfirmedAt *time.Time      `json:"confirmed_at"`
	Inspection  json.RawMessage `json:"inspection"`
}

type scanView struct {
	ID        int64     `json:"id"`
	Value     string    `json:"value"`
	Result    string    `json:"result"`
	ItemID    *int64    `json:"item_id"`
	Resolved  bool      `json:"resolved"`
	CreatedAt time.Time `json:"created_at"`
}

func (a *App) receiptData(ctx context.Context, id int64) (map[string]any, error) {
	rc, err := scanReceipt(a.DB.QueryRow(ctx, `select `+receiptCols+receiptFrom+`where r.id=$1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `select `+itemCols+`, ri.expected, ri.confirmed_at, ri.inspection`+itemFrom+`
		join receipt_items ri on ri.item_id=i.id where ri.receipt_id=$1 order by ri.confirmed_at desc nulls first, i.id`, id)
	if err != nil {
		return nil, err
	}
	lines := []receiptLine{}
	for rows.Next() {
		var l receiptLine
		it, err := scanItem(rows, &l.Expected, &l.ConfirmedAt, &l.Inspection)
		if err != nil {
			rows.Close()
			return nil, err
		}
		l.ItemSummary = it
		lines = append(lines, l)
	}
	rows.Close()
	srows, err := a.DB.Query(ctx, `select id, value, result, item_id, resolved, created_at from receipt_scans where receipt_id=$1 order by id desc`, id)
	if err != nil {
		return nil, err
	}
	scans := []scanView{}
	for srows.Next() {
		var s scanView
		srows.Scan(&s.ID, &s.Value, &s.Result, &s.ItemID, &s.Resolved, &s.CreatedAt)
		scans = append(scans, s)
	}
	srows.Close()
	// Fotos ainda sem identificação do técnico (do lote, ou todas sem lote).
	photoWhere := `c.technician_id=$1 and c.status not in ('IDENTIFICADA','DESCARTADA')`
	args := []any{rc.TechnicianID}
	if rc.BatchID != nil {
		photoWhere += ` and c.id in (select capture_id from delivery_batch_items where batch_id=$2 and capture_id is not null)`
		args = append(args, *rc.BatchID)
	}
	prow, err := a.DB.Query(ctx, `select `+captureCols+captureFrom+`where `+photoWhere+` order by c.received_at`, args...)
	if err != nil {
		return nil, err
	}
	photos := []Capture{}
	for prow.Next() {
		if c, err := scanCapture(prow); err == nil {
			photos = append(photos, c)
		}
	}
	prow.Close()
	return map[string]any{"receipt": rc, "items": lines, "scans": scans, "photos": photos}, nil
}

func (a *App) getReceipt(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	data, err := a.receiptData(r.Context(), web.PathID(r))
	if web.IsNoRows(err) {
		web.NotFound(w, "Conferência não encontrada.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if data["receipt"].(Receipt).CityID != cityID {
		web.Conflict(w, "Esta conferência é de outra cidade. Troque a cidade no topo da tela.")
		return
	}
	web.JSON(w, http.StatusOK, data)
}

// lockOpenReceipt trava a conferência e confere cidade e situação.
func lockOpenReceipt(ctx context.Context, tx pgx.Tx, id, cityID int64) (techID int64, batchID *int64, err error) {
	var rCity int64
	var closed *time.Time
	err = tx.QueryRow(ctx, `select technician_id, city_id, batch_id, closed_at from receipts where id=$1 for update`, id).
		Scan(&techID, &rCity, &batchID, &closed)
	if web.IsNoRows(err) {
		return 0, nil, &userError{Status: http.StatusNotFound, Code: "nao_encontrado", Message: "Conferência não encontrada."}
	}
	if err != nil {
		return 0, nil, err
	}
	if rCity != cityID {
		return 0, nil, conflictErr("outra_cidade", "Esta conferência é de outra cidade.", nil)
	}
	if closed != nil {
		return 0, nil, conflictErr("encerrada", "Esta conferência já foi encerrada.", nil)
	}
	return techID, batchID, nil
}

// confirmItem transfere o item do técnico para o estoque da cidade.
func confirmItem(ctx context.Context, tx pgx.Tx, receiptID, itemID, techID, cityID, actor int64) error {
	if err := move(ctx, tx, []int64{itemID}, Movement{Type: "RECEBIMENTO", From: WithTech(techID), To: AtCity(cityID),
		RefType: "conferencia", RefID: receiptID, Actor: actor}); err != nil {
		return err
	}
	insp, _ := json.Marshal(defaultInspection)
	_, err := tx.Exec(ctx, `update receipt_items set confirmed_at=now(), inspection=$3 where receipt_id=$1 and item_id=$2`, receiptID, itemID, insp)
	return err
}

type scanResult struct {
	ScanID  int64        `json:"scan_id"`
	Result  string       `json:"result"`
	Message string       `json:"message"`
	Item    *ItemSummary `json:"item,omitempty"`
}

// scanReceipt trata um bipe. Item previsto: recebido na hora com a inspeção
// padrão. Os demais casos viram ocorrência com a orientação do que fazer.
func (a *App) scanReceipt(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		Value string `json:"value"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	value := web.Trim(in.Value, 128)
	if value == "" {
		web.BadRequest(w, "Bipe ou digite o código.")
		return
	}
	id := web.PathID(r)
	u := plataforma.Usuario(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	techID, batchID, err := lockOpenReceipt(r.Context(), tx, id, cityID)
	if err != nil {
		fail(w, r, err)
		return
	}
	res := scanResult{}
	matches, err := lookupItems(r.Context(), tx, value)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	var itemID *int64
	switch len(matches) {
	case 0:
		res.Result = "DESCONHECIDO"
		res.Message = "Código não cadastrado."
		var photos int
		q := `select count(*) from captures where technician_id=$1 and status not in ('IDENTIFICADA','DESCARTADA')`
		args := []any{techID}
		if batchID != nil {
			q += ` and id in (select capture_id from delivery_batch_items where batch_id=$2)`
			args = append(args, *batchID)
		}
		tx.QueryRow(r.Context(), q, args...).Scan(&photos)
		if photos > 0 {
			res.Message += " Se for um dos equipamentos das fotos sem identificação, compare com a foto e identifique."
		} else {
			res.Message += " Separe o equipamento e registre a ocorrência."
		}
	case 1:
		itemID = &matches[0]
		it, err := scanItem(tx.QueryRow(r.Context(), `select `+itemCols+itemFrom+`where i.id=$1`, matches[0]))
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		res.Item = &it
		var inReceipt bool
		var confirmed *time.Time
		err = tx.QueryRow(r.Context(), `select true, confirmed_at from receipt_items where receipt_id=$1 and item_id=$2`, id, it.ID).Scan(&inReceipt, &confirmed)
		if err != nil && !web.IsNoRows(err) {
			web.Internal(w, r, err)
			return
		}
		switch {
		case it.Kind != "roteador":
			res.Result, res.Message = "DESCONHECIDO", "Este código é de um chip. Chips são devolvidos na tela de chips."
		case inReceipt && confirmed != nil:
			res.Result, res.Message = "REPETIDO", "Este equipamento já foi conferido agora há pouco."
		case inReceipt:
			if err := confirmItem(r.Context(), tx, id, it.ID, techID, cityID, u.ID); err != nil {
				fail(w, r, err)
				return
			}
			res.Result, res.Message = "RECEBIDO", "Recebido."
		case it.Holder.TechnicianID != nil && *it.Holder.TechnicianID == techID:
			res.Result, res.Message = "FORA_DO_LOTE", "O equipamento é deste técnico, mas não estava no lote. Inclua para receber."
		case it.Holder.TechnicianID != nil:
			res.Result = "OUTRO_TECNICO"
			res.Message = "Este equipamento está com outro técnico (" + strings.TrimPrefix(it.HolderLabel, "Técnico · ") + "). Separe e avise o administrador."
		default:
			res.Result, res.Message = "JA_NO_ESTOQUE", "Este equipamento já consta "+strings.ToLower(it.HolderLabel)+". Separe e avise o administrador."
		}
	default:
		res.Result, res.Message = "AMBIGUO", "Este código aparece em mais de um equipamento. Bipe outro código (MAC ou serial) do mesmo aparelho."
	}
	resolved := res.Result == "RECEBIDO" || res.Result == "REPETIDO"
	if err := tx.QueryRow(r.Context(), `insert into receipt_scans (receipt_id, value, result, item_id, resolved) values ($1,$2,$3,$4,$5) returning id`,
		id, value, res.Result, itemID, resolved).Scan(&res.ScanID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, res)
	}
}

// includeInReceipt recebe um equipamento do técnico que estava fora do lote.
func (a *App) includeInReceipt(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		ItemID int64 `json:"item_id"`
		ScanID int64 `json:"scan_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	id := web.PathID(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	techID, _, err := lockOpenReceipt(r.Context(), tx, id, cityID)
	if err != nil {
		fail(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `insert into receipt_items (receipt_id, item_id, expected) values ($1,$2,false) on conflict do nothing`, id, in.ItemID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := confirmItem(r.Context(), tx, id, in.ItemID, techID, cityID, plataforma.Usuario(r).ID); err != nil {
		fail(w, r, err)
		return
	}
	tx.Exec(r.Context(), `update receipt_scans set resolved=true where id=$1 and receipt_id=$2`, in.ScanID, id)
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// identifyAtDesk: o código bipado não existe, mas é de uma das fotos sem
// identificação. O estoquista compara e confirma: o código passa a
// identificar o equipamento e ele é recebido na mesma transação.
func (a *App) identifyAtDesk(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		CaptureID int64  `json:"capture_id"`
		Value     string `json:"value"`
		ScanID    int64  `json:"scan_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	id := web.PathID(r)
	u := plataforma.Usuario(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	techID, _, err := lockOpenReceipt(r.Context(), tx, id, cityID)
	if err != nil {
		fail(w, r, err)
		return
	}
	var capTech int64
	var reportedModel string
	if err := tx.QueryRow(r.Context(), `select technician_id, reported_model from captures where id=$1`, in.CaptureID).Scan(&capTech, &reportedModel); err != nil || capTech != techID {
		web.Conflict(w, "Esta foto não é do técnico desta conferência.")
		return
	}
	ids := codeToIdentifiers(in.Value)
	inp := identifyInput{Serial: ids.Serial, MACs: ids.MACs, Model: reportedModel}
	itemID, err := identify(r.Context(), tx, in.CaptureID, inp, u.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `insert into receipt_items (receipt_id, item_id, expected) values ($1,$2,true) on conflict do nothing`, id, itemID); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := confirmItem(r.Context(), tx, id, itemID, techID, cityID, u.ID); err != nil {
		fail(w, r, err)
		return
	}
	tx.Exec(r.Context(), `update receipt_scans set resolved=true where id=$1 and receipt_id=$2`, in.ScanID, id)
	tx.Exec(r.Context(), `insert into receipt_scans (receipt_id, value, result, item_id, resolved) values ($1,$2,'IDENTIFICADO_PELA_FOTO',$3,true)`,
		id, web.Trim(in.Value, 128), itemID)
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]int64{"item_id": itemID})
	}
}

// inspectItem registra a exceção da inspeção (sem fonte, sem cabos, avariado).
func (a *App) inspectItem(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		Fonte  bool   `json:"fonte"`
		Cabos  bool   `json:"cabos"`
		Estado string `json:"estado"`
		Obs    string `json:"obs"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if in.Estado != "bom" && in.Estado != "avariado" && in.Estado != "sucata" {
		web.BadRequest(w, "Estado inválido.")
		return
	}
	in.Obs = web.Trim(in.Obs, 300)
	id := web.PathID(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	if _, _, err := lockOpenReceipt(r.Context(), tx, id, cityID); err != nil {
		fail(w, r, err)
		return
	}
	raw, _ := json.Marshal(in)
	tag, err := tx.Exec(r.Context(), `update receipt_items set inspection=$3 where receipt_id=$1 and item_id=$2 and confirmed_at is not null`,
		id, web.PathInt(r, "item"), raw)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Conflict(w, "O item ainda não foi recebido nesta conferência.")
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// closeReceipt encerra a conferência. Itens não recebidos continuam com o
// técnico e podem entrar em outro lote. Pendências exigem justificativa.
func (a *App) closeReceipt(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Reason = web.Trim(in.Reason, 500)
	id := web.PathID(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	techID, batchID, err := lockOpenReceipt(r.Context(), tx, id, cityID)
	if err != nil {
		fail(w, r, err)
		return
	}
	var missing, occurrences, photos int
	tx.QueryRow(r.Context(), `select count(*) from receipt_items where receipt_id=$1 and confirmed_at is null`, id).Scan(&missing)
	tx.QueryRow(r.Context(), `select count(*) from receipt_scans where receipt_id=$1 and not resolved`, id).Scan(&occurrences)
	if batchID != nil {
		tx.QueryRow(r.Context(), `select count(*) from delivery_batch_items bi join captures c on c.id=bi.capture_id
			where bi.batch_id=$1 and bi.active and c.status not in ('IDENTIFICADA','DESCARTADA')`, *batchID).Scan(&photos)
	}
	if missing+occurrences+photos > 0 && in.Reason == "" {
		web.ErrorWith(w, http.StatusBadRequest, "justificativa", "Há pendências: explique o que aconteceu para encerrar.",
			map[string]int{"faltantes": missing, "ocorrencias": occurrences, "fotos": photos})
		return
	}
	if _, err := tx.Exec(r.Context(), `update receipts set closed_at=now(), closing_reason=$2 where id=$1`, id, in.Reason); err != nil {
		web.Internal(w, r, err)
		return
	}
	if batchID != nil {
		if _, err := tx.Exec(r.Context(), `update delivery_batches set status='ENCERRADO', finished_at=now() where id=$1`, *batchID); err != nil {
			web.Internal(w, r, err)
			return
		}
		if _, err := tx.Exec(r.Context(), `update delivery_batch_items set active=false where batch_id=$1`, *batchID); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	plataforma.Auditar(r.Context(), tx, plataforma.Usuario(r).ID, "estoque.conferencia.encerrada", "conferencia", web.Itoa(id),
		map[string]any{"tecnico": techID, "faltantes": missing, "ocorrencias": occurrences, "fotos": photos, "motivo": in.Reason})
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// listReceipts: comprovantes da cidade (abertas primeiro).
func (a *App) listReceipts(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `select `+receiptCols+receiptFrom+`where r.city_id=$1
		and ($2 = 0 or r.technician_id = $2)
		order by r.closed_at is null desc, r.opened_at desc limit 200`, cityID, web.QueryInt(r, "tecnico", 0))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Receipt{}
	for rows.Next() {
		x, err := scanReceipt(rows)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, x)
	}
	web.JSON(w, http.StatusOK, list)
}
