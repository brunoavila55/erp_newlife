package wiki

import "testing"

func TestSplitSources(t *testing.T) {
	text, idx := splitSources("Ligue para o ramal 210.\n\n**FONTES:** 2, 1, 2")
	if text != "Ligue para o ramal 210." || len(idx) != 2 || idx[0] != 2 || idx[1] != 1 {
		t.Fatalf("%q %v", text, idx)
	}
	if _, idx := splitSources("Sem fonte\nFONTES: nenhum"); len(idx) != 0 {
		t.Fatal(idx)
	}
	if got := cleanThink("<think>pensando</think> Resposta"); got != "Resposta" {
		t.Fatal(got)
	}
}

func TestContactSection(t *testing.T) {
	body := "# Troca de senha\nPasso 1\n## Contato\nRamal 210\nWhatsApp (55) 9999\n## Observações\nnada"
	c := contactSection(body)
	if c == nil || *c != "Ramal 210\nWhatsApp (55) 9999" {
		t.Fatalf("%v", c)
	}
	if contactSection("sem seção") != nil {
		t.Fatal("deveria ser nil")
	}
}
