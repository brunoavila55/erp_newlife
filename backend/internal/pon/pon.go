// Package pon é o módulo Portas PON / CTOs: ocupação das portas da OLT e
// viabilidade por CTO. Os operadores consultam e exportam; admins cadastram
// slots e portas ou importam a planilha (CSV). A consulta de CTO também fica
// na tela de acesso, sem login.
package pon

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

const (
	almostFull = 5  // até 5 vagas: quase cheia
	maxCTOs    = 64 // CTOs por porta
	maxCTOLen  = 60
)

type App struct {
	DB    *pgxpool.Pool
	P     *plataforma.Server
	limit plataforma.Limitador
}

func Register(p *plataforma.Server) *App {
	a := &App{DB: p.DB, P: p, limit: plataforma.NovoLimitador(60, time.Minute)}
	read := plataforma.Acesso{Modulo: modulos.PON}
	admin := plataforma.Acesso{Modulo: modulos.PON, Papel: modulos.PapelAdmin}
	p.Rota("GET /api/pon", read, a.list)
	p.Rota("POST /api/pon/olts", admin, a.saveOLT)
	p.Rota("PUT /api/pon/olts/{id}", admin, a.saveOLT)
	p.Rota("DELETE /api/pon/olts/{id}", admin, a.deleteOLT)
	p.Rota("POST /api/pon/olts/{id}/slots", admin, a.saveSlot)
	p.Rota("DELETE /api/pon/slots/{id}", admin, a.deleteSlot)
	p.Rota("POST /api/pon/slots/{id}/gerar", admin, a.generatePorts)
	p.Rota("POST /api/pon/slots/{id}/portas", admin, a.savePort)
	p.Rota("PUT /api/pon/portas/{id}", admin, a.savePort)
	p.Rota("DELETE /api/pon/portas/{id}", admin, a.deletePort)
	p.Rota("POST /api/pon/olts/{id}/importar", admin, a.importCSV)
	p.Publica("GET /api/publico/cto", a.publicCTO)
	return a
}

func status(free int) string {
	switch {
	case free <= 0:
		return "lotada"
	case free <= almostFull:
		return "quase_cheia"
	}
	return "livre"
}

type Port struct {
	ID       int64    `json:"id"`
	Port     int      `json:"port"`
	Board    string   `json:"board"` // "slot-porta"
	Capacity int      `json:"capacity"`
	Clients  int      `json:"clients"`
	Free     int      `json:"free"`
	Usage    float64  `json:"usage"`
	Status   string   `json:"status"`
	CTOs     []string `json:"ctos"`
	Notes    string   `json:"notes"`
	Updated  string   `json:"updated_at"`
}

type Slot struct {
	ID     int64  `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	Ports  []Port `json:"ports"`
}

type OLT struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	CityID *int64 `json:"city_id"`
	City   string `json:"city"`
	Slots  []Slot `json:"slots"`
}

func (a *App) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select o.id, o.name, o.city_id, coalesce(c.name,''), s.id, s.number, s.name,
		p.id, p.port, p.capacity, p.clients, p.ctos, p.notes, to_char(p.updated_at, 'YYYY-MM-DD"T"HH24:MI:SSOF')
		from pon_olts o left join cities c on c.id=o.city_id
		left join pon_slots s on s.olt_id=o.id left join pon_ports p on p.slot_id=s.id
		order by o.name, s.number, p.port`)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	olts := []OLT{}
	for rows.Next() {
		var oid int64
		var oname, city string
		var cityID *int64
		var sid, pid *int64
		var snum, pnum, cap, cli *int
		var sname, notes, updated *string
		var ctos []string
		if err := rows.Scan(&oid, &oname, &cityID, &city, &sid, &snum, &sname, &pid, &pnum, &cap, &cli, &ctos, &notes, &updated); err != nil {
			web.Internal(w, r, err)
			return
		}
		if len(olts) == 0 || olts[len(olts)-1].ID != oid {
			olts = append(olts, OLT{ID: oid, Name: oname, CityID: cityID, City: city, Slots: []Slot{}})
		}
		o := &olts[len(olts)-1]
		if sid == nil {
			continue
		}
		if len(o.Slots) == 0 || o.Slots[len(o.Slots)-1].ID != *sid {
			o.Slots = append(o.Slots, Slot{ID: *sid, Number: *snum, Name: *sname, Ports: []Port{}})
		}
		s := &o.Slots[len(o.Slots)-1]
		if pid == nil {
			continue
		}
		free := max(*cap-*cli, 0)
		if ctos == nil {
			ctos = []string{}
		}
		s.Ports = append(s.Ports, Port{ID: *pid, Port: *pnum, Board: fmt.Sprintf("%d-%d", *snum, *pnum), Capacity: *cap, Clients: *cli,
			Free: free, Usage: float64(*cli) / float64(*cap), Status: status(free), CTOs: ctos, Notes: *notes, Updated: *updated})
	}
	web.JSON(w, http.StatusOK, olts)
}

