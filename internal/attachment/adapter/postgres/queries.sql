-- name: ReserveQuota :one
INSERT INTO qali.attachment_quotas(workspace_id,used_bytes)
SELECT qali.current_workspace(),sqlc.arg(size)::bigint WHERE sqlc.arg(size)::bigint<=sqlc.arg(quota)::bigint
ON CONFLICT(workspace_id) DO UPDATE SET used_bytes=qali.attachment_quotas.used_bytes+sqlc.arg(size)::bigint
WHERE qali.attachment_quotas.used_bytes<=sqlc.arg(quota)::bigint-sqlc.arg(size)::bigint
RETURNING used_bytes;

-- name: ReleaseQuota :exec
UPDATE qali.attachment_quotas SET used_bytes=used_bytes-sqlc.arg(size)::bigint
WHERE workspace_id=qali.current_workspace();

-- name: WorkspaceKey :one
SELECT * FROM qali.attachment_workspace_keys WHERE workspace_id=qali.current_workspace();

-- name: InsertWorkspaceKey :exec
INSERT INTO qali.attachment_workspace_keys(workspace_id,id,kek_version,nonce,ciphertext,created_at)
VALUES(qali.current_workspace(),sqlc.arg(id),sqlc.arg(kek_version),sqlc.arg(nonce),sqlc.arg(ciphertext),sqlc.arg(at));

-- name: InsertObject :exec
INSERT INTO qali.attachment_objects(id,workspace_id,name,media_type,size_bytes,dek_id,key_nonce,key_ciphertext,created_by,created_at)
VALUES(sqlc.arg(id),qali.current_workspace(),sqlc.arg(name),sqlc.arg(media_type),sqlc.arg(size_bytes),sqlc.arg(dek_id),sqlc.arg(key_nonce),sqlc.arg(key_ciphertext),sqlc.arg(created_by),sqlc.arg(at));

-- name: Object :one
SELECT * FROM qali.attachment_objects WHERE workspace_id=qali.current_workspace() AND id=sqlc.arg(id);

-- name: LockObject :one
SELECT * FROM qali.attachment_objects WHERE workspace_id=qali.current_workspace() AND id=sqlc.arg(id) FOR UPDATE;

-- name: MarkReady :exec
UPDATE qali.attachment_objects SET state='ready',checksum=sqlc.arg(checksum)
WHERE workspace_id=qali.current_workspace() AND id=sqlc.arg(id);

-- name: DeleteObject :exec
DELETE FROM qali.attachment_objects WHERE workspace_id=qali.current_workspace() AND id=sqlc.arg(id);

-- name: Referenced :one
SELECT EXISTS(SELECT 1 FROM qali.case_revision_attachments a WHERE a.workspace_id=qali.current_workspace() AND a.object_id=sqlc.arg(id)
 UNION ALL SELECT 1 FROM qali.result_evidence b WHERE b.workspace_id=qali.current_workspace() AND b.object_id=sqlc.arg(id)
 UNION ALL SELECT 1 FROM qali.automation_artifacts c WHERE c.workspace_id=qali.current_workspace() AND c.object_id=sqlc.arg(id));

-- name: List :many
SELECT o.* FROM qali.case_revision_attachments l
JOIN qali.attachment_objects o ON (o.workspace_id,o.id)=(l.workspace_id,l.object_id)
WHERE l.workspace_id=qali.current_workspace() AND l.project_id=sqlc.arg(project_id) AND l.case_id=sqlc.arg(case_id) AND l.version=sqlc.arg(version) AND o.state='ready'
ORDER BY o.id LIMIT 201;

-- name: Linked :one
SELECT o.* FROM qali.case_revision_attachments l
JOIN qali.attachment_objects o ON (o.workspace_id,o.id)=(l.workspace_id,l.object_id)
WHERE l.workspace_id=qali.current_workspace() AND l.project_id=sqlc.arg(project_id) AND l.case_id=sqlc.arg(case_id) AND l.version=sqlc.arg(version) AND o.id=sqlc.arg(id) AND o.state='ready';

-- name: Copy :exec
INSERT INTO qali.case_revision_attachments(workspace_id,project_id,case_id,version,object_id)
SELECT l.workspace_id,l.project_id,l.case_id,sqlc.arg(to_version)::integer,l.object_id FROM qali.case_revision_attachments l
WHERE l.workspace_id=qali.current_workspace() AND l.project_id=sqlc.arg(project_id) AND l.case_id=sqlc.arg(case_id) AND l.version=sqlc.arg(from_version)::integer
ON CONFLICT DO NOTHING;

-- name: Link :exec
INSERT INTO qali.case_revision_attachments(workspace_id,project_id,case_id,version,object_id)
VALUES(qali.current_workspace(),sqlc.arg(project_id),sqlc.arg(case_id),sqlc.arg(version),sqlc.arg(id));

-- name: Unlink :exec
DELETE FROM qali.case_revision_attachments WHERE workspace_id=qali.current_workspace()
AND project_id=sqlc.arg(project_id) AND case_id=sqlc.arg(case_id) AND version=sqlc.arg(version) AND object_id=sqlc.arg(id);

-- name: Evidence :many
SELECT o.* FROM qali.result_evidence e JOIN qali.attachment_objects o ON (o.workspace_id,o.id)=(e.workspace_id,e.object_id)
WHERE e.workspace_id=qali.current_workspace() AND e.project_id = @project_id AND e.attempt_id = @attempt_id AND o.state='ready'
ORDER BY o.id LIMIT 201;

-- name: LinkEvidence :exec
INSERT INTO qali.result_evidence(workspace_id,project_id,attempt_id,object_id)
VALUES(qali.current_workspace(),@project_id,@attempt_id,@object_id);

-- name: Artifact :one
SELECT o.* FROM qali.automation_artifacts a JOIN qali.attachment_objects o ON (o.workspace_id,o.id)=(a.workspace_id,a.object_id)
WHERE a.workspace_id=qali.current_workspace() AND a.project_id = @project_id AND a.result_id = @result_id AND o.state='ready';

-- name: AttachArtifact :exec
INSERT INTO qali.automation_artifacts(workspace_id,project_id,result_id,object_id)
VALUES(qali.current_workspace(),@project_id,@result_id,@object_id);
