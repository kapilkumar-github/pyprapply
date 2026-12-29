-- +goose Up
-- The public demo interview (docs/ai-interviewer.md, "Demo"). A visitor with no account gets a temporary guest user, so every
-- interview query stays scoped by user_id. Guests never log in: no session row, no usable password, an address that cannot receive mail.
alter table users add column is_guest boolean not null default false;

alter table interview_sessions add column demo boolean not null default false;
-- Set when the demo's try was counted (at its first ticket), so a reconnect doesn't use another one.
alter table interview_sessions add column demo_counted_at timestamptz;
-- A demo is exactly 2 minutes. Real interviews keep their 5 to 60.
alter table interview_sessions drop constraint interview_sessions_chosen_minutes_check;
alter table interview_sessions add constraint interview_sessions_chosen_minutes_check
  check ((demo and chosen_minutes = 2) or (not demo and chosen_minutes between 5 and 60));

-- The cookie a visitor holds. Only the token's hash is stored. The guest user behind it is deleted soon after the call, but the visitor row
-- stays for a day so that clearing nothing and coming back can't reset the visitor's tries.
create table demo_visitors (
  token_hash bytea primary key,
  user_id uuid references users(id) on delete set null,
  created_at timestamptz not null default now()
);
create index demo_visitors_user_idx on demo_visitors (user_id);

-- One row for each try or upload, for the per-visitor and per-address limits. The visitor is the cookie's hash and the address is a keyed hash.
-- Rows older than two days are deleted.
create table demo_events (
  id bigint generated always as identity primary key,
  kind text not null check (kind in ('start', 'upload')),
  visitor bytea not null,
  ip_hash bytea,
  created_at timestamptz not null default now()
);
create index demo_events_visitor_idx on demo_events (visitor, kind, created_at);
create index demo_events_ip_idx on demo_events (ip_hash, kind, created_at) where ip_hash is not null;

-- Totals only, for the daily limits and the admin page. Nothing here identifies a person, and it is never deleted by the cleanup.
create table demo_days (
  day date primary key,
  starts int not null default 0,
  uploads int not null default 0,
  completed int not null default 0,
  seconds int not null default 0,
  cost_usd numeric(12, 6) not null default 0
);

-- The key that makes address hashes: made once, kept here so a restart doesn't change who is who.
create table demo_secret (
  id boolean primary key default true check (id),
  ip_key bytea not null
);

alter table demo_visitors enable row level security;
alter table demo_events enable row level security;
alter table demo_days enable row level security;
alter table demo_secret enable row level security;

-- +goose Down
drop table demo_secret;
drop table demo_days;
drop table demo_events;
drop table demo_visitors;
delete from users where is_guest;
alter table interview_sessions drop constraint interview_sessions_chosen_minutes_check;
alter table interview_sessions add constraint interview_sessions_chosen_minutes_check check (chosen_minutes between 5 and 60);
alter table interview_sessions drop column demo_counted_at;
alter table interview_sessions drop column demo;
alter table users drop column is_guest;
