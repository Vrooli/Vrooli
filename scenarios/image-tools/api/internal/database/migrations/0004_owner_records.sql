-- Prepared photographs and review retry IDs used to have
-- installation-wide primary keys. Preserve all old rows for the home owner,
-- including their admission order. The migration and version commit together.
CREATE TABLE IF NOT EXISTS prepared_photograph (id,json,created_at_unix_ms);
CREATE TABLE IF NOT EXISTS photograph_review_operation (operation_id,request_sha256,photograph_id);
ALTER TABLE prepared_photograph RENAME TO old_prepared_photograph;
ALTER TABLE photograph_review_operation RENAME TO old_photograph_review_operation;

CREATE TABLE prepared_photograph (
  owner_key TEXT NOT NULL, id TEXT NOT NULL, json TEXT NOT NULL, created_at_unix_ms INTEGER NOT NULL,
  PRIMARY KEY(owner_key, id)
);
CREATE TABLE photograph_review_operation (
  owner_key TEXT NOT NULL, operation_id TEXT NOT NULL, request_sha256 TEXT NOT NULL, photograph_id TEXT NOT NULL,
  PRIMARY KEY(owner_key, operation_id)
);

INSERT INTO prepared_photograph SELECT 'personal-local-owner',id,json,created_at_unix_ms FROM old_prepared_photograph ORDER BY rowid;
INSERT INTO photograph_review_operation SELECT 'personal-local-owner',operation_id,request_sha256,photograph_id FROM old_photograph_review_operation;
DROP TABLE old_prepared_photograph;
DROP TABLE old_photograph_review_operation;
