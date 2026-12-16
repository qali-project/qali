-- +goose Up
CREATE TABLE qali.project_integrations (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, id uuid PRIMARY KEY,
 kind text NOT NULL CHECK(kind IN ('webhook','jira')),
 sealed bytea NOT NULL, revision integer NOT NULL DEFAULT 1,
 UNIQUE(workspace_id,project_id,kind), UNIQUE(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES qali.projects(workspace_id,id)
);
SELECT qali.enable_workspace_isolation('qali.project_integrations');
CREATE TABLE qali.deliveries (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, installation_id uuid NOT NULL,
 id uuid PRIMARY KEY, event text NOT NULL, target_id uuid NOT NULL, created_at timestamptz NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','retry','delivered','dead')),
 attempts integer NOT NULL DEFAULT 0, code integer NOT NULL DEFAULT 0, generation integer NOT NULL DEFAULT 1,
 FOREIGN KEY(workspace_id,project_id,installation_id) REFERENCES qali.project_integrations(workspace_id,project_id,id) ON DELETE CASCADE
);
CREATE INDEX delivery_history ON qali.deliveries(workspace_id,project_id,created_at DESC,id DESC);
SELECT qali.enable_workspace_isolation('qali.deliveries');
CREATE TABLE qali.jira_links (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, installation_id uuid NOT NULL,
 attempt_id uuid NOT NULL, issue_key text NOT NULL, remote_at timestamptz,
 PRIMARY KEY(workspace_id,project_id,attempt_id),
 UNIQUE(workspace_id,project_id,installation_id,issue_key),
 FOREIGN KEY(workspace_id,project_id,installation_id) REFERENCES qali.project_integrations(workspace_id,project_id,id) ON DELETE CASCADE,
 FOREIGN KEY(workspace_id,project_id,attempt_id) REFERENCES qali.defects(workspace_id,project_id,attempt_id)
);
SELECT qali.enable_workspace_isolation('qali.jira_links');
CREATE TABLE qali.integration_receipts (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, installation_id uuid NOT NULL,
 id uuid NOT NULL, received_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,project_id,installation_id,id),
 FOREIGN KEY(workspace_id,project_id,installation_id) REFERENCES qali.project_integrations(workspace_id,project_id,id) ON DELETE CASCADE
);
SELECT qali.enable_workspace_isolation('qali.integration_receipts');

-- +goose Down
DROP TABLE qali.integration_receipts;
DROP TABLE qali.jira_links;
DROP TABLE qali.deliveries;
DROP TABLE qali.project_integrations;