func (a *App) saveOLT(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		CityID *int64 `json:"city_id"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	in.Name = web.Trim(in.Name, 80)
	if in.Name == "" {
		web.BadRequest(w, "Informe o nome da OLT.")
		return
	}
	id := web.PathID(r)
	var err error
	if id == 0 {
		err = a.DB.QueryRow(r.Context(), `insert into pon_olts (name, city_id) values ($1,$2) returning id`, in.Name, in.CityID).Scan(&id)
	} else {
		_, err = a.DB.Exec(r.Context(), `update pon_olts set name=$2, city_id=$3 where id=$1`, id, in.Name, in.CityID)
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Já existe uma OLT com esse nome.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (a *App) deleteOLT(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from pon_olts where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) saveSlot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number int    `json:"number"`
		Name   string `json:"name"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if in.Number < 1 || in.Number > 64 {
		web.BadRequest(w, "O número do slot vai de 1 a 64.")
		return
	}
	if in.Name == "" {
		in.Name = fmt.Sprintf("Slot %02d", in.Number)
	}
	var id int64
	err := a.DB.QueryRow(r.Context(), `insert into pon_slots (olt_id, number, name) values ($1,$2,$3) returning id`, web.PathID(r), in.Number, web.Trim(in.Name, 100)).Scan(&id)
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Esse slot já existe na OLT.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (a *App) deleteSlot(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from pon_slots where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// generatePorts cria as portas de um intervalo que ainda não existem.
func (a *App) generatePorts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From     int `json:"from"`
		To       int `json:"to"`
		Capacity int `json:"capacity"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	if in.Capacity == 0 {
		in.Capacity = 128
	}
	if in.From < 1 || in.To > 64 || in.To < in.From || in.Capacity < 1 {
		web.BadRequest(w, "Intervalo de portas (1 a 64) ou capacidade inválidos.")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `insert into pon_ports (slot_id, port, capacity) select $1, g, $4 from generate_series($2::int, $3::int) g
		on conflict (slot_id, port) do nothing`, web.PathID(r), in.From, in.To, in.Capacity)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]int64{"created": tag.RowsAffected()})
}

func normCTOs(list []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, c := range list {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" || seen[c] {
			continue
		}
		if len([]rune(c)) > maxCTOLen {
			return nil, fmt.Errorf("CTO com mais de %d caracteres: %s", maxCTOLen, c)
		}
		seen[c] = true
		out = append(out, c)
	}
	if len(out) > maxCTOs {
		return nil, fmt.Errorf("No máximo %d CTOs por porta.", maxCTOs)
	}
	return out, nil
}

func (a *App) savePort(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Port     int      `json:"port"`
		Capacity int      `json:"capacity"`
		Clients  int      `json:"clients"`
		CTOs     []string `json:"ctos"`
		Notes    string   `json:"notes"`
	}
	if !web.Decode(w, r, &in) {
		return
	}
	ctos, err := normCTOs(in.CTOs)
	if err != nil {
		web.BadRequest(w, err.Error())
		return
	}
	if in.Capacity < 1 || in.Clients < 0 || in.Clients > in.Capacity {
		web.BadRequest(w, "Clientes precisa ficar entre 0 e a capacidade.")
		return
	}
	if strings.HasSuffix(r.URL.Path, "/portas") {
		if in.Port < 1 || in.Port > 64 {
			web.BadRequest(w, "A porta vai de 1 a 64.")
			return
		}
		_, err = a.DB.Exec(r.Context(), `insert into pon_ports (slot_id, port, capacity, clients, ctos, notes) values ($1,$2,$3,$4,$5,$6)`,
			web.PathID(r), in.Port, in.Capacity, in.Clients, ctos, web.Trim(in.Notes, 1000))
	} else {
		_, err = a.DB.Exec(r.Context(), `update pon_ports set capacity=$2, clients=$3, ctos=$4, notes=$5, updated_at=now() where id=$1`,
			web.PathID(r), in.Capacity, in.Clients, ctos, web.Trim(in.Notes, 1000))
	}
	if web.IsUniqueViolation(err, "") {
		web.Conflict(w, "Essa porta já existe no slot.")
		return
	}
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) deletePort(w http.ResponseWriter, r *http.Request) {
	a.DB.Exec(r.Context(), `delete from pon_ports where id=$1`, web.PathID(r))
	web.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- planilha ----------

type sheetRow struct {
	Line     int      `json:"line"`
	Slot     int      `json:"slot"`
	Port     int      `json:"port"`
	Clients  int      `json:"clients"`
	Capacity int      `json:"capacity"`
	CTOs     []string `json:"ctos"`
}

type rejected struct {
	Line   int    `json:"line"`
	Board  string `json:"board"`
	Reason string `json:"reason"`
}

// ParseSheet lê o CSV (vírgula ou ponto e vírgula). As colunas são achadas
// pelo cabeçalho: placa_pon, clientes_atuais, capacidade_total e, opcional,
// uma coluna com "cto" no nome. Linhas antes do cabeçalho são ignoradas.
func ParseSheet(r io.Reader) ([]sheetRow, []rejected, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 4<<20))
	if err != nil {
		return nil, nil, err
	}
	text := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	// O separador (vírgula ou ponto e vírgula) é decidido pela linha do cabeçalho.
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(strings.ToLower(l), "placa_pon") {
			if strings.Count(l, ";") > strings.Count(l, ",") {
				reader.Comma = ';'
			}
			break
		}
	}
	colBoard, colClients, colCap, colCTO := -1, -1, -1, -1
	var rows []sheetRow
	var bad []rejected
	seen := map[string]int{}
	for line := 1; ; line++ {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("CSV inválido na linha %d", line)
		}
		cell := func(i int) string {
			if i < 0 || i >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[i])
		}
		if colBoard < 0 {
			for i := range rec {
				switch n := strings.ToLower(cell(i)); {
				case n == "placa_pon":
					colBoard = i
				case n == "clientes_atuais":
					colClients = i
				case n == "capacidade_total":
					colCap = i
				case strings.Contains(n, "cto"):
					colCTO = i
				}
			}
			if colBoard < 0 || colClients < 0 || colCap < 0 {
				colBoard, colClients, colCap, colCTO = -1, -1, -1, -1
			}
			continue
		}
		board := cell(colBoard)
		if board == "" {
			continue
		}
		reject := func(reason string) { bad = append(bad, rejected{line, board, reason}) }
		parts := strings.Split(board, "-")
		if len(parts) != 2 {
			reject("Formato inválido (esperado slot-porta, ex.: 1-1).")
			continue
		}
		slot, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		port, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if e1 != nil || e2 != nil || slot < 1 || slot > 64 || port < 1 || port > 64 {
			reject("Slot e porta devem ser números de 1 a 64.")
			continue
		}
		key := fmt.Sprintf("%d-%d", slot, port)
		if prev, ok := seen[key]; ok {
			reject(fmt.Sprintf("Porta repetida (já aparece na linha %d).", prev))
			continue
		}
		clients, ec := strconv.Atoi(cell(colClients))
		capacity, ek := strconv.Atoi(cell(colCap))
		switch {
		case ec != nil || clients < 0:
			reject("clientes_atuais inválido.")
			continue
		case ek != nil || capacity <= 0:
			reject("capacidade_total inválida.")
			continue
		case clients > capacity:
			reject("clientes_atuais maior que capacidade_total.")
			continue
		}
		ctos, err := normCTOs(strings.Split(cell(colCTO), ","))
		if err != nil {
			reject(err.Error())
			continue
		}
		seen[key] = line
		rows = append(rows, sheetRow{line, slot, port, clients, capacity, ctos})
	}
	if colBoard < 0 {
		return nil, nil, fmt.Errorf("Cabeçalho não encontrado: a planilha precisa das colunas placa_pon, clientes_atuais e capacidade_total.")
	}
	return rows, bad, nil
}

// importCSV atualiza clientes, capacidade e CTOs das portas da planilha
// (cria slots e portas que faltam), tudo ou nada. Observações são mantidas.
// Com ?previa=1, só valida.
func (a *App) importCSV(w http.ResponseWriter, r *http.Request) {
	rows, bad, err := ParseSheet(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		web.BadRequest(w, err.Error())
		return
	}
	olt := web.PathID(r)
	if r.URL.Query().Get("previa") == "1" {
		web.JSON(w, http.StatusOK, map[string]any{"rows": len(rows), "rejected": bad})
		return
	}
	tx, err := a.DB.Begin(r.Context())
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	for _, row := range rows {
		var slotID int64
		if err := tx.QueryRow(r.Context(), `insert into pon_slots (olt_id, number, name) values ($1,$2,$3)
			on conflict (olt_id, number) do update set number=excluded.number returning id`, olt, row.Slot, fmt.Sprintf("Slot %02d", row.Slot)).Scan(&slotID); err != nil {
			if web.IsForeignKeyViolation(err) {
				web.NotFound(w, "OLT não encontrada.")
				return
			}
			web.Internal(w, r, err)
			return
		}
		if _, err := tx.Exec(r.Context(), `insert into pon_ports (slot_id, port, capacity, clients, ctos) values ($1,$2,$3,$4,$5)
			on conflict (slot_id, port) do update set capacity=excluded.capacity, clients=excluded.clients, ctos=excluded.ctos, updated_at=now()`,
			slotID, row.Port, row.Capacity, row.Clients, row.CTOs); err != nil {
			web.Internal(w, r, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		web.Internal(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, map[string]any{"rows": len(rows), "rejected": bad})
}

// publicCTO: tem vaga na PON desta CTO? Sem login, limitado por IP.
func (a *App) publicCTO(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("cto"))
	if n := len([]rune(q)); n < 2 || n > 50 {
		web.BadRequest(w, "Digite de 2 a 50 caracteres do nome da CTO.")
		return
	}
	if !a.limit.Permite(plataforma.ClientIP(r)) {
		web.Error(w, http.StatusTooManyRequests, "muitas_tentativas", "Muitas consultas seguidas. Aguarde um minuto.")
		return
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	rows, err := a.DB.Query(r.Context(), `select cto, o.name, coalesce(c.name,''), s.number, p.port, p.capacity, p.clients
		from pon_ports p join pon_slots s on s.id=p.slot_id join pon_olts o on o.id=s.olt_id left join cities c on c.id=o.city_id
		cross join lateral unnest(p.ctos) cto
		where cto ilike '%' || $1 || '%' escape '\'
		order by lower(cto) = lower($2) desc, cto limit 15`, esc, q)
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	type result struct {
		CTO      string `json:"cto"`
		OLT      string `json:"olt"`
		City     string `json:"city"`
		Slot     int    `json:"slot"`
		Port     int    `json:"port"`
		Capacity int    `json:"capacity"`
		Clients  int    `json:"clients"`
		Free     int    `json:"free"`
		Status   string `json:"status"`
	}
	list := []result{}
	for rows.Next() {
		var x result
		rows.Scan(&x.CTO, &x.OLT, &x.City, &x.Slot, &x.Port, &x.Capacity, &x.Clients)
		x.Free = max(x.Capacity-x.Clients, 0)
		x.Status = status(x.Free)
		list = append(list, x)
	}
	web.JSON(w, http.StatusOK, list)
}
