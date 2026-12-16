-- +goose Up
ALTER TABLE qali.test_runs ADD COLUMN completed_at timestamptz;
GRANT UPDATE (completed_at) ON qali.test_runs TO qali_app;
CREATE INDEX test_run_history ON qali.test_runs(workspace_id, project_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX automation_run_history ON qali.automation_runs(workspace_id, project_id, created_at DESC, id DESC);

-- +goose Down
DROP INDEX qali.automation_run_history;
DROP INDEX qali.test_run_history;
ALTER TABLE qali.test_runs DROP COLUMN completed_at;
