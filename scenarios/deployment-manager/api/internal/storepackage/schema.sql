CREATE TABLE IF NOT EXISTS shop_packages (
    seq INTEGER PRIMARY KEY,
    app TEXT NOT NULL,
    shop TEXT NOT NULL,
    version TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    receipt TEXT NOT NULL,
    UNIQUE(app, shop, version, sha256)
);

CREATE INDEX IF NOT EXISTS shop_packages_latest
    ON shop_packages(app, shop, version, seq);

-- Human reports of external milestones never participate in shop_calls.
CREATE TABLE IF NOT EXISTS store_submissions (
    app TEXT NOT NULL,
    profile TEXT NOT NULL,
    shop TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    actor TEXT NOT NULL,
    entry TEXT NOT NULL,
    PRIMARY KEY(app, profile, shop, revision)
);

-- A public certificate fingerprint identifies the intended signer. It never
-- grants access to that identity or certifies a particular artifact.
CREATE TABLE IF NOT EXISTS store_signers (
    app TEXT NOT NULL,
    profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    shop TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK(revision > 0),
    fingerprint TEXT NOT NULL,
    actor TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY(app, profile, shop)
);

-- Single-use signing reviews bind a human to one app, identity and bundle.
-- An export never writes a store submission or changes public availability.
CREATE TABLE IF NOT EXISTS ios_exports (
    id TEXT PRIMARY KEY,
    app TEXT NOT NULL,
    profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    actor TEXT NOT NULL,
    reviewed_at INTEGER NOT NULL,
    plan TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('review','running','unknown','verified')),
    started_at INTEGER,
    receipt TEXT
);
CREATE INDEX IF NOT EXISTS ios_exports_profile ON ios_exports(app,profile,started_at DESC);
