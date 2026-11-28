-- Estoque: itens serializados (roteadores e chips) com um razão único de
-- custódia, coletas por foto com OCR, lotes de devolução, conferência no
-- balcão, chips MVNO, remessas entre cidades e materiais sem serial.
--
-- Regra central: cada item está em exatamente um lugar (estoque de uma
-- cidade, um técnico ou uma remessa em trânsito) e só muda de lugar por um
-- movimento gravado na mesma transação. Movimentos nunca são alterados.

create table stock_shipments (
  id            bigserial primary key,
  number        bigint generated always as identity unique,
  from_city_id  bigint not null references cities(id),
  to_city_id    bigint not null references cities(id),
  sender_id     bigint not null references users(id),
  notes         text not null default '',
  client_key    uuid unique,
  created_at    timestamptz not null default now(),
  check (from_city_id <> to_city_id)
);

create table stock_items (
  id              bigserial primary key,
  kind            text not null check (kind in ('roteador', 'chip')),
  -- Identificadores principais já normalizados (busca rápida).
  serial          text,
  mac             text check (mac is null or mac ~ '^[0-9A-F]{12}$'),
  iccid           text check (iccid is null or iccid ~ '^[0-9]{19,20}$'),
  model           text not null default '',
  manufacturer    text not null default '',
  -- Dados informativos da operadora (chips), vindos da planilha.
  carrier         text not null default '',
  mvno_display    text not null default '',
  operator_status text not null default '',
  subscriber      text not null default '',
  -- Detentor atual: exatamente um.
  city_id         bigint references cities(id),
  technician_id   bigint references users(id),
  shipment_id     bigint references stock_shipments(id),
  holder_since    timestamptz not null default now(),
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now(),
  check (num_nonnulls(city_id, technician_id, shipment_id) = 1),
  check (kind <> 'chip' or iccid is not null)
);
create unique index stock_items_iccid_key on stock_items (iccid) where iccid is not null;
create index stock_items_iccid19_idx on stock_items (left(iccid, 19)) where iccid is not null;
create index stock_items_city_idx on stock_items (city_id, kind) where city_id is not null;
create index stock_items_tech_idx on stock_items (technician_id, kind) where technician_id is not null;
create index stock_items_shipment_idx on stock_items (shipment_id) where shipment_id is not null;

-- Todos os identificadores conhecidos de um item (serial, MACs, código de
-- barras). A busca não é única de propósito: códigos legados repetidos são
-- detectados como ambiguidade e tratados por um humano.
create table stock_identifiers (
  item_id    bigint not null references stock_items(id),
  kind       text not null check (kind in ('SERIAL', 'MAC', 'BARCODE', 'ICCID')),
  value      text not null check (length(value) between 1 and 128),
  raw_value  text not null,
  created_by bigint references users(id),
  created_at timestamptz not null default now(),
  primary key (item_id, kind, value)
);
create index stock_identifiers_lookup_idx on stock_identifiers (value, kind);

-- Razão de custódia (append-only).
create table stock_movements (
  id                bigserial primary key,
  item_id           bigint not null references stock_items(id),
  type              text not null check (type in (
                      'COLETA',          -- foto validada: item passa ao técnico
                      'RECEBIMENTO',     -- conferido no balcão: técnico → estoque
                      'ENTREGA',         -- estoque → técnico (chips)
                      'DEVOLUCAO',       -- técnico → estoque (chips)
                      'IMPORTACAO',      -- chip importado da planilha
                      'ENVIO',           -- estoque → remessa
                      'CHEGADA',         -- remessa → estoque do destino
                      'RETORNO',         -- remessa → estoque da origem
                      'AJUSTE')),        -- correção administrativa com justificativa
  from_city_id      bigint references cities(id),
  from_technician_id bigint references users(id),
  from_shipment_id  bigint references stock_shipments(id),
  to_city_id        bigint references cities(id),
  to_technician_id  bigint references users(id),
  to_shipment_id    bigint references stock_shipments(id),
  ref_type          text not null default '',
  ref_id            bigint,
  notes             text not null default '',
  actor_id          bigint not null references users(id),
  created_at        timestamptz not null default now(),
  check (num_nonnulls(to_city_id, to_technician_id, to_shipment_id) = 1),
  check (num_nonnulls(from_city_id, from_technician_id, from_shipment_id) <= 1)
);
create index stock_movements_item_idx on stock_movements (item_id, id desc);
create index stock_movements_ref_idx on stock_movements (ref_type, ref_id);
create index stock_movements_from_tech_idx on stock_movements (from_technician_id, created_at desc) where from_technician_id is not null;
create trigger protect_stock_movements before update or delete or truncate on stock_movements
  for each statement execute function reject_history_change();

