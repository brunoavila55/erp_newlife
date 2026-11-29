// Package modulos é o catálogo estático do ERP: quais módulos existem, em que
// categoria aparecem e quem enxerga cada item do menu. O catálogo descreve
// código implementado, nunca conteúdo criado pelo usuário.
//
// Regras de acesso, em ordem:
//  1. O módulo precisa estar pronto (Pronto) e habilitado no setor da pessoa
//     (superadmin enxerga todos os módulos prontos).
//  2. O papel da pessoa precisa alcançar o papel exigido (usuario < admin < superadmin).
//  3. Se o item exige funções (ex.: estoquista), a pessoa precisa ter uma delas;
//     admin e superadmin dispensam funções.
package modulos

import "slices"

// Papéis globais.
const (
	PapelUsuario    = "usuario"
	PapelAdmin      = "admin"
	PapelSuperadmin = "superadmin"
)

// Funções dão papéis dentro de um módulo.
const (
	FuncVendedor   = "vendedor"
	FuncGerenteCom = "gerente_comercial"
	FuncTecnico    = "tecnico_campo"
	FuncEstoquista = "estoquista"
)

// Funcoes lista as funções válidas, na ordem de exibição.
var Funcoes = []Funcao{
	{FuncVendedor, "Vendedor", "comercial"},
	{FuncGerenteCom, "Gerente comercial", "comercial"},
	{FuncTecnico, "Técnico de campo", "estoque"},
	{FuncEstoquista, "Estoquista", "estoque"},
}

type Funcao struct {
	Key    string `json:"key"`
	Nome   string `json:"nome"`
	Modulo string `json:"modulo"`
}

// Escopo de dados de um módulo no setor.
const (
	EscopoSetor         = "SETOR"
	EscopoCompartilhado = "COMPARTILHADO"
)

// Categoria é uma seção do menu lateral. Na interface ela vira um submenu
// que abre e fecha; o ícone aparece no menu recolhido.
type Categoria struct {
	Key   string `json:"key"`
	Nome  string `json:"nome"`
	Icone string `json:"icone"`
}

var Categorias = []Categoria{
	{"painel", "Painel", "layout-dashboard"},
	{"comercial", "Comercial", "briefcase"},
	{"estoque", "Estoque", "warehouse"},
	{"tecnico", "Operação", "activity"},
	{"ftth", "FTTH", "network"},
	{"workspace", "Equipe", "users"},
	{"wiki", "Conhecimento", "book-open"},
	{"configuracoes", "Sistema", "settings"},
}

// Item é uma entrada do menu dentro de um módulo.
type Item struct {
	Rota    string   `json:"rota"`
	Nome    string   `json:"nome"`
	Icone   string   `json:"icone"`
	Papel   string   `json:"papel"`
	Funcoes []string `json:"funcoes,omitempty"`
	// Grupo junta itens do mesmo módulo num submenu dentro da categoria.
	// Vazio: o item fica direto na categoria.
	Grupo string `json:"grupo,omitempty"`
	// Config marca uma tela de cadastro ou ajuste, que se mexe pouco. Ela sai
	// do menu lateral (que fica só com o uso do dia a dia) e aparece na tela
	// de Configurações, agrupada pela categoria.
	Config bool `json:"config,omitempty"`
	// Ajuda é a frase curta que o cartão da tela de Configurações mostra.
	Ajuda string `json:"ajuda,omitempty"`
}

type Definicao struct {
	Key       string   `json:"key"`
	Nome      string   `json:"nome"`
	Descricao string   `json:"descricao"`
	Categoria string   `json:"categoria"`
	Papel     string   `json:"papel"`
	Funcoes   []string `json:"funcoes,omitempty"`
	Escopos   []string `json:"escopos"`
	Itens     []Item   `json:"itens"`
	// Pronto indica que o módulo já foi implementado nesta versão.
	Pronto bool `json:"pronto"`
	// Fixo indica um módulo que não pode ser desligado (ex.: Painel, Pessoas).
	Fixo bool `json:"fixo"`
}

