CREATE TABLE IF NOT EXISTS share_grants (
  id TEXT PRIMARY KEY,
  owner_subject TEXT NOT NULL,
  recipient_code TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  revoked_at INTEGER,
  version INTEGER NOT NULL CHECK (version > 0),
  draft BLOB NOT NULL,
  preview_digest TEXT NOT NULL UNIQUE
);
CREATE INDEX IF NOT EXISTS idx_share_grants_created ON share_grants(created_at DESC, id DESC);
