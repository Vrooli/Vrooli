CREATE TABLE IF NOT EXISTS stt_recording_jobs (
    id TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    request_key TEXT NOT NULL,
    request_digest TEXT NOT NULL,
    model_id TEXT NOT NULL,
    request BLOB,
    result BLOB,
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'failed', 'canceled')),
    attempt INTEGER NOT NULL DEFAULT 0,
    lease_until_ms INTEGER NOT NULL DEFAULT 0,
    failure_code TEXT NOT NULL DEFAULT '',
    created_at_ms INTEGER NOT NULL,
    updated_at_ms INTEGER NOT NULL,
    UNIQUE (owner, request_key)
);

CREATE INDEX IF NOT EXISTS stt_recording_jobs_queue ON stt_recording_jobs (status, created_at_ms, id);

CREATE TABLE IF NOT EXISTS stt_recording_checkpoints (
    job_id TEXT PRIMARY KEY REFERENCES stt_recording_jobs(id) ON DELETE CASCADE,
    committed_samples INTEGER NOT NULL DEFAULT 0,
    partial_result BLOB
);
