CREATE TABLE IF NOT EXISTS entries (
  id TEXT PRIMARY KEY,
  scope TEXT NOT NULL DEFAULT 'agent-memory',
  body TEXT NOT NULL,
  facet_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  actor_id TEXT NOT NULL DEFAULT '',
  actor_kind TEXT NOT NULL DEFAULT '',
  source_runtime TEXT NOT NULL DEFAULT '',
  verification_status TEXT NOT NULL DEFAULT 'absent',
  harness_session_id TEXT NOT NULL DEFAULT '',
  harness_kind TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  workflow_execution_id TEXT NOT NULL DEFAULT '',
  import_key TEXT,
  source_harness TEXT NOT NULL DEFAULT '',
  source_path TEXT NOT NULL DEFAULT '',
  imported_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_entries_scope_import_key ON entries(scope, import_key) WHERE import_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_entries_created_at ON entries(created_at ASC, id ASC);
CREATE INDEX IF NOT EXISTS idx_entries_scope_created_id ON entries(scope, created_at ASC, id ASC);
CREATE TABLE IF NOT EXISTS journal_observation_context (
  entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  evidence TEXT NOT NULL,
  routing_hint TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_observation_context_routing_hint ON journal_observation_context(routing_hint);
CREATE TABLE IF NOT EXISTS facet_texts (
  id TEXT PRIMARY KEY,
  entry_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  text TEXT NOT NULL,
  embedding_ref TEXT NOT NULL DEFAULT '',
  FOREIGN KEY (entry_id) REFERENCES entries(id)
);
CREATE INDEX IF NOT EXISTS idx_facet_texts_entry ON facet_texts(entry_id, id);
CREATE TABLE IF NOT EXISTS embeddings (
  id TEXT PRIMARY KEY,
  facet_text_id TEXT NOT NULL,
  vector_json TEXT NOT NULL,
  vector_blob BLOB NOT NULL DEFAULT X'',
  created_at TEXT NOT NULL,
  FOREIGN KEY (facet_text_id) REFERENCES facet_texts(id)
);
CREATE INDEX IF NOT EXISTS idx_embeddings_facet_text ON embeddings(facet_text_id, id);
CREATE TABLE IF NOT EXISTS journal_retry_queue (
  id TEXT PRIMARY KEY,
  entry_id TEXT NOT NULL,
  reason TEXT NOT NULL,
  created_at TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL DEFAULT 0,
  FOREIGN KEY (entry_id) REFERENCES entries(id)
);

CREATE INDEX IF NOT EXISTS idx_journal_retry_queue_entry_reason ON journal_retry_queue(entry_id, reason);
CREATE INDEX IF NOT EXISTS idx_journal_retry_queue_reason_time ON journal_retry_queue(reason, created_at, id);
CREATE TABLE IF NOT EXISTS journal_enrichment_recovery (
  id INTEGER PRIMARY KEY CHECK (id = 1)
);
