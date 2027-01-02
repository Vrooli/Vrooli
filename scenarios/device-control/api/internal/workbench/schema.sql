-- One immutable snapshot per explicit save. Workflow owners keep their own
-- published revisions. A draft never grants execution or changes a schedule.
CREATE TABLE IF NOT EXISTS workbench_revisions (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  version INTEGER NOT NULL CHECK(version > 0),
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('browser','device')),
  step_count INTEGER NOT NULL,
  device_id TEXT NOT NULL,
  recording_id TEXT NOT NULL,
  definition TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(owner, id, version)
);
CREATE INDEX IF NOT EXISTS workbench_revision_order ON workbench_revisions(owner, updated_at DESC);

-- Bookmarks refer to local drafts, project workflows or checked-in scenarios.
CREATE TABLE IF NOT EXISTS workbench_bookmarks (
  owner TEXT NOT NULL,
  ref TEXT NOT NULL,
  folder TEXT NOT NULL,
  starred INTEGER NOT NULL,
  PRIMARY KEY(owner, ref)
);

-- Per-run summary only. Arguments, lease tokens, operator input, frame bytes
-- and private diagnostics belong exclusively to the execution/evidence owner.
CREATE TABLE IF NOT EXISTS workbench_runs (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  program_id TEXT NOT NULL,
  version INTEGER NOT NULL,
  device_id TEXT NOT NULL,
  status TEXT NOT NULL,
  started_at INTEGER NOT NULL,
  finished_at INTEGER,
  execution_id TEXT,
  summary TEXT,
  PRIMARY KEY(owner, id),
  FOREIGN KEY (owner, program_id, version) REFERENCES workbench_revisions(owner, id, version)
);
CREATE INDEX IF NOT EXISTS workbench_run_order ON workbench_runs(owner, started_at DESC);

-- Suites are private references to scenario cases. Their execution and
-- approval contract stays with Workflow Health.
CREATE TABLE IF NOT EXISTS workbench_suites (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  version INTEGER NOT NULL CHECK(version > 0),
  name TEXT NOT NULL,
  scenario TEXT NOT NULL,
  case_ids TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(owner, id)
);
CREATE INDEX IF NOT EXISTS workbench_suite_order ON workbench_suites(owner,updated_at DESC);

-- Private navigation links only. The browser execution owner supplies all run
-- state and evidence. No labels, credentials or launch parameters are copied.
CREATE TABLE IF NOT EXISTS workbench_browser_origins (
  owner TEXT NOT NULL,
  execution_id TEXT NOT NULL,
  program_id TEXT NOT NULL,
  version INTEGER NOT NULL,
  PRIMARY KEY(owner, execution_id),
  FOREIGN KEY (owner, program_id, version) REFERENCES workbench_revisions(owner, id, version)
);

-- A schedule pins its reviewed definition. Only a private local observer may
-- carry an expiring approval. Device operations require a decision every time.
CREATE TABLE IF NOT EXISTS workbench_jobs (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK(revision > 0),
  spec TEXT NOT NULL,
  active INTEGER NOT NULL DEFAULT 0,
  remaining INTEGER NOT NULL CHECK(remaining >= 0),
  next_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(owner,id)
);
CREATE INDEX IF NOT EXISTS workbench_jobs_due ON workbench_jobs(next_at) WHERE active=1;

CREATE TABLE IF NOT EXISTS workbench_job_runs (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  job_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  spec TEXT NOT NULL,
  due_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  status TEXT NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0,
  result TEXT NOT NULL DEFAULT '{}',
  PRIMARY KEY(owner,id),
  UNIQUE(owner,job_id,revision,due_at),
  FOREIGN KEY(owner,job_id) REFERENCES workbench_jobs(owner,id)
);
CREATE INDEX IF NOT EXISTS workbench_job_reviews ON workbench_job_runs(expires_at) WHERE status IN ('pending','running');
CREATE INDEX IF NOT EXISTS workbench_job_history ON workbench_job_runs(owner,due_at DESC);
CREATE INDEX IF NOT EXISTS workbench_job_latest ON workbench_job_runs(owner,job_id,due_at DESC,revision DESC,id DESC);

-- A guest step is an optional continuation of one reviewed browser run.
-- It never grants device access and a pending row cannot dispatch on restart.
CREATE TABLE IF NOT EXISTS workbench_guest_checks (
  owner TEXT NOT NULL,
  execution_id TEXT NOT NULL,
  program_id TEXT NOT NULL,
  version INTEGER NOT NULL,
  device_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  status TEXT NOT NULL,
  run_id TEXT,
  PRIMARY KEY (owner,execution_id),
  FOREIGN KEY (owner,execution_id) REFERENCES workbench_browser_origins(owner,execution_id),
  FOREIGN KEY (owner,program_id,version) REFERENCES workbench_revisions(owner,id,version),
  FOREIGN KEY (owner,run_id) REFERENCES workbench_runs(owner,id)
);

