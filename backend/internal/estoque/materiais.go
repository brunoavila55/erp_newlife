package estoque

import (
	"net/http"
	"time"

	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type Material struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Category string `json:"category"`
	MinStock int    `json:"min_stock"`
	Active   bool   `json:"active"`
	Balance  int    `json:"balance"`
}

// listMaterials: materiais com o saldo da cidade em operação.
func (a *App) listMaterials(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `select m.id, m.name, m.unit, m.category, m.min_stock, m.active, coalesce(b.quantity, 0)
		from materials m left join material_balances b on b.material_id=m.id and b.city_id=$1
		order by m.active desc, m.category, m.name`, cityID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []Material{}
	for rows.Next() {
		var m Material
		if err := rows.Scan(&m.ID, &m.Name, &m.Unit, &m.Category, &m.MinStock, &m.Active, &m.Balance); err != nil {
			web.Internal(w, r, err)
			return
		}
		list = append(list, m)
	}
	web.JSON(w, http.StatusOK, list)
}

func (a *App) saveMaterial(w http.ResponseWriter, r *http.Request) {
	var in Material
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(in.Name, 120)
	in.Unit = web.Trim(in.Unit, 20)
	in.Category = web.Trim(in.Category, 60)
	if in.Name == "" {
		web.BadRequest(w, "Informe o nome do material.")
		return
	}
	if in.Unit == "" {
		in.Unit = "un"
	}
	if in.Category == "" {
		in.Category = "Geral"
	}
	if in.MinStock < 0 {
		web.BadRequest(w, "O estoque mínimo não pode ser negativo.")
		return
	}
	id := web.PathID(r)
	var err error
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into materials (name, unit, category, min_stock) values ($1,$2,$3,$4) returning id`,
			in.Name, in.Unit, in.Category, in.MinStock).Scan(&id)
	} else {
		_, err = a.DB.Exec(r.Context(), `update materials set name=$2, unit=$3, category=$4, min_stock=$5, active=$6 where id=$1`,
			id, in.Name, in.Unit, in.Category, in.MinStock, in.Active)
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe um material com esse nome.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

// moveMaterial registra entrada, saída, ajuste (contagem) ou transferência
// para outra cidade. O saldo nunca fica negativo.
func (a *App) moveMaterial(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	var in struct {
		Type         string `json:"type"` // ENTRADA, SAIDA, AJUSTE, TRANSFERENCIA
		Quantity     int    `json:"quantity"`
		TechnicianID *int64 `json:"technician_id"`
		ToCityID     int64  `json:"to_city_id"`
		Reason       string `json:"reason"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Reason = web.Trim(in.Reason, 300)
	materialID := web.PathID(r)
	u := plataforma.Usuario(r)
	switch in.Type {
	case "ENTRADA", "SAIDA", "TRANSFERENCIA":
		if in.Quantity <= 0 {
			web.BadRequest(w, "Informe uma quantidade maior que zero.")
			return
		}
	case "AJUSTE":
		if in.Quantity < 0 {
			web.BadRequest(w, "No ajuste, informe a quantidade contada (zero ou mais).")
			return
		}
		if in.Reason == "" {
			web.BadRequest(w, "Explique o motivo do ajuste.")
			return
		}
	default:
		web.BadRequest(w, "Tipo de movimento inválido.")
		return
	}
	if in.Type == "TRANSFERENCIA" && (in.ToCityID == 0 || in.ToCityID == cityID) {
		web.BadRequest(w, "Escolha a cidade de destino.")
		return
	}
	tx, ok := a.begin(w, r)
	if !ok {
		return
	}
	defer tx.Rollback(r.Context())
	balance := func(city int64) (int, error) {
		if _, err := tx.Exec(r.Context(), `insert into material_balances (material_id, city_id) values ($1,$2) on conflict do nothing`, materialID, city); err != nil {
			return 0, err
		}
		var q int
		err := tx.QueryRow(r.Context(), `select quantity from material_balances where material_id=$1 and city_id=$2 for update`, materialID, city).Scan(&q)
		return q, err
	}
	record := func(city int64, typ string, delta, after int, tech *int64) error {
		if _, err := tx.Exec(r.Context(), `update material_balances set quantity=$3 where material_id=$1 and city_id=$2`, materialID, city, after); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `insert into material_movements (material_id, city_id, type, quantity, balance_after, technician_id, reason, actor_id)
			values ($1,$2,$3,$4,$5,$6,$7,$8)`, materialID, city, typ, delta, after, tech, in.Reason, u.ID)
		return err
	}
	cur, err := balance(cityID)
	if web.IsForeignKeyViolation(err) {
		web.NotFound(w, "Material não encontrado.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	switch in.Type {
	case "ENTRADA":
		err = record(cityID, "ENTRADA", in.Quantity, cur+in.Quantity, nil)
	case "SAIDA":
		if in.Quantity > cur {
			web.Conflict(w, "Saldo insuficiente: há "+web.Itoa(int64(cur))+" na cidade.")
			return
		}
		err = record(cityID, "SAIDA", -in.Quantity, cur-in.Quantity, in.TechnicianID)
	case "AJUSTE":
		err = record(cityID, "AJUSTE", in.Quantity-cur, in.Quantity, nil)
	case "TRANSFERENCIA":
		if in.Quantity > cur {
			web.Conflict(w, "Saldo insuficiente: há "+web.Itoa(int64(cur))+" na cidade.")
			return
		}
		if err = record(cityID, "TRANSFERENCIA_SAIDA", -in.Quantity, cur-in.Quantity, nil); err == nil {
			var dest int
			if dest, err = balance(in.ToCityID); err == nil {
				err = record(in.ToCityID, "TRANSFERENCIA_ENTRADA", in.Quantity, dest+in.Quantity, nil)
			}
		}
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	if commit(w, r, tx) {
		web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func (a *App) materialHistory(w http.ResponseWriter, r *http.Request) {
	cityID, ok := a.city(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `select mm.id, mm.type, mm.quantity, mm.balance_after, coalesce(t.name,''), mm.reason, u.name, mm.created_at
		from material_movements mm join users u on u.id=mm.actor_id left join users t on t.id=mm.technician_id
		where mm.material_id=$1 and mm.city_id=$2 order by mm.id desc limit 200`, web.PathID(r), cityID)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type mov struct {
		ID         int64     `json:"id"`
		Type       string    `json:"type"`
		Quantity   int       `json:"quantity"`
		Balance    int       `json:"balance"`
		Technician string    `json:"technician"`
		Reason     string    `json:"reason"`
		Actor      string    `json:"actor"`
		CreatedAt  time.Time `json:"created_at"`
	}
	list := []mov{}
	for rows.Next() {
		var m mov
		rows.Scan(&m.ID, &m.Type, &m.Quantity, &m.Balance, &m.Technician, &m.Reason, &m.Actor, &m.CreatedAt)
		list = append(list, m)
	}
	web.JSON(w, http.StatusOK, list)
}
