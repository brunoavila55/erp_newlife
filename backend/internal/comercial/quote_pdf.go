package comercial

import (
	"fmt"
	"net/http"
	"time"

	"newlife-erp/internal/pdf"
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
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	if loc == nil {
		loc = time.UTC
	}
	doc := pdf.Document{
		CompanyName: settings.CompanyName, CompanyDoc: settings.CompanyDoc, CompanyAddress: settings.CompanyAddress,
		CompanyPhone: settings.CompanyPhone, CompanyEmail: settings.CompanyEmail, Footer: settings.PDFFooter,
		Code: d.Code, CreatedAt: d.UpdatedAt.In(loc).Format("02/01/2006"), SellerName: d.SellerName, SaleType: d.SaleTypeName,
		CustomerType: d.CustomerType, Customer: customer, Calc: d.Calc, Notes: d.Notes,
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
