-- Explicit actor grants; pre-existing documents have no implied owner or grant.
CREATE TABLE IF NOT EXISTS document_content_grants (
  document_id TEXT NOT NULL,
  owner_subject TEXT NOT NULL,
  actor_kind TEXT NOT NULL,
  actor_source TEXT NOT NULL,
  actor_issuer TEXT NOT NULL,
  actor_subject TEXT NOT NULL,
  expires_at_unix INTEGER NOT NULL,
  PRIMARY KEY (document_id, owner_subject, actor_kind, actor_source, actor_issuer, actor_subject)
);

-- A delegated grant is valid only while the exact granting human grant remains live.
CREATE TABLE IF NOT EXISTS document_content_delegations (
  document_id TEXT NOT NULL,
  owner_subject TEXT NOT NULL,
  agent_run_id TEXT NOT NULL,
  grantor_kind TEXT NOT NULL,
  grantor_source TEXT NOT NULL,
  grantor_issuer TEXT NOT NULL,
  grantor_subject TEXT NOT NULL,
  expires_at_unix INTEGER NOT NULL,
  PRIMARY KEY (document_id, owner_subject, agent_run_id, grantor_kind, grantor_source, grantor_issuer, grantor_subject)
);

-- Removing a parent grant permanently removes its delegations, so a later
-- independently issued parent grant cannot resurrect old agent authority.
CREATE TRIGGER IF NOT EXISTS document_content_grant_delete_delegations
AFTER DELETE ON document_content_grants
BEGIN
  DELETE FROM document_content_delegations
  WHERE document_id=OLD.document_id AND owner_subject=OLD.owner_subject
    AND grantor_kind=OLD.actor_kind AND grantor_source=OLD.actor_source
    AND grantor_issuer=OLD.actor_issuer AND grantor_subject=OLD.actor_subject;
END;
