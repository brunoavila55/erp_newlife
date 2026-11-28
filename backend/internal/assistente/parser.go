package assistente

import (
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

// Blocos guardam ordem de leitura e seção; imagens não são retiradas do texto.
// Colunas do Confluence ficam identificadas para preservar a relação espacial.
type Bloco struct {
	Tipo   string `json:"tipo"`
	Secao  string `json:"secao"`
	Texto  string `json:"texto,omitempty"`
	Imagem string `json:"imagem,omitempty"`
	Coluna int    `json:"coluna,omitempty"`
}

func atributo(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func textoNo(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(textoNo(c))
		b.WriteByte(' ')
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
func Extrair(storage string) ([]Bloco, error) {
	doc, err := html.Parse(strings.NewReader(storage))
	if err != nil {
		return nil, err
	}
	blocos := []Bloco{}
	secao := ""
	titulos := [6]string{}
	var texto strings.Builder
	coluna := 0
	var falha error
	flush := func() {
		s := strings.Join(strings.Fields(texto.String()), " ")
		texto.Reset()
		if s != "" {
			blocos = append(blocos, Bloco{Tipo: "texto", Secao: secao, Texto: s, Coluna: coluna})
		}
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if falha != nil {
			return
		}
		if n.Type == html.TextNode {
			texto.WriteString(n.Data)
			return
		}
		tag := n.Data
		if tag == "script" || tag == "style" {
			return
		}
		if len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' {
			flush()
			nivel := int(tag[1] - '1')
			titulos[nivel] = textoNo(n)
			for i := nivel + 1; i < len(titulos); i++ {
				titulos[i] = ""
			}
			caminho := []string{}
			for _, t := range titulos {
				if t != "" {
					caminho = append(caminho, t)
				}
			}
			secao = strings.Join(caminho, " > ")
			blocos = append(blocos, Bloco{Tipo: "titulo", Secao: secao, Texto: secao, Coluna: coluna})
			return
		}
		if tag == "ac:layout-section" {
			flush()
			coluna = 0
		}
		if tag == "ac:layout-cell" {
			flush()
			coluna++
		}
		if tag == "ac:image" {
			flush()
			name := ""
			legenda := ""
			var find func(*html.Node)
			find = func(x *html.Node) {
				if x.Data == "ri:page" {
					falha = fmt.Errorf("imagem de outra página precisa de resolução manual")
				}
				if x.Data == "ac:caption" {
					legenda = textoNo(x)
				}
				if x.Data == "ri:attachment" {
					name = atributo(x, "ri:filename")

				}
				for ch := x.FirstChild; ch != nil; ch = ch.NextSibling {
					find(ch)
				}
			}
			find(n)
			if name == "" {
				falha = fmt.Errorf("imagem externa ou sem anexo não suportada")
				return
			}
			blocos = append(blocos, Bloco{Tipo: "imagem", Secao: secao, Imagem: name, Texto: legenda, Coluna: coluna})
			return
		}
		if tag == "ac:structured-macro" {
			name := atributo(n, "ac:name")
			if name == "include" || name == "excerpt-include" || name == "children" {
				falha = fmt.Errorf("macro %s precisa ser expandida antes da importação", name)
				return
			}
		}
		boundary := tag == "p" || tag == "li" || tag == "tr" || tag == "br" || tag == "td" || tag == "th" || tag == "ac:layout-cell"
		if boundary {
			flush()
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if boundary {
			flush()
		}
		if tag == "ac:layout-section" {
			coluna = 0
		}
	}
	walk(doc)
	flush()
	return blocos, falha
}
