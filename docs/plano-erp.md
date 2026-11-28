# Plano do ERP New Life

Um único sistema em `erp.newlifefibra.com.br` que substitui:

- **newlife_comercial**: orçamentos de venda. É a base deste código.
- **newlife_estoque** (Rust + React): roteadores recolhidos, chips MVNO e remessas entre cidades.
- **projetos_tiiv** (Go + Svelte): os 13 módulos do setor (NOC e operação).

Decisões do usuário (2026-11-27):

- Começa **do zero**, sem migrar dados. Os problemas de UI/UX dos sistemas antigos devem ser corrigidos.
- Do TIIV entra **tudo**.
- **Login e senha para todos.** Não há PIN.
- Ordem: base → **estoque** → TIIV → deploy.

## Stack

Go (stdlib `net/http` + pgx v5, migrations SQL embutidas) · React 19 + Vite + TypeScript · PostgreSQL 17 · Docker Compose.
Um container de API, um container web (nginx servindo a SPA e repassando `/api`) e o Postgres.
Arquivos (fotos de etiqueta, fotos de equipamentos) ficam num volume local (`/data`), sem S3.

## Acesso

- **Pessoa** (`users`): login, nome, senha (bcrypt), papel e setor. Cidade e WhatsApp são opcionais. Também tem `funcoes[]`, `ativo`, `deleted_at` e `must_change_password`.
  - Papel: `superadmin` (tudo, todos os setores), `admin` (administra o próprio setor) ou `usuario`.
  - Funções dão papéis dentro de um módulo:
    - `vendedor` e `gerente_comercial` (Comercial)
    - `tecnico_campo` e `estoquista` (Estoque)
- **Sessões** no banco: token opaco com hash SHA-256 e cookie HttpOnly SameSite=Strict, com renovação. A troca de senha encerra as demais sessões.
- **Setores** (NOC, Comercial, Estoque, ...). O superadmin escolhe quais módulos cada setor vê (`setor_modulos`: habilitado, somente leitura). O catálogo de módulos fica no código Go (`internal/modulos`) e é entregue por `GET /api/contexto`.
- **Cidades**: São Gabriel, Bagé, Passo Fundo, cadastráveis. O estoque é separado por cidade. O estoquista opera só a própria cidade. Admin e superadmin escolhem a cidade no topo.

## Módulos (categoria → módulo)

| Categoria | Módulos |
|---|---|
| Painel | Painel, Avisos |
| Comercial | Orçamentos, Dashboard comercial, Catálogo (tipos de venda/produtos/linhas/encargos/campos) |
| Estoque | Visão geral, Roteadores (coleta, revisão, lotes, balcão, comprovantes, rastreio), Chips MVNO, Remessas entre cidades, Materiais (entrada/saída/ajuste, do TIIV) |
| Técnico | Monitor ICMP + topologia, Rastreador STC + POPs, Links úteis, Modo TV |
| FTTH | Portas PON / CTOs |
| Workspace | Tickets, Tarefas, Calendário, Plantão, Técnicos (ponto/horas) |
| Wiki | Wiki, Assistente ERP (Confluence MK) |
| Configurações | Pessoas, Setores, Cidades, Integração MK, Configurações gerais |

## Estoque: modelo unificado

Os sistemas antigos tinham cadeias rígidas. Por exemplo, um roteador recebido não podia voltar a um técnico. O modelo novo usa um razão único de custódia para itens serializados:

- `estoque_itens`: `tipo` (roteador, chip, ...), identificadores normalizados (serial, MAC, ICCID) e o detentor atual. O detentor é exatamente um entre cidade, técnico e remessa.
- `estoque_movimentos`: append-only. Guarda de onde saiu, para onde foi, o motivo (coleta validada, recebimento no balcão, entrega a técnico, devolução, envio, chegada, retorno, ajuste), quem fez e a referência (lote, sessão, remessa, importação).
- Toda movimentação trava os itens com `FOR UPDATE`, confere o detentor e grava tudo ou nada, com chave de idempotência do cliente.
- Materiais sem serial (do TIIV) têm saldo por cidade e movimentos entrada/saída/ajuste/transferência.

### Fluxos que vêm do newlife_estoque

