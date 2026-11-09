-- +goose Up
CREATE TABLE qali.attachment_workspace_keys (
 workspace_id uuid PRIMARY KEY REFERENCES qali.workspaces(id),
 id text NOT NULL,
 kek_version integer NOT NULL CHECK(kek_version>0),
 nonce bytea NOT NULL CHECK(length(nonce)=12),
 ciphertext bytea NOT NULL CHECK(length(ciphertext)=48),
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id)
);
SELECT qali.enable_workspace_isolation('qali.attachment_workspace_keys');
CREATE TABLE qali.attachment_quotas (
 workspace_id uuid PRIMARY KEY REFERENCES qali.workspaces(id),
 used_bytes bigint NOT NULL CHECK(used_bytes>=0)
);
SELECT qali.enable_workspace_isolation('qali.attachment_quotas');
CREATE TABLE qali.attachment_objects (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES qali.workspaces(id),
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 media_type text NOT NULL CHECK(media_type IN ('image/png','image/jpeg','application/pdf','text/plain','text/csv')),
 size_bytes bigint NOT NULL CHECK(size_bytes BETWEEN 1 AND 67108864),
 checksum text NOT NULL DEFAULT '' CHECK(checksum='' OR checksum~'^[a-f0-9]{64}$'),
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','ready')),
 dek_id text NOT NULL,
 key_nonce bytea NOT NULL CHECK(length(key_nonce)=12),
 key_ciphertext bytea NOT NULL CHECK(length(key_ciphertext)=48),
 created_by uuid NOT NULL,
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id),
 CHECK(state='pending' OR checksum<>''),
 FOREIGN KEY(workspace_id,dek_id) REFERENCES qali.attachment_workspace_keys(workspace_id,id),
 FOREIGN KEY(workspace_id,created_by) REFERENCES qali.workspace_members(workspace_id,user_id)
);
CREATE INDEX attachment_objects_pending ON qali.attachment_objects(workspace_id,created_at,id) WHERE state='pending';
SELECT qali.enable_workspace_isolation('qali.attachment_objects');
CREATE TABLE qali.case_revision_attachments (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 case_id uuid NOT NULL,
 version integer NOT NULL,
 object_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,project_id,case_id,version,object_id),
 FOREIGN KEY(workspace_id,project_id,case_id,version) REFERENCES qali.case_revisions(workspace_id,project_id,case_id,version),
 FOREIGN KEY(workspace_id,object_id) REFERENCES qali.attachment_objects(workspace_id,id)
);
CREATE INDEX case_revision_attachments_object ON qali.case_revision_attachments(workspace_id,object_id);
SELECT qali.enable_workspace_isolation('qali.case_revision_attachments');

-- References can be assembled only in the transaction that created their
-- immutable revision. Once committed, neither insertion nor removal is allowed.
-- +goose StatementBegin
CREATE FUNCTION qali.guard_attachment_revision() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE w uuid; p uuid; c uuid; v integer;
BEGIN
 IF TG_OP='DELETE' THEN w:=OLD.workspace_id;p:=OLD.project_id;c:=OLD.case_id;v:=OLD.version;
 ELSE w:=NEW.workspace_id;p:=NEW.project_id;c:=NEW.case_id;v:=NEW.version; END IF;
 IF TG_OP='UPDATE' OR NOT EXISTS (
   SELECT 1 FROM qali.case_revisions r WHERE r.workspace_id=w AND r.project_id=p
   AND r.case_id=c AND r.version=v AND r.xmin=pg_current_xact_id()::xid
 ) THEN RAISE EXCEPTION 'immutable attachment revision' USING ERRCODE='42501'; END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER attachment_revision_immutable BEFORE INSERT OR UPDATE OR DELETE ON qali.case_revision_attachments
FOR EACH ROW EXECUTE FUNCTION qali.guard_attachment_revision();

-- +goose Down
DROP TABLE qali.case_revision_attachments;
DROP FUNCTION qali.guard_attachment_revision();
DROP TABLE qali.attachment_objects;
DROP TABLE qali.attachment_quotas;
DROP TABLE qali.attachment_workspace_keys;
