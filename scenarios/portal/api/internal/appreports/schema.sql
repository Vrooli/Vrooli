CREATE TABLE IF NOT EXISTS application_reports (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  payload_hash TEXT NOT NULL,
  scenario TEXT NOT NULL,
  owner_url TEXT NOT NULL,
  variant TEXT NOT NULL,
  severity TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  logs_json TEXT NOT NULL,
  inspect_json TEXT NOT NULL,
  screenshot_png BLOB NOT NULL,
  screenshot_cap_hash TEXT NOT NULL,
  screenshot_url TEXT NOT NULL,
  notification_body TEXT NOT NULL,
  status TEXT NOT NULL,
  notification_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_application_reports_owner_created
  ON application_reports(owner, created_at DESC);

-- A recovered pending report with no durable row is closed atomically. This
-- tombstone prevents a late original request from reserving and delivering it
-- after the caller has been told that no report was recorded.
CREATE TABLE IF NOT EXISTS application_report_tombstones (
  id TEXT NOT NULL,
  owner TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(owner, id)
);
