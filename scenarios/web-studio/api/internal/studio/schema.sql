CREATE TABLE IF NOT EXISTS projects (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS works (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, title TEXT NOT NULL, target TEXT, kind TEXT, format_key TEXT, format_label TEXT, scope_key TEXT, scope_label TEXT, concept_json TEXT, primary_label TEXT, lifecycle TEXT NOT NULL DEFAULT '', archived INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS versions (id TEXT PRIMARY KEY, work_id TEXT NOT NULL, label TEXT NOT NULL, media TEXT NOT NULL DEFAULT 'html', status TEXT NOT NULL DEFAULT 'in_review', notes TEXT, author TEXT, date_label TEXT, source_path TEXT, source_hash TEXT, entry_path TEXT, source_dir TEXT, image_dims TEXT, regions TEXT, revises TEXT, created_at TEXT NOT NULL, UNIQUE(work_id,label));
CREATE TABLE IF NOT EXISTS captures (id INTEGER PRIMARY KEY AUTOINCREMENT, version_id TEXT NOT NULL, captured_at TEXT NOT NULL, engine TEXT, payload_json TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS findings (version_id TEXT NOT NULL, id TEXT NOT NULL, seq INTEGER NOT NULL DEFAULT 0, severity TEXT, facet TEXT, title TEXT, detail TEXT, evidence TEXT, fix TEXT, skill TEXT, state TEXT NOT NULL DEFAULT 'open', created_at TEXT NOT NULL, resolved_at TEXT, carried_from TEXT, check_key TEXT, PRIMARY KEY(version_id,id));
CREATE TABLE IF NOT EXISTS feedback (version_id TEXT PRIMARY KEY, verdict TEXT, scores_json TEXT, notes TEXT, recorded INTEGER NOT NULL DEFAULT 0, recorded_at TEXT, markups_json TEXT, attachments_json TEXT);
CREATE TABLE IF NOT EXISTS feedback_entries (id TEXT PRIMARY KEY, version_id TEXT NOT NULL, author TEXT, role TEXT, initials TEXT, body TEXT, verdict TEXT, ratings_json TEXT, markups_json TEXT, attachments_json TEXT, created_at TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS idx_feedback_entries_version ON feedback_entries(version_id, created_at);
CREATE TABLE IF NOT EXISTS inputs (version_id TEXT PRIMARY KEY, payload_json TEXT NOT NULL, recorded_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS decisions (id TEXT PRIMARY KEY, work_id TEXT NOT NULL, version_label TEXT NOT NULL, compare_label TEXT, template TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'waiting', hub_ask TEXT, hub_state TEXT, answer_note TEXT, answer_summary TEXT, sent_at TEXT, packet TEXT, fidelity TEXT, question TEXT NOT NULL, recommendation TEXT NOT NULL, rationale TEXT, approve_effect TEXT, form TEXT, options_json TEXT NOT NULL, answer TEXT, answered_at TEXT, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS design_briefs (id TEXT PRIMARY KEY, work_id TEXT NOT NULL, payload_json TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS idx_design_briefs_work ON design_briefs(work_id);
CREATE TABLE IF NOT EXISTS lab_jobs (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL, resource_id TEXT NOT NULL,
 revision TEXT NOT NULL, specimen_id TEXT NOT NULL, status TEXT NOT NULL, payload TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS lab_pending ON lab_jobs(kind,resource_id,revision,specimen_id) WHERE status IN ('queued','claimed');
CREATE TABLE IF NOT EXISTS lab_reviews (
 seq INTEGER PRIMARY KEY, kind TEXT NOT NULL, resource_id TEXT NOT NULL,
 revision TEXT NOT NULL, specimen_id TEXT NOT NULL, payload TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS lab_schedule (id INTEGER PRIMARY KEY CHECK (id=1), payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS resource_evidence (
 context TEXT NOT NULL, version_id TEXT NOT NULL, snapshot TEXT NOT NULL,
 kind TEXT NOT NULL, resource_id TEXT NOT NULL, revision TEXT NOT NULL,
 source TEXT NOT NULL, payload TEXT NOT NULL,
 PRIMARY KEY(context,version_id,snapshot,kind,resource_id,revision,source)
);
CREATE TABLE IF NOT EXISTS lab_artifacts (
 job_id TEXT PRIMARY KEY REFERENCES lab_jobs(id), html TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_settings (
 id INTEGER PRIMARY KEY CHECK(id=1),
 created INTEGER NOT NULL,
 updated INTEGER NOT NULL,
 decisions INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS review_settings (id INTEGER PRIMARY KEY CHECK(id=1), payload TEXT NOT NULL);
