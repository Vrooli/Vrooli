# API Reference

The generated [endpoint inventory](../../.vrooli/endpoints.json) is the machine-readable source for migrated endpoint paths, payload shapes, and declared errors. This page keeps the operational contracts and legacy REST routes that need explanation beyond that inventory. Routes are registered by API modules and the server in [CODE: api/main.go]. TTS and conversation-delivery behavior is documented in depth in [TTS API Reference](./tts-api.md).

**Base URL**: `http://localhost:<api-port>` (port from `WEB_CONSOLE_API_PORT`, see [Configuration](./configuration.md)).

**Error contract**: Catalog-backed REST endpoints return `code`/`message` plus diagnostic fields. Other legacy REST errors retain their existing body with categorized response headers; Connect errors carry metadata. See [Error Semantics](../internal/ERROR_SEMANTICS.md).

## Health

| Method | Path | Handler |
|---|---|---|
| GET | `/health` | [CODE: api/main.go] `healthHandler` |
| GET | `/api/v1/health` | [CODE: api/main.go] `healthHandler` |

## Sessions

[CODE: api/session_handlers.go], [CODE: api/session_recovery_handler.go]

| Method | Path | Handler |
|---|---|---|
| POST | `/vrooli.web_console.v1.sessions.SessionsService/Create` | `SessionsService.Create` |
| POST | `/vrooli.web_console.v1.sessions.SessionsService/List` | `SessionsService.List` |
| POST | `/vrooli.web_console.v1.sessions.SessionsService/Get` | `SessionsService.Get` |
| POST | `/vrooli.web_console.v1.sessions.SessionsService/Delete` | `SessionsService.Delete` |
| GET | `/api/v1/sessions/recoverable` | `handleListRecoverable` |
| DELETE | `/api/v1/sessions/recoverable/{id}` | `handleDismissRecoverable` |
| POST | `/api/v1/sessions/{id}/recover` | `handleRecoverSession` |
| GET | `/api/v1/sessions/{id}/policy` | `handleGetPolicy` |
| PUT | `/api/v1/sessions/{id}/policy` | `handleUpdatePolicy` |
| POST | `/api/v1/sessions/{id}/upload` | `handleUpload` |

Recovery contract and state machine: [Session Recovery guide](../guides/SESSION_RECOVERY.md).

### Archive and recovery RPCs

These Connect-RPC methods are defined by `SessionsService` and `ConversationService`:

| Service method | Behavior |
|---|---|
| `SessionsService.Archive` | Sets `archived_at`, stops the session process, and preserves the row, pane metadata, and conversation. |
| `SessionsService.Unarchive` | Clears `archived_at` during the close undo window. It does not create a replacement session. |
| `SessionsService.ListArchived` | Returns collapsed archive lineages, restore state, storage context, and the `awaiting_recovery` marker. |
| `SessionsService.Reopen` | Reuses the recovery workflow for a deliberate archive. `X-Idempotency-Key` makes ambiguous retries replay-safe. |
| `SessionsService.GetArchiveRetention` | Returns retention policy plus measured transcript and agent-history bytes. |
| `SessionsService.PruneArchive` | Reports a dry run by default. `apply=true` executes only the returned eligible actions. |
| `ConversationService.SearchArchived` | Uses the FTS5 index to return message hits across archived lineages. |
| `ConversationService.GetRange` | Returns a bounded conversation range for the read-only archive reader and export. |

`SessionsService.Archive` and `SessionsService.Delete` require a verified principal with canonical `web-console:write` capability before any retirement effect. A verified Agent Manager service carrying that capability remains supported; anonymous, unverified, read-only and wrong-resource identities refuse. `SessionsService.Delete` remains the explicit permanent-delete operation. UI callers expose it only through a destructive confirmation.

Native Codex archive retires the actual managed app-server owner while preserving session metadata, conversation and transcript artifacts. Retirement failures or caller cancellation retain the exact owner for retry; archived metadata or an old successful receipt alone does not prove runtime exit. A retiring owner rejects new prompt/goal delivery. An unknown runtime after restart remains an error rather than a successful archive.

### Continuity RPCs

The `ContinuityService` is the read-model and reconciliation surface for
retained conversation evidence:

| Method | Behavior |
|---|---|
| `Integrity` | Returns source counts, orphan classes, an opaque generation, and a privacy-safe event-content hash. |
| `Search` | Searches local evidence across lifecycle states, including records missing session metadata. |
| `ListCatalog` | Lists canonical records and stable source aliases for local recovery and downstream import. |
| `Reconcile` | Plans by default; guarded apply requires a generation, manifest hash, operation ID, and explicit operator confirmation. |
| `GetReceipt` | Reads the durable status and next outcome of a lifecycle or reconciliation operation. |
| `Rollback` | Restores the catalog projection preimage for a manifest without modifying raw evidence. |
| `Publish` | Drains a bounded durable queue to Agent Manager; failures remain queued for retry and local recovery is independent of the remote service. |

