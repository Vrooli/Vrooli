CREATE TABLE IF NOT EXISTS recording_sessions (
    id TEXT PRIMARY KEY,
    profile_id TEXT,
    status TEXT NOT NULL DEFAULT 'active',
    viewport_width INTEGER,
    viewport_height INTEGER,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    closed_at TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_recording_sessions_profile ON recording_sessions(profile_id);
CREATE INDEX IF NOT EXISTS idx_recording_sessions_status ON recording_sessions(status);
CREATE INDEX IF NOT EXISTS idx_recording_sessions_created_at ON recording_sessions(created_at DESC);

-- The immutable action/page-event journal is separate from workflow derivation.
CREATE TABLE IF NOT EXISTS timeline_entries (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL,
    timestamp TIMESTAMP NOT NULL,
    session_id TEXT NOT NULL REFERENCES recording_sessions(id) ON DELETE CASCADE,
    page_id TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    action_json TEXT,
    page_event_json TEXT
);

CREATE INDEX IF NOT EXISTS idx_timeline_session_sequence ON timeline_entries(session_id, sequence);
CREATE INDEX IF NOT EXISTS idx_timeline_session_page ON timeline_entries(session_id, page_id);
