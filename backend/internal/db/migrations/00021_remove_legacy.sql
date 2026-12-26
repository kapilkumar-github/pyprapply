-- +goose Up
-- The product is now resumes and mock interviews. Workspaces, practice tests, the job tracker, job match and the
-- browser extension are gone
-- from the code, and so is their data. Nothing here touches resumes, users, sessions or the interview tables.
-- code_problems and mc_problems stay: they are the problem banks that coding rounds draw from.

-- Coding problems keep their topic as plain text; the topic list that used to hold it is going away.
alter table code_problems drop constraint code_problems_topic_key_fkey;

-- The browser extension is gone too: its sessions, its one-time codes and the marker that told them apart.
delete from sessions where kind = 'extension';
alter table sessions drop column kind;
drop table extension_codes;

-- Children first.
drop table activity_completions;
drop table prep_activities;
drop table code_attempts;
drop table design_messages;
drop table design_boards;
drop table mc_reviews;
drop table mc_attempts;
drop table mc_sessions;
drop table mcq_chat_messages;
drop table mcq_test_questions;
drop table mcq_tests;
drop table mcq_questions;
drop table mcq_topics;
drop table job_interviews;
drop table job_notes;
drop table job_resume_snapshots;
drop table job_status_events;
drop table tracked_jobs;
drop table workspace_skills;
drop table user_skills;
drop table workspace_context_versions;
drop table workspace_resumes;
drop table workspaces;
drop function job_resume_snapshots_immutable();

-- +goose Down
-- +goose StatementBegin
do $$ begin raise exception 'this migration deleted data and cannot be undone: restore from a backup'; end $$;
-- +goose StatementEnd
