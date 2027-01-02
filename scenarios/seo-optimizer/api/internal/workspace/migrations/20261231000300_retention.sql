-- +goose Up
-- Installation IDs travel with a database backup. A URL, a local subject or
-- a project UUID alone is never sufficient authority to erase a row.
CREATE TABLE seo_installation (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid()
);
INSERT INTO seo_installation DEFAULT VALUES;

-- Deliberately survives project deletion. No name, owner, URL, credentials,
-- request content, personal data or third-party payload belongs here.
CREATE TABLE seo_erasure_receipts (
 installation_id uuid NOT NULL REFERENCES seo_installation(id),
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>1),
 deleted_at timestamptz NOT NULL,
 purged_at timestamptz NOT NULL,
 backup_expiry timestamptz,
 pending_owners text[] NOT NULL,
 PRIMARY KEY(installation_id,workspace_id,project_id),
 CHECK (purged_at >= deleted_at + interval '168 hours'),
 CHECK (backup_expiry IS NULL OR backup_expiry >= purged_at),
 CHECK (cardinality(pending_owners)<=6 AND array_position(pending_owners,NULL) IS NULL
   AND pending_owners <@ ARRAY['agent-manager','device-control','personal-planner','channel-manager','content-desk','search-console'])
);
-- No ordinary runtime membership is allowed on the maintenance ledger.
ALTER TABLE seo_installation ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_installation FORCE ROW LEVEL SECURITY;
ALTER TABLE seo_erasure_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_erasure_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_installation_owner ON seo_installation USING(
 current_user=pg_get_userbyid((SELECT relowner FROM pg_class WHERE oid='seo_installation'::regclass)));
CREATE POLICY seo_receipt_owner ON seo_erasure_receipts USING(
 current_user=pg_get_userbyid((SELECT relowner FROM pg_class WHERE oid='seo_erasure_receipts'::regclass)));

-- Restrictive even if a blanket DML grant was made on the workspace tables.
-- The maintenance owner must write or import a matching receipt first.
CREATE POLICY seo_erasure_required ON seo_projects AS RESTRICTIVE FOR DELETE
 USING(EXISTS(SELECT FROM seo_erasure_receipts r
  WHERE r.workspace_id=seo_projects.workspace_id AND r.project_id=seo_projects.id
  AND r.revision>=seo_projects.revision));

-- +goose StatementBegin
CREATE FUNCTION seo_purge_expired(
 expected_installation uuid, expected_workspace uuid, expected_project uuid,
 expected_revision bigint, owner_subject text, backup_expiry timestamptz,
 pending_owners text[], replay boolean DEFAULT false
) RETURNS boolean LANGUAGE plpgsql SECURITY INVOKER AS $$
DECLARE
 target seo_projects%ROWTYPE;
 proof seo_erasure_receipts%ROWTYPE;
 observed_at timestamptz;
BEGIN
 -- Invoker rights only. Require both the function privilege and the schema
 -- owner's role. General workspace clients cannot issue maintenance commands.
 IF current_user<>pg_get_userbyid((SELECT relowner FROM pg_class WHERE oid='seo_erasure_receipts'::regclass))
    OR NOT EXISTS(SELECT FROM seo_installation WHERE id=expected_installation)
    OR expected_revision IS NULL OR expected_revision<=1 OR replay IS NULL THEN
   RAISE EXCEPTION 'Invalid erasure scope or role' USING ERRCODE='42501';
 END IF;
 PERFORM set_config('opt.actor',owner_subject,true),
         set_config('opt.tenant',expected_workspace::text,true),
         set_config('opt.project',expected_project::text,true);
 IF NOT EXISTS(SELECT FROM seo_workspaces w WHERE w.id=expected_workspace AND w.owner_subject=seo_purge_expired.owner_subject) THEN
   RAISE EXCEPTION 'Workspace owner mismatch' USING ERRCODE='42501';
 END IF;
 SELECT * INTO target FROM seo_projects p WHERE p.workspace_id=expected_workspace AND p.id=expected_project FOR UPDATE;
 SELECT * INTO proof FROM seo_erasure_receipts r WHERE r.installation_id=expected_installation
   AND r.workspace_id=expected_workspace AND r.project_id=expected_project;
 IF proof.revision IS NOT NULL AND proof.revision<>expected_revision THEN
   RAISE EXCEPTION 'Erasure revision mismatch';
 END IF;
 IF target.id IS NULL AND proof.revision=expected_revision THEN RETURN false; END IF;
 IF target.id IS NULL OR target.revision>expected_revision THEN
   RAISE EXCEPTION 'Project absent or revision changed';
 END IF;
 observed_at:=clock_timestamp();
 IF replay THEN
   -- A backup predating deletion may still have an active project.
   IF proof.revision IS NULL OR proof.purged_at>observed_at THEN
     RAISE EXCEPTION 'Restore requires a previously authorized erasure receipt';
   END IF;
 ELSE
   IF target.revision<>expected_revision OR target.deleted_at IS NULL OR
      target.deleted_at+interval '168 hours'>observed_at THEN
     RAISE EXCEPTION 'Deletion missing, revision changed or recovery window still open';
   END IF;
   INSERT INTO seo_erasure_receipts VALUES(expected_installation,expected_workspace,expected_project,
     expected_revision,target.deleted_at,observed_at,backup_expiry,pending_owners);
 END IF;
 IF EXISTS(SELECT FROM seo_batches WHERE workspace_id=expected_workspace AND project_id=expected_project
     AND state IN ('queued','running','stopping','reconciling')) THEN
   RAISE EXCEPTION 'Reconcile outstanding work before erasure';
 END IF;
 UPDATE seo_workspaces SET settings=settings-'preferred',settings_revision=settings_revision+1,settings_at=observed_at
   WHERE id=expected_workspace AND settings->>'preferred'=expected_project::text;
 DELETE FROM seo_projects WHERE workspace_id=expected_workspace AND id=expected_project;
 IF NOT FOUND THEN RAISE EXCEPTION 'Erasure refused'; END IF;
 RETURN true;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION seo_purge_expired(uuid,uuid,uuid,bigint,text,timestamptz,text[],boolean) FROM PUBLIC;

-- The catalog can list a tenant's projects. Once bound, the same transaction
-- can only read its selected project's metadata and children.
CREATE POLICY seo_bound_project ON seo_projects AS RESTRICTIVE
 USING(COALESCE(current_setting('opt.project',true),'') IN ('',id::text));

-- Expired payloads remain inaccessible to a non-owner login even before
-- authorized maintenance. Recovery only needs project and property metadata.
CREATE POLICY seo_active_payload ON seo_records AS RESTRICTIVE
 USING(EXISTS(SELECT FROM seo_projects p WHERE p.workspace_id=seo_records.workspace_id
 AND p.id=seo_records.project_id AND p.deleted_at IS NULL));
