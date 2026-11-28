package estoque

import (
	"os"
	"testing"
)

func TestNormalizeMAC(t *testing.T) {
	cases := map[string]string{
		"aabbccddeeff":      "AABBCCDDEEFF",
		"AA:BB:CC:DD:EE:FF": "AABBCCDDEEFF",
		"aa-bb-cc-dd-ee-ff": "AABBCCDDEEFF",
		"aabb.ccdd.eeff":    "AABBCCDDEEFF",
		"AA:BB-CC:DD:EE:FF": "",
		"AABBCCDDEEFG":      "",
		"ZTEG1234ABCD":      "",
	}
	for in, want := range cases {
		if got := NormalizeMAC(in); got != want {
			t.Errorf("NormalizeMAC(%q) = %q, quer %q", in, got, want)
		}
	}
}

func TestNormalizeICCID(t *testing.T) {
	// 8955 0000 0000 0000 001 + dígito Luhn
	base := "8955000000000000001"
	var valid string
	for d := '0'; d <= '9'; d++ {
		if luhnValid(base + string(d)) {
			valid = base + string(d)
		}
	}
	if v, msg := NormalizeICCID(valid); msg != "" || v != valid {
		t.Fatalf("válido recusado: %s %s", v, msg)
	}
	if _, msg := NormalizeICCID(base); msg != "" {
		t.Fatalf("19 dígitos devem ser aceitos: %s", msg)
	}
	bad := valid[:19] + string('0'+(valid[19]-'0'+1)%10)
	if _, msg := NormalizeICCID(bad); msg == "" {
		t.Fatal("dígito verificador errado aceito")
	}
	if _, msg := NormalizeICCID("1234567890123456789"); msg == "" {
		t.Fatal("ICCID sem 89 aceito")
	}
	if v, _ := NormalizeICCID(" 8955 0000 0000 0000 001 "); v != base {
		t.Fatalf("espaços não removidos: %q", v)
	}
}

func tsv(lines ...[]string) string {
	out := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n"
	for li, words := range lines {
		for wi, w := range words {
			out += "5\t1\t1\t1\t" + string(rune('0'+li)) + "\t" + string(rune('0'+wi)) + "\t0\t0\t0\t0\t95\t" + w + "\n"
		}
	}
	return out
}

func TestParseLabels(t *testing.T) {
	in := tsv(
		[]string{"Model:", "F670L"},
		[]string{"S/N:", "ZTEGC8A1B2C3"},
		[]string{"MAC", "ADDRESS:", "AA:BB:CC:DD:EE:FF"},
	)
	sugg, warnings, text := ParseLabels(in, "aabbccddeeff")
	got := map[string]string{}
	for _, s := range sugg {
		got[s.Kind] = s.Value
	}
	if got["SERIAL"] != "ZTEGC8A1B2C3" || got["MAC"] != "AABBCCDDEEFF" || got["MODEL"] != "F670L" {
		t.Fatalf("sugestões erradas: %+v", sugg)
	}
	if len(warnings) != 0 {
		t.Fatalf("avisos inesperados: %v", warnings)
	}
	if text == "" {
		t.Fatal("texto vazio")
	}
	_, warnings, _ = ParseLabels(tsv([]string{"Model:", "X"}), "")
	if len(warnings) < 2 {
		t.Fatalf("faltou avisar serial e MAC ausentes: %v", warnings)
	}
}

// Saída real do Tesseract (imagem do Dockerfile) para uma etiqueta sintética.
func TestParseLabelsTesseract(t *testing.T) {
	raw, err := os.ReadFile("testdata/etiqueta.tsv")
	if err != nil {
		t.Skip("sem amostra")
	}
	sugg, warnings, _ := ParseLabels(string(raw), "")
	got := map[string]string{}
	for _, s := range sugg {
		got[s.Kind] = s.Value
	}
	// O Tesseract lê "S/N" como "SIN" e troca 5 por S com 71% de confiança:
	// o rótulo precisa ser reconhecido e a baixa confiança, sinalizada para a
	// revisão humana corrigir.
	if got["SERIAL"] == "" || got["MAC"] != "D80D17BEEF01" || got["MODEL"] != "F670L" {
		t.Fatalf("leitura real errada: %+v", got)
	}
	low := false
	for _, w := range warnings {
		low = low || w == "Leitura com baixa confiança"
	}
	if !low {
		t.Fatalf("baixa confiança não sinalizada: %v", warnings)
	}
}
