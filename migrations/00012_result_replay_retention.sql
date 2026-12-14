-- +goose Up
-- Replay keys expire independently of immutable execution history.
CREATE TABLE qali.result_replay_keys (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    created_by uuid NOT NULL,
    key_hash bytea NOT NULL CHECK (length(key_hash)=32),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id,created_by,key_hash),
    FOREIGN KEY (workspace_id,project_id,attempt_id) REFERENCES qali.result_attempts(workspace_id,project_id,id),
    FOREIGN KEY (workspace_id,created_by) REFERENCES qali.workspace_members(workspace_id,user_id)
);
CREATE INDEX result_replay_expiry ON qali.result_replay_keys(workspace_id,expires_at);
ALTER TABLE qali.result_attempts NO FORCE ROW LEVEL SECURITY;
INSERT INTO qali.result_replay_keys(workspace_id,project_id,attempt_id,created_by,key_hash,expires_at)
SELECT workspace_id,project_id,id,created_by,key_hash,created_at+interval '24 hours'
FROM qali.result_attempts WHERE created_at>now()-interval '24 hours';
ALTER TABLE qali.result_attempts FORCE ROW LEVEL SECURITY;
SELECT qali.enable_workspace_isolation('qali.result_replay_keys');
REVOKE UPDATE ON qali.result_replay_keys FROM qali_app;
ALTER TABLE qali.result_attempts DROP COLUMN key_hash;

-- +goose Down
-- Expired keys cannot be recovered. Use a distinct non-replayable placeholder.
ALTER TABLE qali.result_attempts ADD COLUMN key_hash bytea;
ALTER TABLE qali.result_attempts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE qali.result_replay_keys NO FORCE ROW LEVEL SECURITY;
UPDATE qali.result_attempts a SET key_hash=COALESCE(
    (SELECT k.key_hash FROM qali.result_replay_keys k WHERE k.workspace_id=a.workspace_id AND k.attempt_id=a.id),
    sha256(uuid_send(a.id)));
ALTER TABLE qali.result_attempts FORCE ROW LEVEL SECURITY;
ALTER TABLE qali.result_attempts ALTER COLUMN key_hash SET NOT NULL,
    ADD CHECK (length(key_hash)=32), ADD UNIQUE(workspace_id,created_by,key_hash);
DROP TABLE qali.result_replay_keys;
