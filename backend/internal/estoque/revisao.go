package estoque

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

// userError é um erro de regra de negócio com mensagem para a pessoa.
type userError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *userError) Error() string { return e.Message }

func conflictErr(code, msg string, details any) error {
	return &userError{Status: http.StatusConflict, Code: code, Message: msg, Details: details}
}

func badErr(msg string) error {
	return &userError{Status: http.StatusBadRequest, Code: "invalido", Message: msg}
}

// fail escreve o erro: de negócio com a mensagem; os demais como interno.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var ue *userError
	if errors.As(err, &ue) {
		web.ErrorWith(w, ue.Status, ue.Code, ue.Message, ue.Details)
		return
	}
	if errors.Is(err, ErrNotHere) {
		web.Conflict(w, "Um dos itens mudou de lugar enquanto você trabalhava. Atualize a tela e confira de novo.")
		return
	}
	web.Internal(w, r, err)
}

// HolderInfo descreve onde um item está, em texto para a pessoa.
type HolderInfo struct {
	Kind  string `json:"kind"` // cidade, tecnico, remessa
	ID    int64  `json:"id"`
	Label string `json:"label"`
}

func describeHolder(ctx context.Context, q pgx.Tx, h Holder) HolderInfo {
	var name string
	switch {
	case h.TechnicianID != nil:
		q.QueryRow(ctx, `select name from users where id=$1`, *h.TechnicianID).Scan(&name)
		return HolderInfo{"tecnico", *h.TechnicianID, "com o técnico " + name}
	case h.CityID != nil:
		q.QueryRow(ctx, `select name from cities where id=$1`, *h.CityID).Scan(&name)
		return HolderInfo{"cidade", *h.CityID, "no estoque de " + name}
	case h.ShipmentID != nil:
		var n int64
		q.QueryRow(ctx, `select number from stock_shipments where id=$1`, *h.ShipmentID).Scan(&n)
		return HolderInfo{"remessa", *h.ShipmentID, fmt.Sprintf("em trânsito na remessa %04d", n)}
	}
	return HolderInfo{}
}

type identifyInput struct {
	Serial       string   `json:"serial"`
	MACs         []string `json:"macs"`
	Barcode      string   `json:"barcode"`
	Model        string   `json:"model"`
	Manufacturer string   `json:"manufacturer"`
	// Confirm autoriza registrar nova coleta de um item que está em outro lugar.
	Confirm bool   `json:"confirm"`
	Notes   string `json:"notes"`
}

func (in *identifyInput) normalize() (Identifiers, error) {
	ids := Identifiers{Serial: NormalizeSerial(in.Serial), Barcode: strings.TrimSpace(in.Barcode)}
	for _, raw := range in.MACs {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		m := NormalizeMAC(raw)
		if m == "" {
			return ids, badErr(fmt.Sprintf("MAC inválido: %s. Use 12 dígitos hexadecimais, com ou sem separadores.", raw))
		}
		dup := false
		for _, x := range ids.MACs {
			dup = dup || x == m
		}
		if !dup {
			ids.MACs = append(ids.MACs, m)
		}
	}
	if len(ids.Serial) > 128 || len(ids.Barcode) > 128 {
		return ids, badErr("Código longo demais.")
	}
	if ids.Serial == "" && len(ids.MACs) == 0 {
		return ids, badErr("Informe pelo menos o serial ou um MAC.")
	}
	in.Model = web.Trim(in.Model, 80)
	in.Manufacturer = web.Trim(in.Manufacturer, 80)
	in.Notes = web.Trim(in.Notes, 500)
	return ids, nil
}