### Agent Manager REST exceptions

Web Console uses Agent Manager's generated Connect service whenever the owner
has a matching RPC. Three calls remain REST-only because the Agent Manager
service proto has no corresponding procedures:

| Route | Owner and payload | Reason and evidence |
|---|---|---|
| `POST /api/v1/runs/import-transcript` | Agent Manager parses the native transcript at its local path and owns the resulting imported run. Web Console sends the path, runner type, label, and stable `web-console` source identity. | Path-based transcript import has no RPC. `AgentManagerPublisher.Publish` and `TestAgentManagerPublisherSendsStableProvenance` cover the payload and route. |
| `POST /api/v1/runs/external/tombstone` | Agent Manager removes or converges the imported run identified by `sourceHarness` and `sourceSessionId`; a missing record is already deleted. | Idempotent source tombstone has no RPC. `AgentManagerPublisher.Tombstone` and `TestAgentManagerPublisherTreatsMissingTombstoneAsConverged` cover the route and retry behavior. |
| `GET /api/v1/pricing/live-quota?agent=<id>` | Agent Manager returns a bounded local live-quota reading. Web Console accepts only `match=likely`, fresh, valid windows and never presents the service reading as a verified remote-target account. | The owner has no matching Connect procedure. `fetchLocalAgentUsage`, `TestAgentUsageResolvesDesktopFeaturePerCall`, and `TestLocalAgentUsageKeepsEvidenceAndNeverClaimsVerified` cover the exact feature-resolved route, target restriction, freshness, and response validation. |

The first two are locally owned import lifecycle operations, not substitutes
for typed run creation, lookup, or stop calls. The quota read is a separate
pricing projection and remains read-only.

**Create provenance, target, and launch fields.** `CreateRequest` (proto `web-console/v1/sessions`) carries provenance, target selection, working directory, and launch intent alongside the shell/backend fields:

- `origin` (`SessionOrigin`): who opened the session. The taxonomy is `SESSION_ORIGIN_UI` (human-opened browser tab), `SESSION_ORIGIN_PROGRAMMATIC` (agent/CLI caller), and `SESSION_ORIGIN_REMOTE`. `SESSION_ORIGIN_UNSPECIFIED` is **normalized to `SESSION_ORIGIN_PROGRAMMATIC`** on create — every first-party UI client sets `UI` explicitly, so an origin-less create can only have come from a programmatic caller. Persisted to `sessions.origin`.
- `owner`: free-form provenance tag (e.g. `agent-manager`). Persisted to `sessions.owner`.
- `display_label`: human-facing sidebar label. Persisted to `sessions.display_label`.
- `target_id`: target catalog ID. Empty or `local` creates on this Web Console host; a `bridge-node:<node-id>` ID routes creation through the server-owned Bridge adapter. Clients must discover IDs from `TargetCatalogService.List` rather than constructing Bridge URLs or sending credentials.
- `working_dir`: requested working directory on the selected target. The server validates and applies it at session creation; it is never used to select a target.
- `launch_command`: command staged in the new session. By default it is only staged; set `execute_launch_command=true` to have the server-side launch path paste it into the fresh session's stdin. Local sessions receive it immediately after create. Remote sessions receive it exactly once when the first terminal WebSocket attaches, because the Bridge PTY transport is established at attachment time. `execute_launch_command` is a create-time intent and is not persisted.
- `agent_launch.step_limit`: optional OpenCode step limit, a positive integer up to 2147483647. Omit it or use zero to keep the agent configuration. It applies to the agent selected at startup; the target needs the current Vrooli launcher and OpenCode configuration inspection support.
- `X-Idempotency-Key`: optional stable retry key for Create. Replaying the same request returns the original session, while reusing the key for different create inputs returns an explicit conflict instead of allocating a second session.

Remote sessions are intentionally honest about durability: they report `survives_restart=false` because the current Bridge session registry is process-local. Browser reconnects preserve the Bridge sequence while the Web Console process remains alive; restart recovery and durable remote leases require a future Bridge-owned session lease contract.

## Target catalog

`TargetCatalogService` is the single discovery and readiness surface for terminal locations. It returns a safe projection only: IDs, labels, platform, online/last-seen state, readiness facts, dispatchability, failure rung, recovery action, and restart durability. Owner tokens, re-authentication proofs, Bridge URLs, and device-auth material never appear in the response.

| Connect method | Behavior |
|---|---|
| `TargetCatalogService.List` | Returns the local Web Console host plus registered remote nodes and an explicit catalog state: `READY`, `CONFIGURED_EMPTY`, `UNCONFIGURED`, or `REGISTRY_ERROR`. |
| `TargetCatalogService.Get` | Returns one safe target projection by catalog ID. |
| `TargetCatalogService.Doctor` | Returns the target projection plus a concise summary for operational surfaces. |

Unavailable nodes remain visible so an operator can distinguish offline, protocol-update, unconfigured, and registry failures. Creation is rejected with a typed Connect error until the target is dispatchable.

