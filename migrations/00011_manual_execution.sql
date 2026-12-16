-- +goose Up
CREATE TABLE qali.result_attempts (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    run_id uuid NOT NULL,
    case_id uuid NOT NULL,
    seq integer NOT NULL CHECK (seq > 0),
    status text NOT NULL CHECK (status IN ('passed','failed','blocked','skipped')),
    duration_ms bigint NOT NULL CHECK (duration_ms BETWEEN 0 AND 90071992547409),
    comment text NOT NULL CHECK (length(comment)<=10000),
    steps jsonb NOT NULL CHECK (jsonb_array_length(steps) BETWEEN 1 AND 200),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    key_hash bytea NOT NULL CHECK (length(key_hash)=32),
    UNIQUE (workspace_id,project_id,id),
    UNIQUE (workspace_id,project_id,run_id,case_id,seq),
    UNIQUE (workspace_id,created_by,key_hash),
    FOREIGN KEY (workspace_id,project_id,run_id,case_id) REFERENCES qali.run_cases(workspace_id,project_id,run_id,case_id),
    FOREIGN KEY (workspace_id,created_by) REFERENCES qali.workspace_members(workspace_id,user_id)
);
SELECT qali.enable_workspace_isolation('qali.result_attempts');
REVOKE UPDATE, DELETE ON qali.result_attempts FROM qali_app;

CREATE TABLE qali.defects (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    state text NOT NULL CHECK (state IN ('open','resolved')),
    version integer NOT NULL DEFAULT 1 CHECK (version>0),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    UNIQUE (workspace_id,project_id,attempt_id),
    FOREIGN KEY (workspace_id,project_id,attempt_id) REFERENCES qali.result_attempts(workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,created_by) REFERENCES qali.workspace_members(workspace_id,user_id)
);
SELECT qali.enable_workspace_isolation('qali.defects');
REVOKE UPDATE, DELETE ON qali.defects FROM qali_app;
GRANT UPDATE (state,version) ON qali.defects TO qali_app;

CREATE TABLE qali.result_evidence (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    object_id uuid NOT NULL,
    PRIMARY KEY (workspace_id,project_id,attempt_id,object_id),
    UNIQUE (workspace_id,object_id),
    FOREIGN KEY (workspace_id,project_id,attempt_id) REFERENCES qali.result_attempts(workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,object_id) REFERENCES qali.attachment_objects(workspace_id,id)
);
SELECT qali.enable_workspace_isolation('qali.result_evidence');
REVOKE UPDATE, DELETE ON qali.result_evidence FROM qali_app;

-- +goose Down
DROP TABLE qali.result_evidence;
DROP TABLE qali.defects;
DROP TABLE qali.result_attempts;
