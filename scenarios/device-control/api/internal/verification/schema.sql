-- A single conditional INSERT claims a key and a worker slot. A single UPDATE
-- publishes both the report and its images, even if the HTTP caller has gone.
CREATE TABLE IF NOT EXISTS device_verifications (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  request_key TEXT NOT NULL,
  started_ms INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('running', 'passed', 'failed', 'unavailable')),
  report TEXT NOT NULL,
  desktop BLOB,
  mobile BLOB,
  UNIQUE (owner, request_key)
);
CREATE INDEX IF NOT EXISTS device_verifications_owner ON device_verifications(owner, started_ms DESC, id DESC);
CREATE INDEX IF NOT EXISTS device_verifications_running ON device_verifications(started_ms) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS device_verifications_images ON device_verifications(started_ms) WHERE desktop IS NOT NULL;
