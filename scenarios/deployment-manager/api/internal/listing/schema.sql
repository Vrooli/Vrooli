CREATE TABLE IF NOT EXISTS shop_listings (
    app TEXT PRIMARY KEY,
    revision INTEGER NOT NULL,
    body TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS shop_picture_sets (
    app TEXT NOT NULL,
    walk TEXT NOT NULL,
    started INTEGER NOT NULL,
    version TEXT NOT NULL,
    digest TEXT NOT NULL,
    changed INTEGER NOT NULL,
    images BLOB NOT NULL,
    PRIMARY KEY(app, walk)
);

CREATE INDEX IF NOT EXISTS shop_picture_sets_head
    ON shop_picture_sets(app, started DESC);