1. **Coleta (PWA do técnico, offline):** foto da etiqueta, leitura de código no aparelho (BarcodeDetector/ZXing), OS, modelo, estado e acessórios. Fila local em IndexedDB com envio idempotente.
2. **OCR** (Tesseract no worker) gera sugestões. A **revisão** confirma os identificadores, e só então o item passa a existir com o técnico.
3. **Comigo / Lotes:** o técnico monta o lote. No **balcão**, o estoquista bipa item a item (Enter confirma com o padrão de fonte, cabos e estado). Os casos fora do lote, a identificação pela foto e as ocorrências seguem as regras do sistema antigo. O encerramento exige justificativa quando há pendências e gera o comprovante por WhatsApp.
4. **Chips MVNO:** importação do .xlsx (prévia, recusas, Luhn), entrega e devolução por bipe (tudo ou nada) e comprovante.
5. **Remessas entre cidades:** bipe na origem, itens em trânsito, conferência parcial no destino e retorno dos pendentes com motivo. O romaneio é gerado na hora.
6. **Rastrear:** histórico de qualquer item por serial, MAC ou ICCID.

### Correções de UI/UX previstas

- Uma só aplicação com navegação lateral por categoria, busca de módulos e lateral recolhível.
- A cidade em operação fica sempre visível no topo e a troca é explícita.
- Mesas de bipe com foco preso no campo, som e cor por resultado e contador grande. Confirmação com Ctrl+Enter.
- Mensagens de erro em português claro, sem códigos (`OTHER_LOCATION`, etc.).
- Listas com busca, filtros e estados vazios explicativos. Layout que funciona no celular.

## Fases

- [x] **0. Base:** renomear para ERP; pessoas/setores/cidades/funções; sessões; catálogo de módulos e `/api/contexto`; layout com navegação modular; Comercial vira módulo.
- [x] **1. Estoque:** materiais, roteadores (PWA + OCR + revisão + lotes + balcão), chips, remessas, rastreio, visão geral.
- [x] **2. Workspace:** tickets, tarefas, calendário, plantão (+ TV), técnicos/ponto, avisos, links, painel.
- [x] **3. NOC/FTTH:** monitor ICMP + topologia + TVs, PON/CTO.
- [x] **4. Frota e wiki:** rastreador STC + POPs + notificações, wiki, assistente ERP.
- [x] **5. Deploy** na VM 177.72.80.11 em `erp.newlifefibra.com.br` (rede `newlife-erp-edge`, NPM), removendo o `newlife-comercial`.

Os fontes de referência ficam em `/home/bruno/projects/newlife_estoque` e no clone de `brunoavila55/projetos_tiiv`.

## Registro de implementação

### Fase 1 — Estoque (2026-11-27)

- Backend em `backend/internal/estoque`: `move()` é o único caminho de mudança de custódia. O gatilho `check_stock_item_custody` confere no commit que o detentor é o destino do último movimento.
- **Coleta:** POST multipart idempotente por `client_id`. A foto vai para `DATA_DIR/capturas/AAAA/MM` com gravação atômica.
- **OCR:** worker com fila no próprio `captures` (até 3 tentativas). Usa o Tesseract da imagem `alpine` da API. Sem Tesseract instalado, a foto vai direto para revisão manual.
- **Melhorias sobre o sistema antigo:**
  - Roteador recebido pode voltar a campo: a revisão pede confirmação com justificativa.
  - O bipe no balcão já recebe, com a inspeção padrão; exceções são ajustadas com um clique.
  - Conferência aberta do técnico é retomada em vez de dar erro.
  - "Receber sem lote".
  - Materiais com saldo por cidade e transferência.
  - O estoquista gerencia os técnicos da cidade em `/estoque/equipe`.
- **PWA** (`vite-plugin-pwa`): a coleta abre sem internet com a sessão guardada por 24 h. A fila de fotos fica no IndexedDB (`modules/estoque/queue.ts`), e a foto é reduzida a 2400 px em JPEG antes de entrar na fila.
- **Leitura de código no aparelho:** só `BarcodeDetector` (Chrome Android). Sem ZXing; nos demais aparelhos o técnico digita o código se quiser.

### Fase 2 — Workspace (2026-11-27)

- Pacote `backend/internal/workspace`, com dados sempre do setor em vista (`P.Setor`).
- **Tickets:** abertos sem login (`/api/publico/*`, limitados por IP) e pedidos de criação de plano. O nome do plano segue o padrão do sistema de cobrança, usando a sigla da cidade (`cities.abbreviation`). O setor que recebe os pedidos é marcado com `sectors.receives_plans`. Resgatar um ticket cria uma tarefa e exige Tarefas liberado para escrita.
- **Plantão:** mesmas regras do TIIV.
  - Interno: manhã e tarde.
  - Noturno e domingo: por cidade, agora ligados à tabela `cities`.
  - Feriados: nacionais, Sexta-feira Santa e 20/09.
  - Rodízio e folga. Conflitos são checados com lock por setor.
  - A tela mostra o resumo de hoje, as próximas trocas e os dias sem cobertura (30 dias).
