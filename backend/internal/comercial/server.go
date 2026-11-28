// Package comercial é o módulo de orçamentos de venda: catálogo (tipos de
// venda, produtos, linhas, encargos, campos do cliente), orçamentos, PDF,
// dashboard do gerente e a fila de envio ao MK.
package comercial

import (
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/erp"
	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type App struct {
	DB  *pgxpool.Pool
	P   *plataforma.Server
	ERP erp.Provider
}

// User é a pessoa vista pelo comercial, com a permissão de desconto.
type User struct {
	plataforma.User
	CanDiscount   bool `json:"can_discount"`
	MaxDiscountBP int  `json:"max_discount_bp"`
}

// IsManager: gerente comercial ou admin veem todos os orçamentos e o dashboard completo.
func (u User) IsManager() bool { return u.IsAdmin() || u.Has(modulos.FuncGerenteCom) }

// MaxDiscount é o desconto máximo (pontos-base) que a pessoa pode aplicar.
func (u User) MaxDiscount() int {
	if u.IsManager() {
		return 10000
	}
	if u.CanDiscount {
		return u.MaxDiscountBP
	}
	return 0
}

func (a *App) user(r *http.Request) User {
	u := User{User: plataforma.Usuario(r)}
	a.DB.QueryRow(r.Context(), `select can_discount, max_discount_bp from comercial_sellers where user_id=$1`, u.ID).
		Scan(&u.CanDiscount, &u.MaxDiscountBP)
	return u
}

func Register(p *plataforma.Server, provider erp.Provider) *App {
	a := &App{DB: p.DB, P: p, ERP: provider}
	sell := plataforma.Acesso{Modulo: modulos.Comercial, Funcoes: []string{modulos.FuncVendedor, modulos.FuncGerenteCom}}
	read := sell
	read.Leitura = true
	manager := plataforma.Acesso{Modulo: modulos.Comercial, Funcoes: []string{modulos.FuncGerenteCom}}
	admin := plataforma.Acesso{Modulo: modulos.Comercial, Papel: modulos.PapelAdmin}
	integ := plataforma.Acesso{Modulo: modulos.Integracoes, Papel: modulos.PapelAdmin}

	p.Rota("GET /api/comercial/me", sell, func(w http.ResponseWriter, r *http.Request) { web.JSON(w, http.StatusOK, a.user(r)) })
	p.Rota("GET /api/comercial/vendedores", manager, a.listSellers)
	p.Rota("PUT /api/comercial/vendedores/{id}", manager, a.updateSeller)

	p.Rota("GET /api/comercial/settings", sell, a.getSettings)
	p.Rota("PUT /api/comercial/settings", admin, a.putSettings)

	p.Rota("GET /api/comercial/customer-fields", sell, a.listCustomerFields)
	p.Rota("POST /api/comercial/customer-fields", admin, a.saveCustomerField)
	p.Rota("PUT /api/comercial/customer-fields/{id}", admin, a.saveCustomerField)
	p.Rota("DELETE /api/comercial/customer-fields/{id}", admin, a.deleteCustomerField)

	p.Rota("GET /api/comercial/sale-types", sell, a.listSaleTypes)
	p.Rota("GET /api/comercial/sale-types/{id}", sell, a.getSaleType)
	p.Rota("POST /api/comercial/sale-types", admin, a.saveSaleType)
	p.Rota("PUT /api/comercial/sale-types/{id}", admin, a.saveSaleType)
	p.Rota("DELETE /api/comercial/sale-types/{id}", admin, a.deleteSaleType)
	p.Rota("POST /api/comercial/sale-types/{id}/products", admin, a.saveProduct)
	p.Rota("PUT /api/comercial/products/{id}", admin, a.saveProduct)
	p.Rota("DELETE /api/comercial/products/{id}", admin, a.deleteProduct)

	p.Rota("GET /api/comercial/charges", sell, a.listCharges)
	p.Rota("POST /api/comercial/charges", admin, a.saveCharge)
	p.Rota("PUT /api/comercial/charges/{id}", admin, a.saveCharge)
	p.Rota("DELETE /api/comercial/charges/{id}", admin, a.deleteCharge)

	p.Rota("GET /api/comercial/lines", sell, a.listLines)
	p.Rota("POST /api/comercial/lines", admin, a.createLines)
	p.Rota("PUT /api/comercial/lines/{id}", admin, a.updateLine)
	p.Rota("DELETE /api/comercial/lines/{id}", admin, a.deleteLine)

	p.Rota("POST /api/comercial/quotes/preview", read, a.previewQuote)
	p.Rota("GET /api/comercial/quotes", sell, a.listQuotes)
	p.Rota("POST /api/comercial/quotes", sell, a.createQuote)
	p.Rota("GET /api/comercial/quotes/{id}", sell, a.getQuote)
	p.Rota("PUT /api/comercial/quotes/{id}", sell, a.updateQuote)
	p.Rota("DELETE /api/comercial/quotes/{id}", sell, a.deleteQuote)
	p.Rota("POST /api/comercial/quotes/{id}/status", sell, a.changeQuoteStatus)
	p.Rota("GET /api/comercial/quotes/{id}/pdf", sell, a.quotePDF)

	p.Rota("GET /api/comercial/dashboard", sell, a.dashboard)

	p.Rota("GET /api/integracoes/erp", integ, a.erpStatus)
	p.Rota("POST /api/integracoes/erp/test", integ, a.erpTest)
	p.Rota("POST /api/integracoes/erp/outbox/{id}/retry", integ, a.erpRetry)
	return a
}

// listSellers lista as pessoas com função comercial e a permissão de desconto.
func (a *App) listSellers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select u.id, u.name, u.login, u.functions, coalesce(cs.can_discount, false), coalesce(cs.max_discount_bp, 0)
		from users u left join comercial_sellers cs on cs.user_id = u.id
		where u.deleted_at is null and u.active and u.functions && array['vendedor','gerente_comercial']
		order by u.name`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type seller struct {
		ID            int64    `json:"id"`
		Name          string   `json:"name"`
		Login         string   `json:"login"`
		Functions     []string `json:"functions"`
		CanDiscount   bool     `json:"can_discount"`
		MaxDiscountBP int      `json:"max_discount_bp"`
	}
	list := []seller{}
	for rows.Next() {
		var s seller
		if err := rows.Scan(&s.ID, &s.Name, &s.Login, &s.Functions, &s.CanDiscount, &s.MaxDiscountBP); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, s)
	}
	web.JSON(w, http.StatusOK, list)
}

// updateSeller: o gerente escolhe quais vendedores podem dar desconto e até quanto.
func (a *App) updateSeller(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CanDiscount   bool `json:"can_discount"`
		MaxDiscountBP int  `json:"max_discount_bp"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if in.MaxDiscountBP < 0 || in.MaxDiscountBP > 10000 {
		web.BadRequest(w, "O desconto máximo deve ficar entre 0% e 100%.")
		return
	}
	id := web.PathID(r)
	var isSeller bool
	a.DB.QueryRow(r.Context(), `select 'vendedor' = any(functions) from users where id=$1 and deleted_at is null`, id).Scan(&isSeller)
	if !isSeller {
		web.BadRequest(w, "Só vendedores recebem permissão de desconto.")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `insert into comercial_sellers (user_id, can_discount, max_discount_bp) values ($1,$2,$3)
		on conflict (user_id) do update set can_discount=excluded.can_discount, max_discount_bp=excluded.max_discount_bp`,
		id, in.CanDiscount, in.MaxDiscountBP); err != nil {
		web.Internal(w, r, err)
		return
	}
	plataforma.Auditar(r.Context(), a.DB, plataforma.Usuario(r).ID, "comercial.desconto", "user", web.Itoa(id), in)
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type apiError struct {
	Code    string `json:"codigo"`
	Message string `json:"mensagem"`
}

func contains(list []string, v string) bool { return slices.Contains(list, v) }
