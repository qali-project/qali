-- name: Suite :one
SELECT * FROM qali.suites
WHERE workspace_id = qali.current_workspace() AND project_id = sqlc.arg(project_id) AND id = sqlc.arg(id);

-- name: Suites :many
SELECT * FROM qali.suites
WHERE workspace_id = qali.current_workspace() AND project_id = sqlc.arg(project_id)
 AND (deleted_at IS NOT NULL) = sqlc.arg(deleted)::boolean AND (position, id) > (sqlc.arg(after_position)::integer, sqlc.arg(after)::uuid)
ORDER BY position, id LIMIT sqlc.arg(row_limit);

-- name: InsertSuite :exec
INSERT INTO qali.suites (id, workspace_id, project_id, parent_id, name, position, created_by, created_at, updated_at)
VALUES (sqlc.arg(id), qali.current_workspace(), sqlc.arg(project_id), sqlc.narg(parent_id), sqlc.arg(name), sqlc.arg(position), sqlc.arg(created_by), sqlc.arg(at), sqlc.arg(at));

-- name: SaveSuite :exec
UPDATE qali.suites SET parent_id = sqlc.narg(parent_id), name = sqlc.arg(name), position = sqlc.arg(position),
 version = version + 1, deleted_at = sqlc.narg(deleted_at), updated_at = sqlc.arg(at)
WHERE workspace_id = qali.current_workspace() AND project_id = sqlc.arg(project_id) AND id = sqlc.arg(id);

-- name: SuiteNotEmpty :one
SELECT EXISTS (SELECT 1 FROM qali.suites s WHERE s.workspace_id = qali.current_workspace() AND s.project_id = sqlc.arg(project_id) AND s.parent_id = sqlc.arg(id) AND s.deleted_at IS NULL)
 OR EXISTS (SELECT 1 FROM qali.test_cases c WHERE c.workspace_id = qali.current_workspace() AND c.project_id = sqlc.arg(project_id) AND c.suite_id = sqlc.arg(id) AND c.deleted_at IS NULL)::boolean AS occupied;

-- name: SuiteHeight :one
WITH RECURSIVE subtree AS (
 SELECT root.id, 1::integer AS depth FROM qali.suites root
 WHERE root.workspace_id = qali.current_workspace() AND root.project_id = sqlc.arg(project_id) AND root.id = sqlc.arg(id)
 UNION ALL
 SELECT s.id, t.depth + 1 FROM qali.suites s JOIN subtree t ON s.parent_id = t.id
 WHERE s.workspace_id = qali.current_workspace() AND s.project_id = sqlc.arg(project_id) AND t.depth < 33
)
SELECT COALESCE(max(depth), 1)::integer AS height FROM subtree;

-- name: NextNumber :one
INSERT INTO qali.repository_counters (workspace_id, project_id, last_number)
VALUES (qali.current_workspace(), sqlc.arg(project_id), 1)
ON CONFLICT (workspace_id, project_id) DO UPDATE SET last_number = qali.repository_counters.last_number + 1
RETURNING last_number;

-- name: GetCase :one
SELECT c.*, r.content FROM qali.test_cases c
JOIN qali.case_revisions r ON (r.workspace_id, r.project_id, r.case_id, r.version) = (c.workspace_id, c.project_id, c.id, c.version)
WHERE c.workspace_id = qali.current_workspace() AND c.project_id = sqlc.arg(project_id) AND c.id = sqlc.arg(id);

-- name: Cases :many
SELECT c.*, r.content FROM qali.test_cases c
JOIN qali.case_revisions r ON (r.workspace_id, r.project_id, r.case_id, r.version) = (c.workspace_id, c.project_id, c.id, c.version)
WHERE c.workspace_id = qali.current_workspace() AND c.project_id = sqlc.arg(project_id) AND (c.position, c.id) > (sqlc.arg(after_position)::integer, sqlc.arg(after)::uuid)
 AND (c.deleted_at IS NOT NULL) = sqlc.arg(deleted)::boolean
 AND (sqlc.arg(search)::text = '' OR r.search_document @@ websearch_to_tsquery('simple', sqlc.arg(search)))
 AND (sqlc.arg(status)::text = '' OR r.status = sqlc.arg(status))
 AND (sqlc.arg(tag)::text = '' OR sqlc.arg(tag) = ANY(r.tags))
 AND (sqlc.narg(suite_id)::uuid IS NULL OR c.suite_id = sqlc.narg(suite_id))
