// Package llm fala com a Workers AI da Cloudflare (endpoint compatível com a
// API de chat da OpenAI), usada pelo tira-dúvidas e pelo Assistente ERP. As
// credenciais ficam só no servidor.
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL   string // padrão https://api.cloudflare.com/client/v4
	AccountID string
	Token     string
	HTTP      *http.Client
}

func (c *Client) Configured() bool { return c != nil && c.AccountID != "" && c.Token != "" }

type Message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func Image(data []byte, mime string) map[string]any {
	return map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}}
}

func Text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

// Chat envia a conversa e devolve o texto da resposta e o uso de tokens.
func (c *Client) Chat(ctx context.Context, model string, msgs []Message, maxTokens int, temperature float64) (string, Usage, error) {
	if !c.Configured() {
		return "", Usage{}, errors.New("Workers AI não configurada")
	}
	body, err := json.Marshal(map[string]any{"model": model, "messages": msgs, "max_tokens": maxTokens, "temperature": temperature})
	if err != nil {
		return "", Usage{}, err
	}
	base := c.BaseURL
	if base == "" {
		base = "https://api.cloudflare.com/client/v4"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/accounts/%s/ai/v1/chat/completions", strings.TrimRight(base, "/"), c.AccountID), bytes.NewReader(body))
	if err != nil {
		return "", Usage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 110 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", Usage{}, errors.New("Cloudflare indisponível ou tempo de resposta excedido")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return "", Usage{}, fmt.Errorf("Cloudflare respondeu HTTP %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", out.Usage, errors.New("resposta vazia ou inválida da Cloudflare")
	}
	text := strings.TrimSpace(out.Choices[0].Message.Content)
	if text == "" {
		return "", out.Usage, errors.New("resposta vazia da Cloudflare")
	}
	return text, out.Usage, nil
}
