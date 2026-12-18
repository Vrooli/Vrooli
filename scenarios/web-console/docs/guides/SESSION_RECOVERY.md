# Session Recovery

Web Console persists traditional terminal panes with `backend=persistent` in tmux. Managed Codex app-server panes have a separate native owner. The
session row is the normal recovery pointer, but it is not the only continuity
source: the conversation catalog, aliases, checkpoints, workspace panes, and
native agent history can outlive that row. If metadata is missing, use the
typed continuity audit and reconciliation surfaces; do not assume the history
is lost or recreate it manually.

There are three continuity modes:

- **Normal restart recovery (automatic).** API restarts but the host and tmux server stay alive. `Recover()` re-attaches to surviving `wc-<id>` tmux sessions, and keeps their status `live`. A disconnected client, failed attach, or unreadable tmux inventory leaves the session available for the watchdog to retry. A missing server or a successful inventory showing no running panes qualifies for crash recovery. A retained pane can still display scrollback after its process exits. Maintenance inventory includes these panes even when automatic recovery skips them.
- **Crash recovery.** After a host reboot or tmux server loss, the tmux session is gone but its DB row is preserved with `status='awaiting_recovery'`, agent identity (`agent_type`, `agent_session_id`, `cwd`, `last_rollout_path`), and `orphaned_at`. Startup attempts up to three replacements at once for newly interrupted persistent UI or legacy agent panes with verified recovery data. It skips business accounts, programmatic sessions, plain shells, archived rows and earlier interruptions. Managed Codex has its own recovery path. For a remaining interruption, run `web-console session recover <id>`. Recovery checks for the original terminal first. A surviving terminal keeps its process and session ID, even if the transcript is unavailable. If inventory or attachment fails, recovery stops. Only a confirmed missing terminal allows Web Console to spawn a fresh persistent pane, copy the per-session `CODEX_HOME`, carry over the prior conversation history, and submit the resume command. This does not restore an interrupted turn or prove the provider accepted the command; inspect the new pane.
- **Deliberate archive and reopen.** Closing a pane sets `archived_at`, stops its process, and preserves its row, pane identity, and conversation. The archive drawer searches retained messages and shows whether the entry is `Reopenable`, `Read-only`, or has `Nothing to restore`. Reopen uses the same recovery workflow and idempotency contract as crash recovery.

The live Codex transcript reader treats a matching `event_msg` followed
immediately by a single-message `response_item` as one delivery. Other repeated
text can represent separate messages. For newly indexed rows the reader uses
the rollout filename, item ID (or byte position) and block number to recognize
a replay even after the file moves to a replacement home. If a checkpoint falls
between the two records, the reader looks back up to 256 KiB for the preceding
event. A transcript position cannot authorize a managed thread fork. Previously
stored rows without those identifiers are not retroactively matched.

Grok recovery requires the original private `updates.jsonl` path and a matching
session ID in the adjacent `summary.json`. The replacement gets its own
`GROK_HOME` with that conversation and its transcript checkpoint. Other
conversations stay in the original home. If the saved identity cannot be
verified, retained messages remain readable and resume is unavailable.
Messages keeps saved history readable and shows a waiting status until a
complete new update names the original Grok session. Grok may stay silent
until the next turn. A different session ID leaves resume unconfirmed.
The reader rechecks on new messages without polling an idle Grok session.

To verify a local Grok version, run the following from `scenarios/web-console/api`
with the absolute path to its native executable. The test uses temporary homes
and a simulated model on loopback. It checks that the follow-up request contains
both sides of the original exchange and that the already running transcript
reader receives the second turn.

```sh
WC_TEST_GROK_BINARY=/absolute/path/to/grok go test . -run '^TestNativeGrokRecoveryRoundTrip$' -count=1 -timeout=75s
```

At startup, Web Console attaches up to four existing tmux terminals at once.
Each becomes available as soon as it registers. Failed attachments retry in
rounds after shared delays of 0.5, 1 and 2 seconds. The 3.5 seconds total
covers retry delays only. Time spent waiting for tmux commands and loading
metadata adds to that time. The watchdog retries detached live rows after
startup. On Linux with systemd, each new tmux server gets a fresh scope name so a failed unit cannot force a later server into the API service. The socket name stays stable.


### Recover from Session archive

Open **Session archive** and choose **Interrupted**. Use **Sessions** to filter locally by name, agent, group, directory, archive note or session ID. Words can match different fields. For example, `codex invoices` finds a Codex pane in an invoices directory. To search saved message bodies across the archive, switch to **Text**.

Select a session to review the transcript, see why recovery may be unavailable, and choose **Resume** or **Dismiss**. Dismissing keeps the saved history. A request to resume can still require sign-in or attention in the replacement terminal.

**Resume all** counts only eligible sessions matching the current filters. **Dismiss all** includes every matching interrupted session. Both ask for confirmation and include matches beyond the current screen. Requests run one at a time. **Stop after this session** lets the in-flight request finish and skips the remaining requests. A failed row keeps its error so you can retry it individually. Closing the drawer keeps confirmed resumes running in the current workspace. Closing the browser or reloading ends the queue. The summary distinguishes original terminals, new panes, unconfirmed requests and skipped requests. A new pane alone does not verify that the agent accepted the conversation.

The following sections cover the CLI and provider behavior. The appendix covers manual recovery when the API is unavailable.

### Managed Codex app-server panes

On shutdown, Web Console closes managed app-server transports and preserves
their session metadata. At startup it reloads eligible live sessions using the
exact stored native thread ID. The last observed turn activity is persisted
separately from lifecycle status. A legacy row with no activity evidence is
unknown. The session list carries the last verified turn and the parent
thread of a fork across restarts.

