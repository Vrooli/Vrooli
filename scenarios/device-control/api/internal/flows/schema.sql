CREATE TABLE IF NOT EXISTS device_control_anchors (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, target TEXT NOT NULL, bounds_json TEXT NOT NULL,
 confidence REAL NOT NULL, created_at TEXT NOT NULL, frame_sha256 TEXT NOT NULL DEFAULT ''
); CREATE INDEX IF NOT EXISTS device_control_anchors_target ON device_control_anchors(target, name);

CREATE TABLE IF NOT EXISTS device_control_flow_library (
 id TEXT NOT NULL, version INTEGER NOT NULL, device_id TEXT NOT NULL, context_key TEXT NOT NULL,
 source_run_id TEXT NOT NULL, flow_json TEXT NOT NULL, receipt_json TEXT NOT NULL, created_at TEXT NOT NULL,
 PRIMARY KEY(id, version), UNIQUE(source_run_id, device_id, context_key));
 CREATE INDEX IF NOT EXISTS device_control_flow_library_lookup ON device_control_flow_library(device_id, context_key);