-- A custódia materializada no item precisa ser o destino do último movimento.
create function check_stock_item_custody() returns trigger language plpgsql as $$
declare
  it stock_items%rowtype;
  last stock_movements%rowtype;
begin
  -- Relê a linha: com a verificação adiada, NEW pode estar desatualizado
  -- (item criado e movido na mesma transação).
  select * into strict it from stock_items where id = new.id;
  select * into last from stock_movements where item_id = it.id order by id desc limit 1;
  if last.id is null or (it.city_id, it.technician_id, it.shipment_id)
      is distinct from (last.to_city_id, last.to_technician_id, last.to_shipment_id) then
    raise exception 'A custódia do item % precisa corresponder ao último movimento', it.id;
  end if;
  return null;
end;
$$;
create constraint trigger stock_item_custody after insert or update on stock_items
  deferrable initially deferred for each row execute function check_stock_item_custody();

-- ---------- Coletas (fotos de etiqueta) ----------

create table captures (
  id               bigserial primary key,
  client_id        uuid not null,
  technician_id    bigint not null references users(id),
  city_id          bigint references cities(id),
  status           text not null default 'OCR_PENDENTE' check (status in (
                     'OCR_PENDENTE', 'OCR_PROCESSANDO', 'REVISAR', 'OCR_FALHOU', 'IDENTIFICADA', 'DESCARTADA')),
  photo_path       text not null,
  content_type     text not null,
  sha256           text not null,
  bytes            int not null check (bytes between 1 and 12582912),
  captured_at      timestamptz not null,
  received_at      timestamptz not null default now(),
  typed_code       text not null default '',   -- digitado ou lido no aparelho
  barcode_code     text not null default '',
  service_order    text not null default '',
  reported_model   text not null default '',
  condition        text not null default '',
  accessories      text[] not null default '{}',
  tech_notes       text not null default '',
  item_id          bigint references stock_items(id),
  review_issue     text not null default '',
  reviewed_by      bigint references users(id),
  reviewed_at      timestamptz,
  ocr_attempts     int not null default 0,
  ocr_next_at      timestamptz not null default now(),
  ocr_locked_at    timestamptz,
  unique (technician_id, client_id),
  check ((status = 'IDENTIFICADA') = (item_id is not null))
);
create index captures_status_idx on captures (status, received_at desc);
create index captures_tech_idx on captures (technician_id, received_at desc);
create index captures_ocr_queue_idx on captures (ocr_next_at) where status = 'OCR_PENDENTE';

create table ocr_results (
  id          bigserial primary key,
  capture_id  bigint not null references captures(id),
  ok          boolean not null,
  engine      text not null,
  raw_text    text not null default '',
  suggestions jsonb not null default '[]',
  warnings    jsonb not null default '[]',
  error       text not null default '',
  created_at  timestamptz not null default now()
);
create index ocr_results_capture_idx on ocr_results (capture_id, id desc);
create trigger protect_ocr_results before update or delete or truncate on ocr_results
  for each statement execute function reject_history_change();

-- ---------- Lotes de devolução e conferência no balcão ----------

create table receipts (
  id             bigserial primary key,
  technician_id  bigint not null references users(id),
  city_id        bigint not null references cities(id),
  clerk_id       bigint not null references users(id),
  batch_id       bigint,
  opened_at      timestamptz not null default now(),
  closed_at      timestamptz,
  closing_reason text not null default ''
);
create index receipts_city_idx on receipts (city_id, opened_at desc);
create index receipts_tech_idx on receipts (technician_id, opened_at desc);
create unique index receipts_open_tech_idx on receipts (technician_id) where closed_at is null;

create table delivery_batches (
  id            bigserial primary key,
  number        bigint generated always as identity unique,
  technician_id bigint not null references users(id),
  city_id       bigint not null references cities(id),
  status        text not null default 'ENVIADO' check (status in ('ENVIADO', 'CONFERINDO', 'ENCERRADO', 'CANCELADO')),
  notes         text not null default '',
  receipt_id    bigint unique references receipts(id),
  client_key    uuid,
  created_at    timestamptz not null default now(),
  finished_at   timestamptz,
  unique (technician_id, client_key)
);
create index delivery_batches_status_idx on delivery_batches (city_id, status, created_at);
alter table receipts add foreign key (batch_id) references delivery_batches(id);

create table delivery_batch_items (
  batch_id   bigint not null references delivery_batches(id),
  item_id    bigint references stock_items(id),
  capture_id bigint references captures(id),
  active     boolean not null default true,
  check (num_nonnulls(item_id, capture_id) = 1)
);
create unique index delivery_batch_items_item_idx on delivery_batch_items (item_id) where active and item_id is not null;
create unique index delivery_batch_items_capture_idx on delivery_batch_items (capture_id) where active and capture_id is not null;
create index delivery_batch_items_batch_idx on delivery_batch_items (batch_id);

