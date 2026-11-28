-- Workspace (vindo do TIIV): tarefas, tickets (inclusive pedidos de plano e
-- abertos sem login), calendário, plantão, técnicos externos (entrada e
-- saída), avisos, links e telas do modo TV. Tudo separado por setor.

-- Sigla da cidade, usada no nome dos planos (ex.: SGB 600MB 24 MESES 169,90).
alter table cities add column abbreviation text not null default '';
update cities set abbreviation = 'SGB' where name = 'São Gabriel';
update cities set abbreviation = 'BGE' where name = 'Bagé';
update cities set abbreviation = 'PFU' where name = 'Passo Fundo';

-- No máximo um setor recebe os pedidos de criação de plano da tela de acesso.
alter table sectors add column receives_plans boolean not null default false;
create unique index sectors_receives_plans_key on sectors (receives_plans) where receives_plans;

create table tasks (
  id           bigserial primary key,
  sector_id    bigint not null references sectors(id),
  title        text not null check (length(btrim(title)) between 1 and 200),
  description  text not null default '',
  status       text not null default 'pendente' check (status in ('pendente', 'em_andamento', 'concluida')),
  priority     text not null default 'media' check (priority in ('baixa', 'media', 'alta')),
  due_at       timestamptz,
  created_by   bigint not null references users(id),
  assignee_id  bigint references users(id),
  completed_at timestamptz,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now()
);
create index tasks_sector_idx on tasks (sector_id, status, due_at);
create index tasks_assignee_idx on tasks (assignee_id, status);

create table task_comments (
  id         bigserial primary key,
  task_id    bigint not null references tasks(id) on delete cascade,
  user_id    bigint not null references users(id),
  body       text not null check (length(btrim(body)) between 1 and 4000),
  created_at timestamptz not null default now()
);
create index task_comments_task_idx on task_comments (task_id, id);

create table tickets (
  id             bigserial primary key,
  number         bigint generated always as identity unique,
  sector_id      bigint not null references sectors(id),
  kind           text not null default 'problema' check (kind in ('problema', 'plano', 'monitor')),
  requester_name text not null,
  title          text not null,
  description    text not null default '',
  priority       text not null default 'media' check (priority in ('baixa', 'media', 'alta')),
  status         text not null default 'aberto' check (status in ('aberto', 'resgatado', 'descartado')),
  task_id        bigint references tasks(id) on delete set null,
  handled_by     bigint references users(id),
  handled_at     timestamptz,
  discard_reason text not null default '',
  origin_ip      text not null default '',
  created_at     timestamptz not null default now()
);
create index tickets_sector_idx on tickets (sector_id, status, created_at desc);
create index tickets_plans_idx on tickets (created_at desc) where kind = 'plano';

create table events (
  id               bigserial primary key,
  sector_id        bigint not null references sectors(id),
  title            text not null check (length(btrim(title)) between 1 and 200),
  description      text not null default '',
  starts_at        timestamptz not null,
  ends_at          timestamptz not null,
  all_day          boolean not null default false,
  recurrence       text not null default 'nenhuma' check (recurrence in ('nenhuma', 'semanal', 'mensal')),
  recurrence_until date,
  created_by       bigint not null references users(id),
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now(),
  check (ends_at >= starts_at)
);
create index events_sector_idx on events (sector_id, starts_at);

create table event_participants (
  event_id bigint not null references events(id) on delete cascade,
  user_id  bigint not null references users(id) on delete cascade,
  primary key (event_id, user_id)
);

-- Escala de plantão. Quem fica escalado é só um nome (não precisa ser
-- usuário). Interno: manhã ou tarde, aos domingos e feriados. Noturno e
-- domingo: por cidade, para os técnicos externos.
create table oncall_shifts (
  id         bigserial primary key,
  sector_id  bigint not null references sectors(id),
  name       text not null check (length(btrim(name)) between 1 and 80),
  kind       text not null check (kind in ('interno', 'noturno', 'domingo')),
  city_id    bigint references cities(id),
  period     text check (period in ('manha', 'tarde')),
  start_date date not null,
  end_date   date not null,
  rest_start date,
  rest_end   date,
  notes      text not null default '',
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  check (end_date >= start_date),
  check ((kind = 'interno' and city_id is null and period is not null) or (kind <> 'interno' and city_id is not null and period is null)),
  check ((rest_start is null and rest_end is null) or (rest_start is not null and rest_end >= rest_start))
);
create index oncall_shifts_sector_idx on oncall_shifts (sector_id, start_date, end_date);
create index oncall_shifts_name_idx on oncall_shifts (sector_id, lower(name), start_date);

-- Técnicos externos (prestadores): não são contas do sistema. A portaria do
-- setor marca entrada e saída e anota o que foi feito.
create table field_technicians (
  id         bigserial primary key,
  sector_id  bigint not null references sectors(id),
  name       text not null check (length(btrim(name)) between 1 and 120),
  company    text not null default '',
  active     boolean not null default true,
  created_at timestamptz not null default now()
);
create unique index field_technicians_name_key on field_technicians (sector_id, lower(name));

create table technician_visits (
  id            bigserial primary key,
  technician_id bigint not null references field_technicians(id),
  check_in      timestamptz not null,
  check_out     timestamptz,
  notes         text not null default '',
  activities    text not null default '',
  in_by         bigint not null references users(id),
  out_by        bigint references users(id),
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  check (check_out is null or check_out >= check_in)
);
create unique index technician_visits_open_key on technician_visits (technician_id) where check_out is null;
create index technician_visits_in_idx on technician_visits (check_in);

create table notices (
  id         bigserial primary key,
  sector_id  bigint not null references sectors(id),
  title      text not null check (length(btrim(title)) between 1 and 200),
  message    text not null default '',
  level      text not null default 'info' check (level in ('info', 'atencao', 'critico')),
  expires_at timestamptz,
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index notices_sector_idx on notices (sector_id, expires_at);

create table links (
  id          bigserial primary key,
  sector_id   bigint not null references sectors(id),
  title       text not null check (length(btrim(title)) between 1 and 120),
  url         text not null check (url ~* '^https?://'),
  description text not null default '',
  category    text not null default '',
  created_by  bigint not null references users(id),
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);
create index links_sector_idx on links (sector_id, category, title);

-- Telas do modo TV: chave própria, só de leitura, revogável.
create table tv_screens (
  id           bigserial primary key,
  sector_id    bigint not null references sectors(id),
  name         text not null check (length(btrim(name)) between 1 and 80),
  key_hash     bytea not null unique,
  created_by   bigint not null references users(id),
  created_at   timestamptz not null default now(),
  last_seen_at timestamptz,
  last_ip      text not null default ''
);
