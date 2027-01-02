-- Operator feedback on reviewer verdicts: the labelled refusal/flag corpus.
-- One row per (job, output); re-labelling replaces it. Evidence and finding are
-- the reviewer's JSON snapshotted at record time, so the corpus survives job
-- retention and never needs to read another domain's tables.
CREATE TABLE IF NOT EXISTS safety_feedback (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    owner_key        TEXT NOT NULL DEFAULT 'personal-local-owner',
    job_id           TEXT    NOT NULL,
    output_ref       TEXT    NOT NULL DEFAULT '',
    label            TEXT    NOT NULL,
    action           TEXT    NOT NULL DEFAULT '',
    reason_code      TEXT    NOT NULL DEFAULT '',
    safety_review    TEXT    NOT NULL DEFAULT '',
    score            REAL    NOT NULL DEFAULT 0,
    operation        TEXT    NOT NULL DEFAULT '',
    model_id         TEXT    NOT NULL DEFAULT '',
    profile_name     TEXT    NOT NULL DEFAULT '',
    reviewer_version TEXT    NOT NULL DEFAULT '',
    note             TEXT    NOT NULL DEFAULT '',
    actor            TEXT    NOT NULL DEFAULT '',
    evidence         TEXT    NOT NULL DEFAULT '',
    finding          TEXT    NOT NULL DEFAULT '',
    recorded_at      TEXT    NOT NULL,
    UNIQUE (job_id, output_ref)
);

CREATE INDEX IF NOT EXISTS idx_safety_feedback_label ON safety_feedback (label);
CREATE INDEX IF NOT EXISTS idx_safety_feedback_reason ON safety_feedback (reason_code);
CREATE INDEX IF NOT EXISTS idx_safety_feedback_recorded ON safety_feedback (recorded_at DESC);

-- A decision contains typed facts only. Never store prompts, names or bytes.
CREATE TABLE IF NOT EXISTS safety_decisions (
    id TEXT PRIMARY KEY,
    owner_key TEXT NOT NULL,
    actor TEXT NOT NULL,
    application TEXT NOT NULL,
    operation TEXT NOT NULL,
    job_id TEXT NOT NULL,
    facts TEXT NOT NULL,
    answer TEXT NOT NULL,
    recorded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS safety_decision_job ON safety_decisions(owner_key, job_id);

-- Facts and parents outlive the result cache. Identical bytes from more than
-- one operation inherit the most restrictive rights from every occurrence.
CREATE TABLE IF NOT EXISTS safety_origins (
    owner_key TEXT NOT NULL,
    digest TEXT NOT NULL,
    decision_id TEXT NOT NULL REFERENCES safety_decisions(id),
    facts TEXT NOT NULL,
    origin TEXT NOT NULL,
    PRIMARY KEY(owner_key, digest, decision_id)
);

-- A producer can inspect its own intermediate files. Everybody else needs
-- the release decision. A crash before release leaves the file inaccessible.
CREATE TABLE IF NOT EXISTS safety_releases (
    owner_key TEXT NOT NULL,
    blob_key TEXT NOT NULL,
    pending_id TEXT NOT NULL,
    decision_id TEXT NOT NULL DEFAULT '',
    digest TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(owner_key, blob_key)
);
CREATE TABLE IF NOT EXISTS safety_settings (
    owner_key TEXT PRIMARY KEY,
    settings TEXT NOT NULL
);

-- The note is limited to one person, one version of a photo and one use.
-- Unlinking a name or removing the asset also removes its permissions.
CREATE TABLE IF NOT EXISTS safety_agreements (
    owner_key TEXT NOT NULL,
    asset_id TEXT NOT NULL,
    subject_id TEXT NOT NULL,
    digest TEXT NOT NULL,
    scope TEXT NOT NULL CHECK(scope IN ('likeness','sexual')),
    adult INTEGER NOT NULL CHECK(adult IN (0,1)),
    self INTEGER NOT NULL CHECK(self IN (0,1)),
    actor TEXT NOT NULL CHECK(actor='owner'),
    recorded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY(owner_key,asset_id,subject_id,scope),
    FOREIGN KEY(asset_id,subject_id) REFERENCES photo_asset_subject(asset_id,subject_id) ON DELETE CASCADE
);
