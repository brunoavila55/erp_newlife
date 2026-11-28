package estoque

import (
	"context"
	"strings"

	"newlife-erp/internal/db"
)

// Identifiers reúne os códigos de um item, já normalizados.
type Identifiers struct {
	Serial  string   `json:"serial"`
	MACs    []string `json:"macs"`
	Barcode string   `json:"barcode"`
	ICCID   string   `json:"iccid"`
}

func (ids Identifiers) firstMAC() string {
	if len(ids.MACs) > 0 {
		return ids.MACs[0]
	}
	return ""
}

func (ids Identifiers) empty() bool {
	return ids.Serial == "" && len(ids.MACs) == 0 && ids.Barcode == "" && ids.ICCID == ""
}

// NormalizeSerial preserva zeros e separadores internos e converte para maiúsculas.
func NormalizeSerial(v string) string { return strings.ToUpper(strings.TrimSpace(v)) }

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// NormalizeMAC aceita AABBCCDDEEFF, AA:BB:CC:DD:EE:FF, AA-BB-CC-DD-EE-FF e
// AABB.CCDD.EEFF. Devolve "" quando o valor não é um MAC.
func NormalizeMAC(v string) string {
	v = strings.TrimSpace(v)
	var out string
	switch len(v) {
	case 12:
		out = v
	case 17:
		sep := v[2]
		if sep != ':' && sep != '-' {
			return ""
		}
		for i := 2; i < 17; i += 3 {
			if v[i] != sep {
				return ""
			}
		}
		out = strings.ReplaceAll(v, string(sep), "")
	case 14:
		if v[4] != '.' || v[9] != '.' {
			return ""
		}
		out = strings.ReplaceAll(v, ".", "")
	default:
		return ""
	}
	if len(out) != 12 || !isHex(out) {
		return ""
	}
	return strings.ToUpper(out)
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func luhnValid(s string) bool {
	sum := 0
	double := false
	for i := len(s) - 1; i >= 0; i-- {
		d := int(s[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// NormalizeICCID devolve o ICCID só com dígitos e uma mensagem quando inválido.
// Aceita 19 dígitos (leitores que omitem o verificador) ou 20 com Luhn.
func NormalizeICCID(v string) (string, string) {
	v = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, strings.TrimSpace(v))
	switch {
	case !allDigits(v):
		return "", "O ICCID deve ter só números."
	case len(v) != 19 && len(v) != 20:
		return "", "O ICCID deve ter 19 ou 20 dígitos."
	case !strings.HasPrefix(v, "89"):
		return "", "O ICCID deve começar com 89."
	case len(v) == 20 && !luhnValid(v):
		return "", "Dígito verificador do ICCID não confere. Bipe de novo."
	}
	return v, ""
}

// LooksLikeICCID diz se um código bipado parece um ICCID.
func LooksLikeICCID(v string) bool {
	v = strings.TrimSpace(v)
	return allDigits(v) && (len(v) == 19 || len(v) == 20) && strings.HasPrefix(v, "89")
}

// lookupItems encontra os itens que têm o código como serial, MAC, código
// de barras ou ICCID. Mais de um resultado é ambiguidade.
func lookupItems(ctx context.Context, q db.Querier, code string) ([]int64, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil
	}
	mac := NormalizeMAC(code)
	iccid := ""
	if LooksLikeICCID(code) {
		iccid = code
	}
	rows, err := q.Query(ctx, `select distinct item_id from stock_identifiers
		where (kind = 'SERIAL' and value = $1)
		   or (kind = 'BARCODE' and value = $2)
		   or ($3 <> '' and kind = 'MAC' and value = $3)
		   or ($4 <> '' and kind = 'ICCID' and (value = $4 or left(value, 19) = left($4, 19)))
		order by 1 limit 5`, NormalizeSerial(code), code, mac, iccid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// lookupAll devolve todos os itens que algum dos identificadores já aponta.
func lookupAll(ctx context.Context, q db.Querier, ids Identifiers) ([]int64, error) {
	seen := map[int64]bool{}
	var out []int64
	check := func(kind, value string) error {
		if value == "" {
			return nil
		}
		rows, err := q.Query(ctx, `select distinct item_id from stock_identifiers where kind=$1 and value=$2`, kind, value)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return rows.Err()
	}
	if err := check("SERIAL", ids.Serial); err != nil {
		return nil, err
	}
	for _, m := range ids.MACs {
		if err := check("MAC", m); err != nil {
			return nil, err
		}
	}
	if err := check("BARCODE", ids.Barcode); err != nil {
		return nil, err
	}
	if err := check("ICCID", ids.ICCID); err != nil {
		return nil, err
	}
	return out, nil
}

func addIdentifiers(ctx context.Context, q db.Querier, itemID int64, ids Identifiers, actor int64) error {
	add := func(kind, value string) error {
		if value == "" {
			return nil
		}
		_, err := q.Exec(ctx, `insert into stock_identifiers (item_id, kind, value, raw_value, created_by) values ($1,$2,$3,$3,$4)
			on conflict do nothing`, itemID, kind, value, actor)
		return err
	}
	if err := add("SERIAL", ids.Serial); err != nil {
		return err
	}
	for _, m := range ids.MACs {
		if err := add("MAC", m); err != nil {
			return err
		}
	}
	if err := add("BARCODE", ids.Barcode); err != nil {
		return err
	}
	if err := add("ICCID", ids.ICCID); err != nil {
		return err
	}
	// Mantém as colunas de busca rápida preenchidas quando ainda vazias.
	_, err := q.Exec(ctx, `update stock_items set serial = coalesce(serial, nullif($2,'')), mac = coalesce(mac, nullif($3,'')) where id=$1`,
		itemID, ids.Serial, ids.firstMAC())
	return err
}

// codeToIdentifiers interpreta um código bipado no balcão: MAC quando tem o
// formato de MAC; senão, serial.
func codeToIdentifiers(code string) Identifiers {
	if mac := NormalizeMAC(code); mac != "" {
		return Identifiers{MACs: []string{mac}}
	}
	return Identifiers{Serial: NormalizeSerial(code)}
}
