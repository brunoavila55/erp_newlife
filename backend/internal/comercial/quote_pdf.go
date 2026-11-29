package comercial

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"newlife-erp/internal/db"
	"newlife-erp/internal/pdf"
	"newlife-erp/internal/pricing"
	"newlife-erp/internal/web"
)

func (a *App) quotePDF(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := loadSettings(ctx, a.DB)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if !settings.PDFEnabled {
		web.Error(w, http.StatusForbidden, "pdf_desabilitado", "A geração de PDF está desativada nas configurações.")
		return
	}
	d, err := a.loadQuoteDetail(ctx, web.PathID(r))
	u := a.user(r)
	if err != nil || (!u.IsManager() && d.SellerID != u.ID) {
		web.Error(w, http.StatusNotFound, "nao_encontrado", "Orçamento não encontrado.")
		return
	}
	fields, err := loadCustomerFields(ctx, a.DB, d.CustomerType, false)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	customer := []pdf.Field{}
	for _, f := range fields {
		if v := d.CustomerData[f.FieldKey]; v != "" {
			if f.FieldType == "date" && len(v) == 10 {
				v = v[8:10] + "/" + v[5:7] + "/" + v[0:4]
			}
			customer = append(customer, pdf.Field{Label: f.Label, Value: v})
		}
	}
	var cityID *int64
	if err := a.DB.QueryRow(ctx, `select city_id from quotes where id=$1`, d.ID).Scan(&cityID); err != nil {
		web.Internal(w, r, err)
		return
	}
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	if loc == nil {
		loc = time.UTC
	}
	doc := pdf.Document{
		CompanyName: settings.CompanyName, CompanyDoc: settings.CompanyDoc, CompanyAddress: settings.AddressFor(cityID),
		CompanyPhone: settings.CompanyPhone, CompanyEmail: settings.CompanyEmail, Footer: settings.PDFFooter,
		Code: d.Code, CreatedAt: d.UpdatedAt.In(loc).Format("02/01/2006"), SellerName: d.SellerName, SaleType: d.SaleTypeName,
		CustomerType: d.CustomerType, Customer: customer, Calc: d.Calc, Notes: d.Notes,
	}
	doc.Descriptions, err = productDescriptions(ctx, a.DB, d.Calc.Items)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if d.ValidUntil != nil {
		doc.ValidUntil = *d.ValidUntil
	}
	if d.DueDay != nil {
		doc.DueDay = *d.DueDay
	}
	if d.ActivationDate != nil {
		doc.Activation = *d.ActivationDate
	}
	out, err := pdf.Render(doc)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, d.Code))
	w.Write(out)
}

// productDescriptions busca a descrição cadastrada dos produtos do orçamento,
// que o PDF mostra abaixo do nome de cada item.
func productDescriptions(ctx context.Context, q db.Querier, items []pricing.Item) (map[int64]string, error) {
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ProductID)
	}
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `select id, description from products where id = any($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var desc string
		if err := rows.Scan(&id, &desc); err != nil {
			return nil, err
		}
		out[id] = desc
	}
	return out, rows.Err()
}
