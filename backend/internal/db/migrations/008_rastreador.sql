-- Rastreador (vindo do TIIV): histórico de posições da frota importado da STC,
-- POPs e visitas (chegadas e saídas). Só admin: localização de funcionários.
-- Sem PostGIS: coordenadas em graus e distância pela fórmula de haversine.

create or replace function haversine_m(lat1 float8, lon1 float8, lat2 float8, lon2 float8) returns float8
  language sql immutable parallel safe as $$
  select 2 * 6371000 * asin(sqrt(
    power(sin(radians(lat2 - lat1) / 2), 2) + cos(radians(lat1)) * cos(radians(lat2)) * power(sin(radians(lon2 - lon1) / 2), 2)))
$$;

create table tracker_vehicles (
  id         int primary key,          -- vehicleId da STC
  device     text,
  plate      text,
  label      text,
  model      text,
  color      text not null,            -- cor da trilha
  stc_raw    jsonb not null,           -- objeto do grid, exigido pelo relatório da STC
  updated_at timestamptz not null default now()
);

create table tracker_positions (
  nsu         bigint primary key,      -- id da posição na STC: deduplica
  vehicle_id  int not null references tracker_vehicles(id),
  recorded_at timestamptz not null,
  lat         float8 not null,
  lon         float8 not null,
  speed_kmh   smallint,
  heading     smallint,
  ignition    boolean,
  odometer_km numeric,
  voltage     numeric,
  battery     text,
  hourmeter   text,
  gps_valid   boolean,
  source      text,
  address     text,
  driver      text,
  origin      text not null check (origin in ('grid', 'relatorio')),
  raw         jsonb not null
);
create index tracker_positions_vehicle_idx on tracker_positions (vehicle_id, recorded_at);
create index tracker_positions_time_idx on tracker_positions (recorded_at);

create table tracker_cursor (
  vehicle_id int primary key references tracker_vehicles(id),
  last_at    timestamptz not null
);

-- Pausa manual da coleta (cada login do app derruba o mesmo usuário no painel da STC).
create table tracker_collect (
  id         boolean primary key default true check (id),
  paused     boolean not null default false,
  changed_at timestamptz,
  changed_by bigint references users(id) on delete set null
);
insert into tracker_collect (id) values (true);

create table tracker_pops (
  id         bigserial primary key,
  name       text not null unique check (length(btrim(name)) between 1 and 80),
  lat        float8 not null check (lat between -90 and 90),
  lon        float8 not null check (lon between -180 and 180),
  radius_m   int not null default 100 check (radius_m between 10 and 500),
  active     boolean not null default true,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table tracker_visits (
  id            bigserial primary key,
  vehicle_id    int not null references tracker_vehicles(id),
  pop_id        bigint not null references tracker_pops(id),
  arrived_at    timestamptz not null,
  last_inside   timestamptz not null,
  left_at       timestamptz,
  created_at    timestamptz not null default now(),
  closed_at     timestamptz,
  check (last_inside >= arrived_at),
  check ((left_at is null) = (closed_at is null)),
  check (left_at is null or left_at >= arrived_at)
);
create unique index tracker_visits_open_key on tracker_visits (vehicle_id) where left_at is null;
create index tracker_visits_created_idx on tracker_visits (created_at);
create index tracker_visits_closed_idx on tracker_visits (closed_at);

create table tracker_detection (
  vehicle_id       int primary key references tracker_vehicles(id),
  processed_until  timestamptz not null,
  candidate_pop_id bigint references tracker_pops(id),
  candidate_since  timestamptz,
  candidate_last   timestamptz,
  check ((candidate_pop_id is null) = (candidate_since is null)),
  check ((candidate_pop_id is null) = (candidate_last is null))
);

-- Até onde cada pessoa já viu as notificações (chegadas e saídas nos POPs).
create table notifications_seen (
  user_id bigint primary key references users(id) on delete cascade,
  seen_at timestamptz not null
);
