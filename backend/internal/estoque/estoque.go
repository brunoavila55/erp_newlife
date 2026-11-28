// Package estoque implementa o módulo de estoque: roteadores recolhidos
// (coleta por foto, OCR, revisão, lotes e conferência no balcão), chips MVNO,
// remessas entre cidades e materiais sem serial.
//
// Toda mudança de lugar de um item passa por move(), que trava o item,
// confere de onde ele sai, atualiza o detentor e grava o movimento na mesma
// transação. O banco recusa (no commit) qualquer item cujo detentor não seja o
// destino do último movimento.
package estoque

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type App struct {
	DB      *pgxpool.Pool
	P       *plataforma.Server
	DataDir string
	OCR     Recognizer
}

// Holder é o lugar de um item: estoque de uma cidade, técnico ou remessa.
type Holder struct {
	CityID       *int64 `json:"city_id"`
	TechnicianID *int64 `json:"technician_id"`
	ShipmentID   *int64 `json:"shipment_id"`
}

func AtCity(id int64) Holder     { return Holder{CityID: &id} }
func WithTech(id int64) Holder   { return Holder{TechnicianID: &id} }
func InShipment(id int64) Holder { return Holder{ShipmentID: &id} }

func eq(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (h Holder) Equal(o Holder) bool {
	return eq(h.CityID, o.CityID) && eq(h.TechnicianID, o.TechnicianID) && eq(h.ShipmentID, o.ShipmentID)
}

func (h Holder) IsZero() bool { return h.CityID == nil && h.TechnicianID == nil && h.ShipmentID == nil }

// Movement descreve um movimento a gravar.
type Movement struct {
	Type    string
	From    Holder // vazio só na criação (COLETA nova, IMPORTACAO)
	To      Holder
	RefType string
	RefID   int64
	Notes   string
	Actor   int64
}

// ErrNotHere indica que o item não está onde a operação esperava.
var ErrNotHere = errors.New("item fora do lugar esperado")

// move transfere itens já travados (FOR UPDATE) pelo chamador. Confere que
// cada item está em m.From, atualiza o detentor e grava o movimento.
func move(ctx context.Context, tx pgx.Tx, itemIDs []int64, m Movement) error {
	for _, id := range itemIDs {
		var cur Holder
		if err := tx.QueryRow(ctx, `select city_id, technician_id, shipment_id from stock_items where id=$1 for update`, id).
			Scan(&cur.CityID, &cur.TechnicianID, &cur.ShipmentID); err != nil {
			return fmt.Errorf("travar item %d: %w", id, err)
		}
		if !m.From.IsZero() && !cur.Equal(m.From) {
			return fmt.Errorf("%w: item %d", ErrNotHere, id)
		}
		if _, err := tx.Exec(ctx, `update stock_items set city_id=$2, technician_id=$3, shipment_id=$4, holder_since=now(), updated_at=now() where id=$1`,
			id, m.To.CityID, m.To.TechnicianID, m.To.ShipmentID); err != nil {
			return err
		}
		if err := insertMovement(ctx, tx, id, cur, m); err != nil {
			return err
		}
	}
	return nil
}

func insertMovement(ctx context.Context, tx pgx.Tx, itemID int64, from Holder, m Movement) error {
	var refID *int64
	if m.RefID != 0 {
		refID = &m.RefID
	}
	_, err := tx.Exec(ctx, `insert into stock_movements (item_id, type, from_city_id, from_technician_id, from_shipment_id,
		to_city_id, to_technician_id, to_shipment_id, ref_type, ref_id, notes, actor_id)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		itemID, m.Type, from.CityID, from.TechnicianID, from.ShipmentID,
		m.To.CityID, m.To.TechnicianID, m.To.ShipmentID, m.RefType, refID, m.Notes, m.Actor)
	return err
}

// createItem cria um item já no detentor inicial, com o movimento de origem.
func createItem(ctx context.Context, tx pgx.Tx, kind string, ids Identifiers, model string, m Movement) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `insert into stock_items (kind, serial, mac, iccid, model, city_id, technician_id, shipment_id)
		values ($1, nullif($2,''), nullif($3,''), nullif($4,''), $5, $6, $7, $8) returning id`,
		kind, ids.Serial, ids.firstMAC(), ids.ICCID, model, m.To.CityID, m.To.TechnicianID, m.To.ShipmentID).Scan(&id)
	if err != nil {
		return 0, err
	}
	if err := addIdentifiers(ctx, tx, id, ids, m.Actor); err != nil {
		return 0, err
	}
	return id, insertMovement(ctx, tx, id, Holder{}, m)
}

func Register(p *plataforma.Server, dataDir string, ocr Recognizer) *App {
	a := &App{DB: p.DB, P: p, DataDir: dataDir, OCR: ocr}

	tech := plataforma.Acesso{Modulo: modulos.Estoque, Funcoes: []string{modulos.FuncTecnico}}
	clerk := plataforma.Acesso{Modulo: modulos.Estoque, Funcoes: []string{modulos.FuncEstoquista}}
	anyone := plataforma.Acesso{Modulo: modulos.Estoque, Funcoes: []string{modulos.FuncTecnico, modulos.FuncEstoquista}}
	admin := plataforma.Acesso{Modulo: modulos.Estoque, Papel: modulos.PapelAdmin}

	// Técnico
	p.Rota("POST /api/estoque/capturas", tech, a.uploadCapture)
	p.Rota("GET /api/estoque/capturas/{id}/foto", anyone, a.capturePhoto)
	p.Rota("GET /api/estoque/comigo", tech, a.myHoldings)
	p.Rota("POST /api/estoque/lotes", tech, a.createBatch)
	p.Rota("GET /api/estoque/meus-lotes", tech, a.myBatches)
	p.Rota("POST /api/estoque/lotes/{id}/cancelar", tech, a.cancelBatch)

	// Revisão de etiquetas (admin)
	p.Rota("GET /api/estoque/revisao", admin, a.reviewQueue)
	p.Rota("GET /api/estoque/revisao/{id}", admin, a.reviewDetail)
	p.Rota("POST /api/estoque/revisao/{id}/identificar", admin, a.identifyCapture)
	p.Rota("POST /api/estoque/revisao/{id}/pendencia", admin, a.flagCapture)
	p.Rota("POST /api/estoque/revisao/{id}/descartar", admin, a.discardCapture)
	p.Rota("POST /api/estoque/revisao/{id}/reprocessar", admin, a.retryOCR)

	// Estoquista: visão, técnicos, lotes e conferência
	p.Rota("GET /api/estoque/visao", clerk, a.overview)
	p.Rota("GET /api/estoque/tecnicos", clerk, a.technicians)
	p.Rota("GET /api/estoque/tecnicos/{id}", clerk, a.technicianDetail)
	p.Rota("GET /api/estoque/lotes", clerk, a.batchQueue)
	p.Rota("POST /api/estoque/conferencias", clerk, a.openReceipt)
	p.Rota("GET /api/estoque/conferencias", clerk, a.listReceipts)
	p.Rota("GET /api/estoque/conferencias/{id}", clerk, a.getReceipt)
	p.Rota("POST /api/estoque/conferencias/{id}/bipe", clerk, a.scanReceipt)
	p.Rota("POST /api/estoque/conferencias/{id}/incluir", clerk, a.includeInReceipt)
	p.Rota("POST /api/estoque/conferencias/{id}/identificar", clerk, a.identifyAtDesk)
	p.Rota("PUT /api/estoque/conferencias/{id}/itens/{item}", clerk, a.inspectItem)
	p.Rota("POST /api/estoque/conferencias/{id}/encerrar", clerk, a.closeReceipt)
	p.Rota("GET /api/estoque/rastrear", clerk, a.track)
	p.Rota("GET /api/estoque/itens/{id}", clerk, a.itemDetail)

	// Chips
	p.Rota("GET /api/estoque/chips", clerk, a.listSims)
	p.Rota("POST /api/estoque/chips/importar", clerk, a.importSims)
	p.Rota("POST /api/estoque/chips/conferir", clerk, a.checkSims)
	p.Rota("POST /api/estoque/chips/transferir", clerk, a.transferSims)
	p.Rota("GET /api/estoque/chips/transferencias", clerk, a.listSimTransfers)
	p.Rota("GET /api/estoque/chips/transferencias/{id}", clerk, a.getSimTransfer)

	// Remessas entre cidades
	p.Rota("GET /api/estoque/remessas", clerk, a.listShipments)
	p.Rota("GET /api/estoque/remessas/{id}", clerk, a.getShipment)
	p.Rota("POST /api/estoque/remessas/conferir", clerk, a.checkShipmentItems)
	p.Rota("POST /api/estoque/remessas", clerk, a.createShipment)
	p.Rota("POST /api/estoque/remessas/{id}/chegada", clerk, a.receiveShipment)
	p.Rota("POST /api/estoque/remessas/{id}/retorno", clerk, a.returnShipment)

	// Materiais
	p.Rota("GET /api/estoque/materiais", clerk, a.listMaterials)
	p.Rota("POST /api/estoque/materiais", clerk, a.saveMaterial)
	p.Rota("PUT /api/estoque/materiais/{id}", clerk, a.saveMaterial)
	p.Rota("POST /api/estoque/materiais/{id}/movimentos", clerk, a.moveMaterial)
	p.Rota("GET /api/estoque/materiais/{id}/movimentos", clerk, a.materialHistory)

	// Pessoas: troca de cidade e desativação bloqueadas com custódia em aberto.
	p.Ganchos.TrocaDeCidade = append(p.Ganchos.TrocaDeCidade, custodyBlock("trocar de cidade"))
	p.Ganchos.Desativacao = append(p.Ganchos.Desativacao, custodyBlock("desativar ou excluir a conta"))
	return a
}

// custodyBlock impede mudar a cidade ou desativar quem ainda tem itens,
// fotos sem identificação, lotes ou conferências em aberto.
func custodyBlock(action string) plataforma.Bloqueio {
	return func(ctx context.Context, tx pgx.Tx, userID int64) (string, error) {
		var items, photos, batches, receipts int
		err := tx.QueryRow(ctx, `select
			(select count(*) from stock_items where technician_id=$1),
			(select count(*) from captures where technician_id=$1 and status not in ('IDENTIFICADA','DESCARTADA')),
			(select count(*) from delivery_batches where technician_id=$1 and status in ('ENVIADO','CONFERINDO')),
			(select count(*) from receipts where (technician_id=$1 or clerk_id=$1) and closed_at is null)`, userID).
			Scan(&items, &photos, &batches, &receipts)
		if err != nil {
			return "", err
		}
		if items+photos+batches+receipts == 0 {
			return "", nil
		}
		return fmt.Sprintf("Não é possível %s: a pessoa ainda tem %d item(ns) em posse, %d foto(s) sem identificação, %d lote(s) e %d conferência(s) em aberto.",
			action, items, photos, batches, receipts), nil
	}
}

// cityOr resolve a cidade em operação ou escreve o erro.
func (a *App) city(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return a.P.CidadeOuErro(w, r)
}

func (a *App) begin(w http.ResponseWriter, r *http.Request) (pgx.Tx, bool) {
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return nil, false
	}
	return tx, true
}

func commit(w http.ResponseWriter, r *http.Request, tx pgx.Tx) bool {
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return false
	}
	return true
}

// userName busca o nome de uma pessoa (para mensagens).
func (a *App) userName(ctx context.Context, id int64) string {
	var name string
	a.DB.QueryRow(ctx, `select name from users where id=$1`, id).Scan(&name)
	return name
}

func (a *App) cityName(ctx context.Context, id int64) string {
	var name string
	a.DB.QueryRow(ctx, `select name from cities where id=$1`, id).Scan(&name)
	return name
}

// technicianInCity confere se a pessoa é técnico ativo da cidade.
func (a *App) technicianInCity(ctx context.Context, techID, cityID int64) (bool, error) {
	var ok bool
	err := a.DB.QueryRow(ctx, `select exists(select 1 from users where id=$1 and city_id=$2 and active and deleted_at is null
		and 'tecnico_campo' = any(functions))`, techID, cityID).Scan(&ok)
	return ok, err
}
