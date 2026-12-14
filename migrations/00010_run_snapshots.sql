-- +goose Up
CREATE TABLE qali.run_templates (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('plan','environment')),
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    case_ids uuid[] NOT NULL,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    deleted_at timestamptz,
    CHECK ((kind='plan' AND cardinality(case_ids) BETWEEN 1 AND 100)
        OR (kind='environment' AND cardinality(case_ids)=0)),
    UNIQUE (workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,project_id) REFERENCES qali.projects(workspace_id,id),
    FOREIGN KEY (workspace_id,created_by) REFERENCES qali.workspace_members(workspace_id,user_id)
);
SELECT qali.enable_workspace_isolation('qali.run_templates');

CREATE TABLE qali.test_runs (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    mode text NOT NULL CHECK (mode IN ('express','configured')),
    state text NOT NULL CHECK (state IN ('planned','active','paused','completed','aborted')),
    plan_id uuid,
    environment_id uuid,
    environment_name text NOT NULL,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    deleted_at timestamptz,
    UNIQUE (workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,project_id) REFERENCES qali.projects(workspace_id,id),
    FOREIGN KEY (workspace_id,project_id,plan_id) REFERENCES qali.run_templates(workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,project_id,environment_id) REFERENCES qali.run_templates(workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,created_by) REFERENCES qali.workspace_members(workspace_id,user_id)
);
SELECT qali.enable_workspace_isolation('qali.test_runs');
REVOKE UPDATE, DELETE ON qali.test_runs FROM qali_app;
GRANT UPDATE (state,version,deleted_at) ON qali.test_runs TO qali_app;

CREATE TABLE qali.run_cases (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    run_id uuid NOT NULL,
    case_id uuid NOT NULL,
    version integer NOT NULL,
    position integer NOT NULL CHECK (position BETWEEN 0 AND 99),
    display_id text NOT NULL,
    assignee_id uuid,
    PRIMARY KEY (workspace_id,project_id,run_id,case_id),
    UNIQUE (workspace_id,project_id,run_id,position),
    FOREIGN KEY (workspace_id,project_id,run_id) REFERENCES qali.test_runs(workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,project_id,case_id,version) REFERENCES qali.case_revisions(workspace_id,project_id,case_id,version),
    FOREIGN KEY (workspace_id,assignee_id) REFERENCES qali.workspace_members(workspace_id,user_id)
);
SELECT qali.enable_workspace_isolation('qali.run_cases');
REVOKE UPDATE, DELETE ON qali.run_cases FROM qali_app;
GRANT UPDATE (assignee_id) ON qali.run_cases TO qali_app;

-- +goose StatementBegin
CREATE FUNCTION qali.guard_run_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM qali.test_runs r
        WHERE r.workspace_id=NEW.workspace_id AND r.project_id=NEW.project_id
        AND r.id=NEW.run_id AND r.xmin=pg_current_xact_id()::xid AND r.version=1) THEN
        RAISE EXCEPTION 'closed run snapshot' USING ERRCODE='42501';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER run_snapshot_creation BEFORE INSERT ON qali.run_cases
    FOR EACH ROW EXECUTE FUNCTION qali.guard_run_snapshot();

-- +goose Down
DROP TABLE qali.run_cases;
DROP FUNCTION qali.guard_run_snapshot();
DROP TABLE qali.test_runs;
DROP TABLE qali.run_templates;
