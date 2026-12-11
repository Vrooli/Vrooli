-- Vrooli Autoheal SQLite Schema
-- Primary persistence backend for desktop/portable deployments.

CREATE TABLE IF NOT EXISTS health_results (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    check_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('ok', 'warning', 'critical', 'not-applicable', 'undetermined')),
    message TEXT NOT NULL,
    details TEXT NOT NULL DEFAULT '{}',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_health_results_check_id_created
    ON health_results (check_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_health_results_created_at
    ON health_results (created_at DESC);

CREATE TABLE IF NOT EXISTS host_inventory_snapshots (
    id TEXT PRIMARY KEY,
    collected_at TEXT NOT NULL,
    platform TEXT NOT NULL,
    os TEXT NOT NULL,
    arch TEXT NOT NULL,
    boot_id TEXT,
    kernel_release TEXT,
    fingerprint TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    inventory_json TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_host_inventory_snapshots_collected
    ON host_inventory_snapshots (collected_at DESC);

CREATE INDEX IF NOT EXISTS idx_host_inventory_snapshots_fingerprint
    ON host_inventory_snapshots (fingerprint);

CREATE TABLE IF NOT EXISTS host_inventory_changes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    from_snapshot_id TEXT,
    to_snapshot_id TEXT,
    change_type TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    summary TEXT NOT NULL,
    details_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (from_snapshot_id) REFERENCES host_inventory_snapshots(id),
    FOREIGN KEY (to_snapshot_id) REFERENCES host_inventory_snapshots(id)
);

CREATE INDEX IF NOT EXISTS idx_host_inventory_changes_created
    ON host_inventory_changes (created_at DESC);

CREATE TABLE IF NOT EXISTS system_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    fingerprint TEXT NOT NULL UNIQUE,
    occurred_at TEXT NOT NULL,
    ingested_at TEXT NOT NULL,
    source TEXT NOT NULL,
    platform TEXT NOT NULL,
    category TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    title TEXT NOT NULL,
    summary TEXT NOT NULL,
    boot_id TEXT,
    details_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_system_events_occurred
    ON system_events (occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_system_events_category_occurred
    ON system_events (category, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_system_events_source_occurred
    ON system_events (source, occurred_at DESC);

CREATE TABLE IF NOT EXISTS system_event_sources (
    source TEXT PRIMARY KEY,
    platform TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('ok', 'unsupported', 'degraded', 'failed')),
    last_ingested_at TEXT NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    capabilities_json TEXT NOT NULL DEFAULT '{}'
);

-- Incremental ingest progress for journal-backed sources. Keyed by a logical
-- source key (e.g. "journalctl/kernel"). `cursor` is the journald __CURSOR of
-- the last successfully-ingested entry on the current boot; it advances ONLY
-- after a successful ingest so a failed read never skips events. `boot_id`
-- pins the cursor to a boot so a reboot forces a fresh read rather than
-- replaying a stale cursor against a rotated journal.
CREATE TABLE IF NOT EXISTS journal_cursors (
    source_key TEXT PRIMARY KEY,
    cursor TEXT NOT NULL DEFAULT '',
    boot_id TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

-- Per-boot "already scanned" markers so immutable historical boots are grepped
-- at most once instead of every ingest. `source_key` namespaces the marker to
-- a logical scan family so independent passes don't collide.
CREATE TABLE IF NOT EXISTS journal_scanned_boots (
    source_key TEXT NOT NULL,
    boot_id TEXT NOT NULL,
    scanned_at TEXT NOT NULL,
    PRIMARY KEY (source_key, boot_id)
);

CREATE TABLE IF NOT EXISTS incidents (
    id TEXT PRIMARY KEY,
    fingerprint TEXT NOT NULL UNIQUE,
    type TEXT NOT NULL CHECK (type IN ('host_integrity', 'unclean_boot', 'resource_failure', 'scenario_failure', 'autoheal_failure', 'manual', 'host_pressure')),
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    status TEXT NOT NULL CHECK (status IN ('open', 'acknowledged', 'resolved', 'ignored')),
    title TEXT NOT NULL,
    summary TEXT NOT NULL,
    detected_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    resolved_at TEXT,
    acknowledged_at TEXT,
    ignored_at TEXT,
    boot_id TEXT,
    previous_boot_id TEXT,
    source_check_ids_json TEXT NOT NULL DEFAULT '[]',
    source_result_ids_json TEXT NOT NULL DEFAULT '[]',
    evidence_json TEXT NOT NULL DEFAULT '{}',
    recommendations_json TEXT NOT NULL DEFAULT '[]',
    diagnosis TEXT NOT NULL DEFAULT '',
    confidence TEXT NOT NULL DEFAULT '',
    evidence_items_json TEXT NOT NULL DEFAULT '[]',
    corroboration_needed_json TEXT NOT NULL DEFAULT '[]',
    safe_actions_json TEXT NOT NULL DEFAULT '[]',
    operator_actions_json TEXT NOT NULL DEFAULT '[]',
    rollback_or_fallback_json TEXT NOT NULL DEFAULT '[]',
    post_checks_json TEXT NOT NULL DEFAULT '[]',
    remediation_candidates_json TEXT NOT NULL DEFAULT '[]',
    remediation_artifacts_json TEXT NOT NULL DEFAULT '[]',
    outcome_json TEXT,
    event_count INTEGER NOT NULL DEFAULT 1,
    observation_count INTEGER NOT NULL DEFAULT 0,
    operator_notes TEXT NOT NULL DEFAULT '',
    remediation_decision_generation INTEGER NOT NULL DEFAULT 0,
    remediation_decision_revision INTEGER NOT NULL DEFAULT 0,
    remediation_decision_event_id TEXT NOT NULL DEFAULT '',
    remediation_decision_candidate_id TEXT NOT NULL DEFAULT '',
    remediation_candidate_digest TEXT NOT NULL DEFAULT '',
    remediation_decision_expires_at TEXT
);

-- Immutable remediation requests live beside (not inside) the opening-FYI
-- queue. A request is retried byte-for-byte by event ID. Superseding a pending
-- revision is explicit; it is not falsely reported as published.
CREATE TABLE IF NOT EXISTS incident_remediation_publications (
    event_id TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL,
    generation INTEGER NOT NULL,
    revision INTEGER NOT NULL,
    candidate_digest TEXT NOT NULL,
    event_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    published_at TEXT,
    superseded_at TEXT,
    withdrawn_at TEXT,
    UNIQUE (incident_id, generation, revision)
);

CREATE INDEX IF NOT EXISTS idx_incident_remediation_publications_pending
    ON incident_remediation_publications (created_at, event_id)
    WHERE published_at IS NULL AND superseded_at IS NULL;

-- One immutable incident-open event snapshot per persisted lifecycle.
-- Pending rows are immutable retry snapshots. The accepted acknowledgement
-- deletes the row; the incident's EventCount remains the durable generation.
CREATE TABLE IF NOT EXISTS incident_open_publications (
    incident_id TEXT NOT NULL,
    generation INTEGER NOT NULL,
    event_type TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (incident_id, generation)
);

CREATE INDEX IF NOT EXISTS idx_incident_open_publications_pending
    ON incident_open_publications (created_at, incident_id, generation);

CREATE INDEX IF NOT EXISTS idx_incidents_status_updated
    ON incidents (status, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_incidents_type_severity
    ON incidents (type, severity, updated_at DESC);

CREATE TABLE IF NOT EXISTS incident_observations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    incident_id TEXT NOT NULL,
    observed_at TEXT NOT NULL,
    source_check_id TEXT,
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    status TEXT,
    message TEXT NOT NULL,
    evidence_json TEXT NOT NULL DEFAULT '{}',
    FOREIGN KEY (incident_id) REFERENCES incidents(id)
);

CREATE INDEX IF NOT EXISTS idx_incident_observations_incident
    ON incident_observations (incident_id, observed_at DESC);

-- Retention orders deletes by observed_at across the WHOLE table, which the
-- composite index above cannot serve: it is led by incident_id, so a query with
-- no incident_id predicate has to scan and sort. Every other budgeted table in
-- this schema carries a dedicated index on its time column for the same reason —
-- without one, each prune batch reads the entire table, which is how batched
-- deletion degrades to ~330 rows/sec on a large file.
CREATE INDEX IF NOT EXISTS idx_incident_observations_observed
    ON incident_observations (observed_at);

CREATE TABLE IF NOT EXISTS incident_status_history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    incident_id TEXT NOT NULL,
    from_status TEXT,
    to_status TEXT NOT NULL CHECK (to_status IN ('open', 'acknowledged', 'resolved', 'ignored')),
    note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (incident_id) REFERENCES incidents(id)
);

CREATE INDEX IF NOT EXISTS idx_incident_status_history_incident
    ON incident_status_history (incident_id, created_at DESC);

-- A notification answer is a one-time authorization for one incident and one
-- generated candidate. Keeping this separate from incident notes makes replay
-- detection durable and prevents a caller from turning an arbitrary ask id
-- into permission for a different remediation.
CREATE TABLE IF NOT EXISTS remediation_authorisations (
    ask_id TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL,
    incident_fingerprint TEXT NOT NULL,
    remediation_id TEXT NOT NULL,
    approved_by TEXT NOT NULL DEFAULT '',
    approved_at TEXT NOT NULL,
    consumed_at TEXT
);

CREATE INDEX IF NOT EXISTS idx_remediation_authorisations_incident
    ON remediation_authorisations (incident_id, remediation_id);

-- autoheal_actions was a never-written duplicate of action_logs. Drop it on
-- every schema reconciliation so an upgraded database cannot masquerade as if
-- it still has an authoritative action ledger.
DROP INDEX IF EXISTS idx_autoheal_actions_created_at;
DROP TABLE IF EXISTS autoheal_actions;

CREATE TABLE IF NOT EXISTS action_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    check_id TEXT NOT NULL,
    action_id TEXT NOT NULL,
    success INTEGER NOT NULL DEFAULT 0,
    timed_out INTEGER NOT NULL DEFAULT 0,
    message TEXT NOT NULL,
    output TEXT,
    error TEXT,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_action_logs_check_id_created
    ON action_logs (check_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_action_logs_created_at
    ON action_logs (created_at DESC);

CREATE TABLE IF NOT EXISTS outage_records (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    member_id TEXT NOT NULL,
    cause TEXT NOT NULL,
    opened_at TEXT NOT NULL,
    closed_at TEXT,
    CHECK (closed_at IS NULL OR closed_at > opened_at)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_outage_records_one_open_member
    ON outage_records (member_id)
    WHERE closed_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_outage_records_member_window
    ON outage_records (member_id, opened_at, closed_at);

CREATE TABLE IF NOT EXISTS autoheal_config (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE IF NOT EXISTS heal_trackers (
    check_id TEXT PRIMARY KEY,
    last_attempt TEXT,
    last_success TEXT,
    unhealthy_since TEXT,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    consecutive_timeouts INTEGER NOT NULL DEFAULT 0,
    total_attempts INTEGER NOT NULL DEFAULT 0,
    total_successes INTEGER NOT NULL DEFAULT 0,
    total_timeouts INTEGER NOT NULL DEFAULT 0,
    cooldown_until TEXT,
    suspended_at TEXT,
    suspension_reason TEXT NOT NULL DEFAULT '',
    disposition TEXT NOT NULL DEFAULT '',
    disposition_at TEXT,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE IF NOT EXISTS check_shelves (
    check_id TEXT PRIMARY KEY,
    reason TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    set_by TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_check_shelves_expires_at
    ON check_shelves (expires_at);

-- First unreclaimable-kernel-memory reading of each boot. The generation names
-- the current episode: it advances when a condition clears so a late answer to
-- the cleared episode cannot authorise a new one.
CREATE TABLE IF NOT EXISTS host_maintenance_baselines (
    boot_id TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    unreclaimable_bytes INTEGER NOT NULL,
    observed_at TEXT NOT NULL,
    generation INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (boot_id, fingerprint)
);

-- One durable operator ask per maintenance episode. The columns mirror
-- operatordecision.PendingAsk so the shared raiser owns the state machine while
-- the scenario owns the SQL.
CREATE TABLE IF NOT EXISTS host_maintenance_asks (
    id TEXT PRIMARY KEY,
    subject TEXT NOT NULL,
    state TEXT NOT NULL,
    raised_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    event_id TEXT NOT NULL DEFAULT '',
    published INTEGER NOT NULL DEFAULT 0,
    resolved_at TEXT,
    resolved_by TEXT NOT NULL DEFAULT '',
    extra_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_host_maintenance_asks_subject
    ON host_maintenance_asks (subject, state, expires_at);

-- A human-authorised reboot grant. Nothing in this repository executes it yet;
-- a later executor re-validates boot, fingerprint, generation and expiry before
-- calling the privileged host action. decision_id is unique so a replayed
-- resolution cannot mint a second authorisation.
CREATE TABLE IF NOT EXISTS host_maintenance_grants (
    grant_id TEXT PRIMARY KEY,
    boot_id TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    generation INTEGER NOT NULL,
    decision_id TEXT NOT NULL UNIQUE,
    not_before TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending_execution', 'consumed', 'revoked', 'expired')),
    approved_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_host_maintenance_grants_episode
    ON host_maintenance_grants (fingerprint, boot_id, generation, state);

-- An operator answer that keeps the ask closed. boot_id is empty for a
-- time-only horizon (remind-later) and set for a boot-scoped one (ignore), so a
-- reboot ends the ignore without deleting the record.
CREATE TABLE IF NOT EXISTS host_maintenance_suppressions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    fingerprint TEXT NOT NULL,
    boot_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL,
    until TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    decision_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_host_maintenance_suppressions_lookup
    ON host_maintenance_suppressions (fingerprint, boot_id, until);

CREATE VIEW IF NOT EXISTS latest_health_results AS
SELECT hr.*
FROM health_results hr
JOIN (
    SELECT check_id, MAX(created_at) AS max_created_at
    FROM health_results
    GROUP BY check_id
) latest
ON hr.check_id = latest.check_id AND hr.created_at = latest.max_created_at;

CREATE VIEW IF NOT EXISTS health_summary AS
SELECT
    COUNT(*) AS total_checks,
    SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END) AS ok_count,
    SUM(CASE WHEN status = 'warning' THEN 1 ELSE 0 END) AS warning_count,
    SUM(CASE WHEN status = 'critical' THEN 1 ELSE 0 END) AS critical_count,
    CASE
        WHEN SUM(CASE WHEN status = 'critical' THEN 1 ELSE 0 END) > 0 THEN 'critical'
        WHEN SUM(CASE WHEN status = 'warning' THEN 1 ELSE 0 END) > 0 THEN 'warning'
        ELSE 'ok'
    END AS overall_status
FROM latest_health_results;