ORDER BY c.position, c.id LIMIT sqlc.arg(row_limit);

-- name: InsertCase :exec
INSERT INTO qali.test_cases (id, workspace_id, project_id, suite_id, number, position, created_by, created_at, updated_at)
VALUES (sqlc.arg(id), qali.current_workspace(), sqlc.arg(project_id), sqlc.narg(suite_id), sqlc.arg(number), sqlc.arg(position), sqlc.arg(created_by), sqlc.arg(at), sqlc.arg(at));

-- name: SaveCase :exec
UPDATE qali.test_cases SET suite_id = sqlc.narg(suite_id), position = sqlc.arg(position), version = version + 1,
 deleted_at = sqlc.narg(deleted_at), updated_at = sqlc.arg(at)
WHERE workspace_id = qali.current_workspace() AND project_id = sqlc.arg(project_id) AND id = sqlc.arg(id);

-- name: InsertRevision :exec
INSERT INTO qali.case_revisions (id, workspace_id, project_id, case_id, version, content, title, status, tags, search_document, created_by, created_at, change)
VALUES (sqlc.arg(id), qali.current_workspace(), sqlc.arg(project_id), sqlc.arg(case_id), sqlc.arg(version), sqlc.arg(content), sqlc.arg(title), sqlc.arg(status), sqlc.arg(tags), to_tsvector('simple', sqlc.arg(search_text)::text), sqlc.arg(created_by), sqlc.arg(at), sqlc.arg(change));

-- name: Revision :one
SELECT * FROM qali.case_revisions WHERE workspace_id = qali.current_workspace() AND project_id = sqlc.arg(project_id) AND case_id = sqlc.arg(case_id) AND id = sqlc.arg(id);

-- name: Revisions :many
SELECT * FROM qali.case_revisions WHERE workspace_id = qali.current_workspace() AND project_id = sqlc.arg(project_id) AND case_id = sqlc.arg(case_id) AND id > sqlc.arg(after)
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: Templates :many
SELECT * FROM qali.run_templates
WHERE workspace_id=qali.current_workspace() AND project_id=sqlc.arg(project_id)
 AND kind=sqlc.arg(kind) AND deleted_at IS NULL AND id>sqlc.arg(after)
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: Template :one
SELECT * FROM qali.run_templates
WHERE workspace_id=qali.current_workspace() AND project_id=sqlc.arg(project_id)
 AND kind=sqlc.arg(kind) AND deleted_at IS NULL AND id=sqlc.arg(id);

-- name: InsertTemplate :one
INSERT INTO qali.run_templates (workspace_id,project_id,id,kind,name,case_ids,created_by,created_at)
VALUES (qali.current_workspace(),sqlc.arg(project_id),sqlc.arg(id),sqlc.arg(kind),
 sqlc.arg(name),sqlc.arg(case_ids),sqlc.arg(created_by),sqlc.arg(created_at))
RETURNING *;

-- name: SaveTemplate :one
UPDATE qali.run_templates SET name=sqlc.arg(name),case_ids=sqlc.arg(case_ids),
 version=version+1,deleted_at=sqlc.narg(deleted_at)
WHERE workspace_id=qali.current_workspace() AND project_id=sqlc.arg(project_id)
 AND id=sqlc.arg(id) AND deleted_at IS NULL RETURNING *;

-- name: CurrentSelection :many
SELECT id,number,version,deleted_at FROM qali.test_cases
WHERE workspace_id=qali.current_workspace() AND project_id=sqlc.arg(project_id)
 AND id=ANY(sqlc.arg(ids)::uuid[]);

-- name: InsertRun :exec
INSERT INTO qali.test_runs (workspace_id,project_id,id,name,mode,state,plan_id,environment_id,environment_name,created_by,created_at)
VALUES (qali.current_workspace(),sqlc.arg(project_id),sqlc.arg(id),sqlc.arg(name),sqlc.arg(mode),sqlc.arg(state),
 sqlc.narg(plan_id),sqlc.narg(environment_id),sqlc.arg(environment_name),sqlc.arg(created_by),sqlc.arg(created_at));

