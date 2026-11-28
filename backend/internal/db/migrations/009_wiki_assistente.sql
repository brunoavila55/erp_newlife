-- Wiki, procedimentos do tira-dúvidas e a cópia de leitura do Confluence
-- (Assistente ERP), vindos do TIIV.

create extension if not exists pg_trgm;

-- Wiki do setor: páginas em Markdown que se aninham. Com o escopo
-- COMPARTILHADO, os setores que optarem leem e editam uma wiki comum; a página
-- guarda o setor de origem.
create table wiki_pages (
  id         bigserial primary key,
  sector_id  bigint not null references sectors(id),
  parent_id  bigint references wiki_pages(id),
  title      text not null check (length(btrim(title)) between 1 and 200),
  body       text not null default '',
  shared_llm boolean not null default false,
  position   int not null default 0,
  created_by bigint not null references users(id),
  updated_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  check (parent_id is null or parent_id <> id)
);
create index wiki_pages_sector_idx on wiki_pages (sector_id);
create index wiki_pages_parent_idx on wiki_pages (parent_id);

create table wiki_revisions (
  id         bigserial primary key,
  page_id    bigint not null references wiki_pages(id) on delete cascade,
  title      text not null,
  body       text not null,
  edited_by  bigint not null references users(id),
  created_at timestamptz not null default now()
);
create index wiki_revisions_page_idx on wiki_revisions (page_id, id desc);

-- O leitor vê a página? Do próprio setor sempre; de outro só quando os dois
-- estão com a wiki compartilhada.
create function wiki_visible(page_sector bigint, reader_sector bigint) returns boolean
language sql stable as $$
  select page_sector = reader_sector or (
    select count(*) = 2 from sector_modules
    where module_key = 'wiki' and data_scope = 'COMPARTILHADO' and sector_id in (page_sector, reader_sector))
$$;

-- Procedimentos do setor (Markdown) que alimentam o tira-dúvidas. Cada
-- gravação guarda uma revisão completa.
create table procedures (
  id         bigserial primary key,
  sector_id  bigint not null references sectors(id),
  title      text not null check (length(btrim(title)) between 1 and 200),
  category   text not null default '',
  body       text not null,
  active     boolean not null default true,
  created_by bigint not null references users(id),
  updated_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index procedures_sector_idx on procedures (sector_id, active);

create table procedure_revisions (
  id           bigserial primary key,
  procedure_id bigint not null references procedures(id) on delete cascade,
  title        text not null,
  category     text not null,
  body         text not null,
  active       boolean not null,
  note         text not null default '',
  edited_by    bigint not null references users(id),
  created_at   timestamptz not null default now()
);
create index procedure_revisions_idx on procedure_revisions (procedure_id, id desc);

-- Neurons da Workers AI gastos por dia (UTC, igual à cota da Cloudflare).
create table assistant_usage (
  day       date primary key,
  neurons   float8 not null default 0,
  questions int not null default 0
);

-- ---------- Assistente ERP: cópia de leitura do Confluence ----------

create table erp_pages (
  id               bigserial primary key,
  origin           text not null,
  remote_id        text not null,
  parent_remote_id text not null default '',
  title            text not null,
  url              text not null,
  signature        text not null,
  version          int not null check (version > 0),
  blocks           jsonb not null check (jsonb_typeof(blocks) = 'array'),
  active           boolean not null default true,
  absences         int not null default 0 check (absences >= 0),
  seen_at          timestamptz not null default now(),
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now(),
  unique (origin, remote_id)
);

create table erp_images (
  id          bigserial primary key,
  page_id     bigint not null references erp_pages(id) on delete cascade,
  remote_id   text not null,
  name        text not null,
  hash        text not null,
  description text not null,
  mime        text not null check (mime in ('image/png', 'image/jpeg', 'image/webp', 'image/gif')),
  data        bytea not null check (octet_length(data) between 1 and 8388608),
  created_at  timestamptz not null default now(),
  unique (page_id, remote_id)
);

create table erp_chunks (
  id       bigserial primary key,
  page_id  bigint not null references erp_pages(id) on delete cascade,
  ord      int not null check (ord >= 0),
  section  text not null,
  text     text not null,
  images   bigint[] not null default '{}',
  search   tsvector not null,
  unique (page_id, ord)
);
create index erp_chunks_search_idx on erp_chunks using gin (search);

create table erp_sync (
  key          boolean primary key default true check (key),
  run_id       uuid,
  locked_until timestamptz,
  next_at      timestamptz not null default now(),
  started_at   timestamptz,
  finished_at  timestamptz,
  success_at   timestamptz,
  state        text not null default 'aguardando' check (state in ('aguardando', 'executando', 'concluida', 'erro')),
  message      text not null default '',
  updated      int not null default 0 check (updated >= 0)
);
insert into erp_sync (key) values (true);
