-- +goose Up
CREATE TABLE qali.mcp_credentials (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL, project_id uuid NOT NULL, holder uuid NOT NULL,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 scope text NOT NULL CHECK(scope='mcp:read'),
 lookup_id text NOT NULL UNIQUE, verifier bytea CHECK(length(verifier)=32), key_version integer NOT NULL CHECK(key_version>0),
 created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL CHECK(expires_at>created_at AND expires_at<=created_at+interval '2160 hours'),
 last_used_at timestamptz, revoked_at timestamptz,
 FOREIGN KEY(workspace_id,project_id) REFERENCES qali.projects(workspace_id,id),
 FOREIGN KEY(workspace_id,holder) REFERENCES qali.workspace_members(workspace_id,user_id),
 FOREIGN KEY(workspace_id,lookup_id) REFERENCES qali.ci_routes(workspace_id,lookup_id)
);
SELECT qali.enable_workspace_isolation('qali.mcp_credentials');
REVOKE UPDATE,DELETE ON qali.mcp_credentials FROM qali_app;
GRANT UPDATE(last_used_at,revoked_at,verifier) ON qali.mcp_credentials TO qali_app;
CREATE INDEX mcp_active ON qali.mcp_credentials(workspace_id,project_id,holder,expires_at) WHERE verifier IS NOT NULL;

-- +goose Down
DROP TABLE qali.mcp_credentials;
