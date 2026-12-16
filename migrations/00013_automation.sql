-- +goose Up
-- Only the non-secret routing index can be queried before tenant selection.
CREATE TABLE qali.ci_routes (
 lookup_id text PRIMARY KEY CHECK(lookup_id ~ '^[a-z2-7]{16}$'),
 workspace_id uuid NOT NULL REFERENCES qali.workspaces(id),
 UNIQUE(workspace_id,lookup_id)
);
SELECT qali.enable_workspace_isolation('qali.ci_routes');
CREATE POLICY resolve_ci ON qali.ci_routes FOR SELECT USING
 (qali.current_workspace() IS NULL AND lookup_id=current_setting('qali.ci_lookup',true));
REVOKE UPDATE,DELETE ON qali.ci_routes FROM qali_app;

CREATE TABLE qali.ci_credentials (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 holder uuid NOT NULL,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 scopes text[] NOT NULL CHECK(cardinality(scopes) BETWEEN 1 AND 4 AND scopes <@ ARRAY['runs:create','results:submit','artifacts:upload','runs:complete']),
 lookup_id text NOT NULL UNIQUE,
 verifier bytea CHECK(length(verifier)=32),
 key_version integer NOT NULL CHECK(key_version>0),
 created_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL CHECK(expires_at>created_at AND expires_at<=created_at+interval '8760 hours'),
 last_used_at timestamptz,
 revoked_at timestamptz,
 UNIQUE(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES qali.projects(workspace_id,id),
 FOREIGN KEY(workspace_id,holder) REFERENCES qali.workspace_members(workspace_id,user_id),
 FOREIGN KEY(workspace_id,lookup_id) REFERENCES qali.ci_routes(workspace_id,lookup_id)
);
SELECT qali.enable_workspace_isolation('qali.ci_credentials');
REVOKE UPDATE,DELETE ON qali.ci_credentials FROM qali_app;
GRANT UPDATE (last_used_at,revoked_at,verifier) ON qali.ci_credentials TO qali_app;

CREATE TABLE qali.automation_runs (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 credential_id uuid NOT NULL,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 created_at timestamptz NOT NULL,
 heartbeat_at timestamptz NOT NULL,
 completed_at timestamptz,
 result_count integer NOT NULL DEFAULT 0 CHECK(result_count BETWEEN 0 AND 10000),
 unmatched integer NOT NULL DEFAULT 0 CHECK(unmatched BETWEEN 0 AND result_count),
 UNIQUE(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,project_id,credential_id) REFERENCES qali.ci_credentials(workspace_id,project_id,id)
);
SELECT qali.enable_workspace_isolation('qali.automation_runs');
REVOKE DELETE ON qali.automation_runs FROM qali_app;

CREATE TABLE qali.automation_results (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 run_id uuid NOT NULL,
 seq integer NOT NULL CHECK(seq BETWEEN 1 AND 10000),
 case_id uuid,
 version integer,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 status text NOT NULL CHECK(status IN ('passed','failed','blocked','skipped')),
 failure_kind text NOT NULL CHECK(failure_kind IN ('','error','failure')),
 duration_ms bigint NOT NULL CHECK(duration_ms BETWEEN 0 AND 900719925474),
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,project_id,id),
 UNIQUE(workspace_id,project_id,run_id,seq),
 FOREIGN KEY(workspace_id,project_id,run_id) REFERENCES qali.automation_runs(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,project_id,case_id,version) REFERENCES qali.case_revisions(workspace_id,project_id,case_id,version),
 CHECK((case_id IS NULL)=(version IS NULL))
);
SELECT qali.enable_workspace_isolation('qali.automation_results');
REVOKE UPDATE,DELETE ON qali.automation_results FROM qali_app;

CREATE TABLE qali.automation_replays (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 credential_id uuid NOT NULL,
 operation text NOT NULL,
 key_hash bytea NOT NULL CHECK(length(key_hash)=32),
 fingerprint bytea NOT NULL CHECK(length(fingerprint)=32),
 response jsonb NOT NULL,
 expires_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,credential_id,operation,key_hash),
 FOREIGN KEY(workspace_id,project_id,credential_id) REFERENCES qali.ci_credentials(workspace_id,project_id,id)
);
CREATE INDEX automation_expiry ON qali.automation_replays(workspace_id,expires_at);
SELECT qali.enable_workspace_isolation('qali.automation_replays');
REVOKE UPDATE ON qali.automation_replays FROM qali_app;

CREATE TABLE qali.automation_artifacts (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 result_id uuid NOT NULL,
 object_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,project_id,result_id),
 UNIQUE(workspace_id,object_id),
 FOREIGN KEY(workspace_id,project_id,result_id) REFERENCES qali.automation_results(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,object_id) REFERENCES qali.attachment_objects(workspace_id,id)
);
SELECT qali.enable_workspace_isolation('qali.automation_artifacts');
REVOKE UPDATE,DELETE ON qali.automation_artifacts FROM qali_app;

-- +goose Down
DROP TABLE qali.automation_artifacts;
DROP TABLE qali.automation_replays;
DROP TABLE qali.automation_results;
DROP TABLE qali.automation_runs;
DROP TABLE qali.ci_credentials;
DROP TABLE qali.ci_routes;
