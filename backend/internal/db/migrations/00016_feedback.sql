-- +goose Up
-- Bug reports, feature requests and general feedback from signed-in users. Owned by the sender; only the admin path
-- (X-Admin-Code) reads across users, so the hourly ops job can mirror new rows to GitHub issues.
create table feedback (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references users(id) on delete cascade,
  kind text not null check (kind in ('bug', 'feature', 'feedback')),
  title text not null,
  body text not null,
  rating smallint check (rating between 1 and 5),
  page text not null default '',
  user_agent text not null default '',
  -- Set once the ops job has opened the GitHub issue; null means "not synced yet".
  issue_url text,
  created_at timestamptz not null default now()
);
create index feedback_user_id_created_at_idx on feedback (user_id, created_at desc);
create index feedback_unsynced_idx on feedback (created_at) where issue_url is null;
alter table feedback enable row level security;

-- +goose Down
drop table feedback;