-- name: InsertRunCase :exec
INSERT INTO qali.run_cases (workspace_id,project_id,run_id,case_id,version,position,display_id,assignee_id)
VALUES (qali.current_workspace(),sqlc.arg(project_id),sqlc.arg(run_id),sqlc.arg(case_id),sqlc.arg(version),
 sqlc.arg(position),sqlc.arg(display_id),sqlc.narg(assignee_id));

-- name: Runs :many
SELECT * FROM qali.test_runs
WHERE workspace_id=qali.current_workspace() AND project_id=sqlc.arg(project_id)
 AND deleted_at IS NULL AND id>sqlc.arg(after)
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: RunSnapshot :many
-- Read metadata and assignments at one statement snapshot, including during reassignment.
SELECT sqlc.embed(t), c.case_id,c.version,c.display_id,c.assignee_id,r.content,
 COALESCE(a.seq,0)::integer AS seq, COALESCE(a.status,'untested')::text AS result_status, COALESCE(a.duration_ms,0)::bigint AS duration_ms
FROM qali.test_runs t
JOIN qali.run_cases c ON (c.workspace_id,c.project_id,c.run_id)=(t.workspace_id,t.project_id,t.id)
JOIN qali.case_revisions r
 ON (r.workspace_id,r.project_id,r.case_id,r.version)=(c.workspace_id,c.project_id,c.case_id,c.version)
LEFT JOIN LATERAL (
 SELECT x.seq,x.status,x.duration_ms FROM qali.result_attempts x
 WHERE (x.workspace_id,x.project_id,x.run_id,x.case_id)=(c.workspace_id,c.project_id,c.run_id,c.case_id)
 ORDER BY x.seq DESC LIMIT 1
) a ON true
WHERE t.workspace_id=qali.current_workspace() AND t.project_id=sqlc.arg(project_id)
 AND t.id=sqlc.arg(id) AND t.deleted_at IS NULL
ORDER BY c.position;

-- name: SaveRun :exec
UPDATE qali.test_runs SET state=sqlc.arg(state),version=version+1,deleted_at=sqlc.narg(deleted_at)
WHERE workspace_id=qali.current_workspace() AND project_id=sqlc.arg(project_id)
 AND id=sqlc.arg(id) AND deleted_at IS NULL;

-- name: AssignRunCase :execrows
UPDATE qali.run_cases SET assignee_id=sqlc.narg(assignee_id)
WHERE workspace_id=qali.current_workspace() AND project_id=sqlc.arg(project_id)
 AND run_id=sqlc.arg(run_id) AND case_id=sqlc.arg(case_id);

-- name: InsertAttempt :exec
INSERT INTO qali.result_attempts(workspace_id,project_id,run_id,case_id,id,seq,status,duration_ms,comment,steps,created_by,created_at)
VALUES(qali.current_workspace(),@project_id,@run_id,@case_id,@id,@seq,@status,@duration_ms,@comment,@steps,@created_by,@created_at);

-- name: SaveReplayKey :exec
INSERT INTO qali.result_replay_keys(workspace_id,project_id,attempt_id,created_by,key_hash,expires_at)
VALUES(qali.current_workspace(),@project_id,@attempt_id,@created_by,@key_hash,@expires_at);

-- name: ExpireReplayKeys :execrows
DELETE FROM qali.result_replay_keys WHERE workspace_id=qali.current_workspace() AND expires_at<=sqlc.arg(cutoff);

-- name: ReadAttempt :one
SELECT * FROM qali.result_attempts WHERE workspace_id=qali.current_workspace()
 AND project_id = @project_id AND run_id = @run_id AND case_id = @case_id AND seq = @seq;

-- name: ReplayAttempt :one
SELECT a.* FROM qali.result_replay_keys k JOIN qali.result_attempts a
 ON (a.workspace_id,a.project_id,a.id)=(k.workspace_id,k.project_id,k.attempt_id)
WHERE k.workspace_id=qali.current_workspace() AND k.created_by = @created_by AND k.key_hash = @key_hash;

-- name: AttemptTarget :one
SELECT * FROM qali.result_attempts WHERE workspace_id=qali.current_workspace()
 AND project_id = @project_id AND id = @id;

-- name: AttemptDefect :one
SELECT * FROM qali.defects WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND attempt_id = @attempt_id;

-- name: CreateDefect :one
INSERT INTO qali.defects(workspace_id,project_id,attempt_id,id,title,state,created_by,created_at)
VALUES(qali.current_workspace(),@project_id,@attempt_id,@id,@title,'open',@created_by,@created_at) RETURNING *;

