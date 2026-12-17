# Conversation Tracking

Web-console parses `claude`, `codex`, `opencode`, and `grok` sessions into a structured message feed that lives alongside the raw terminal, so you can search, re-play, TTS, and cursor-track conversations without losing any of the terminal fidelity. This guide covers how the feature decides which session a given agent invocation belongs to, and where that attribution breaks down.

## What gets tracked

Five independent paths feed the conversation store. All of them converge on the same `AppendUser` / `AppendAssistant` seam and carry a stable `source` string (`claude_hook`, `codex_tailer`, `codex_app_server`, `grok_tailer`, `opencode_api`) so the UI can label each message by runtime.

- **Codex rollouts** (`source=codex_tailer`) — the attributed launcher materializes a private `CODEX_HOME` only when Codex starts. When `codex` runs inside that session it writes rollout JSONL files under `$CODEX_HOME/sessions/YYYY/MM/DD/`. `CodexTailer` (`api/codex_tailer.go`) polls every 2s across all live sessions, tails any new rollout, and routes `output_text` items to the owning session's conversation store.
- **Managed Codex app-server** (`source=codex_app_server`) — an explicitly selected managed session is owned by Web Console over one stdio JSON-RPC process. Completed native items are captured with provider/thread/turn/message/boundary provenance; partial deltas are not persisted. Native control is available only after the handshake and thread postcondition are verified. The managed path does not use rollout-file tailing or attach a second PTY writer.
- **Claude Stop hooks** (`source=claude_hook`) — Claude Code fires a Stop hook after each assistant response. Registration points at the portable `web-console hooks dispatch` CLI command, which reads the JSON payload from stdin and posts it with the session token; no shell, jq, or curl script is required. A two-second Claude transcript tailer is the defense-in-depth path: it tails the active Claude profile’s `projects/<cwd-key>/<agent-session-id>.jsonl` transcript and emits user/assistant text through the same append seam. Source-independent role/text deduplication prevents duplicate events when both paths arrive.
- **Grok transcripts** (`source=grok_tailer`) — the attributed launcher materializes a private `GROK_HOME` only when Grok starts. When `grok` runs inside that session it writes an ACP update stream to `$GROK_HOME/sessions/<url-encoded-cwd>/<session-id>/updates.jsonl`. `GrokTailer` (`api/grok_tailer.go`) polls every 2s, tails each transcript, accumulates `user_message_chunk` / `agent_message_chunk` text per turn, and emits one user + one assistant event at each `turn_completed` boundary. Thought chunks and tool-call lifecycle are parsed but **not** appended to the conversation (natural-language only).
- **OpenCode API** (`source=opencode_api`) — Web Console runs a loopback `opencode serve` instance for each detected major version. `OpenCodeWatcher` (`api/opencode_watcher.go`) subscribes to its event stream and, on any session-touching event, reconciles the affected session through the full-history message endpoint. The client is version-aware: OpenCode 1 uses `/global/event` + `/session/{id}/message`; OpenCode 2 uses authenticated `/api/event` + `/api/session/{id}/message`. Both project onto the same message model, so attribution and normalization do not branch by version. A server scopes session listing to its working directory, so the watcher lists sessions for every live opencode pane's cwd; that is what lets it observe sessions started by any `opencode` process. Attribution then binds a session to a pane by the launcher's recorded session id, falling back to directory + creation time (see below).

Attribution is always path-, env-, or directory-bound — never inferred from PTY output text.

Claude identity discovery rejects files modified before every candidate process
started before opening their headers. The same per-process timestamp and mutual
uniqueness checks still decide attribution; historical files cannot become a
match merely because they were read less often.

