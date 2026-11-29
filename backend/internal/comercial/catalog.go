package comercial

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"newlife-erp/internal/db"
	"newlife-erp/internal/pricing"
	"newlife-erp/internal/web"
)

// ---------- configurações gerais ----------

type Settings struct {
	CompanyName    string `json:"company_name"`
	CompanyDoc     string `json:"company_doc"`
	CompanyAddress string `json:"company_address"` // padrão, para cidades sem endereço próprio
	// CompanyAddresses é o endereço do cabeçalho por cidade (chave: id da cidade).
	CompanyAddresses    map[string]string `json:"company_addresses"`
	CompanyPhone        string            `json:"company_phone"`
	CompanyEmail        string            `json:"company_email"`
	QuoteValidityDays   int               `json:"quote_validity_days"`
	LineReservationDays int               `json:"line_reservation_days"`
	ProrataEnabled      bool              `json:"prorata_enabled"`
	PDFEnabled          bool              `json:"pdf_enabled"`
	PDFFooter           string            `json:"pdf_footer"`
	DueDays             []int             `json:"due_days"`
}

func loadSettings(ctx context.Context, q db.Querier) (Settings, error) {
	s := Settings{QuoteValidityDays: 7, LineReservationDays: 7, ProrataEnabled: true, PDFEnabled: true}
	var raw []byte
	if err := q.QueryRow(ctx, `select value from settings where key='comercial'`).Scan(&raw); err != nil {
		if web.IsNoRows(err) {
			return s, nil
		}
		return s, err
	}
	err := json.Unmarshal(raw, &s)
	if s.CompanyAddresses == nil {
		s.CompanyAddresses = map[string]string{}
	}
	return s, err
}

// AddressFor devolve o endereço do cabeçalho para a cidade, ou o padrão.
func (s Settings) AddressFor(cityID *int64) string {
	if cityID != nil {
		if v := strings.TrimSpace(s.CompanyAddresses[strconv.FormatInt(*cityID, 10)]); v != "" {
			return v
		}
	}
	return s.CompanyAddress
}

func (a *App) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := loadSettings(r.Context(), a.DB)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, s)
}

func (a *App) putSettings(w http.ResponseWriter, r *http.Request) {
	var s Settings
	if !web.Decode(w, r, &s) {
		return
	}
	if s.QuoteValidityDays < 1 || s.QuoteValidityDays > 365 || s.LineReservationDays < 1 || s.LineReservationDays > 90 {
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Validade (1–365) e reserva de linha (1–90 dias) inválidas.")
		return
	}
	for _, d := range s.DueDays {
		if d < 1 || d > 28 {
			web.Error(w, http.StatusBadRequest, "dados_invalidos", "Dias de vencimento devem estar entre 1 e 28.")
			return
		}
	}
	if s.DueDays == nil {
		s.DueDays = []int{}
	}
	addresses := map[string]string{}
	for k, v := range s.CompanyAddresses {
		if _, err := strconv.ParseInt(k, 10, 64); err != nil {
			web.Error(w, http.StatusBadRequest, "dados_invalidos", "Cidade inválida no endereço da proposta.")
			return
		}
		if v = strings.TrimSpace(v); v != "" {
			addresses[k] = v
		}
	}
	s.CompanyAddresses = addresses
	raw, _ := json.Marshal(s)
	if _, err := a.DB.Exec(r.Context(), `insert into settings (key, value) values ('comercial', $1)
		on conflict (key) do update set value = excluded.value, updated_at = now()`, raw); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, s)
}

// ---------- campos do cliente (PF/PJ) ----------

type CustomerField struct {
	ID           int64    `json:"id"`
	CustomerType string   `json:"customer_type"`
	FieldKey     string   `json:"field_key"`
	Label        string   `json:"label"`
	FieldType    string   `json:"field_type"`
	Options      []string `json:"options"`
	Required     bool     `json:"required"`
	Position     int      `json:"position"`
	Active       bool     `json:"active"`
}

