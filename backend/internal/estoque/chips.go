package estoque

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

// listSims lista os chips da cidade: no estoque, com técnicos ou em trânsito.
func (a *App) listSims(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	where := `i.kind='chip' and (`
	switch r.URL.Query().Get("onde") {
	case "estoque":
		where += `i.city_id=$1`
	case "tecnicos":
		where += `i.technician_id in (select id from users where city_id=$1)`
	case "transito":
		where += `i.shipment_id in (select id from stock_shipments where from_city_id=$1 or to_city_id=$1)`
	default:
		where += `i.city_id=$1 or i.technician_id in (select id from users where city_id=$1)
			or i.shipment_id in (select id from stock_shipments where from_city_id=$1 or to_city_id=$1)`
	}
	where += `) and ($2 = '' or i.iccid like '%' || $2 || '%' or busca_normalizada(i.subscriber) like '%' || busca_normalizada($2) || '%')
		and ($3 = 0 or i.technician_id = $3) order by i.holder_since desc, i.iccid limit 500`
	list, err := queryItems(r.Context(), a.DB, where, cityID, q, web.QueryInt(r, "tecnico", 0))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	var total, inStock, withTech int
	a.DB.QueryRow(r.Context(), `select count(*), count(*) filter (where city_id=$1),
		count(*) filter (where technician_id in (select id from users where city_id=$1))
		from stock_items where kind='chip' and (city_id=$1 or technician_id in (select id from users where city_id=$1))`, cityID).
		Scan(&total, &inStock, &withTech)
	web.JSON(w, http.StatusOK, map[string]any{"items": list, "in_stock": inStock, "with_tech": withTech, "total": total})
}

type simRow struct {
	Line        int    `json:"line"`
	ICCID       string `json:"iccid"`
	Status      string `json:"status"`
	Subscriber  string `json:"subscriber"`
	Carrier     string `json:"carrier"`
	MVNODisplay string `json:"mvno_display"`
}

type rejected struct {
	Line   int    `json:"line"`
	ICCID  string `json:"iccid"`
	Reason string `json:"reason"`
}

// importSims recebe as linhas já lidas do .xlsx no navegador. Com dry_run,
// executa tudo e desfaz, para a prévia. Chips novos entram no estoque da
// cidade; os existentes só têm os dados da operadora atualizados.
func (a *App) importSims(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		FileName  string   `json:"file_name"`
		Rows      []simRow `json:"rows"`
		DryRun    bool     `json:"dry_run"`
		ClientKey string   `json:"client_key"`
	}
	if !web.DecodeLimit(w, r, &in, 8<<20) {
		return
	}
	if len(in.Rows) == 0 {
		web.BadRequest(w, "A planilha não tem linhas com ICCID.")
		return
	}
	if len(in.Rows) > 20000 {
		web.BadRequest(w, "Planilha grande demais (máximo de 20.000 linhas por importação).")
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
	if !in.DryRun {
		var summary json.RawMessage
		if err := tx.QueryRow(r.Context(), `select summary from sim_imports where client_key=$1`, key).Scan(&summary); err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Write(summary)
			return
		}
	}
	// Importações são serializadas para não criar o mesmo chip duas vezes.
	if _, err := tx.Exec(r.Context(), `select pg_advisory_xact_lock(4471001)`); err != nil {
		web.Internal(w, r, err)
		return
	}
	var importID int64
	if err := tx.QueryRow(r.Context(), `insert into sim_imports (city_id, actor_id, file_name, summary, client_key) values ($1,$2,$3,'{}',$4) returning id`,
		cityID, u.ID, web.Trim(in.FileName, 200), key).Scan(&importID); err != nil {
		web.Internal(w, r, err)
		return
	}
	summary := struct {
		New       int        `json:"novos"`
		Updated   int        `json:"atualizados"`
		Unchanged int        `json:"sem_mudanca"`
		Rejected  []rejected `json:"recusados"`
		City      string     `json:"cidade"`
	}{Rejected: []rejected{}, City: a.cityName(r.Context(), cityID)}
	seen := map[string]int{}
	for _, row := range in.Rows {
		iccid, msg := NormalizeICCID(row.ICCID)
		if msg != "" {
			summary.Rejected = append(summary.Rejected, rejected{row.Line, row.ICCID, msg})
			continue
		}
		if prev, dup := seen[iccid[:19]]; dup {
			summary.Rejected = append(summary.Rejected, rejected{row.Line, row.ICCID, "Repetido na planilha (linha " + web.Itoa(int64(prev)) + ")."})
			continue
		}
		seen[iccid[:19]] = row.Line
		info := []string{web.Trim(row.Carrier, 60), web.Trim(row.MVNODisplay, 60), web.Trim(row.Status, 60), web.Trim(row.Subscriber, 200)}
		var id int64
		var current []string = make([]string, 4)
		err := tx.QueryRow(r.Context(), `select id, carrier, mvno_display, operator_status, subscriber from stock_items
			where kind='chip' and (iccid=$1 or left(iccid,19)=left($1,19)) limit 1`, iccid).
			Scan(&id, &current[0], &current[1], &current[2], &current[3])
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			newID, err := createItem(r.Context(), tx, "chip", Identifiers{ICCID: iccid}, "", Movement{
				Type: "IMPORTACAO", To: AtCity(cityID), RefType: "importacao_chips", RefID: importID, Actor: u.ID})
			if err != nil {
				web.Internal(w, r, err)
				return
			}
			if _, err := tx.Exec(r.Context(), `update stock_items set carrier=$2, mvno_display=$3, operator_status=$4, subscriber=$5 where id=$1`,
				newID, info[0], info[1], info[2], info[3]); err != nil {
				web.Internal(w, r, err)
				return
			}
			summary.New++
		case err != nil:
			web.Internal(w, r, err)
			return
		default:
			changed := false
			for i := range info {
				if info[i] != "" && info[i] != current[i] {
					changed = true
				}
			}
			if !changed {
				summary.Unchanged++
				continue
			}
			if _, err := tx.Exec(r.Context(), `update stock_items set carrier=coalesce(nullif($2,''),carrier), mvno_display=coalesce(nullif($3,''),mvno_display),
				operator_status=coalesce(nullif($4,''),operator_status), subscriber=coalesce(nullif($5,''),subscriber), updated_at=now() where id=$1`,
				id, info[0], info[1], info[2], info[3]); err != nil {
				web.Internal(w, r, err)
				return
			}
			summary.Updated++
		}
	}
	raw, _ := json.Marshal(summary)
	if in.DryRun {
		web.JSON(w, http.StatusOK, json.RawMessage(raw))
		return
	}
	if _, err := tx.Exec(r.Context(), `update sim_imports set summary=$2 where id=$1`, importID, raw); err != nil {
		web.Internal(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, json.RawMessage(raw))
	}
}

