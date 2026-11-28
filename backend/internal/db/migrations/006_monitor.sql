-- Monitor (vindo do TIIV): disponibilidade ICMP de equipamentos, mapas de
-- topologia, fotos e backups, histórico de 30 dias e atendimentos automáticos
-- (tickets) que acumulam as quedas até a tarefa ser concluída.

create table monitors (
  id                  bigserial primary key,
  name                text not null check (length(btrim(name)) between 1 and 120),
  target              text not null check (length(target) between 1 and 253),
  manufacturer        text not null default '',
  model               text not null default '',
  access_user         text not null default '',
  password_enc        bytea not null default '',
  backup_text         text not null default '' check (length(backup_text) <= 262144),
  notes               text not null default '' check (length(notes) <= 10000),
  interval_s          int not null default 15 check (interval_s between 15 and 3600),
  timeout_s           int not null default 3 check (timeout_s between 1 and 60),
  latency_limit_ms    int not null default 100 check (latency_limit_ms between 1 and 60000),
  open_ticket         boolean not null default false,
  ticket_sector_id    bigint references sectors(id),
  active              boolean not null default true,
  archived            boolean not null default false,
  -- Estado do coletor
  status              text not null default 'pendente' check (status in ('pendente', 'online', 'offline')),
  fails               int not null default 0,
  successes           int not null default 0,
  highs               int not null default 0,
  normals             int not null default 0,
  degraded            boolean not null default false,
  latency_ms          int,
  last_error          text not null default '',
  checked_at          timestamptz,
  status_since        timestamptz not null default now(),
  maintenance_until   timestamptz,
  maintenance_pending boolean not null default false,
  -- Quedas ainda não entregues num atendimento (setor indisponível etc.)
  pending_drops       bigint not null default 0 check (pending_drops >= 0),
  first_pending       timestamptz,
  last_pending        timestamptz,
  created_by          bigint not null references users(id),
  created_at          timestamptz not null default now(),
  updated_at          timestamptz not null default now(),
  check (not open_ticket or ticket_sector_id is not null)
);
create index monitors_due_idx on monitors (checked_at) where active and not archived;

create table monitor_maps (
  id          bigserial primary key,
  name        text not null unique check (length(btrim(name)) between 1 and 120),
  description text not null default '',
  position    int not null default 0,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);

create table monitor_map_nodes (
  map_id     bigint not null references monitor_maps(id) on delete cascade,
  monitor_id bigint not null references monitors(id),
  primary key (map_id, monitor_id)
);

-- Enlaces: hierarquia (um pai por nó em cada mapa, sem ciclos) e enlaces
-- adicionais (anéis, redundâncias).
create table monitor_links (
  id        bigserial primary key,
  map_id    bigint not null references monitor_maps(id) on delete cascade,
  source_id bigint not null,
  target_id bigint not null,
  hierarchy boolean not null default true,
  check (source_id <> target_id),
  foreign key (map_id, source_id) references monitor_map_nodes (map_id, monitor_id) on delete cascade,
  foreign key (map_id, target_id) references monitor_map_nodes (map_id, monitor_id) on delete cascade,
  unique (map_id, source_id, target_id)
);
create unique index monitor_links_parent_key on monitor_links (map_id, target_id) where hierarchy;

create table monitor_photos (
  id         bigserial primary key,
  monitor_id bigint not null references monitors(id) on delete cascade,
  category   text not null check (category in ('principal', 'geral', 'backup')),
  position   int not null check (position between 1 and 5),
  name       text not null,
  mime       text not null check (mime in ('image/png', 'image/jpeg', 'image/webp')),
  data       bytea not null check (octet_length(data) between 1 and 5242880),
  created_at timestamptz not null default now(),
  check (category <> 'principal' or position = 1),
  unique (monitor_id, category, position)
);

create table monitor_checks (
  id         bigint generated always as identity primary key,
  monitor_id bigint not null references monitors(id) on delete cascade,
  ok         boolean not null,
  latency_ms int,
  error      text not null default '',
  created_at timestamptz not null default now()
);
create index monitor_checks_retention_idx on monitor_checks (created_at);
create index monitor_checks_history_idx on monitor_checks (monitor_id, created_at desc);

create table monitor_drops (
  id         bigserial primary key,
  monitor_id bigint not null references monitors(id) on delete cascade,
  started_at timestamptz not null default now(),
  ended_at   timestamptz,
  error      text not null default '',
  notify     boolean not null default false,
  ticket_id  bigint references tickets(id) on delete set null
);
create index monitor_drops_idx on monitor_drops (monitor_id, started_at desc);
create unique index monitor_drops_open_key on monitor_drops (monitor_id) where ended_at is null;

alter table tickets
  add column monitor_id bigint references monitors(id),
  add column drop_count bigint not null default 0 check (drop_count >= 0),
  add column first_drop timestamptz,
  add column last_drop timestamptz;
create index tickets_monitor_idx on tickets (monitor_id, created_at desc) where monitor_id is not null;

-- Telas de TV: o que cada tela mostra (problemas, topologia, painel ou plantão).
alter table tv_screens add column view text not null default 'painel'
  check (view in ('painel', 'problemas', 'topologia', 'plantao'));
alter table tv_screens add column options jsonb not null default '{}';
