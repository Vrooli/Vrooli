# Session Recovery

Web Console persists traditional terminal panes with `backend=persistent` in tmux. Managed Codex app-server panes have a separate native owner. The
session row is the normal recovery pointer, but it is not the only continuity
source: the conversation catalog, aliases, checkpoints, workspace panes, and
native agent history can outlive that row. If metadata is missing, use the
typed continuity audit and reconciliation surfaces; do not assume the history
is lost or recreate it manually.

There are three continuity modes:

- **Normal restart recovery (automatic).** API restarts but the host and tmux server stay alive. `Recover()` re-attaches to surviving `wc-<id>` tmux sessions, status stays `live`, the user sees no interruption.
- **Crash recovery (one CLI call).** After a host reboot or tmux server loss, the tmux session is gone but its DB row is preserved with `status='awaiting_recovery'`, agent identity (`agent_type`, `agent_session_id`, `cwd`, `last_rollout_path`), and `orphaned_at`. Run `web-console session recover <id>` to spawn a fresh persistent pane, copy the per-session `CODEX_HOME`, carry over the prior conversation history, and submit the resume command. This does not restore an interrupted turn or prove the provider accepted the command; inspect the new pane.
- **Deliberate archive and reopen.** Closing a pane sets `archived_at`, stops its process, and preserves its row, pane identity, and conversation. The archive drawer searches retained messages and shows whether the entry is `Reopenable`, `Read-only`, or has `Nothing to restore`. Reopen uses the same recovery workflow and idempotency contract as crash recovery.

This guide covers the supported (CLI-driven) flow. The legacy manual procedure lives in the appendix for the case where the API itself is broken.

### Managed Codex app-server panes

On shutdown, Web Console closes managed app-server transports and preserves
their session metadata. At startup it reloads eligible live sessions using the
exact stored native thread ID. The last observed turn activity is persisted
separately from lifecycle status. A legacy row with no activity evidence is
unknown.

Reloading a thread restores access to its conversation. Codex can start a
fresh turn for a persisted active goal. Preserve the exact native thread,
its launch settings, the Codex home with its rollout and goal state, and
the workspace or external work journal the goal uses to verify progress.
Paused goals stay paused.

An interrupted ordinary turn requires explicit continuation. The provider
has no API for restoring its pending tool calls or execution cursor. A work
owner needs durable outcomes or idempotency keys for any effects it may
already have attempted. Launches created with an Agent Manager child
identity require a fresh authorized handoff. Web Console claims the exact
session and native thread durably before asking Codex to reopen it. A
failed or unconfirmed handoff is left for explicit recovery. A confirmed
owner can be replaced after its clean close or a verified change of boot.

The shared maintenance fence drains API ingress, disconnects clients, and
reports detached work. An ordinary running Codex turn or a turn waiting for
native input delays drain. The inventory identifies native active goals,
unknown provider state, Agent Manager handoffs, and tmux panes requiring
explicit host recovery. The root-peer host lifecycle socket shares this
admission gate and stores its receipt in Web Console’s database. It restores
closed admission before HTTP serving after a process restart. Prepare and
checkpoint require the current kernel boot ID. The matching operation may
release the fence after a warm abort or a reboot.

Host drain waits for ordinary running turns and blocks unsupported PTYs,
input waits, and ambiguous recovery state. Eligible native goals retain
their durable state and continue through Codex after restart.

## Quick Triage

```bash
vrooli scenario status web-console
web-console session list                # live sessions
web-console session list-recoverable    # rows whose tmux session died
```

If `list-recoverable` is empty after a crash, either nothing was running on the persistent backend (check with `web-console session list` against a known-good run) or the API's startup `Recover()` log line says `awaiting_recovery=0`. The startup log lives at `~/.vrooli/logs/scenarios/web-console/vrooli.develop.web-console.start-api.log` and looks like:

```
recovery: recovered=2 awaiting_recovery=1 orphaned_tmux=0 (awaiting_recovery rows preserved for explicit recovery via /api/v1/sessions/recoverable)
```

