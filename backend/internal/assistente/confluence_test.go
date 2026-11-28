package assistente

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestBaixarLinksDeAnexo(t *testing.T) {
	imagem, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	for _, gateway := range []bool{false, true} {
		for _, tc := range []struct {
			nome, link, caminho string
			absoluto, fallback  bool
		}{
			{"rest relativo", "/rest/api/content/48693250/child/attachment/att48710474/download", "/wiki/rest/api/content/48693250/child/attachment/att48710474/download", false, false},
			{"wiki existente", "/wiki/rest/api/content/48693250/child/attachment/att48710474/download", "/wiki/rest/api/content/48693250/child/attachment/att48710474/download", false, false},
			{"download com escape", "/download/attachments/48693250/imagem%20teste.png?version=2&download=true", "/wiki/download/attachments/48693250/imagem%20teste.png?version=2&download=true", false, false},
			{"link absoluto", "/rest/api/content/48693250/child/attachment/att48710474/download", "/wiki/rest/api/content/48693250/child/attachment/att48710474/download", true, false},
			{"fallback links", "/rest/api/content/48693250/child/attachment/att48710474/download", "/wiki/rest/api/content/48693250/child/attachment/att48710474/download", false, true},
			{"host externo", "https://outro.site/rest/api/content/1/download", "", false, false},
			{"caminho desconhecido", "/outro/download", "", false, false},
		} {
			nome := "site/" + tc.nome
			prefixo := ""
			if gateway {
				nome = "gateway/" + tc.nome
				prefixo = "/ex/confluence/cloud-id"
			}
			t.Run(nome, func(t *testing.T) {
				chamadas := 0
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					chamadas++
					if r.RequestURI != prefixo+tc.caminho {
						t.Errorf("download em %q, esperado %q", r.RequestURI, prefixo+tc.caminho)
					}
					u, p, ok := r.BasicAuth()
					if !ok || u != "conta" || p != "token" {
						t.Error("autenticação ausente")
					}
					w.Write(imagem)
				}))
				defer srv.Close()
				c := NovoConfluence(&Config{ConfluenceURL: srv.URL, ConfluenceEmail: "conta", ConfluenceToken: "token"})
				c.base, err = url.Parse(srv.URL + prefixo)
				if err != nil {
					t.Fatal(err)
				}
				link := tc.link
				if tc.absoluto {
					link = srv.URL + link
				}
				a := Anexo{DownloadLink: link}
				if tc.fallback {
					a.DownloadLink, a.Links.Download = "", link
				}
				data, mime, err := c.Baixar(context.Background(), a)
				if tc.caminho == "" {
					if err == nil || chamadas != 0 {
						t.Fatalf("link inválido: chamadas=%d erro=%v", chamadas, err)
					}
					return
				}
				if err != nil || chamadas != 1 || mime != "image/png" || !bytes.Equal(data, imagem) {
					t.Fatalf("download: chamadas=%d mime=%q erro=%v", chamadas, mime, err)
				}
			})
		}
	}
}

func TestPaginacaoEAutenticacao(t *testing.T) {
	chamadas := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "conta" || p != "token" {
			t.Error("autenticação ausente")
		}
		chamadas++
		if r.URL.Query().Get("cursor") == "2" {
			w.Write([]byte(`{"results":[{"id":"2"}],"_links":{}}`))
			return
		}
		w.Write([]byte(`{"results":[{"id":"1"}],"_links":{"next":"/wiki/api/v2/pages?cursor=2"}}`))
	}))
	defer srv.Close()
	c := NovoConfluence(&Config{ConfluenceURL: srv.URL, ConfluenceEmail: "conta", ConfluenceToken: "token"})
	rows, e := c.listar(context.Background(), "/wiki/api/v2/pages")
	if e != nil || len(rows) != 2 || chamadas != 2 {
		t.Fatalf("paginação: %v %v", rows, e)
	}
	if _, e = c.proximo("https://outro.site/wiki/api/v2/pages"); e == nil {
		t.Fatal("aceitou host externo")
	}
}
func TestErroNaoExpoeToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "segredo-remoto", 401) }))
	defer srv.Close()
	c := NovoConfluence(&Config{ConfluenceURL: srv.URL})
	_, err := c.requisitar(context.Background(), srv.URL, 100)
	if err == nil || err.Error() != "Confluence respondeu HTTP 401" {
		t.Fatal(err)
	}
}

func TestGatewayParaTokenComEscopos(t *testing.T) {
	c := NovoConfluence(&Config{ConfluenceURL: "https://mkloud.atlassian.net", ConfluenceCloudID: "cloud-id"})
	for _, link := range []string{"/wiki/api/v2/pages?cursor=x", "https://api.atlassian.com/ex/confluence/cloud-id/wiki/api/v2/pages?cursor=x"} {
		u, e := c.proximo(link)
		if e != nil || u != "https://api.atlassian.com/ex/confluence/cloud-id/wiki/api/v2/pages?cursor=x" {
			t.Fatalf("gateway: %s %v", u, e)
		}
	}
	if _, e := c.proximo("https://api.atlassian.com/ex/confluence/outro-id/wiki/api/v2/pages"); e == nil {
		t.Fatal("aceitou outro site no gateway")
	}
}
