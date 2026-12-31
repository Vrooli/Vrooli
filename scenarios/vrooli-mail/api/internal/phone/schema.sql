-- Phone channel storage. This is the second communications channel alongside
-- email; it reuses the provider-agnostic account shape mail already models.
-- Account metadata only: credentials and provider tokens never live here.
CREATE TABLE IF NOT EXISTS phone_accounts (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  provider_account_id TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  display_name TEXT NOT NULL,
  address TEXT NOT NULL,
  platform TEXT NOT NULL DEFAULT 'unknown',
  created_unix_ms INTEGER NOT NULL,
  UNIQUE (provider, provider_account_id)
);

-- Captured inbound messages. A body is captured text, never HTML, and is
-- untrusted. Verification codes are extracted on demand and are never stored
-- as account data, indexed, logged, or made a rotation target.
CREATE TABLE IF NOT EXISTS phone_messages (
  account_id TEXT NOT NULL REFERENCES phone_accounts(id) ON DELETE CASCADE,
  message_id TEXT NOT NULL,
  source TEXT NOT NULL,
  sender TEXT NOT NULL,
  received_unix_ms INTEGER NOT NULL,
  body TEXT NOT NULL,
  ingested_unix_ms INTEGER NOT NULL,
  platform TEXT NOT NULL DEFAULT 'unknown',
  PRIMARY KEY (account_id, message_id)
);
CREATE INDEX IF NOT EXISTS phone_messages_recent ON phone_messages(account_id, received_unix_ms DESC, message_id ASC);

-- Host readiness reported by a reader run on the macOS node. It carries no
-- message content, so it is safe to persist and to expose to the guided setup
-- UX. One row per platform (the reader is a host capability, not per account).
CREATE TABLE IF NOT EXISTS phone_reader_status (
  platform TEXT PRIMARY KEY,
  node_id TEXT NOT NULL,
  reported_unix_ms INTEGER NOT NULL,
  reader_available INTEGER NOT NULL CHECK (reader_available IN (0,1)),
  messages_signed_in INTEGER NOT NULL CHECK (messages_signed_in IN (0,1)),
  forwarding_enabled INTEGER NOT NULL CHECK (forwarding_enabled IN (0,1)),
  fda_granted INTEGER NOT NULL CHECK (fda_granted IN (0,1)),
  last_message_unix_ms INTEGER NOT NULL,
  detail TEXT NOT NULL
);
