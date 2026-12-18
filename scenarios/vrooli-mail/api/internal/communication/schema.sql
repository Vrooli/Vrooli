-- Content is private: this ledger stores the exact sealed Hub request for
-- recovery. Approval and provider-send state are separate and not inferred.
CREATE TABLE IF NOT EXISTS mail_communication_proposals (
  proposal_id TEXT PRIMARY KEY,
  owner_subject TEXT NOT NULL DEFAULT '',
  account_id TEXT NOT NULL DEFAULT '',
  idempotency_key TEXT NOT NULL UNIQUE,
  request_bytes BLOB NOT NULL,
  ask_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('reserved', 'ready', 'needs_review'))
);
CREATE UNIQUE INDEX IF NOT EXISTS mail_communication_ask_unique
  ON mail_communication_proposals(ask_id) WHERE ask_id <> '';

-- One durable send command per proposal. A claimed command is never returned
-- to ready by a worker restart or an ambiguous provider response.
CREATE TABLE IF NOT EXISTS mail_send_commands (
  command_id TEXT PRIMARY KEY,
  proposal_id TEXT NOT NULL UNIQUE REFERENCES mail_communication_proposals(proposal_id),
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  ask_id TEXT NOT NULL,
  snapshot_digest TEXT NOT NULL,
  snapshot_bytes BLOB NOT NULL,
  message_id TEXT NOT NULL UNIQUE,
  state TEXT NOT NULL CHECK (state IN ('ready', 'submitting', 'uncertain', 'sent', 'rejected')),
  provider_message_id TEXT NOT NULL DEFAULT '',
  provider_thread_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS mail_send_commands_follow_up ON mail_send_commands(owner_subject, account_id, state, command_id);
CREATE INDEX IF NOT EXISTS mail_send_commands_reply_lookup ON mail_send_commands(account_id, state, provider_thread_id);

-- Unverified references discovered during mailbox capture. These records do
-- not assert sender identity or dispatch a notification by themselves.
CREATE TABLE IF NOT EXISTS mail_reply_candidates (
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  command_id TEXT NOT NULL,
  provider_message_id TEXT NOT NULL,
  observed_unix_ms INTEGER NOT NULL,
  active INTEGER NOT NULL CHECK (active IN (0,1)),
  notified_unix_ms INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (owner_subject, account_id, command_id, provider_message_id)
);
CREATE INDEX IF NOT EXISTS mail_reply_candidates_pending ON mail_reply_candidates(account_id, active, notified_unix_ms, observed_unix_ms);

-- An agent may await only a sent plan explicitly reviewed for that exact run.
-- Handles contain no message content and retain their original scope on retry.
CREATE TABLE IF NOT EXISTS mail_reply_waits (
  handle TEXT PRIMARY KEY,
  request_id TEXT NOT NULL,
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  command_id TEXT NOT NULL,
  agent_run_id TEXT NOT NULL,
  expires_at_unix INTEGER NOT NULL,
  UNIQUE(owner_subject, account_id, command_id, agent_run_id, request_id)
);

-- Reference to the shared authorization that admitted a scoped wait. No
-- bearer credential or duplicate copy of the grant is stored in Mail.
CREATE TABLE IF NOT EXISTS mail_reply_wait_authorizations (
  handle TEXT PRIMARY KEY REFERENCES mail_reply_waits(handle) ON DELETE CASCADE,
  authorization_id TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS mail_reply_notices (
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  command_id TEXT NOT NULL,
  provider_message_id TEXT NOT NULL,
  notice_key TEXT NOT NULL,
  expires_unix_ms INTEGER NOT NULL,
  notification_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (owner_subject,account_id,command_id,provider_message_id),
  UNIQUE(notice_key)
);

-- Retry delays are per possible reply, so one damaged capture or uncertain
-- Hub outcome does not prevent other notices from being attempted.
CREATE TABLE IF NOT EXISTS mail_reply_notice_retries (
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  command_id TEXT NOT NULL,
  provider_message_id TEXT NOT NULL,
  retry_after_unix_ms INTEGER NOT NULL,
  PRIMARY KEY (owner_subject,account_id,command_id,provider_message_id)
);

-- One durable, resumable scan of already captured thread messages per
-- confirmed send. A repeated receipt must not restart completed work.
CREATE TABLE IF NOT EXISTS mail_reply_backfills (
  command_id TEXT PRIMARY KEY,
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  after_message_id TEXT NOT NULL DEFAULT '',
  complete INTEGER NOT NULL DEFAULT 0 CHECK (complete IN (0,1))
);
CREATE INDEX IF NOT EXISTS mail_reply_backfills_pending ON mail_reply_backfills(owner_subject, account_id, complete, command_id);
-- A damaged capture must not monopolize scans for unrelated sends. Keeping
-- retry state separate also upgrades existing databases without altering them.
CREATE TABLE IF NOT EXISTS mail_reply_backfill_retries (
  command_id TEXT PRIMARY KEY,
  retry_after_unix_ms INTEGER NOT NULL
);
CREATE TRIGGER IF NOT EXISTS mail_enqueue_reply_backfill
AFTER UPDATE OF state, provider_thread_id ON mail_send_commands
WHEN NEW.state='sent' AND NEW.provider_thread_id<>'' AND OLD.state<>'sent'
BEGIN
  INSERT INTO mail_reply_backfills (command_id,owner_subject,account_id)
  VALUES (NEW.command_id, NEW.owner_subject, NEW.account_id)
  ON CONFLICT(command_id) DO NOTHING;
END;

-- Seed verified sends created before reply backfills were introduced.
INSERT INTO mail_reply_backfills (command_id,owner_subject,account_id)
SELECT command_id,owner_subject,account_id FROM mail_send_commands
WHERE state='sent' AND provider_thread_id<>''
ON CONFLICT(command_id) DO NOTHING;

-- An approval belongs to one saved draft revision as well as exact content.
-- Legacy proposals without a link cannot be used for a new send command.
CREATE TABLE IF NOT EXISTS mail_proposal_draft_links (
  proposal_id TEXT PRIMARY KEY,
  owner_subject TEXT NOT NULL,
  account_id TEXT NOT NULL,
  draft_id TEXT NOT NULL,
  draft_revision INTEGER NOT NULL,
  snapshot_digest TEXT NOT NULL
);
