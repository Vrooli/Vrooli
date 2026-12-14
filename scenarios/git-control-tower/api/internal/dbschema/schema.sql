CREATE TABLE IF NOT EXISTS git_audit_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    operation TEXT NOT NULL,
    repo_dir TEXT NOT NULL,
    branch TEXT,
    paths TEXT,
    commit_hash TEXT,
    commit_message TEXT,
    success INTEGER NOT NULL DEFAULT 0,
    error_message TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    metadata TEXT
);
CREATE INDEX IF NOT EXISTS idx_audit_log_operation ON git_audit_log(operation);
CREATE INDEX IF NOT EXISTS idx_audit_log_created_at ON git_audit_log(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_branch ON git_audit_log(branch);
CREATE INDEX IF NOT EXISTS idx_audit_log_op_created ON git_audit_log(operation, created_at DESC);

CREATE TABLE IF NOT EXISTS git_repos (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    path TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    remote_url TEXT,
    added_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_opened_at TEXT,
    is_favorite INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_git_repos_last_opened ON git_repos(last_opened_at DESC);
CREATE INDEX IF NOT EXISTS idx_git_repos_added_at ON git_repos(added_at DESC);

CREATE TABLE IF NOT EXISTS git_repo_state (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS git_repo_precommit (
    repo_path TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 0,
    command TEXT NOT NULL DEFAULT '',
    working_directory TEXT NOT NULL DEFAULT '',
    timeout_seconds INTEGER NOT NULL DEFAULT 300,
    run_before_commit INTEGER NOT NULL DEFAULT 1,
    allow_override INTEGER NOT NULL DEFAULT 1,
    declared_inputs_json TEXT NOT NULL DEFAULT '[]',
    last_status TEXT,
    last_exit_code INTEGER,
    last_summary TEXT,
    last_stdout TEXT,
    last_stderr TEXT,
    last_duration_ms INTEGER,
    last_timestamp TEXT,
    hook_install_status TEXT,
    hook_install_reason TEXT,
    hook_existing_kind TEXT,
    hook_installed_at TEXT,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE IF NOT EXISTS git_commit_check_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    repo_path TEXT NOT NULL,
    commit_hash TEXT NOT NULL,
    kind TEXT NOT NULL,
    status TEXT NOT NULL,
    command TEXT NOT NULL DEFAULT '',
    exit_code INTEGER NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    stdout TEXT,
    stderr TEXT,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    check_job_id TEXT,
    candidate_digest TEXT,
    config_digest TEXT,
    timestamp TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS idx_commit_check_runs_repo_hash ON git_commit_check_runs(repo_path, commit_hash);
CREATE INDEX IF NOT EXISTS idx_commit_check_runs_repo_created ON git_commit_check_runs(repo_path, created_at DESC);

-- A commit attempt records the candidate and the terminal result of one
-- human-authorized Git mutation. Diagnostics are stable categories and safe
-- summaries; raw hook/Git output and message text are never stored here.
CREATE TABLE IF NOT EXISTS git_commit_attempts (
    intent_id TEXT PRIMARY KEY,
    repository TEXT NOT NULL,
    base_head TEXT NOT NULL DEFAULT '',
    candidate_tree TEXT NOT NULL,
    message_digest TEXT NOT NULL,
    amend INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL,
    commit_hash TEXT NOT NULL DEFAULT '',
    error_code TEXT NOT NULL DEFAULT '',
    failure_stage TEXT NOT NULL DEFAULT '',
    safe_summary TEXT NOT NULL DEFAULT '',
    mutation_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_commit_attempt_repo_updated ON git_commit_attempts(repository, updated_at DESC);

-- A queued attempt keeps its retirement binding until the queue acknowledges it.
CREATE TABLE IF NOT EXISTS git_commit_queue_completions (
    intent_id TEXT PRIMARY KEY REFERENCES git_commit_attempts(intent_id),
    repository_id TEXT NOT NULL,
    entry_id TEXT NOT NULL,
    snapshot_digest TEXT NOT NULL
);

-- Candidate checks are durable, candidate-bound work. A row in `running`
-- state without a live owner is incomplete and must be restarted, never read
-- as a passing result.
CREATE TABLE IF NOT EXISTS git_precommit_candidate_checks (
    job_id TEXT PRIMARY KEY,
    repo_path TEXT NOT NULL,
    candidate_digest TEXT NOT NULL,
    config_digest TEXT NOT NULL,
    state TEXT NOT NULL,
    owner_id TEXT NOT NULL,
    result_json TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(repo_path, candidate_digest, config_digest)
);
CREATE INDEX IF NOT EXISTS idx_candidate_checks_repo_created ON git_precommit_candidate_checks(repo_path, created_at DESC);

-- Mutation intents are durable authorization receipts. The raw opaque intent
-- ID is never stored; only its SHA-256 digest is persisted so a database dump
-- cannot be replayed as a bearer credential.
CREATE TABLE IF NOT EXISTS git_mutation_intents (
    intent_hash TEXT PRIMARY KEY,
    principal_id TEXT NOT NULL,
    repository_id TEXT NOT NULL,
    operation TEXT NOT NULL,
    expected_revision TEXT NOT NULL,
    subject_digest TEXT NOT NULL,
    policy_version TEXT NOT NULL DEFAULT '',
    issued_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    consumed_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_mutation_intents_expiry ON git_mutation_intents(expires_at);
CREATE INDEX IF NOT EXISTS idx_mutation_intents_principal ON git_mutation_intents(principal_id, issued_at DESC);

-- Source mirror operations contain only review metadata and receipts. Artifact
-- bytes remain owned by source-ramp and private staging snapshots are ephemeral.
CREATE TABLE IF NOT EXISTS git_source_mirror_operations (
    operation_id TEXT PRIMARY KEY,
    distribution_id TEXT NOT NULL,
    repository_id TEXT NOT NULL,
    target_identity TEXT NOT NULL,
    destination_prefix TEXT NOT NULL,
    plan_json TEXT NOT NULL,
    unresolved_json TEXT NOT NULL DEFAULT '[]',
    runtime_json TEXT NOT NULL DEFAULT '[]',
    artifact_digest TEXT NOT NULL,
    source_scenario TEXT NOT NULL DEFAULT '',
    source_target_kind TEXT NOT NULL DEFAULT '',
    source_target_id TEXT NOT NULL DEFAULT '',
    source_digest TEXT NOT NULL DEFAULT '',
    closure_digest TEXT NOT NULL DEFAULT '',
    recipe_digest TEXT NOT NULL DEFAULT '',
    policy_digest TEXT NOT NULL DEFAULT '',
    artifact_id TEXT NOT NULL DEFAULT '',
    approval_digest TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    manifest_digest TEXT NOT NULL DEFAULT '',
    applied_paths_json TEXT NOT NULL DEFAULT '[]',
    error_category TEXT NOT NULL DEFAULT '',
    safe_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    created_at_ns INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_source_mirror_repo_updated ON git_source_mirror_operations(repository_id, updated_at DESC);
