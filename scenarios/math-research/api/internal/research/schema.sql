CREATE TABLE IF NOT EXISTS problems (
    id TEXT PRIMARY KEY NOT NULL,
    source_url TEXT NOT NULL,
    statement TEXT NOT NULL,
    target TEXT NOT NULL,
    target_sha256 TEXT NOT NULL,
    registered_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS catalog_snapshots (
    id TEXT PRIMARY KEY NOT NULL,
    sha256 TEXT NOT NULL,
    source_json TEXT NOT NULL,
    captured_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS reviewed_claims (
    id TEXT PRIMARY KEY NOT NULL,
    snapshot_id TEXT NOT NULL REFERENCES catalog_snapshots(id),
    input_json TEXT NOT NULL,
    recorded_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS reviewed_claims_snapshot ON reviewed_claims(snapshot_id, id);

CREATE TABLE IF NOT EXISTS research_replays (
    claim_id TEXT NOT NULL REFERENCES reviewed_claims(id),
    id TEXT NOT NULL,
    input_json TEXT NOT NULL,
    recorded_at INTEGER NOT NULL,
    PRIMARY KEY (claim_id, id)
);

CREATE TABLE IF NOT EXISTS peer_reviews (
    id TEXT PRIMARY KEY NOT NULL,
    claim_id TEXT NOT NULL REFERENCES reviewed_claims(id),
    target_sha256 TEXT NOT NULL,
    draft_sha256 TEXT NOT NULL,
    input_json TEXT NOT NULL,
    recorded_at INTEGER NOT NULL,
    supersedes_review_id TEXT UNIQUE REFERENCES peer_reviews(id)
);

CREATE INDEX IF NOT EXISTS peer_reviews_claim ON peer_reviews(claim_id, id);
CREATE INDEX IF NOT EXISTS peer_reviews_revision ON peer_reviews(claim_id, target_sha256, draft_sha256, id);

CREATE TABLE IF NOT EXISTS statement_reviews (
    problem_id TEXT PRIMARY KEY NOT NULL REFERENCES problems(id),
    source_snapshot_id TEXT REFERENCES catalog_snapshots(id),
    source_sha256 TEXT NOT NULL,
    statement_sha256 TEXT NOT NULL,
    target_sha256 TEXT NOT NULL,
    reviewer TEXT NOT NULL,
    notes TEXT NOT NULL,
    reviewed_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS proof_receipts (
    problem_id TEXT NOT NULL REFERENCES problems(id),
    receipt_id TEXT NOT NULL,
    candidate TEXT NOT NULL,
    verdict TEXT NOT NULL CHECK (verdict IN ('verified', 'rejected')),
    target_sha256 TEXT NOT NULL,
    candidate_sha256 TEXT NOT NULL,
    lean_toolchain TEXT NOT NULL,
    mathlib_commit TEXT NOT NULL,
    checker_sha256 TEXT NOT NULL,
    axioms TEXT NOT NULL,
    diagnostics TEXT NOT NULL,
    checked_at INTEGER NOT NULL,
    PRIMARY KEY (problem_id, receipt_id)
);

CREATE TABLE IF NOT EXISTS attempts (
    problem_id TEXT NOT NULL REFERENCES problems(id),
    attempt_id TEXT NOT NULL,
    resume_from TEXT NOT NULL,
    started_at INTEGER NOT NULL,
    PRIMARY KEY (problem_id, attempt_id)
);

CREATE TABLE IF NOT EXISTS attempt_results (
    problem_id TEXT NOT NULL,
    attempt_id TEXT NOT NULL,
    execution_id TEXT NOT NULL,
    checkpoint TEXT NOT NULL,
    proof_receipt_id TEXT,
    finished_at INTEGER NOT NULL,
    PRIMARY KEY (problem_id, attempt_id),
    FOREIGN KEY (problem_id, attempt_id) REFERENCES attempts(problem_id, attempt_id),
    FOREIGN KEY (problem_id, proof_receipt_id) REFERENCES proof_receipts(problem_id, receipt_id)
        DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE IF NOT EXISTS prover_handoffs (
    problem_id TEXT NOT NULL,
    attempt_id TEXT NOT NULL,
    execution_id TEXT NOT NULL UNIQUE,
    handoff_json TEXT NOT NULL,
    PRIMARY KEY (problem_id, attempt_id),
    FOREIGN KEY (problem_id, attempt_id) REFERENCES attempts(problem_id, attempt_id)
);

CREATE TABLE IF NOT EXISTS proof_provenance_events (
    problem_id TEXT NOT NULL,
    receipt_id TEXT NOT NULL,
    destination TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('submitted', 'upstream-accepted')),
    evidence TEXT NOT NULL,
    recorded_at INTEGER NOT NULL,
    PRIMARY KEY (problem_id, receipt_id, destination, state),
    FOREIGN KEY (problem_id, receipt_id) REFERENCES proof_receipts(problem_id, receipt_id)
);