`awaiting_recovery=N` is the count you can recover. If this prints `awaiting_recovery=0` after a crash you remember had agents in it, jump to the appendix.

If the session row is absent, run the continuity surfaces before using the
manual appendix:

```bash
web-console continuity integrity --json
web-console continuity search --query "remembered text" --state any --json
# Find an archived native-goal owner conversation by its goal/thread ID:
web-console continuity search --query "NATIVE_GOAL_ID" --state any --json
web-console continuity inspect --thread-id THREAD_ID --json
web-console continuity reconcile --json
```

These commands include orphaned conversation evidence. The integrity output
reports `uncataloged_conversations` for projections missing both a session
row and a catalog entry. `integrity` also hashes every retained message body
(`event_content_hash`), which takes minutes on a large archive the first time
after a restart. The hash is combined from one hash per conversation, and later
audits reread only the conversations whose events changed since the last one. For the drift counts alone, use
`web-console continuity health --json`, which answers in milliseconds.
`continuity search` matches whole words (the last word also as a prefix) and
session or thread identifiers; it does not match fragments inside a word. Reconciliation preview reads evidence without writing
a manifest. The first apply recomputes and verifies the reviewed hash before
persisting the plan and progress.

## Recover Codex / Claude Panes

```bash
web-console session list-recoverable
# Recoverable sessions: 3
# Recoverable:
#   8a10aa94 | agent=codex | session=019dfdf4 | orphaned=2026-05-06T19:08Z
#   815af6c6 | agent=codex | session=019dfe84 | orphaned=2026-05-06T19:08Z
#   d458939a | agent=claude | session=019dfde5 | orphaned=2026-05-06T19:08Z

web-console session recover 8a10aa94-29d1-472d-a910-7a5548a7ca35
# Recovered 8a10aa94 -> 30563c58
# Agent: codex
# Pasted: codex --yolo resume 019dfdf4-a8d6-7e10-aee2-6b6bd6d495a6
# CODEX_HOME copied: true
```

What `recover` does, in order:

1. Validates the row is `awaiting_recovery` and has enough agent identity to reattach (codex requires nothing more; claude requires a non-empty `agent_session_id`).
2. Creates a fresh `backend=persistent` pane inheriting `shell`, `cols`, `rows`, and `policy` from the orphan.
3. For codex panes, only the session-owned rollout tree is copied into the new pane's path. Shared configuration and regenerable runtime state are recreated or linked by the agent launcher; recovery does not duplicate the whole home.
4. Copies the orphan's conversation history (`conversation_sessions` cursor + all `conversation_events`) onto the new session id, preserving sequence numbers and per-event playback/consumption state so the **messages view is populated on reattach** instead of starting empty. A copy failure aborts recovery and is recorded as a failed lifecycle receipt; the original source remains available for a retry.
5. Pastes the appropriate resume command into the new pane:
   - `codex --yolo resume <agent_session_id>` (or `--last` if id is empty)
   - `claude --resume <agent_session_id> --dangerously-skip-permissions`
6. Marks the orphan row `dismissed` with `recovered_into=<new_session_id>`.

Recovery is idempotent on `X-Idempotency-Key`. The on-disk `CODEX_HOME` of the orphan is preserved even after dismiss; only the DB row transitions to `dismissed`.

To drop an orphan you don't want to recover (UI noise reduction, on-disk state is kept):

```bash
web-console session dismiss 8a10aa94-29d1-472d-a910-7a5548a7ca35
```

## Archive and recovery UI

The session close control commits the archive immediately and offers Undo for approximately eight seconds as a convenience. The sidebar's pinned Archive row opens a recent-session name filter. The full archive drawer searches message text across all retained lineages, opens the selected transcript read-only, exports it, and can stage a message into the active live composer. Metadata orphans are surfaced as recoverable/degraded entries rather than omitted.

Each entry declares one restore state before the operator acts:

| State | Meaning |
|---|---|
| `Reopenable` | Agent identity and exact session-owned history are available. |
| `Read-only` | The conversation is intact, but agent history was pruned or was never recorded. |
| `Nothing to restore` | No resumable agent and no captured messages exist. |

