# New Life ERP

Sistema único da New Life Fibra, no ar em **https://erp.newlifefibra.com.br**.
Substitui três sistemas: o comercial (orçamentos), o
[newlife_estoque](https://github.com/brunoavila55/newlife_estoque) e o projetos_tiiv
(rotina das equipes, monitor, rastreador, wiki e IA). O plano e o registro de
cada fase ficam em [docs/plano-erp.md](docs/plano-erp.md). Orientação para
agentes de código: [AGENTS.md](AGENTS.md).

Stack: **Go 1.26** (API, `net/http` + pgx) · **React 19** (Vite + TypeScript, PWA) ·
**PostgreSQL 17** · Docker Compose · Tesseract (OCR local das etiquetas) ·
MapLibre + PMTiles (mapa do rastreador) · Workers AI da Cloudflare (tira-dúvidas e Assistente ERP).

## Acesso

- **Login e senha** para todos. A sessão fica num cookie HttpOnly e vence após 7 dias sem uso (30 dias no máximo). Trocar a senha encerra as outras sessões.
- **Papel:** `superadmin` (todos os setores), `admin` (o próprio setor) ou `usuario`.
- **Funções** liberam telas dentro dos módulos: vendedor, gerente comercial, técnico de campo e estoquista.
- **Setores:** o superadmin liga e desliga módulos por setor (ou deixa em somente leitura) em *Setores e módulos*.
- **Cidades:** o estoque é separado por cidade. Técnicos e estoquistas operam a própria cidade; admins escolhem no topo da tela.

## Módulos

| Grupo | Módulo | O que faz |
|---|---|---|
| Painel | Painel | Avisos, tarefas, tickets, plantão do dia, agenda, estoque e orçamentos de quem está logado. |
| Painel | Rádio | Rádio online no topo da tela (Radio Browser). |
| Comercial | Orçamentos | Cálculo da fatura e pró-rata, PDF, dashboard do gerente e catálogo (tipos de venda, produtos, linhas, encargos e campos do cliente). |
| Estoque | Estoque | Coleta por foto no celular (offline), OCR e revisão, lotes, conferência por bipe no balcão com comprovante pelo WhatsApp, chips MVNO (importação do .xlsx), remessas entre cidades, materiais e rastreio. |
| Rotina | Tarefas e tickets | Tarefas com comentários. Tickets e pedidos de plano abertos sem login, que viram tarefa ao serem resgatados. |
| Rotina | Calendário e plantão | Eventos com recorrência. Plantão interno aos domingos e feriados, com rodízio e folgas, e plantão noturno e de domingo dos técnicos externos por cidade. |
| Rotina | Técnicos e links | Entrada e saída de técnicos externos, horas por técnico e links úteis do setor. |
| Rede | Monitor | Ping dos equipamentos, problemas, topologia, senhas guardadas cifradas, fotos, backup de configuração, manutenção e ticket automático por equipamento. |
| Rede | Modo TV | Tela de parede com problemas, topologia, avisos e plantão, por login ou por link com chave. |
| Rede | PON | OLTs, placas e portas com as CTOs (importação de CSV) e consulta pública de CTO. |
| Frota | Rastreador | Posições da STC, trilha e km do dia, visitas aos POPs e notificações de chegada e saída. |
| Conhecimento | Wiki | Páginas em Markdown por setor, com árvore e revisões. |
| Conhecimento | Tira-dúvidas | Respostas com IA a partir dos procedimentos e das páginas da wiki marcadas. Fica também na tela de acesso, sem login. |
| Conhecimento | Assistente ERP | Perguntas sobre o MK, respondidas com a documentação importada do Confluence, com fontes e capturas de tela. |
| Configurações | Configurações | Pessoas, setores e módulos, cidades e integração MK. |

Tema claro, escuro ou do sistema, no menu do perfil.

## Estoque: regras

- Cada item (roteador ou chip) está em um único lugar: estoque de uma cidade, com um técnico ou em trânsito numa remessa.
- O item só muda de lugar por movimento gravado. O histórico não pode ser alterado nem apagado.
- **Foto, OCR e lote não transferem custódia.** O roteador passa a constar com o técnico quando a revisão confirma serial e MAC. Ele só sai do técnico quando o estoque bipa no balcão.
- **Conferência:** o bipe de um item previsto já recebe, com fonte, cabos e estado bom; exceções são ajustadas na lista. O que não foi bipado continua com o técnico. Pendências exigem justificativa para encerrar.
- **Entregas de chips e remessas** são tudo ou nada. Repetir o envio (rede caiu) não duplica nada.

## Desenvolvimento

```bash
# banco
podman run -d --name nlc-pg -p 127.0.0.1:5432:5432 -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=erp postgres:17-alpine

# api (migrations rodam sozinhas ao subir)
cd backend
DATABASE_URL='postgres://postgres:pw@localhost:5432/erp?sslmode=disable' \
ADMIN_LOGIN=admin ADMIN_PASSWORD=trocar123 COOKIE_SECURE=false DATA_DIR=./.data \
HTTP_PORT=18081 go run ./cmd/api
go test ./...

# web (proxy de /api para localhost:18081)
cd frontend && npm install && npm run dev
npx tsc -b   # checagem de tipos
```

## Configuração

Tudo por variável de ambiente; veja [.env.example](.env.example). Obrigatórias: `POSTGRES_PASSWORD`, `ADMIN_PASSWORD` (só cria o primeiro superadmin) e `MONITOR_KEY` (32 bytes em hex, cifra as senhas do monitor; não troque depois de cadastrar senhas).

As integrações são opcionais e ficam desligadas sem credenciais:

| Integração | Variáveis |
|---|---|
| Rastreador (STC) | `TRACKER_COLLECT=true` em **um** ambiente só, `STC_USER`, `STC_PASSWORD`, `STC_CLIENT`. O mapa de fundo é gerado com `scripts/rastreador-mapa.sh` e servido de `DATA_DIR/rastreador/rs.pmtiles`. |
| Workers AI | `CF_ACCOUNT_ID`, `CF_API_TOKEN`, `CF_AI_MODEL`, `ASSISTENTE_NEURONS_DIA` (cota diária). |
| Assistente ERP | `ERP_IMPORTAR=true`, `CONFLUENCE_URL`, `CONFLUENCE_ESPACO`, `CONFLUENCE_EMAIL`, `CONFLUENCE_API_TOKEN`, `CONFLUENCE_CLOUD_ID`, `ERP_AI_MODEL`. |

## Deploy (VM 177.72.80.11)

Código em `/srv/newlife_erp`, um clone deste repositório (`main`). Nenhuma porta é publicada no host: o `nginx-proxy-manager` da VM alcança `newlife-erp-web:80` pela rede `newlife-erp-edge`.

```bash
cd /srv/newlife_erp
cp .env.example .env   # preencher (primeira vez): POSTGRES_PASSWORD e ADMIN_PASSWORD
docker compose build
docker compose up -d
docker network connect newlife-erp-edge nginx-proxy-manager   # só na primeira vez
```

Atualizar depois de um push:

```bash
cd /srv/newlife_erp && git pull && nice -n 15 docker compose build && docker compose up -d
```

No nginx-proxy-manager, crie o *Proxy Host* `erp.newlifefibra.com.br` → `http://newlife-erp-web:80`, com SSL Let's Encrypt, *Force SSL*, HTTP/2 e `client_max_body_size 25m;` em *Advanced* (fotos e planilhas). O DNS precisa apontar para a VM antes. As fotos das coletas ficam no volume `files` e o banco no volume `pgdata`. O container da API recebe `net.ipv4.ping_group_range` para o monitor pingar sem root.

Backup:

```bash
docker exec newlife-erp-postgres pg_dump -U erp erp | gzip > erp-$(date +%F).sql.gz
docker run --rm -v newlife-erp_files:/data -v "$PWD":/out alpine tar czf /out/erp-fotos-$(date +%F).tgz -C /data .
```

## Integração MK Solutions

Preparada e **desligada**. Orçamentos aprovados viram eventos em `erp_outbox`, e a autenticação no MK já funciona (*Integração MK*). Falta mapear o cadastro de cliente/contrato e implementar `PushApprovedQuote` em `backend/internal/erp/mk.go`.
