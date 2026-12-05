CREATE TABLE IF NOT EXISTS journal_submitters (
  entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  principal_id TEXT NOT NULL,
  subject TEXT NOT NULL,
  actor_kind TEXT NOT NULL,
  identity_source TEXT NOT NULL,
  issuer TEXT NOT NULL,
  realm TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_journal_submitters_principal ON journal_submitters(principal_id, entry_id);
CREATE TRIGGER IF NOT EXISTS journal_submitters_no_update BEFORE UPDATE ON journal_submitters
BEGIN SELECT RAISE(ABORT, 'journal submitter is immutable'); END;
CREATE TRIGGER IF NOT EXISTS journal_submitters_no_delete BEFORE DELETE ON journal_submitters
BEGIN SELECT RAISE(ABORT, 'journal submitter is immutable'); END;

CREATE TABLE IF NOT EXISTS journal_source_references (
  entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  scope TEXT NOT NULL,
  source_id TEXT NOT NULL,
  author TEXT NOT NULL,
  artifact_uri TEXT NOT NULL,
  artifact_version TEXT NOT NULL,
  evidence_chain_id TEXT NOT NULL,
  artifact_sha256 TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_source_references_publisher ON journal_source_references(scope, source_id);
CREATE INDEX IF NOT EXISTS idx_source_references_artifact ON journal_source_references(scope, artifact_uri, artifact_version);
CREATE INDEX IF NOT EXISTS idx_source_references_chain ON journal_source_references(scope, evidence_chain_id);
CREATE TRIGGER IF NOT EXISTS journal_source_references_no_update BEFORE UPDATE ON journal_source_references
BEGIN SELECT RAISE(ABORT, 'source attribution is immutable'); END;
CREATE TRIGGER IF NOT EXISTS journal_source_references_no_delete BEFORE DELETE ON journal_source_references
BEGIN SELECT RAISE(ABORT, 'source attribution is immutable'); END;

CREATE TABLE IF NOT EXISTS source_trust_decisions (
  scope TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK (revision > 0),
  target_kind TEXT NOT NULL CHECK (target_kind IN ('publisher','artifact','chain','entry')),
  target_id TEXT NOT NULL CHECK (target_id <> ''),
  artifact_version TEXT NOT NULL DEFAULT '',
  state INTEGER NOT NULL CHECK (state BETWEEN 1 AND 4),
  reason TEXT NOT NULL,
  reviewer_id TEXT NOT NULL,
  recorded_at TEXT NOT NULL,
  PRIMARY KEY(scope, revision)
);
CREATE TRIGGER IF NOT EXISTS source_trust_decisions_no_update BEFORE UPDATE ON source_trust_decisions
BEGIN SELECT RAISE(ABORT, 'source trust decisions are immutable'); END;
CREATE TRIGGER IF NOT EXISTS source_trust_decisions_no_delete BEFORE DELETE ON source_trust_decisions
BEGIN SELECT RAISE(ABORT, 'source trust decisions are immutable'); END;

CREATE TABLE IF NOT EXISTS current_source_trust (
  scope TEXT NOT NULL,
  target_kind TEXT NOT NULL,
  target_id TEXT NOT NULL,
  artifact_version TEXT NOT NULL,
  state INTEGER NOT NULL,
  PRIMARY KEY(scope, target_kind, target_id, artifact_version)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS entry_source_trust (
  entry_id TEXT PRIMARY KEY REFERENCES entries(id),
  scope TEXT NOT NULL,
  state INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_entry_source_trust_restricted ON entry_source_trust(state,scope) WHERE state>=3;

-- Published case accounts are also derived observations. A quarantine follows
-- their explicit evidence links until the originating decision is lifted.
CREATE VIEW IF NOT EXISTS restricted_source_entries AS
WITH RECURSIVE affected(entry_id,scope,state) AS (
  SELECT entry_id,scope,state FROM entry_source_trust WHERE state>=3
  UNION
  SELECT account.entry_id,e.scope,a.state
  FROM affected a
  JOIN journal_observation_context account ON account.routing_hint='defect-account'
  JOIN entries e ON e.id=account.entry_id AND e.scope=a.scope
  JOIN json_each(CASE WHEN json_valid(account.evidence) THEN account.evidence ELSE '{}' END, '$.evidence_ids') ref
       ON ref.type='text' AND ref.value=a.entry_id
)
SELECT entry_id,scope,state FROM affected;
CREATE VIEW IF NOT EXISTS quarantined_source_entries AS
SELECT entry_id,scope FROM restricted_source_entries WHERE state=4;
CREATE VIEW IF NOT EXISTS disputed_source_summaries AS
WITH RECURSIVE ancestors(id,scope) AS (
  SELECT edge.parent_id,r.scope
  FROM restricted_source_entries r
  JOIN tree_edges edge ON edge.child_kind='entry' AND edge.child_id=r.entry_id
  JOIN summaries parent ON parent.id=edge.parent_id AND parent.scope=r.scope
  WHERE r.state=3
  UNION
  SELECT edge.parent_id,child.scope
  FROM ancestors child
  JOIN tree_edges edge ON edge.child_kind='summary' AND edge.child_id=child.id
  JOIN summaries parent ON parent.id=edge.parent_id AND parent.scope=child.scope
)
SELECT id,scope FROM ancestors;
