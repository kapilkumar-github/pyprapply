-- +goose Up
-- AI mock interviews (docs/ai-interviewer-prd.md section 10). Every table is reached through interview_sessions.user_id.
create table interview_sessions (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references users(id) on delete cascade,
  resume_id uuid references resumes(id) on delete set null,
  round text not null check (round in ('hr', 'hiring_manager', 'dsa', 'lld', 'hld', 'ai_engineer', 'machine_coding')),
  level text not null check (level in ('junior', 'mid', 'senior', 'staff')),
  level_source text not null check (level_source in ('detected', 'chosen')),
  company text not null default '',
  job_description text not null default '',
  problem_ref text not null default '',
  -- The resume as the interviewer sees it: contact details removed, hidden entries left out. Kept so the report stays right after edits.
  resume_context text not null default '',
  plan jsonb,
  model text not null default '',
  status text not null default 'draft' check (status in ('draft', 'ready', 'queued', 'live', 'ended', 'failed')),
  end_reason text not null default '',
  chosen_minutes int not null check (chosen_minutes between 5 and 60),
  limit_seconds int not null default 0,
  used_seconds int not null default 0,
  started_at timestamptz,
  ended_at timestamptz,
  report_status text not null default 'none' check (report_status in ('none', 'pending', 'ready', 'failed')),
  report jsonb,
  created_at timestamptz not null default now()
);
create index interview_sessions_user_idx on interview_sessions (user_id, created_at desc);

create table interview_turns (
  session_id uuid not null references interview_sessions(id) on delete cascade,
  seq int not null,
  role text not null check (role in ('interviewer', 'candidate')),
  text text not null,
  started_ms int not null default 0,
  ended_ms int not null default 0,
  interrupted boolean not null default false,
  primary key (session_id, seq)
);

-- Latest version of each tool's content only.
create table interview_artifacts (
  session_id uuid not null references interview_sessions(id) on delete cascade,
  tool text not null check (tool in ('notes', 'code', 'board')),
  version int not null,
  content jsonb not null,
  updated_at timestamptz not null default now(),
  primary key (session_id, tool)
);

create table interview_events (
  session_id uuid not null references interview_sessions(id) on delete cascade,
  seq int not null,
  at_ms int not null,
  kind text not null,
  data jsonb not null default '{}',
  primary key (session_id, seq)
);

-- One-time tickets for the live call. Only the hash is stored.
create table interview_tickets (
  ticket_hash bytea primary key,
  session_id uuid not null references interview_sessions(id) on delete cascade,
  user_id uuid not null references users(id) on delete cascade,
  expires_at timestamptz not null,
  used_at timestamptz
);
create index interview_tickets_expires_idx on interview_tickets (expires_at);

alter table interview_sessions enable row level security;
alter table interview_turns enable row level security;
alter table interview_artifacts enable row level security;
alter table interview_events enable row level security;
alter table interview_tickets enable row level security;

-- +goose Down
drop table interview_tickets;
drop table interview_events;
drop table interview_artifacts;
drop table interview_turns;
drop table interview_sessions;