Rows that predate these columns are backfilled to `origin='ui'` by an additive `ALTER TABLE` migration; see [data-model](./data-model.md#sessions).

## Portal dictation

`GET /api/v1/portal-origins` returns the exact origins Web Console accepts as its direct, top-level Portal parent. The API discovers Portal’s loopback UI port. To authorize remote Portal deployments, set `WEB_CONSOLE_PORTAL_ORIGINS` to comma-separated HTTPS origins on the Web Console API. Each origin must exclusively serve trusted Portal code. Any script on that origin can request message submission. Paths and wildcards cannot restrict this grant.

The `vrooli.composer.v1` channel focuses an empty Messages editor on the active supported pane. Each insertion remains visible in the draft until a separate send command. Losing editor focus, changing pane or editing the draft requires a fresh session. A successful send result confirms the input stream acknowledged Enter. If confirmation fails, check the session and pending input before retrying because text may already have reached the stream.

## Terminal I/O (WebSocket)

| Method | Path | Handler |
|---|---|---|
| GET (Upgrade) | `/api/v1/sessions/{id}/ws` | [CODE: api/terminal_ws.go] `handleTerminalWS` |

Message protocol: see [Architecture — Terminal I/O](../concepts/ARCHITECTURE.md#terminal-io) and [Error Semantics — WebSocket](../internal/ERROR_SEMANTICS.md#websocket-error-protocol).

## Prompt answering (Connect)

[CODE: api/handlers/terminal/answer.go], [CODE: api/handlers/terminal/connect_handler.go]

| Method | Path | Handler |
|---|---|---|
| POST | `/vrooli.web_console.v1.terminal.TerminalService/AnswerPrompt` | `AnswerPrompt` |

Answers the prompt a session's agent is showing (level 3). The request names the session, the option (`option_key`, a `PromptOption.key`), and `prompt_hash` (the `PendingPrompt.hash` the caller saw); `cancel: true` dismisses the prompt instead. The response says how the answer was delivered (`keystrokes` or `harness_api`) and which option it chose.

Nothing is sent unless the session is waiting on that same prompt, the prompt is answerable, and the option is on it:

| Refusal | Code |
|---|---|
| Missing `session_id` or `prompt_hash`, an option not on the prompt, or a cancel the prompt does not offer | `INVALID_ARGUMENT` |
| The session is not waiting, the prompt changed since it was shown, or answering is off for its harness or version | `FAILED_PRECONDITION` |

Answering is off unless the host turns it on: `WEB_CONSOLE_PROMPT_ANSWERING` (a comma-separated list of harnesses, e.g. `claude,opencode`), or the same list in a `prompt-answering` file in the scenario's data directory (the variable wins). There is no CLI command for it: the Messages view shows the prompt being answered and sends its hash, and scripts use `terminal send-text` and `send-keys`. See [Messages view: answering](../internal/MESSAGES-VIEW-PROJECTION-UX.md#answering-level-3).

## Conversation & Files

[CODE: api/conversation_handlers.go], [CODE: api/conversation_summarize_handler.go], [CODE: api/file_reference_handlers.go]

| Method | Path | Handler |
|---|---|---|
| GET | `/api/v1/sessions/{id}/conversation` | `handleGetConversationSession` |
| PUT | `/api/v1/sessions/{id}/conversation/cursor` | `handleUpdateConversationCursor` |
| POST | `/api/v1/sessions/{id}/conversation/{eventId}/summarize` | `handleSummarizeEvent` |

User-facing contract for the messages feed: [Conversation Tracking guide](../guides/CONVERSATION_TRACKING.md).

Search is one Connect call over the full history: `/vrooli.web_console.v1.conversation.ConversationService/Search`, and `SearchArchived` across archived sessions, both backed by the FTS5 mirror `conversation_events_fts` ([CODE: api/conversation_search.go]). The `mode` is `text` (word prefixes), `regex` (Go RE2; candidates are narrowed by the pattern literal words, otherwise the newest 20,000 rows are scanned and the result is marked truncated), or `fuzzy`; the flags `case_sensitive`, `whole_word`, and `role_filter` narrow it. Each match carries its excerpt, highlight `ranges` (UTF-16 offsets into the excerpt), role, and time; an invalid pattern returns its reason in `error` instead of failing the call. Design record: [Messages view](../internal/MESSAGES-VIEW-PROJECTION-UX.md).

## Links in conversations

`GET /api/v1/link-destinations` returns a private, uncached snapshot of the Web Console UI and API ports and enabled Tunnel Manager routes. Core routes and currently leased routes supply confirmed HTTPS origins. The browser matches these against links locally. The endpoint accepts no link text or file paths.

Messages, goal details, context updates and terminal link menus recognize Web Console's `?file=` and file side pane links on the current origin, discovered local ports, confirmed tunnel origin and Web Console's `/_local/{port}/` proxy. The current session opens the path in its file viewer. Opaque preview blob and runtime root links must still belong to that session and refer to a fresh preview. For a durable link, use `?file=` with a URL-encoded path.

For another scenario with a confirmed tunnel route, a remote browser can choose the tunnel or the HTTP proxy. A local browser following a confirmed tunnel URL can choose its local counterpart. Unmapped HTTP loopback links retain the Web Console proxy. Unrelated external sites retain their original destinations.

## File Preview

[CODE: api/handlers/file_preview], [CODE: api/file_preview_handlers.go]

| Method | Path | Handler |
|---|---|---|
| POST | `FilePreviewService/Resolve` (Connect-RPC) | `file_preview.connectHandler.Resolve` |
| POST | `FilePreviewService/GetTextContent` (Connect-RPC) | `file_preview.connectHandler.GetTextContent` |
| POST | `FilePreviewService/WriteTextContent` (Connect-RPC) | `file_preview.connectHandler.WriteTextContent` |
| GET/HEAD | `/api/v1/sessions/{id}/file-previews/{previewId}/blob` | `Server.handleFilePreviewBlob` (REST exception, `ops_probe`) |
| GET/HEAD | `/api/v1/sessions/{id}/file-previews/{previewId}/runtime/{resource}` | `Server.handleFilePreviewRuntime` (HTML and directory-confined presentation resources) |

The blob route serves bytes for an opaque, session-bound `preview_id` with HTTP Range support; it is consumed directly by native `<img>/<video>/<audio>/<iframe>`. See `docs/concepts/ARCHITECTURE.md#file-preview` and `docs/internal/SEAMS.md`.

The HTML runtime uses the same streaming/range transport for allowed audio and video, including multi-gigabyte files. Its 16 MiB resource limit applies to non-media presentation assets. Neither route buffers the entire media file before playback.

## Workspace

[CODE: api/workspace_handlers.go]

| Method | Path | Handler |
|---|---|---|
| GET | `/api/v1/workspace/layout` | `handleGetLayout` |
| PUT | `/api/v1/workspace/layout` | `handleSaveLayout` |
| PUT | `/api/v1/workspace/panes/{session_id}` | `handleUpdatePane` |
| DELETE | `/api/v1/workspace/panes/{session_id}` | `handleDeletePane` |
| POST | `/api/v1/workspace/groups` | `handleCreateGroup` |
| PUT | `/api/v1/workspace/groups/{id}` | `handleUpdateGroup` |
| DELETE | `/api/v1/workspace/groups/{id}` | `handleDeleteGroup` |
| GET | `/api/v1/workspace/sessions/{id}/target` | Read the last confirmed Browser & devices share for the conversation |
| GET | `/api/v1/browser/targets/{id}/activity` | Stream the selected managed browser's current agent actions while authorized to view its frames. |
| GET | `/api/v1/device/targets/{id}/activity` | Stream the selected device's current agent actions while its screen is available for observation. |
| POST | `/api/v1/browser/pane/sessions` | Resolve agent browsers for a human-owned live conversation. Returns short-lived opaque handles. A true `controller` flag means the same conversation owner may resume an active handoff. A 403 indicates refused access, a 503 indicates a failed service dependency, and an empty 200 indicates no current session. |
| GET | `/api/v1/browser/stream` | Same-origin WebSocket. Send `attach` with `pane_handle` and role `observe` or `control`. Only an explicit handback sends `release_control: true` when attaching as an observer. |
| POST | `/api/v1/browser/pane/return` | After the observer stream confirms release, send the current `pane_handle` to confirm return to the same agent run. |
| POST | `/api/v1/browser/pane/pair` | Prepare a short-lived Chrome connection for the active conversation. Tab sharing still requires approval in Chrome. |
| POST | `/api/v1/browser/hosts/agent` | A signed agent sends `{}` for its live conversation. Reuse a confirmed share or open a dedicated Chrome tab with prior opt-in. A 409 with `approval_pending: true` requests one tab in the conversation. Retry after the person confirms in Chrome. |
| POST | `/api/v1/browser/hosts/request` | Delivers an owner-requested tab action to the selected online Chrome host, including `close-tab` with the exact listed `tab_id`. When no agent run is active, returns `pending: true` so the extension can open or share the tab before an agent connects. |
| GET | `/api/v1/browser/hosts/pending?session_id=…` | Owner-only check for whether the selected host has prepared a pending tab. Returns `pending` and `expires_at`; no matching tab content or pairing material is exposed. |
| POST | `/api/v1/browser/hosts/access` | The verified conversation owner sends `web_console_session_id` and `action`. Use `check` for the current state, `approve` or `decline` for a new request, and `resume` or `forget` for an expired share. Decisions require the current `request_id`. Only `approve` accepts an optional online registered `host_id`. A local approval prepares one pairing. A remote approval delivers it only to that host. |
| POST | `/api/v1/browser/hosts/return` | Internal loopback route restricted to the installed Device Control extension. Chrome can wake viewer discovery once after a connection, announce an expired share, check for a fresh decision, report a blocked page, collect one pairing or forget the route. Web Console verifies availability through Agent Manager. No page content or browser tab number crosses this route. |
| POST | `/api/v1/browser/hosts/offer` | Prepare a five-minute registration offer for local Chrome without a running agent. Requires the local owner and same origin. No tab access. |
| GET | `/api/v1/browser/chrome-extension` | Local-workspace descriptor for the Device Control extension: validated ID, version, channel, protocol versions, capabilities, optional local folder and configured Chrome Web Store URL. Used by the install/update surface; extra fields are additive. |

The two activity routes return `application/x-ndjson` for one active agent turn. Blank lines are heartbeats. Each event contains a kind and, when available, contact coordinates and viewport dimensions. No input values, key names, selectors, URLs or action history are included. A conversation's observing WebSocket receives the same event in the server-only `agent_activity` message for its opaque pane handle. Close the viewer on loss of access. An unavailable activity stream leaves frame viewing and human controls independent.

An ordinary signed agent can start an isolated browser without a custom profile. **View browser** opens the active session from the conversation toolbar, including after the notice disappears. Opening it requests observation. **Take control** pauses the agent. Reopening with the same owner while that handoff is active resumes control until the original expiry. **Release control** returns the browser to the agent. A transport reconnect never extends the handoff.

An access check returns 204 when idle, `waiting_for_tab: true` after initial approval, or `retained_tab` with `available`, `waiting` or `private` after a selected share expires. Initial selection requires confirmation in Chrome. **Share tab again** is an explicit decision for the same owner, conversation, running agent, tab and site. The extension has up to 45 seconds to collect that one decision. It verifies the current document before connecting. The reminder expires after at most 24 hours, on Chrome restart or when Web Console restarts. Closing the tab, forgetting it or stopping the original share retires that path.

On a lifecycle-managed Linux installation in `personal_local` mode, Browser & devices accepts same-origin requests through the loopback UI proxy by default. New conversations use the same local owner when created through that proxy. Anyone who can use the local UI can operate that owner's browser and device targets. Use a trusted single-user machine.

The desktop app authenticates with its runtime-owned session token. On the local workspace routes, an unscoped verified renderer receives the Web Console read and write defaults. Explicit limits still apply. Direct desktop control requires its own Device Control permission.

Set `requireSignIn` to `true` in `$XDG_CONFIG_HOME/vrooli/web-console/browser-access.json` (normally under `~/.config`) to require sign-in for the local Web Console workspace. The optional `owner` field binds the installation to an existing owner's subject. It defaults to `local-workspace`, which has no access to conversations owned by other identities. The local Device Control UI uses this owner for shared targets by default. A locked workspace or invalid file leaves Studio independently usable with a separate local owner. Restart both scenarios after changing the file. The UI resolves its local link from the running service's `/config` port.

For remote access, sign in through the Web Console Cloudflare Access application managed by Tunnel Manager. Web Console verifies the assertion against that application's team domain and audience. The tunnel login alone grants no target capabilities. A verified account takes precedence over local browser proof, even on loopback.

To use an existing local conversation remotely, the account's canonical subject must exactly match the conversation's stored owner. An operator who has independently verified that the account owns that conversation can use [the shared owner binding policy](../../../../docs/concepts/AUTHORIZATION.md). Review the effective binding for the verified Cloudflare subject (the assertion's `sub`, never a guessed email). The first applicable binding wins. Scope access to `web-console` via `resources`, with `web-console:read` for target inventory and `web-console:write` only for approved actions. These capabilities apply across Web Console. Preserve other scenarios' bindings. Restart Web Console after a policy change.

On a trusted single-user installation, the local browser configuration's `owner` can use that same personal canonical subject. Changing it neither migrates existing conversations nor transfers browser targets. Never bind a remote account to a shared fallback such as `ui-fail-open` or `local-workspace`. For a conversation created without verified ownership, start a new conversation through the local UI or a signed-in account and share the target again.

The target lookup requires workspace read access to an owned live
conversation. It returns `{"target":{"provider":"browser","id":"…"}}` or
`{"target":null}` when the conversation has no confirmed share. A native
Android target uses `provider: "device"`. The provider authorizes every use
of the returned selector. Each conversation has its own selection. Existing
run-scoped attachments use their own authorization and lookup.

Roles are named positions inside a group, served by the same `WorkspaceService`
so `GetLayout` stays the single call that returns the whole workspace. A role
with an empty `session_id` is *waiting*: it holds a command and no process.

| RPC | Summary |
|---|---|
| `ListRoles` | Roles ordered by group then `sort_order`; a non-empty `group_id` filters to one group |
| `CreateRole` | Add a named position to a group. Blank `group_id`, or a `session_id` another role holds, returns `invalid_argument` |
| `UpdateRole` | Only `has_*` fields apply. `has_session_id` with an empty `session_id` returns the role to waiting. Unknown id returns `not_found` |
| `DeleteRole` | Idempotent. Deleting a running role leaves its session untouched |
| `RestoreGroup` | Atomically restores a captured group, stable-ID roles, and surviving pane membership. Replaying the same operation key is safe and returns canonical state |

## Group templates

[CODE: api/handlers/grouptemplates/connect_handler.go]

| RPC | Summary |
|---|---|
| `ListTemplates` | Every saved template with its ordered role list |
| `UpsertTemplate` | Create or update by id. Blank name, or a role with an unknown `start_mode`, returns `invalid_argument` |
| `DeleteTemplate` | Idempotent. Every template is deletable, including a shipped example |

## Handoff rules

[CODE: api/handlers/handoffrules/connect_handler.go]

A rule decides when a handoff is *suggested*. It never sends anything.

| RPC | Summary |
|---|---|
| `ListRules` | Every capture rule |
| `UpsertRule` | Create or update by id. Blank name, blank pattern, or unknown `source` returns `invalid_argument` |
| `DeleteRule` | Idempotent. Every rule is deletable, including a shipped example |

## Settings

[CODE: api/session_defaults_handler.go]

| Method | Path | Handler |
|---|---|---|
| GET | `/api/v1/settings/session-defaults` | `handleGetSessionDefaults` |
| PUT | `/api/v1/settings/session-defaults` | `handleUpdateSessionDefaults` |

## AI

[CODE: api/ai_generate.go], [CODE: api/ai_config_handlers.go]

| Method | Path | Handler |
|---|---|---|
| POST | `/api/v1/ai/generate` | `handleAIGenerate` |
| POST | `/api/v1/ai/suggest` | `handleAISuggest` |
| GET | `/api/v1/ai/config` | `handleGetAIConfig` |
| PUT | `/api/v1/ai/config` | `handleUpdateAIConfig` |
| GET | `/api/v1/ai/health` | `handleGetAIHealth` |

Provider chain and retry behavior: [Architecture — AI Command Generation](../concepts/ARCHITECTURE.md#ai-command-generation).

## Shortcuts

[CODE: api/shortcut_handlers.go]

| Method | Path | Handler |
|---|---|---|
| GET | `/api/v1/shortcuts` | `handleGetEffectiveShortcuts` |
| GET | `/api/v1/shortcuts/profiles` | `handleListShortcutProfiles` |
| PUT | `/api/v1/shortcuts/profiles` | `handleUpsertShortcutProfile` |
| DELETE | `/api/v1/shortcuts/profiles/{id}` | `handleDeleteShortcutProfile` |

## Voice

[CODE: api/voice_transcribe.go], [CODE: api/voice_stream_ws.go], [CODE: api/voice_config.go], [CODE: api/wakeword_handlers.go], [CODE: api/speaker_verification_handlers.go]

| Method | Path | Handler |
|---|---|---|
| POST | `/api/v1/voice/transcribe` | `handleVoiceTranscribe` |
| POST (Connect bidi) | `/vrooli.web_console.v1.audio_runtime.AudioRuntimeService/TranscribeStream` | `audio_runtime.connectHandler.TranscribeStream` |
| GET | `/api/v1/voice/config` | `handleGetVoiceConfig` |
| PUT | `/api/v1/voice/config` | `handleUpdateVoiceConfig` |
| GET | `/api/v1/voice/wakeword` | `handleGetWakeWordConfig` |
| PUT | `/api/v1/voice/wakeword` | `handleUpdateWakeWordTemplate` |
| DELETE | `/api/v1/voice/wakeword` | `handleDeleteWakeWordTemplate` |
| GET | `/api/v1/voice/speaker/config` | `handleGetSpeakerVerificationConfig` |
| PUT | `/api/v1/voice/speaker/config` | `handleUpdateSpeakerVerificationConfig` |
| GET | `/api/v1/voice/speaker/status` | `handleGetSpeakerVerificationStatus` |
| GET | `/api/v1/voice/speaker/profiles` | `handleGetSpeakerVerificationProfiles` |
| POST | `/api/v1/voice/speaker/enroll` | `handleEnrollSpeakerProfile` |
| DELETE | `/api/v1/voice/speaker/profile` | `handleClearSpeakerProfileBinding` |
| POST | `/api/v1/voice/speaker/profile/remove` | `handleRemoveSpeakerProfile` |
| POST | `/api/v1/voice/speaker/profile/delete` | `handleDeleteSpeakerProfile` |

Streaming pipeline and segment-final timing: [Temporal Flows — Voice](../internal/TEMPORAL-FLOWS.md#voice--persistent-mode--segment-finals).

## Capabilities

[CODE: api/capabilities_handler.go], [CODE: api/capabilities_checkers.go]

| Method | Path | Handler |
|---|---|---|
| GET | `/api/v1/capabilities` | `handleCapabilities` |
| GET | `/api/v1/capabilities/liveness` | `handleCapabilitiesLiveness` |

## Hooks

[CODE: api/hook_stop_handler.go], [CODE: api/hook_prompt_submit_handler.go], [CODE: api/hook_notification_handler.go]

| Method | Path | Handler |
|---|---|---|
| POST | `/api/v1/hooks/stop` | `handleHookStop` |
| POST | `/api/v1/hooks/prompt-submit` | `handleHookPromptSubmit` |
| POST | `/api/v1/hooks/notification` | `handleHookNotification` |

Stop and Notification also feed the session's activity detector: Stop marks
the turn over (idle); a `permission_prompt` or `elicitation_dialog`
notification marks the session waiting on the user. Activity reaches clients
as `session_activity` on the conversation event stream and as
`Session.activity` on `ListSessions`.

## TTS

See [TTS API Reference](./tts-api.md) for full request/response schemas.

| Method | Path | Handler |
|---|---|---|
| GET | `/api/v1/tts/config` | `handleGetTTSConfig` |
| PUT | `/api/v1/tts/config` | `handleUpdateTTSConfig` |
| GET | `/api/v1/tts/status` | `handleGetTTSStatus` |
| POST | `/api/v1/tts/events` | `handlePostTTSEvent` |
| GET | `/api/v1/tts/summarize/config` | `handleGetTTSSummarizeConfig` |
| PUT | `/api/v1/tts/summarize/config` | `handleUpdateTTSSummarizeConfig` |
| POST | `/api/v1/tts/synthesize` | `handleTTSSynthesize` |
| GET | `/api/v1/tts/cache/{eventId}` | `handleGetTTSCache` |
| GET | `/api/v1/tts/voices` | `handleTTSVoices` |

## Observability

[CODE: api/metrics.go], [CODE: api/events.go]

| Method | Path | Handler |
|---|---|---|
| GET | `/api/v1/metrics` | `handleMetrics` |
| GET | `/api/v1/events` | `handleEvents` |
### SSH onboarding through the machines surface

The machines `MachineService` exposes `PreflightOnboarding`,
`StartOnboarding`, `GetOnboarding`, `WaitOnboarding`, and
`CancelOnboarding`. The server forwards these typed requests through the
shared node-reach client to Bridge; the browser never receives Bridge
credentials. `WaitOnboarding` is the block-once operation for reconnectable
progress, not a polling substitute.
## Machine configuration

The machines service exposes configuration reads and answer submission through
Bridge. It returns the target's onboarding question JSON and readiness JSON;
Web Console renders those payloads with the same React Component Library form
assets used by `vrooli-onboarding`.
# Conversation control

`POST /api/v1/sessions/{id}/conversation/control/preflight` is a read-only
check for returning to a projected message. It returns a typed decision,
capability metadata, consequences, target digest, and expiry. It never stops a
session or sends terminal input. The matching `execute` endpoint is
confirmation-bound and fail-closed; until a harness-owned adapter has a live
verified postcondition it returns `failed-preserved`/`unsupported` and leaves
the projection unchanged. Clients must offer the terminal fallback for
`unsupported`, `unavailable`, `stale_target`, and `failed_uncertain` states.
Supported execution results are persisted by `operationId`; replaying the same
confirmed operation returns the stored terminal result without repeating the
native side effect. The receipt binds that ID to a fingerprint of the session,
event, operation, confirmation, and draft-preservation choice; reusing the ID
with different inputs returns an idempotency conflict. A result that cannot be
persisted after a possible native side effect is reported as uncertain. An
uncertain result is terminal until a later reconciliation establishes the
native cursor.

Codex sessions created with `launch_mode=codex_app_server` are owned by Web
Console over app-server stdio. Their capability advertises only verified
conversation operations; conversation restore creates a provider branch and
does not restore workspace files. Legacy terminal sessions remain
transcript-only and use the terminal fallback. If a restart cannot re-establish
the app-server owner, the session becomes `recovery_only` instead of attaching
to an unverified rollout or second writer.

Managed app-server processes receive an independent `envkit.Resource`
environment boundary. Serving scenario/instance labels and the host's agent
tags, run IDs and session plumbing are removed before the explicit child home,
store and one-use verified identity handoff are overlaid. Host installation
paths and provider authentication availability remain available. Child values
replace inherited values with platform-correct environment-name folding.

`SessionsService/SetNativeGoal` requires the exact session, native owner
generation and thread plus typed mutation provenance. User-directed provenance
is accepted only from a verified human or the Agent Manager service, which
derives it from the frozen admission of an explicitly requested objective.
Automatic park, wake and recovery retain automatic provenance; a standing
service grant alone does not imply a user-directed objective. Provenance does
not replace ordinary operation authorization. The response carries the
provider-returned thread, objective and status; mismatches or omitted fields
fail verification rather than echoing the request as successful evidence.
Automatic lifecycle updates first read the authoritative existing goal under
the same native owner lock. An absent, unreadable or changed objective refuses
the update. Automatic writes omit objective text entirely, so another provider
actor's intervening edit cannot be overwritten by stale admitted text; a
changed returned objective still fails the postcondition. User-directed initial
installation retains its separately verified provenance.

### Native interactive usage

`SessionsService.ReadNativeUsage` (also `web-console session native-usage`) reads a bounded selection of Codex native
threads from one existing Web Console session. Send `session_id`, a unique
`thread_ids` array (1–16 UUIDs), and RFC 3339 `start` and `end` timestamps;
the window is start-inclusive, end-exclusive, and at most 31 days. For
example:

```json
{"session_id":"1e5904ed-8378-458a-86d7-8dbb039cff19","thread_ids":["01a17b9f-ed59-7a71-964c-4d6214cce350"],"start":"2026-10-27T04:30:00Z","end":"2026-10-27T12:32:00Z"}
```

The caller selects every thread, including coordinator and follow-ups; the
read does not infer commission membership or discover omitted children. The
session owner resolves the IDs in its own native state. A missing thread,
unreadable rollout, absent response usage, or malformed usage produces partial
coverage. A null `usage` means unknown; an observed zero has a usage object.
Each thread also reports its latest persisted `observed_model`,
`observed_provider`, and `observed_effort` where the native database exposes
them. Empty values mean unknown. These are thread settings at read time, not
per-response model attribution, a history of model changes, or billing data.
`model_contexts` separately counts model-bearing native context records inside
the requested interval, grouped by model and effort. These records can reveal
observed changes but are not response counts or a complete billing attribution;
missing contexts remain unknown.
Managed `codex_app_server` sessions read only their persisted launch descriptor's
absolute `CODEX_HOME` and active/original thread lineage. Archived sessions retain
this audit path without requiring a live provider. Unknown transport, missing
audit home, or a foreign thread is unavailable; requested launch settings never
stand in for observed settings. Recognized legacy terminal sessions retain their
session-owned native home.
Response IDs are deduplicated within each thread, and conflicting duplicates
fail that thread's read. Totals split cache-read from uncached input; cache
creation, incomplete/in-flight calls, pricing, quota and billing are not
measured. This is separate from Agent Manager's managed-run efficiency cohort.
Each selected rollout is limited to 256 MiB, so a larger source is unknown; 16 selected threads permit up to 4 GiB of input in a single request. Response and duplicate counters cover successfully read records; incomplete counts cover observed incomplete records, not omitted threads or requests.

`SessionsService.ReadNativeThreadState` (CLI `web-console session native-thread-state`) observes up to 16 explicitly selected threads through an existing session's native owner. It returns the native thread status, active flags, and, when available, native goal objective, status and counters. `goal_available=false` means the goal read failed; `goal_available=true` with `has_goal=false` means the owner reported no goal. An unavailable thread is not inferred to be idle or complete. A terminal Codex session that runs no app-server daemon (a fresh launch, or one reopened from the archive) has no live owner: each thread then reports status `unavailable`, and the goal comes from the goal store Codex keeps in the session's home (`goal_available=true`; objective, status and counters as stored). Without a goal store the call fails as owner unavailable. The call does not control threads, enforce deadlines, verify cleanup, or establish billing, and it returns no transcript. The same verified-session or `web-console:read` authorization applies as for native usage.

Managed sessions use the retained stdio owner with the captured session,
generation and active/original thread binding. A missing or retiring managed
owner is unavailable. Only recognized legacy terminal sessions use their
session-owned daemon socket. Neither path starts or resumes a provider or falls
back to PTY input. Known goal absence requires an explicit `goal: null` provider
response; a missing or malformed goal envelope remains unknown.

## Usage modes

Web Console reads and writes the shared usage-mode file (`~/.vrooli/state/vrooli/usage-mode/mode.json`, see [usage modes](../../../../docs/configuration/usage-modes.md)) through `cli-core/usagemode`. It has no Agent Manager dependency, and a missing or corrupt file means no mode. These are plain JSON routes, not Connect procedures.

| Route | Who | Behaviour |
|---|---|---|
| `GET /api/v1/usage-mode` | any caller | Active modes, and for each agent whose resource declares `usage_tiers`: the model a new session will use (`model`), the resource default (`usualModel`) and, only when they differ, `fullPowerArgs`. `canControl` is true for a verified human. |
| `POST /api/v1/usage-mode/start` | verified human, same origin | Body `{agentId, kind: "minutes"\|"off"\|"reset", minutes?, windowMinutes?}`. Builds the mode from the resource's `model-policy.json` (`LoadTiers`, `NewMode`). `reset` is accepted only when Web Console's own quota reading has exactly one future reset for that window; otherwise 409. A mode with the same runner scope is replaced. |
| `POST /api/v1/usage-mode/end` | verified human, same origin | Body `{id}`. 404 when the mode is not active. |

Agent and service identities get 403 on start and end. Managed Codex sessions fill an empty descriptor model from the mode (`codexLaunchArgs`); an explicit model always wins. The launcher's "Launch at full power" appends the resource default as an explicit model (`-m`, or `--arg=` tokens for `vrooli agent launch`) for that launch only and stores nothing.