When the API has `awaiting_recovery` rows, the workspace shows a compact amber count above the tab strip. Select **View in archive** to open the archive drawer with the Crash orphans filter selected. The drawer is the only surface that lists or acts on crash orphans. **Reattach all** processes rows sequentially and continues after an individual failure; every row uses a stable `X-Idempotency-Key`, so an ambiguous network retry cannot create a duplicate replacement pane. Rows without safe recovery identity render with `Reattach` disabled and explain why.

Recovery moves the original workspace-pane record to the replacement session in the same SQLite transaction: name, header color, group, ordering, active state, theme, font size, and message-view capability are retained. The replacement inherits the original working directory as well.

Managed Codex recovery is separate from legacy PTY recovery. A session marked
`codex_app_server` is resumed only with its persisted native thread, launch
descriptor, owner identity, and verified branch lineage. If the app-server
handshake or thread check fails, the session is marked `recovery_only`; Web
Console does not guess from the newest rollout file or attach a second writer.
Executing native-control receipts found during startup are marked
`failed-uncertain` and require reconciliation before projected history is
changed.

## Storage Locations

| Data | Path |
|------|------|
| SQLite database (default host) | `~/.vrooli/data/vrooli/web-console/web-console.db` |
| Per-pane `CODEX_HOME` (default host) | `~/.vrooli/state/vrooli/web-console/sessions/codex/<web-console-session-id>/` |
| Per-pane Claude state, when present (default host) | `~/.vrooli/state/vrooli/web-console/sessions/claude/<web-console-session-id>/` |
| Claude project history | `~/.claude/projects/<project-key>/*.jsonl` |
| API startup log | `~/.vrooli/logs/scenarios/web-console/vrooli.develop.web-console.start-api.log` |
| Web-console tmux socket (default host) | `~/.vrooli/state/vrooli/web-console/sessions/tmux/wc.sock` |
| Tmux session name | `wc-<web-console-session-id>` |

## Session lifecycle

```
                      create (UI/CLI)
                             │
                             ▼
                           live ─── close ───► archived
                             │                   │
              tmux missing on startup       reopen
                             │                   │
                             ▼                   ▼
                    awaiting_recovery ────────► live
                       │           │
                    dismiss     reattach
                       │           │
                       ▼           ▼
                    archived      live

        any retained state ── confirmed permanent delete ──► gone
```

`archived_at` is independent of `status`: deliberate archive uses the timestamp, while crash recovery uses `awaiting_recovery`. Dismiss makes a crash orphan an ordinary retained archive. Reopen and Reattach both use the recovery implementation, copy the conversation to a replacement session, and link the old row through `recovered_into`; archive listing collapses that lineage to one entry.

## Retention

Archive retention is unlimited by default. `web-console session archive-retention` reports the current policy and measured storage. `web-console session archive-prune` is a dry run; use `--apply` only after reviewing its actions.

For a bounded continuity audit and repair preview, use:

```bash
web-console continuity integrity --json
web-console continuity search --query "remembered text" --state any --json
web-console continuity reconcile --json
web-console continuity publish --json
```

Reconciliation is dry-run by default. Apply requires a reviewed generation,
manifest hash, stable operation ID, and verified `continuity.reconcile`
authority. Start with a dry run that sends no generation: it observes the
current inventory generation, binds the manifest to it, and returns both. Send
that generation and manifest hash on later pages and on the apply, with the
same operation ID throughout. An apply is refused when the inventory has moved
since the dry run; start a new dry run then.

Do not take the generation from `continuity integrity`. That audit hashes
every message body, which takes minutes on a large archive, and live capture
moves the inventory in that time (the native archive indexer replaces
checkpoints whose keys are content hashes, so even level counts do not mean an
unchanged inventory). Its generation describes the snapshot it hashed, not the
inventory when the reply arrives.

