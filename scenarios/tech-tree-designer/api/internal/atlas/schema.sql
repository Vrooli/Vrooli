-- Identity and the compare-and-swap head. Metadata is immutable after creation.
CREATE TABLE IF NOT EXISTS atlas_world (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT NOT NULL,
    source_world_id TEXT,
    source_revision INTEGER,
    revision INTEGER NOT NULL CHECK(revision >= 1),
    FOREIGN KEY(source_world_id, source_revision) REFERENCES atlas_commit(world_id, revision)
);

-- sequence orders commits across worlds for a consistent paged directory.
CREATE TABLE IF NOT EXISTS atlas_commit (
    sequence INTEGER PRIMARY KEY,
    world_id TEXT NOT NULL REFERENCES atlas_world(id),
    revision INTEGER NOT NULL,
    request_id TEXT NOT NULL,
    request_digest BLOB NOT NULL,
    message TEXT NOT NULL,
    created_at TEXT NOT NULL,
    changed INTEGER NOT NULL,
    document_count INTEGER NOT NULL,
    UNIQUE(world_id, revision),
    UNIQUE(world_id, request_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS atlas_creation ON atlas_commit(request_id) WHERE revision = 1;

-- Shared immutable bytes. Forking copies keys and references, never payloads.
CREATE TABLE IF NOT EXISTS atlas_body (
    address INTEGER PRIMARY KEY,
    digest BLOB NOT NULL UNIQUE,
    json TEXT NOT NULL
);

-- Search the immutable bodies once across forks. Contentless FTS stores
-- postings only. The world and revision predicates stay on atlas_document.
CREATE VIRTUAL TABLE IF NOT EXISTS atlas_search USING fts5(json, tokenize='trigram', content='');
CREATE TRIGGER IF NOT EXISTS atlas_index_body AFTER INSERT ON atlas_body BEGIN
    INSERT INTO atlas_search(rowid,json) VALUES (NEW.address,NEW.json);
END;

-- Half-open intervals [revision, until_revision). Closing the current interval
-- never destroys the historical value. Removal needs no tombstone payload.
CREATE TABLE IF NOT EXISTS atlas_document (
    world_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    until_revision INTEGER CHECK(until_revision > revision),
    digest BLOB NOT NULL REFERENCES atlas_body(digest),
    level INTEGER,
    parent TEXT,
    target TEXT,
    pool TEXT,
    PRIMARY KEY(world_id, kind, id, revision),
    FOREIGN KEY(world_id, revision) REFERENCES atlas_commit(world_id, revision) DEFERRABLE INITIALLY DEFERRED,
    FOREIGN KEY(world_id, until_revision) REFERENCES atlas_commit(world_id, revision) DEFERRABLE INITIALLY DEFERRED
) WITHOUT ROWID;
CREATE UNIQUE INDEX IF NOT EXISTS atlas_current ON atlas_document(world_id, kind, id) WHERE until_revision IS NULL;
CREATE INDEX IF NOT EXISTS atlas_children ON atlas_document(world_id, parent, kind, id, revision, until_revision) WHERE parent IS NOT NULL;
CREATE INDEX IF NOT EXISTS atlas_connections ON atlas_document(world_id, target, kind, id, revision, until_revision) WHERE target IS NOT NULL;
CREATE INDEX IF NOT EXISTS atlas_markets ON atlas_document(world_id, pool) WHERE pool IS NOT NULL AND until_revision IS NULL;
CREATE INDEX IF NOT EXISTS atlas_doc_created ON atlas_document(revision, world_id);
CREATE INDEX IF NOT EXISTS atlas_digests ON atlas_document(world_id, digest);
CREATE INDEX IF NOT EXISTS atlas_ids ON atlas_document(world_id, id, kind);
CREATE INDEX IF NOT EXISTS atlas_doc_closed ON atlas_document(world_id, until_revision) WHERE until_revision IS NOT NULL;

-- Continuations belong to this database (including test routing) and remain
-- valid across process restarts. They convey no authority.
CREATE TABLE IF NOT EXISTS atlas_pagination (
    id INTEGER PRIMARY KEY CHECK (id=1),
    signing_key BLOB NOT NULL
);
INSERT OR IGNORE INTO atlas_pagination(id, signing_key) VALUES(1, randomblob(32));
