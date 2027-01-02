-- Exact proposed and base bytes are independent of sandbox lifetime and shared
-- by digest. There is intentionally no operation for deleting retained pins.
CREATE TABLE IF NOT EXISTS review_content (
    digest TEXT PRIMARY KEY,
    content BLOB NOT NULL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS review_revision (
    sequence INTEGER PRIMARY KEY,
    id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    world TEXT NOT NULL,
    manifest BLOB NOT NULL,
    summary BLOB NOT NULL,
    UNIQUE(id,revision)
);
CREATE INDEX IF NOT EXISTS review_in_world ON review_revision(world,sequence DESC);

CREATE TABLE IF NOT EXISTS review_selection (
    id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    selection BLOB NOT NULL,
    PRIMARY KEY(id,revision),
    FOREIGN KEY(id,revision) REFERENCES review_revision(id,revision)
) WITHOUT ROWID;

-- A request can be replayed only with its original payload and operation.
CREATE TABLE IF NOT EXISTS review_request (
    request_id TEXT PRIMARY KEY,
    digest TEXT NOT NULL,
    id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    FOREIGN KEY(id,revision) REFERENCES review_revision(id,revision)
) WITHOUT ROWID;

-- Intent, owner acknowledgement and cancellation are append-only. A newer
-- status never removes evidence of earlier activity or replaces a manifest.
CREATE TABLE IF NOT EXISTS review_event (
    sequence INTEGER PRIMARY KEY,
    id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    path TEXT NOT NULL,
    state TEXT NOT NULL,
    receipt BLOB NOT NULL,
    FOREIGN KEY(id,revision) REFERENCES review_selection(id,revision)
);
CREATE INDEX IF NOT EXISTS review_latest ON review_event(id,revision,path,sequence DESC);