func loadCustomerFields(ctx context.Context, q db.Querier, customerType string, onlyActive bool) ([]CustomerField, error) {
	rows, err := q.Query(ctx, `select id, customer_type, field_key, label, field_type, options, required, position, active
		from customer_fields where ($1 = '' or customer_type = $1) and (not $2 or active)
		order by customer_type, position, id`, customerType, onlyActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []CustomerField{}
	for rows.Next() {
		var f CustomerField
		var opts []byte
		if err := rows.Scan(&f.ID, &f.CustomerType, &f.FieldKey, &f.Label, &f.FieldType, &opts, &f.Required, &f.Position, &f.Active); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(opts, &f.Options)
		if f.Options == nil {
			f.Options = []string{}
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

func (a *App) listCustomerFields(w http.ResponseWriter, r *http.Request) {
	onlyActive := !(a.user(r).IsAdmin() && r.URL.Query().Get("all") == "1")
	list, err := loadCustomerFields(r.Context(), a.DB, r.URL.Query().Get("customer_type"), onlyActive)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list)
}

var fieldKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

var fieldTypes = []string{"text", "textarea", "number", "email", "phone", "cpf", "cnpj", "cep", "date", "select"}

func (a *App) saveCustomerField(w http.ResponseWriter, r *http.Request) {
	var f CustomerField
	if !web.Decode(w, r, &f) {
		return
	}
	f.Label = strings.TrimSpace(f.Label)
	f.FieldKey = strings.TrimSpace(f.FieldKey)
	switch {
	case f.CustomerType != "pf" && f.CustomerType != "pj":
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Tipo de cliente deve ser PF ou PJ.")
		return
	case f.Label == "":
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Informe o rótulo do campo.")
		return
	case !fieldKeyRe.MatchString(f.FieldKey):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Chave deve ter letras minúsculas, números e _ (ex.: nome_mae).")
		return
	case !contains(fieldTypes, f.FieldType):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Tipo de campo inválido.")
		return
	}
	if f.Options == nil {
		f.Options = []string{}
	}
	opts, _ := json.Marshal(f.Options)
	var err error
	if id := web.PathID(r); id > 0 {
		err = a.DB.QueryRow(r.Context(), `update customer_fields set customer_type=$2, field_key=$3, label=$4, field_type=$5, options=$6,
			required=$7, position=$8, active=$9 where id=$1 returning id`,
			id, f.CustomerType, f.FieldKey, f.Label, f.FieldType, opts, f.Required, f.Position, f.Active).Scan(&f.ID)
	} else {
		err = a.DB.QueryRow(r.Context(), `insert into customer_fields (customer_type, field_key, label, field_type, options, required, position, active)
			values ($1,$2,$3,$4,$5,$6,$7,$8) returning id`,
			f.CustomerType, f.FieldKey, f.Label, f.FieldType, opts, f.Required, f.Position, f.Active).Scan(&f.ID)
	}
	if err != nil {
		if strings.Contains(err.Error(), "customer_fields_customer_type_field_key_key") {
			web.Error(w, http.StatusConflict, "chave_em_uso", "Já existe um campo com esta chave para este tipo de cliente.")
			return
		}
		if web.IsNoRows(err) {
			web.Error(w, http.StatusNotFound, "nao_encontrado", "Campo não encontrado.")
			return
		}
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, f)
}

func (a *App) deleteCustomerField(w http.ResponseWriter, r *http.Request) {
	if _, err := a.DB.Exec(r.Context(), `delete from customer_fields where id=$1`, web.PathID(r)); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- tipos de venda e produtos ----------

type Prices struct {
	PFMonthly int64 `json:"pf_monthly"`
	PJMonthly int64 `json:"pj_monthly"`
	PFOnce    int64 `json:"pf_once"`
	PJOnce    int64 `json:"pj_once"`
}

func (p Prices) valid() bool {
	return p.PFMonthly >= 0 && p.PJMonthly >= 0 && p.PFOnce >= 0 && p.PJOnce >= 0
}

type ProductOption struct {
	ID       int64        `json:"id"`
	Name     string       `json:"name"`
	Prices   Prices       `json:"prices"`
	Costs    pricing.Cost `json:"costs"`
	MKCode   string       `json:"mk_code"`
	Position int          `json:"position"`
	Active   bool         `json:"active"`
}

type Product struct {
	ID           int64           `json:"id"`
	SaleTypeID   int64           `json:"sale_type_id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Kind         string          `json:"kind"`
	CustomerType string          `json:"customer_type"`
	Required     bool            `json:"required"`
	MinQty       int             `json:"min_qty"`
	MaxQty       int             `json:"max_qty"`
	IncludedQty  int             `json:"included_qty"`
	Prices       Prices          `json:"prices"`
	Costs        pricing.Cost    `json:"costs"`
	MKCode       string          `json:"mk_code"`
	Position     int             `json:"position"`
	Active       bool            `json:"active"`
	Options      []ProductOption `json:"options"`
}

type SaleType struct {
	ID                   int64     `json:"id"`
	Name                 string    `json:"name"`
	Description          string    `json:"description"`
	Active               bool      `json:"active"`
	FidelityMonths       *int      `json:"fidelity_months"`
	FidelityPenaltyCents *int64    `json:"fidelity_penalty_cents"`
	FidelityNotes        string    `json:"fidelity_notes"`
	MKCode               string    `json:"mk_code"`
	Position             int       `json:"position"`
	Products             []Product `json:"products"`
}

// loadSaleTypes carrega tipos de venda com produtos e opções. id=0 traz todos.
func loadSaleTypes(ctx context.Context, q db.Querier, id int64, onlyActive bool) ([]SaleType, error) {
	rows, err := q.Query(ctx, `select id, name, description, active, fidelity_months, fidelity_penalty_cents, fidelity_notes, mk_code, position
		from sale_types where ($1 = 0 or id = $1) and (not $2 or active) order by position, name`, id, onlyActive)
	if err != nil {
		return nil, err
	}
	types := []SaleType{}
	index := map[int64]int{}
	for rows.Next() {
		var st SaleType
		if err := rows.Scan(&st.ID, &st.Name, &st.Description, &st.Active, &st.FidelityMonths, &st.FidelityPenaltyCents,
			&st.FidelityNotes, &st.MKCode, &st.Position); err != nil {
			rows.Close()
			return nil, err
		}
		st.Products = []Product{}
		index[st.ID] = len(types)
		types = append(types, st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	prows, err := q.Query(ctx, `select id, sale_type_id, name, description, kind, customer_type, required, min_qty, max_qty, included_qty,
		price_pf_monthly_cents, price_pj_monthly_cents, price_pf_once_cents, price_pj_once_cents, cost_monthly_cents, cost_once_cents,
		mk_code, position, active
		from products where ($1 = 0 or sale_type_id = $1) and (not $2 or active) order by position, id`, id, onlyActive)
	if err != nil {
		return nil, err
	}
	productIndex := map[int64][2]int{}
	for prows.Next() {
		var p Product
		if err := prows.Scan(&p.ID, &p.SaleTypeID, &p.Name, &p.Description, &p.Kind, &p.CustomerType, &p.Required, &p.MinQty, &p.MaxQty,
			&p.IncludedQty, &p.Prices.PFMonthly, &p.Prices.PJMonthly, &p.Prices.PFOnce, &p.Prices.PJOnce, &p.Costs.Monthly, &p.Costs.Once, &p.MKCode, &p.Position, &p.Active); err != nil {
			prows.Close()
			return nil, err
		}
		p.Options = []ProductOption{}
		ti, ok := index[p.SaleTypeID]
		if !ok {
			continue
		}
		productIndex[p.ID] = [2]int{ti, len(types[ti].Products)}
		types[ti].Products = append(types[ti].Products, p)
	}
	prows.Close()
	if err := prows.Err(); err != nil {
		return nil, err
	}

	orows, err := q.Query(ctx, `select o.id, o.product_id, o.name, o.price_pf_monthly_cents, o.price_pj_monthly_cents, o.price_pf_once_cents,
		o.price_pj_once_cents, o.cost_monthly_cents, o.cost_once_cents, o.mk_code, o.position, o.active
		from product_options o join products p on p.id = o.product_id
		where ($1 = 0 or p.sale_type_id = $1) and (not $2 or o.active) order by o.position, o.id`, id, onlyActive)
	if err != nil {
		return nil, err
	}
	defer orows.Close()
	for orows.Next() {
		var o ProductOption
		var productID int64
		if err := orows.Scan(&o.ID, &productID, &o.Name, &o.Prices.PFMonthly, &o.Prices.PJMonthly, &o.Prices.PFOnce, &o.Prices.PJOnce,
			&o.Costs.Monthly, &o.Costs.Once, &o.MKCode, &o.Position, &o.Active); err != nil {
			return nil, err
		}
		if pos, ok := productIndex[productID]; ok {
			p := &types[pos[0]].Products[pos[1]]
			p.Options = append(p.Options, o)
		}
	}
	return types, orows.Err()
}

func validCost(c pricing.Cost) bool { return c.Monthly >= 0 && c.Once >= 0 }

// hideCosts zera os custos do catálogo para quem não é gerente nem admin.
func hideCosts(types []SaleType) {
	for i := range types {
		for j := range types[i].Products {
			p := &types[i].Products[j]
			p.Costs = pricing.Cost{}
			for k := range p.Options {
				p.Options[k].Costs = pricing.Cost{}
			}
		}
	}
}

// visibleCalc tira os custos do cálculo para quem não é gerente nem admin.
func visibleCalc(u User, res pricing.Result) pricing.Result {
	if u.IsManager() {
		return res
	}
	return res.WithoutCost()
}

func (a *App) listSaleTypes(w http.ResponseWriter, r *http.Request) {
	u := a.user(r)
	onlyActive := !(u.IsAdmin() && r.URL.Query().Get("all") == "1")
	list, err := loadSaleTypes(r.Context(), a.DB, 0, onlyActive)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if !u.IsManager() {
		hideCosts(list)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) getSaleType(w http.ResponseWriter, r *http.Request) {
	u := a.user(r)
	list, err := loadSaleTypes(r.Context(), a.DB, web.PathID(r), !u.IsAdmin())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if len(list) == 0 {
		web.Error(w, http.StatusNotFound, "nao_encontrado", "Tipo de venda não encontrado.")
		return
	}
	if !u.IsManager() {
		hideCosts(list)
	}
	web.JSON(w, http.StatusOK, list[0])
}

func (a *App) saveSaleType(w http.ResponseWriter, r *http.Request) {
	var st SaleType
	if !web.Decode(w, r, &st) {
		return
	}
	st.Name = strings.TrimSpace(st.Name)
	if st.Name == "" {
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Informe o nome do tipo de venda.")
		return
	}
	if st.FidelityMonths != nil && *st.FidelityMonths <= 0 {
		st.FidelityMonths = nil
	}
	if st.FidelityPenaltyCents != nil && *st.FidelityPenaltyCents < 0 {
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Multa de fidelidade inválida.")
		return
	}
	var err error
	if id := web.PathID(r); id > 0 {
		err = a.DB.QueryRow(r.Context(), `update sale_types set name=$2, description=$3, active=$4, fidelity_months=$5, fidelity_penalty_cents=$6,
			fidelity_notes=$7, mk_code=$8, position=$9 where id=$1 returning id`,
			id, st.Name, st.Description, st.Active, st.FidelityMonths, st.FidelityPenaltyCents, st.FidelityNotes, st.MKCode, st.Position).Scan(&st.ID)
	} else {
		err = a.DB.QueryRow(r.Context(), `insert into sale_types (name, description, active, fidelity_months, fidelity_penalty_cents, fidelity_notes, mk_code, position)
			values ($1,$2,$3,$4,$5,$6,$7,$8) returning id`,
			st.Name, st.Description, st.Active, st.FidelityMonths, st.FidelityPenaltyCents, st.FidelityNotes, st.MKCode, st.Position).Scan(&st.ID)
	}
	if err != nil {
		if web.IsNoRows(err) {
			web.Error(w, http.StatusNotFound, "nao_encontrado", "Tipo de venda não encontrado.")
			return
		}
		web.Internal(w, r, err)
		return
	}
	list, err := loadSaleTypes(r.Context(), a.DB, st.ID, false)
	if err != nil || len(list) == 0 {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list[0])
}

func (a *App) deleteSaleType(w http.ResponseWriter, r *http.Request) {
	id := web.PathID(r)
	var used bool
	if err := a.DB.QueryRow(r.Context(), `select exists(select 1 from quotes where sale_type_id=$1)`, id).Scan(&used); err != nil {
		web.Internal(w, r, err)
		return
	}
	if used {
		web.Error(w, http.StatusConflict, "em_uso", "Há orçamentos com este tipo de venda. Desative-o em vez de excluir.")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `delete from sale_types where id=$1`, id); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

var productKinds = []string{pricing.KindLine, pricing.KindQuantity, pricing.KindSingle, pricing.KindMulti, pricing.KindBoolean}

// saveProduct cria (POST /sale-types/{id}/products) ou altera (PUT /products/{id})
// um produto junto com suas opções. Opções sem id são criadas; as que sumiram
// da lista são removidas (orçamentos já salvos guardam cópia dos preços).
func (a *App) saveProduct(w http.ResponseWriter, r *http.Request) {
	var p Product
	if !web.Decode(w, r, &p) {
		return
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.CustomerType == "" {
		p.CustomerType = "ambos"
	}
	switch {
	case p.Name == "":
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Informe o nome do produto.")
		return
	case !contains(productKinds, p.Kind):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Tipo de produto inválido.")
		return
	case !contains([]string{"ambos", "pf", "pj"}, p.CustomerType):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Público inválido.")
		return
	case p.MinQty < 0 || p.MaxQty < 0 || p.IncludedQty < 0 || (p.MaxQty > 0 && p.MinQty > p.MaxQty):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Quantidades mínima/máxima inválidas.")
		return
	case !p.Prices.valid() || !validCost(p.Costs):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Preços e custos não podem ser negativos.")
		return
	}
	needsOptions := p.Kind == pricing.KindSingle || p.Kind == pricing.KindMulti
	if needsOptions && len(p.Options) == 0 {
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Cadastre ao menos uma opção.")
		return
	}
	for i := range p.Options {
		p.Options[i].Name = strings.TrimSpace(p.Options[i].Name)
		if p.Options[i].Name == "" || !p.Options[i].Prices.valid() || !validCost(p.Options[i].Costs) {
			web.Error(w, http.StatusBadRequest, "dados_invalidos", "Toda opção precisa de nome, e preços e custos não podem ser negativos.")
			return
		}
	}

	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	if id := web.PathID(r); r.Method == http.MethodPut {
		err = tx.QueryRow(ctx, `update products set name=$2, description=$3, kind=$4, customer_type=$5, required=$6, min_qty=$7, max_qty=$8,
			included_qty=$9, price_pf_monthly_cents=$10, price_pj_monthly_cents=$11, price_pf_once_cents=$12, price_pj_once_cents=$13,
			mk_code=$14, position=$15, active=$16, cost_monthly_cents=$17, cost_once_cents=$18 where id=$1 returning id, sale_type_id`,
			id, p.Name, p.Description, p.Kind, p.CustomerType, p.Required, p.MinQty, p.MaxQty, p.IncludedQty,
			p.Prices.PFMonthly, p.Prices.PJMonthly, p.Prices.PFOnce, p.Prices.PJOnce, p.MKCode, p.Position, p.Active,
			p.Costs.Monthly, p.Costs.Once).Scan(&p.ID, &p.SaleTypeID)
	} else {
		p.SaleTypeID = id
		err = tx.QueryRow(ctx, `insert into products (sale_type_id, name, description, kind, customer_type, required, min_qty, max_qty, included_qty,
			price_pf_monthly_cents, price_pj_monthly_cents, price_pf_once_cents, price_pj_once_cents, mk_code, position, active,
			cost_monthly_cents, cost_once_cents)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18) returning id`,
			p.SaleTypeID, p.Name, p.Description, p.Kind, p.CustomerType, p.Required, p.MinQty, p.MaxQty, p.IncludedQty,
			p.Prices.PFMonthly, p.Prices.PJMonthly, p.Prices.PFOnce, p.Prices.PJOnce, p.MKCode, p.Position, p.Active,
			p.Costs.Monthly, p.Costs.Once).Scan(&p.ID)
	}
	if err != nil {
		if web.IsNoRows(err) {
			web.Error(w, http.StatusNotFound, "nao_encontrado", "Produto não encontrado.")
			return
		}
		if strings.Contains(err.Error(), "foreign key") {
			web.Error(w, http.StatusNotFound, "nao_encontrado", "Tipo de venda não encontrado.")
			return
		}
		web.Internal(w, r, err)
		return
	}

	keep := []int64{}
	if needsOptions {
		for i, o := range p.Options {
			if o.ID > 0 {
				tag, err := tx.Exec(ctx, `update product_options set name=$3, price_pf_monthly_cents=$4, price_pj_monthly_cents=$5,
					price_pf_once_cents=$6, price_pj_once_cents=$7, mk_code=$8, position=$9, active=$10, cost_monthly_cents=$11, cost_once_cents=$12
					where id=$1 and product_id=$2`,
					o.ID, p.ID, o.Name, o.Prices.PFMonthly, o.Prices.PJMonthly, o.Prices.PFOnce, o.Prices.PJOnce, o.MKCode, i*10, o.Active,
					o.Costs.Monthly, o.Costs.Once)
				if err != nil {
					web.Internal(w, r, err)
					return
				}
				if tag.RowsAffected() == 1 {
					keep = append(keep, o.ID)
					continue
				}
			}
			var newID int64
			if err := tx.QueryRow(ctx, `insert into product_options (product_id, name, price_pf_monthly_cents, price_pj_monthly_cents,
				price_pf_once_cents, price_pj_once_cents, mk_code, position, active, cost_monthly_cents, cost_once_cents)
				values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) returning id`,
				p.ID, o.Name, o.Prices.PFMonthly, o.Prices.PJMonthly, o.Prices.PFOnce, o.Prices.PJOnce, o.MKCode, i*10, o.Active,
				o.Costs.Monthly, o.Costs.Once).Scan(&newID); err != nil {
				web.Internal(w, r, err)
				return
			}
			keep = append(keep, newID)
		}
	}
	if _, err := tx.Exec(ctx, `delete from product_options where product_id=$1 and not (id = any($2))`, p.ID, keep); err != nil {
		web.Internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		web.Internal(w, r, err)
		return
	}
	list, err := loadSaleTypes(ctx, a.DB, p.SaleTypeID, false)
	if err != nil || len(list) == 0 {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list[0])
}

func (a *App) deleteProduct(w http.ResponseWriter, r *http.Request) {
	if _, err := a.DB.Exec(r.Context(), `delete from products where id=$1`, web.PathID(r)); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- impostos e encargos ----------

type Charge struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Base         string `json:"base"`
	Value        int64  `json:"value"`
	CustomerType string `json:"customer_type"`
	SaleTypeID   *int64 `json:"sale_type_id"`
	Position     int    `json:"position"`
	Active       bool   `json:"active"`
}

func loadCharges(ctx context.Context, q db.Querier, saleTypeID int64, onlyActive bool) ([]Charge, error) {
	rows, err := q.Query(ctx, `select id, name, kind, base, value, customer_type, sale_type_id, position, active from charges
		where ($1 = 0 or sale_type_id is null or sale_type_id = $1) and (not $2 or active) order by position, id`, saleTypeID, onlyActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Charge{}
	for rows.Next() {
		var c Charge
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Base, &c.Value, &c.CustomerType, &c.SaleTypeID, &c.Position, &c.Active); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (a *App) listCharges(w http.ResponseWriter, r *http.Request) {
	list, err := loadCharges(r.Context(), a.DB, 0, !a.user(r).IsAdmin())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) saveCharge(w http.ResponseWriter, r *http.Request) {
	var c Charge
	if !web.Decode(w, r, &c) {
		return
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.CustomerType == "" {
		c.CustomerType = "ambos"
	}
	if c.SaleTypeID != nil && *c.SaleTypeID <= 0 {
		c.SaleTypeID = nil
	}
	switch {
	case c.Name == "":
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Informe o nome.")
		return
	case c.Kind != "percent" && c.Kind != "fixed":
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Tipo deve ser percentual ou valor fixo.")
		return
	case c.Base != "monthly" && c.Base != "once":
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Incidência deve ser mensal ou única.")
		return
	case c.Value < 0 || (c.Kind == "percent" && c.Value > 10000):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Valor inválido.")
		return
	case !contains([]string{"ambos", "pf", "pj"}, c.CustomerType):
		web.Error(w, http.StatusBadRequest, "dados_invalidos", "Público inválido.")
		return
	}
	var err error
	if id := web.PathID(r); id > 0 {
		err = a.DB.QueryRow(r.Context(), `update charges set name=$2, kind=$3, base=$4, value=$5, customer_type=$6, sale_type_id=$7, position=$8, active=$9
			where id=$1 returning id`, id, c.Name, c.Kind, c.Base, c.Value, c.CustomerType, c.SaleTypeID, c.Position, c.Active).Scan(&c.ID)
	} else {
		err = a.DB.QueryRow(r.Context(), `insert into charges (name, kind, base, value, customer_type, sale_type_id, position, active)
			values ($1,$2,$3,$4,$5,$6,$7,$8) returning id`, c.Name, c.Kind, c.Base, c.Value, c.CustomerType, c.SaleTypeID, c.Position, c.Active).Scan(&c.ID)
	}
	if err != nil {
		if web.IsNoRows(err) {
			web.Error(w, http.StatusNotFound, "nao_encontrado", "Encargo não encontrado.")
			return
		}
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, c)
}

func (a *App) deleteCharge(w http.ResponseWriter, r *http.Request) {
	if _, err := a.DB.Exec(r.Context(), `delete from charges where id=$1`, web.PathID(r)); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- catálogo para cálculo ----------

func toPricingCatalog(st SaleType, charges []Charge) pricing.Catalog {
	cat := pricing.Catalog{SaleType: pricing.SaleType{
		ID: st.ID, Name: st.Name, FidelityMonths: st.FidelityMonths,
		FidelityPenaltyCents: st.FidelityPenaltyCents, FidelityNotes: st.FidelityNotes,
	}}
	for _, p := range st.Products {
		if !p.Active {
			continue
		}
		pp := pricing.Product{
			ID: p.ID, Name: p.Name, Kind: p.Kind, CustomerType: p.CustomerType, Required: p.Required,
			MinQty: p.MinQty, MaxQty: p.MaxQty, IncludedQty: p.IncludedQty, Price: pricing.Price(p.Prices), Cost: p.Costs,
		}
		for _, o := range p.Options {
			if o.Active {
				pp.Options = append(pp.Options, pricing.Option{ID: o.ID, Name: o.Name, Price: pricing.Price(o.Prices), Cost: o.Costs})
			}
		}
		cat.Products = append(cat.Products, pp)
	}
	for _, c := range charges {
		if c.Active {
			cat.Charges = append(cat.Charges, pricing.Charge{ID: c.ID, Name: c.Name, Kind: c.Kind, Base: c.Base, Value: c.Value, CustomerType: c.CustomerType})
		}
	}
	return cat
}
