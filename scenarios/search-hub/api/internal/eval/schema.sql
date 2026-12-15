-- Eval table set — owned by internal/eval/. Embedded by schema.go and applied
-- via database.EnsureSchemas at boot (api/main.go through modules.AllSchemas).
-- Use CREATE TABLE IF NOT EXISTS so re-runs are no-ops (forward-only declarative).
--
-- Two tables, mirroring registry/metrics:
--   eval_suites — one row = one provider-owned golden suite. The full EvalSuite
--     is persisted as a protojson blob in `descriptor` (source of truth); the
--     projected columns (provider_id, name, state) exist only so ListSuites can
--     filter without parsing every blob.
--   eval_runs — one row = one immutable execution of a suite. The full EvalRun
--     (config snapshot + per-case results + aggregate) is the protojson blob in
--     `result`; the projected columns (suite_id, tag, created_at) drive the
--     history/trend/compare reads without parsing every blob.
--
-- Times are RFC3339Nano strings, matching the registry convention and the wire
-- format. Fixed-denominator snapshots intentionally retain reviewed query and
-- label bytes so suite edits cannot silently change an acceptance exam.
CREATE TABLE IF NOT EXISTS eval_suites (
  suite_id    TEXT PRIMARY KEY,
  provider_id TEXT NOT NULL DEFAULT '',
  name        TEXT NOT NULL DEFAULT '',
  state       TEXT NOT NULL DEFAULT 'active',
  descriptor  TEXT NOT NULL,            -- EvalSuite protojson blob (source of truth)
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS eval_runs (
  run_id      TEXT PRIMARY KEY,
  suite_id    TEXT NOT NULL,
  tag         TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  result      TEXT NOT NULL             -- EvalRun protojson blob (immutable)
);

CREATE INDEX IF NOT EXISTS idx_eval_suites_provider ON eval_suites(provider_id);
-- Serve newest-first history directly, including ties. The leading column
-- also serves suite lookup and deletion.
CREATE INDEX IF NOT EXISTS idx_eval_runs_suite_history ON eval_runs(suite_id, created_at DESC, run_id DESC);
-- Match ReadProviderQuality's predicate exactly so the LIMIT bounds rows
-- visited even when most recent runs are federated. Include corrupt JSON
-- so a damaged record cannot silently expose an older passing run.
CREATE INDEX IF NOT EXISTS idx_eval_runs_direct_history
  ON eval_runs(suite_id, created_at DESC, run_id DESC)
  WHERE CASE WHEN json_valid(result) THEN json_extract(result,'$.tier')='provider_direct' ELSE 1 END;
DROP INDEX IF EXISTS idx_eval_runs_suite;
CREATE INDEX IF NOT EXISTS idx_eval_runs_tag        ON eval_runs(tag);
CREATE INDEX IF NOT EXISTS idx_eval_runs_created    ON eval_runs(created_at);

-- Scheduled three-way label validation is retained separately from immutable
-- eval runs. A provider_error verdict must remain distinguishable from stale
-- evidence after the scheduler process restarts.
CREATE TABLE IF NOT EXISTS eval_corpus_validations (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  suite_id    TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  result      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_eval_validations_suite_created
  ON eval_corpus_validations(suite_id, created_at);

-- Independently reviewed, immutable positive-denominator snapshots. The full
-- EvalCase bytes retain queries and expected IDs after a suite update removes
-- a case; the digest binds membership and labels to the review metadata.
CREATE TABLE IF NOT EXISTS eval_fixed_denominators (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  suite_id    TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  snapshot    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_eval_fixed_denominators_suite_created
  ON eval_fixed_denominators(suite_id, created_at, id);