Web Console allows 45 seconds for each managed Codex startup handshake,
or less if the caller has an earlier deadline. A timeout retires the
unregistered child process so other sessions can recover. A successful
handshake transfers the process to the pane before the request ends.

To check the installed provider from the scenario's `api/` directory, set
`WC_TEST_CODEX_EXECUTABLE` to the absolute path of the binary and run
`go test . -run '^TestNativeCodexRecoveryRoundTrip$' -count=1`. The test uses
temporary default and explicitly configured homes. Both reopen a synthetic
21-day-old thread twice, close and reopen the SQLite database between boots,
and verify the last completed turn with `thread/read`. The explicit home
also starts a turn after each recovery against a loopback Responses fixture.
The second request must contain the first reply. The test checks that the
conversation store retains both exchanges and each new message reaches the
HTTP event stream with the same ID and sequence. The managed Codex check
leaves remote inference, browser rendering and terminal recovery untested.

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

## Verify message delivery after recovery

Run the following from the Web Console API directory on Linux with the
four installed executable paths exported as `WC_TEST_CLAUDE_BINARY`,
`WC_TEST_CODEX_EXECUTABLE`, `WC_TEST_GROK_BINARY` and `WC_TEST_OPENCODE_BINARY`.
Use absolute paths. A skipped provider has no verified result.

```bash
go test . -run '^Test(RecoveryStreamMatchesStoredTurn|NativeOpenCodeInteractiveRecovery|Native(Claude|Codex|Grok|OpenCode)RecoveryRoundTrip)$' -v -count=1 -timeout=4m
```

The native tests use temporary homes and loopback model fixtures.
For each resumed turn the test opens Web Console's HTTP event stream
before sending the prompt. It compares both messages with the stored
turn and the Messages history projection, disconnects, then reconnects
with the prompt's event ID. The reply must replay with its original ID.
A capture-status notification can arrive before the first message.

`TestRecoveryStreamMatchesStoredTurn` also runs without native binaries.
It exercises the stream and history comparison with a synthetic turn.
These checks use the HTTP handler directly and exclude the deployed
proxy, authentication middleware and browser rendering.

To include browser delivery and reload, switch to the UI directory.
Run `python3 tests/e2e/stream-recovery.py --check-native` to inspect
installed agents. The four variables are optional overrides here. Run
`python3 tests/e2e/stream-recovery.py --native`. See the
[browser probe guide](../../ui/tests/e2e/README.md#native-conversation-recovery-in-chromium)
for prerequisites and coverage.

## Quick Triage

```bash
vrooli scenario status web-console
web-console session list                # live sessions
web-console session list-recoverable    # rows whose tmux session died
```

If `list-recoverable` is empty after a crash, either nothing was running on the persistent backend (check with `web-console session list` against a known-good run) or the API's startup `Recover()` log line says `awaiting_recovery=0`. The startup log lives at `~/.vrooli/logs/scenarios/web-console/vrooli.develop.web-console.start-api.log` and looks like:

```
recovery: recovered=2 adopted=0 awaiting_recovery=1 orphaned_tmux=0
```

`awaiting_recovery=N` counts interruptions left from this startup. Use `list-recoverable` for the full inventory including older interruptions. If this prints `awaiting_recovery=0` after a crash you remember had agents in it, jump to the appendix.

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
# Pasted: codex resume 019dfdf4-a8d6-7e10-aee2-6b6bd6d495a6
# CODEX_HOME copied: true
```

What `recover` does, in order:

1. Checks the source state and resolves the provider session ID. Codex requires a native thread ID or a legacy agent session ID.
2. Creates a persistent pane with the original shell, dimensions and policy. When the source has a private Codex home, the replacement shell receives the new private path in `CODEX_HOME`.
3. Drains existing transcript readers for the old pane. This also covers Claude, where the replacement uses the same transcript path. Copies conversation events, thread metadata and playback cursors before exposing copied rollout files to the message reader. A copy failure leaves the source available for retry.
4. For private homes, copies durable Codex state, including goal data and rollouts. Each copied rollout inherits its source checkpoint when available. The reader follows the recorded root rollout even when its creation date is older than the two-day discovery window. Without a checkpoint, the reader backfills from the start of the file.
5. Pastes the appropriate resume command into the new pane:
   - `codex resume <thread_id>` uses the native thread ID or legacy agent session ID. Missing identity leaves the source intact for reconciliation.
   - `claude --resume <agent_session_id>`
6. Marks the orphan row `dismissed` with `recovered_into=<new_session_id>`.

Terminal recovery carries recognized leading model, profile, effort, sandbox and approval options from supported Codex launch commands. It only adds `--yolo` or Claude’s `--dangerously-skip-permissions` when explicitly recorded in a recognized launch. Check custom wrappers and unrecognized options before continuing work.

The receipt confirms terminal input delivery. For a private Codex home, recovery first verifies the recorded rollout and its root before creating a pane. When the private home is absent, recovery can also resolve the original thread in `~/.codex/sessions`. It binds the replacement directly to the shared home, retaining the goal store. It refuses a second Web Console recovery targeting the same active rollout. Only a per-pane verification file goes into Web Console’s `codex-bindings` directory. Archive pruning never owns the shared Codex file.

Messages separately checks the first 256 KiB appended after recovery preparation. A matching `thread_settings_applied` event or a fresh turn start on the verified rollout clears the waiting indicator. After 45 seconds without evidence, Messages asks you to inspect the terminal. Refresh after resolving any sign-in or startup prompt. External launchers without a locally resolved rollout and other CLIs lack this confirmation check. A replacement terminal has transcript-only control. The original launch descriptor stays on the source row. Only a managed provider handshake can establish a new native owner.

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
echo "codex resume $codex_session"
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
ws.send(json.dumps({"type": "stdin", "data": "codex resume <id>\n"}))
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
