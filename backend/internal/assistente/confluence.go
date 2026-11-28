package assistente

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxImagem = 8 << 20

type Confluence struct {
	cfg  *Config
	http *http.Client
	base *url.URL
}

func NovoConfluence(cfg *Config) *Confluence {
	base := strings.TrimRight(cfg.ConfluenceURL, "/")
	if cfg.ConfluenceCloudID != "" {
		base = "https://api.atlassian.com/ex/confluence/" + url.PathEscape(cfg.ConfluenceCloudID)
	}
	u, _ := url.Parse(base)
	return &Confluence{cfg: cfg, base: u, http: &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Confluence) endpoint(path string) string {
	return strings.TrimRight(c.base.String(), "/") + path
}

// Paginadores só podem apontar para a mesma origem e prefixo da API.
func (c *Confluence) proximo(link string) (string, error) {
	u, err := url.Parse(link)
	if err != nil {
		return "", fmt.Errorf("link de paginação inválido")
	}
	if !u.IsAbs() {
		if strings.HasPrefix(u.Path, "/wiki/") {
			return c.endpoint(u.String()), nil
		}
		u = c.base.ResolveReference(u)
	}
	if u.Scheme != c.base.Scheme || u.Host != c.base.Host || !strings.HasPrefix(u.Path, strings.TrimRight(c.base.Path, "/")+"/wiki/") {
		return "", fmt.Errorf("link fora da API do Confluence")
	}
	return u.String(), nil
}
func (c *Confluence) requisitar(ctx context.Context, address string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.cfg.ConfluenceEmail, c.cfg.ConfluenceToken)
	req.Header.Set("Accept", "application/json")
	// Os erros omitem URL e corpo remoto: podem conter credenciais ou conteúdo privado.
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Confluence indisponível")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {
		return nil, fmt.Errorf("Confluence limitou as requisições; a próxima execução tentará novamente")
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Confluence respondeu HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("conteúdo do Confluence excede o limite de tamanho")
	}
	return b, nil
}
func (c *Confluence) listar(ctx context.Context, path string) ([]json.RawMessage, error) {
	address := c.endpoint(path)
	var out []json.RawMessage
	seen := map[string]bool{}
	for address != "" {
		if seen[address] {
			return nil, fmt.Errorf("paginação repetida no Confluence")
		}
		seen[address] = true
		b, err := c.requisitar(ctx, address, 16<<20)
		if err != nil {
			return nil, err
		}
		var page struct {
			Results []json.RawMessage `json:"results"`
			Links   struct {
				Next string `json:"next"`
			} `json:"_links"`
		}
		if err = json.Unmarshal(b, &page); err != nil || page.Results == nil {
			return nil, fmt.Errorf("lista inválida do Confluence")
		}
		out = append(out, page.Results...)
		address = ""
		if page.Links.Next != "" {
			address, err = c.proximo(page.Links.Next)
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

type Pagina struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	ParentID string `json:"parentId"`
	Version  struct {
		Number int32 `json:"number"`
	} `json:"version"`
	Body struct {
		Storage struct {
			Value string `json:"value"`
		} `json:"storage"`
	} `json:"body"`
}
type Anexo struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	MediaType    string `json:"mediaType"`
	DownloadLink string `json:"downloadLink"`
	Version      struct {
		Number int32 `json:"number"`
	} `json:"version"`
	Links struct {
		Download string `json:"download"`
	} `json:"_links"`
}

func (c *Confluence) Paginas(ctx context.Context) ([]Pagina, error) {
	spaces, err := c.listar(ctx, "/wiki/api/v2/spaces?keys="+url.QueryEscape(c.cfg.ConfluenceEspaco))
	if err != nil {
		return nil, err
	}
	if len(spaces) != 1 {
		return nil, fmt.Errorf("espaço não encontrado ou sem permissão de leitura")
	}
	var space struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(spaces[0], &space) != nil || space.ID == "" {
		return nil, fmt.Errorf("espaço inválido")
	}
	rows, err := c.listar(ctx, "/wiki/api/v2/spaces/"+url.PathEscape(space.ID)+"/pages?status=current&limit=100")
	if err != nil {
		return nil, err
	}
	out := make([]Pagina, 0, len(rows))
	for _, r := range rows {
		var p Pagina
		if json.Unmarshal(r, &p) != nil || p.ID == "" || p.Version.Number < 1 {
			return nil, fmt.Errorf("metadados de página inválidos")
		}
		out = append(out, p)
	}
	return out, nil
}
func (c *Confluence) Conteudo(ctx context.Context, id string) (Pagina, error) {
	b, err := c.requisitar(ctx, c.endpoint("/wiki/api/v2/pages/"+url.PathEscape(id)+"?body-format=storage"), 16<<20)
	if err != nil {
		return Pagina{}, err
	}
	var p Pagina
	if json.Unmarshal(b, &p) != nil || p.ID != id || p.Version.Number < 1 {
		return p, fmt.Errorf("página inválida")
	}
	return p, nil
}
func (c *Confluence) Anexos(ctx context.Context, id string) ([]Anexo, error) {
	rows, err := c.listar(ctx, "/wiki/api/v2/pages/"+url.PathEscape(id)+"/attachments?limit=100")
	if err != nil {
		return nil, err
	}
	out := make([]Anexo, 0, len(rows))
	for _, r := range rows {
		var a Anexo
		if json.Unmarshal(r, &a) != nil || a.ID == "" || a.Version.Number < 1 {
			return nil, fmt.Errorf("anexo inválido")
		}
		out = append(out, a)
	}
	return out, nil
}
func (c *Confluence) Baixar(ctx context.Context, a Anexo) ([]byte, string, error) {
	link := a.DownloadLink
	if link == "" {
		link = a.Links.Download
	}
	// O link v2 é convertido ao gateway também para tokens com escopos.
	site, _ := url.Parse(c.cfg.ConfluenceURL)
	u, err := url.Parse(link)
	if err != nil || link == "" {
		return nil, "", fmt.Errorf("anexo sem link de download")
	}
	if u.IsAbs() && (u.Host != site.Host || u.Scheme != site.Scheme) {
		return nil, "", fmt.Errorf("anexo externo não suportado")
	}
	// A API v2 também retorna links relativos ao contexto /wiki.
	if strings.HasPrefix(u.Path, "/rest/api/") || strings.HasPrefix(u.Path, "/download/attachments/") {
		u.Path = "/wiki" + u.Path
		if u.RawPath != "" {
			u.RawPath = "/wiki" + u.RawPath
		}
	}
	if !strings.HasPrefix(u.Path, "/wiki/") {
		return nil, "", fmt.Errorf("caminho de anexo não suportado")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.endpoint(u.RequestURI()), nil)
	if err != nil {
		return nil, "", err
	}
	req.SetBasicAuth(c.cfg.ConfluenceEmail, c.cfg.ConfluenceToken)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("falha ao baixar imagem")
	}
	// Downloads podem redirecionar ao CDN da Atlassian. Nunca encaminhar o token.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc, e := resp.Location()
		resp.Body.Close()
		if e != nil || loc.Scheme != "https" || !strings.HasSuffix(loc.Hostname(), ".media.atlassian.com") {
			return nil, "", fmt.Errorf("redirecionamento de anexo não suportado")
		}
		req, _ = http.NewRequestWithContext(ctx, "GET", loc.String(), nil)
		resp, err = c.http.Do(req)
		if err != nil {
			return nil, "", fmt.Errorf("falha no CDN de imagens")
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("download respondeu HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImagem+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || len(data) > maxImagem {
		return nil, "", fmt.Errorf("imagem vazia ou maior que 8 MiB")
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
	default:
		return nil, "", fmt.Errorf("formato de imagem não suportado: %s", mime)
	}
	return data, mime, nil
}
