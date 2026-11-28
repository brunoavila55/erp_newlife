// Package assistente é o Assistente ERP: importa a wiki do Confluence (espaço
// MK30) como base de consulta e responde perguntas com a Workers AI, citando
// as fontes e mostrando as capturas de tela originais.
package assistente

// Config reúne o que o Assistente ERP precisa (vem do .env do servidor).
type Config struct {
	Importar          bool
	ConfluenceURL     string
	ConfluenceEspaco  string
	ConfluenceEmail   string
	ConfluenceToken   string
	ConfluenceCloudID string
	ERPAIModel        string
	ERPMaxImagens     int
}
