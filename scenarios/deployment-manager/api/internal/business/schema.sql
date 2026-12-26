CREATE TABLE IF NOT EXISTS shop_questions (
    id INTEGER PRIMARY KEY,
    app TEXT NOT NULL,
    shop TEXT NOT NULL,
    source_key TEXT NOT NULL,
    kind TEXT NOT NULL,
    body TEXT NOT NULL,
    due TEXT NOT NULL,
    draft TEXT NOT NULL DEFAULT '',
    answered INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 1,
    UNIQUE(app, shop, source_key)
);

CREATE TABLE IF NOT EXISTS shop_question_wishes (
    question_id INTEGER PRIMARY KEY REFERENCES shop_questions(id),
    title TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS shop_review_details (
    question_id INTEGER PRIMARY KEY REFERENCES shop_questions(id),
    reviewer TEXT NOT NULL,
    stars INTEGER CHECK(stars BETWEEN 1 AND 5)
);

CREATE TABLE IF NOT EXISTS shop_refund_notices (
    question_id INTEGER PRIMARY KEY REFERENCES shop_questions(id),
    intent TEXT NOT NULL,
    retry_at INTEGER NOT NULL DEFAULT 0,
    accepted_at INTEGER
);

CREATE INDEX IF NOT EXISTS shop_questions_due
    ON shop_questions(answered, due);

-- A human observation on one refused build. It confers no delivery rights.
CREATE TABLE IF NOT EXISTS shop_reviewer_signins (
    question_id INTEGER PRIMARY KEY REFERENCES shop_questions(id),
    version TEXT NOT NULL,
    digest TEXT NOT NULL,
    recorded_at TEXT NOT NULL
);

-- Shopper owns the evidence and all subsequent verdicts.
CREATE TABLE IF NOT EXISTS shop_question_walks (
    question_id INTEGER PRIMARY KEY REFERENCES shop_questions(id),
    walk_id TEXT NOT NULL CHECK (length(walk_id) > 0)
);