A conversation projection without a live session row (a native archive
import, or a Claude subagent transcript picked up by the archive indexer) is
catalogued in the transaction that creates it, through the same record builder
and the same missing-row predicate the repair uses. Its record carries the
harness as `agent_type` but claims no agent-session alias, because an archive
import often mirrors a conversation a pane already owns under that native id.
Continuity health therefore reports uncataloged conversations only for rows
written before that behaviour, or by a path that bypassed the conversation
repository; the repair below is the recovery tool for those.

For missing-catalog health repair, use the existing
`/api/v1/conversations/catalog` endpoint with `scope=uncataloged`. Review GET
pages using `batch_size` and `offset`, starting without `generation` and then
sending the returned `generation` and `manifest_hash`. POST the reviewed
`manifest_hash` and `generation` with `apply=true` and
`X-Idempotency-Key`. The delegated authorization target is
`web-console:continuity/uncataloged`. Each apply batch is capped at 500.
A row qualifies only while its conversation projection exists and both the
session and catalog entries are absent. The operation writes catalog records,
aliases, and publication and reconciliation bookkeeping.

Publication is a separate bounded operation. It imports native transcript
sources into Agent Manager using stable Web Console/session provenance; an
Agent Manager outage leaves local search and recovery available. Explicit
permanent deletion queues a derived-index tombstone while the canonical local
evidence remains governed by Web Console's lifecycle receipt.

Configured retention prunes exact session-owned agent history before transcript rows. This preserves search and moves an entry from `Reopenable` to `Read-only`. It can permanently delete a transcript only when the entry has no messages, has an explicit `archived_at`, and exceeds `WC_ARCHIVE_MESSAGELESS_AGE_DAYS`. `WC_ARCHIVE_AGENT_HOME_AGE_DAYS` controls history age and `WC_ARCHIVE_MAX_BYTES` is a soft total-size ceiling; zero disables each limit.

## How agent identity is captured

The recovery endpoints rely on `agent_type` + `agent_session_id` being on the row. Three independent populators put them there:

