CREATE TABLE IF NOT EXISTS shop_list_sequences (
    site TEXT PRIMARY KEY,
    sequence INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS shop_calls (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    call_key TEXT UNIQUE NOT NULL,
    app TEXT NOT NULL,
    shop TEXT NOT NULL,
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    request TEXT NOT NULL,
    receipt TEXT NOT NULL,
    effect INTEGER NOT NULL,
    uncertain INTEGER NOT NULL DEFAULT 0,
    current_state INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS shop_calls_target
    ON shop_calls(app, shop, platform, channel, seq);

CREATE UNIQUE INDEX IF NOT EXISTS shop_one_effect
    ON shop_calls(app, shop, channel) WHERE uncertain=1;

CREATE UNIQUE INDEX IF NOT EXISTS shop_one_trial
    ON shop_calls(app, channel, json_extract(request, '$.profile')) WHERE uncertain=2;

CREATE TABLE IF NOT EXISTS shop_trial_uploads (
    call_key TEXT PRIMARY KEY REFERENCES shop_calls(call_key),
    artifact_id INTEGER NOT NULL CHECK(artifact_id>0)
);