// resolveSim encontra o chip pelo ICCID (19 ou 20 dígitos).
func resolveSim(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, code string) (ItemSummary, string) {
	iccid, msg := NormalizeICCID(code)
	if msg != "" {
		return ItemSummary{}, msg
	}
	it, err := scanItem(q.QueryRow(ctx, `select `+itemCols+itemFrom+`where i.kind='chip' and (i.iccid=$1 or left(i.iccid,19)=left($1,19)) limit 1`, iccid))
	if err != nil {
		return ItemSummary{}, "Chip não cadastrado. Importe a planilha da operadora antes."
	}
	return it, ""
}

// checkSims confere um bipe antes de entrar na lista (entrega ou devolução).
func (a *App) checkSims(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		Code         string `json:"code"`
		Kind         string `json:"kind"`
		TechnicianID int64  `json:"technician_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	it, msg := resolveSim(r.Context(), a.DB, in.Code)
	if msg == "" {
		msg = simTransferProblem(it, in.Kind, cityID, in.TechnicianID)
	}
	if msg != "" {
		web.JSON(w, http.StatusOK, map[string]any{"ok": false, "message": msg, "item": nilIfEmpty(it)})
		return
	}
	web.JSON(w, http.StatusOK, map[string]any{"ok": true, "item": it})
}

func nilIfEmpty(it ItemSummary) *ItemSummary {
	if it.ID == 0 {
		return nil
	}
	return &it
}

func simTransferProblem(it ItemSummary, kind string, cityID, techID int64) string {
	switch kind {
	case "ENTREGA":
		if it.Holder.CityID == nil || *it.Holder.CityID != cityID {
			return "Este chip não está no estoque desta cidade (" + it.HolderLabel + ")."
		}
	case "DEVOLUCAO":
		if it.Holder.TechnicianID == nil || *it.Holder.TechnicianID != techID {
			return "Este chip não está com este técnico (" + it.HolderLabel + ")."
		}
	default:
		return "Operação inválida."
	}
	return ""
}

// transferSims entrega ou devolve chips: tudo ou nada.
func (a *App) transferSims(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		Kind         string  `json:"kind"`
		TechnicianID int64   `json:"technician_id"`
		ItemIDs      []int64 `json:"item_ids"`
		Notes        string  `json:"notes"`
		ClientKey    string  `json:"client_key"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if in.Kind != "ENTREGA" && in.Kind != "DEVOLUCAO" {
		web.BadRequest(w, "Operação inválida.")
		return
	}
	if len(in.ItemIDs) == 0 {
		web.BadRequest(w, "Bipe pelo menos um chip.")
		return
	}
	if ok, err := a.technicianInCity(r.Context(), in.TechnicianID, cityID); err != nil {
		web.Internal(w, r, err)
		return
	} else if !ok {
		web.Conflict(w, "O técnico não pertence à cidade em operação.")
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
	// Trava os chips em ordem para evitar impasse entre entregas simultâneas.
	if _, err := tx.Exec(r.Context(), `select id from stock_items where id = any($1) order by id for update`, in.ItemIDs); err != nil {
		web.Internal(w, r, err)
		return
	}
	// Repetição: a chave é conferida depois do travamento.
	var existing int64
	if err := tx.QueryRow(r.Context(), `select id from sim_transfers where client_key=$1`, key).Scan(&existing); err == nil {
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
		if it.Kind != "chip" {
			bad = append(bad, map[string]any{"item_id": it.ID, "message": "Não é um chip."})
		} else if msg := simTransferProblem(it, in.Kind, cityID, in.TechnicianID); msg != "" {
			bad = append(bad, map[string]any{"item_id": it.ID, "iccid": it.ICCID, "message": msg})
		}
	}
	if len(items) != len(in.ItemIDs) || len(bad) > 0 {
		web.ErrorWith(w, http.StatusConflict, "itens_mudaram", "Alguns chips mudaram de situação. Nada foi registrado: remova os marcados e confirme de novo.", bad)
		return
	}
	var id int64
	if err := tx.QueryRow(r.Context(), `insert into sim_transfers (kind, city_id, technician_id, clerk_id, notes, client_key) values ($1,$2,$3,$4,$5,$6) returning id`,
		in.Kind, cityID, in.TechnicianID, u.ID, web.Trim(in.Notes, 500), key).Scan(&id); err != nil {
		web.Internal(w, r, err)
		return
	}
	m := Movement{Type: in.Kind, From: AtCity(cityID), To: WithTech(in.TechnicianID), RefType: "transferencia_chips", RefID: id, Actor: u.ID}
	if in.Kind == "DEVOLUCAO" {
		m.From, m.To = WithTech(in.TechnicianID), AtCity(cityID)
	}
	if err := move(r.Context(), tx, in.ItemIDs, m); err != nil {
		fail(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusCreated, map[string]int64{"id": id})
	}
}

type SimTransfer struct {
	ID           int64     `json:"id"`
	Number       int64     `json:"number"`
	Kind         string    `json:"kind"`
	TechnicianID int64     `json:"technician_id"`
	Technician   string    `json:"technician"`
	TechWhatsApp string    `json:"technician_whatsapp"`
	Clerk        string    `json:"clerk"`
	City         string    `json:"city"`
	Notes        string    `json:"notes"`
	Count        int       `json:"count"`
	CreatedAt    time.Time `json:"created_at"`
}

const transferCols = `t.id, t.number, t.kind, t.technician_id, u.name, u.whatsapp, k.name, c.name, t.notes,
	(select count(*) from stock_movements where ref_type='transferencia_chips' and ref_id=t.id), t.created_at`
const transferFrom = ` from sim_transfers t join users u on u.id=t.technician_id join users k on k.id=t.clerk_id join cities c on c.id=t.city_id `

func scanTransfer(row interface{ Scan(...any) error }) (SimTransfer, error) {
	var t SimTransfer
	err := row.Scan(&t.ID, &t.Number, &t.Kind, &t.TechnicianID, &t.Technician, &t.TechWhatsApp, &t.Clerk, &t.City, &t.Notes, &t.Count, &t.CreatedAt)
	return t, err
}

func (a *App) listSimTransfers(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `select `+transferCols+transferFrom+`where t.city_id=$1 and ($2=0 or t.technician_id=$2)
		order by t.created_at desc limit 200`, cityID, web.QueryInt(r, "tecnico", 0))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []SimTransfer{}
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, t)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) getSimTransfer(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	id := web.PathID(r)
	t, err := scanTransfer(a.DB.QueryRow(r.Context(), `select `+transferCols+transferFrom+`where t.id=$1 and t.city_id=$2`, id, cityID))
	if err != nil {
		web.NotFound(w, "Entrega não encontrada nesta cidade.")
		return
	}
	rows, err := a.DB.Query(r.Context(), `select i.iccid from stock_movements m join stock_items i on i.id=m.item_id
		where m.ref_type='transferencia_chips' and m.ref_id=$1 order by i.iccid`, id)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	iccids := []string{}
	for rows.Next() {
		var s string
		rows.Scan(&s)
		iccids = append(iccids, s)
	}
	web.JSON(w, http.StatusOK, map[string]any{"transfer": t, "iccids": iccids})
}
