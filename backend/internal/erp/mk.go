package erp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// MK implementa Provider para o MK Solutions. A autenticação segue o mesmo
// fluxo já validado em produção no api-mk-octadesk (WSAutenticacao.rule).
//
// O cadastro de cliente/contrato ainda não está mapeado: antes de implementar
// PushApprovedQuote, teste no Insomnia o serviço do MK correspondente (ver
// guia_criar_api.md do api-mk-octadesk) e use os campos mk_code de tipos de
// venda, produtos e opções para traduzir o orçamento nos planos do MK.
type MK struct {
	BaseURL                   *url.URL
	ServiceCode               string
	UserAccessToken           string
	WebserviceCounterPassword string
	TokenTTL                  time.Duration
	HTTP                      *http.Client

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func (m *MK) Name() string { return "mk" }

func (m *MK) Status() Status {
	return Status{Provider: "mk", Enabled: true, Configured: m.BaseURL != nil && m.UserAccessToken != ""}
}

func (m *MK) Check(ctx context.Context) error {
	_, err := m.authToken(ctx)
	return err
}

func (m *MK) PushApprovedQuote(ctx context.Context, payload QuotePayload) (string, error) {
	if _, err := m.authToken(ctx); err != nil {
		return "", err
	}
	// TODO: chamar o serviço de cadastro de cliente/contrato do MK com
	// payload.CustomerData e os mk_code dos itens, e devolver o código gerado.
	return "", ErrNotImplemented
}

func (m *MK) authToken(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token != "" && time.Now().Before(m.expiresAt) {
		return m.token, nil
	}

	values := url.Values{}
	values.Set("sys", "MK0")
	values.Set("token", m.UserAccessToken)
	values.Set("password", m.WebserviceCounterPassword)
	values.Set("cd_servico", m.ServiceCode)
	reqURL := m.BaseURL.ResolveReference(&url.URL{Path: "/mk/WSAutenticacao.rule", RawQuery: values.Encode()})

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL.String(), nil)
	if err != nil {
		return "", errors.New("montar requisição de autenticação ao MK")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := m.HTTP.Do(req)
	if err != nil {
		// Nunca devolver o *url.Error: ele contém a URL com token e senha.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return "", fmt.Errorf("%s ao MK: %v", urlErr.Op, urlErr.Err)
		}
		return "", errors.New("falha ao contatar o MK")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", errors.New("ler resposta de autenticação do MK")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("MK recusou autenticação (HTTP %d)", resp.StatusCode)
	}
	var parsed struct {
		Token string `json:"Token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || strings.TrimSpace(parsed.Token) == "" {
		return "", errors.New("MK não retornou token de autenticação")
	}
	m.token = parsed.Token
	m.expiresAt = time.Now().Add(m.TokenTTL)
	return m.token, nil
}