-- Itens previstos na conferência; confirmed_at marca o recebimento.
create table receipt_items (
  receipt_id   bigint not null references receipts(id),
  item_id      bigint not null references stock_items(id),
  expected     boolean not null default true,   -- false: incluído fora do lote
  confirmed_at timestamptz,
  inspection   jsonb not null default '{}',
  primary key (receipt_id, item_id)
);

-- Cada leitura do bipe (append-only), para o histórico de ocorrências.
create table receipt_scans (
  id         bigserial primary key,
  receipt_id bigint not null references receipts(id),
  value      text not null,
  result     text not null check (result in (
               'RECEBIDO', 'REPETIDO', 'FORA_DO_LOTE', 'DESCONHECIDO', 'AMBIGUO',
               'OUTRO_TECNICO', 'JA_NO_ESTOQUE', 'IDENTIFICADO_PELA_FOTO')),
  item_id    bigint references stock_items(id),
  resolved   boolean not null default false,
  created_at timestamptz not null default now()
);
create index receipt_scans_receipt_idx on receipt_scans (receipt_id, id desc);

-- ---------- Chips: importações e entregas ----------

create table sim_imports (
  id         bigserial primary key,
  city_id    bigint not null references cities(id),
  actor_id   bigint not null references users(id),
  file_name  text not null,
  summary    jsonb not null,
  client_key uuid unique,
  created_at timestamptz not null default now()
);

-- Entrega (estoque → técnico) ou devolução (técnico → estoque) de chips.
create table sim_transfers (
  id            bigserial primary key,
  number        bigint generated always as identity unique,
  kind          text not null check (kind in ('ENTREGA', 'DEVOLUCAO')),
  city_id       bigint not null references cities(id),
  technician_id bigint not null references users(id),
  clerk_id      bigint not null references users(id),
  notes         text not null default '',
  client_key    uuid unique,
  created_at    timestamptz not null default now()
);
create index sim_transfers_city_idx on sim_transfers (city_id, created_at desc);

-- Conferências no destino e retornos à origem de uma remessa.
create table shipment_events (
  id          bigserial primary key,
  shipment_id bigint not null references stock_shipments(id),
  kind        text not null check (kind in ('CHEGADA', 'RETORNO')),
  city_id     bigint not null references cities(id),
  actor_id    bigint not null references users(id),
  notes       text not null default '',
  client_key  uuid unique,
  created_at  timestamptz not null default now(),
  check (kind <> 'RETORNO' or notes <> '')
);

create trigger protect_stock_shipments before delete or truncate on stock_shipments
  for each statement execute function reject_history_change();
create trigger protect_shipment_events before update or delete or truncate on shipment_events
  for each statement execute function reject_history_change();
create trigger protect_sim_transfers before update or delete or truncate on sim_transfers
  for each statement execute function reject_history_change();
create trigger protect_sim_imports before delete or truncate on sim_imports
  for each statement execute function reject_history_change();
create trigger protect_receipt_scans before delete or truncate on receipt_scans
  for each statement execute function reject_history_change();

-- ---------- Materiais sem serial (saldo por cidade) ----------

create table materials (
  id          bigserial primary key,
  name        text not null unique check (length(btrim(name)) between 1 and 120),
  unit        text not null default 'un',
  category    text not null default 'Geral',
  min_stock   int not null default 0 check (min_stock >= 0),
  active      boolean not null default true,
  created_at  timestamptz not null default now()
);

create table material_balances (
  material_id bigint not null references materials(id),
  city_id     bigint not null references cities(id),
  quantity    int not null default 0 check (quantity >= 0),
  primary key (material_id, city_id)
);

create table material_movements (
  id            bigserial primary key,
  material_id   bigint not null references materials(id),
  city_id       bigint not null references cities(id),
  type          text not null check (type in ('ENTRADA', 'SAIDA', 'AJUSTE', 'TRANSFERENCIA_SAIDA', 'TRANSFERENCIA_ENTRADA')),
  quantity      int not null,
  balance_after int not null check (balance_after >= 0),
  technician_id bigint references users(id),
  reason        text not null default '',
  actor_id      bigint not null references users(id),
  created_at    timestamptz not null default now()
);
create index material_movements_idx on material_movements (material_id, city_id, id desc);
create index material_movements_city_idx on material_movements (city_id, created_at desc);
create trigger protect_material_movements before update or delete or truncate on material_movements
  for each statement execute function reject_history_change();
