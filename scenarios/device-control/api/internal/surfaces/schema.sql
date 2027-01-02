CREATE TABLE IF NOT EXISTS surface_recordings (
    id TEXT PRIMARY KEY,
    owner_key TEXT NOT NULL,
    surface_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    control_id TEXT NOT NULL,
    started_ms INTEGER NOT NULL,
    expires_ms INTEGER NOT NULL,
    stopped_ms INTEGER,
    interrupted INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS surface_recordings_current
    ON surface_recordings(owner_key, surface_id) WHERE stopped_ms IS NULL;
CREATE INDEX IF NOT EXISTS surface_recordings_history
    ON surface_recordings(owner_key, surface_id, started_ms DESC);
CREATE TABLE IF NOT EXISTS surface_actions (
    recording_id TEXT NOT NULL REFERENCES surface_recordings(id) ON DELETE CASCADE,
    sequence INTEGER NOT NULL CHECK(sequence BETWEEN 1 AND 4096),
    at_ms INTEGER NOT NULL,
    payload TEXT NOT NULL,
    PRIMARY KEY(recording_id, sequence)
);

-- The key and authority address stay in the owner's credential service.
CREATE TABLE IF NOT EXISTS surface_browserbase (
    owner_key TEXT PRIMARY KEY,
    connection_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    max_seconds INTEGER NOT NULL,
    grant_digest TEXT NOT NULL,
    generation TEXT NOT NULL,
    paused INTEGER NOT NULL DEFAULT 0
);