- **Calendário:** recorrência semanal e mensal, expandida no servidor.
- **Técnicos externos:** entrada e saída, atividades, horas por período e CSV gerado no navegador.
- **Avisos** são publicados e editados no próprio painel. O painel (`/api/painel`) junta tarefas, tickets, plantão, agenda, técnicos presentes, estoque e orçamentos.
- **Pendente para a fase 3:** modo TV (telas com chave), monitor e PON (inclusive a consulta de PON na tela de acesso), e tickets de queda gerados pelo monitor.

### Fase 3 — Monitor, TV e PON (2026-11-27)

- **Coletor** (`internal/monitor/coletor.go`), seguindo a especificação do TIIV:
  - Ping ICMP sem privilégio (precisa do sysctl `net.ipv4.ping_group_range` no container). Intervalo de 15 s e tempo limite de 3 s.
  - Estado: 3 falhas derrubam e 2 sucessos recuperam; latência alta conta 3/2.
  - Retenção de 30 dias. Coletor sem permissão de ping não grava nada.
- **Atendimentos:** um ticket por equipamento acumula as quedas (`drop_count`) enquanto o ticket está aberto ou a tarefa resgatada não foi concluída. Se o setor de destino não aceita tickets, as quedas ficam pendentes até ele voltar. A manutenção suspende tickets sem parar a coleta.
- **Senhas** cifradas com AES-GCM usando `MONITOR_KEY`, com o id do equipamento como dado associado. Revelar a senha é auditado.
- **Mapas:** um pai por nó em cada mapa, sem ciclos. Enlaces adicionais desenham anéis. O layout é calculado no navegador (`Topology.tsx`) e tem busca, zoom, recolher ramos e caminho até a raiz.
- **Modo TV:** `/tv/:tela` com a sessão ou `/tv/tela?chave=` sem login (chave com hash SHA-256, revogável). As telas são painel do NOC, problemas, topologia (com rotação) e plantão, e nunca mostram credenciais.
- **PON:** OLTs por cidade, slots e portas, CTOs em `text[]` com índice GIN, importação de CSV com prévia e consulta pública de CTO na tela de acesso.

### Fase 4 — Rastreador, wiki e IA (2026-11-27)

- **Rastreador:** o cliente STC, o coletor e a detecção de visitas foram portados do TIIV (`internal/rastreador`), junto com os testes dele.
  - Sem PostGIS: coordenadas em `float8`, distância por `haversine_m()` no SQL e em Go. O banco continua no `postgres:17-alpine`.
  - Coleta só com `TRACKER_COLLECT=true`, em um único ambiente.
  - Mapa de fundo opcional (`scripts/rastreador-mapa.sh`, servido de `DATA_DIR/rastreador/rs.pmtiles`), com MapLibre e PMTiles. As fontes e sprites ficam em `frontend/public/rastreador`.
- **Notificações:** chegadas e saídas nos POPs, com sino no topo e contador de não lidas por pessoa.
- **Wiki:** árvore de páginas em Markdown (sanitizado com DOMPurify), com revisões e escopo setor ou compartilhado (`wiki_visible`). O admin marca quais páginas entram no tira-dúvidas.
- **Tira-dúvidas** (módulo `tira_duvidas`):
  - Responde com os procedimentos (com revisões e restauração) e as páginas marcadas. A busca é full-text em português com `pg_trgm`.
  - Usa a Workers AI (Qwen3) com cota diária de neurons e limite por IP ou pessoa.
  - Fica na tela de acesso, sem login, e no painel.
- **Assistente ERP:** importação do Confluence portada do TIIV (concessão no banco, 24 h ou 1 h após erro) e resposta com o modelo de visão da Workers AI, citando fontes e mostrando as capturas.
- **Rádio:** tocador da Radio Browser no topo (hls.js carregado sob demanda).
- **Tema escuro:** claro, escuro ou do sistema, no menu do perfil. As cores do CSS viraram variáveis e o escuro tem paleta própria; o tema é aplicado no `<head>` para não piscar.

### Fase 5 — Deploy (2026-11-28)

- No ar em https://erp.newlifefibra.com.br: VM .11, `/srv/newlife_erp` (clone do GitHub), rede `newlife-erp-edge` e proxy host no NPM com Let's Encrypt, Force SSL, HTTP/2 e limite de upload de 25 MB.
- O `newlife-comercial` e o estoque antigo (`newlife-retiradas`) foram desligados com `docker compose down`, sem `-v`. Os volumes `newlife-comercial_pgdata`, `newlife-retiradas_postgres-data` e `newlife-retiradas_seaweed-data` continuam na VM até alguém decidir apagá-los.
