-- Account metadata only. OAuth credentials remain in Integration Hub.
CREATE TABLE IF NOT EXISTS mail_accounts (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  provider_account_id TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  display_name TEXT NOT NULL,
  address TEXT NOT NULL,
  UNIQUE (provider, provider_account_id)
);
-- Explicit object grants are separate from provider scopes and agent run
-- delegation. Only an authorized grant-management operation may write them.
CREATE TABLE IF NOT EXISTS mail_account_read_grants (
  account_id TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
  actor_kind TEXT NOT NULL,
  actor_source TEXT NOT NULL,
  actor_issuer TEXT NOT NULL,
  actor_subject TEXT NOT NULL,
  expires_at_unix INTEGER NOT NULL,
  PRIMARY KEY (account_id, actor_kind, actor_source, actor_issuer, actor_subject)
);

-- A registration is tied to the exact owner and Hub binding generation.
-- Legacy accounts without this evidence remain inaccessible to binding-aware
-- reads until explicitly recovered or re-registered.
CREATE TABLE IF NOT EXISTS mail_account_bindings (
  account_id TEXT PRIMARY KEY REFERENCES mail_accounts(id) ON DELETE CASCADE,
  owner_subject TEXT NOT NULL,
  connection_id TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  UNIQUE(owner_subject, connection_id, binding_id)
);

-- Owner-approved, account- and binding-scoped standing authority for a
-- verified Mail service principal. Revocation is retained to fence replay.
CREATE TABLE IF NOT EXISTS mail_background_grants (
  grant_id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
  owner_subject TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  approver_kind TEXT NOT NULL,
  approver_source TEXT NOT NULL,
  approver_issuer TEXT NOT NULL,
  approver_subject TEXT NOT NULL,
  allow_sync INTEGER NOT NULL CHECK (allow_sync IN (0,1)),
  allow_notice INTEGER NOT NULL CHECK (allow_notice IN (0,1)),
  expires_at_unix INTEGER NOT NULL,
  revoked INTEGER NOT NULL DEFAULT 0 CHECK (revoked IN (0,1)),
  CHECK (allow_sync=1 OR allow_notice=1)
);
CREATE INDEX IF NOT EXISTS mail_background_grants_account ON mail_background_grants(owner_subject,account_id,revoked,expires_at_unix);

-- Draft authority is distinct from read, modify and send authority.
CREATE TABLE IF NOT EXISTS mail_account_draft_grants (
  account_id TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
  owner_subject TEXT NOT NULL,
  actor_kind TEXT NOT NULL,
  actor_source TEXT NOT NULL,
  actor_issuer TEXT NOT NULL,
  actor_subject TEXT NOT NULL,
  expires_at_unix INTEGER NOT NULL,
  PRIMARY KEY (account_id, owner_subject, actor_kind, actor_source, actor_issuer, actor_subject)
);

-- Sending is a separately granted action; no other grant implies it.
CREATE TABLE IF NOT EXISTS mail_account_send_grants (
  account_id TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
  owner_subject TEXT NOT NULL,
  actor_kind TEXT NOT NULL,
  actor_source TEXT NOT NULL,
  actor_issuer TEXT NOT NULL,
  actor_subject TEXT NOT NULL,
  expires_at_unix INTEGER NOT NULL,
  PRIMARY KEY (account_id, owner_subject, actor_kind, actor_source, actor_issuer, actor_subject)
);

-- Only a trusted provider synchronization operation may attest aliases.
-- The binding and expiration prevent an old connection's alias from carrying
-- over to a replacement connection or persisting without renewed evidence.
CREATE TABLE IF NOT EXISTS mail_verified_sender_aliases (
  account_id TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
  binding_id TEXT NOT NULL,
  address TEXT NOT NULL,
  verified_at_unix INTEGER NOT NULL,
  expires_at_unix INTEGER NOT NULL,
  PRIMARY KEY (account_id, binding_id, address)
);
