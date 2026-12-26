CREATE TABLE IF NOT EXISTS shopper_boots (
    id TEXT PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS shopper_walks (
    seq INTEGER PRIMARY KEY,
    id TEXT UNIQUE,
    app TEXT,
    shop TEXT,
    platform TEXT,
    version TEXT,
    digest TEXT,
    result BLOB
);

CREATE INDEX IF NOT EXISTS shopper_candidate
    ON shopper_walks(app, shop, platform, version, digest, seq);

CREATE INDEX IF NOT EXISTS shopper_destination ON shopper_walks(app,shop,platform,seq);

-- Reserve before asking Agent Manager. A retry uses the same walk identity.
CREATE TABLE IF NOT EXISTS shopper_repairs (
    walk_id TEXT PRIMARY KEY REFERENCES shopper_walks(id),
    step TEXT NOT NULL,
    attempt INTEGER NOT NULL CHECK(attempt BETWEEN 1 AND 3),
    requested_by TEXT NOT NULL,
    task_id TEXT NOT NULL DEFAULT '',
    lease TEXT NOT NULL,
    lease_until INTEGER NOT NULL
);

-- A tester's account of an installation is never automated evidence.
CREATE TABLE IF NOT EXISTS shopper_device_checks (
    seq INTEGER PRIMARY KEY,
    id TEXT NOT NULL UNIQUE,
    app TEXT NOT NULL,
    profile TEXT NOT NULL,
    shop TEXT NOT NULL,
    version TEXT NOT NULL,
    digest TEXT NOT NULL,
    channel TEXT NOT NULL,
    created_at TEXT NOT NULL,
    creator TEXT NOT NULL,
    reporter TEXT CHECK (reporter <> creator),
    report BLOB,
    CHECK ((reporter IS NULL) = (report IS NULL))
);
CREATE INDEX IF NOT EXISTS shopper_phone_history
    ON shopper_device_checks(app, profile, shop, seq);

-- Retain the original failure when the tester tries another build.
CREATE TABLE IF NOT EXISTS shopper_device_rechecks (
    check_id TEXT PRIMARY KEY REFERENCES shopper_device_checks(id),
    original_id TEXT NOT NULL REFERENCES shopper_device_checks(id),
    CHECK (check_id <> original_id)
);