// identify liga uma coleta a um equipamento, dentro da transação do chamador:
//   - códigos novos: cria o equipamento com o técnico da coleta (COLETA);
//   - códigos de um equipamento que já está com o mesmo técnico: só acrescenta a evidência;
//   - códigos de um equipamento em outro lugar: pede confirmação e, confirmada
//     com justificativa, registra a nova coleta (o equipamento voltou a campo);
//   - códigos de equipamentos diferentes: recusa, para um humano decidir.
func identify(ctx context.Context, tx pgx.Tx, captureID int64, in identifyInput, actor int64) (int64, error) {
	ids, err := in.normalize()
	if err != nil {
		return 0, err
	}
	var techID int64
	var status string
	if err := tx.QueryRow(ctx, `select technician_id, status from captures where id=$1 for update`, captureID).Scan(&techID, &status); err != nil {
		return 0, err
	}
	if status == "IDENTIFICADA" || status == "DESCARTADA" {
		return 0, conflictErr("ja_decidida", "Esta foto já foi resolvida por outra pessoa. Atualize a lista.", nil)
	}
	// Serializa identificações para detectar a corrida pela primeira ocorrência.
	if _, err := tx.Exec(ctx, `lock table stock_identifiers in share row exclusive mode`); err != nil {
		return 0, err
	}
	matches, err := lookupAll(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	mov := Movement{Type: "COLETA", To: WithTech(techID), RefType: "captura", RefID: captureID, Notes: in.Notes, Actor: actor}
	var itemID int64
	switch len(matches) {
	case 0:
		itemID, err = createItem(ctx, tx, "roteador", ids, in.Model, mov)
		if err != nil {
			return 0, err
		}
	case 1:
		itemID = matches[0]
		var cur Holder
		var kind string
		if err := tx.QueryRow(ctx, `select kind, city_id, technician_id, shipment_id from stock_items where id=$1 for update`, itemID).
			Scan(&kind, &cur.CityID, &cur.TechnicianID, &cur.ShipmentID); err != nil {
			return 0, err
		}
		if kind != "roteador" {
			return 0, conflictErr("outro_tipo", "Esse código pertence a um chip, não a um roteador.", nil)
		}
		if !cur.Equal(WithTech(techID)) {
			where := describeHolder(ctx, tx, cur)
			if cur.ShipmentID != nil {
				return 0, conflictErr("em_transito", "Este equipamento está "+where.Label+". Receba a remessa antes de registrar a coleta.", where)
			}
			if !in.Confirm {
				return 0, conflictErr("confirmar_coleta", "Este equipamento já está "+where.Label+
					". Se ele voltou a campo e foi recolhido de novo, confirme para registrar a nova coleta.", where)
			}
			if in.Notes == "" {
				return 0, badErr("Explique por que o equipamento está sendo coletado de novo.")
			}
			mov.From = cur
			if err := move(ctx, tx, []int64{itemID}, mov); err != nil {
				return 0, err
			}
		}
		if err := addIdentifiers(ctx, tx, itemID, ids, actor); err != nil {
			return 0, err
		}
	default:
		return 0, conflictErr("codigos_divergentes",
			"Os códigos informados pertencem a equipamentos diferentes. Confira serial e MAC na foto ou marque como pendência.", matches)
	}
	if _, err := tx.Exec(ctx, `update stock_items set model = case when model = '' then $2 else model end,
		manufacturer = case when manufacturer = '' then $3 else manufacturer end, updated_at=now() where id=$1`,
		itemID, in.Model, in.Manufacturer); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `update captures set status='IDENTIFICADA', item_id=$2, review_issue='', reviewed_by=$3, reviewed_at=now()
		where id=$1`, captureID, itemID, actor); err != nil {
		return 0, err
	}
	return itemID, plataforma.Auditar(ctx, tx, actor, "estoque.captura.identificada", "captura", web.Itoa(captureID),
		map[string]any{"item": itemID, "serial": ids.Serial, "macs": ids.MACs, "barcode": ids.Barcode})
}

// ---------- handlers ----------

func (a *App) reviewQueue(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	where := `c.status in ('REVISAR','OCR_FALHOU','OCR_PENDENTE','OCR_PROCESSANDO')`
	switch status {
	case "identificadas":
		where = `c.status = 'IDENTIFICADA'`
	case "descartadas":
		where = `c.status = 'DESCARTADA'`
	case "pendencias":
		where = `c.status = 'REVISAR' and c.review_issue <> ''`
	}
	args := []any{}
	if tech := web.QueryInt(r, "tecnico", 0); tech > 0 {
		where += ` and c.technician_id = $1`
		args = append(args, tech)
	}
	rows, err := a.DB.Query(r.Context(), `select `+captureCols+`, coalesce(o.suggestions, '[]'), coalesce(o.warnings, '[]')`+captureFrom+`
		left join lateral (select suggestions, warnings from ocr_results where capture_id=c.id order by id desc limit 1) o on true
		where `+where+` order by c.received_at desc limit 200`, args...)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type row struct {
		Capture
		Suggestions json.RawMessage `json:"suggestions"`
		Warnings    json.RawMessage `json:"warnings"`
	}
	list := []row{}
	for rows.Next() {
		var c Capture
		var x row
		err := rows.Scan(&c.ID, &c.ClientID, &c.TechnicianID, &c.Technician, &c.Status, &c.CapturedAt, &c.ReceivedAt, &c.TypedCode,
			&c.BarcodeCode, &c.ServiceOrder, &c.ReportedModel, &c.Condition, &c.Accessories, &c.TechNotes, &c.ItemID, &c.ReviewIssue, &c.ReviewedAt,
			&x.Suggestions, &x.Warnings)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		if c.Accessories == nil {
			c.Accessories = []string{}
		}
		x.Capture = c
		list = append(list, x)
	}
	web.JSON(w, http.StatusOK, list)
}

