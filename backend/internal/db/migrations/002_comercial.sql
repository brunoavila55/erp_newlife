-- Valores monetários em centavos (bigint); percentuais em pontos-base (1% = 100).

-- Permissão de desconto de cada vendedor (o gerente escolhe quem pode).
create table comercial_sellers (
  user_id         bigint primary key references users(id) on delete cascade,
  can_discount    boolean not null default false,
  max_discount_bp int not null default 0 check (max_discount_bp between 0 and 10000)
);

create table customer_fields (
  id            bigserial primary key,
  customer_type text not null check (customer_type in ('pf', 'pj')),
  field_key     text not null,
  label         text not null,
  field_type    text not null default 'text'
                check (field_type in ('text', 'textarea', 'number', 'email', 'phone', 'cpf', 'cnpj', 'cep', 'date', 'select')),
  options       jsonb not null default '[]',
  required      boolean not null default false,
  position      int not null default 0,
  active        boolean not null default true,
  unique (customer_type, field_key)
);

create table sale_types (
  id                     bigserial primary key,
  name                   text not null,
  description            text not null default '',
  active                 boolean not null default true,
  fidelity_months        int,
  fidelity_penalty_cents bigint,
  fidelity_notes         text not null default '',
  mk_code                text not null default '',
  position               int not null default 0,
  created_at             timestamptz not null default now()
);

create table products (
  id                     bigserial primary key,
  sale_type_id           bigint not null references sale_types(id) on delete cascade,
  name                   text not null,
  description            text not null default '',
  kind                   text not null check (kind in ('line', 'quantity', 'single', 'multi', 'boolean')),
  customer_type          text not null default 'ambos' check (customer_type in ('ambos', 'pf', 'pj')),
  required               boolean not null default false,
  min_qty                int not null default 0,
  max_qty                int not null default 0,
  included_qty           int not null default 0,
  price_pf_monthly_cents bigint not null default 0,
  price_pj_monthly_cents bigint not null default 0,
  price_pf_once_cents    bigint not null default 0,
  price_pj_once_cents    bigint not null default 0,
  mk_code                text not null default '',
  position               int not null default 0,
  active                 boolean not null default true
);
create index on products (sale_type_id);

create table product_options (
  id                     bigserial primary key,
  product_id             bigint not null references products(id) on delete cascade,
  name                   text not null,
  price_pf_monthly_cents bigint not null default 0,
  price_pj_monthly_cents bigint not null default 0,
  price_pf_once_cents    bigint not null default 0,
  price_pj_once_cents    bigint not null default 0,
  mk_code                text not null default '',
  position               int not null default 0,
  active                 boolean not null default true
);
create index on product_options (product_id);

-- Impostos, taxas e encargos. Só aparecem no orçamento se cadastrados e ativos.
create table charges (
  id            bigserial primary key,
  name          text not null,
  kind          text not null check (kind in ('percent', 'fixed')),
  base          text not null check (base in ('monthly', 'once')),
  value         bigint not null check (value >= 0),
  customer_type text not null default 'ambos' check (customer_type in ('ambos', 'pf', 'pj')),
  sale_type_id  bigint references sale_types(id) on delete cascade,
  position      int not null default 0,
  active        boolean not null default true
);

create table quotes (
  id                     bigserial primary key,
  code                   text unique,
  seller_id              bigint not null references users(id),
  sale_type_id           bigint not null references sale_types(id),
  customer_type          text not null check (customer_type in ('pf', 'pj')),
  customer_name          text not null default '',
  customer_doc           text not null default '',
  customer_data          jsonb not null default '{}',
  status                 text not null default 'rascunho'
                         check (status in ('rascunho', 'enviado', 'aprovado', 'perdido')),
  selections             jsonb not null default '[]',
  calc                   jsonb not null default '{}',
  discount_bp            int not null default 0,
  subtotal_monthly_cents bigint not null default 0,
  discount_cents         bigint not null default 0,
  total_monthly_cents    bigint not null default 0,
  total_once_cents       bigint not null default 0,
  first_invoice_cents    bigint not null default 0,
  activation_date        date,
  due_day                int,
  notes                  text not null default '',
  lost_reason            text not null default '',
  valid_until            date,
  created_at             timestamptz not null default now(),
  updated_at             timestamptz not null default now(),
  sent_at                timestamptz,
  closed_at              timestamptz
);
create index on quotes (seller_id, created_at);
create index on quotes (status, closed_at);
create index on quotes (created_at);

create table phone_lines (
  id             bigserial primary key,
  number         text not null unique,
  area           text not null default '',
  notes          text not null default '',
  status         text not null default 'disponivel'
                 check (status in ('disponivel', 'reservado', 'vendido', 'inativo')),
  quote_id       bigint references quotes(id) on delete set null,
  reserved_until timestamptz,
  created_at     timestamptz not null default now()
);
create index on phone_lines (status);
create index on phone_lines (quote_id);

-- Fila de eventos para o ERP (MK). Um orçamento aprovado gera um evento; o
-- worker só consome quando a integração estiver habilitada.
create table erp_outbox (
  id           bigserial primary key,
  quote_id     bigint not null references quotes(id) on delete cascade,
  provider     text not null,
  event        text not null,
  payload      jsonb not null,
  status       text not null default 'pendente' check (status in ('pendente', 'enviado', 'erro')),
  attempts     int not null default 0,
  last_error   text not null default '',
  external_ref text not null default '',
  created_at   timestamptz not null default now(),
  processed_at timestamptz
);
create index on erp_outbox (status);
