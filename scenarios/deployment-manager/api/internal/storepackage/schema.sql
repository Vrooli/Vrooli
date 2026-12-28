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