type ocrResult struct {
	ID          int64           `json:"id"`
	OK          bool            `json:"ok"`
	Engine      string          `json:"engine"`
	RawText     string          `json:"raw_text"`
	Suggestions json.RawMessage `json:"suggestions"`
	Warnings    json.RawMessage `json:"warnings"`
	Error       string          `json:"error"`
	CreatedAt   time.Time       `json:"created_at"`
}

func (a *App) reviewDetail(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	c, err := scanCapture(a.DB.QueryRow(r.Context(), `select `+captureCols+captureFrom+`where c.id=$1`, id))
	if web.IsNoRows(err) {
		web.NotFound(w, "Foto não encontrada.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	rows, err := a.DB.Query(r.Context(), `select id, ok, engine, raw_text, suggestions, warnings, error, created_at
		from ocr_results where capture_id=$1 order by id desc`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	results := []ocrResult{}
	for rows.Next() {
		var o ocrResult
		rows.Scan(&o.ID, &o.OK, &o.Engine, &o.RawText, &o.Suggestions, &o.Warnings, &o.Error, &o.CreatedAt)
		results = append(results, o)
	}
	rows.Close()
	var item *ItemSummary
	if c.ItemID != nil {
		if it, err := a.loadItem(r.Context(), *c.ItemID); err == nil {
			item = &it
		}
	}
	web.JSON(w, http.StatusOK, map[string]any{"capture": c, "ocr": results, "item": item})
}

func (a *App) identifyCapture(w http.ResponseWriter, r *http.Request) {
	var in identifyInput
	if !web.Decode(w, r, &in) {
		return
	}
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	itemID, err := identify(r.Context(), tx, web.PathID(r), in, plataforma.Usuario(r).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]int64{"item_id": itemID})
	}
}

// flagCapture registra uma pendência (etiqueta ilegível, divergente...).
func (a *App) flagCapture(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Issue string `json:"issue"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Issue = web.Trim(in.Issue, 500)
	if in.Issue == "" {
		web.BadRequest(w, "Descreva a pendência.")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `update captures set status='REVISAR', review_issue=$2, reviewed_by=$3, reviewed_at=now()
		where id=$1 and status not in ('IDENTIFICADA','DESCARTADA')`, web.PathID(r), in.Issue, plataforma.Usuario(r).ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Conflict(w, "Esta foto já foi resolvida.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// discardCapture descarta uma foto que não é de equipamento (repetida, errada).
// A foto sai das pendências do técnico; o registro continua guardado.
func (a *App) discardCapture(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Reason = web.Trim(in.Reason, 500)
	if in.Reason == "" {
		web.BadRequest(w, "Informe o motivo do descarte.")
		return
	}
	id := web.PathID(r)
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `update captures set status='DESCARTADA', review_issue=$2, reviewed_by=$3, reviewed_at=now()
		where id=$1 and status not in ('IDENTIFICADA','DESCARTADA')`, id, in.Reason, plataforma.Usuario(r).ID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Conflict(w, "Esta foto já foi resolvida.")
		return
	}
	if _, err := tx.Exec(r.Context(), `update delivery_batch_items set active=false where capture_id=$1 and active`, id); err != nil {
		web.Internal(w, r, err)
		return
	}
	plataforma.Auditar(r.Context(), tx, plataforma.Usuario(r).ID, "estoque.captura.descartada", "captura", web.Itoa(id), in)
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func (a *App) retryOCR(w http.ResponseWriter, r *http.Request) {
	tag, err := a.DB.Exec(r.Context(), `update captures set status='OCR_PENDENTE', ocr_attempts=0, ocr_next_at=now(), ocr_locked_at=null
		where id=$1 and status in ('REVISAR','OCR_FALHOU')`, web.PathID(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		web.Conflict(w, "Só fotos aguardando revisão ou com falha podem ser lidas de novo.")
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
