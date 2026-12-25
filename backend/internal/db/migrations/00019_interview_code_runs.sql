-- +goose Up
-- Code the person ran or submitted in a code round. The API writes these (never the browser's own claim of how it went), and the voice
-- service reads them to talk about the work.
create table interview_code_runs (
  id bigint generated always as identity primary key,
  session_id uuid not null references interview_sessions(id) on delete cascade,
  at_ms int not null default 0,
  language text not null,
  source text not null,
  stage int not null default 0,
  passed int not null,
  total int not null,
  submitted boolean not null default false,
  -- What the interviewer is told: the failing visible tests by name, and how the hidden ones went. Never a hidden test's input or output.
  summary text not null default '',
  created_at timestamptz not null default now()
);
create index interview_code_runs_session_idx on interview_code_runs (session_id, id);
alter table interview_code_runs enable row level security;

-- +goose Down
drop table interview_code_runs;
