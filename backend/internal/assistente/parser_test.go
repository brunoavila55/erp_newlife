package assistente

import (
	"strings"
	"testing"
)

func TestExtrairOrdemSecaoEColunas(t *testing.T) {
	b, err := Extrair(`<h2>Cobranças</h2><p>Abra o financeiro.</p><ac:layout><ac:layout-section><ac:layout-cell><p>Tela inicial</p><ac:image><ri:attachment ri:filename="tela.png" /></ac:image></ac:layout-cell><ac:layout-cell><p>Clique em Salvar.</p></ac:layout-cell></ac:layout-section></ac:layout><p>Fim.</p>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 6 || b[3].Imagem != "tela.png" || b[3].Secao != "Cobranças" || b[3].Coluna != 1 || b[4].Coluna != 2 || b[5].Coluna != 0 {
		t.Fatalf("blocos fora de ordem: %+v", b)
	}
}
func TestExtrairRejeitaConteudoIncompleto(t *testing.T) {
	for _, s := range []string{`<ac:image><ri:url ri:value="https://externo/image.png" /></ac:image>`, `<ac:structured-macro ac:name="include" />`, `<ac:image><ri:attachment ri:filename="a.png"><ri:page ri:content-title="outra" /></ri:attachment></ac:image>`} {
		if _, e := Extrair(s); e == nil {
			t.Errorf("aceitou conteúdo que não consegue resolver: %s", s)
		}
	}
}
func TestTrechosNaoPerdemTextoLongo(t *testing.T) {
	b := []Bloco{{Tipo: "texto", Secao: "Cadastro", Texto: strings.Repeat("ação ", 3000)}}
	ts := montarTrechos(b, nil, nil)
	total := 0
	for _, tr := range ts {
		total += strings.Count(tr.Texto, "ação")
	}
	if total != 3000 {
		t.Fatalf("perdeu texto: %d", total)
	}
}

func TestExtrairLegendaECaminho(t *testing.T) {
	b, e := Extrair(`<h1>Financeiro</h1><h2>Cobranças</h2><ac:image><ri:attachment ri:filename="a.png"> </ri:attachment><ac:caption><p>Tela de edição</p></ac:caption></ac:image>`)
	if e != nil || b[2].Texto != "Tela de edição" || b[2].Secao != "Financeiro > Cobranças" {
		t.Fatalf("legenda ou seção: %+v %v", b, e)
	}
}
