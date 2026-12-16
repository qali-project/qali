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
UPDATE qali.test_runs SET
 completed_at=COALESCE(completed_at,sqlc.narg(completed_at)),
 state=sqlc.arg(state),version=version+1,deleted_at=sqlc.narg(deleted_at)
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

-- name: ReportPage :many
-- Limit runs before reading their current results. Keep a single statement snapshot.
WITH history AS (
 SELECT m.id,m.name,m.state,m.created_at,m.completed_at,'manual'::text AS source
 FROM qali.test_runs m
 WHERE m.workspace_id=qali.current_workspace() AND m.project_id = @project_id AND m.deleted_at IS NULL
 UNION ALL
 SELECT a.id,a.name,CASE WHEN a.completed_at IS NULL THEN 'active' ELSE 'completed' END,
 a.created_at,a.completed_at,'automated'::text
 FROM qali.automation_runs a
 WHERE a.workspace_id=qali.current_workspace() AND a.project_id = @project_id
), selected AS (
 SELECT * FROM history h
 WHERE (@source_filter::text='' OR h.source = @source_filter)
 AND (@state_filter::text='' OR h.state = @state_filter)
 AND (h.created_at,h.id)<(@before_time::timestamptz,@before_id::uuid)
 ORDER BY h.created_at DESC,h.id DESC LIMIT @row_limit
)
SELECT s.id,s.name,s.state,s.created_at,s.source,
 COALESCE(EXTRACT(epoch FROM (s.completed_at-s.created_at))*1000,-1)::bigint AS elapsed_ms,
 COALESCE(g.status,'')::text AS outcome,COALESCE(g.cases,0)::integer AS cases,
 COALESCE(g.ms,0)::bigint AS duration_ms, COALESCE(g.retries,0)::integer AS retries,
 CASE WHEN s.source='manual' THEN (
 SELECT count(*) FROM qali.result_attempts x JOIN qali.defects d
 ON (d.workspace_id,d.project_id,d.attempt_id)=(x.workspace_id,x.project_id,x.id)
 WHERE x.workspace_id=qali.current_workspace() AND x.project_id = @project_id AND x.run_id=s.id
 ) ELSE 0 END::integer AS defects
FROM selected s
LEFT JOIN LATERAL (
 SELECT current_results.status,count(*) AS cases,sum(current_results.duration_ms) AS ms,sum(current_results.retries) AS retries
 FROM (
 SELECT COALESCE(latest.status,'untested') AS status,latest.duration_ms,latest.seq-1 AS retries
 FROM qali.run_cases c LEFT JOIN LATERAL (
 SELECT x.status,x.duration_ms,x.seq FROM qali.result_attempts x
 WHERE (x.workspace_id,x.project_id,x.run_id,x.case_id)=(c.workspace_id,c.project_id,c.run_id,c.case_id)
 ORDER BY x.seq DESC LIMIT 1
 ) latest ON true
 WHERE s.source='manual' AND c.workspace_id=qali.current_workspace() AND c.project_id = @project_id AND c.run_id=s.id
 UNION ALL
 SELECT ranked.status,ranked.duration_ms,ranked.retries FROM (
 SELECT ar.status,ar.duration_ms,
 count(*) OVER test_key - 1 AS retries, row_number() OVER (test_key ORDER BY ar.seq DESC) AS position
 FROM qali.automation_results ar
 WHERE s.source='automated' AND ar.workspace_id=qali.current_workspace() AND ar.project_id = @project_id AND ar.run_id=s.id
 WINDOW test_key AS (PARTITION BY ar.case_id, CASE WHEN ar.case_id IS NULL THEN ar.name END)
 ) ranked WHERE ranked.position=1
 ) current_results GROUP BY current_results.status
) g ON true
ORDER BY s.created_at DESC,s.id DESC;

-- name: Installations :many
SELECT * FROM qali.project_integrations WHERE workspace_id=qali.current_workspace() AND project_id = @project_id ORDER BY kind;

-- name: Installation :one
SELECT i.* FROM qali.project_integrations i JOIN qali.projects p ON (p.workspace_id,p.id)=(i.workspace_id,i.project_id)
WHERE i.workspace_id=qali.current_workspace() AND i.project_id = @project_id AND i.kind = @kind AND p.deleted_at IS NULL AND p.archived_at IS NULL;

-- name: AddInstallation :exec
INSERT INTO qali.project_integrations(workspace_id,project_id,id,kind,sealed) VALUES(qali.current_workspace(),@project_id,@id,@kind,@sealed);

-- name: RotateInstallation :one
UPDATE qali.project_integrations SET sealed = @sealed, revision=revision+1 WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id RETURNING id;

-- name: RemoveInstallation :one
DELETE FROM qali.project_integrations WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id RETURNING id;

-- name: QueueHook :one
INSERT INTO qali.deliveries(workspace_id,project_id,installation_id,id,event,target_id,created_at)
SELECT i.workspace_id,i.project_id,i.id,@id::uuid,@event::text,@target_id::uuid,@created_at::timestamptz FROM qali.project_integrations i
WHERE i.workspace_id=qali.current_workspace() AND i.project_id = @project_id AND i.kind='webhook'
RETURNING id;

-- name: Deliveries :many
SELECT * FROM qali.deliveries WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND created_at >= @since ORDER BY created_at DESC,id DESC LIMIT 100;

