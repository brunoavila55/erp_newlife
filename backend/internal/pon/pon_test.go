package pon

import (
	"strings"
	"testing"
)

func TestParseSheet(t *testing.T) {
	csv := "Planilha de ocupação\nplaca_pon;clientes_atuais;capacidade_total;CTOs\n1-1;100;128;cto-a-01, CTO-A-02\n1-1;1;128;\n2-x;1;128;\n1-2;130;128;\n1-3;0;128;\n;;;\n"
	rows, bad, err := ParseSheet(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].CTOs[0] != "CTO-A-01" || len(bad) != 3 {
		t.Fatalf("rows=%+v bad=%+v", rows, bad)
	}
	if _, _, err := ParseSheet(strings.NewReader("a,b\n1,2\n")); err == nil {
		t.Fatal("sem cabeçalho deveria falhar")
	}
	if status(0) != "lotada" || status(5) != "quase_cheia" || status(6) != "livre" {
		t.Fatal("status")
	}
}