- **Codex tailer** — when `CodexTailer` first opens a rollout under a session's `CODEX_HOME`, it parses the `session_meta` first line and stores `agent_type=codex`, `agent_session_id=<payload.id>`, `cwd=<payload.cwd>`, `last_rollout_path`.
- **Claude Stop hook** — `POST /api/v1/hooks/stop` carries `web_console_session_id`, `session_id` (claude's own UUID), and `cwd`. The handler stores `agent_type=claude`, `agent_session_id=<session_id>`, `cwd`.
- **Launch metadata** — `CreateSessionRequest` accepts optional `launch_command` and `agent_type`. The UI launcher sends them when the user picks a shortcut; they populate the row up front (the tailer/hook will refine `agent_session_id` once the agent emits something). When Create sets `execute_launch_command=true`, the server types `launch_command` and a submitting newline into the fresh session's stdin through the same command-input path used by recovery, so a programmatic caller can launch a command headlessly with no browser attached. Clipboard paste remains bracketed; command launch uses keystroke semantics so Bash submits the newline.

If a pane runs an agent we don't classify (custom command), `agent_type` stays `none` and the row appears in `list-recoverable` with `recoverable=false`. The on-disk state is still preserved; the row just can't be auto-resumed and the appendix below applies.

## Appendix: Manual fallback (for when the CLI itself is broken)

This is the historical procedure documented for the 2026-05-01 incident. Use it only when `web-console session recover` is unavailable (e.g., the API panics during startup so the recovery routes never bind). It is intentionally verbose — every step is independently verifiable.

### A.1 Find lost session ids without the CLI

If the API can serve some routes but the CLI is broken:

```bash
api_port=$(vrooli scenario port web-console API_PORT)
curl -sS "http://127.0.0.1:$api_port/api/v1/sessions/recoverable" | jq
```

If the API is fully down, walk the codex state tree:

```bash
for d in ~/.local/state/vrooli/web-console/sessions/codex/*/sessions; do
  id="${d%/sessions}"; id="${id##*/}"
  latest=$(find "$d" -name '*.jsonl' 2>/dev/null | sort | tail -1)
  [ -z "$latest" ] && continue
  echo "$id $(head -1 "$latest" | jq -r '.payload.id // empty')"
done
```

### A.2 Recreate the pane manually

```bash
api="http://127.0.0.1:$api_port"
new_id="$(
  curl -sS -X POST "$api/api/v1/sessions" \
    -H 'Content-Type: application/json' \
    -d '{"shell":"/bin/bash","cols":120,"rows":36,"backend":"persistent","policy":{"mode":"never"}}' |
  jq -r '.id'
)"

old_id="<old-web-console-session-id>"
old_home="$HOME/.local/state/vrooli/web-console/sessions/codex/$old_id"
new_home="$HOME/.local/state/vrooli/web-console/sessions/codex/$new_id"
mkdir -p "$new_home/sessions"
rsync -a "$old_home/sessions/" "$new_home/sessions/"

curl -sS -X PUT "$api/api/v1/workspace/panes/$new_id" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Restored Codex","supports_messages_view":true}' | jq
```

### A.3 Submit the resume command

The simplest path is a Python WebSocket client; see the script template at the end of this section. Codex resume:

```bash
codex_session=<from A.1>
echo "codex --yolo resume $codex_session"
```

For Claude, prefer `claude --resume <id>` over `--continue` — guessing the latest project is unsafe.

```python
# resume_command.py
import json, websocket
ws = websocket.create_connection(f"ws://127.0.0.1:{api_port}/api/v1/sessions/{new_id}/ws")
while True:
    msg = json.loads(ws.recv())
    if msg.get("type") == "session_ready":
        break
ws.send(json.dumps({"type": "stdin", "data": "codex --yolo resume <id>\n"}))
ws.close()
```

### A.4 Copy conversation events (manual fallback only)

> The CLI `web-console session recover` now copies conversation history automatically (step 4 above). This manual SQL is only needed in the broken-API fallback where you recreated the pane by hand in A.2.

If the lost pane had assistant messages already captured by the server, copy them into the new pane's session id:

```bash
db="$HOME/.vrooli/data/vrooli/web-console/web-console.db"
sqlite3 "$db" ".backup '$db.pre-session-recovery-$(date -u +%Y%m%dT%H%M%SZ).bak'"

sqlite3 "$db" <<SQL
BEGIN;
INSERT OR IGNORE INTO conversation_sessions (
    session_id, last_sequence, last_seen_sequence, last_listened_sequence, created_at, updated_at
) SELECT '<new-id>', last_sequence, last_seen_sequence, last_listened_sequence, created_at,
         strftime('%Y-%m-%dT%H:%M:%fZ','now')
  FROM conversation_sessions WHERE session_id = '<old-id>';

INSERT OR IGNORE INTO conversation_events (
    id, session_id, source, role, text, speech_paragraphs, original_speech_paragraphs,
    summarized, created_at, sequence, delivery_state, tts_state, consumption_state
) SELECT lower(hex(randomblob(16))), '<new-id>', source, role, text,
         speech_paragraphs, original_speech_paragraphs, summarized, created_at, sequence,
         delivery_state, tts_state, consumption_state
  FROM conversation_events WHERE session_id = '<old-id>';
COMMIT;
SQL
```

### A.5 Verify

```bash
web-console session list                    # new pane appears
socket="$HOME/.vrooli/state/vrooli/web-console/sessions/tmux/wc.sock"
tmux -S "$socket" list-sessions             # wc-<new-id> alive
tmux -S "$socket" capture-pane -pt "wc-<new-id>" -S -80
```

## Incident Pattern From 2026-05-01

During the 2026-05-01 host crash, the API started cleanly but `Recover()` deleted ten persisted session metadata rows because no matching tmux session survived. Eight Codex panes had recoverable rollout histories; two had server-side conversation events but no rollout. Recovery required manually recreating panes, rsync-ing each `CODEX_HOME`, and pasting `codex --yolo resume` over a WebSocket. Post-hardening (this version of the doc), that whole sequence collapses to:

```bash
for id in $(web-console session list-recoverable --json | jq -r '.[].id'); do
  web-console session recover "$id"
done
```

Claude panes are still gated on a non-empty `agent_session_id` because guessing is unsafe.