-- name: ChangeDefect :one
UPDATE qali.defects SET state = @state,version=version+1 WHERE workspace_id=qali.current_workspace()
 AND project_id = @project_id AND attempt_id = @attempt_id AND version = @version RETURNING *;

-- name: SetCILookup :exec
SELECT set_config('qali.ci_lookup',sqlc.arg(lookup_id)::text,true);

-- name: CIWorkspace :one
SELECT workspace_id FROM qali.ci_routes WHERE lookup_id = @lookup_id;

-- name: AddCIRoute :exec
INSERT INTO qali.ci_routes(workspace_id,lookup_id) VALUES(qali.current_workspace(),@lookup_id);

-- name: AddCI :exec
INSERT INTO qali.ci_credentials(workspace_id,project_id,id,holder,name,scopes,lookup_id,verifier,key_version,created_at,expires_at)
VALUES(qali.current_workspace(),@project_id,@id,@holder,@name,@scopes,@lookup_id,@verifier,@key_version,@created_at,@expires_at);

-- name: LookupCI :one
SELECT * FROM qali.ci_credentials WHERE workspace_id=qali.current_workspace() AND lookup_id = @lookup_id;

-- name: ListCI :many
SELECT * FROM qali.ci_credentials WHERE workspace_id=qali.current_workspace() AND project_id = @project_id
AND revoked_at IS NULL AND expires_at > @at ORDER BY created_at DESC LIMIT 100;

-- name: RevokeCI :one
UPDATE qali.ci_credentials SET revoked_at = @at::timestamptz,verifier=NULL
WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id AND revoked_at IS NULL RETURNING *;

-- name: TouchCI :exec
UPDATE qali.ci_credentials SET last_used_at = @at::timestamptz
WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id;

-- name: ExpireCI :exec
UPDATE qali.ci_credentials SET verifier=NULL
WHERE workspace_id=qali.current_workspace() AND expires_at <= @at AND verifier IS NOT NULL;

-- name: InsertAutomationRun :exec
INSERT INTO qali.automation_runs(workspace_id,project_id,id,credential_id,name,created_at,heartbeat_at)
VALUES(qali.current_workspace(),@project_id,@id,@credential_id,@name,@at,@at);

-- name: AutomationRun :one
SELECT * FROM qali.automation_runs WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id;

-- name: AutomationRuns :many
SELECT * FROM qali.automation_runs WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id > @after
ORDER BY id LIMIT @row_limit;

-- name: UpdateAutomationRun :exec
UPDATE qali.automation_runs SET heartbeat_at = @heartbeat_at,completed_at = sqlc.narg(completed_at),result_count = @result_count,unmatched = @unmatched
WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id;

-- name: AddAutomationResult :exec
INSERT INTO qali.automation_results(workspace_id,project_id,run_id,id,seq,name,status,duration_ms,failure_kind,case_id,version,created_at)
VALUES(qali.current_workspace(),@project_id,@run_id,@id,@seq,@name,@status,@duration_ms,@failure_kind,sqlc.narg(case_id),sqlc.narg(version),@at);

-- name: AutomationResults :many
SELECT r.*,EXISTS(SELECT 1 FROM qali.automation_artifacts a
 WHERE (a.workspace_id,a.project_id,a.result_id)=(r.workspace_id,r.project_id,r.id)) AS has_artifact
FROM qali.automation_results r WHERE r.workspace_id=qali.current_workspace() AND r.project_id = @project_id AND r.run_id = @run_id
AND r.id > @after ORDER BY r.id LIMIT @row_limit;

-- name: AutomationResultRun :one
SELECT run_id FROM qali.automation_results WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id;

-- name: FindCIReplay :one
SELECT fingerprint,response FROM qali.automation_replays
WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND credential_id = @credential_id
 AND operation = @operation AND key_hash = @key_hash;

-- name: StoreCIReplay :exec
INSERT INTO qali.automation_replays(workspace_id,project_id,credential_id,operation,key_hash,fingerprint,response,expires_at)
VALUES(qali.current_workspace(),@project_id,@credential_id,@operation,@key_hash,@fingerprint,@response,@expires_at);

-- name: ExpireCIReplay :execrows
DELETE FROM qali.automation_replays WHERE workspace_id=qali.current_workspace() AND expires_at <= @at;
