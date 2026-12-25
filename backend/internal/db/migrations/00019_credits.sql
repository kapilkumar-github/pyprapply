-- +goose Up
-- Credits (docs/ai-interviewer-prd.md section 9): 1 credit is 1 interview minute. The balance is the sum of rows that are only ever
-- added, never one number that gets edited. Rows stay when an interview is deleted, so deleting never gives credits back.
create table credit_accounts (
  user_id uuid primary key references users(id) on delete cascade,
  plan text not null default 'free' check (plan in ('free')),
  created_at timestamptz not null default now()
);

create table credit_entries (
  id bigint generated always as identity primary key,
  user_id uuid not null references users(id) on delete cascade,
  period_start date not null,
  kind text not null check (kind in ('grant', 'reserve', 'settle', 'return')),
  credits int not null,
  feature text not null default 'interview',
  -- Unique with the kind, so a retried request can't charge twice.
  reference text not null,
  created_at timestamptz not null default now(),
  unique (reference, kind)
);
create index credit_entries_user_idx on credit_entries (user_id, created_at desc);

-- Money the free interviews may spend in a day, platform wide: reserved when an interview starts, settled when it ends.
create table interview_budget_days (
  day date primary key,
  reserved_usd numeric(12, 6) not null default 0,
  spent_usd numeric(12, 6) not null default 0
);

-- One row per language model call: user, interview, purpose, model, tokens, reported cost and time.
create table ai_usage (
  id bigint generated always as identity primary key,
  user_id uuid not null references users(id) on delete cascade,
  session_id uuid references interview_sessions(id) on delete set null,
  purpose text not null check (purpose in ('plan', 'reply', 'report')),
  model text not null default '',
  prompt_tokens int not null default 0,
  completion_tokens int not null default 0,
  cost_usd numeric(12, 6) not null default 0,
  duration_ms int not null default 0,
  created_at timestamptz not null default now()
);
create index ai_usage_session_idx on ai_usage (session_id);

-- Interviews that are left open (a closed tab, a crash) are ended after a few minutes without a sign of life.
alter table interview_sessions add column last_seen_at timestamptz;
-- The credits held for an interview, so the right amount is settled at the end.
alter table interview_sessions add column reserved_usd numeric(12, 6) not null default 0;
alter table interview_sessions add column budget_day date;

alter table credit_accounts enable row level security;
alter table credit_entries enable row level security;
alter table interview_budget_days enable row level security;
alter table ai_usage enable row level security;

-- +goose Down
alter table interview_sessions drop column budget_day;
alter table interview_sessions drop column reserved_usd;
alter table interview_sessions drop column last_seen_at;
drop table ai_usage;
drop table interview_budget_days;
drop table credit_entries;
drop table credit_accounts;
