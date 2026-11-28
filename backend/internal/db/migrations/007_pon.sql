-- Portas PON / CTOs (vindo do TIIV): ocupação das portas da OLT e viabilidade
-- por CTO. No ERP cada OLT pertence a uma cidade.

create table pon_olts (
  id         bigserial primary key,
  name       text not null unique check (length(btrim(name)) between 1 and 80),
  city_id    bigint references cities(id),
  created_at timestamptz not null default now()
);

create table pon_slots (
  id         bigserial primary key,
  olt_id     bigint not null references pon_olts(id) on delete cascade,
  number     int not null check (number between 1 and 64),
  name       text not null default '',
  unique (olt_id, number)
);

create table pon_ports (
  id         bigserial primary key,
  slot_id    bigint not null references pon_slots(id) on delete cascade,
  port       int not null check (port between 1 and 64),
  capacity   int not null default 128 check (capacity > 0),
  clients    int not null default 0,
  ctos       text[] not null default '{}',
  notes      text not null default '',
  updated_at timestamptz not null default now(),
  unique (slot_id, port),
  check (clients between 0 and capacity)
);
create index pon_ports_ctos_idx on pon_ports using gin (ctos);
