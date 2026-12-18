CREATE TABLE IF NOT EXISTS stt_recording_uploads (
    id TEXT PRIMARY KEY NOT NULL,
    owner TEXT NOT NULL,
    request_key TEXT NOT NULL,
    total_bytes INTEGER NOT NULL CHECK (total_bytes > 0),
    sha256 BLOB NOT NULL CHECK (length(sha256) = 32),
    received_bytes INTEGER NOT NULL DEFAULT 0 CHECK (received_bytes BETWEEN 0 AND total_bytes),
    next_sequence INTEGER NOT NULL DEFAULT 0 CHECK (next_sequence >= 0),
    expires_at_ms INTEGER NOT NULL,
    sealed INTEGER NOT NULL DEFAULT 0 CHECK (sealed IN (0, 1)),
    UNIQUE (owner, request_key)
);

CREATE INDEX IF NOT EXISTS stt_recording_uploads_expiry
    ON stt_recording_uploads (expires_at_ms);

CREATE TABLE IF NOT EXISTS stt_recording_upload_chunks (
    upload_id TEXT NOT NULL REFERENCES stt_recording_uploads (id),
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    ciphertext BLOB NOT NULL,
    PRIMARY KEY (upload_id, sequence)
);

-- Failed jobs retain their source reference even if the owner deletes the
-- upload. This lets retry distinguish a missing staged source from inline audio.
CREATE TABLE IF NOT EXISTS stt_recording_upload_job_holds (
    job_id TEXT PRIMARY KEY NOT NULL,
    upload_id TEXT UNIQUE NOT NULL,
    active INTEGER NOT NULL CHECK (active IN (0, 1))
);

CREATE TABLE IF NOT EXISTS stt_recording_upload_receipts (
    id TEXT PRIMARY KEY NOT NULL,
    owner TEXT NOT NULL,
    request_key TEXT NOT NULL,
    total_bytes INTEGER NOT NULL,
    sha256 BLOB NOT NULL,
    next_sequence INTEGER NOT NULL,
    expires_at_ms INTEGER NOT NULL,
    UNIQUE (owner, request_key)
);

CREATE INDEX IF NOT EXISTS stt_recording_upload_receipts_expiry
    ON stt_recording_upload_receipts (expires_at_ms);
