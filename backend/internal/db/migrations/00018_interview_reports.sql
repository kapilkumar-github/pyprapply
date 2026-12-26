-- +goose Up
-- A report is made in the background after an interview. 'running' marks one a worker has taken, so two workers never make the same one.
alter table interview_sessions drop constraint interview_sessions_report_status_check;
alter table interview_sessions add constraint interview_sessions_report_status_check
  check (report_status in ('none', 'pending', 'running', 'ready', 'failed'));
alter table interview_sessions add column report_attempts int not null default 0;
alter table interview_sessions add column report_updated_at timestamptz;

-- +goose Down
alter table interview_sessions drop column report_updated_at;
alter table interview_sessions drop column report_attempts;
update interview_sessions set report_status = 'pending' where report_status = 'running';
alter table interview_sessions drop constraint interview_sessions_report_status_check;
alter table interview_sessions add constraint interview_sessions_report_status_check
  check (report_status in ('none', 'pending', 'ready', 'failed'));
