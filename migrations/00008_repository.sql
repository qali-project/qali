-- +goose Up
ALTER TABLE qali.projects
  ADD COLUMN description text NOT NULL DEFAULT '' CHECK (length(description) <= 10000),
  ADD COLUMN archived_at timestamptz,
  ADD COLUMN deleted_at timestamptz;

CREATE TABLE qali.repository_counters (
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  last_number bigint NOT NULL CHECK (last_number > 0),
  PRIMARY KEY (workspace_id, project_id),
  FOREIGN KEY (workspace_id, project_id) REFERENCES qali.projects (workspace_id, id)
);
SELECT qali.enable_workspace_isolation('qali.repository_counters');

CREATE TABLE qali.suites (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  parent_id uuid,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  position integer NOT NULL CHECK (position >= 0),
  version integer NOT NULL DEFAULT 1 CHECK (version > 0),
  created_by uuid NOT NULL,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  deleted_at timestamptz,
  UNIQUE (workspace_id, project_id, id),
  CHECK (parent_id IS DISTINCT FROM id),
  FOREIGN KEY (workspace_id, project_id) REFERENCES qali.projects (workspace_id, id),
  FOREIGN KEY (workspace_id, project_id, parent_id) REFERENCES qali.suites (workspace_id, project_id, id),
  FOREIGN KEY (workspace_id, created_by) REFERENCES qali.workspace_members (workspace_id, user_id)
);
CREATE INDEX suites_parent_order ON qali.suites (workspace_id, project_id, parent_id, position, id) WHERE deleted_at IS NULL;
SELECT qali.enable_workspace_isolation('qali.suites');

CREATE TABLE qali.test_cases (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  suite_id uuid,
  number bigint NOT NULL CHECK (number > 0),
  position integer NOT NULL CHECK (position >= 0),
  version integer NOT NULL DEFAULT 1 CHECK (version > 0),
  created_by uuid NOT NULL,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  deleted_at timestamptz,
  UNIQUE (workspace_id, project_id, id),
  UNIQUE (workspace_id, project_id, number),
  FOREIGN KEY (workspace_id, project_id) REFERENCES qali.projects (workspace_id, id),
  FOREIGN KEY (workspace_id, project_id, suite_id) REFERENCES qali.suites (workspace_id, project_id, id),
  FOREIGN KEY (workspace_id, created_by) REFERENCES qali.workspace_members (workspace_id, user_id)
);
CREATE INDEX test_cases_suite_order ON qali.test_cases (workspace_id, project_id, suite_id, position, id) WHERE deleted_at IS NULL;
SELECT qali.enable_workspace_isolation('qali.test_cases');

CREATE TABLE qali.case_revisions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  case_id uuid NOT NULL,
  version integer NOT NULL CHECK (version > 0),
  content jsonb NOT NULL CHECK (jsonb_typeof(content) = 'object' AND content->>'schemaVersion' = '1'),
  title text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  status text NOT NULL CHECK (status IN ('draft', 'ready', 'deprecated')),
  tags text[] NOT NULL,
  search_document tsvector NOT NULL,
  created_by uuid NOT NULL,
  created_at timestamptz NOT NULL,
  change text NOT NULL CHECK (change IN ('create', 'update', 'delete', 'restore', 'revision_restore')),
  UNIQUE (workspace_id, project_id, case_id, version),
  FOREIGN KEY (workspace_id, project_id, case_id) REFERENCES qali.test_cases (workspace_id, project_id, id),
  FOREIGN KEY (workspace_id, created_by) REFERENCES qali.workspace_members (workspace_id, user_id)
);
CREATE INDEX case_revisions_search ON qali.case_revisions USING gin (search_document);
SELECT qali.enable_workspace_isolation('qali.case_revisions');
REVOKE UPDATE, DELETE ON qali.case_revisions FROM qali_app;
ALTER TABLE qali.test_cases ADD CONSTRAINT test_cases_current_revision
  FOREIGN KEY (workspace_id, project_id, id, version)
  REFERENCES qali.case_revisions (workspace_id, project_id, case_id, version)
  DEFERRABLE INITIALLY DEFERRED;

-- +goose Down
ALTER TABLE qali.test_cases DROP CONSTRAINT test_cases_current_revision;
DROP TABLE qali.case_revisions;
DROP TABLE qali.test_cases;
DROP TABLE qali.suites;
DROP TABLE qali.repository_counters;
ALTER TABLE qali.projects DROP COLUMN description, DROP COLUMN archived_at, DROP COLUMN deleted_at;