-- Validation is an independently reported decision on a reviewed execution.
-- The effective policy is frozen alongside its report, never fetched by name.
CREATE TABLE IF NOT EXISTS workbench_check_profiles (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  version INTEGER NOT NULL CHECK(version > 0),
  name TEXT NOT NULL COLLATE NOCASE,
  policy TEXT NOT NULL,
  PRIMARY KEY (owner,id),
  UNIQUE (owner,name)
);
CREATE TABLE IF NOT EXISTS workbench_browser_checks (
  owner TEXT NOT NULL,
  execution_id TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('pending','passed','blocked','findings','not_evaluated')),
  report TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  PRIMARY KEY (owner,execution_id),
  FOREIGN KEY (owner,execution_id) REFERENCES workbench_browser_origins(owner,execution_id)
);

-- Short-lived admission is independent of the report. An operator may erase
-- a completed run while its original approval is still replayable.
CREATE TABLE IF NOT EXISTS workbench_claimed_reviews (
  fingerprint BLOB PRIMARY KEY,
  expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS workbench_claim_expiry ON workbench_claimed_reviews(expires_at);
CREATE INDEX IF NOT EXISTS workbench_browser_execution ON workbench_browser_origins(execution_id);
CREATE INDEX IF NOT EXISTS workbench_check_execution ON workbench_browser_checks(execution_id);
CREATE INDEX IF NOT EXISTS workbench_guest_execution ON workbench_guest_checks(execution_id);

-- A release check orders two immutable program references. Test values,
-- device selections, leases and approvals are deliberately absent.
CREATE TABLE IF NOT EXISTS workbench_release_checks (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  version INTEGER NOT NULL CHECK (version > 0),
  name TEXT NOT NULL,
  browser_id TEXT NOT NULL,
  browser_version INTEGER NOT NULL,
  device_program_id TEXT NOT NULL,
  device_version INTEGER NOT NULL,
  device_first INTEGER NOT NULL,
  settings TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (owner,id,version),
  FOREIGN KEY (owner,browser_id,browser_version) REFERENCES workbench_revisions(owner,id,version),
  FOREIGN KEY (owner,device_program_id,device_version) REFERENCES workbench_revisions(owner,id,version)
);
CREATE INDEX IF NOT EXISTS workbench_release_order ON workbench_release_checks(owner,updated_at DESC);

-- Only correlation and outcome state live here. Either execution owner can
-- erase its own receipt. Losing a receipt retires this link in the same commit.
-- A spent approval remains independently fenced in workbench_claimed_reviews.
CREATE TABLE IF NOT EXISTS workbench_release_runs (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  check_id TEXT NOT NULL,
  version INTEGER NOT NULL,
  previous_id TEXT,
  device_id TEXT NOT NULL,
  temporary INTEGER NOT NULL,
  started_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  finished_at INTEGER,
  status TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  browser_status TEXT NOT NULL DEFAULT 'pending',
  device_status TEXT NOT NULL DEFAULT 'pending',
  execution_id TEXT,
  run_id TEXT,
  PRIMARY KEY (owner,id),
  FOREIGN KEY (owner,check_id,version) REFERENCES workbench_release_checks(owner,id,version) ON DELETE CASCADE,
  FOREIGN KEY (owner,execution_id) REFERENCES workbench_browser_origins(owner,execution_id) ON DELETE CASCADE,
  FOREIGN KEY (owner,run_id) REFERENCES workbench_runs(owner,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS workbench_release_history ON workbench_release_runs(owner,started_at DESC);
CREATE INDEX IF NOT EXISTS workbench_release_revisions ON workbench_release_runs(owner,check_id,version);
CREATE INDEX IF NOT EXISTS workbench_release_browser ON workbench_release_runs(owner,execution_id);
CREATE INDEX IF NOT EXISTS workbench_release_native ON workbench_release_runs(owner,run_id);
CREATE INDEX IF NOT EXISTS workbench_release_expiry ON workbench_release_runs(expires_at) WHERE finished_at IS NULL;
-- No orphaned evidence references after either manual or automatic erasure.
CREATE TRIGGER IF NOT EXISTS workbench_forget_previous_release
AFTER DELETE ON workbench_release_runs
BEGIN
  UPDATE workbench_release_runs SET previous_id=NULL WHERE owner=OLD.owner AND previous_id=OLD.id;
END;
CREATE INDEX IF NOT EXISTS workbench_release_aged ON workbench_release_runs(finished_at);
CREATE INDEX IF NOT EXISTS workbench_release_previous ON workbench_release_runs(owner,previous_id) WHERE previous_id IS NOT NULL;
