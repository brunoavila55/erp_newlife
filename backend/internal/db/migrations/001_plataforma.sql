-- Plataforma: setores, cidades, pessoas, sessões, módulos por setor e auditoria.

create extension if not exists unaccent;

-- unaccent() não é IMMUTABLE; este wrapper permite usá-lo em índices de busca.
create or replace function busca_normalizada(t text) returns text
  language sql immutable parallel safe
  as $$ select lower(public.unaccent('public.unaccent'::regdictionary, coalesce(t, ''))) $$;

create table sectors (
  id              bigserial primary key,
  name            text not null unique check (length(btrim(name)) between 1 and 80),
  accepts_tickets boolean not null default false,
  created_at      timestamptz not null default now()
);

create table cities (
  id         bigserial primary key,
  name       text not null unique check (length(btrim(name)) between 1 and 80),
  active     boolean not null default true,
  position   int not null default 0,
  created_at timestamptz not null default now()
);

insert into cities (name, position) values ('São Gabriel', 1), ('Bagé', 2), ('Passo Fundo', 3);
insert into sectors (name) values ('Administração');

create table users (
  id                   bigserial primary key,
  login                text not null unique check (login ~ '^[a-z0-9_.-]{3,64}$'),
  name                 text not null check (length(btrim(name)) between 1 and 120),
  email                text not null default '',
  password_hash        text not null,
  role                 text not null default 'usuario' check (role in ('superadmin', 'admin', 'usuario')),
  sector_id            bigint not null references sectors(id),
  city_id              bigint references cities(id),
  whatsapp             text not null default '' check (whatsapp = '' or whatsapp ~ '^[1-9][0-9]{11,14}$'),
  functions            text[] not null default '{}',
  active               boolean not null default true,
  must_change_password boolean not null default false,
  deleted_at           timestamptz,
  created_at           timestamptz not null default now(),
  check (deleted_at is null or not active)
);
create index on users (sector_id);
create index on users (city_id);

create table sessions (
  token_hash  bytea primary key check (octet_length(token_hash) = 32),
  user_id     bigint not null references users(id) on delete cascade,
  created_at  timestamptz not null default now(),
  expires_at  timestamptz not null,
  renew_until timestamptz not null,
  user_agent  text not null default ''
);
create index on sessions (user_id);
create index on sessions (renew_until);

-- Módulos habilitados por setor. A ausência de linha significa "habilitado"
-- para módulos prontos; o superadmin desliga explicitamente.
create table sector_modules (
  sector_id  bigint not null references sectors(id) on delete cascade,
  module_key text not null check (module_key ~ '^[a-z][a-z_]*$'),
  enabled    boolean not null default true,
  read_only  boolean not null default false,
  data_scope text not null default 'SETOR' check (data_scope in ('SETOR', 'COMPARTILHADO')),
  updated_at timestamptz not null default now(),
  primary key (sector_id, module_key)
);

-- Configurações gerais em JSON por chave (ex.: 'comercial').
create table settings (
  key        text primary key,
  value      jsonb not null,
  updated_at timestamptz not null default now()
);

-- Auditoria append-only das ações sensíveis.
create table audit_events (
  id          bigserial primary key,
  actor_id    bigint references users(id),
  action      text not null,
  entity_type text not null,
  entity_id   text not null,
  data        jsonb,
  created_at  timestamptz not null default now()
);
create index on audit_events (entity_type, entity_id, created_at);

create function reject_history_change() returns trigger language plpgsql as $$
begin
  raise exception 'Histórico permanente: não pode ser alterado nem apagado';
end;
$$;
create trigger protect_audit_history before update or delete or truncate on audit_events
  for each statement execute function reject_history_change();
