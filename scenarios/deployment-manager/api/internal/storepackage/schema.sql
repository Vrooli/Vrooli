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
