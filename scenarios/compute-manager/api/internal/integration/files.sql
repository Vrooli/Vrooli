-- Copies of a rented computer's files, by the key the rental engine gave them.
-- Bridge and Data Backup Manager know each half by a key made from this one
-- and how often that half failed, so asking again never copies twice.
CREATE TABLE IF NOT EXISTS rental_file_copies (
    key TEXT PRIMARY KEY,
    from_kind TEXT NOT NULL,
    from_id TEXT NOT NULL,
    to_kind TEXT NOT NULL,
    to_id TEXT NOT NULL,
    -- How often bringing the files here failed, and taking them on from here.
    in_failed INTEGER NOT NULL DEFAULT 0,
    out_failed INTEGER NOT NULL DEFAULT 0,
    -- Bridge's names for the computer the files come from, the one that takes
    -- them while this one is off, and the move. leave_at is when they leave by
    -- themselves.
    node_id TEXT NOT NULL DEFAULT '',
    standby_id TEXT NOT NULL DEFAULT '',
    move_id TEXT NOT NULL DEFAULT '',
    leave_at INTEGER NOT NULL DEFAULT 0,
    -- Data Backup Manager's id of the kept copy.
    kept_id TEXT NOT NULL DEFAULT '',
    place TEXT NOT NULL DEFAULT '',
    bytes INTEGER NOT NULL DEFAULT 0,
    kept_until INTEGER NOT NULL DEFAULT 0,
    done INTEGER NOT NULL DEFAULT 0,
    started_at INTEGER NOT NULL,
    done_at INTEGER NOT NULL DEFAULT 0,
    -- The last time the engine asked for it. One nobody asks for is given up.
    asked_at INTEGER NOT NULL
);