OpenCode connection and heartbeat frames report transport liveness and do not
reload conversation histories. Content events still trigger reconciliation,
and startup, reconnect and the 15-second safety pass catch missed updates. The
capture-only helper disables project filesystem watching with OpenCode's
[documented environment flag](https://opencode.ai/docs/cli/#experimental),
`OPENCODE_EXPERIMENTAL_DISABLE_FILEWATCHER=true`. This setting belongs only to
that observer process; interactive OpenCode terminals use their own environment.

## Works from

- **Shortcut launch** — clicking `claude` / `codex` / `opencode` / `grok` in the Terminal Launcher.
- **Plain shell, then typing the agent later.** The attribution identity (`WC_WEB_CONSOLE_SESSION_ID`) and state root are injected on every PTY spawn. The shared `vrooli-agent-launcher` shim creates the private Codex/Grok home when the agent starts, so launching the CLI mid-session is equivalent to launching via shortcut without creating unused agent state for shell-only panes. Useful when you want to pass flags like `claude --continue`, `codex --model gpt-5`, `grok --model ...`, or `cd` into a project first. OpenCode has no per-pane storage isolation; instead the launcher preselects an OpenCode 2 session id and records it for the pane (see attribution below).
- **Tmux panes inside a web-console-managed session.** `tmux new-session -e KEY=VAL` propagates the attribution vars into the tmux session env, so panes see the correct values even when the tmux server itself was created by a previous session. See `buildTmuxNewSessionArgs` in `api/pty_tmux.go`.

## Does not work from

These cases are correctly *ignored* — they won't produce events and won't bleed into another session's feed. If you're relying on tracking, avoid them or launch the CLI from a real web-console pane.

- **External terminals** (system terminal, SSH to this host, another shell opened outside web-console). No `WC_WEB_CONSOLE_SESSION_ID`; the claude hook payload arrives with no session id and lands as `conversation_target_missing` in the server log. Codex rollouts land in the default `~/.codex/` tree and are never tailed.
- **Pre-existing tmux servers not managed by web-console.** If you `tmux attach` from a web-console pane into a server that was started before the pane opened, panes in that server inherit the *original* server env, not the pane's. We intentionally don't mutate foreign tmux servers.
- **SSH-to-remote-host from inside a web-console pane.** SSH strips env by default.
- **`claude` invocations in a cwd without `.claude/settings.json` declaring the Stop hook.** No hook is registered, so nothing fires. Make sure the project uses the standard web-console hook installation (`wc::register_tts_hook` / `claude-code` resource reconcile). Per `docs/guides/TTS_TROUBLESHOOTING.md`, web-console deliberately does **not** install a global `~/.claude/settings.json` hook — that would disturb Claude's shared login state.

## How attribution stays scoped

- **Codex** — each session's `CODEX_HOME` is a unique path. Rollouts written by a codex process running in that session land in that path; the tailer iterates `server.sessions.List()` and only scans each session's own directory. Cross-session bleed is structurally impossible.
- **Claude** — the Stop hook carries `WC_WEB_CONSOLE_SESSION_ID` inherited from the shell's env. The server's `appendConversationEvent` rejects any payload whose session id doesn't match a live session (`conversation_target_missing`). Two open tabs with two distinct ids cannot mis-route to each other.
- **Grok** — like Codex, each session's `GROK_HOME` is a unique path (shared `~/.grok` auth/config is symlinked in so login keeps working; only the `sessions/` subtree is isolated). The tailer globs `<session GROK_HOME>/sessions/*/*/updates.jsonl` and attributes by construction. Cross-session bleed is structurally impossible.
- **OpenCode** — there is no per-pane storage isolation: `opencode` keeps every session in one shared database, so directory and time cannot tell two panes in the same project apart. Attribution is therefore by identity:
  - **Launch binding (OpenCode 2).** `vrooli-agent-launcher` adds `--session <id>` with a freshly minted id in OpenCode's own format to every interactive launch inside a Web Console pane, and writes `$WC_SESSION_STATE_ROOT/opencode/<pane id>/binding.json` (`packages/opencode-version/pane_binding.go`). OpenCode creates the session under that id on the first prompt; the watcher binds the pane to it as soon as it appears, whatever the directory. An operator-named `--session <id>` is recorded the same way. Starting OpenCode again in the same pane rewrites the binding and the pane follows the newer session; the earlier one stays captured. A pane with a binding never takes part in the fallback, so it can neither be misrouted nor make another pane ambiguous.
  - **Directory fallback (OpenCode 1, `--continue`, panes launched before bindings).** The watcher binds a session only when it is **mutually unique** — the session's `directory` matches a single live, unbound opencode pane's cwd (and was created or updated after that pane), and that pane matches a single session. Only root sessions count: a subagent child (`parentID` set) belongs to its parent's conversation and kept making fresh panes ambiguous (2026-11-24: one skipped pane then made every later pane in the repository root ambiguous, and Messages stayed empty for every OpenCode pane). The pane's resolved launch directory is persisted when the pane is created; an empty requested directory must not overwrite that resolved value. Concurrent same-directory candidates are skipped, never guessed.
  - Once bound, the pane's `agent_session_id` is recorded so the binding survives restart. A binding written after the fact (`"source": "backfill"`, with its evidence) is consumed exactly like a launch binding.

## Debugging attribution silently failing

If conversation events are missing:

1. `make logs` — look for `conversation-event: ... code=conversation_target_missing`. If you see that, the hook fired but the payload lacked a valid session id.
2. Enable the opt-in shell-side warning by exporting `WC_HOOK_WARN_UNATTRIBUTED=1` in the shell that runs claude. The hook scripts will then write to stderr when `WC_WEB_CONSOLE_SESSION_ID` is unset (normally silent to avoid noise for project-wide hook installations).
3. Check that the project's `.claude/settings.json` contains the Stop hook. Reconcile via `wc::register_tts_hook` if not.
4. For codex, check that a rollout file exists under `<session CODEX_HOME>/sessions/YYYY/MM/DD/`. The CodexTailer won't create one; codex itself has to.
5. For grok, check that `<session GROK_HOME>/sessions/<encoded-cwd>/<id>/updates.jsonl` exists and that `make logs` shows `grok-tailer:` lines. Note that a turn only appends once `turn_completed` is written, so an in-progress turn shows nothing yet.
6. For opencode, check `make logs` for `opencode-watcher: managed server at http://127.0.0.1:<port> (API v1|v2)` (capture is disabled if the `opencode` binary is missing) and `opencode-watcher: attributed session ... -> pane ...`. Each binding logs its route: `(launch binding)` or `(directory match)`. If a session is never attributed, check `$WC_SESSION_STATE_ROOT/opencode/<pane id>/binding.json`: a missing file means the pane was launched without the launcher (or with `--continue` / OpenCode 1) and depends on the directory fallback; a present file whose `native_session_id` is absent from OpenCode means no prompt has been sent yet. For the fallback, check that the pane row has a non-empty `cwd`, then the ambiguity guard: another unbound opencode pane shares the same cwd.

For a recovered Claude pane, the Messages view shows a subtle warning only when it has emitted terminal output after recovery, two minutes have elapsed, and no new conversation event was recorded. This is a degraded-observability signal, not a claim that the agent stopped; check the transcript path and hook configuration before retrying anything.

## Recovering OpenCode after a desktop upgrade

For a direct local launch, recovery looks up the saved native session ID in
the OpenCode database. It checks the project directory when recorded and
requires a root conversation with messages. The saved major version selects
the schema. For older rows without a version, exactly one schema must match.
If both match, keep the transcript read-only until the original version can
be established.

If the default CLI is missing or uses a different major, Web Console checks
the newest managed installation of the required major and verifies its
reported version. The replacement pane receives the executable path through
`WC_OPENCODE_BINARY`. Other panes keep their defaults. If no matching copy
is available, install or select the required major and retry recovery.

Capture discovery runs after local OpenCode management actions and direct
desktop launches, and every five minutes for external changes. Healthy
readers stay connected across upgrades. A restarted reader verifies its
major before serving requests. During reconnection, retry rewind or abort
once the owning reader is available.

## Health and explicit integrity audits

An explicit archive timestamp excludes a session from routine capture discovery,
even when an older metadata row still has status `live`. OpenCode reserves stored native IDs during discovery
without loading archived, dismissed or interrupted conversations. Each scan
routes a known ID to its sole live pane. Two live owners suspend delivery until
the ambiguity clears. A recovered pane replays native history once because the
source checkpoint can advance after the transcript copy. Native message and
part IDs suppress duplicates. Explicit unarchive resumes normal reconciliation. Claude excludes archived rows from transcript discovery
and unresolved-identity process scans. Its successful complete discovery snapshot
also stops readers no longer included, so archive takes effect at the next scan.
A discovery error retains the existing readers. Stopping a reader retains its
checkpoint; unarchive resumes from that checkpoint without replaying accepted
content. Other sources retain their existing reader-lifetime policy.
These filters do not remove transcripts, conversation events, cursors, or native
sessions.

`/health` and `/api/v1/health` check the database and current continuity catalog
links without scanning retained conversation content. An uncataloged projection
or a catalog query failure still degrades functional health immediately. These
probes do not produce a conservation hash or an integrity generation.

The explicit conversation integrity operation continues to inventory identities
and hash event content. Its generation and content hash remain the stronger
evidence used by operator audits and reconciliation. Health observations are
never substituted for those receipts, and neither path deletes conversations.

## Session activity

Between messages, every session carries one activity — `working`, `idle`,
`waiting` (the agent asked you something), or `unknown` — so the Messages view
never guesses from message timing. The server owns it
([CODE: api/session/activity.go]) and it reaches the UI two ways: the
`session_activity` kind on `GET /api/v1/events/stream`, and `Session.activity`
on the sessions list.

| Evidence | Source label | Used for |
|---|---|---|
| Claude `Notification` hook (`permission_prompt`, `elicitation_dialog`) and `Stop` hook | Claude hook | waiting / idle, the moment Claude raises it |
| OpenCode events (`permission.asked`, `question.asked`, `session.status`) | OpenCode | waiting with the prompt, working / idle |
| The decoded terminal screen, read by the harness's detector | terminal scrape | prompt boxes, the in-progress marker, the input glyph |
| Terminal output timing alone | output clock | working while output streams; never idle on its own |

The harness is the session's agent type, or — for panes launched by other
scenarios that record none — the agent named by the launch command. A reading
below 0.6 confidence is reported as `unknown` and shows nothing.

Messages shows the activity as one slot under the last row
([CODE: ui/src/components/messages/SessionStateSlot.tsx]): a "Working · 1 m 12 s"
strip while the agent works, or a card when it waits on you — "Claude is asking
you something" with how it was detected and an "Open terminal" button, or the
prompt text and its options when the prompt could be read. Idle and unknown show
nothing. The Notification hook is registered with the Stop and UserPromptSubmit
hooks (`web-console hooks register`); `hooks status` reports it missing as stale.

## Echo rows

A send from the Messages composer types the draft into the terminal and never presses Enter. Until the transcript records that text as a user message, Messages shows a dimmed echo row for it: sending, then "typed into the terminal, not submitted" with a Press Enter action when the text sits on the terminal screen unsubmitted, or "sent, not seen on screen" when a minute passes with no sign of it. The echo disappears when the matching user event arrives. An answer given from a prompt card shows the chosen option the same way. Details: [Messages view](../internal/MESSAGES-VIEW-PROJECTION-UX.md#echo-rows-and-history).

## Security & privacy

- Conversation events carry user/assistant natural-language text only. Grok thought chunks and tool-call arguments, and OpenCode tool parts, are deliberately **not** appended.
- The managed `opencode serve` binds to `127.0.0.1` only and is stopped on web-console cleanup. No provider auth material (`~/.grok/auth.json`, OpenCode credentials) is read or stored by web-console.

## See also

- `docs/guides/TTS_TROUBLESHOOTING.md` — full TTS pipeline troubleshooting
- `docs/internal/SEAMS.md` — hook delivery chain and dual-trigger architecture
- `api/mid_session_conversation_test.go` — regression tests that lock in the attribution invariants described here
- `api/opencode_watcher_binding_test.go` — OpenCode launch-binding and subagent-exclusion regressions (the 2026-11-24 shared-directory failure)


### Recovery on machines without tmux

Standard terminals end when Web Console exits. If an agent was running,
Web Console keeps the session record and offers the conversation under
Interrupted. After an unclean shutdown, startup reconciles local standard
agent terminals before accepting new sessions. Persistent terminals,
remote sessions and managed agent runtimes have separate lifecycle owners.

Recovery opens a fresh terminal using the recorded working directory and
agent conversation ID. Standard sessions remain standard. A previously
persistent session uses a standard terminal if tmux is unavailable. On
Windows the native terminal uses ConPTY, and the replacement process ends
when Web Console closes. The provider still needs its original history.

From `scenarios/web-console/api`, run
`go test . -run 'TestRecoverAgentWithoutTmux|TestStandardAgent' -count=1`
to check repeated recovery, atomic startup bookkeeping and PowerShell
command submission. These tests inspect a simulated terminal. Native Windows
runtime testing is separate from cross-compilation.

### Read and playback positions after recovery

The replacement can emit output before history is copied. Web Console places
that output after the original messages. Acknowledging startup output can
advance a read or playback position only if the original history was already
fully read or played. Each position advances independently. The copied events
have new Web Console IDs, so the unread receipt must point into the new pane
even when the first unread reply falls outside the newest page.

Run `go test . -run CopySession -count=1` from `scenarios/web-console/api` to
check the SQLite and in-memory implementations.

### Verifying native OpenCode recovery

OpenCode 2 can create a new conversation for an unknown `--session` ID.
Archive and Interrupted check the local SQLite store in read-only batches.
Recovery checks again immediately before creating the replacement. The row must
be a root conversation with messages, match the saved working directory when
known, and belong to the recorded provider major when available. A saved search
snapshot alone cannot establish that the CLI can still resume the conversation.

Web Console checks managed installations and the executable on PATH at
startup. If they use different major versions, each gets its own capture
process. An event stream disconnect triggers a reconnect. If the capture
process exits, Web Console starts a fresh one with a new client and replays
history from the saved checkpoint. Failed starts retry with increasing delays
up to one minute. A failed version check leaves capture pending until the next
attempt. Pending permission requests belong to the previous process and are
cleared when it exits.

Desktop launches record the installed OpenCode version. OpenCode 1 takes
the model on the command line. OpenCode 2 starts a private server for the pane,
uses a preallocated conversation ID and receives the model through
`OPENCODE_CONFIG_CONTENT`, applied to both the top-level config and the
effective default agent so an agent-specific model cannot override it. Provider configuration stays in the process
environment. If the active major has changed, select the original major
before reopening the conversation.

Sessions billed through Vrooli credits remain readable after interruption or
archival. The saved account ID cannot authorize a new charge. Start a new
session with a confirmed account and spending limit to use credits again.

From `scenarios/web-console/api`, run the following once per installed major.
Use an absolute path to a native executable. The test isolates home and project,
uses a loopback model fixture and checks the original question and answer in
the follow-up request. The test stops the capture process after the first
exchange and keeps its replacement offline until the follow-up finishes.
The restarted reader must catch up automatically. The test then marks the
replacement pane interrupted and recovers again. The third request must
include both prior exchanges. The watcher must deliver exactly six messages
in order with the same native session ID and no implicit read acknowledgement.
The scripted test uses a simulated terminal. On Unix the interactive test
also drives the installed terminal UI through a pseudoterminal.

```sh
WC_TEST_OPENCODE_BINARY=/absolute/path/to/opencode go test . -run '^TestNativeOpenCode(RecoveryRoundTrip|InteractiveRecovery)$' -count=1
```

### Verifying native Claude recovery

Claude stores transcripts under the active profile's `projects` directory.
Web Console uses an absolute `CLAUDE_CONFIG_DIR` when configured and otherwise
uses `~/.claude`. Dots, spaces, underscores and other punctuation turn into
dashes in the directory key. Very long keys include a hash. Check the original
working directory recorded in the transcript when similar folder names
produce the same key.

From `scenarios/web-console/api`, run the native test with an absolute path to
Claude Code. It uses a temporary profile, a loopback model and a simulated
terminal. It supplies the process launch window to the resolver, then checks
discovery, the resume command, the CLI session ID, the context sent to the
model and the messages captured by the replacement pane.

```sh
WC_TEST_CLAUDE_BINARY=/absolute/path/to/claude go test . -run '^TestNativeClaudeRecoveryRoundTrip$' -count=1
```

### Archive import and shutdown

The JSONL archive reader groups completed record boundaries into batches. It
flushes after 64 boundaries, at the first boundary after 1 MiB of projected
text, or at the end of a file. Each SQL batch commits before the reader
advances its byte checkpoint. A failed insert rolls back the batch. If a
checkpoint write fails after commit, native event identities let the next scan
replay those records without adding copies.

On shutdown the reader finishes the accepted prefix and leaves unread records
for the next boot. Live readers retain their per-boundary checkpoint policy.
Use `TestArchiveBatchAtomicFailureAndCheckpointReplay` to exercise both failure
windows and `TestStopArchiveDuringImportFinishesOnlyInFlightBatch` to exercise
shutdown during a write.
