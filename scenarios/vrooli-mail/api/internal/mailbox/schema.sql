-- Provider identifiers are scoped to a local account, never globally unique.
CREATE TABLE IF NOT EXISTS mail_sync_state (
  account_id TEXT PRIMARY KEY REFERENCES mail_accounts(id) ON DELETE CASCADE,
  binding_id TEXT NOT NULL,
  phase TEXT NOT NULL CHECK (phase IN ('full', 'catchup', 'idle')),
  start_history_id TEXT NOT NULL,
  page_token TEXT NOT NULL,
  revision INTEGER NOT NULL,
  captured_count INTEGER NOT NULL DEFAULT 0,
  generation INTEGER NOT NULL,
  reconcile_full INTEGER NOT NULL CHECK (reconcile_full IN (0,1)),
  updated_unix_ms INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS mail_captured_messages (
  account_id TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
  provider_message_id TEXT NOT NULL,
  provider_thread_id TEXT NOT NULL,
  provider_history_id TEXT NOT NULL,
  payload_json BLOB NOT NULL,
  captured_unix_ms INTEGER NOT NULL,
  generation INTEGER NOT NULL,
  PRIMARY KEY (account_id, provider_message_id)
);
CREATE INDEX IF NOT EXISTS mail_captured_messages_thread ON mail_captured_messages(account_id, provider_thread_id);
-- One provider history page is durably staged before bounded message reads.
CREATE TABLE IF NOT EXISTS mail_history_batches (
  account_id TEXT PRIMARY KEY REFERENCES mail_accounts(id) ON DELETE CASCADE,
  binding_id TEXT NOT NULL,
  start_history_id TEXT NOT NULL,
  page_token TEXT NOT NULL,
  next_page_token TEXT NOT NULL,
  checkpoint TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS mail_history_pending (
  account_id TEXT NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
  message_id TEXT NOT NULL,
  PRIMARY KEY (account_id, message_id)
);
CREATE INDEX IF NOT EXISTS mail_captured_messages_listing ON mail_captured_messages(account_id, captured_unix_ms DESC, provider_message_id ASC);
