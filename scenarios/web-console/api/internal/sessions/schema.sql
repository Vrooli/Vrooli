-- Web Console SQLite Schema
-- Workspace layout (pane ordering, tab groups) is persisted here for
-- cross-device sync. Session PTY state remains process-bound.

-- Terminal sessions (metadata only; PTY state is process-bound).
-- status state machine: live -> awaiting_recovery -> {live | dismissed}.
-- The sessionstore status transition owner validates and persists these
-- edges; everywhere else the row is implicitly 'live'. agent_type+agent_session_id are
-- populated from the codex rollout session_meta event or the claude Stop
-- hook payload, and are sufficient input to reattach an agent on recovery.
CREATE TABLE IF NOT EXISTS sessions (
    id TEXT PRIMARY KEY,
    backend TEXT NOT NULL DEFAULT 'standard',
	 shell TEXT NOT NULL DEFAULT '',
    cols INTEGER NOT NULL DEFAULT 80,
    rows INTEGER NOT NULL DEFAULT 24,
    policy_mode TEXT NOT NULL DEFAULT 'never' CHECK(policy_mode IN ('never', 'preset', 'custom', 'idle')),
    policy_duration TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    detached INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'live'
        CHECK(status IN ('live','awaiting_recovery','dismissed')),
    agent_type TEXT NOT NULL DEFAULT 'none'
        CHECK(agent_type IN ('none','codex','claude','opencode','grok')),
    launch_command TEXT NOT NULL DEFAULT '',
    agent_session_id TEXT NOT NULL DEFAULT '',
    cwd TEXT NOT NULL DEFAULT '',
    last_rollout_path TEXT NOT NULL DEFAULT '',
    last_activity_at TEXT NOT NULL DEFAULT '',
    orphaned_at TEXT NOT NULL DEFAULT '',
    recovered_into TEXT NOT NULL DEFAULT '',
    archived_at TEXT NOT NULL DEFAULT '',
    -- Provenance: who opened this session. Rows predating this column are
    -- backfilled to 'ui' by the ALTER TABLE migration in api/main.go, because
    -- every historical session was opened from the web UI.
    origin TEXT NOT NULL DEFAULT 'ui',
    owner TEXT NOT NULL DEFAULT '',
    display_label TEXT NOT NULL DEFAULT '',
    launch_mode TEXT NOT NULL DEFAULT 'unknown',
    control_mode TEXT NOT NULL DEFAULT 'unknown',
    native_owner TEXT NOT NULL DEFAULT '',
    native_transport TEXT NOT NULL DEFAULT '',
    provider_version TEXT NOT NULL DEFAULT '',
    native_thread_id TEXT NOT NULL DEFAULT '',
    last_verified_turn_id TEXT NOT NULL DEFAULT '',
    native_turn_activity TEXT NOT NULL DEFAULT '',
    forked_from_native_session TEXT NOT NULL DEFAULT '',
    launch_descriptor_json TEXT NOT NULL DEFAULT '',
    create_fingerprint TEXT NOT NULL DEFAULT '',
    business_account_id TEXT NOT NULL DEFAULT '',
    managed_tool_profile TEXT NOT NULL DEFAULT '',
    -- Why a policy archived the session (empty for a manual archive).
    archive_note TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_sessions_created ON sessions(created_at DESC);
-- Indexes on the recovery-hardening columns are created by the migrations
-- block in api/main.go AFTER the ALTER TABLE statements add the columns.
-- They live there so an existing DB whose `sessions` table predates this
-- migration can be brought up to date without schema.sql failing on
-- CREATE INDEX against a not-yet-added column.

-- Conversation tracking state. This is the semantic message history used by
-- the messages pane, unread counters, and TTS cursor tracking.
CREATE TABLE IF NOT EXISTS conversation_sessions (
    session_id TEXT PRIMARY KEY,
    last_sequence INTEGER NOT NULL DEFAULT 0,
    last_seen_sequence INTEGER NOT NULL DEFAULT 0,
    last_listened_sequence INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE IF NOT EXISTS conversation_events (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    source TEXT NOT NULL,
    role TEXT NOT NULL CHECK(role IN ('assistant', 'user')),
    text TEXT NOT NULL,
    speech_paragraphs TEXT NOT NULL DEFAULT '[]',
    original_speech_paragraphs TEXT,
    summarized INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    occurred_at TEXT,
    sequence INTEGER NOT NULL,
    delivery_state TEXT NOT NULL,
    tts_state TEXT NOT NULL,
    consumption_state TEXT NOT NULL,
    native_provenance_json TEXT,
    -- What the row is and who wrote it (agenttranscript.Classification):
    -- kind is message|attachment|notice|context|tool_call|tool_result|reasoning,
    -- author is human|agent|harness|automation|peer, label is the tool name or
    -- the recogniser's reason, and thread_id is the agent thread ('' = main).
    kind TEXT NOT NULL DEFAULT 'message',
    author TEXT NOT NULL DEFAULT '',
    author_name TEXT NOT NULL DEFAULT '',
    label TEXT NOT NULL DEFAULT '',
    thread_id TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (session_id) REFERENCES conversation_sessions(session_id) ON DELETE CASCADE,
    UNIQUE(session_id, sequence)
);

-- Retention leaves holes in sequence numbers. Maintain the exact number of
-- surviving rows for archive listings, including copied recovery history.
CREATE TABLE IF NOT EXISTS conversation_event_counts (
    session_id TEXT PRIMARY KEY REFERENCES conversation_sessions(session_id) ON DELETE CASCADE,
    retained INTEGER NOT NULL CHECK (retained >= 0)
) WITHOUT ROWID;

CREATE TRIGGER IF NOT EXISTS conversation_count_insert AFTER INSERT ON conversation_events BEGIN
    INSERT INTO conversation_event_counts(session_id, retained) VALUES (NEW.session_id, 1)
    ON CONFLICT(session_id) DO UPDATE SET retained = retained + 1;
END;
CREATE TRIGGER IF NOT EXISTS conversation_count_delete AFTER DELETE ON conversation_events BEGIN
    UPDATE conversation_event_counts SET retained = retained - 1 WHERE session_id = OLD.session_id;
END;
CREATE TRIGGER IF NOT EXISTS conversation_count_move AFTER UPDATE OF session_id ON conversation_events
WHEN OLD.session_id <> NEW.session_id BEGIN
    UPDATE conversation_event_counts SET retained = retained - 1 WHERE session_id = OLD.session_id;
    INSERT INTO conversation_event_counts(session_id, retained) VALUES (NEW.session_id, 1)
    ON CONFLICT(session_id) DO UPDATE SET retained = retained + 1;
END;

-- A schema replay counts only sessions predating the projection.
INSERT INTO conversation_event_counts(session_id, retained)
SELECT s.session_id, (SELECT COUNT(*) FROM conversation_events e WHERE e.session_id = s.session_id)
FROM conversation_sessions s
WHERE NOT EXISTS (SELECT 1 FROM conversation_event_counts c WHERE c.session_id = s.session_id);

-- The agents whose traffic forms a thread inside a session: Codex subagents
-- and approval reviews, Claude subagents and teammates. Rows reference a
-- thread by conversation_events.thread_id; summaries are aggregated on read.
CREATE TABLE IF NOT EXISTS conversation_threads (
    session_id TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'subagent',
    label TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    parent_thread_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    PRIMARY KEY (session_id, thread_id),
    FOREIGN KEY (session_id) REFERENCES conversation_sessions(session_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS conversation_control_receipts (
    operation_id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    event_id TEXT NOT NULL,
    request_fingerprint TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    reason_code TEXT NOT NULL,
    detail TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- Immutable lifecycle receipts make archive, recovery, reconciliation and
-- permanent deletion attributable and replay-safe.  INSERT OR IGNORE is the
-- repository-level idempotency guard for a stable operation_id.
CREATE TABLE IF NOT EXISTS session_lifecycle_receipts (
    operation_id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    actor_kind TEXT NOT NULL,
    actor_id TEXT NOT NULL DEFAULT '',
    command TEXT NOT NULL,
    from_state TEXT NOT NULL,
    to_state TEXT NOT NULL,
    reason_code TEXT NOT NULL,
    status TEXT NOT NULL,
    error_code TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    completed_at TEXT
);

CREATE INDEX IF NOT EXISTS idx_session_lifecycle_receipts_session
    ON session_lifecycle_receipts(session_id, created_at DESC);

-- Canonical Web Console identity. Native source references are opaque and are
-- never rewritten by reconciliation.
CREATE TABLE IF NOT EXISTS conversation_catalog (
    session_id TEXT PRIMARY KEY,
    lifecycle_state TEXT NOT NULL,
    lifecycle_version INTEGER NOT NULL DEFAULT 1,
    backend TEXT NOT NULL DEFAULT '',
    agent_type TEXT NOT NULL DEFAULT '',
    agent_session_id TEXT NOT NULL DEFAULT '',
    agent_home_ref TEXT NOT NULL DEFAULT '',
    rollout_ref TEXT NOT NULL DEFAULT '',
    original_title TEXT NOT NULL DEFAULT '',
    current_title TEXT NOT NULL DEFAULT '',
    topic_summary TEXT NOT NULL DEFAULT '',
    cwd TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    last_activity_at TEXT NOT NULL,
    archived_at TEXT,
    deleted_at TEXT,
    recovered_into TEXT NOT NULL DEFAULT '',
    source_fingerprint TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS conversation_aliases (
    session_id TEXT NOT NULL REFERENCES conversation_catalog(session_id) ON DELETE CASCADE,
    alias_kind TEXT NOT NULL,
    alias_value TEXT NOT NULL,
    observed_at TEXT NOT NULL,
    PRIMARY KEY (alias_kind, alias_value)
);

CREATE INDEX IF NOT EXISTS idx_conversation_catalog_state ON conversation_catalog(lifecycle_state);
CREATE INDEX IF NOT EXISTS idx_conversation_aliases_session ON conversation_aliases(session_id);

CREATE TABLE IF NOT EXISTS continuity_reconciliation_manifests (
    hash TEXT PRIMARY KEY,
    generation TEXT NOT NULL,
    items_json TEXT NOT NULL,
    previous_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS continuity_reconciliation_progress (
    operation_id TEXT PRIMARY KEY,
    manifest_hash TEXT NOT NULL,
    actor_id TEXT NOT NULL,
    next_offset INTEGER NOT NULL DEFAULT 0,
    total_items INTEGER NOT NULL,
    status TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS continuity_reconciliation_item_receipts (
    operation_id TEXT NOT NULL,
    item_index INTEGER NOT NULL,
    manifest_hash TEXT NOT NULL,
    session_id TEXT NOT NULL,
    action TEXT NOT NULL,
    status TEXT NOT NULL,
    error_code TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    completed_at TEXT,
    PRIMARY KEY (operation_id, item_index)
);

CREATE TABLE IF NOT EXISTS continuity_publication_queue (
    session_id TEXT PRIMARY KEY,
    lifecycle_state TEXT NOT NULL,
    source_fingerprint TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    published_fingerprint TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

-- Generic per-source ingestion cursors for newer agent transcript adapters
-- (Grok updates.jsonl tailing, OpenCode HTTP reconciliation). The cursor is an
-- opaque, source-defined string: a byte offset for append-only JSONL, or a
-- JSON high-water mark for full-history reconciliation.
CREATE TABLE IF NOT EXISTS agent_transcript_checkpoints (
    source TEXT NOT NULL,
    source_key TEXT NOT NULL,
    web_console_session_id TEXT NOT NULL,
    cursor TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (source, source_key)
);

CREATE INDEX IF NOT EXISTS idx_agent_transcript_checkpoints_session
    ON agent_transcript_checkpoints(web_console_session_id);

-- Shortcut profiles with scope hierarchy
CREATE TABLE IF NOT EXISTS shortcut_profiles (
    id TEXT PRIMARY KEY,
    scope TEXT NOT NULL DEFAULT 'service' CHECK(scope IN ('service', 'workspace', 'parent')),
    name TEXT NOT NULL,
    shortcuts TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_shortcut_profiles_scope ON shortcut_profiles(scope);

-- Agent display preferences are independent of legacy whole-profile edits.
-- Empty profile_id names the built-in fallback when there is no profile.
CREATE TABLE IF NOT EXISTS shortcut_agent_preferences (
    profile_id TEXT PRIMARY KEY,
    ordered_agent_ids TEXT NOT NULL DEFAULT '[]',
    hidden_agent_ids TEXT NOT NULL DEFAULT '[]',
    revision INTEGER NOT NULL DEFAULT 0,
    order_mode TEXT NOT NULL DEFAULT 'custom',
    last_launched_at TEXT NOT NULL DEFAULT '{}'
);

-- Tab groups for organizing terminal panes
CREATE TABLE IF NOT EXISTS tab_groups (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL DEFAULT 'Group',
    color TEXT NOT NULL DEFAULT '#3b82f6',
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_collapsed INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_tab_groups_sort ON tab_groups(sort_order);

-- Workspace pane metadata (ordering, appearance, group membership)
-- session_id references sessions but without FK constraint since sessions
-- are managed in-memory by SessionManager.
CREATE TABLE IF NOT EXISTS workspace_panes (
    session_id TEXT PRIMARY KEY,
    name TEXT NOT NULL DEFAULT 'terminal',
    header_color TEXT NOT NULL DEFAULT 'transparent',
    theme_id TEXT NOT NULL DEFAULT 'default',
    font_size INTEGER NOT NULL DEFAULT 14,
    sort_order INTEGER NOT NULL DEFAULT 0,
    group_id TEXT REFERENCES tab_groups(id) ON DELETE SET NULL,
    is_active INTEGER NOT NULL DEFAULT 0,
    supports_messages_view INTEGER NOT NULL DEFAULT 0,
    -- User-set "come back to this" flag. Independent of the conversation read
    -- cursor, which only moves forward and exists only for message-capable
    -- sessions. See applyColumnMigrations for the matching ADD COLUMN.
    manually_unread INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_workspace_panes_sort ON workspace_panes(sort_order);
CREATE INDEX IF NOT EXISTS idx_workspace_panes_group ON workspace_panes(group_id);

-- Roles: named positions inside a group.
--
-- session_id is NULL while the role is WAITING: the role holds a command and
-- no process. That is the whole point of the table — a group can express a
-- position that has not started yet, which is what makes auto-closing an
-- empty group safe (a group with a waiting role is not finished).
--
-- Roles are NOT a replacement for workspace_panes. A pane is the runtime
-- projection of a live session and is keyed BY session_id; a role is the
-- durable identity inside a group. They are joined by session_id, and a pane
-- whose session appears in no role is an ordinary hand-grouped session.
--
-- ON DELETE CASCADE differs deliberately from workspace_panes.group_id, which
-- is ON DELETE SET NULL. A pane survives its group because it owns a live
-- session; a role has no meaning outside its group, so it goes with it.
CREATE TABLE IF NOT EXISTS workspace_roles (
    id TEXT PRIMARY KEY,
    group_id TEXT NOT NULL REFERENCES tab_groups(id) ON DELETE CASCADE,
    label TEXT NOT NULL DEFAULT 'Role',
    command TEXT NOT NULL DEFAULT '',
    working_dir TEXT NOT NULL DEFAULT '',
    incoming_prompt TEXT NOT NULL DEFAULT '',
    backend TEXT NOT NULL DEFAULT '',
    target_id TEXT NOT NULL DEFAULT '',
    session_id TEXT,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_workspace_roles_group ON workspace_roles(group_id, sort_order);

-- One session can back at most one role. The index is PARTIAL so any number
-- of roles may wait at once (NULL session_id), while a running session can
-- never be claimed by two roles.
CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_roles_session
    ON workspace_roles(session_id) WHERE session_id IS NOT NULL;

-- Group templates: a saved role list. `roles` is a JSON array, mirroring
-- shortcut_profiles.shortcuts, so this scenario has ONE storage idiom for a
-- configuration row that owns an ordered child list.
--
-- There is deliberately no privileged-row column. A seeded example is an ordinary
-- row written through the public upsert path and is deletable like any other.
CREATE TABLE IF NOT EXISTS group_templates (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT '',
    roles TEXT NOT NULL DEFAULT '[]',
    use_count INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- Capture rules: decide when a handoff is SUGGESTED. A rule never sends
-- anything, which is why an operator-authored pattern is safe to ship.
CREATE TABLE IF NOT EXISTS handoff_rules (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    source TEXT NOT NULL DEFAULT 'file_path'
        CHECK(source IN ('file_path', 'message_text')),
    pattern TEXT NOT NULL DEFAULT '',
    surfaces TEXT NOT NULL DEFAULT '[]',
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_handoff_rules_sort ON handoff_rules(sort_order);

-- AI provider configuration
CREATE TABLE IF NOT EXISTS ai_provider_configs (
    name TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 1,
    priority INTEGER NOT NULL DEFAULT 1,
    timeout_sec INTEGER NOT NULL DEFAULT 30,
    max_retries INTEGER NOT NULL DEFAULT 0
);

-- One pursuit per conversation. The revision fences competing browser tabs
-- and workers. Only running pursuits need background observation.
CREATE TABLE IF NOT EXISTS conversation_goals (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    active INTEGER NOT NULL,
    record TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS conversation_goals_active ON conversation_goals(active) WHERE active = 1;
