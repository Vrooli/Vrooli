-- Local, owner-scoped compose buffers. An empty account is unassigned and
-- cannot carry provider identities or send authority.
CREATE TABLE IF NOT EXISTS mail_drafts (
  id TEXT PRIMARY KEY,
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL,
  content BLOB NOT NULL,
  discarded INTEGER NOT NULL DEFAULT 0 CHECK (discarded IN (0,1)),
  updated_unix_ms INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS mail_drafts_owner_account ON mail_drafts(owner_subject,account_id,discarded,updated_unix_ms);

-- Attachment identities bind their metadata and content hash to one owner and
-- account. File bytes live in the routed blob store, not in the SQL database.
CREATE TABLE IF NOT EXISTS mail_draft_attachments (
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  ref TEXT NOT NULL,
  filename TEXT NOT NULL,
  media_type TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  size_bytes INTEGER NOT NULL,
  blob_key TEXT NOT NULL,
  PRIMARY KEY (owner_subject, account_id, ref)
);
