# AGENTS.md

Orientação para agentes de código (Claude Code, Codex e afins) neste repositório. Leia também o [README](README.md) e o registro por fase em [docs/plano-erp.md](docs/plano-erp.md).

## Contexto

ERP interno da New Life Fibra (provedor de internet no RS), em produção em https://erp.newlifefibra.com.br. Quem usa são vendedores, técnicos de campo, estoquistas e as equipes de suporte e rede. **Toda a interface, as mensagens de erro e a documentação são em português do Brasil.** Os identificadores no código misturam os dois idiomas: as tabelas e colunas do banco são em inglês, e os conceitos do domínio aparecem em português (`plataforma.Rota`, `Acesso`, `Usuario(r)`, `modulos.Pronto`).

**O repositório é público.** Nunca coloque senhas, tokens, `.env`, IPs internos de clientes ou dados reais (nomes, placas, coordenadas de clientes) no código, nos testes ou nos commits. Fixtures devem ser sintéticas ou anonimizadas.

## Estrutura

```
backend/
  cmd/api/main.go          liga todos os módulos e os coletores em goroutines
  internal/plataforma/     sessões, guarda de acesso, auditoria, limitador e rotas de pessoas/setores/cidades
  internal/modulos/        catálogo de módulos, papéis, funções e itens do menu
  internal/db/migrations/  SQL embutido, aplicado em ordem ao subir (001…009)
  internal/<módulo>/       comercial, estoque, workspace, monitor, pon, rastreador (+ stc), wiki, assistente, llm
frontend/src/
  main.tsx                 rotas (lazy) e o guarda <Mod m="chave">
  shell/                   layout, menu, login, painel, telas públicas, rádio, ícones
  components/ui.tsx        Field, Modal, Alert, Badge, Toggle, PageHeader, Empty, Loading…
  modules/<módulo>/        telas de cada módulo
  api.ts · session.tsx     cliente HTTP e sessão (can, readOnly, cidade, setor)
  styles.css · theme.ts    CSS único com variáveis; tema claro/escuro
```

## Como as coisas funcionam

- **Rotas da API:** cada pacote expõe `Register(p *plataforma.Server)` e registra as rotas com `p.Rota("MÉTODO /api/…", plataforma.Acesso{Modulo, Papel, Funcoes, Leitura}, handler)`. A guarda verifica a sessão, se o módulo está pronto e habilitado no setor, o papel mínimo, as funções e o modo somente leitura. As rotas sem login usam `p.Publica("GET /api/publico/…", h)`, sempre com limitador.
- **Escrita:** toda requisição que altera dados precisa do cabeçalho `X-ERP: 1` (defesa contra CSRF; `api.ts` já envia). A sessão é o cookie `erp_sessao` (HttpOnly, SameSite=Strict).
- **Módulo novo:** acrescente a definição em `internal/modulos/modulos.go` (chave, categoria, papel, escopos, itens de menu, `Pronto: true`), registre o pacote em `cmd/api/main.go` e adicione a rota no `main.tsx` dentro de `<Mod m="chave">`. O menu vem do backend (`ctx.navegacao`); não crie menus fixos no frontend. O menu lateral fica só com o uso do dia a dia: telas de cadastro e ajuste levam `Config: true` e uma `Ajuda` curta no item, e aparecem na tela `/configuracoes` (`ctx.configuracoes`).
- **Cidade e setor:** os dados por cidade usam `plataforma.Cidade(r)` / `CidadeOuErro`. O admin escolhe a cidade no topo, e técnicos e estoquistas ficam presos à própria.
- **Auditoria:** as alterações relevantes chamam `plataforma.Auditar(...)` na mesma transação.
- **Estoque:** a custódia só muda por movimento gravado. O histórico não pode ser alterado nem apagado (triggers no banco garantem isso). Foto, OCR e lote não transferem custódia. Leia "Estoque: regras" no README antes de mexer.

## Regras para mudanças

- **Migrations:** nunca edite uma migration já aplicada (as de 001 a 009 já rodaram em produção). Crie `010_…sql` e as seguintes. Elas rodam sozinhas ao subir a API.
- **Estilos:** a entrada é `src/index.css` (Tailwind v4 + `styles.css` + `controls.css` em cascade layers). Telas e componentes novos usam Tailwind com o prefixo `tw:` (`tw:flex tw:gap-3 tw:bg-surface tw:text-fg-2 tw:border-line`). O prefixo evita choque com classes do ERP como `.table`, `.inline` e `.sticky`. A paleta padrão do Tailwind está desligada: use só as cores do tema (definidas no `@theme` do `index.css`), que trocam sozinhas no escuro. O CSS antigo continua valendo e migra aos poucos. O preflight do Tailwind não é carregado. Os `<select>` nativos já saem estilizados pelo `controls.css` (select customizável onde o navegador suporta), então não crie dropdown em JavaScript só por causa do visual.
- **Tema:** use as variáveis do `styles.css` (`--surface`, `--text`, `--text-2`, `--border`, `--subtle`, `--soft`, `--info-bg`, `--brand-text`…) e não cores fixas. Depois, confira a tela no tema escuro (`localStorage.erp_tema = 'escuro'`).
- **UI/UX:** mensagens de erro dizem o que fazer. Estados vazios explicam o próximo passo. Ações destrutivas pedem confirmação. Telas do técnico precisam funcionar no celular.
- **Dependências:** prefira a biblioteca padrão do Go e o que já está no `package.json`. Carregue as bibliotecas pesadas (ex.: hls.js, maplibre) sob demanda.
- Não faça commit, push ou deploy sem que a pessoa peça.

## Verificar antes de entregar

```bash
cd backend && gofmt -l internal && go vet ./... && go test ./...
cd frontend && npx tsc -b && npm run build
```

Os testes do backend são unitários e não precisam de banco. As regras que dependem do SQL (triggers de custódia, cálculos, permissões) devem ser exercitadas pela API contra o Postgres local (veja "Desenvolvimento" no README). Para mudanças de tela, abra no navegador e confira os temas claro e escuro.

No ambiente local com podman (Fedora/SELinux), monte volumes com `:z`, **nunca** `:Z`: o rótulo privado quebra os outros containers que usam a mesma pasta, como o dev server do Vite.

## Produção

- **VM:** 177.72.80.11, em `/srv/newlife_erp` (clone deste repositório). Deploy: `git pull && nice -n 15 docker compose build && docker compose up -d`.
- **Máquina compartilhada:** ela roda muitos outros sistemas. Só faça mudanças aditivas: não publique portas no host, não reinicie outros containers nem o nginx-proxy-manager, não rode `docker system prune` e não apague volumes. O NPM alcança o ERP pela rede `newlife-erp-edge`.
- **Segredos:** ficam só no `.env` da VM. Gere-os lá e não os imprima em logs nem na conversa.
- **Rastreador:** a coleta da STC (`TRACKER_COLLECT=true`) deve ficar ligada em um único ambiente.
