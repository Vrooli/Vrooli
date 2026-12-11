CREATE TABLE IF NOT EXISTS focus_sessions (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  mode TEXT NOT NULL,
  state TEXT NOT NULL,
  started_at INTEGER NOT NULL,
  active_started_at INTEGER,
  ended_at INTEGER NOT NULL DEFAULT 0,
  active_seconds INTEGER NOT NULL DEFAULT 0,
  wall_seconds INTEGER NOT NULL DEFAULT 0,
  revision INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_focus_sessions_state ON focus_sessions(state);
CREATE UNIQUE INDEX IF NOT EXISTS idx_focus_one_current_session
  ON focus_sessions(state) WHERE state IN ('running', 'paused');

CREATE TABLE IF NOT EXISTS focus_session_notes (
  session_id TEXT PRIMARY KEY REFERENCES focus_sessions(id),
  local_date TEXT NOT NULL,
  note TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_focus_session_notes_date ON focus_session_notes(local_date);

CREATE TABLE IF NOT EXISTS focus_pause_events (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES focus_sessions(id),
  local_date TEXT NOT NULL,
  reason TEXT NOT NULL,
  recorded_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_focus_pause_events_date ON focus_pause_events(local_date, recorded_at DESC);

CREATE TABLE IF NOT EXISTS manual_actuals (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  local_date TEXT NOT NULL,
  reported_minutes INTEGER NOT NULL,
  certainty TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  allocation_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_manual_actuals_local_date ON manual_actuals(local_date);

CREATE TABLE IF NOT EXISTS actual_corrections (
  id TEXT PRIMARY KEY,
  actual_id TEXT NOT NULL,
  previous_minutes INTEGER NOT NULL,
  new_minutes INTEGER NOT NULL,
  previous_certainty TEXT NOT NULL,
  new_certainty TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

-- Earlier databases might already contain one paused and one running session.
-- Enforce exclusivity on new commands while preserving both historical rows.
CREATE TRIGGER IF NOT EXISTS focus_exclusive_insert BEFORE INSERT ON focus_sessions
WHEN NEW.state IN ('running','paused')
  AND EXISTS(SELECT 1 FROM focus_sessions WHERE state IN ('running','paused'))
BEGIN SELECT RAISE(ABORT,'focus session already current'); END;

CREATE TRIGGER IF NOT EXISTS focus_exclusive_update BEFORE UPDATE OF state ON focus_sessions
WHEN NEW.state IN ('running','paused')
  AND EXISTS(SELECT 1 FROM focus_sessions WHERE id<>NEW.id AND state IN ('running','paused'))
BEGIN SELECT RAISE(ABORT,'focus session already current'); END;

CREATE TABLE IF NOT EXISTS focus_session_timers (
  session_id TEXT PRIMARY KEY REFERENCES focus_sessions(id) ON DELETE CASCADE,
  work_seconds INTEGER NOT NULL CHECK(work_seconds>=0),
  break_seconds INTEGER NOT NULL CHECK(break_seconds>=0),
  cycle_count INTEGER NOT NULL CHECK(cycle_count>=0),
  cycle_index INTEGER NOT NULL CHECK(cycle_index>=0),
  phase TEXT NOT NULL CHECK(phase IN ('work','break','unclassified')),
  phase_started_at INTEGER,
  phase_elapsed_seconds INTEGER NOT NULL CHECK(phase_elapsed_seconds>=0)
);

CREATE TABLE IF NOT EXISTS focus_session_segments (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES focus_sessions(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK(kind IN ('work','break','unclassified')),
  started_at INTEGER NOT NULL,
  ended_at INTEGER,
  CHECK(ended_at IS NULL OR ended_at>=started_at)
);
CREATE INDEX IF NOT EXISTS idx_focus_segments_session ON focus_session_segments(session_id,started_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_focus_open_segment ON focus_session_segments(session_id) WHERE ended_at IS NULL;

CREATE TABLE IF NOT EXISTS focus_command_receipts (
  command_kind TEXT NOT NULL,
  target_id TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  session_id TEXT NOT NULL REFERENCES focus_sessions(id) ON DELETE CASCADE,
  request_json TEXT NOT NULL,
  response_json TEXT NOT NULL,
  PRIMARY KEY(command_kind,target_id,idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_focus_receipts_session ON focus_command_receipts(session_id);

CREATE TABLE IF NOT EXISTS focus_session_actual_reviews (
  session_id TEXT PRIMARY KEY REFERENCES focus_sessions(id) ON DELETE CASCADE,
  review_after_seconds INTEGER NOT NULL CHECK(review_after_seconds>0),
  unconfirmed_seconds INTEGER NOT NULL DEFAULT 0 CHECK(unconfirmed_seconds>=0)
);

CREATE TABLE IF NOT EXISTS focus_actual_evidence (
  actual_id TEXT PRIMARY KEY REFERENCES manual_actuals(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL DEFAULT '',
  interval_start INTEGER,
  interval_end INTEGER,
  attribution TEXT NOT NULL CHECK(attribution IN ('exclusive','replace_session','duplicate','nonexclusive')),
  CHECK((interval_start IS NULL AND interval_end IS NULL) OR (interval_start IS NOT NULL AND interval_end IS NOT NULL AND interval_end > interval_start))
);
CREATE INDEX IF NOT EXISTS idx_focus_actual_intervals ON focus_actual_evidence(interval_start,interval_end);
CREATE UNIQUE INDEX IF NOT EXISTS idx_focus_one_actual_replacement ON focus_actual_evidence(session_id) WHERE attribution='replace_session';

CREATE TABLE IF NOT EXISTS focus_actual_command_receipts (
  operation TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  actual_id TEXT NOT NULL REFERENCES manual_actuals(id) ON DELETE CASCADE,
  request_json TEXT NOT NULL,
  response_json TEXT NOT NULL,
  PRIMARY KEY(operation,idempotency_key)
);

CREATE VIEW IF NOT EXISTS focus_effective_session_actuals AS
SELECT s.id,s.work_item_id,s.title,s.started_at,s.ended_at,s.state,s.revision,
       CASE WHEN e.actual_id IS NOT NULL THEN 0 ELSE MAX(0,s.active_seconds-COALESCE(r.unconfirmed_seconds,0)) END AS active_seconds,
       CASE WHEN e.actual_id IS NOT NULL THEN 0 ELSE COALESCE(r.unconfirmed_seconds,0) END AS unconfirmed_seconds
FROM focus_sessions s LEFT JOIN focus_session_actual_reviews r ON r.session_id=s.id
LEFT JOIN focus_actual_evidence e ON e.session_id=s.id AND e.attribution='replace_session';

CREATE VIEW IF NOT EXISTS focus_effective_manual_actuals AS
SELECT m.* FROM manual_actuals m LEFT JOIN focus_actual_evidence e ON e.actual_id=m.id
WHERE e.attribution IS NULL OR e.attribution IN ('exclusive','replace_session');