-- name: Delivery :one
SELECT * FROM qali.deliveries WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id AND generation = @generation AND state IN ('pending','retry');

-- name: SaveDelivery :execrows
UPDATE qali.deliveries SET state = @state,attempts = @attempts,code = @code
WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id AND generation = @generation AND state IN ('pending','retry') AND attempts < @attempts;

-- name: ResetDelivery :one
UPDATE qali.deliveries SET state='pending',attempts=0,code=0,generation=generation+1
WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND id = @id AND state='dead' RETURNING generation;

-- name: ReserveIssue :exec
INSERT INTO qali.jira_links(workspace_id,project_id,installation_id,attempt_id,issue_key)
VALUES(qali.current_workspace(),@project_id,@installation_id,@attempt_id,@issue_key);

-- name: IssueLink :one
SELECT * FROM qali.jira_links WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND attempt_id = @attempt_id;

-- name: RemoteLink :one
SELECT * FROM qali.jira_links WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND installation_id = @installation_id AND issue_key = @issue_key;

-- name: UpdateLink :execrows
UPDATE qali.jira_links SET issue_key = @issue_key,remote_at = @updated::timestamptz
WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND installation_id = @installation_id AND attempt_id = @attempt_id
AND (issue_key = @issue_key OR issue_key = @pending::text) AND (remote_at IS NULL OR remote_at < @updated);

-- name: RecordCallback :execrows
INSERT INTO qali.integration_receipts(workspace_id,project_id,installation_id,id,received_at)
VALUES(qali.current_workspace(),@project_id,@installation_id,@id,@received_at) ON CONFLICT DO NOTHING;

-- name: PurgeDeliveries :exec
DELETE FROM qali.deliveries WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND created_at <= @cutoff;

-- name: PurgeCallbacks :exec
DELETE FROM qali.integration_receipts WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND received_at <= @cutoff;

-- name: AddMCP :exec
INSERT INTO qali.mcp_credentials(workspace_id,project_id,id,holder,name,scope,lookup_id,verifier,key_version,created_at,expires_at)
VALUES(qali.current_workspace(),@project_id,@id,@holder,@name,'mcp:read',@lookup_id,@verifier,@key_version,@created_at,@expires_at);

-- name: LookupMCP :one
SELECT * FROM qali.mcp_credentials WHERE workspace_id=qali.current_workspace() AND lookup_id = @lookup_id;

-- name: TouchMCP :one
UPDATE qali.mcp_credentials SET last_used_at = @at WHERE workspace_id=qali.current_workspace() AND id = @id AND project_id = @project_id AND verifier IS NOT NULL AND expires_at > @at RETURNING id;

-- name: ListMCP :many
SELECT * FROM qali.mcp_credentials WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND holder = @holder AND verifier IS NOT NULL AND expires_at > @at ORDER BY created_at DESC LIMIT 100;

-- name: RevokeMCP :one
UPDATE qali.mcp_credentials SET revoked_at = @at, verifier=NULL WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND holder = @holder AND id = @id AND verifier IS NOT NULL RETURNING id;

-- name: ExpireMCP :exec
UPDATE qali.mcp_credentials SET verifier=NULL WHERE workspace_id=qali.current_workspace() AND expires_at <= @at AND verifier IS NOT NULL;

-- name: MCPRows :many
WITH items AS (
 SELECT c.id,r.title AS label,r.status AS state,c.id AS parent,'cases'::text AS section
 FROM qali.test_cases c JOIN qali.case_revisions r ON (r.workspace_id,r.project_id,r.case_id,r.version)=(c.workspace_id,c.project_id,c.id,c.version)
 WHERE c.workspace_id=qali.current_workspace() AND c.project_id = @project_id AND c.deleted_at IS NULL
 UNION ALL
 SELECT id,name,state,id,'runs' FROM qali.test_runs WHERE workspace_id=qali.current_workspace() AND project_id = @project_id AND deleted_at IS NULL
 UNION ALL
 SELECT id,name,CASE WHEN completed_at IS NULL THEN 'active' ELSE 'completed' END,id,'runs' FROM qali.automation_runs WHERE workspace_id=qali.current_workspace() AND project_id = @project_id
 UNION ALL
 SELECT a.id,a.case_id::text,a.status,a.run_id,'results' FROM qali.result_attempts a JOIN qali.test_runs t ON (t.workspace_id,t.project_id,t.id)=(a.workspace_id,a.project_id,a.run_id)
 WHERE a.workspace_id=qali.current_workspace() AND a.project_id = @project_id AND t.deleted_at IS NULL
 UNION ALL
 SELECT id,name,status,run_id,'results' FROM qali.automation_results WHERE workspace_id=qali.current_workspace() AND project_id = @project_id
 UNION ALL
 SELECT d.id,d.title,d.state,d.attempt_id,'defects' FROM qali.defects d JOIN qali.result_attempts a ON (a.workspace_id,a.project_id,a.id)=(d.workspace_id,d.project_id,d.attempt_id)
 JOIN qali.test_runs t ON (t.workspace_id,t.project_id,t.id)=(a.workspace_id,a.project_id,a.run_id)
 WHERE d.workspace_id=qali.current_workspace() AND d.project_id = @project_id AND t.deleted_at IS NULL
)
SELECT i.id,i.label,i.state,i.parent FROM items i WHERE i.section = @section::text AND i.id > @after::uuid ORDER BY i.id LIMIT 11;