const (
	Painel        = "painel"
	Avisos        = "avisos"
	Comercial     = "comercial"
	Estoque       = "estoque"
	Monitor       = "monitor"
	Rastreador    = "rastreador"
	Links         = "links"
	TV            = "tv"
	PON           = "pon"
	Tickets       = "tickets"
	Tarefas       = "tarefas"
	Calendario    = "calendario"
	Plantao       = "plantao"
	Tecnicos      = "tecnicos"
	Wiki          = "wiki"
	AssistenteERP = "assistente_erp"
	Notificacoes  = "notificacoes"
	Pessoas       = "pessoas"
	Setores       = "setores"
	Integracoes   = "integracoes"
	TiraDuvidas   = "tira_duvidas"
	Radio         = "radio"
)

var setor = []string{EscopoSetor}
var compartilhado = []string{EscopoCompartilhado}

var Definicoes = []Definicao{
	{Key: Painel, Nome: "Painel", Descricao: "Resumo do dia: pendências, agenda, plantão e avisos.", Categoria: "painel", Papel: PapelUsuario, Escopos: setor, Pronto: true, Fixo: true,
		Itens: []Item{{Rota: "/", Nome: "Painel", Icone: "layout-dashboard", Papel: PapelUsuario}}},
	{Key: Radio, Nome: "Rádio", Descricao: "Rádio online no topo da tela (Radio Browser).", Categoria: "painel", Papel: PapelUsuario, Escopos: compartilhado, Pronto: true},
	{Key: Avisos, Nome: "Avisos", Descricao: "Comunicados do setor no painel.", Categoria: "painel", Papel: PapelUsuario, Escopos: setor, Pronto: true},

	{Key: Comercial, Nome: "Comercial", Descricao: "Orçamentos de venda, dashboard do gerente e catálogo de produtos.", Categoria: "comercial", Papel: PapelUsuario,
		Funcoes: []string{FuncVendedor, FuncGerenteCom}, Escopos: compartilhado, Pronto: true,
		Itens: []Item{
			{Rota: "/comercial/orcamentos", Nome: "Orçamentos", Icone: "file-text", Papel: PapelUsuario, Funcoes: []string{FuncVendedor, FuncGerenteCom}},
			{Rota: "/comercial/dashboard", Nome: "Dashboard comercial", Icone: "bar-chart", Papel: PapelUsuario, Funcoes: []string{FuncVendedor, FuncGerenteCom}},
			{Rota: "/comercial/vendedores", Nome: "Vendedores e descontos", Icone: "users", Papel: PapelUsuario, Funcoes: []string{FuncGerenteCom}, Config: true, Ajuda: "Quem pode dar desconto e o limite de cada vendedor."},
			{Rota: "/comercial/catalogo", Nome: "Tipos de venda e produtos", Icone: "boxes", Papel: PapelAdmin, Config: true, Ajuda: "Formulários de venda, produtos, preços PF/PJ e regras."},
			{Rota: "/comercial/linhas", Nome: "Linhas telefônicas", Icone: "phone", Papel: PapelAdmin, Config: true, Ajuda: "Estoque de números para a telefonia fixa."},
			{Rota: "/comercial/encargos", Nome: "Impostos e encargos", Icone: "percent", Papel: PapelAdmin, Config: true, Ajuda: "Itens que entram no cálculo do orçamento."},
			{Rota: "/comercial/campos", Nome: "Campos do cliente", Icone: "list", Papel: PapelAdmin, Config: true, Ajuda: "Dados que o vendedor preenche para PF e PJ."},
			{Rota: "/comercial/configuracoes", Nome: "Configurações comerciais", Icone: "sliders", Papel: PapelAdmin, Config: true, Ajuda: "Empresa no PDF, endereços por cidade, validade e reservas."},
		}},

	{Key: Estoque, Nome: "Estoque", Descricao: "Roteadores recolhidos, chips MVNO, remessas entre cidades e materiais.", Categoria: "estoque", Papel: PapelUsuario,
		Funcoes: []string{FuncTecnico, FuncEstoquista}, Escopos: compartilhado, Pronto: true,
		Itens: []Item{
			{Rota: "/estoque/coleta", Nome: "Coletar", Icone: "camera", Papel: PapelUsuario, Funcoes: []string{FuncTecnico}},
			{Rota: "/estoque/comigo", Nome: "Comigo", Icone: "backpack", Papel: PapelUsuario, Funcoes: []string{FuncTecnico}},
			{Rota: "/estoque", Nome: "Visão geral", Icone: "warehouse", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}},
			{Rota: "/estoque/lotes", Nome: "Lotes para conferir", Icone: "inbox", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}},
			{Rota: "/estoque/tecnicos", Nome: "Estoque por técnico", Icone: "users", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}},
			{Rota: "/estoque/equipe", Nome: "Técnicos da cidade", Icone: "hard-hat", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}, Config: true, Ajuda: "Contas dos técnicos de campo da sua cidade."},
			{Rota: "/estoque/chips", Nome: "Chips MVNO", Icone: "sim", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}},
			{Rota: "/estoque/remessas", Nome: "Remessas entre cidades", Icone: "truck", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}},
			{Rota: "/estoque/materiais", Nome: "Materiais", Icone: "package", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}},
			{Rota: "/estoque/revisao", Nome: "Revisão de etiquetas", Icone: "scan", Papel: PapelAdmin},
			{Rota: "/estoque/rastrear", Nome: "Rastrear item", Icone: "search", Papel: PapelUsuario, Funcoes: []string{FuncEstoquista}},
		}},

	{Key: Monitor, Nome: "Monitor", Descricao: "Disponibilidade ICMP, problemas e mapas de topologia.", Categoria: "tecnico", Papel: PapelUsuario, Escopos: compartilhado, Pronto: true,
		Itens: []Item{{Rota: "/monitor", Nome: "Monitor", Icone: "activity", Papel: PapelUsuario}}},
	{Key: Rastreador, Nome: "Rastreador", Descricao: "Trilha da frota, km rodado e POPs (só admin).", Categoria: "tecnico", Papel: PapelAdmin, Escopos: compartilhado, Pronto: true,
		Itens: []Item{{Rota: "/rastreador", Nome: "Rastreador", Icone: "route", Papel: PapelAdmin}}},
	{Key: Links, Nome: "Links úteis", Descricao: "Endereços de sistemas e painéis por categoria.", Categoria: "tecnico", Papel: PapelUsuario, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/links", Nome: "Links úteis", Icone: "link", Papel: PapelUsuario}}},
	{Key: TV, Nome: "Modo TV", Descricao: "Telão do NOC com monitores, tickets, plantão e avisos.", Categoria: "tecnico", Papel: PapelUsuario, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/tv", Nome: "Modo TV", Icone: "tv", Papel: PapelUsuario}}},

	{Key: PON, Nome: "Portas PON / CTOs", Descricao: "Ocupação das portas da OLT e viabilidade por CTO.", Categoria: "ftth", Papel: PapelUsuario, Escopos: compartilhado, Pronto: true,
		Itens: []Item{{Rota: "/pon", Nome: "Portas PON / CTOs", Icone: "network", Papel: PapelUsuario}}},

	{Key: Tickets, Nome: "Tickets", Descricao: "Pedidos recebidos pelo setor.", Categoria: "workspace", Papel: PapelUsuario, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/tickets", Nome: "Tickets", Icone: "inbox", Papel: PapelUsuario}}},
	{Key: Tarefas, Nome: "Tarefas", Descricao: "Pendências com status, prioridade e responsáveis.", Categoria: "workspace", Papel: PapelUsuario, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/tarefas", Nome: "Tarefas", Icone: "check-square", Papel: PapelUsuario}}},
	{Key: Calendario, Nome: "Calendário", Descricao: "Reuniões e eventos da equipe.", Categoria: "workspace", Papel: PapelUsuario, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/calendario", Nome: "Calendário", Icone: "calendar", Papel: PapelUsuario}}},
	{Key: Plantao, Nome: "Plantão", Descricao: "Escalas de plantão interno, noturno e de domingo.", Categoria: "workspace", Papel: PapelUsuario, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/plantao", Nome: "Plantão", Icone: "shield-check", Papel: PapelUsuario}}},
	{Key: Tecnicos, Nome: "Técnicos", Descricao: "Cadastro de técnicos, entrada/saída e horas.", Categoria: "workspace", Papel: PapelUsuario, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/tecnicos", Nome: "Técnicos", Icone: "hard-hat", Papel: PapelUsuario}}},

	{Key: Wiki, Nome: "Wiki", Descricao: "Páginas de documentação do setor.", Categoria: "wiki", Papel: PapelUsuario, Escopos: []string{EscopoSetor, EscopoCompartilhado}, Pronto: true,
		Itens: []Item{{Rota: "/wiki", Nome: "Wiki", Icone: "notebook", Papel: PapelUsuario}}},
	{Key: AssistenteERP, Nome: "Assistente ERP", Descricao: "Consulta à wiki MK 3.0 do Confluence.", Categoria: "wiki", Papel: PapelUsuario, Escopos: compartilhado, Pronto: true,
		Itens: []Item{{Rota: "/assistente-erp", Nome: "Assistente ERP", Icone: "book-open", Papel: PapelUsuario}}},
	{Key: Notificacoes, Nome: "Notificações", Descricao: "Chegadas e saídas da frota nos POPs (só admin).", Categoria: "tecnico", Papel: PapelAdmin, Escopos: compartilhado, Pronto: true},

	{Key: TiraDuvidas, Nome: "Tira-dúvidas", Descricao: "Procedimentos que o tira-dúvidas da tela de acesso usa para responder (IA).", Categoria: "configuracoes", Papel: PapelAdmin, Escopos: setor, Pronto: true,
		Itens: []Item{{Rota: "/procedimentos", Nome: "Tira-dúvidas", Icone: "book-open", Papel: PapelAdmin, Config: true, Ajuda: "Procedimentos que a IA da tela de acesso usa para responder."}}},
	{Key: Pessoas, Nome: "Pessoas", Descricao: "Contas de acesso, setor, cidade e funções.", Categoria: "configuracoes", Papel: PapelAdmin, Escopos: setor, Pronto: true, Fixo: true,
		Itens: []Item{{Rota: "/config/pessoas", Nome: "Pessoas", Icone: "users", Papel: PapelAdmin, Config: true, Ajuda: "Contas de acesso, setor, cidade e funções."}}},
	{Key: Setores, Nome: "Setores e cidades", Descricao: "Setores, módulos por setor e cidades.", Categoria: "configuracoes", Papel: PapelSuperadmin, Escopos: compartilhado, Pronto: true, Fixo: true,
		Itens: []Item{
			{Rota: "/config/setores", Nome: "Setores e módulos", Icone: "building", Papel: PapelSuperadmin, Config: true, Ajuda: "Quais módulos cada setor enxerga."},
			{Rota: "/config/cidades", Nome: "Cidades", Icone: "map-pin", Papel: PapelSuperadmin, Config: true, Ajuda: "Cidades atendidas; o estoque é separado por cidade."},
		}},
	{Key: Integracoes, Nome: "Integração MK", Descricao: "Conexão com o MK Solutions e fila de envio.", Categoria: "configuracoes", Papel: PapelAdmin, Escopos: compartilhado, Pronto: true,
		Itens: []Item{{Rota: "/config/integracao", Nome: "Integração MK", Icone: "plug", Papel: PapelAdmin, Config: true, Ajuda: "Conexão com o MK Solutions e fila de envio."}}},
}

func Buscar(key string) (Definicao, bool) {
	for _, d := range Definicoes {
		if d.Key == key {
			return d, true
		}
	}
	return Definicao{}, false
}

func FuncaoValida(f string) bool {
	return slices.ContainsFunc(Funcoes, func(x Funcao) bool { return x.Key == f })
}

func nivel(papel string) int {
	switch papel {
	case PapelSuperadmin:
		return 3
	case PapelAdmin:
		return 2
	case PapelUsuario:
		return 1
	}
	return 0
}

// AlcancaPapel diz se o papel da pessoa atende ao papel exigido.
func AlcancaPapel(papelPessoa, exigido string) bool {
	return nivel(papelPessoa) >= nivel(exigido) && nivel(papelPessoa) > 0
}

// AtendeFuncoes diz se a pessoa tem uma das funções exigidas. Admin dispensa.
func AtendeFuncoes(papelPessoa string, funcoesPessoa, exigidas []string) bool {
	if len(exigidas) == 0 || AlcancaPapel(papelPessoa, PapelAdmin) {
		return true
	}
	for _, f := range exigidas {
		if slices.Contains(funcoesPessoa, f) {
			return true
		}
	}
	return false
}
