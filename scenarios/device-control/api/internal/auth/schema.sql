CREATE TABLE IF NOT EXISTS device_control_auth_profiles (
 id TEXT PRIMARY KEY, device_id TEXT NOT NULL, method TEXT NOT NULL,
 credential_identity TEXT NOT NULL, credential_field TEXT NOT NULL,
 verification TEXT NOT NULL, max_attempts INTEGER NOT NULL,
 attempt_limit_ms INTEGER NOT NULL, settle_ms INTEGER NOT NULL,
 status TEXT NOT NULL, last_outcome TEXT NOT NULL DEFAULT '',
 revoked_at TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS device_control_auth_profiles_device ON device_control_auth_profiles(device_id, status);
