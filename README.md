# New Life ERP

Sistema único da New Life Fibra em `erp.newlifefibra.com.br`. Junta o comercial
(orçamentos), o estoque (roteadores, chips, remessas e materiais) e, em
seguida, os módulos do TIIV. O plano e o andamento ficam em
[docs/plano-erp.md](docs/plano-erp.md).

Stack: **Go** (API, `net/http` + pgx) · **React** (Vite + TypeScript, PWA) ·
**PostgreSQL 17** · Docker Compose · Tesseract (OCR local das etiquetas).

## Acesso

- **Login e senha** para todos. A sessão fica num cookie HttpOnly e vence após 7 dias sem uso (30 dias no máximo). Trocar a senha encerra as outras sessões.
- **Papel:** `superadmin` (todos os setores), `admin` (o próprio setor) ou `usuario`.
- **Funções** liberam telas dentro dos módulos: vendedor, gerente comercial, técnico de campo e estoquista.
- **Setores:** o superadmin liga e desliga módulos por setor (ou deixa em somente leitura) em *Setores e módulos*.
- **Cidades:** o estoque é separado por cidade. Técnicos e estoquistas operam a própria cidade; admins escolhem no topo da tela.

## Módulos prontos

| Módulo | O que faz |
|---|---|
| Comercial | Orçamentos de venda com cálculo da fatura e pró-rata, PDF, dashboard do gerente e catálogo (tipos de venda, produtos, linhas, encargos e campos do cliente). |
| Estoque | Coleta por foto no celular (offline), OCR e revisão, lotes, conferência por bipe no balcão com comprovante pelo WhatsApp, chips MVNO (importação do .xlsx, entrega e devolução), remessas entre cidades, materiais e rastreio. |
| Configurações | Pessoas, setores e módulos, cidades e integração MK. |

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
```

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

No nginx-proxy-manager, crie o *Proxy Host* `erp.newlifefibra.com.br` → `http://newlife-erp-web:80`, com SSL Let's Encrypt, *Force SSL*, HTTP/2 e `client_max_body_size 25m;` em *Advanced* (fotos e planilhas). O DNS precisa apontar para a VM antes. As fotos das coletas ficam no volume `files` e o banco no volume `pgdata`.

Backup:

```bash
docker exec newlife-erp-postgres pg_dump -U erp erp | gzip > erp-$(date +%F).sql.gz
docker run --rm -v newlife-erp_files:/data -v "$PWD":/out alpine tar czf /out/erp-fotos-$(date +%F).tgz -C /data .
```

## Integração MK Solutions

Preparada e **desligada**. Orçamentos aprovados viram eventos em `erp_outbox`, e a autenticação no MK já funciona (*Integração MK*). Falta mapear o cadastro de cliente/contrato e implementar `PushApprovedQuote` em `backend/internal/erp/mk.go`.
