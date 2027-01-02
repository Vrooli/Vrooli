# Decisions — Device Control

Use these decisions to resolve conflicts between code, guides and former product plans. The [product contract](../../PRD.md) defines the user outcomes. [Progress](PROGRESS.md) records evidence. [Open problems](PROBLEMS.md) identifies missing qualification.

## Decision Log

| ID | Date | Decision | Revisit Trigger |
|---|---|---|---|
| D-000 | 2026-12-17 | Document the operations users can exercise. | A new reader or deployment needs its own guide. |
| D-001 | 2026-08-10 | The strategy contract requires stable identity and a declaration; observation, input, media, properties, and other modalities are optional and probed. | A transport needs a mandatory interface beyond identity and declaration. |
| D-002 | 2026-08-10 | Capabilities are probed, never inferred from device kind. | Never — this is the scenario's core honesty property. |
| D-003 | 2026-12-17 | One scenario owns browser and device execution. Preserve domain-specific operations and external test references. | Another runtime can prove equivalent effects, isolation and evidence. |
| D-004 | 2026-08-10 | Target resolution is a ladder, not a strategy choice. | A fourth rung appears, or rung ordering stops holding. |
| D-005 | 2026-08-10 | All inference goes through `ai-gateway`; the generated `locate.visual` role unblocks the vision rung without reversing the boundary. | A fourth inference transport or a change to the gateway's provider-neutral contract. |
| D-006 | 2026-08-10 | Leases are P0, not a later refinement. | Never while any single-session strategy exists. |
| D-007 | 2026-12-17 | Humans and agents use the same owner through Studio, CLI, API or governed programs. | A capability lacks an appropriate caller surface. |
| D-008 | 2026-08-13 | `vrooli-bridge` owns reach and the short-lived device-lease authorization record; this scenario owns lease semantics and operation. Device-scoped bridge dispatch requires a matching held lease record and is audited on refusal. | Bridge changes its fleet model, or a device class fits neither side. |
| D-009 | 2026-12-17 | Label recorded interactions, native video and reconstructed frame sequences separately. | A new source of evidence has different reliability or privacy properties. |
| D-010 | 2026-08-10 | A capability gap report is a successful response, not an error. | Never — making it an error would hide the scenario's most common honest answer. |
| D-011 | 2026-08-10 | Errors carry identifiers and reasons, never device content. | Never — this is a redaction bypass, not a style preference. |
| D-012 | 2026-08-10 | Every declared capability is exercisable by some flow construct. | Never — an unexercisable capability is an unfalsifiable claim. |
| D-013 | 2026-08-13 | Scenario to Android proves the generated application. Device Control tests the provider. | A device capability cannot be exercised without a specific application. |
| D-014 | 2026-09-06 | Keep the native desktop adapter in the lifecycle-managed Go helper and do not add Terminator as a runtime dependency. | A pinned Terminator release must expose a supported, embeddable adapter boundary with equivalent helper-owned identity, lease/session checks, and packaging evidence. |
| D-015 | 2026-09-17 | Treat Android TV and TV boxes as first-class Android targets of `android-adb`, with controller-owned network transport profiles and owner-asserted composition with Cast/Android TV Remote. Application install and launch stay behind the same lease, artifact-identity, capability-probe, audit, and postcondition gates as phone control. | A future Android transport or vendor API provides a stronger identity and application-control contract without weakening the common strategy boundary. |
| D-016 | 2026-11-09 | Cast, Android TV Remote and ADB-over-network are transports of one TV. A same-host candidate is confirmed explicitly (`device relation-confirm`, or `onboard-network --attach-to`); the non-ADB identity stays canonical; model disagreement refuses unless forced. | A transport offers a hardware claim shared with Cast, making confirmation automatic and safe. |
| D-017 | 2026-11-09 | One-call verbs (`screenshot`, `record`, `open`) own wake and evidence download; capture gaps and failures always carry `next_actions`; `device list` is compact by default. | A verb needs a side effect the owner has not authorized (for example Home), or callers need the full inventory by default. |
| D-018 | 2026-11-09 | Inventory reconnects an absent network ADB endpoint once, gated by a 60 s backoff per device; a display name resolves without inventory only when freshly observed and available. | A transport reports presence cheaply enough to poll, or name collisions make cached resolution unsafe. |
| D-019 | 2026-11-09 | Governed programs use typed service operations for capture and launch. | A new verb needs a different binding. |
| D-020 | 2026-11-09 | Owner-held resources with a fallible close (pairing handshake, native recording) share one explicit protocol: open, closing, uncertain; an uncertain close is never replayed. | A third owner needs a retry-from-uncertain policy. |
| D-021 | 2026-11-09 | Executable specifications of user journeys are Gherkin `.feature` files run by `internal/testutil/gherkin` (`TestFeatures`); unit-level Go tests remain for pure functions and fixtures too rich for plain steps. | A maintained Gherkin framework is approved as a dependency and replaces the in-repo runner. |
| D-022 | 2026-11-09 | The lifecycle provider declares `OPERATION_DURABLE` fence persistence, reports not-drained while owner quiescence is owed, and serves `/health` and `/api/v1/health` behind a closed fence. | The shared `api-core` lifecycle provider replaces the local one. |
| D-023 | 2026-11-09 | Hands-free unlock: when a swipe does not unlock a locked phone, `screen ready` (and so every one-call verb) uses the device's own active unlock profile; a profile whose last outcome was wrong, failed or unconfigured is never retried automatically. Lock-screen security settings are never changed. | A stronger unattended-unlock mechanism (for example a trusted-place or trusted-device policy the owner configures) replaces the PIN path. |
| D-024 | 2026-11-09 | "Try an app on a phone" is one verb (`device install --apk --open --screenshot`, RPC `InstallApp`) and one program (`device-control.check-app`); `check-app` also covers screenshot-only and the install-free TV path. The separate `observe` and `open-app` programs were folded into it. | Programs need recording or log capture, or a second program shape (then reinstate `observe`). |
| D-025 | 2026-12-05 | Device agent inference defaults to the local source and local-only profile. Explicit own-key or Vrooli-credit requests carry the caller bearer and source-scoped consent receipt to AI Gateway; the gateway alone authenticates, validates consent, selects providers, and bills. Never expose provider/model identifiers or silently cross funding sources. | Gateway source/consent contract changes or Device Control gains a verified first-party caller identity and consent exchange. |
| D-026 | 2026-12-17 | Studio opens locally without account setup. | A new ingress path changes which caller is local. |
| D-027 | 2026-12-17 | The viewer can leave and rejoin without changing the controller or closing the target. | New streaming transports have their own termination rules. |
| D-028 | 2026-12-17 | Approvals pin an execution revision and its allowed targets. | Adding shared or editable schedules changes review scope. |
| D-029 | 2026-12-17 | Sell an isolated verification outcome. | A future offer needs broader access or variable charges. |
| D-030 | 2026-12-17 | A saved desktop pairing can outlive many helper launches. | Another platform takes over process ownership. |
| D-031 | 2026-12-17 | Execution substrates are declared, not assumed. A strategy names the substrates that can host it (`Declaration.Substrates`); placement resolves them against a fleet inventory and reports local, remote or unsupported with explicit gaps and consent. No implicit machine substitution, and no evidence-class upgrade when a weaker substrate is chosen. `vrooli-emulator` is removed; its intended work belongs to Device Control and `scenario-to-desktop`. | A substrate cannot be named declaratively, or a caller needs a capability with no honest substrate to host it. |
| D-032 | 2026-12-17 | A device verb runs on a trusted node through the Bridge dispatch gate as typed `{scenario, verb, args}` tokens (`DispatchService` → `RunsService`), never a shell string. A device-scoped verb carries the device id and the short-lived lease token; Device Control stays the authority for lease semantics. A remote request is refused when dispatch is unconfigured, never run locally. | Bridge changes its dispatch contract, or a device transport needs an out-of-band channel dispatch cannot carry. |
| D-033 | 2026-12-17 | A dispatched verb is the qualified `device-control <command>` Bridge manifest vocabulary. A node-scoped inventory verb is declared in the dispatch manifest and exempt from the lease gate; every other device-control verb is device-scoped by default. Device Control registers the short-lived reach record with Bridge (`HoldDeviceLease`/`ReleaseDeviceLease`) around a device-scoped dispatch, keyed by the device's cross-node reach id. `RemoteDeviceState` reads a remote device and screenshot capture routes a remote device automatically (fetching the produced artifact's bytes back from Bridge). | A verb needs a lease but has no device, or a device has no stable cross-node identity. |
| D-034 | 2026-12-17 | A routed actuation is authorized by a lease the node verifies against Bridge's reach record (`GetDeviceLease`), not a session the node holds; a locally invoked actuation still needs a local session. The node never trusts an unverifiable assertion. | Bridge exposes no lease read, or the node cannot reach Bridge. |
| D-035 | 2026-12-21 | An adapter's static topology — platform, device classes and discovery scopes — is declared, not hardcoded. Each adapter publishes a `strategy.Profile` through the `Profiler` interface, which must not probe; the registry indexes it and answers scope and class queries, and conformance fails an unknown value closed. Discovery scope is read from the declaration instead of a strategy-id switch, so a new adapter joins a scope by declaring it. | A topology fact cannot be stated without a probe, or a scope must select on something other than a declared fact. |
| D-039 | 2026-12-22 | The desktop application catalog reports optional focus, minimized, window bounds and declared storage directories, ordered focused-first. Optional facts are proto3 optional fields (absent means unknown); the controller bounds and validates them before returning, and paths are reported, never read. | A backend can establish a fact declaratively, or a caller needs a storage-content read as a separate governed operation. |
| D-040 | 2026-12-22 | Each adapter's declared `Profile` carries `guidance` references (title, scenario-relative path, closed kind). `device surface` and `device observations` return them per transport and the surface aggregates a deduplicated `references` union, so a caller reads the exact guide after choosing a transport instead of loading every transport's docs into the skill. Paths are validated as clean scenario-relative files by a registry guard. | A transport needs no separable guide, a caller must be told guidance mid-effect rather than at selection, or a guide lives outside the scenario tree. |
| D-041 | 2026-12-22 | Known desktop app storage locations are one declared, validated catalog (`internal/appstorage/catalog.json`) matched by name alias or process executable and filtered to existing directories. Unmatched apps report no `data_dirs`; catalog paths are reported, never read. | A backend can discover storage from the OS directly without a declared catalog. |
| D-042 | 2026-12-22 | Operators may overlay the app-storage catalog via `DEVICE_CONTROL_APP_STORAGE_CATALOG` (strict version 1 JSON, ≤256 KiB). Entries merge by `id` (overlay replaces, new ids append); an unreadable/malformed overlay fails the helper startup closed. The resolver is injected into the AT-SPI and host backends rather than a package global. | A second overlay format is needed, or overlays must be hot-reloaded without restarting the helper. |
| D-043 | 2026-12-22 | Desktop `app-data` lists only bounded metadata below an app's declared `data_dirs` under the existing observation lease: name, resolved path, directory/size/mtime and a SQLite header flag, with traversal and outside-root symlinks refused or skipped. File contents are never returned. | A caller needs an unredacted bulk export beyond the bounded read. |
| D-044 | 2026-12-22 | Desktop `app-data-read` returns at most `max_bytes` (default 64 KiB, max 256 KiB) of one regular file inside a declared `data_dirs` root, as base64 with resolved path, size and truncated flag. Directories, traversal, outside-root symlinks and empty paths are refused; it shares the observation lease and application revision. | A caller needs structured SQL queries or write access. |
| D-046 | 2026-12-22 | Desktop `app-data-query` runs one bounded read-only `SELECT`/`WITH` SQL statement against a SQLite file below declared `data_dirs` (`max_rows` default 50/max 200, `max_bytes` default 64 KiB/max 256 KiB), with path/symlink guards, `mode=ro` + `query_only=ON`, and scalar rows; writes and directives are refused. It shares the observation lease and application revision. | A caller needs governed writes, multi-statement scripts or a different result-shape/redaction contract. |
| D-047 | 2026-12-22 | Android app-data parity: `device app-data` and `device app-data-file` expose bounded listing and regular-file prefix read below `/data/data/<package>` through `adb shell run-as` with clean shell-safe relative paths, symlink/non-regular refusal, bounded rows/bytes and an honest `run-as` refusal reason for non-debuggable packages. | Another platform authority replaces `run-as`, or a structured Android database query is needed. |
| D-048 | 2026-12-22 | A caller starting a live observation stream receives one `guidance` event before snapshots carrying only the declared `GuidanceRef`s of transports serving the selected modalities; each caller/stream gets it once and no other transport's docs are loaded. | Callers already cached guidance for the session or a transport declares no guidance. |
| D-049 | 2026-12-22 | The app-owned private ADB daemon is addressed with `-P <port>` only; `-H 127.0.0.1` is reserved for already-running isolated guests because adb refuses to start a local daemon when `-H` names any host and prints "cannot start server on remote host". App-data transport selection tries available transports first and falls back to other transports that implement the inspector. | ADB changes local-host daemon-start behavior or a different private-server transport is introduced. |
| D-050 | 2026-12-22 | The storage-catalog resolver live-reloads its operator overlay on file-signature change and fails closed until a bad overlay is fixed; `Snapshot` exposes catalog/source/overlay/generation/loaded_at/error. `GET /api/v1/app-storage/catalog` and `strategy storage-catalog` query it, and Studio Settings → Diagnostics renders the same read. | A watcher/inotify is needed instead of per-request signature checks, or a multi-file overlay format is introduced. |
| D-051 | 2026-12-22 | Android `app-data-query` runs one bounded read-only `SELECT`/`WITH` query against a SQLite database below the declared data directory by copying the database plus non-empty WAL/journal companions through `run-as` into a private bounded host snapshot (32 MiB total cap), opening that throwaway copy read-write with `query_only=ON` so WAL recovery works, querying with the shared SQLite engine, and deleting it; the live app database is never touched. | A background snapshot/export route or larger database support is needed, or Android ships a trusted on-device query authority. |
| D-052 | 2026-12-22 | Android `app-data-write` applies one confirmed, control-lease-owned `INSERT`/`UPDATE`/`DELETE`/`REPLACE` statement to a SQLite DB below declared app data. It refuses while the app process runs; keeps a complete checkpointed pre-write backup at `<path>.dc-backup-<suffix>`; applies the statement transactionally on a private snapshot with integrity check and optional `expected_changes` rollback; writes a temporary device file, moves stale WAL/journal companions aside, atomically replaces the database, verifies size, and returns `backup_path` + an audit receipt. | Governed desktop writes, multi-statement/DDL migrations, or an on-device transactional authority are required. |
| D-053 | 2026-12-22 | Desktop `app-data-write` applies one confirmed, control-lease-owned (`act`) SQLite write — one DML `statement`, or a bounded atomic `statements` migration of up to 64 DML/DDL entries — below an application's declared `data_dirs`. The helper copies the database and WAL/journal companions into a private 32 MiB-bounded snapshot, checkpoints a complete pre-write backup at `<path>.dc-backup-<suffix>`, applies the write transactionally with integrity verification and optional `expected_changes` rollback, moves stale companions aside, atomically replaces the live database, verifies size, records an `applied`/`failed`/`outcome_unknown` receipt, and returns the backup path and receipt. Observation-only leases and unconfirmed requests are refused. | An on-device/live-write authority, larger-than-32-MiB exports, or automatic confirmation-free desktop writes are required. |
| D-054 | 2026-12-22 | App-data files and SQLite snapshots above 32 MiB use resumable bounded contracts. `app-data-export` (desktop helper/owner/account RPC and Android API/CLI) returns one chunk (`offset`, `max_bytes` default 1 MiB/max 4 MiB) with `next_offset`, `size_bytes`, `bytes_read`, `eof` and per-chunk `sha256`, supports offsets above 32 MiB, refuses invalid offsets and files changing mid-read. Android SQLite snapshots stream the database plus WAL/journal companions to a private host temp file in 4 MiB chunks with a deterministic `snapshot_sha256` and `snapshot_chunks`; the default cap stays 32 MiB, and an explicit `max_snapshot_bytes` raises it up to 512 MiB (never silently truncated). | Streaming governed writes/backups above 32 MiB and automatic browser-session CDP discovery remain. |
| D-058 | 2026-12-22 | Governed SQLite writes and backups stream above 32 MiB on both desktop (`appdata.WriteSQLite`) and Android (`WriteAppDataSQLite`) instead of buffering the whole database in host memory. `WriteSpec.MaxSnapshotBytes` / `max_snapshot_bytes` defaults to 32 MiB and accepts an explicit elevated limit up to 512 MiB; copies/backups/replacements stream in bounded 4 MiB chunks and never silently truncate. Results add `backup_bytes`, `snapshot_sha256` (live snapshot copy digest), `backup_sha256`, `written_sha256`, `snapshot_chunks` and `snapshot_limit_bytes` alongside existing rows/size/verified/backup evidence. Desktop refusals map to a fixed `failed_precondition` snapshot-limit error instead of `unavailable`; Android maps oversized writes to HTTP 409 `app_data_snapshot_too_large` and invalid limits to 400. | On-device transactional write authority or streaming result progress events remain; automatic browser-session CDP discovery remains. |
| D-059 | 2026-12-22 | Automatic local browser CDP discovery for `console`/`network` follow: for a declared desktop transport, `device follow` resolves an unattached CDP surface from a running declared Chromium-family browser (Linux bounded `/proc` scan for `--remote-debugging-port`, `--user-data-dir`/`DevToolsActivePort`; every platform scans declared app-storage roots for a bounded regular `DevToolsActivePort` file). Chrome, Chromium, Edge and Brave profiles are declared in the shared app-storage catalog; symlinks, oversized/invalid files and renderer child processes are skipped; explicit `--cdp` and attached WebViews still win, remote devices never inherit a local browser, and the observer remains loopback-only read-only. | A managed Playwright session can expose its own sanctioned console/network stream, or a platform needs OS APIs instead of declared profile roots. |
| D-060 | 2026-12-22 | Managed browser sessions expose read-only console/network events through the Playwright driver's own CDP session (`GET /session/:id/observations/stream`, NDJSON) and the agent-access broker (`GET /api/v1/browser/sessions/{id}/observations/stream`, SSE; CLI `browser events`). The driver validates lease, view permission, URL scope, workspace scope and phase before attaching; the broker authorizes one observe admission, never holds the entry operation lock for the stream, and rechecks ownership, human takeover, caller identity and profile drift during events; interruptions after opening emit a `gap` event; no raw CDP endpoint/handle is exposed. Selected-tab shares fail closed with an explicit reason until an extension event path is qualified. | Selected-tab console/network events can be relayed through the already-approved extension debugger, or a non-CDP observation channel replaces CDP. |
| D-061 | 2026-12-22 | Governed SQLite writes expose optional bounded progress through `appdata.WithWriteProgress` and `POST /api/v1/devices/{id}/applications/{package}/data/write/stream` (SSE `progress` events then one `result` or `error`) plus CLI `device app-data-write --stream`. Stages report cumulative bytes and chunk counts; pre-work validation/confirmation/lease refusals remain JSON HTTP errors; a stream failure is an explicit error event; a client disconnect cancels the write. | A write producer can report progress without a context callback, or every write caller accepts streaming framing by default. |
| D-062 | 2026-12-22 | Desktop governed SQLite writes stream helper progress through `AppDataWriteStream` on the helper, owner and account services, and `desktop app-data-write --stream` prints JSON-line `progress`, `result` or `error` events. The helper queues bounded diagnostic progress outside its state lock and sends from one goroutine; a slow consumer may miss intermediate events while the final result or Connect error remains authoritative. Confirmation, control lease and `act` authority are unchanged. | A desktop write no longer holds a state lock while copying, or an on-device transactional authority supersedes snapshot replacement. |
| D-063 | 2026-12-22 | Consented selected-tab shares relay read-only console/network events (`GET /api/v1/browser/sessions/{id}/observations/stream`, SSE; CLI `browser events`) through the Vrooli Chrome extension 1.9's already-approved lease-scoped `chrome.debugger` attachment. The extension checks the lease, view permission, URL scope, credential address, private content and document identity before enabling `Runtime`/`Log`/`Network`; it projects only the same bounded `{modality, kind, data}` contract as the Go observer, shares the attachment with preview/input, stops on handoff revocation, navigation to credentials/private content or debugger detach, and advertises `selected-tab-observations`. The broker authorizes one observe admission, verifies result consent on open and at the revalidation interval, never holds the entry lock for the stream, and emits the same `gap` events on takeover or revocation. | Selected-tab observation takes over the debugger domain set from another feature, or a browser vendor exposes a non-CDP observation channel. |
| D-064 | 2026-12-22 | Android governed writes support bounded atomic DDL/DML migrations through the same `statements` contract as desktop: up to 64 validated entries/64 KiB total, one transaction on the private snapshot, integrity check, optional `expected_changes` only for a single statement, and the same backup/atomic-replace/audit path. CLI repeats `--statement` to send a migration. | Android ships an on-device transactional authority that replaces host snapshot replacement, or the shared migration bounds change. |
| D-065 | 2026-12-22 | Remote direct actuation routes through Bridge dispatch: on a remote-only device, `device actuate` validates the held lease, registers the Bridge reach record, dispatches `device actuate` with the cross-node identity and typed `--value-json` payload, and decodes the node's audit receipt under the canonical device id. Nodes resolve a unique hardware serial, ADB serial claim, Bridge id or identity key to their local inventory id before `device state` or `device actuate`; ambiguous identities fail closed. `device actuate --value-json` preserves booleans and numbers while `--value` remains a string. | Multi-step flows or workspace native input need a node-side session lane rather than one-shot dispatch, or Bridge exposes a richer remote capability read. |
| D-066 | 2026-12-22 | Android governed SQLite writes execute through a pinned, source-built SQLite helper dex staged inside the app sandbox and run as the app UID via `run-as` + `app_process`: the helper checkpoints and copies a complete pre-write backup on device, applies statements/migrations in one SQLite transaction, verifies `PRAGMA integrity_check` before commit, checkpoints and hashes the written image on device; results report `write_authority: "on-device"` and the checkpointed pre-write image in snapshot fields, with no host snapshot/replacement transfer. `max_snapshot_bytes` still guards pre-write size before work starts. The route check also keeps degraded devices actionable when at least one transport profile is fresh and available, and a zero-byte regular file classification accepts Toybox `regular empty file`. | Android on-device query authority and desktop live-write authority remain, or the helper protocol gains query support. |
| D-067 | 2026-12-22 | Android governed SQLite queries execute through the same pinned source-built helper dex: a `query` mode verifies the SQLite header, executes validated read-only SELECT/WITH statements as the app UID through a cursor (read-only open, reopening read-write only when SQLite must recover WAL without a live shared-memory file), enforces bounded `max_rows`/`max_bytes` row accounting and returns `columns`, scalar `rows`, `truncated`; results report `query_authority: "on-device"` and omit snapshot fields, so databases larger than 32 MiB query at default bounds without a host copy. `max_snapshot_bytes` remains accepted and range-validated for compatibility. | Desktop reads/queries still run on the host; broader Android API-level/ABI qualification and signed helper distribution remain. |
| D-068 | 2026-12-22 | Remote multi-step flows and human workspace input use one Bridge-authorized node session: `flow run` dispatches an encoded flow, the node confirms the reach record, mints one bounded local session for all steps and rechecks Bridge before each step, returning the result plus evidence in a bounded gzip/tar bundle that the control plane verifies by size/digest and retains under canonical device/lease identity. Remote-only workspace surfaces project the node's declared actions through the node-scoped `device describe` read (cached); claim/input/actuation/controller commands dispatch bounded flow steps under the workspace lease, and `controller-clear` is a declared step. Reach records and dispatch device ids use the Bridge attachment id consistently. | Remote workspace live-frame streaming and agent-turn handoff, long-lived remote guest sessions, physical TV qualification and signed/bundled host artifacts remain. |
| D-069 | 2026-12-22 | Remote workspace frame viewing and agent-turn handoff route through the Bridge lane: `ObserveDeviceTarget` and `WatchDeviceTargetFrames` hold/renew a control-plane observation lease and dispatch bounded `device frames` batches whose typed `framebundle` artifact the node captures under its normal guard and lease reach check; remote surfaces project `frame`/`frame-stream` from the node declaration. Remote-only workspace turns resolve through a workspace target view, probe readiness from node state (allowing screenless companions), route agent input through the workspace flow lane under the exact agent actor, and expose handoff capabilities. A private workspace dispatch token lets an agent turn register its Bridge reach without widening human authority. | Continuous remote streaming (no batch dispatch gap), remote H.264 streaming, long-lived remote Android guest sessions, physical TV qualification, media redistribution pins and signed/bundled host artifacts remain. |
| D-070 | 2026-12-22 | Desktop governed SQLite writes execute as live transactions through the desktop helper's own SQLite engine: a consistent pre-write backup is created beside the database with SQLite `VACUUM INTO`, statements/migrations run in one immediate live transaction, `expected_changes` and `PRAGMA integrity_check` are checked before commit (mismatch or integrity failure rolls back), and a post-commit WAL checkpoint is best-effort. No host snapshot copy or file replacement remains. Desktop query results report `query_authority: "on-device"`; write results report `write_authority: "on-device"` and describe the pre-write backup in the snapshot fields. | A running desktop application can retain stale in-memory state after an external live write, so callers must quiesce or close it; macOS/Windows helper qualification and broader Android API/ABI qualification remain. |
| D-071 | 2026-12-22 | Android helper staging stages the pinned SQLite helper dex read-only (mode 0400) inside app data: Android 14+ rejects loading a writable dex through `app_process` ("Writable dex file ... is not allowed"), while the app-owned directory still lets cleanup remove it. Request/result files remain private (0600). Qualification now covers API 36 x86_64 (query, backup, write, migration, mismatch rollback, non-SQLite refusal, WAL query/write, cleanup), API 30 armeabi-v7a query, and API 29 arm64-v8a; Android 4.4.2/API 19 Dalvik cannot load a raw app-data dex without a writable dalvik-cache or valid odex. | Supporting API 19 requires a different packaging/loading strategy (for example a signed helper APK or precompiled odex); macOS/Windows desktop helper qualification, physical TV full-write qualification and signed helper distribution remain. |
| D-072 | 2026-12-22 | Remote live workspace media uses a persistent node-side session owned by the control-plane observation lease: `device media-open` starts a continuously running frames or H.264 capture on the node (admitted locally or through Bridge), `device media-pull` returns bounded `mediabundle` artifacts with sequence numbers (latest-frame semantics for images; gap-free H.264 picture runs with an explicit stale status instead of skipping dependent pictures), and `device media-close` stops capture and releases the node-local observation session. Each pull re-registers the control-plane Bridge reach; the node renews its local observation session and stops capture when authority is released, expired or idle. Remote surfaces advertise `h264-stream` only when the node transport declares that live capture channel. | Delivery still polls the node through bounded Bridge dispatch jobs (no persistent byte stream across Bridge) and long-lived remote Android guest sessions still need a host session owner; physical TV qualification, media redistribution pins and signed/bundled host artifacts remain external. |
| D-073 | 2026-12-22 | Isolated Android guests are persistently hosted on a placement-selected node under one Bridge-confirmed reach: `guest open` boots the guest through the provider and attaches its adapter as an exact per-device strategy override on the node primary service (with the guest record and reach mapping), so normal node `device describe`/state/flow/frames/media verbs serve it; `guest close` stops it and removes the override and record. The control plane chooses the first feasible placement candidate (local first, then a trusted fleet node; cloud needs explicit cost approval), creates a synthetic remote control service bound to the reach id and routes workspace claims, agent turns, frames and media through the existing Bridge lanes. | Windows WHPX/macOS HVF guest runtimes are still unimplemented (remote Linux KVM works); node guest liveness is not polled between operations (failure surfaces on the next operation, with 5m idle/30m lifetime cleanup), routed guest records are process-local, and physical TV qualification, media redistribution pins and signed/bundled host artifacts remain external. |
| D-074 | 2026-12-22 | Routed Android guest liveness is observed rather than assumed: the node exposes an authenticated `guest status` probe under the Bridge-confirmed reach and stored reach token (without refreshing the guest idle deadline) that returns a structured alive answer with guest identity and idle/expiry times, or `alive:false` with `not_found`/`closed`/`exited`; the control plane polls it for synthetic remote guests under short-lived reaches, closes the synthetic target and `Done` promptly on reported loss, and treats three consecutive unreachable/failed probes as loss while preserving explicit close. | Windows WHPX/macOS HVF guest runtimes remain unimplemented locally; routed guest records remain process-local; remote media still uses bounded pulls; physical TV qualification, media redistribution pins and signed/bundled host artifacts remain external. |
| D-075 | 2026-12-22 | The isolated Android guest runtime is cross-platform and substrate-driven in `resource-android-sdk`: session/AVD launch plans use `substrate.GuestKind()` (Linux KVM, Windows WHPX, macOS HVF) instead of hard-coded `linux-kvm`; the session runtime is implemented for all three declared guest substrates; Unix flock and Windows LockFileEx provide cross-platform AVD lifecycle locks; isolated guest cleanup is owned by a Linux subreaper/process group, macOS detached process group, or Windows kill-on-close job object; and isolated Windows environments redirect HOME/USERPROFILE/TEMP/TMP/LOCALAPPDATA/APPDATA into the private guest home while preserving host-only system variables. | Windows WHPX and macOS HVF runtime paths are compile-verified but need live qualification on real Windows/macOS hosts; routed guest records remain process-local; remote media still uses bounded pulls; physical TV qualification, media redistribution pins and signed/bundled host artifacts remain external. |
| D-076 | 2026-12-22 | Remaining control-plane strategy-ID policy is replaced by declared topology and optional capability interfaces: onboarding family and retained emulator/desktop/simulator kinds derive from declared transport kinds through one legacy fallback helper; ADB target detection, capture guidance, relation canonicalization and wireless healer eligibility read transport kinds; the wireless healer discovers any `DeviceScoped` adapter implementing `WirelessDebuggingController` rather than fetching a named strategy. | Protocol-specific evidence/claims and retained-record compatibility paths still use strategy IDs where identity semantics require it; physical TV qualification, media redistribution pins and signed/bundled host artifacts remain external. |
| D-077 | 2026-12-22 | Remote live media uses a persistent Bridge session byte stream: the control plane opens a `device-media` session bound to its observation lease, sends a typed media-open command, and decodes length-prefixed `mediabundle` records while renewing the observation lease and Bridge reach. The node agent runs the installed `device-control` media-stream CLI through an argv-only adapter and forwards bytes without a shell; Bridge extends session idle/deadline activity on node output and bound transports emit digest-only evidence instead of raw media audit chunks. Support detection closes incompatible/old node sessions and falls back to the bounded dispatch lane. | Physical TV qualification, media redistribution pins, signed/bundled host artifacts, and live Windows/macOS guest qualification remain external. |
| D-078 | 2026-12-22 | Control-plane routed Android guest sessions survive an API restart: synthetic remote guest metadata (reach/node/actor/serial/name/model/owner/pool key/studio flag/plan/expiry and optional exact agent turn binding) is persisted in `device_control_routed_guests`, while the Bridge reach token lives only in the credential authority under an opaque digest identity. `RestoreRemoteGuests` rebuilds the synthetic remote service and target, reuses the stored token for liveness/close, re-establishes agent-turn assignment, and lets `GuestPool.RestoreRoutedGuests` reclaim Studio boot ids and Agent run slots; explicit close or liveness loss deletes both metadata and token. Node-side guests remain tied to their node API process because the provider stdin lifetime closes on exit, so dead node guests are reaped by the existing status probe. | Live Windows/macOS guest qualification, physical TV playback/ADB-call qualification, licensed media redistribution pins and signed/notarized bundles remain external. |
| D-079 | 2026-12-30 | Host Bluetooth is a BlueZ D-Bus backend (`internal/bluetooth`) behind a narrow Backend interface, exposed as operator-gated `/api/v1/bluetooth*` and `device-control bluetooth`. Discovery is one bounded 60-second window with explicit stop and timer auto-stop; pairing is one explicit request for one device that registers a one-request agent (confirming only that device object path, refusing PIN/passkey guesses), trusts and connects it; forget removes only that device. Controller classification reads BlueZ Icon/Class of Device, not names. A memory backend backs tests without hardware. | BlueZ D-Bus shapes change, pairing needs a passkey/PIN display flow, or the adapter surface moves to a session-owned rail. |
| D-080 | 2026-12-30 | Long-tail device types are data-driven capability packs: one `device-control.pack/v1` declaration plus bounded argv tools under `<data>/packs/<id>/`; one generic `pack` strategy projects enabled capabilities onto the ordinary strategy contract over the `pack` transport (class `custom`, scope `pack`). Packs are verified declaratively, fixtures replay only on explicit request, activation selects the exact capability subset, and safety is the most restrictive of capability/action/tool (`ask` needs an explicit grant, `never` always refuses). Packs are local, reviewed and activated by the operator; a hand-built example and fixture test keep the format executable, and `device-capability-setup` skill + Agent Manager profile/workflow carry the search-first/mock-first method. | A device type needs behavior outside the declared modalities, or pack distribution/monetization adds a review and signing authority. |
| D-081 | 2026-12-30 | Device setup tasks are owner-scoped records submitted to the pinned Agent Manager `device-control/capability-setup` workflow with a deterministic engagement grant (turns/time/spend bounds) and the operator's fixed reviewed grant; the scenario API only records, polls and cancels the exact execution and never runs an agent itself. The approved v4 UI maps the flows to the existing surfaces (Connect tile, Settings Controllers, Live Gamepad selector, Sessions Device setup, Library Device capabilities); one-request bounds and explicit physical-action policy stay unchanged. | Agent Manager workflow execution gains per-phase trace events, the notification ask rail is added, or setup runs move to a separate owner. |

## Decision Details

### D-000 — Keep one user contract

The documentation index follows the [product](../START-HERE.md). Link to the
owning implementation for technical limits, flag unqualified integrations and
keep environment-specific proof in the work record.

### D-001 — Identity and declaration are mandatory; modalities are optional

Every strategy supplies stable identity (`ID()`) and `Describe()`. Observation,
input actuation, media, properties, sensors, and other modalities are optional
interfaces backed by the declaration and an inventory-time probe.

*Why this size:* a screenless transport such as Google Cast can provide media
and property control without claiming a frame or input channel. Requiring
those modalities would exclude useful transports and make capability claims
less honest. Shared capabilities are composed from the interfaces each
transport actually implements.

*Rejected alternative:* require observation and input. It would exclude
screenless media transports and incorrectly imply that every useful device has
a visual surface.

### D-002 — Capabilities are probed, never inferred from device kind

A capability that cannot be proven at probe time is `unavailable` with a
named prerequisite and next action.

*Why:* the failure this prevents is a release gate believing a device
validated something it never ran. "Android phones usually have X" is not
evidence about *this* phone right now.

### D-003 — Keep the target and the action explicit

Device Control owns the isolated browser, shared Chrome, device targets and
WebViews. A surface names what a caller may operate. Browser element references
expire with the observation. Native input uses the current display and lease.
A WebView attachment also binds an application and transport. Preserve the
distinction through execution, recording and review.

A live action goes straight to its owner. A recorded demonstration produces
a draft. A saved program binds typed steps to the selected surfaces. Repository
workflow files stay with their scenarios. Device Control's [browser compiler](../../api/browser/automation/compiler)
interprets the existing file vocabulary and Workflow Health owns safe selection.
Moving a Library reference cannot move the underlying file.

### D-004 — Target resolution is a ladder, not a strategy choice

`semantic` → `visual-anchor` → `vision`, highest supported rung wins, rung
and confidence always recorded.

*Why:* this is the mechanism that makes "shared capabilities work on any
strategy" true rather than aspirational. Vision is the universal fallback;
semantics are the fast, free, deterministic path. The flow author writes
intent once and does not choose — the strategy's declared capabilities
decide. Recording the rung is what lets a reviewer tell a proven result
from an inferred one.

### D-005 — All inference goes through `ai-gateway`

The `flows` domain sends visual understanding through the generated
`InferenceService` Connect client using role `locate.visual`. The caller
owns frame downscaling and the conversion from canonical normalized bounds
back to device coordinates. If the route is unavailable, the flow reports a
typed unavailable disposition or uses an existing visual anchor; it never
reaches for a provider client.

Model choice, provider credentials, metering and routing remain with the
gateway. A detector or planner returns a proposal. The execution owner checks
the target and permission again before acting.

### D-006 — Leases are P0, not a later refinement

*Why:* several strategies are physically single-session. Without a lease,
two consumers do not collide loudly — they interleave and quietly corrupt
each other's evidence. That is the hardest class of failure to diagnose
after the fact, and retrofitting exclusivity into an executor that assumed
it was free is expensive.

### D-007 — Keep interfaces useful on their own

The human entry point is Studio. Agents can observe and act through the CLI,
the governed program surface and their signed browser tools. All routes use
the same ownership and privacy checks. The [portable verification client](../../verification)
needs only its service offer, endpoint and approved job parameters.

### D-008 — `vrooli-bridge` owns reach; this scenario owns operation

A phone is modelled in bridge as an *attached device*: a fleet member that
does not run the bridge agent and is reachable only through a host node.

*Why the split:* bridge's value is being the single answer to "what do I
control and may I." Putting a second device registry here would split that.
But if bridge also held ADB, WebDriverAgent, and mirroring logic it would
become a mobile toolkit, and every new device platform would bloat the trust
plane. Reach and operation are different rates of change.

The reach gate also owns the short-lived authorization record needed to close
the out-of-band dispatch path. Device-control remains authoritative for lease
lifecycle semantics: it acquires, renews, expires, kills, and releases the
lease, then supplies the bridge gate with the device-scoped token and expiry.
Bridge never treats a non-empty token as proof by itself; it refuses a
device-scoped verb unless its own held record matches the device and token, and
it appends the refusal to the dispatch audit trail. This keeps the trust-plane
check at the point where reach is granted without moving device operation into
bridge.

### D-009 — Preserve capture provenance

A timeline can contain confirmed actions without containing any pixels.
Native recording needs a provider and a supported mode. A sampled sequence
must state its source, frame rate and gaps. A screenless remote still supports
the operations it declares. A successful dispatch can be promoted only after
the intended outcome has been checked.

### D-010 — A capability gap report is a successful response, not an error

Asking "can this flow run on this device?" and getting back "no, and here is
exactly which capabilities are missing" is a **successful** call carrying a
structured gap report. Only *dispatching* a flow despite a known gap is an
error.

*Why:* "this device cannot do X" is the single most common honest answer this
scenario gives. Modelling it as an error would make the normal case
indistinguishable from a broken request, and would force every caller to
parse error strings to recover structured data the API already holds.

*Rejected alternative:* raise on any unsatisfiable request. It reads as
stricter and is actually weaker — callers end up catching broadly and losing
the per-capability detail that makes the gap report useful.

### D-011 — Keep diagnostics separate from private evidence

Errors identify the operation, affected reference and reason. A general log,
analytics event or formatted error cannot carry typed values, page text,
clipboard data, headers, cookies, frame bytes or credentials. Deliver requested
private content only to the authorized consumer of that operation.

### D-012 — Capabilities must change behavior

An input gates a step. A semantic tree enables target resolution. A native
encoder changes the recording path. A capability needs an implementation,
an observable selection decision and a test for absence.

### D-013 — Test the provider and the application separately

Device Control verifies transport, install, launch, capture and teardown on
controlled fixtures. Scenario to Android owns the generated app's checks.
A successful provider check cannot certify an app release.

### D-014 — Native helper adapter selection

The bounded Terminator evaluation used the repository's pinned `main` commit
`73a381c0c1c33eda55f2c0ecb1d918bf5ec7561a` (MIT). Its upstream support table
and README describe Windows-only automation delivered through its own Rust,
Node, CLI, and MCP packages; macOS and Linux are explicitly unsupported. No
Vrooli helper IPC, lease/session binding, or artifact packaging contract is
provided for embedding. Device Control already has a Go helper with opaque
UI Automation references, signed local admission, and platform-specific
backend selection, so introducing Terminator would add a second authority and
would not satisfy the required cross-platform adapter boundary. Re-evaluate
only when a release provides an embeddable adapter and equivalent conformance
evidence.

### D-015 — Network ADB onboarding and default-transport routing (2026-09-17)

Android TV and TV boxes are first-class ADB targets that are typically reachable
only by network address (classic TCP 5555 or Wireless Debugging/TLS), never over
USB. `OnboardNetworkADB` adopts such an endpoint directly: it validates the
endpoint, connects, confirms authorization, and derives the durable identity from
the hardware serial so the network address is never treated as the device
identity. The endpoint-bound adapter is persisted as the device's transport
strategy, matching the existing wireless-promotion machinery.

This exposed a latent routing assumption. `strategyForFlow` previously defaulted
an unselected transport for any wireless device to USB ("wireless must be
explicit"), which assumed every wireless device had a USB origin. A
network-onboarded TV has no USB base, so that default routed to the ambient base
adapter — precisely the "stale or ambient endpoint" DVC-P0-011 says to refuse.
The corrected contract: an unselected transport resolves to the device's current
governed transport; a wireless device (USB-promoted phone or network-onboarded
TV) resolves to its verified endpoint-bound strategy when one is registered, and
falls back to USB only when no wireless strategy exists. Explicit transport
selection is still honored and unknown transports are still refused. See
`TestFlowTransportResolvesWirelessToEndpointBoundStrategy`.

### Desktop ownership

Device Control owns local desktop, authenticated companion and WebRTC
sessions. Bridge verifies the trusted remote route. Web Console renders
the shared display. Consent to a selected display is separate from consent
to act, inspect fields or use the clipboard.

### D-016 — One TV, several transports (2026-11-09)

*Evidence.* A Cast TV, its Android TV Remote endpoint and its ADB endpoint appear as separate identities; the
agent session of 2026-11-07 minted a fourth ephemeral one and could not take a screenshot. The relation
candidate (same normalized host, confidence 0.72) already existed and nothing surfaced it.

*Decision.* The owner confirms the relation. The merge asserts the ADB hardware serial (`adb-serial`), keeps the
identity the owner already knows canonical, retains every transport profile across restart, and routes the ADB profile
by serial plus network endpoint (`strategyForFlow` no longer requires the identity's primary transport to be
`wireless`). Confirmation refuses when both sides report a model and the names disagree unless forced.

*Alternatives.* Auto-merge at 0.72 confidence: rejected, same-host is not same-device (bridges, containers, NAT).
One identity per host: rejected, it loses the per-transport capability honesty of D-002. A new "ADB rung" as a
separate identity kind: rejected, it recreates the second identity the owner cannot name.
*Switch cost.* Auto-confirmation would be a one-function change in `ConfirmRelation`'s caller; the merge, routing and
persistence are already transport-agnostic.

*Why the identity "vanished" (2026-11-07).* It did not: it was retained but reported `device not present on host
node local`, so `device list` hid it. Network ADB endpoints never reconnected after the host's adb server dropped
them. D-018 fixes the cause; the hidden-row presentation is now explicit through `device list --all`.

### D-017 — One-call verbs and next actions (2026-11-09)

`screenshot`, `record` and `open` wake the screen first (`--no-wake` opts out; Home is opt-in because it can change the
foreground app), download evidence to a file, and exit non-zero with `next_actions` on a gap or failure. The service-level
`Capture` keeps wake opt-in (`wake`, `home`) so flow callers see no new side effect.
*Alternatives.* Default wake inside `Capture`: rejected, an invisible actuation for programmatic callers. A single
`observe` verb with `--kind`: rejected, a TV owner searches for "screenshot" and "record".
*Switch cost.* Defaults live in `cli/domains/control/verbs.go` and the program inputs; changing one is a flag default.

### D-018 — Reconnect and name resolution (2026-11-09)

`startPromotedDiscoveries` reconnects an endpoint-bound adapter whose endpoint is absent, behind `reconnectGate` (one
attempt in flight, 60 s after a failure). Name resolution used to run a full inventory (about 7 s) per call; a unique,
available, recently observed identity (2 minutes) now resolves directly, and anything else still inventories.
*Alternatives.* Periodic background reconnect: rejected, it pings a sleeping TV forever. Longer freshness window:
rejected, stale `available` rows would route to a dropped endpoint.
*Switch cost.* Two constants (`reconnectBackoff`, `freshNameWindow`).

### D-019 — Programs bind to typed RPCs (2026-11-09)

Governed program bindings derive from `cli/manifest.json` commands with `connect-rpc` bindings. A canned flow through
`flow/run` cannot select a frame-bearing transport or wake the device, so `CaptureDevice` and `LaunchApp` were added
to `DeviceService` (single repeated response field each, so the binding has an unambiguous primary field).
*Switch cost.* Proto regeneration through the governed owner command; consumers are the two programs and the CLI manifest.

### D-020 — Close protocol (2026-11-09)

`closeState` replaces the `closing`/`uncertain` and `Stopping`/`Uncertain` boolean pairs. A completion arriving at an
uncertain pairing session is now refused (previously it could proceed with the flags in a contradictory state).

### D-021 — Gherkin specifications (2026-11-09)

`api/internal/control/features/*.feature` hold the journeys: one TV many transports, open an app, close protocol,
pairing close, reconnect gating. The runner supports Feature, Background, Scenario, Scenario Outline with Examples,
and regex steps, in about 200 lines with its own tests. *Alternative:* godog, rejected for now because a dependency
needs analyzer approval and the runner covers current needs.

### D-022 — Lifecycle provider contract (2026-11-09)

`vrooli scenario restart device-control` failed in three separate ways, found by running it:
(1) the standing carried no `fence_persistence`, so the control plane could not prove a durable fence across the
replacement; (2) an idle provider with quiescence still owed reported `drained` and `quiescence_pending` together,
which the control plane rejects; (3) `/health` returned 503 behind the closed durable fence, but the control plane waits
for a healthy replacement *before* resuming the fence, so every restart stranded the scenario with admission closed.
All three are fixed in `api/handlers/lifecycle/provider.go` with tests; a restart now completes in about 7 s.
A stranded fence was recovered by resuming it with its exact operation id, token and revision (the same Resume the
control plane issues), then verified with two further ordinary restarts.
*Alternative.* Move to the shared `packages/api-core/lifecycle` provider, which already serves health under a closed
gate: deferred, because this provider's durable (SQLite) fence and component quiescence hooks are device-control specific.

### D-023 — Hands-free unlock (2026-11-09)

*Finding.* The moto had an active, provisioned PIN profile (credential provider available, last outcome
`already_unlocked`), yet `screenshot`, `open` and `observe` reported "locked". `screen ready` only used a profile when
`--auth-profile` was passed, so no one-call verb ever unlocked. The Galaxy A03s's only active profile last failed with
`wrong_credential` and its credential version metadata is absent, so it needs one re-provision.
*Decision.* Choose (a): a profile-backed unlock inside the ready path, after a swipe attempt, selecting the newest active
profile whose last outcome is not wrong/failed/unconfigured (`auth.UnlockCandidate`). Wrong-PIN retries would burn the phone's
lockout counter, so such a profile is surfaced as a re-provision step instead. The onboarding ladder (`connect --kind android`)
has an `unattended-unlock` rung with the exact setup commands, and every locked-screen gap prints them. The PIN is only ever
piped to `auth provision`.
*Alternatives.* (b) keep-awake plus a swipe-only lock screen: rejected as the default because it weakens the phone's security
and the operator asked that lock settings stay untouched; it remains the owner's own choice. (c) both: the profile path already
covers a swipe-only screen through the dismissal step that runs first.
*Switch cost.* One selector function and one call site in `Service.Screen`.

### D-024 — One program for try-an-app (2026-11-09)

*Install* was only reachable through the verified-artifact flow step; a local APK had no one-call path. `InstallApp` reads the package identity from the APK
itself (aapt), installs through the transport that declares app lifecycle, proves it with package-state and the APK's version code, then reuses `LaunchApp` and
`Capture`. A failed install never reaches open or screenshot.
*Why programs were merged.* Adding install and check-app pushed the skill out of the top five for phone queries (recall 15/16 fell to 10/16): five device-control
leaves filled the list. Folding `observe` and `open-app` into `check-app` restored 15/16. Recall budgets leaf count, not only wording.
*TV.* The TV path of `check-app` sends no install: `app` given, open then screenshot only.
*Switch cost.* Reinstating a program is a JSON and Python file pair over existing bindings.

### D-025 — Keep inference funding explicit

Ask AI Gateway for the selected source and role. Local work stays local.
Using a personal key or Vrooli credits requires the matching consent.
An unavailable role leaves the deterministic result intact.

### D-026 — Open locally by default

Open Studio directly. No sign-in, account, link from a terminal or startup
token is required on the machine. The [operator boundary](../../api/internal/operator/local.go)
keeps identified agents and services in their scopes. Cross-site requests
cannot acquire local authority. A fresh agent starts with isolated browser
access. Personal tabs, physical devices and sensitive decisions require a
separate, explicit handoff.

### D-027 — Separate viewing from execution

A stream can reconnect or shed stale frames. Human takeover cancels pending
agent input. Returning from sleep does not repeat a command or open another
tab. A viewer may animate confirmed targets and click feedback. Decorative
cursor travel stays out of measured interaction distance.

### D-028 — Pin what the operator reviewed

A schedule or manual approval identifies the revision, surfaces and limits
it covers. Do not follow later edits under a prior approval. Check current
permissions and device availability again at dispatch. Preserve uncertainty
after interrupted writes and record skipped, unavailable and failed checks
separately.

### D-029 — Keep commercial fulfillment narrow

A completed check can find a defect. Failure to supply the promised worker
is a service failure. Bind the result, receipt, retry key and permitted
target to the buyer's order. Commerce owns collection and accounting.
A paid job has no route to the operator's devices, profile or private
workspace. See [worker isolation](../../verification/DEDICATED.md).

### D-030 — Bind maintenance to the actual desktop launch

A private per-login owner can survive an upgrade. The [helper](../../api/cmd/desktop-helper)
may wait for that login without any input permission. The [API](../../api/desktop_runtime.go)
compares each receipt with the current runtime instance and registers only
its exact launch generation for process-owner shutdown. A controller cleanup
receipt records release of desktop state. Only the launcher can confirm
process exit. An unrelated, absent or uncertain receipt must stay visible.

### D-031 — Execution substrates are declared, not assumed (2026-12-17)

*Finding.* Host support was a compile-time/runtime gate: each adapter listed
operating systems and compared them against a mutable `strategy.HostOS`, and
the emulator guest path was Linux/KVM-only with no way to express "this can run
on a trusted macOS node." That made "iOS on Linux/Windows" architecturally
impossible rather than merely unimplemented, and it hard-coded host facts — GPU,
hypervisor and evidence class — as constants.

*Decision.* An adapter declares the **execution substrates** that can host it
(`Declaration.Substrates`, for example `macos-host` or `linux-kvm`). A pure
resolver (`packages/platform-go/substrate`) matches those requirements against an
inventory of machines the operator may place work on — local, trusted fleet
nodes, and rented cloud — and returns an ordered plan: local first, remote
second, with an explicit gap when nothing satisfies the requirement. The
substrate catalogue is data (host requirements, hypervisor need, licence, cost,
evidence class), so "best substrate for this machine" is a lookup rather than a
constant.

*Invariants.* No implicit substitution: the resolver never returns a machine the
caller did not declare acceptable, and a remote or rented candidate carries the
consent a caller must obtain. No evidence upgrade: a Wine, emulated or OCR
substrate is rated at the evidence it can actually produce, and a result can
never inherit a stronger class than its substrate. This extends D-002 (probe is
truth) from a device to a machine, and D-008 (Bridge owns reach, this scenario
owns operation) from desktop to every device transport.

*Alternatives.* Hard-code a per-OS matrix of emulator capabilities: rejected, it
is the constant this replaces. Add a second resolver in Bridge: rejected, it
would duplicate authority (D-008). Silently fall back to a weaker local
substrate: rejected, it violates the "never choose a different node implicitly"
rule and would upgrade evidence.

*Migration (complete).* `SupportedHostOS`, `ResolveHostSupport`,
`WithSupportedHostOS`, `UnsupportedReason` and the host-list branch of the
requirement are removed. Every adapter declares substrates: the phone/ADB,
Android TV Remote, Cast and host-desktop adapters declare `host-native`; the iOS
adapters declare `macos-host`. The catalogue `Hosts` field and the new
`Inevitable` flag are now load-bearing: `Resolve` refuses a node whose operating
system the catalogue does not scope a substrate to, and `InevitableFor(hostOS)`
derives the substrates a machine provides without a probe (native everywhere,
plus the macOS toolchain host on macOS), so the OS-to-substrate knowledge lives
in exactly one place. The last host-OS global is gone: `strategy.HostOS` is
removed and an adapter that branches on the local operating system (the iOS
simulator enumerator, the host-desktop transport, the onboarding USB inspector)
takes `substrate.HostOS` as injected configuration, resolved once at the
composition root from `substrate.HostOSFromGOOS(runtime.GOOS)`. A non-macOS
control plane can therefore construct a macOS adapter without pretending to be
on another host, and there is no mutable package global left to gate a branch.
The Android isolated guest should still declare `linux-kvm` (and
`windows-whpx` where it becomes available) once that guest path is
substrate-driven, because conformance accepts any catalogued substrate.

*`vrooli-emulator`.* Removed from the tree. It carried forked
desktop-live-session and screen-recording code with no live consumer; the work
belongs to Device Control (operation) and `scenario-to-desktop` (delivery). The
RCL fleet-adoption budget baseline was regenerated after removal.

### D-032 — Remote device verbs use the Bridge dispatch gate (2026-12-17)

*Finding.* Placement can name a trusted node as the substrate for a device
operation, but nothing could act on that verdict: Device Control had no client
for the Bridge dispatch lane, so a "remote" candidate was advisory only. The
`interactive` proto is WebRTC signaling, not a command transport, so it is not
the lane for a device verb.

*Decision.* A device verb runs on a node through the existing Bridge dispatch
protocol — `DispatchService.DispatchJob` for `{scenario: "device-control", verb,
args}` and `RunsService.WaitRun` for the durable terminal result. Device Control
carries the client (`FleetDispatch`, wired via `Service.SetFleetDispatch`),
exposed as `device-control fleet dispatch` and `POST /api/v1/fleet/dispatch`.
Bridge owns node trust, the verb allowlist and the node's granted scopes; the
job is carried as typed tokens and never a shell string. A device-scoped verb
carries the device id and the short-lived lease token so the node fences the
operation against the lease Device Control holds, keeping Device Control the
authority for lease semantics (D-008). A remote request is refused with
`fleet_dispatch_unavailable` when dispatch is unconfigured; it is never run
locally.

*Alternatives.* Generalize the `interactive` WebRTC lane to carry device verbs:
rejected, it is a media/signaling protocol and would rebuild a command transport
that dispatch already provides. A second device-specific channel: rejected, it
would duplicate Bridge's trust and allowlist authority.

*Remaining.* Each operation (capture, actuate, flow) still runs in-process. The
transport is no longer the blocker; routing an operation to prefer a remote
candidate when placement selects one is the next step.

### D-033 — The device lease is registered with Bridge; a remote read is the reference (2026-12-17)

*Finding.* D-032 carried a device id and a lease token on a device-scoped
dispatch, and Bridge checked them against a held lease — but nothing ever
recorded that lease, and the verb Device Control sent was unqualified
(`device list`), so Bridge's manifest allowlist rejected it. The remote lane was
therefore unreachable: a device-scoped verb could never be authorized, and a
node-scoped inventory verb could never be admitted.

*Decision.* Three rules close the contract.

1. **Qualified verbs.** A dispatched verb is the Bridge manifest vocabulary,
   `device-control <command>`. Device Control normalizes any caller form to it
   (`qualifyDeviceVerb`); the node strips exactly one leading scenario token and
   runs its own CLI. A verb is device-scoped unless the dispatch manifest
   declares it node-scoped.

2. **Node-scoped verbs are declared, not inferred.** A device-control verb that
   reads a node's device inventory without targeting one device
   (`device-control device list`) is listed in the dispatch manifest's
   `node_scoped` set, so it is exempt from the lease gate. Every other
   device-control verb is device-scoped by default, so a new verb can never
   silently run against hardware without a lease. A node-scoped verb is still
   gated by the manifest allowlist and the node's granted scopes.

3. **Device Control registers the reach record.** Bridge stores only a
   short-lived reach record; Device Control remains the authority for lease
   semantics (D-008). Before a device-scoped dispatch, Device Control validates
   the lease it holds, records the device's cross-node reach key with Bridge
   (`DispatchService.HoldDeviceLease`), dispatches, and releases the record
   (`ReleaseDeviceLease`) as soon as the dispatch returns. A released or expired
   token can never authorize a later dispatch. A device-scoped remote verb with
   no reach registrar is refused rather than dispatched unauthorized.

*Identity.* A device's cross-node reach key is its Bridge device id when it is
Bridge-attached, else its local id. The node resolves the device by its stable
serial (its ADB serial, else its Bridge id), passed as the verb's positional.
This is the identity handshake: the control plane and the node may name the same
hardware differently, and the serial is the shared identity.

*Reference.* `Service.RemoteDeviceState` is the first operation routed by
placement rather than run in-process: a device reachable only through a trusted
node is read there, under the lease Device Control holds, and the node's JSON
state is decoded. It is read-only and moves no bytes — bounded structured text
rides the run's output. `device-control device state <id>` routes automatically
through the same path (acquiring a short observation lease); `device-control
fleet device-state` and `POST /api/v1/fleet/device-state` expose it explicitly
with a caller-supplied lease.

Screenshot capture routes automatically. `Service.Capture` detects a routable
remote device, acquires a short observation lease, dispatches `device
screenshot` to the host node — the dispatch manifest declares the verb's `--out`
artifact, so the node uploads the PNG under its run — fetches the produced bytes
by reference, and persists them as local evidence. The existing screenshot CLI
and evidence-download surface therefore work unchanged on a remote device.
Routing requires a configured Bridge dispatch and a stable cross-node identity
(a serial or Bridge id); otherwise the honest capability gap is kept rather than
a guess.

*Alternatives.* Key the lease on the verb prefix alone without a node-scoped
set: rejected, the inventory verb has no device and could never be admitted.
Key the lease on the presence of a `device_id`: rejected, a caller could put the
device in the verb's args and bypass the lease gate. Store the lease only in
Device Control: rejected, the node runs the verb and Bridge must gate the reach
before any node is contacted.

*Remaining.* Screen recording follows the same artifact path as screenshot.
Actuation is gated on a node-lease contract: the node's `device actuate`
requires a lease valid on the node, so routing an input needs Device Control to
establish a node-side lease first — the next design step. A produced artifact's
bytes are fetched from Bridge by their reference (`GetRunArtifact`); the node
uploads a produced artifact to Bridge under its run.

### D-034 — Remote actuation needs a node-side lease, verified against Bridge (2026-12-17)

*Finding.* A screenshot and a state read route to a device's host node because
the node's CLI executes them without a local lease. Actuation is different: the
node's `device actuate <serial> --lease <token>` requires a lease the node's own
device-control holds, and the control plane's lease (which Bridge admits a
dispatch against) is not that lease. So a routed input would be rejected at the
node. Recording and screenshots are unaffected because neither requires a node
lease to execute.

*Decision.* The node verifies a dispatched device-scoped lease against Bridge's
short-lived reach record rather than expecting a local session. Concretely:
Device Control already registers the lease with Bridge (`HoldDeviceLease`) before
a device-scoped dispatch; Bridge gains a narrow read (`GetDeviceLease`) that
answers whether a token is currently held for a device; and the node's
device-control accepts, for an actuation dispatched with a device id and lease
token, a token Bridge confirms is held. A locally invoked actuation (no dispatch)
still requires a session the node itself holds, so operator leases keep their
current semantics. The node never trusts an unverifiable assertion: it asks
Bridge, the same authority that admitted the dispatch.

*Alternatives.* Have the control plane dispatch a `session adopt` verb to the
node before each actuation: rejected, it is a two-step dance with its own race
and teardown, and it would need a node-scoped adoption verb that could register
an arbitrary token. Inject the lease token into the node job's environment and
trust it: rejected, it lets the node execute an unverifiable assertion. Relax the
node's lease requirement for any dispatched verb unconditionally: rejected, it
removes the fence entirely.

*Implemented.* `GetDeviceLease` reads Bridge's reach record (owner-gated), and
the node's `ActuateDevice` consults it. A token Bridge does not confirm keeps the
ordinary lease error; a token Bridge confirms held authorizes the operation — the
node asks Bridge rather than trusting the assertion, then applies the input under
its own short-lived, bounded session (`routedActuationTTL`). That keeps this
scenario the authority for its own lease semantics (D-008) while Bridge stays the
authority for reach, so the node never acts on an unverifiable assertion and a
released or expired token can never authorize a later effect. Screen recording
routes through the artifact path (D-033). The identity handshake for actuation is
the same serial-or-Bridge-id rule as capture.


### D-035 — Routing, host components, actions and failures are one typed contract (2026-12-22)

*Finding.* Transport choice was still split between Go control branches, the UI
(`acceptsAndroidKey` checked a strategy id) and prose. Host tool readiness
listed names and paths but not platform artifacts, license, health probes or
guided actions; onboarding action ids had no shared spec; capture recovery
searched error message text for `locked` and `screen state is off`.

*Decision.* Put the shared contracts in `api/strategy`:

- `PlanRoute` is a pure, data-driven planner over declared profiles,
  capabilities, input steps, properties, operations and health. It returns
  ordered candidates with `status`, `reason`, `next_action`, `basis` and
  `state_class`, selects the first available (state-bearing first for
  stateful operations), and refuses to substitute a different transport for an
  unavailable pin. `DeviceSurface.RoutePlans`, `GET /api/v1/devices/{id}/routes`
  and the `device routes` CLI expose it; direct actuation uses the same planner.
- `Component` and `ComponentRequirement` declare host tools with per-OS/arch
  artifacts, license/notice, health probe and install/repair/verify actions.
  Profiles attach requirements; `GET /api/v1/components` resolves them for
  this host with consumers and guided next action; `?verify=1` runs the bounded
  health probe. Unpinned artifacts are reported unpinned, never verified.
- `ActionSpec` is the single catalog for onboarding and component actions;
  rungs carry both `action_id` and `action_spec`.
- `FailureError` + `Chapter.FailureCode` replace prose parsing in capture
  recovery for locked and screen-off failures.

*Alternatives.* Keep per-operation branch selection in control and UI:
rejected, it is the drift source that made offered actions disagree with what
the server accepts. Add a second device-specific action manifest: rejected,
the component catalog and onboarding must read one table. Guess bundle
digests in source: rejected, an unverified hash is worse than an honest
`pinned: false`; the release stager records reviewed digests and notices.

*Remaining.* Replacing the remaining strategy-id/role checks in legacy
control paths, projecting route plans directly into the browser surface list
instead of transport capability maps, and carrying `failure_code` over the
Connect proto chapter projection. Pinning real per-platform artifact digests is
now a mechanism ([D-036](#d-036--the-host-tool-bundle-is-staged-from-one-declared-catalog-2026-12-22));
`adb` is pinned for the four supported platforms, and the media tools await a
reviewed redistributable build.

### D-036 — The host-tool bundle is staged from one declared catalog (2026-12-22)

*Finding.* The desktop bundle's host tools were staged by a script that read
only the tool *names* from the service manifest and copied a flat directory. It
knew nothing about the per-platform artifacts the API already declares in
`strategy.Component` (`ComponentForHost`, license, sidecar files), so the
declared catalog and the stager were two sources of truth: the catalog could
name a Windows artifact while the stager copied whatever files happened to be
present, Windows `adb.exe` never brought its sidecar DLLs, an undeclared
platform was staged silently, and nothing was pinned or verified.

*Decision.* Make the component catalog the single data source and read it from
both languages:

- `strategy/components.go` becomes a thin reader of
  `api/strategy/components.catalog.json` (`go:embed`); the component content is
  data, not Go literals.
- `bundle/stage-host-tools.mjs` reads the same JSON and stages one target
  platform: it selects the declared artifact (`artifactFor`, exact then
  wildcard), copies the declared files (including the Windows `adb.exe`
  sidecars), appends the platform executable suffix for the platform-agnostic
  media tools exactly as the resolver does, and refuses an undeclared platform
  instead of guessing a binary.
- `release.json` records the platform, per-file SHA-256 and size, executable
  name, source, archive and license notice.
- The reviewed lock is the authority on what a **release** ships.
  `make host-tools-freeze` records the provisioned bytes the operator reviewed
  into `bundle/host-tools.lock.json`; `make host-tools-release` stages *exactly*
  the tools the lock pinned, refuses any byte it has not seen, and leaves every
  other declared tool host-provided (named in `release.json` under
  `host_provided`). An unreviewed binary is therefore never shipped, and a tool
  is bundled only once its bytes are reviewed.
- The `adb` artifacts are pinned per platform from the official Android
  Platform-Tools r37.0.3 (publisher SHA-1 verified at download; archive SHA-256
  and size declared in the catalog; the macOS binary is a universal x86_64/arm64
  Mach-O). The committed lock pins `adb` for `linux-amd64`, `macos-amd64`,
  `macos-arm64` and `windows-amd64`. `ffmpeg`/`ffprobe` are `host-package` and
  stay host-provided until a reviewed redistributable build is frozen into the
  lock.
- Guards keep the three declarations equal: the Go guard (manifest ↔
  `hosttools.Tools()` ↔ catalog) and a Node guard (catalog ↔ manifest).

*Alternatives.* Have the stager shell out to Go to read the catalog: rejected,
it couples staging to an API-module build and hides the data from review; the
JSON embed is readable, diffable and language-neutral. Add per-platform URLs
and invented digests for ffmpeg/ffprobe now: rejected, an unverified hash is
worse than an honest `pinned: false`. Acquire the archives inside the stager:
rejected, acquisition belongs to the governed resource owner and would pull a
network and archive decoder into the bundle build.

*Remaining.* A reviewed redistributable `ffmpeg`/`ffprobe` build to bundle the
media tools, and on-target runtime qualification of the reviewed `adb` on macOS
and Windows (the bytes are pinned and stage by the same path).


### D-037 — Transport topology is declared and typed failures cross the proto boundary (2026-12-22)

*Finding.* Profiles named device classes and discovery scopes but not the
protocol kind or the roles a transport contributes. Control still identified
TVs and Android routes through strategy ids and model regexes, and stored
records had no class to persist. The typed failure code added in D-035 existed
only in internal/REST JSON; Connect `Chapter` and `CaptureDeviceResponse`
still carried only `failure_class`, forcing Connect clients back to prose.

*Decision.* Add the closed `TransportKind` and `TransportRole` vocabularies to
`strategy.Profile`, declare both on every shipped adapter profile (guarded by
`strategy/registry`), set `DeviceClass` from adapters that can establish it,
and persist `transport_kind`/`device_class` on `strategy.Device`,
`strategy.DeviceTransport`, `devices.Record`, and the control `Device` view.
`native_surface`, `device_display`, `device_targets`, `device_target_prepare`
and remote-controller selection read declared class/kind/roles; legacy
strategy-id/model fallback is centralized in `strategy.LegacyTransportKind` and
`legacyMediaClass` only for retained pre-field records. Carry
`failure_code` through `flows.v1.Chapter` and
`devices.v1.CaptureDeviceResponse` and their Connect handlers.

*Alternatives.* Keep adding strategy-id conditions per presentation site:
rejected, that is the drift D-035 identified. Derive class from model names in
control: rejected; the adapter owns its identity hint and persists it once.
Add an untyped map to the proto: rejected, the failure code is a stable
contract and belongs as a field.

*Remaining.* A few legacy protocol-specific validation/identity seams (ADB
package/key syntax, wireless recovery, Cast claim retention) still name their
strategy; they are protocol semantics rather than general routing and can be
moved behind adapter methods as those boundaries are refactored. Real device
qualification of the declared classes on physical Android TV/phone targets is
still required.


### D-038 — Live display probes are bounded per interval without weakening route checks (2026-12-22)

*Finding.* `WatchDeviceTargetFrames` ran `dumpsys` power/window/policy probes for
every delivered frame (up to 30 wireless ADB shell round trips per second) and
on a 500 ms idle timer; `WatchDeviceTargetH264Pictures` repeated them per
picture batch. That competes directly with `screenrecord` on the same TV.

*Decision.* Keep route, attachment, binding and lease checks on every frame and
every idle refresh, but cache only the expensive display/power/geometry probe
for at most one second (`cachedDisplayGuard` in
`internal/control/device_target_live.go`). A failed probe is never cached, so a
locked, sleeping, changed-geometry or unreachable display ends the stream on
the next check rather than serving stale pixels. Input authority checks keep
their own fresh read and never use the viewer cache.

*Alternatives.* Keep probing every frame: rejected for wireless TV bandwidth
and CPU. Cache the whole guard including route/attachment: rejected because a
route change or revoked attachment must end the stream immediately. Use a
global display cache: rejected; the cache is scoped to one stream and one
verified display snapshot.

*Remaining.* Qualify measured ADB calls per frame plus playback impact on the
physical TV. The one-transaction display probe implementation landed in D-056.

### D-039 — Desktop applications report focus and window facts without guessing (2026-12-22)

*Finding.* `desktop applications` returned only opaque IDs, names and process
IDs. An agent asked to work on a desktop could not tell which app was focused,
where its window was, whether it was minimized, or where a backend knew its
storage lived — while Android's `device applications` already reported the
foreground package and a declared data directory focused-first.

*Decision.* Extend the desktop `Application` message with `optional bool focused`,
`optional bool minimized`, `DesktopBounds bounds` and `repeated string data_dirs`.
Absent presence means unknown, never false or empty. `DesktopController.Applications`
validates bounds (`DesktopBounds.Valid`) and absolute clean bounded data paths,
and sorts focused-first then by name. Windows UIAutomation reports foreground
window identity, `WindowVisualState.Minimized`, and the bounding rectangle;
macOS System Events reports `frontmost`, `AXMinimized` when available, and the
first window's position/size; the Linux AT-SPI backend reads bounded window
children for bounds and active/focused/iconified state within a small budget,
leaving facts unknown when the bus does not provide them (or the budget expires).
The wire keeps presence intact so a caller can distinguish unknown from false.

*Alternatives.* Fill unknown booleans with `false`: rejected, that claims an
unfocused app when the backend merely could not say. Guess `~/.config/<name>`
storage paths from the display name: rejected, a guessed path is worse than
an honest absent one. Add desktop-specific fields to the device inventory
proto: rejected; desktop owners already speak the desktop catalog protocol,
and the same optional shape can be filled by any future backend.

*Remaining.* No desktop backend populates `data_dirs` yet (desktop apps do not
expose a declared storage root; reading app data remains a separate governed
operation). The Linux AT-SPI path was live-qualified on GNOME Wayland: focus
and minimized state arrived for accessible apps, and a direct live probe
confirmed window bounds after fixing `Component.GetExtents` to send its
required `uint32` coordinate type (Godbus rejects the previous `int32`, so
live bounds were always refused). The `active`/`focused` window's bounds are
preferred when an app exposes several top-level windows. The Windows and macOS
UI Automation/System Events scripts still need fixture and physical
qualification on their target hosts. A quiet-tree restart subsequently loaded
the final helper build and re-qualified the complete live catalog on GNOME
Wayland: `desktop applications` returned `focused`/`minimized`, `bounds`
(e.g. Chrome 1920x1048, Codex x=1113 y=-62 1128x2065) and resolved catalog
`data_dirs` for Chrome, Codex and GNOME Files.

### D-040 — Guidance is declared per transport and returned when a caller selects one (2026-12-22)

*Finding.* The main skill listed every transport's commands and the capability
read answered what a transport could do but not where to read how to use it.
The operator asked that an agent get the relevant documentation when it commits
to a tool (for example a desktop), rather than carrying every transport's manual
in one prompt. Documentation paths in code would be another ad-hoc mapping.

*Decision.* Add `Guidance []GuidanceRef` to `strategy.Profile` with a closed
kind vocabulary (`guide`, `reference`, `skill`) and a scenario-relative path.
Every shipped adapter declares at least one referenced file (guarded by
`strategy/registry`, which also asserts each path exists). `ValidateProfile`
requires bounded titles, known kinds, clean relative non-escaping paths and
unique paths. `TransportSurface` and `TransportObservation` carry the
transport's own `guidance`; `DeviceSurface` also exposes the deduplicated union
as `references`. The existing strategy list already serializes `profile`, so
the same declaration reaches programs without another endpoint.

*Alternatives.* List all commands and guides in `SKILL.md`: rejected, it grows
with every transport and overloads the common case. Attach guidance only to
errors: rejected, it would not help a successful first call choose the right
workflow. Hardcode a docs map in the control plane: rejected, the adapter owns
its own usage documentation, and the registry guard keeps the pointer honest.

*Remaining.* Guidance is returned at selection time (`device surface`,
`device observations`, `strategies`) rather than injected into the first
effectful response per caller identity; a mid-session "first action" push still
needs a caller-scoped guidance ledger if the operator wants that guarantee.
The referenced guides themselves are static files, not localized per device
model or scoped by permission profile.


### D-041 — Workspace control uses optional interfaces and Android owns a private ADB daemon (2026-12-22)

*Finding.* Control still asserted `*androidadb.Adapter` for display/input/live
paths and the operator's ambient ADB server on port 5037, sharing `~/.android`.
Windows helpers could also flash console windows.

*Decision.* Move workspace types/errors into `strategy` and implement small
optional interfaces (`WorkspaceScoper`, `DisplayReader`, `TVDisplayReader`,
`WorkspaceH264Capturer`, `WorkspaceLiveCapturer`, `WorkspaceIdentityVerifier`,
`InventoryEndpointScoper`, `ObservedDeviceScoper`, `LeaseEffectPreparer`)
structurally in `androidadb`. Registry defaults to `DEVICE_CONTROL_ADB_SERVER_MODE=private`
with a loopback per-process daemon port, owner-only `ANDROID_USER_HOME`, reverse
TCP awareness and cleanup on exit; explicit ADB env overrides or `shared` mode
preserve the operator daemon. `hosttools.HideWindow` hides Windows helper
consoles.

*Alternatives.* Keep concrete adapter switches: rejected, future transports
would add branches and could not be tested standalone. Always use port 5037:
rejected for conflict with Android Studio and shared keys.

### D-042 — LAN discovery and pairing use typed discovery contracts (2026-12-22)

*Finding.* `DiscoverLAN` iterated hardcoded strategy ids and concrete
`androidtvremote.Device`/`googlecast.Device` structs, and pairing/receiver
selection asserted concrete adapter types.

*Decision.* Add `strategy.DiscoveredTarget`, `ServiceDiscoverer`,
`PairingTargetScoper`, `PairingAvailability`, `ReceiverTargetScoper` and
`PairingCertificateStore`. Android TV Remote and Cast expose
`DiscoveredServiceTypes`/`DiscoverTargets`, pair/receiver scoping and
service types from the adapter. `DiscoverLAN` iterates registered
`ServiceDiscoverer`s and validates filters against their declared service
types; pairing finds the matching adapter/target without concrete discovery
types. A non-ADB fake discovery contract test guards the boundary.

*Alternatives.* Keep a strategy-id switch in control: rejected, a new TV
vendor would require editing discovery and pairing. Keep concrete device
structs in public strategy interfaces: rejected, it recreates cross-package
coupling.

### D-043 — Live capture uses an adaptive declared profile (2026-12-22)

*Finding.* Capture mode/size/bitrate was hardcoded by SDK/transport flags
(`framed` vs `h264`, 480/640, 3 Mbps) with no remembered measurement or
degraded reporting.

*Decision.* Add `strategy.CaptureProfile` catalog
(`h264-1080`, `h264-720`, `framed-720`, `framed-640`, `framed-480`) and pure
`PlanCaptureProfile` selection with route defaults, remembered healthy profile
and fallback step-down on failures, dropped pictures, low fps or byte-rate
pressure. Expose the catalog at `GET /api/v1/operations` (`capture_profiles`).
`androidadb` keeps a shared per-device memory across scopes, applies the
selected size/bitrate/quality to framed/H.264 capture, and records measured
outcomes so later viewers adapt rather than repeating a bad first choice.

*Alternatives.* Keep static SDK heuristics: rejected, a slow or failing profile
was retried forever. Persist every measurement to SQLite: rejected for now;
the in-memory per-device memory is enough for adaptive selection and avoids a
schema/migration for ephemeral viewer telemetry.

*Remaining.* Qualify the adaptive profiles against real TV playback and
wireless throughput. The selected profile/measurement is now reported on the
device surface (D-056) as soon as a live capture records one.

### D-041 — Known-app storage locations come from one declared catalog (2026-12-22)

*Finding.* Desktop `data_dirs` existed on the wire but no backend populated it.
Guessing `~/.config/<display name>` from an app label would report false
locations, while the operator's ask was for the persistence locations of apps
we already know ("for all of the apps that are under our control, we know
exactly where the databases and other persistent storage are"). Android already
reports a declared `/data/data/<package>` root; desktop had no equivalent.

*Decision.* Add `api/internal/appstorage`, embedding
`catalog.json` — a validated list of known applications with name aliases,
executable basenames and per-platform (`linux`/`darwin`/`windows`) directory
templates (`~/...` or environment-variable paths). `Locations` matches by
display-name alias or executable basename and returns only expanded, clean,
existing directories on the helper host; `LocationsForProcess` adds the Linux
`/proc/<pid>/exe` hint. The Linux AT-SPI and Windows/macOS host backends fill
`DesktopApplication.DataDirs` from it. The catalog is validated (version, unique
ids, closed platforms, clean absolute templates, no parent segments), and paths
are reported, never read.

*Alternatives.* Derive directories from the app's display name: rejected for
false positives. Glob `~/.config/*` and guess ownership: rejected, it reports
other apps' data as this app's. Let the UI/operator pass paths per query:
rejected; that makes every caller re-invent the same knowledge and weakens the
audit of what was reported.

*Remaining.* The embedded catalog seeds common apps only (Chrome, Firefox, VS
Code, Codex, GNOME Files); operators can now augment it through D-042. Reading
or writing a reported app's database contents remains a separate governed
operation.

### D-042 — Operators overlay the storage catalog through one injected resolver (2026-12-22)

*Finding.* D-041's embedded catalog only covered seeded apps; an operator
controlling an app it does not know had no way to declare its storage roots
without editing repository code. A package-global overlay loader would also
reintroduce the mutable-global pattern the topology refactor removed.

*Decision.* Add `appstorage.Resolver` (zero value = embedded catalog, constructed
by `LoadResolver`). `DEVICE_CONTROL_APP_STORAGE_CATALOG` names an optional
strict version 1 overlay file (regular, ≤256 KiB); `LoadResolver` validates it,
merges entries by `id` (overlay replaces the same id, new ids append),
and fails closed on an unreadable or malformed overlay. The desktop helper loads
the overlay once at startup and injects the resolver into the AT-SPI semantic
backend and (via `SetStorageResolver`) the Windows/macOS host backend. The
manifest declares the variable as empty by default. `Locations` remains the
embedded-catalog convenience for callers with no operator configuration.

*Alternatives.* Read the overlay inside every `Locations` call: rejected, I/O
and environment dependence inside a pure resolver. Silently ignore a malformed
overlay: rejected; the operator's intent would vanish without a signal. Merge
per-field instead of per-id: rejected, an overlay could not remove a wrong seed
alias; replacing the whole entry is predictable and testable.

*Remaining.* The overlay is read at helper startup (restart to apply) and is not
exposed through Studio; a queryable catalog read and live reload are follow-ups.
Content read/write of matched app data stays a governed operation.

### D-043 — Desktop app-data is a bounded metadata listing, not a content reader (2026-12-22)

*Finding.* `desktop applications` can report declared storage roots, but an
agent asked to read an app's state still had no way to find which databases
exist inside them without shelling out. Returning file contents would need its
own redaction, size and audit policy; a directory listing is enough to identify
the database files and their sizes.

*Decision.* Add `AppData` to the helper, owner and account desktop services
(`desktop app-data` in the CLI). It reuses the retained `application_id` +
`application_revision` and observation lease; `path` is a validated clean
relative path; `limit` defaults to 50 and is capped at 200. The duplicated
filesystem logic lives in `internal/appdata.List`, which resolves each declared
root, rejects traversal/absolute paths, skips symlinks resolving outside the
root and returns name, resolved absolute path, directory flag, size, mtime and
a `sqlite` flag for regular files whose first 16 bytes are the SQLite header.
The session controller rechecks authority and admission around the call and
validates every returned entry. File contents are never returned.

*Alternatives.* Read file bytes directly: rejected for this step; content
needs an explicit redaction/secret policy and bounded encoding. Let the agent
run the helper's shell: rejected, the protocol has no shell and adding one
would bypass admission. Run SQL on databases: rejected until content access
has its own audited surface.

*Remaining.* Content/SQL reads and writes remain a separate governed operation.
The listing is currently desktop-only; Android app storage has declared
`/data/data/<package>` roots but no equivalent listing yet. Live qualification
on the GNOME Wayland helper passed: Chrome `Default` returned a bounded
truncated listing marking real SQLite databases (`History`, `Cookies`, …).


### D-044 — Cast and Android TV Remote wire envelopes use generated protobuf codecs (2026-12-22)

*Finding.* Both TV companion transports hand-built and scanned protobuf wire
bytes with `protowire`; Cast also walked status JSON as `map[string]any`. The
wire worked, but every protocol change risked silent field drift and the codec
had no shared schema.

*Decision.* Add `device-control/v1/wire/cast_wire.proto` and
`androidtvremote_wire.proto` under the governed proto package and generate Go
types with the owned protogen pipeline. Production codecs now use
`proto.Marshal`/`proto.Unmarshal` and typed Cast JSON payload/status structs;
Android TV Remote frame varints use `encoding/binary`. Wire-shape tests remain
byte-level regression fixtures, and guard tests forbid `protowire` or
`map[string]any` in the production wire files.

*Alternatives.* Keep hand-written `protowire` builders: rejected, field-number
drift and duplicated defaults are the debt being removed. Replace fixtures with
unit tests that only call constructors: rejected, explicit byte fixtures catch
wire-compatibility changes.

*Remaining.* Upstream vendor protocol definitions should be pinned when a
stable source is selected; the generated schemas are a locally owned mirror of
the protocol fields in use. Receiver device-auth duplicate-field rejection is
now enforced by generated decoding/presence checks and can be tightened with a
generated validation layer if the protocol grows.


### D-045 — mDNS sockets are platform-specific with actionable diagnostics (2026-12-22)

*Finding.* Only Linux had an explicit multicast socket implementation; macOS
and Windows used generic `net.ListenMulticastUDP`, and a failed browse reported
only a socket error with no platform recovery step.

*Decision.* Add explicit `listen_darwin.go` (`SO_REUSEADDR` + `SO_REUSEPORT`
to coexist with mDNSResponder) and `listen_windows.go` (address reuse plus
Windows firewall classification), with generic fallback only for remaining
OSes. Add `mdns.Diagnose(err) -> Diagnostic{code, reason, next_action}` with
platform-specific macOS Local Network and Windows firewall guidance. Device
Control appends the diagnostic next action to degraded discovery errors, and
the onboarding multicast action now names both OS permission paths plus manual
endpoint fallback. Cross-compiled Darwin and Windows packages and tested the
diagnostic path.

*Alternatives.* Keep generic sockets: rejected, macOS cannot reliably share
5353 and Windows failures are opaque. Return raw socket errors: rejected,
operators need the exact OS permission/firewall path.

*Remaining.* Native CI runners and live macOS/Windows multicast qualification
are still required; manual IP onboarding remains the fallback until then.

### D-044 — Bounded read-only app-data file prefix (2026-12-22)

*Finding.* D-043 made the database files discoverable but still left an agent
unable to read a small state file (JSON preferences, plist, a SQLite header
prefix) without shelling out. Full content access needs bounds so a single call
cannot exfiltrate a large file or escape the declared root.

*Decision.* Add `AppDataRead` to the helper, owner and account desktop services
and `device-control desktop app-data-read` (manifest + primitive evidence
regenerated). `appdata.ReadFile` requires a non-empty clean relative path,
resolves the target inside each declared root, refuses directories and symlinks
whose resolved target is outside the root, and reads at most `max_bytes`
(default 64 KiB, capped at 256 KiB), returning resolved path, size and
`truncated`. The session controller requires the current observation lease and
retained application revision, rechecks admission/authority around the call and
validates the returned path and byte bound. The AT-SPI and host backends use the
same retained per-app data roots as the listing.

*Alternatives.* Allow arbitrary-length reads: rejected, unbounded exfiltration.
Return text only: rejected, database headers and binary state must survive
unchanged. Run SQL queries: still rejected; query semantics, row limits and
redaction need their own contract.

*Remaining.* SQLite query access and writes remain separate governed operations;
Android storage listing/read parity is still open. Live verification passed on
the restarted GNOME Wayland helper: Chrome `Default/Preferences` with
`max_bytes=128` returned exactly 128 decoded bytes with the 418702-byte size and
`truncated: true`.

### D-046 — Studio surfaces host-tool readiness and renders the declared action guide (2026-12-22)

*Finding.* The API and CLI could resolve declared host components and list
their install/repair/verify actions, but Studio did not show them. The
onboarding checklist also ignored the server's `action_spec` and kept its own
prose table, so host-tool guidance could drift between surfaces.

*Decision.* Add a `HostComponents` Studio panel backed by
`GET /api/v1/components`, in Settings → Health and after a TV discovery scan.
It shows each component's resolved source/path, required transports, health
result after **Check tools**, and the server's `ActionSpec` for a missing or
failed tool. `HostChecks` now reads `rung.action_spec` first, falling back to
translated labels only for the identifier. An explicit verify invalidates the
host-tool resolution cache before probing so a repaired or updated tool is
observed immediately. ADB install/update/repair action specs are marked not
auto-runnable because the runtime currently guides them rather than executing
them.

*Alternatives.* Mirror component guidance in the UI: rejected, it would drift
from the catalog. Claim all install/repair steps auto-run: rejected, only the
health probe is executable in-process today.

*Remaining.* Native CI and live macOS/Windows bundle qualification; an
app-managed downloader for components intentionally not redistributed in the
bundle.

### D-047 — Android TV power guard uses a generated schema for the platform dump (2026-12-22)

*Finding.* The Android TV fast display guard still scanned
`dumpsys power --proto` with hand-written `protowire` code, the last production
`protowire` parser in the scenario.

*Decision.* Add the bounded `AndroidPowerDump` schema under
`device-control/v1/wire/android_power_wire.proto` with the four platform field
numbers used by the guard. The parser decodes with `proto.Unmarshal` and keeps
explicit presence checks for omitted false booleans; unknown platform fields
are ignored and malformed input falls back to the text guard. A guard test
forbids production `protowire` in the Android ADB package.

*Alternatives.* Keep scanning the platform dump manually: rejected, the field
numbers and types stay hidden in code. Import the full Android proto surface:
rejected, it adds a large vendor dependency for four scalar fields and still
needs a cross-version fallback.

*Remaining.* Duplicate scalar field rejection relies on generated protobuf
semantics (last field wins) instead of a custom duplicate scanner; real
PowerManagerService dumps do not repeat these fields, and malformed/missing
fields still fall back safely.

### D-047 — Android app-data parity through run-as (2026-12-22)

*Finding.* Android reported each package's declared `/data/data/<package>`
storage root but gave an agent no governed way to list or read inside it; a
manual `adb shell run-as` call bypassed the scenario's bounds and error
contract.

*Decision.* Add `strategy.AppDataInspector` (`InspectAppData`,
`ReadAppDataFile`), implemented by `android-adb` using `adb shell run-as` with
a fixed shell script for listings (`stat -c` rows, bounded by `head -n limit+1`)
and a bounded regular-file read (`stat` for size/type plus `head -c
max_bytes+1`). Relative paths are clean and restricted to shell-safe segments;
traversal and symlinks are refused. `device app-data` and `device app-data-file`
(GET package-scoped endpoints) expose them, with the CLI/endpoint registry
updated. `run-as` only works for packages the platform permits (debuggable or
shell-owned); the refusal is returned with the package name and the run-as
requirement rather than as an empty listing.

*Alternatives.* Run arbitrary `su`/root commands: rejected, requires root.
Infer listings from `ls -l` text: rejected, locale/format variance. Return
plain bytes only: rejected, metadata/truncation are part of the contract.

*Remaining.* On-device structured SQLite query and writes for Android remain
separate governed operations; live qualification on a debuggable package is
recorded in the progress log.

### D-046 — Bounded read-only SQLite query for desktop app data (2026-12-22)

*Finding.* D-043/D-044 made SQLite files discoverable and let a caller read a
byte prefix, but a state query ("what rows are in this table") still required
shelling out or parsing SQLite pages.

*Decision.* Add `appdata.QuerySQLite` and the desktop `AppDataQuery` helper,
owner and account RPCs plus `device-control desktop app-data-query`. The
backend resolves the file with the same root/symlink guards as `ReadFile`,
requires the SQLite header, opens the database with `mode=ro` and `_pragma=
query_only(ON)`/`busy_timeout`/`trusted_schema(OFF)`, and validates the query
before execution: one statement, first keyword `SELECT` or `WITH`, no write or
schema/file directives, comments/literals skipped, optional trailing semicolon
only. Results are bounded by `max_rows` (default 50, max 200) and `max_bytes`
(default 64 KiB, max 256 KiB), truncating at a row boundary and failing loudly
when a single row exceeds the byte cap; BLOB cells come back as base64 strings.
The controller requires the active observation lease and retained application
revision and validates the returned path, columns and row shape; the AT-SPI and
Windows/macOS host backends share their retained per-app roots.

*Alternatives.* Allow arbitrary SQL: rejected, writes and `ATTACH`/`PRAGMA`
could escape the root or corrupt app state. Return raw SQLite rows
positionally without columns: rejected, unreadable to callers. Open the live
database in-place without read-only mode: rejected, the scenario must never
mutate an app's database.

*Remaining.* Writes and multi-statement/transactional scripts remain separate
governed operations; live verification is recorded in the progress log.

### D-049 — Private ADB daemon starts locally with -P (2026-12-22)

*Finding.* Live qualification of Android app-data exposed two real defects:
the app-owned private ADB runner passed `-H 127.0.0.1 -P <port>`, which adb
treats as a remote host and refuses to start ("cannot start server on remote
host", exit status 1), and app-data selection picked the first transport
adapter (a stale `usb` profile bound to the hardware serial) instead of the
live `wireless` endpoint.

*Decision.* Drop `-H` for the app-owned private daemon and use only `-P <port>`;
`-H` remains for SDK-owned isolated guests that are already running. Order
transport inspectors available-first and try each until one succeeds, so a
stale restored transport cannot mask a live wireless endpoint. Verified the
private daemon enumerates the connected Moto G7 and the Android app-data
endpoints then list/read `com.vrooli.generated.app` through `run-as`.

*Alternatives.* Keep `-H` and require a pre-started private daemon: rejected,
the default path must work without operator setup. Only use the first
transport: rejected, composed identities can have stale restored profiles
alongside a live endpoint.

### D-048 — First-action guidance delivery on live streams (2026-12-22)

*Finding.* Declared guidance was queryable on `device surface` and
`device observations`, but an agent that went straight to live observation
received no transport-specific pointers unless it also called one of those
reads.

*Decision.* When a caller starts `device follow`, `StreamObservations` computes
the declared guidance of only the transports serving the selected modalities
and publishes one `guidance` event (`modality=guidance`, `kind=guidance`, data
`{references:[...]}`) before any snapshot or gap event. The event is scoped to
that stream/caller; streams without declared guidance emit no extra event.
This follows the "first action on a device earns its reference pointers"
principle without dumping all transport docs.

*Alternatives.* Attach references to every snapshot: rejected, noisy and
repeated. Send all adapters' guidance at session start: rejected, violates the
choose-your-path guidance model.

### D-050 — Queryable, live-reloaded app storage catalog (2026-12-22)

*Finding.* The operator overlay from D-042 was read only once at helper startup
and the merged catalog could not be queried from the API or Studio, so
operators had no way to verify which declarations were active and had to
restart the scenario to pick up a change.

*Decision.* Make `appstorage.Resolver` share pointer state across copies and
check the overlay file signature on every `Snapshot`, `Catalog`, `Locations`
and `LocationsForProcess` read. A changed valid overlay reloads and advances
`generation`; a malformed, missing, non-regular or oversized overlay fails
closed (no locations resolved) and exposes the error until corrected. Add
`Snapshot` metadata (`catalog`, `source`, `overlay_path`, `generation`,
`loaded_at`, `error`), `GET /api/v1/app-storage/catalog`, CLI
`device-control strategy storage-catalog`, and a Studio Settings → Diagnostics
panel that lists declarations and refreshes the read. The API caches a resolver
per overlay path and retries loading when a previously invalid path is fixed.

*Alternatives.* Re-read the overlay only on process restart: rejected, that is
the gap being removed. Fall back silently to embedded on a bad reload: rejected,
it would ignore the operator's declaration; fail closed and report.

*Remaining.* Structured Android SQLite query and governed app-data writes remain
separate operations. Live verification on the restarted API returned HTTP 200
from `GET /api/v1/app-storage/catalog` with `source=embedded`, `generation=1`
and all five embedded application IDs; reload/invalid/recovery paths are
covered by the appstorage and handler tests.

### D-051 — Android structured SQLite query through a bounded host snapshot (2026-12-22)

*Finding.* Android app-data could be listed and read as a byte prefix, but
structured table queries were unavailable. Android does not reliably ship
`sqlite3`, and opening a live app database from the host is impossible without
root or a snapshot.

*Decision.* Extend `strategy.AppDataInspector` with `QueryAppDataSQLite`, add
`appdata.QuerySQLiteSnapshot` (same single-statement read-only validation,
row/byte bounds and scalar row shaping as desktop queries, but for a
caller-owned snapshot opened `rw` with `query_only=ON` so SQLite may recover a
copied WAL), and implement the Android adapter by: validating package/path/
query/limits; statting the database and `-wal`/`-journal` companions through
fixed `run-as` scripts; refusing non-regular files, symlinks, missing/oversized
(>32 MiB total) snapshots; copying the files into a private temporary directory
via bounded `head -c size+1` reads and detecting size changes; querying the
throwaway copy; and removing it. Expose `POST
/api/v1/devices/{id}/applications/{package}/data/query` and `device
app-data-query`. The response reports the device path, columns, scalar rows,
truncation and `snapshot_bytes`.

*Alternatives.* Run `sqlite3` on the device: rejected, often absent and needs
an untrusted binary. Open the device file directly: impossible over ADB without
root. Query live files with write recovery: rejected, the scenario never
modifies the app's live database.

*Remaining.* Governed writes and larger-than-32-MiB exports require a separate
contract with backup/approval semantics. Live verification on the Moto G7
copied a real SQLite database into `com.vrooli.generated.app` app data,
queried two of three rows with `truncated:true` and `snapshot_bytes:8192`, and
refused a `DELETE` with HTTP 400 `invalid_app_data_query`.

### D-052 — Pinned host components are app-managed and installable from Studio (2026-12-22)

*Finding.* The component catalog, readiness read and Studio guidance could
describe a missing host tool, but the app could not deliver a reviewed binary
itself. Every non-bundled install still ended at a command the operator had to
run manually.

*Decision.* Add `components.Manager`: it resolves the declared platform
artifact, refuses anything without a reviewed SHA-256 pin, downloads HTTPS (with
loopback HTTP only for fixtures) into a bounded temporary file, verifies size
and digest, extracts only declared archive files with path checks, writes a
`device-control.host-tools.release/v2` manifest, and atomically publishes each
component under `<component-root>/<name>`. `hosttools` searches that app-managed
root before SDK/PATH locations, and `DEVICE_CONTROL_COMPONENT_DIR` overrides it.
Readiness now reports `installable` and `install_reason`; the new
`POST /api/v1/components/{name}/actions/{action}` endpoint runs verify or
install/update/repair, returning `guided` with the declared instructions when no
pinned artifact applies. Studio shows a one-click managed install/repair action
only when the server says the component is installable.

*Alternatives.* Download unpinned `latest` archives: rejected, no verifiable
provenance. Run arbitrary package-manager commands from the API: rejected,
platform-specific and privilege-sensitive. Hide unpinned components: rejected,
their guided host-package action remains visible.

*Remaining.* Host-package components (ffmpeg/ffprobe) stay guided until a
reviewed redistributable build with a pinned digest is recorded. Windows/macOS
live bundle qualification and code signing remain external gates.

### D-052 — Governed Android SQLite writes with backup and atomic replace (2026-12-22)

*Finding.* Direct database writes are the other half of the app-data goal, but
writing a live SQLite file in place risks corruption, lost WAL data and
unauditable changes.

*Decision.* Add `strategy.AppDataSQLiteWriter`, `appdata.
ValidateSQLiteWriteStatement`/`CheckpointSQLiteSnapshot`/`ExecuteSQLiteWriteSnapshot`,
`POST /api/v1/devices/{id}/applications/{package}/data/write` and CLI
`device app-data-write`. Governance: explicit confirmation (HTTP 428 when
missing), an active control lease (observation-only refused), one bounded
`INSERT`/`UPDATE`/`DELETE`/`REPLACE` statement (no schema changes, `SELECT`,
`PRAGMA`, `ATTACH`, transaction control or multiple statements), and an
`app-data-write` audit receipt. The Android adapter refuses if `pidof` reports
the package running; downloads the bounded snapshot (32 MiB cap); checkpoints
it into a complete pre-write image and copies that image to a retained device
backup `<path>.dc-backup-<suffix>`; applies the statement in a transaction with
optional `expected_changes` rollback and `PRAGMA integrity_check`; writes the
new image to a temporary app-data file; moves existing `-wal`/`-journal`
companions aside; atomically replaces the live database; removes the moved
companions; and verifies the final size. If post-write verification fails the
result reports `verified: false` and names the backup rather than inviting a
blind retry.

*Alternatives.* Write the live DB from adb: rejected, no safe recovery or
backup. Allow arbitrary SQL/DDL: rejected, schema or attachment changes need a
different contract. Allow observation-only leases: rejected, writes need
control authority.

*Remaining.* Desktop SQLite writes/migrations and larger-than-32-MiB exports
remain separate contracts.

### D-053 — Governed desktop SQLite writes and bounded atomic migrations (2026-12-22)

*Finding.* Desktop apps expose declared SQLite storage and bounded read-only
queries, but changing that data still required shelling out or mutating a live
database in place. A write contract needs the same governance as actuation and
Android writes, plus an explicit story for schema migrations.

*Decision.* Add `appdata.WriteSpec` (one DML `statement` or a bounded atomic
`statements` migration), `appdata.WriteSQLite` (root-confined snapshot, backup,
integrity check, companion handling and atomic replacement), and desktop
`AppDataWrite` helper/owner/account RPCs plus `desktop app-data-write`. The
controller requires an active control lease (`lease.Control`) with the `act`
grant and `confirmed: true`; observation-only leases and unconfirmed requests
are refused. It validates path, statement keywords and bounds, records an
`outcome_unknown` receipt before crossing the native boundary, rechecks
admission and authority around the effect, and records `applied`, `failed`
(validated expectation mismatch) or `outcome_unknown` in the same durable
receipt store as actuation. Migrations accept up to 64 single DML/DDL
statements (`CREATE`/`ALTER`/`DROP`/`INSERT`/`UPDATE`/`DELETE`/`REPLACE`),
reject SELECT/WITH/PRAGMA/ATTACH/VACUUM/transaction control/triggers and
`expected_changes`, and execute inside one transaction. The write helper copies
the live database plus any WAL/journal companions into a private temporary
snapshot (32 MiB total cap), checkpoints it into a complete pre-write image,
keeps that image at `<path>.dc-backup-<suffix>` inside the declared root,
applies and verifies the change on the snapshot, moves stale companions aside,
atomically replaces the live database, verifies the written size, and returns
`path`, `backup_path`, `rows_affected`, `bytes_written`, `snapshot_bytes`,
`verified` and the receipt. Both the AT-SPI backend and the Windows/macOS host
backend use the shared root-confined helper.

*Alternatives.* Write the live DB in place: rejected, no backup/integrity
boundary. Reuse the read-only observation lease: rejected, writes need control
authority. Accept arbitrary SQL scripts: rejected, schema/file directives need
a bounded contract. Wait for a stopped-app process check on desktop: deferred,
because the helper cannot reliably stop arbitrary GUI apps; the contract
requires the caller to close the app and documents that open handles may
overwrite a replacement.

*Remaining.* Larger-than-32-MiB exports/snapshots and automatic CDP discovery
remain separate contracts.

### D-054 — Host-component lifecycle actions have CLI parity and platform-manifest coverage (2026-12-22)

*Finding.* The component action endpoint and Studio button could deliver a
reviewed pinned artifact, but the CLI still exposed only readiness and the
action catalog, so an operator or agent could inspect a gap without running its
declared fix. The component manager's Windows and macOS paths were also only
covered by the bundle stager tests, not by the app-managed installer itself.
Two verification gaps hid change: the settings runtime.Caller fallback pointed
at `api/` instead of the scenario root, and the AppShell accessibility tests
relied on stale fetch mocks while lazy-route compilation exceeded the
one-second async-query timeout under the full parallel UI suite.

*Decision.* Add `device-control strategy component-action <component> <action>`
(local manifest binding, write effect) and its CLI test, posting to the declared
action endpoint and preserving the server's honest `guided` or `installed`
outcome. Add manager tests for Windows sidecar DLL extraction, Windows single
file executable suffixing, exact platform preference over wildcards, macOS
Apple Silicon universal-artifact selection, and honest refusal of unsupported
architectures/URLs/archives. Fix the settings root fallback and test path. Make
the AppShell shell/a11y tests answer the host-computer and compute surfaces with
their own shapes, reset operator scope, seed the accessibility inventory test
from a fresh query client, and configure a five-second async-query timeout for
lazy routes.

*Alternatives.* Let the CLI shell out to installers directly: rejected, the
server owns catalog pins, verification and guided outcomes. Keep platform
sidecars untested until signing hosts exist: rejected, extraction and manifest
semantics are testable now; signed-host launch remains an external gate.

*Remaining.* Signed macOS/Windows bundle launch, notarization, and live target
hosts remain external qualification. ffmpeg/ffprobe remain guided until a
reviewed redistributable pin is approved. Browser-package suites have unrelated
pre-existing failures in the shared tree.

### D-054 — Resumable large app-data exports and elevated SQLite snapshots (2026-12-22)

*Finding.* The bounded inline reads (256 KiB) and SQLite snapshots (32 MiB) were
honest caps, but files and databases above them had no supported route. Reading
a whole large database through one command both risked unbounded host memory
and gave the caller no progress, resume or integrity signal.

*Decision.* Add two bounded large-data contracts shared across desktop and
Android. First, `appdata.ExportFileChunk` / `desktop app-data-export` /
`device app-data-export` returns one resumable chunk of a regular file below the
declared roots: `offset` (any value within the file; offsets above 32 MiB are
supported), `max_bytes` default 1 MiB and maximum 4 MiB, `data`, `next_offset`,
`size_bytes`, `bytes_read`, `eof` and `sha256` (hex digest of the returned chunk
bytes only). Invalid offsets, traversal/outside-root symlinks/non-regular files
and a file whose size changes during the read fail explicitly. Android reads
each slice with a fixed `run-as` `tail -c +offset | head -c count` script; the
desktop helper shares the AT-SPI and Windows/macOS root-confined implementation.
Second, Android SQLite snapshots now stream into their private host temp file
in 4 MiB chunks instead of one in-memory command, computing a deterministic
SHA-256 over the copied main database then WAL/journal bytes and counting
chunks. The default snapshot cap remains 32 MiB; callers may explicitly pass
`max_snapshot_bytes` up to 512 MiB. A snapshot over the cap returns
`app_data_snapshot_too_large` (`ErrSnapshotTooLarge`); results report
`snapshot_bytes`, `snapshot_sha256`, `snapshot_chunks` and
`snapshot_limit_bytes`. Snapshots are never silently truncated.

*Alternatives.* Silently raise the inline cap: rejected, unbounded memory and
no progress/hash. Return partial/truncated SQLite snapshots: rejected, a torn
database would produce misleading query results. Require a single artifact
upload: rejected, not usable through the local owner RPC/CLI and needs storage
topology. Track a server-side resume cursor: rejected, offset is stateless and
resumable from the caller's last `next_offset`.

*Remaining.* Governed write snapshots remain bounded at 32 MiB, so writing a
larger database still requires a streaming backup/replace contract. Automatic
browser-session CDP discovery remains. Tests cover chunk reassembly/hash/EOF,
offsets above 32 MiB, changed files, Android streaming/WAL/elevated-snapshot
hashing and limits, controller/owner-helper wiring and CLI requests; live
qualification is recorded in PROGRESS.

### D-055 — Host-component readiness and lifecycle actions are Program Runtime capabilities (2026-12-22)

*Finding.* Host components could be inspected and acted on through REST and
Studio (plus the CLI wrapper), but the shared `ActionSpec` catalog and component
lifecycle were not Connect-RPC bindings, so a Program Runtime program could not
query host readiness or execute the declared fix without parsing REST/CLI
documentation. The component action API was also inconsistent with the other
server-owned catalogs, which already cross the proto boundary.

*Decision.* Add `StrategyService.ListComponents`, `StrategyService.ListActions`
and `StrategyService.RunComponentAction` returning Struct projections of the
same readiness rows, ActionSpec rows and `ActionOutcome` the REST/Studio paths
use. `ListComponents` optionally runs the bounded health probe when `verify` is
true; `RunComponentAction` preserves the server's honest `guided` outcome for
unpinned or host-package artifacts and maps unknown components/actions to
NotFound/InvalidArgument. Move the three manifest bindings (`strategy
components`, `strategy actions`, `strategy component-action`) to Connect-RPC,
regenerate the proto descriptors/code, endpoint descriptors, CLI primitive
evidence, and the Program Runtime admitted-boundary export. The Program Runtime
now sees `device-control/strategy/components`, `/actions` and
`/component-action` as bounded capabilities.

*Alternatives.* Keep REST-only and let programs scrape CLI output: rejected,
the catalog is part of the same contract. Auto-download when an artifact is
unpinned: rejected, pinned verification remains mandatory. Admit lifecycle
actions as read: rejected, install/repair mutate the host and keep `write`
governance.

*Remaining.* Component delivery still requires reviewed pinned artifacts
(ffmpeg/ffprobe await an approved redistributable decision), and signed
macOS/Windows bundle qualification remains an external gate.

### D-056 — Display guards use one bounded shell transaction and adaptive capture evidence is queryable (2026-12-22)

*Finding.* The workspace display guard still paid up to four parallel ADB shell
transactions per check on a TV (and three on a phone): separate filtered dumps
for policy, window geometry, display engine power and text power fallback. The
probe cadence was already bounded by `cachedDisplayGuard`, but input authority
and each cache refresh still multiplied round-trip overhead on a wireless TV.
Separately, the adaptive capture planner remembered the last profile and its
measured FPS/bytes/failures in an in-memory map, but no caller could query that
evidence; only the internal viewer knew what was chosen or degraded.

*Decision.* Declare the display probes as a small table (`workspacePolicyProbe`,
`workspaceWindowProbe`, and either `workspacePowerProbe` on Android or the TV
display-engine probe) and compile them into one bounded shell script with
explicit section markers and a final zero status. The parser fails closed:
missing markers leave sections empty, CRLF is stripped, and bytes before the
first marker are ignored. A phone display check is now one ADB shell call. A TV
fast path is one combined text transaction plus the protobuf power dump
concurrently (two calls instead of four); the generic text power dump runs only
when both fast power sources are inconclusive. Also add the optional
`strategy.CaptureProfileReporter` (`CaptureProfileStatus`) implemented by the
Android adapter over its shared per-device memory, and expose the last
`capture_profile` measurement (`profile`, `observed_fps`,
`observed_bytes_per_second`, `observed_dropped`, `recent_failures`,
`measured_at`) on each `TransportSurface` when present. The live capture
planner's choices and evidence are now visible from `device surface` and
`DeviceService.SurfaceDevice` without inventing defaults for a device that has
not captured yet.

*Alternatives.* Run more probes in parallel: rejected, it adds ADB shell
connections and competes with `screenrecord`; one bounded transaction has one
connection and explicit section boundaries. Include the text power dump in the
TV common path: rejected, it adds a dump the fast path does not need. Persist
every capture measurement to SQLite: deferred; the shared in-memory scope is
enough to query the last outcome and avoids an ephemeral-telemetry migration.
Expose a guessed default profile for an unmeasured device: rejected, absent
means no measurement yet.

*Remaining.* Physical TV qualification of ADB call counts and playback impact
under the combined transaction; browser-session CDP discovery; signed
macOS/Windows bundles. Also stabilize the Cast heartbeat test timing (pong
cadence now has a wide margin and a larger pong buffer) so parallel strategy
runs do not turn scheduler jitter into a false timeout.

### D-057 — Browser receipt fixtures, privacy-redaction paths and page-close retry semantics are consistent again (2026-12-22)

*Finding.* The full Device Control API suite failed in seven browser packages.
The driver now requires a generated protobuf receipt with an explicit
`application/protobuf` content type, but three session tests still stubbed
`{"success":true}` JSON. Two test path probes still assumed `handlers/...`
instead of the relocated `browser/handlers/...`, and the privacy-safe logger
only matched the unprefixed `/api/v1/recordings/live` shape. A
browser-confirmed page closure whose journal append failed left the page
`active`, so a retry issued a second browser close command. The tab-transaction
test also modeled a replacement session with the same ID while the old lease
was still live, which the broker collision guard correctly refuses. Finally,
the session-profile credential tests counted raw store puts (old single-write
envelope) after the authority moved to versioned active values (value plus
pointer).

*Decision.* Make the session fixtures reply through `drivertest.ReadRun`/`Reply`
so they exercise the real protobuf receipt contract; resolve the AI mutation
and workflow program-contract paths from the API module root into
`browser/handlers`; redact session identifiers for any `recordings/live` path
prefix (`ws/sessions`, `/api/v1/browser/sessions`, browser or legacy
recordings); and in `livecapture.ClosePage` keep a browser-confirmed closure
locally closed when the journal append fails, returning the error but letting a
retry persist the stable closure receipt without reissuing the browser command.
The tab-transaction test now closes/forgets the old owner before admitting a
same-ID replacement, matching the real broker lifecycle, and the credential
tests assert the two-write versioned envelope.

*Alternatives.* Relax the driver receipt content type or the broker collision
guard to satisfy old fixtures: rejected, both are security boundaries. Reissue
the browser close on journal retry: rejected, a committed browser closure is
not a new command and the stable page-event ID already makes persistence
idempotent. Add another prefix branch to the privacy logger: rejected, matching
`recordings/live` independent of the router prefix fixes the class.

*Remaining.* Automatic browser-session CDP discovery; physical TV
qualification; reviewed ffmpeg/ffprobe pins; signed macOS/Windows bundles.
The full Device Control API suite now passes.

### D-058 — Governed SQLite writes and backups stream above 32 MiB (2026-12-22)

*Finding.* D-052 and D-053 bounded governed writes at a 32 MiB in-memory
snapshot/backup so a larger database could be read but not safely changed. The
limit was honest, but desktop read the backup and replacement with `os.ReadFile`
and Android held backup/new copies in `[]byte`, so lifting the cap alone would
have traded memory safety for a larger hostage.

*Decision.* Keep the default 32 MiB bound and add an explicit
`max_snapshot_bytes` (maximum 512 MiB) to both write contracts. Snapshot copy,
checkpointed backup creation and replacement file creation now stream in
bounded 4 MiB chunks; desktop copies through `appdata.copyRegularFile` and
Android pushes local paths instead of byte slices. Both paths record streaming
progress (`snapshot_chunks`), raw live snapshot size/digest, retained backup
size/digest and written image digest; backups are still created before mutation,
integrity and size are verified, stale WAL/journal companions are moved aside,
and the live database is replaced atomically only after verification. Desktop
controller receipts remain `outcome_unknown` before the native effect and
`applied`/`failed` after; oversized snapshots map to a fixed
`failed_precondition` message and Android returns HTTP 409
`app_data_snapshot_too_large`. Invalid limits are rejected before touching a
device and snapshots are never silently truncated.

*Alternatives.* Raise the fixed limit without streaming: rejected, host memory
would scale with database size. Drop the bound entirely: rejected, no honest
backpressure or refusal. Buffer through the export chunk API: rejected for
writes because the backup/replacement need one atomic file path inside the
application's directory, and chunk reassembly would still be host memory.

*Remaining.* Per-chunk progress events for very long writes, an on-device
transactional write authority, and automatic browser-session CDP discovery
remain. Tests cover >32 MiB desktop and Android writes, refusal under the
default bound, explicit elevated limit success, backup/new integrity, hash and
chunk fields, WAL companion handling, controller/owner/helper propagation and
CLI request wiring; live qualification is recorded in PROGRESS.

### D-059 — Automatic local browser CDP discovery for console and network follow (2026-12-22)

*Finding.* `console` and `network` follow worked for an attached Android WebView
or an explicitly supplied loopback `--cdp` endpoint, but a local desktop
transport could not observe a browser unless the operator knew and passed its
raw endpoint. The managed Playwright driver deliberately rejects
`--remote-debugging-port`, and agent access forbids exposing raw CDP handles, so
discovery needed to remain a server-owned, read-only, loopback-only lookup of a
browser the operator started with debugging enabled.

*Decision.* Only for a device whose retained transport kind is `desktop`,
resolve an otherwise missing CDP endpoint through bounded local discovery.
Chrome's profile `DevToolsActivePort` is a regular, size-capped file under the
declared app-storage catalog roots, so scanning those roots works on Linux,
macOS and Windows; on Linux a bounded `/proc` scan additionally matches
declared Chromium-family executables, ignores renderer/GPU child processes and
resolves `--user-data-dir` or an explicit port. The embedded catalog now
declares Chrome (stable/beta/unstable), Chromium, Microsoft Edge and Brave
profiles for all platforms. Symlinked, oversized, malformed or zero-port port
files are refused. An explicit `--cdp` endpoint and an active WebView attachment
take precedence; non-desktop or remote devices never inherit a browser running
on this host, and the observer stays read-only and refuses non-loopback
endpoints. `DeviceSurface` reports the discovered endpoint as
`live_cdp_endpoint` with the follow next action, and the gap next action names
the declared launch flags.

*Alternatives.* Launching or attaching to a hidden browser: rejected, discovery
must not create a session. Reading arbitrary browser profile data or connecting
to every loopback listener: rejected, only declared application directories and
process executables are considered. Exposing a raw CDP URL to an agent: rejected,
the endpoint is only returned on the owner's device surface and remains
loopback.

*Remaining.* Managed Playwright sessions can later expose their own sanctioned
console/network stream without raw CDP; physical TV playback/ADB-call
qualification, reviewed ffmpeg/ffprobe pins and signed macOS/Windows bundles
remain external gates. Tests cover declared-profile discovery, Chromium/Edge/Brave
profiles, synthetic `/proc` resolution with child/unrelated process exclusion,
unsafe port-file refusal, desktop-only gating, surface metadata and live stream
events. Live on the restarted API, a headless Chrome started with
`--remote-debugging-port=0 --user-data-dir=<temp>` was discovered without
`--cdp`; the surface exposed its loopback endpoint and the console/network SSE
stream emitted the page's marker and request/failure events tagged `transport=cdp`.

### D-060 — Sanctioned console and network observation for managed browser sessions (2026-12-22)

*Finding.* `console` and `network` observation worked for device WebViews and
discovered local browsers, but a managed browser session could not follow its
own page events without an external raw CDP endpoint. The Playwright driver
rejects `--remote-debugging-port` and agent access deliberately excludes raw CDP
handles, so attaching from outside would have weakened the session boundary.

*Decision.* The Playwright driver owns a read-only CDP session for the current
session page. A new leased route (`GET /session/:id/observations/stream`)
attaches `page.context().newCDPSession(page)`, enables console/log/network
domains, projects bounded events to the same `{modality, kind, data}` shape the
Go CDP observer uses, and streams NDJSON with a per-line cap. The driver repeats
the session lease, view permission, URL scope, workspace scope and phase checks
before writing headers. The Go driver client validates owner headers and content
type, and `session.Session.StreamObservations` performs one observe admission
before opening the stream. The agent-access broker exposes
`GET /api/v1/browser/sessions/{id}/observations/stream` (SSE) and CLI
`browser events`; it authorizes before committing the response, never holds the
entry operation lock during the stream, checks ownership and human takeover on
every event, re-resolves caller identity and profile drift at a bounded
interval without consuming another action-budget admission, and emits a `gap`
event with a reason and next action when authorization or takeover interrupts
an open stream. Evidence records one observation trace and accounts returned
bytes. Selected-tab shares still fail closed with an explicit reason because
their extension bridge does not yet relay debugger events.

*Alternatives.* Exposing a raw CDP WebSocket URL for the managed browser:
rejected, it bypasses the session/profile boundary. Enabling
`--remote-debugging-port` on Playwright's Chromium: rejected, the driver's
launch guard forbids it and another local process could attach. Reusing the
existing per-instruction console/network collectors: rejected, they only
buffer during instruction execution and would miss idle-time events.

*Remaining.* Selected-tab console/network relay through the extension
debugger, physical TV playback/ADB-call qualification, reviewed
ffmpeg/ffprobe pins, and signed macOS/Windows bundles remain. Covered by driver
route/projection tests, Go driver stream tests, broker/HTTP end-to-end SSE tests
with takeover refusal, and CLI streaming tests.

### D-061 — Bounded progress events for governed SQLite writes (2026-12-22)

*Finding.* Large Android governed writes already streamed snapshots and
replacements in 4 MiB chunks, but callers waited for one synchronous response
and could not observe long transfers or tell a slow write from a stalled one.
Progress also needed to remain optional and cross-cutting rather than changing
every write signature or the verified result contract.

*Decision.* `appdata.WithWriteProgress` attaches an optional context callback;
`appdata.ReportWriteProgress` is a no-op without one. `WriteSQLite` reports
bounded stages (`starting`, `snapshot`, `checkpoint`, `backup`, `write`,
`verify`, `replacement`, `replace`) with cumulative `bytes_done`/`bytes_total`
and `chunks_done` for each streamed copy. Android `WriteAppDataSQLite` reports
the same stages, including per-chunk snapshot reads over ADB, stage transitions
for upload/replacement, and digest verification. `device-control` adds
`POST /api/v1/devices/{id}/applications/{package}/data/write/stream` (SSE with
`progress` events followed by exactly one `result` or `error` event) and CLI
`device app-data-write --stream` (one JSON event per line, non-zero exit after
an `error` event). Validation, confirmation, lease and route refusals before
work starts remain ordinary JSON HTTP errors; a failure after the stream starts
is an explicit `error` event carrying the same `code`, HTTP-equivalent `status`,
`message` and response envelope as the synchronous route. The streaming handler
cancels the write when the client disconnects, and the regular synchronous
endpoint is unchanged.

*Alternatives.* Adding a progress argument to `AppDataSQLiteWriter`: rejected,
it would churn every adapter and test for a diagnostic-only concern. Streaming
every write by default: rejected, existing callers rely on the compact JSON
response and stream framing is opt-in. Returning only a final event list:
rejected, it would not distinguish a slow write from a stalled one.

*Remaining.* Desktop helper writes still cross a unary owner/account/helper RPC
boundary and do not yet expose streaming progress; adding a server-streaming
helper RPC and on-device transactional write authority remain. Covered by appdata progress,
Android large-write progress, handler SSE success/error/preflight tests and CLI
stream success/error tests. Live on the restarted API against the Moto G7
(`com.vrooli.generated.app`, temporary 9,453,568-byte database), the stream
emitted `starting`, three `snapshot` chunks at 4 MiB boundaries, `checkpoint`,
`backup`, `write`, `verify`, `replacement`, `replace`, and a final `result`
with `rows_affected=1`, `snapshot_chunks=3`, all three matching SHA-256 hashes
and `verified=true`; the temp database, backup, staging file and lease were
removed.

### D-062 — Governed desktop SQLite writes stream progress through helper, owner and account RPCs (2026-12-22)

*Finding.* Desktop governed writes already streamed snapshot, backup and
replacement copies in bounded chunks, but the helper returned only one unary
response across the owner/account boundary, so a long desktop write gave a
caller no progress until completion. Emitting progress directly from the helper
callback would also have held the controller's repository state lock across
network writes, letting a slow client stall human takeover.

*Decision.* Add a server-streaming `AppDataWriteStream` RPC to the helper,
owner and account desktop services. Its request is the existing write request
and its stream carries zero or more typed `AppDataWriteProgress` events
(`stage`, cumulative `bytes_done`/`bytes_total`, `chunks_done`, optional
`detail`) followed by one `AppDataWriteResponse`, with failures ending the RPC
as a mapped Connect error. The helper attaches `appdata.WithWriteProgress`,
queues diagnostic progress in a bounded nonblocking buffer and sends it from a
dedicated goroutine; a full buffer drops intermediate diagnostics rather than
blocking the state lock, while a send failure cancels the write. The owner and
account handlers keep their existing confirmation, session-resolution, control
lease and `act` authority checks, then relay the helper stream. `desktop
app-data-write --stream` prints one JSON line per event using the device write
stream envelope (`progress`, `result`, or `error`) and exits non-zero after an
error. The unary path and request contract are unchanged.

*Alternatives.* Calling `stream.Send` directly from the native progress
callback: rejected, it couples the write lock to client backpressure. Making the
existing unary RPC streaming: rejected, it breaks every existing caller and the
stable unary contract. Sending an explicit error event inside the proto stream:
rejected, Connect already carries the mapped code and message, and the CLI maps
it to the shared JSON-line `error` envelope.

*Remaining.* On-device transactional write authority for Android remains; the
desktop native write still applies the change to a private snapshot and
atomically replaces the live file. Covered by controller/owner/helper streaming
integration tests (progress, result, pre-work refusal and mid-write error),
desktop CLI streaming tests for local and account authority, proto generation
and full API/CLI suites. Live on the restarted GNOME Wayland helper against a
temporary 9,453,568-byte SQLite database in Nautilus's declared data root,
`desktop app-data-write --stream` emitted `starting`, three snapshot chunks
(4,194,304 / 8,388,608 / 9,453,568 bytes), `checkpoint`, three backup chunks,
`write`, `verify`, three replacement chunks, `replace`, and a final `result`
with `rows_affected=1`, `snapshot_chunks=3`, matching snapshot/backup SHA-256
digests and `verified=true`; the live database had zero rows, the retained
backup had the original row, and the temporary directory and session were
removed.

### D-063 — Consented selected-tab console and network observation (2026-12-22)

*Finding.* Managed sessions exposed console/network events through the
driver's private CDP session, but a consented selected tab still failed closed
with an explicit reason. The extension already held an approved
`chrome.debugger` attachment for preview and trusted input on the user-selected
tab, yet that attachment could not relay console or network events back through
the bridge socket.

*Decision.* Extend the versioned bridge protocol with a fixed-modality
observation stream. The broker sends `observation_start` with normalized
modalities; the extension validates the live lease, view permission, granted
URL scope, credential-bearing address, private-content guard and document
origin before attaching the existing debugger and enabling only
`Runtime`/`Log` (console) and `Network` (network). It projects bounded,
read-only `{modality, kind, data}` events matching the Go observer and
Playwright driver contract, shares the debugger with preview/input, fans events
out only to streams that selected the modality, and disables unreferenced
domains on stop. Navigation to a credential address or private content, a
debugger detach, preview teardown or lease revocation ends active streams with
an explicit failure. The Go `webSocketTab` validates every event (modality,
kind, JSON validity, data cap), and the broker authorizes one `observe`
admission before opening, verifies selected-tab result consent on open and at
the revalidation cadence without another action-budget charge, never holds the
entry lock for the stream lifetime, and uses the same SSE endpoint and `gap`
events as managed sessions. The extension advertises the
`selected-tab-observations` capability and reports version 1.9.0.

*Alternatives.* Exposing a raw CDP socket from the extension: rejected, it
breaks the selected-tab consent/scope boundary. Building a separate
extension-only observation endpoint: rejected, it duplicates the broker's
authorization, evidence and gap contract. Polling page scripts for console and
network data: rejected, it cannot see protocol-level requests or exceptions and
would duplicate debugger state.

*Remaining.* Physical TV playback/ADB-call qualification, reviewed
ffmpeg/ffprobe pins, and signed macOS/Windows bundles remain. Covered by
extension harness tests (projection, modality filtering, bounded values, view
and private/credential refusals, domain sharing), a real Chromium MV3 fixture
exercising both modalities, Go broker/HTTP SSE tests (event relay, human
takeover gap, consent revocation during events), race tests, and full API/CLI
suites.

### D-064 — Android governed SQLite writes support bounded atomic migrations (2026-12-22)

*Finding.* Desktop app-data writes accepted either one DML statement or a
bounded atomic DDL/DML migration, while Android accepted only one statement.
The shared SQLite snapshot executor and bounded migration validation already
existed, so the gap was the Android adapter/API/CLI contract rather than a
missing transaction primitive.

*Decision.* Define `strategy.AppDataSQLiteWriteSpec` and pass it through the
Android writer. `appdata.WriteSpec.Validate` remains the single authority for
the request shape: exactly one of one INSERT/UPDATE/DELETE/REPLACE `statement`
or up to 64 DDL/DML `statements` (64 KiB total), with `expected_changes`
allowed only for a single statement. Android applies migrations atomically with
`ExecuteSQLiteWriteStatementsSnapshot` on the private host snapshot, verifies
integrity, streams the replacement and keeps the existing backup, atomic
replace, progress and audit behavior. The API accepts `statements` in the same
write body (256 KiB request cap) and the CLI marks `--statement` repeatable;
one value keeps the single-statement body, repeated values send `statements`,
and `--expect-changes` with a migration is refused before the request.

*Alternatives.* Add a parallel migration endpoint: rejected, the write contract
already owns confirmation, lease, backup and progress. Allow migrations only
on desktop: rejected, the shared contract and transaction engine make Android
parity cheaper and more predictable. Allow `expected_changes` for a migration:
rejected, total affected-row semantics across DDL/DML are ambiguous.

*Remaining.* Android still applies the change on a private host snapshot and
atomically replaces the device file rather than running a transactional
authority on the device; on-device write authority remains. Covered by Android
migration rollback/success and validation tests, handler migration/refusal
tests, CLI repeated-statement wiring tests, and full API/CLI suites. Live on the
restarted API against the Moto G7 (`com.vrooli.generated.app`, temporary
database), a three-statement create/insert/update migration returned
`rows_affected=2`, `verified=true`, `snapshot_chunks=1`, updated the live rows,
and retained a backup with the original rows; `statements` plus
`expected_changes` returned HTTP 400 `invalid_app_data_write`; a failing
migration returned HTTP 409, preserved the live database SHA-256 unchanged and
left no staging/new/old files. The temporary database, backup, staging file
and lease were removed.

### D-065 — Direct actuation routes over the remote lane with cross-node identity resolution (2026-12-22)

*Finding.* State reads and captures already dispatched to a device's trusted
host node, but direct actuation only ran in-process on the control plane. The
node's own `device actuate` already accepted a Bridge-confirmed reach lease, yet
nothing on the control plane dispatched it; and the node resolved dispatch names
only by exact local inventory id, while the control plane sends the stable
cross-node serial or Bridge id. A property or media value also could not cross
the CLI boundary without becoming a string, breaking typed actuators such as
Cast volume.

*Decision.* Route remote direct actuation through the same Bridge dispatch lane:
when a device is hosted on another node and has no current local transport,
`ActuateDevice` validates the held local lease, registers the reach record
through `DispatchDeviceVerb`, and dispatches the qualified `device actuate` verb
with the cross-node identity, lease token, actor, transport, command and a JSON
`--value-json` value. The node resolves cross-node serial/Bridge/identity
selectors to its local inventory id before lease checks or state reads (unique
only; ambiguity fails closed), the existing node-side Bridge reach check
authorizes the action under its own bounded session, and the audit receipt is
decoded under the canonical control-plane device id. Multi-step flows and native
workspace input remain in-process because they need one node-side authority
across steps.

*Alternatives.* Trust a client-supplied node device id: rejected, the control
plane has no durable node-local id and the serial/Bridge id is the cross-node
contract. Forward raw JSON over a new transport: rejected, the existing typed
CLI dispatch and manifest allowlist already carry the command. Coerce string
values in every actuator: rejected, that hides type loss at the transport
boundary and affects local callers; an explicit `--value-json` preserves the
original JSON scalar while `--value` stays compatible.

*Remaining.* Multi-step flows and workspace native input over a remote node,
the Android guest placement declaration, and physical-target qualification
remain. Covered by remote dispatch/audit/reach tests, local-route precedence
tests, cross-node serial/Bridge resolution and ambiguity tests, node-side
Bridge-confirmed serial actuation, and CLI typed-value validation tests.

### D-066 — Android governed writes use an on-device SQLite transaction authority (2026-12-22)

*Finding.* Android governed writes still copied the database and WAL/journal
companions to the host, applied the change to a private host snapshot and
pushed a replacement file back through `run-as`. That required host snapshot
and replacement transfers for every write, could not claim an on-device
transaction authority, and left the database replaced rather than changed by
SQLite. Android does not reliably ship a `sqlite3` binary, but it does ship
SQLite itself (`libsqlite.so`) reachable through the framework
`android.database.sqlite` API, and every debuggable package already grants
`run-as` for governed app-data access.

*Decision.* Embed a small, source-built, digest-pinned Java helper dex
(`api/strategy/androidadb/appdatahelper/SqliteHelper.java`, built with
`build.sh` through Android SDK `javac`/`d8`, pinned by `DexSHA256`). For a
write, stage the dex and a JSON request beside the target database inside the
app sandbox, execute the helper as the app UID via
`run-as <package> sh -c 'CLASSPATH=<dex> app_process /system/bin <class> <db> <request>'`,
and delete the helper staging files afterward. The helper runs in two bounded
modes: `backup` opens the database, checkpoints WAL, closes and copies the
complete pre-write image with a SHA-256 digest to `<path>.dc-backup-<suffix>`;
`write` opens the database, runs the validated statements in one transaction,
counts rows only for DML statements, checks `expected_changes` when supplied,
runs `PRAGMA integrity_check` before commit (so a corrupt result rolls back),
commits, checkpoints, closes and returns the written size and SHA-256. The
adapter still refuses while the app process runs, enforces `max_snapshot_bytes`
on the pre-write main+companion stat before staging anything, verifies the
post-write file size and preserves the backup on post-write uncertainty while
removing it on pre-commit failures. Results add
`write_authority: "on-device"`; `snapshot_bytes`/`snapshot_sha256` describe the
checkpointed pre-write image (the backup), and `snapshot_chunks` is omitted
because no host transfer occurs. A pre-existing zero-byte companion (for
example a zero-length rollback journal left by Android SQLite) is now accepted
as a regular file, and a logical device aggregated as `degraded` remains
actionable when one transport profile is fresh and available, so route
selection can use the usable transport and refuse only the unavailable one.

*Alternatives.* Push a prebuilt upstream `sqlite3` binary: rejected, it lacks a
reviewed source-built pin for Android ABIs and needs its own delivery channel.
Keep the host snapshot path as a silent fallback: rejected, two write
topologies would hide which authority ran and keep the correctness gap; the
pinned helper fails closed if its digest does not match. Execute SQL via
Android's `content` or app-specific APIs: rejected, they are not general
SQLite authority. Report a fake chunk count for the device-side image:
rejected, `snapshot_chunks` means host-streamed chunks and is omitted honestly.

*Remaining.* Android governed reads/queries still use the bounded host snapshot
(D-051); desktop writes still use snapshot replacement; true on-device query
authority (and an on-device authority for large read snapshots) can reuse this
helper protocol later. Physical qualification beyond the Moto G7 API 29 and
signed helper distribution remain. Covered by helper dex digest tests, Android
on-device write/WAL/large-DB/migration/rollback/cleanup tests, the degraded
route-profile test, the empty-regular-file classifier test, full API/CLI
suites, and live verification on the restarted API against the Moto G7
(`com.vrooli.generated.app`, temporary databases): a single-statement update
returned `rows_affected=1`, `verified=true`, `write_authority="on-device"` with
matching pre-write/backup/written digests and a backup retaining original rows;
a two-statement migration returned `rows_affected=1`; expected-changes
mismatch and failing-migration requests returned HTTP 409 and preserved the
live database SHA-256; the SSE write stream emitted `starting`, `backup`,
`backup`, `write`, `verify`, `result`; a 34,648,064-byte database was refused
at the default 32 MiB bound (HTTP 409) without touching the live hash and
succeeded on-device with `max_snapshot_bytes=67108864` in about 3.7 s, leaving
live/backup counts `0`/`1`; temporary databases, backups, helper files, staging
files and leases were removed.

### D-067 — Android governed queries use the pinned on-device SQLite authority (2026-12-22)

*Finding.* Android governed writes moved to the pinned on-device helper in
D-066, but reads still copied the database and any WAL/journal companions in
4 MiB chunks into a private host snapshot capped at 32 MiB by default. That
copy is unnecessary for bounded result queries, makes a >32 MiB database
require an elevated snapshot limit, and leaves Android reading through a host
topology while writing already runs on device. Android's framework SQLite can
answer a validated SELECT/WITH through a cursor as the app UID without copying
the database.

*Decision.* Add a `query` mode to the same pinned helper dex. The helper
verifies the SQLite header (so a non-SQLite file cannot satisfy `SELECT 1`),
opens the database read-only, and reopens read-write only when SQLite must
recover a WAL without a live `-shm`; it executes the already-validated
SELECT/WITH through `rawQuery`, enforces `max_rows` (default 50/max 200) and
`max_bytes` (default 64 KiB/max 256 KiB) with the same row-size accounting as
the host query path, encodes BLOBs as base64 and returns only `columns`, scalar
`rows` and `truncated`. The Go adapter stages the helper dex/request beside the
database, decodes JSON numbers back into int64/float64 scalars, maps
`query_too_large`/`not_sqlite` to the existing domain errors, and cleans all
helper/staging files. `AppDataQueryResult` adds `query_authority`; Android
results report `"on-device"` and omit `snapshot_*` fields. `max_snapshot_bytes`
stays accepted and range-validated for compatibility but no host snapshot is
created, so large Android databases query at default bounds. The dead
host-snapshot Android query copy path is removed.

*Alternatives.* Keep the host snapshot path as a fallback: rejected, it would
hide which read topology ran and preserve the large-database snapshot bound.
Keep reporting snapshot hashes/chunks for on-device queries: rejected, those
describe a host copy that no longer exists; `query_authority` and omitted
snapshot fields are honest. Allow the helper to open read-write always:
rejected, read-only is the default and read-write is used only for WAL
recovery; mutating statements are refused by validation and the cursor-only
query path.

*Remaining.* Desktop reads/queries still use host-side SQLite; Android physical
qualification beyond the Moto G7 API 29/arm64-v8a, signed helper distribution,
and Android exports/file reads outside SQLite remain. Covered by on-device query
tests (bounded rows, truncation, WAL, large >32 MiB database at default bounds,
non-SQLite refusal, helper/staging cleanup, invalid query/limit refusals), the
helper dex digest pin test, full API/CLI suites, and live verification on the
restarted API against the Moto G7 (`com.vrooli.generated.app`, temporary
databases): a two-row query returned columns/rows and `query_authority:
"on-device"` with no snapshot fields and left the live SHA-256 unchanged;
`max_rows=1` returned one row with `truncated=true`; an oversized result
returned HTTP 409 `app_data_query_too_large`; `DELETE` returned HTTP 400
`invalid_app_data_query`; a non-SQLite text file returned HTTP 400
`invalid_app_data_query`; a WAL database with an uncheckpointed row returned
both `in-main` and `in-wal`; a 34,643,968-byte database queried at default
bounds in about 1.4 s; no helper files or staging remained and all temporary
databases were removed.

### D-068 — Remote flows and workspace input share one node-side session lane (2026-12-22)

*Finding.* State reads, capture and direct actuation already routed through
Bridge, but multi-step flows and workspace native input still ran in-process.
A remote-only device had no local workspace surface or actions, flow evidence
would have remained on the node as dangling local references, and a flow longer
than one dispatch had no single authority across its steps. Reach records were
also keyed by the Bridge attachment id while the dispatch job still carried the
control-plane local id, so a Bridge-attached device could pass the control-plane
hold and still fail Bridge's device-scope admission.

*Decision.* Use one node-side session lane. `flow run` accepts a bounded
base64url `--encoded-flow` payload (normal callers keep `--file`) and the node
confirms a control-plane lease against Bridge's reach record, resolves the
cross-node serial/Bridge/identity selector, acquires one bounded local session
for the run and rechecks the Bridge reach before each step. The node returns the
run result and every retained evidence payload in a versioned gzip/tar bundle
through the declared `--bundle-out` Bridge artifact; the control plane verifies
each evidence reference's size and SHA-256, retains the bytes locally under the
same reference ids, canonicalizes the device and lease binding and publishes the
run for export/retention. `DispatchDeviceVerb` rewrites the job device id to the
Bridge reach id, and `routedLeaseHeld` resolves the same attachment key.

Workspace input uses the same lane. A remote-only workspace target is projected
from the node's node-scoped `device describe` read, cached briefly so inventory
polling does not create a dispatch per poll; only declared input/media/property/
controller actions are offered. Claim/input/actuation/controller requests keep
the workspace lease, register its reach record with Bridge, and dispatch a
bounded tap/swipe/key/text/media/property/controller flow under the reserved
workspace actor so the node applies its normal screen, geometry and controller
checks. `controller-clear` is a declared flow step for explicit neutral release.
A remote failure maps frame-size to the workspace frame error, reach/session
loss to the lease error and other device failures to unavailable.

*Alternatives.* Keep flows and workspace input in-process and treat remote as
read-only: rejected, a remote phone or TV should expose the same control
surface. Add a persistent Bridge interactive-session process: deferred because
bounded one-job sessions with per-step Bridge revalidation preserve the existing
typed dispatch/audit/reach policy without a new long-lived channel. Return only
node-local evidence ids: rejected, they would dangle; an unbounded inline JSON
payload was rejected because recordings and frames can be large. Dispatch
`flow run --file` to the node: rejected, node and control plane need not share a
filesystem; the encoded payload is bounded to 1 MiB. Trust a client-supplied
node device id: rejected; the node resolves the unique stable identity and fails
ambiguous selectors closed.

*Remaining.* Remote workspace live-frame streaming and agent-turn handoff have
no persistent session owner yet; long-lived remote Android guests still need
that owner, the Android guest substrate declaration remains a resource change,
and physical TV playback/ADB-call, licensed redistributable media pins and
signed macOS/Windows bundle qualification remain external. Covered by remote
flow dispatch/bundle/digest/evidence tests, node-side Bridge-confirmed flow and
per-step revocation tests, remote surface projection/caching, workspace
tap/key/controller dispatch and frame-failure mapping, node workspace-flow
lease tests, CLI encoded-flow/bundle tests, Bridge node-scoped `device describe`
admission, regenerated native-operation reference, full API/CLI suites and
`git diff --check`.


### D-069 — Remote workspace frames and agent turns share the Bridge lane (2026-12-22)

*Finding.* D-068 routed remote workspace input and flows, but a remote-only
device still had no live frame view or agent handoff: `GetDeviceTarget`,
`DeviceTargetAgentTurn`, `ShareDeviceTarget`, `TakeDeviceTarget` and
`ObserveDeviceTarget` resolved only local Android records, the remote surface
advertised control actions but no display capability, and agent input bypassed
the remote workspace lane. A remote node also needs a lease token to authorize
its capture/input job while an agent turn has no external bearer token.

*Decision.* Use bounded typed frame batches over the same Bridge dispatch and
artifact path instead of a new media channel or abusing run logs. Add a
versioned `framebundle` container (bounded frame count, geometry, media type,
timestamps and bytes) shared by API and CLI. Node-side `POST
/api/v1/devices/{id}/frames` and CLI `device frames` resolve the control
plane's cross-node identity, admit the presented lease locally or confirm its
Bridge reach record, mint an observation-only local session, and capture one
still frame (`count=1`) or a bounded live batch with a still-frame fallback
when the display is idle. The node runs the normal workspace display guard;
Bridge declares `--bundle-out` so the batch returns as a typed artifact.

The control plane owns one remote viewer session: `WatchDeviceTargetFrames`
holds and renews an observation lease for the viewer, dispatches bounded
batches, and publishes frames until the viewer leaves or the lease/route is
lost. `ObserveDeviceTarget` acquires a short observation lease and normalizes
the returned still to PNG. Remote surface projection advertises `frame` and
`frame-stream` only when the node declares screenshot observation and treats
display actions as observation rather than control.

Remote workspace handoff uses the same lane. Workspace turn helpers accept a
remote-only target, resolve its surface through the cached node description
and refresh screen/lock state from the host node; a known-unready screen
withdraws observation/control as locally, while a screenless companion keeps
its declared controls. Agent input dispatches the workspace flow under the
exact agent session actor. A control-plane `workspaceDispatchToken` supplies a
private bearer for sessions that have no external token (agent turns) or after
restart, so the reach record validates the exact session without widening
human authority. Remote surfaces expose the existing handoff capabilities.

*Alternatives.* Add a persistent Bridge WebRTC/media process: deferred; the
interactive proto is WebRTC signaling and would rebuild a transport outside
the dispatch/audit/reach contract. Stream frames through run log chunks:
rejected, logs are persisted diagnostics, not a media channel. Return a
single frame per dispatch: rejected for live view because the dispatch/run
cost per frame is high and a motionless display can omit frames; bounded
batches amortize dispatch while keeping every request finite. Use a public
control id as the agent bearer: rejected; the private dispatch token remains
in the control plane. Gate screenless companions on missing screen state:
rejected; Cast/Remote companions have no panel-state contract and must keep
their declared controls.

*Remaining.* Bounded batches still have a dispatch gap between batches, so a
fully continuous remote media channel (and remote H.264 streaming) remains
open. Long-lived remote Android guest sessions still need a persistent node
session owner; physical TV playback/ADB-call qualification, licensed
redistributable media pins and signed macOS/Windows bundle qualification
remain external. Covered by `framebundle` bound/round-trip tests, remote
observe/watch/artifact/lease-renewal tests, node Bridge-confirmed frame batch
and CLI bundle tests, handler bundle tests, remote surface projection and
remote agent share/input/take/return tests, Bridge dispatch manifest tests,
regenerated endpoints/CLI evidence, full API/CLI suites and `git diff --check`.

### D-070 — Desktop governed SQLite writes and query authority run on the helper's live engine (2026-12-22)

*Finding.* Desktop app-data queries already executed read-only against the
target database through the desktop helper, but writes still copied the live
database and its companions into a private host snapshot, mutated the snapshot,
and renamed replacement files over the live database. That was unnecessary
topology on the target desktop, cost a full copy/replacement for every write,
and meant query/write results did not state which authority ran. Android had
already moved to its pinned on-device SQLite authority (D-066, D-067).

*Decision.* Replace desktop snapshot replacement with the helper's own live
SQLite authority. `appdata.WriteSQLite` now pre-checks the database plus
companions against `max_snapshot_bytes`, creates a consistent standalone
pre-write backup beside the database using SQLite's online `VACUUM INTO`, and
then runs the validated statement or migration in one immediate live
transaction (`_txlock=immediate`, bounded busy timeout, trusted schema off).
The transaction checks `expected_changes` and `PRAGMA integrity_check` before
commit; mismatch, statement failure or integrity failure rolls back without
changing live data. After commit, a WAL checkpoint is attempted best-effort
because the transaction is already durable. The backup is retained only on a
successful commit and removed on failure. Snapshot fields in the result now
describe that pre-write backup; written bytes/SHA-256 describe the post-write
main database file. No temporary snapshot copy or `.dc-new`/`.dc-old`
replacement files are created.

Query authority is explicit too: desktop helper and native host app-data query
responses carry `query_authority: "on-device"`, and desktop write responses
carry `write_authority: "on-device"`. The additive fields are generated into
the desktop protobuf contract and validated by the desktop controller; a
missing or foreign authority is refused rather than presented as verified.
`ErrIntegrityCheckFailed` is classified as a definite failed write (rolled
back), not an uncertain effect.

*Alternatives.* Keep copying to a snapshot and replacing live files as a
fallback: rejected, it preserves the host-copy topology, full-database copy
cost and dangerous replacement of an open database. Copy the main file plus
companions by hand for the backup: rejected, a live SQLite database's WAL can
change during raw copying; `VACUUM INTO` uses SQLite's own consistent read.
Write through SQLite without a backup: rejected, the complete pre-write image
is required rollback/inspection evidence. Require the desktop application to be
closed before writing: retained as caller guidance rather than a hard process
check, because SQLite locking makes a live transaction safe and the helper
cannot prove every application's cache state; the docs and skill tell callers
to quiesce or close it.

*Remaining.* A running application can hold stale in-memory state after an
external live write; callers must quiesce or close it. The desktop helper's
live engine has been qualified on this Linux Wayland desktop helper; macOS and
Windows helper backends use the same shared `appdata` path but still need
platform qualification, and Android still needs broader API-level/ABI
qualification and a signed helper distribution decision. Covered by live
`appdata` tests (backup consistency, migration, rollback on mismatch/statement
failure, WAL backup/write, >32 MiB elevated bound and default refusal, progress
stages, authority fields, helper/controller rejection of foreign authority),
full API/CLI suites, and live verification through the local desktop owner
socket against a disposable database under a declared root: query returned
rows with `query_authority="on-device"`; a streamed write emitted `starting`,
`backup`, `backup`, `write`, `verify`, then a result with
`write_authority="on-device"`, `verified=true`, `rows_affected=1`, matching
backup and live SHA-256/size evidence; the live row changed while the backup
kept the original rows; an `expected_changes` mismatch returned
`failed_precondition` and left the live rows and single backup unchanged; no
`.dc-new`/`.dc-old` replacement files remained, the session was stopped and the
temporary directory was removed.

### D-071 — Android helper dex is staged read-only for Android 14+ and qualified across API/ABI levels (2026-12-22)

*Finding.* The D-070 qualification run used a physical Android 11/API 30
arm `armeabi-v7a` TV and an Android 16/API 36 x86_64 emulator. API 30 accepted
the helper for a bounded on-device query, but the TV dropped off the network
before write qualification. API 36 rejected the helper before execution:
`java.lang.SecurityException: Writable dex file
'/data/data/com.vrooli.devicecontrol.capture/databases/dc-helper.dex' is not
allowed.` The previous staging copied the dex into app data without changing
its mode, so the app UID owned a writable dex. Separately, Android 4.4.2/API 19
Dalvik aborted loading the raw app-data dex because it could neither write
`/data/dalvik-cache` nor find a valid `.odex` beside the file.

*Decision.* Stage the helper dex explicitly read-only (`chmod 400`) inside the
app-owned data directory after copy; the app-owned directory still permits
`rm` cleanup. Request/result JSON remains mode 0600. The fake runner records
staged file modes, and query/write tests assert the helper dex path is staged
with mode 400. No per-app or per-version branch is needed: the file mode is the
loader contract. This works on API 29 and API 30 as well as API 36.

*Alternatives.* Leave the dex writable and disable the Android 14 check:
rejected, it requires weakening platform security and fails on unmodified
devices. Stage a read-only dex in `/data/local/tmp`: rejected, it leaves the
helper outside app data where cleanup/ownership is weaker and still needs
world-readable access. Embed the helper in an installed APK or ship a signed
helper APK/odex: deferred to a packaging decision because it broadens the
distribution surface; it is the route required if API 19 support is needed.

*Remaining.* Android 4.4.2/API 19 still cannot load the raw app-data dex; a
signed helper APK packaging or precompiled odex would clear it. The physical
TV completed a read-only query but not the full write contract before it
dropped; reconnect and rerun the write contract. macOS/Windows desktop helper
backends and the signed helper distribution decision remain. Covered by the
mode-400 regression assertion in the Android query/write tests, helper digest
tests, full API/CLI suites, direct API 36 x86_64 qualification through
`app_process` (`query`, `backup`, `write`, migration, expected-changes
rollback, non-SQLite refusal, WAL query/write, no helper/staging leftovers),
API 30 arm query with `query_authority: "on-device"` and live hash unchanged,
and API 29 arm64 qualification on the Moto G7 after the read-only staging
change: query, write, migration and expected-changes rollback returned
`on-device` authority, updated rows and an intact backup with no helper
leftovers.

### D-072 — Remote live workspace media uses a persistent node-side capture session (2026-12-22)

*Finding.* D-069 routed remote frame viewing through bounded `device frames`
dispatch jobs, so every batch started and stopped a fresh node capture
pipeline and every pull inherited that startup latency. Remote H.264 could not
be exposed at all: a keyframe-established picture sequence cannot be recreated
independently per batch and skipping dependent pictures corrupts a decoder. The
node's workspace capture interfaces already exist; what was missing was a
session owner that lives longer than one Bridge job while still being
authorized by the control plane's lease.

*Decision.* Add an explicit persistent node-side live-media session contract
backed by the node's normal workspace capture guard. `POST
/api/v1/devices/{id}/media-sessions` (CLI `device media-open`) admits the
presented observation lease locally or through Bridge's reach record, mints a
node-local observation session, and starts a continuously running `frames` or
`h264` capture pipeline keyed by a session id and the digest of the opened
lease token. `POST .../media-sessions/{session}/pull` (CLI `device media-pull`)
renews the node-local session only after Bridge confirms the control plane's
current reach token, then waits up to a bounded window for media newer than the
caller's sequence: image mode returns the newest frame (latest-frame
semantics), while H.264 returns an ordered contiguous picture run; if buffered
predecessors were dropped it returns `stale` with the next expected sequence so
the viewer restarts from a keyframe instead of skipping inter-predicted
pictures. A new viewer's first H.264 pull starts at a buffered keyframe.
`POST .../media-sessions/{session}/close` (CLI `device media-close`) stops the
pipeline and releases the node-local observation session; a watchdog also
stops capture when the local session expires or is released, when the control
plane stops pulling, or after a failed capture ages out. Media pulls carry a
bounded typed `mediabundle` artifact through the existing `--bundle-out`
Bridge declaration, and the control plane verifies session id, mode and bundle
bounds before publishing.

Control-plane viewing keeps the D-069 observation-lease model but opens one
node session per viewer instead of restarting capture per batch: `WatchDeviceTargetFrames`
opens a `frames` session, renews its observation lease across pulls, publishes
newest frames, and closes the session on viewer exit or authority loss;
`WatchDeviceTargetH264Pictures` uses the same lifecycle in `h264` mode, requires
a keyframe first, refuses sequence gaps and stale continuations, and emits
heartbeats on an idle-but-started stream. Transport profiles now declare the
live channels their bound adapter implements (`live_capture`), projected from
the adapter's optional capture interfaces during inventory; remote surfaces
offer `h264-stream` only when the node reports that declaration.

*Alternatives.* Keep restarting `device frames` per batch: rejected, it pays
encoder/guard startup on every pull and cannot provide an H.264 continuation.
Add a new long-lived Bridge media channel: deferred; bounded Bridge dispatch
jobs with the node session preserving the existing typed allowlist, audit and
reach policy. Buffer frames unboundedly or drop H.264 pictures on backpressure:
rejected, JPEG should stay latest-frame and H.264 must fail closed on a gap.
Trust the node local session alone between pulls: rejected; every pull
reconfirms the control plane's Bridge reach and the node's local session is
renewed only for that confirmed pull.

*Remaining.* Delivery is still a sequence of bounded Bridge dispatch jobs, so
there is a pause between pulls even though capture is continuous on the node;
a persistent byte-stream channel across Bridge would remove that cadence if
the existing interactive-session transport is extended to media. Long-lived
remote Android guest sessions still need a persistent node session owner (this
decision provides the session/watchdog pattern, not the guest lifecycle or
placement dispatch). Physical TV playback/ADB-call qualification, licensed
redistributable media pins and signed macOS/Windows bundles remain external.
Covered by mediabundle bounds/round-trip/stale tests, node media session frame,
H.264, revocation, stale-delivery and inventory-declaration tests, media
handler/CLI tests, control-plane persistent-session frame/H.264/stale/surface
projection tests, Bridge dispatch manifest output declaration, regenerated
endpoints and CLI primitive evidence, and full API/CLI suites.


### D-073 — Isolated Android guests run on a persistent placement-selected node session (2026-12-22)

*Finding.* `StartIsolatedAndroid` always booted on the control plane, so a host
without a usable local hypervisor reported the guest unavailable even when a
trusted fleet node offered `linux-kvm`. `GuestPlacement` existed as a read-only
plan, and the Studio/Agent guest pool only knew how to call the local provider.
The guest's own isolated service was deliberately separate from the host's
primary service, so merely moving the boot to another node would not have made
the node's normal `device describe`, state, flow, frame and media verbs address
the guest.

*Decision.* Add a persistent node-side routed guest session behind the existing
Bridge dispatch/reach lane. `guest open` (`POST /api/v1/routed-guests`) accepts a
reach id, actor and Bridge-confirmed reach token, reserves a slot, boots a fresh
isolated Android guest through the existing provider, and attaches the guest's
bound adapter to the node's primary service as an exact per-device strategy
override; the guest record is copied into the primary inventory with local
route semantics, and the node maps the guest device id back to its reach id for
Bridge lease/reach checks. The node watchdog closes the guest on provider exit,
explicit `guest close`, a five-minute idle period or the thirty-minute lifetime;
closing removes the override, reach mapping and guest record and calls the
guest's own cleanup. `guest close`
(`POST /api/v1/routed-guests/{id}/close`) is idempotent for a matching reach
token. Normal node verbs and the D-072 persistent media lane now serve the
guest through the same adapter and guard paths as any local Android target.

Placement now selects the guest host instead of only printing a plan.
`Service.StartGuest` walks the ordered placement candidates: it tries a local
candidate through the existing local provider and falls back to a reachable
trusted Bridge candidate when local boot is unavailable, refusing rented/cloud
candidates that require cost approval. `GuestReadiness` reports available when
either a verified local provider or a reachable trusted fleet candidate exists.
The control plane opens the remote guest by holding a short-lived reach with
Bridge, dispatching `guest open`, and creating a synthetic remote service that
shares the control plane's registry, dispatch, lease and artifact clients; its
synthetic record uses the reach id as the local target id, the returned cross-node
serial as the selector, and the node as host so existing remote workspace,
agent-turn, frame, H.264 and flow routes work unchanged. Remote emulator surfaces
mark `Android` so Studio's isolated guest controls apply, and remote workspace
claims probe node state before taking the control-plane turn; human and agent
input then flow through the D-068/D-069 Bridge lanes. The Studio/Agent
`GuestPool` uses this placed opener and readiness when wired by the composition
root.

*Alternatives.* Route each verb to the guest's separate service: rejected, it
would duplicate every node endpoint and bypass the primary service's normal
route, guard and lease paths. Use a new long-lived Bridge media/session channel:
deferred; the persistent node session plus bounded Bridge jobs preserves the
typed allowlist, audit and reach model. Automatically select a rented cloud
node: rejected because cost consent is still required. Keep the guest record in
the persisted device database: rejected for now; a routed guest is ephemeral
and a process restart should not resurrect a dead temporary target.

*Remaining.* Only the Linux KVM guest runtime is implemented; Windows WHPX and
macOS HVF substrate candidates can be selected remotely but still fail locally
with `android_guest_runtime_unimplemented`. The control plane does not poll node
guest liveness between operations, so a node crash is observed by the next
operation or the guest pool's idle/lifetime close; the node watchdog enforces
its own 5m idle/30m lifetime bounds. Routed guest records are process-local and
remote guest delivery still uses bounded Bridge pulls for media. Physical TV
playback/ADB-call qualification, licensed redistributable media pins and signed
macOS/Windows bundles remain external. Covered by node routed-guest open/close,
Bridge-confirmed reach, normal state/observe/flow/frame/media serving, wrong-token
and unconfirmed-reach refusal tests, control-plane remote-guest placement open,
claim/input/close, synthetic record and reach-release tests, handler validation
and CLI open/close tests, placement readiness wiring tests, regenerated
endpoints and CLI primitive evidence, and full API/CLI suites.


### D-074 — Routed Android guest liveness is observed through an authenticated status probe (2026-12-22)

*Finding.* D-073 moved isolated Android guests onto a persistent node session
but left the control plane assuming the guest lived until its next operation or
pool close. The node watchdog could end a guest on provider exit, idle timeout
or lifetime, yet the synthetic remote target and its `Done` channel stayed open,
so Studio and Agent could keep presenting a dead guest and defer cleanup.

*Decision.* The node exposes an authenticated `guest status` probe
(`POST /api/v1/routed-guests/{id}/status`, CLI `device guest-status`) that
requires the reach token stored at open and a Bridge-confirmed reach. It reports
a structured answer instead of using an error for expected loss: missing
sessions return `alive:false` with `reason:"not_found"`, stopping sessions report
`closed`, and a guest whose runtime `Done` channel has closed reports `exited`.
Alive answers carry the guest id, serial, name, model, last-use time, idle
deadline and expiry. Reading status never refreshes the idle clock.

The control plane now polls status for each synthetic remote guest. Every probe
re-holds the reach briefly with Bridge and confirms the reach/node scope. A
reported `alive:false` closes the synthetic target's `Done` and removes its
record immediately; three consecutive transport/status failures do the same so
an unreachable node cannot keep a dead target visible. Explicit `guest close`
remains the path for owner-initiated teardown and the node watchdog remains the
authority for local idle/lifetime bounds. This supersedes the liveness limitation
recorded in D-073.

*Alternatives.* Push node exit events to the control plane: deferred; it would
add a long-lived event channel across Bridge, while bounded status probes reuse
the existing dispatch/reach allowlist and audit lane. Treat every probe error as
immediate loss: rejected because one transient Bridge failure must not destroy a
working guest; the three-probe bound keeps loss detection prompt. Refresh idle
time from status: rejected because liveness observation must not keep an unused
guest alive.

*Remaining.* Windows WHPX and macOS HVF local guest runtimes remain
unimplemented; routed guest records remain process-local; remote media still
uses bounded pulls; physical TV playback/ADB-call qualification, licensed
redistributable media pins and signed macOS/Windows bundles remain external.
Covered by node status authorization, no-idle-refresh, closed/not-found and
wrong-token/unconfirmed-reach tests; control-plane loss and repeated-unreachable
probe tests; handler validation and CLI request tests; regenerated endpoints and
CLI primitive evidence; and full API/CLI suites.


### D-075 — Isolated Android guests run through a substrate-driven cross-platform runtime (2026-12-22)

*Finding.* `resource-android-sdk` had a working Linux session path, but three
platform assumptions still blocked Windows WHPX and macOS HVF: guest session
launch hard-coded `substrate.LinuxKVM`, lifecycle locking returned "requires a
Linux KVM host" on non-Linux, and `guestRuntimeUnavailable` failed closed for
non-Linux while only Linux had process-child adoption. The Windows isolated
environment also inherited no `USERPROFILE`/`TEMP` or `SystemRoot`, which is not
a valid child environment there. These were runtime implementation gaps, not
missing features: the Android emulator supports KVM, WHPX and HVF.

*Decision.* Drive the guest plan from `substrate.GuestKind()` and let the
resource's `avd-session` runtime run for every guest substrate the shared model
declares (Linux KVM, Windows WHPX, macOS HVF), while `guestSubstrateUnavailable`
continues to report the substrate-specific prerequisite gap when the hypervisor
is absent. AVD lifecycle locking uses Unix `flock` on Unix and Windows
`LockFileEx` plus an in-process lock set on Windows. Guest process trees are
owned per platform: Linux keeps its child subreaper and process group, macOS
uses the detached session process group, and Windows assigns the emulator to a
job object with `KILL_ON_JOB_CLOSE` so a closed session kills helpers too.
Isolated Windows environments redirect `HOME`, `USERPROFILE`, `TEMP`, `TMP`,
`LOCALAPPDATA` and `APPDATA` into the private guest home and explicitly retain
host-only system variables (`SystemRoot`, `SystemDrive`, `windir`, `ComSpec`,
`PATHEXT`). `guestLaunchPlan`, `guestSubstrateStatus`/`guestSubstrateReady`, and
the session runtime now read the shared substrate kind rather than a Linux
constant; `status` and `kvm-check` report the substrate kind and readiness.

*Alternatives.* Keep routing all non-Linux guests to remote nodes: rejected
because it leaves local placement candidates that advertise WHPX/HVF
unlaunchable. Launch a separate macOS/Windows runtime backend: deferred until
live qualification shows the emulator session path needs platform-specific
launch flags; keeping one provider path avoids duplicate lifecycle logic.
Use raw OS-specific process cleanup without ownership: rejected because
Windows emulator helpers and macOS children could survive a closed session.

*Remaining.* The Windows WHPX and macOS HVF runtime paths are compile-verified
for `windows/amd64` and `darwin/arm64` and the Linux path is live-checked, but
they still need live qualification on real Windows/macOS hosts with an
installed system image. Routed guest records remain process-local, remote media
still uses bounded pulls, and physical TV qualification, media redistribution
pins and signed/bundled host artifacts remain external. Covered by resource
tests for substrate launch plans, guest runtime availability, isolated
environment scoping and exclusive lifecycle locks, existing Linux AVD/session
suites, and Windows/Darwin/Linux cross-compilation of the package and CLI.


### D-076 — Remaining control-plane topology policy reads declarations, not strategy IDs (2026-12-22)

*Finding.* Declared profile topology and route planning were in place, but
several control paths still branched on concrete strategy IDs: onboarding family
and retained target kind projection, ADB target detection, capture guidance,
relation canonicalization, and the wireless-debugging healer. A new adapter that
declared the same transport kind or optional capability still needed an ID
branch in the control plane.

*Decision.* Centralize the retained-record transport-kind fallback in
`recordTransportKind`/`recordProfileTransportKind`, add `recordHasTransportKind`
and `onboardingKindForRecord`, and drive onboarding family, retained
emulator/desktop/simulator reclassification, ADB target detection, capture
guidance, relation canonicalization and wireless-heal selection from declared
kinds. The wireless healer now scans the registry for any adapter implementing
the declared `WirelessDebuggingController` optional interface (scoped through
`DeviceScoped`), so renaming or adding an adapter requires no control-plane
branch. Protocol-specific identity/evidence and legacy retention rules remain
where they encode real claim semantics rather than transport policy.

*Remaining.* Protocol-specific claim/evidence paths still intentionally
recognize their own kinds; physical TV qualification, media redistribution pins
and signed/bundled host artifacts remain external. Covered by the existing
control, handler, device-workspace and surfaces suites plus a new test showing
the wireless healer uses an arbitrary-ID optional controller.


### D-077 — Remote live media crosses Bridge as a persistent session byte stream (2026-12-22)

*Finding.* D-072 removed per-batch capture startup by keeping the capture
pipeline resident on the node, but each viewer still dispatched a `device
media-pull` job and fetched a Bridge artifact on every batch. That made pull
cadence bound latency and kept a durable dispatch/artifact round trip in the
live video hot path. The existing Bridge interactive-session transport already
owner-authenticates, sequences, replays and back-pressures an opaque byte
stream; it simply had no typed media adapter.

*Decision.* Add a `device-media` Bridge session binding. The control plane
owns one observation lease, re-holds the Bridge reach, opens the session with
that binding, and sends a typed `bridgemedia.Open` first data frame carrying
the device identity, actor, lease token and mode. The node agent accepts only
that typed first frame, resolves the installed `device-control` CLI, and runs
it with an argv-only adapter (never a shell) to stream length-prefixed
`mediabundle` records. The control plane decodes records incrementally,
validates mode/session identity and H.264 keyframe/continuation invariants, and
renews the lease/reach while the stream is live; closing the session closes
the node-local capture under the same authority. Bridge session output extends
the read deadline so an output-only stream is not torn down by the idle timer.
Bound desktop/media sessions emit digest-only `Evidence` frames and no longer
write raw base64 payload chunks to audit; terminal output behavior is unchanged.
The control plane treats a first-record timeout or a node
`device_media_unavailable` close as unsupported and falls back to the D-072
bounded dispatch lane, so a rolling node upgrade does not break viewing.

*Alternatives.* Stream each frame through durable `RunEvent` log chunks:
rejected because it would persist media payloads in the run log and add a
SQLite write per chunk. Add a separate media WebSocket endpoint: rejected
because the Bridge session contract already owns flow control, reconnect and
reach binding. Open a shell session and call the CLI: rejected because the
media lane must not depend on shell parsing or terminal lifecycle.

*Remaining.* Physical TV playback/ADB-call qualification, licensed
redistributable media pins, signed/notarized macOS/Windows bundles, live
Windows/macOS guest qualification, and process-local routed guest records
remain external. Covered by mediabundle record framing tests, nodereach binding
and replay-deduplication tests, node media-session stream/evidence tests,
control-plane persistent stream/fallback tests, CLI media-stream tests, and the
control/handler/surfaces/CLI/agent/Bridge suites.


### D-078 — Control-plane routed guest metadata survives API restart (2026-12-22)

*Finding.* D-073 deliberately kept synthetic routed-guest records process-local
because a restarted process must not resurrect a dead temporary target. D-074
subsequently added an authenticated node liveness probe, so the missing piece
was not safety but durability: a control-plane restart dropped the synthetic
target, its owner/pool identity and the reach token while the node guest could
still be running. The reach token could not be stored in plaintext in SQLite
because device-control retires persisted lease tokens and keeps secrets only in
the credential authority.

*Decision.* Persist only synthetic control-plane guest metadata in
`device_control_routed_guests`: reach/node/actor, device serial/name/model,
owner, optional pool key and studio flag, launch plan, expiry and optional exact
agent-turn binding. Store the Bridge reach token in the auth store's credential
authority under a SHA-256 digest identity, never in SQLite. `GuestStartRequest`
carries the caller's pool identity into `StartGuest`; remote opens commit the
metadata after a successful node open, and an admitted agent turn records its
exact binding. `RestoreRemoteGuests` loads rows after the Bridge dispatch/lease
clients are wired, drops expired/tokenless rows, rebuilds the synthetic remote
service and target, reuses the stored reach credential for liveness/close, and
re-establishes a saved agent binding through `ShareDeviceTarget`.
`GuestPool.RestoreRoutedGuests` reclaims Studio boot ids and Agent run slots and
restarts the normal session watcher; entries that no longer fit or are expired
are closed. Explicit close and reported liveness loss both delete the metadata
row and authority token. Node-side guest processes still end with their node
API process because the provider owns them through its stdin lifetime; that is
correct process ownership, not a missing persistence layer.

*Alternatives.* Persist the reach token in SQLite or a plaintext sidecar:
rejected because it violates the established secret boundary. Restore node-side
guest records without a live provider handle: rejected because the owned guest
process is already gone after a node API restart. Keep control-plane records
ephemeral: rejected now that the D-074 status probe can verify and promptly reap
restored targets, making persistence safe as well as useful.

*Remaining.* Live Windows WHPX and macOS HVF guest qualification, physical TV
playback/ADB-call qualification, licensed redistributable media pins and
signed/notarized macOS/Windows bundles remain external. Covered by credential
authority round-trip, control-plane restart/restore/liveness/agent-binding/
cleanup tests, explicit-close cleanup, and `GuestPool` Studio restoration tests.


### D-079 — One persistent input bridge serves all Android ADB input (2026-12-22)

*Finding.* The pinned on-device `InputBridge` already avoided spawning a JVM per
action for the workspace viewer, but ordinary agent, flow and CLI actuation still
ran `adb shell input` for every key, tap, swipe or text step. On the Moto G7 a
single `adb shell input keyevent` took ~437 ms (10 calls: 4.367 s), while the
same bridge delivered warm actions in ~20 ms. A 30-key flow now completes in
2.567–3.038 s (9.9–11.7 actions/s end-to-end) instead of ~13 s.

*Decision.* Treat the persistent input bridge as the Android ADB adapter's input
delivery path for every caller, not a workspace-only mode. One per-identity
state is shared by all short-lived adapter scopes, serialized by the existing
input gate, started lazily after an SDK/`input.jar` probe, and closed after five
seconds idle. The bridge protocol gains a bounded base64 `text` command so text
keeps the same escaping contract. Inputs outside the bridge's coordinate, key or
text bounds and devices that cannot host the bridge fall back to `adb shell
input` only when the bridge could not be established before any command was
sent. A failure after a command is sent is uncertain delivery and is never
replayed through the fallback.

*Alternatives.* Keep workspace-only acceleration: rejected because the agent and
flow path is where the per-action latency dominates. Spawn a fresh bridge per
action: rejected because startup (~600 ms) exceeds the one-shot `adb shell input`
cost it would replace. Inject events through hidden `InputManager` APIs from a
new helper: rejected because the existing pinned bridge already delegates to the
device's own `Input` command, carries the same shell authority and is digest
checked by the adapter. Fall back to `adb shell input` after a failed bridge
send: rejected because the action may already have reached Android.

*Remaining.* Live qualification covers the Moto G7 only; the TV and physical
fleet still need qualification, and observation latency (`uiautomator dump`
~1.66 s) is the next bottleneck to measure and reduce.

### D-080 — Benchmarks are declarations, and experiments stop early by declared rules (2026-12-22)

*Finding.* Device Control had task-specific verification harnesses (flows, DC7 suite, acceptance probes) but no general, data-driven way to screen observation/control configurations against a portable benchmark. External suites (WebArena, OSWorld, AndroidWorld, ScreenSpot, MiniWoB++, BrowserGym, Gymnasium) each own their environments and resets, so reimplementing them inside Device Control would duplicate owners and drift.

*Decision.* Add `internal/benchmarks` with one embedded declaration file (`catalog.yaml`, optional operator overlay) and an experiment engine over benchmark × controller arms. Declarations carry family, level, surface, status, metric direction/unit/target, protocol and the required controller; unavailable entries must state what setup is missing, and only available entries are runnable. The local playground is a synthetic public page (no device authority) with a token-scoped in-process oracle; the scripted managed-browser controller is a harness baseline, not a vision model. Early stopping is explicit and reproducible: hard gates before trials, target-met, below-target after patience, failure caps, global trial/wall/action/cost budgets and successive halving (`ceil(active/eta)`), with every failed/invalid trial retained in the denominator and events streamed over SSE with sequence-based replay. External suites are declared as `external-command` adapters that plug in their own environment and report one typed JSON outcome rather than being reimplemented.

*Alternatives.* Hardcode the twelve games as one monolithic test: rejected because benchmarks and suites change independently and unavailable entries would be indistinguishable from runnable ones. Put external suites behind a new scenario or service: rejected for this slice because Device Control already owns browser/device sessions and the adapter contract is data, not another runtime. Run every configuration for the full trial budget: rejected because the point of screening is to stop arms that are gated, below target, or clearly dominated without spending remaining budget.

*Remaining.* Only four local playground games have runnable fixtures and the scripted browser controller; the other eight are `planned`, the eight external entries remain `requires_setup` pending adapter configuration and live qualification, and the engine currently runs arms sequentially on one managed browser. Multi-objective Pareto reporting, model/graph controllers, parallel workers and TV/Android/desktop cohorts remain open.

### D-081 — Local playground is complete; external suites plug in through a typed adapter and experiments report a Pareto frontier (2026-12-23)

*Finding.* D-080 left eight playground fixtures as declarations, no external
executor, a sequential scripted-only service path and a single scalar winner.
That made the benchmark useful only as an early slice, not as the screening
mechanism for configurations.

*Decision.* Complete the local playground with deterministic seeded fixtures
and scripted harness baselines (2048 expectimax, snake BFS with flood safety,
dino jump timing, flappy gap policy, pong intercept, tetris placement heuristic,
rhythm due-time keys, minesweeper constraint deduction). Keep each fixture's
layout/state contract declared in the page oracle so non-scripted controllers
can replace a policy without changing the benchmark. Implement the
`external-command` controller as one process per trial with a typed JSON
request/response, honest handling of nonzero exit, malformed JSON, non-finite
metrics and timeout, and process-group termination so cancellation does not leak
children. Allow operator overlays to make an external entry available by
declaring `adapter_command`. Dispatch controllers through a `CompositeRunner`
so external-only experiments need no managed browser, and renew the managed
browser claim while long trials run. Record a per-benchmark Pareto frontier over
the primary metric, success rate, wall time, cost and actions instead of hiding
trade-offs behind one scalar winner.

*Alternatives.* Keep planned entries as declarations: rejected because the
concrete games are cheap, deterministic and directly probe the reactive,
planning and execution behaviors the control layer needs. Let an external
adapter write its own result into SQLite: rejected because the experiment owner
must own trial lifecycle, denominators and early stopping. Emit only the scalar
winner: rejected because routing needs the trade-off set (for example a faster
lower-scoring configuration versus a slower high-scoring one).

*Remaining.* Built-in external entries stay `requires_setup` until an operator
configures and live-qualifies an adapter. The scripted baselines measure the
browser path and planning policies, not language/vision models; model, prompt
and graph controllers remain next. Physical TV/Android cohorts still need their
own qualified controllers.

### D-082 — Device Control's main skill is progressive disclosure by surface (2026-12-23)

*Finding.* The main skill had grown into a large command menu that repeated
almost every transport and app-data verb before the agent knew which surface it
was using, while `device surface` already returns per-transport guidance and
references.

*Decision.* Keep `skills/device-control/SKILL.md` as a short router: choose the
intended surface, make the first capability/surface read, then read exactly one
reference under `skills/device-control/references/` (browser, Android, desktop,
physical devices, goals/flows/programs). Keep authorization, no-self-approval,
physical-test-access policy, no-raw-protocol, honest verification and learning
rules in the top-level skill; move detailed per-surface command tables and
app-data mechanics into the references. The API remains the authority for exact
transport guidance and `docs/reference/cli-commands.md` for arguments.

*Alternatives.* Keep one large menu: rejected because it spends context on
surfaces the agent did not choose and duplicates API-owned guidance. Split into
separate skills: rejected because the scenario owns one usage skill and
references are read on demand without changing skill routing or learning scope.

*Remaining.* Keep references in sync with API-owned guidance when a transport
changes; no separate validator currently guards reference drift beyond the
existing docs/reference procedures.

### D-083 — Configuration recommendations are aggregated from stored experiment snapshots (2026-12-23)

*Finding.* Experiments persisted per-trial measurements and a Pareto frontier,
but the catalog could not answer "which measured configuration should I use for
this benchmark?" without a caller re-reading and recomputing every experiment.
Stale `running` rows could also remain visible if the startup sweep could not
update them.

*Decision.* `GET /api/v1/benchmarks` now includes `recommendations`, computed by
`internal/benchmarks` from stored experiment snapshots. Arms are grouped by
configuration key derived from controller kind, version and options (display
names and labels do not split behavior), failed trials stay in the denominator,
and each configuration reports trials, valid/passed counts, success rate,
median/p95/best metric, actions, wall time, actions/second, cost and whether the
median meets the benchmark target. Ranking follows the benchmark metric
direction with success rate and wall time as tie-breakers; unmeasured arms are
excluded and an interrupted/stored-running experiment is reported honestly.
A stored `running` experiment with no live runner in the process is reported as
`interrupted` by Get/List even when the startup sweep could not update the row.

*Alternatives.* Recompute in every client: rejected because clients would drift
on aggregation and direction semantics. Persist a materialized recommendation
table: rejected for now because experiment volume is small and query-time
aggregation keeps one source of truth. Include failed/unmeasured arms in the
winner set: rejected because a fast failure is not an improvement.

*Remaining.* Context-scoped filtering (platform/app/task class) and a learned
router over the recommendation/experiment store remain; current aggregation is
global per benchmark and treats all recorded contexts as comparable evidence.

### D-084 — A bounded local Ollama controller benchmarks model policies on turn-based fixtures (2026-12-23)

*Finding.* The scripted controllers measured the browser path and deterministic
policies, and external adapters could wrap a suite, but experiments could not
compare an actual model configuration through the same fixtures, early-stop
policy and recommendation aggregation.

*Decision.* Add the `ollama-browser` controller for the turn-based playground
fixtures (`2048`, `minesweeper`). Gate probes the configured Ollama endpoint
(`/api/tags`) and model before any trial, so an unavailable local model is an
honest `gate_failed` arm rather than a hidden scripted fallback. Each turn sends
compact synthetic game state and the legal action vocabulary to `/api/chat`
with bounded `num_predict` and temperature 0 by default; the response must parse
to one JSON action and pass the same legality validation as the page. One
invalid response gets one corrective retry with the validation error; a second
invalid response fails the trial. Add an optional page-enforced `max_moves`
budget so a model can be screened cheaply on long games. Record
`inference_calls`, `input_tokens`, `output_tokens` and wall time on trials,
arms and recommendations. Default per-decision timeout is 60 s because a cold
local model load observed ~16 s while a warm decision was ~0.33 s.

*Alternatives.* Let the model drive a reactive game directly: rejected for now
because 25–110 ms game ticks are far below local model turn latency; those games
need scripted/tracker/perception policies or a configurable graph. Fall back to
a scripted action when the model response is invalid: rejected because it would
silently inflate model quality; an invalid response is recorded as a failure.
Send screenshots to a VLM from the start: rejected for this slice because the
turn-based fixtures have a compact declared state contract and the first goal is
comparable model policy measurement over the existing browser path; a vision
controller is a separate configuration with its own token/time costs.

*Remaining.* Only `2048` and `minesweeper` are supported model fixtures; vision,
prompt/graph composition, more providers, parallel arms and offline replay
remain. The current prompt is one system/user turn per decision without memory;
prompt and memory variants can become versioned controller options next.

### D-085 — Controller search spaces feed the experiment engine, and routing applies hard evidence gates (2026-12-23)

*Finding.* Experiments and recommendations could compare hand-written arms, but
"find a good configuration" still required a caller to enumerate every arm by
hand, and "which measured configuration should I use here?" had no query. A
router that only sorts by score would hide cost/latency/safety trade-offs and
could recommend an unmeasured or ineligible configuration.

*Decision.* Declare search spaces as data (`SearchSpace`: base controller spec,
option dimensions, `grid` or seeded `random` sampler, candidate cap), expand
them deterministically into ordinary `ControllerSpec` arms, and hand them to the
existing experiment/early-stop engine; persist the `optimization` summary with
the experiment. Keep routing a separate, evidence-only read over the aggregated
recommendations: hard constraints (`max_wall_ms`, `max_cost_micros`,
`max_inference_calls`, `min_success_rate`, `require_target`, allowed/excluded
kinds) filter first, the first remaining ranked configuration wins, every
rejection carries its reason, and the decision reports the metric and relative
gap to the best measured configuration. No eligible evidence returns
`routed:false`; unknown base kinds, bad constraints or a missing target fail
closed. Add `prompt_style` and `history` as recorded model configuration options
so prompt/memory variants are searchable like any other option, and surface the
same catalog, playground, recommendations and recent experiments in Studio
`/benchmarks` using the existing operator-protected APIs. Fixes along the way:
recommendations now report cost and per-trial averages (cost was previously
omitted from the aggregate) and CLI controller specs no longer parse numeric
`1`/`0` as booleans.

*Alternatives.* Hardcode candidate lists in a script: rejected because search
spaces then drift from experiments and are not reproducible from a result.
Build a separate optimizer loop: rejected because the experiment owner already
implements gates, early stopping, budgets, freshness and persistence; the
optimizer is only expansion plus the same run. Let the router pick the global
winner regardless of constraints: rejected because constraints are eligibility
gates, not soft preferences. Have the UI compute its own recommendations or
read SQLite: rejected because the API already owns aggregation and permissions.

*Remaining.* Evidence is still aggregated globally per benchmark, not scoped by
platform/app/task/hardware context; search spaces vary controller options but
cannot yet describe graph/composite component pipelines, vision policies, or
parallel arms; offline observation replay and external adapter qualification
remain. Studio displays the live playground and recommendations but has no
in-page form for editing search spaces yet (CLI/API declaration is the source).

### D-086 — Agent architectures are declarative graphs over typed components, and evidence is scoped by context (2026-12-23)

*Finding.* Controller options could vary observation mode, prompt and memory,
but they could not express an architecture: a deterministic policy, a local
model, a router, a verifier and an executor composed differently. The runtime
architecture described in research (observer → transformer → memory → policy →
router → verifier → executor) was prose rather than an executable, measurable
object, and routing evidence was global per benchmark even though the same
configuration behaves differently by platform, application, task and hardware.

*Decision.* Add `internal/agentgraph`, a small typed execution engine for
declarative graph specifications: nodes declare an id, component type, ordered
inputs, optional guard condition and component config; the engine validates
known types, references and acyclicity, executes nodes in deterministic
dependency order, persists per-node state across ticks, enforces cancellation,
and records per-node executions, skips, errors, calls, tokens and duration.
Add the `graph-browser` benchmark controller for the turn-based playground
fixtures: it maps the node vocabulary to fixture-backed handlers
(`observer.oracle`, `transformer.project`, `memory.recent`,
`policy.heuristic`, `policy.ollama`, `router.rule`, `select.first`,
`verifier.action`, `executor.browser`), validates node configs before trials
and only probes Ollama when a graph actually contains `policy.ollama`. A
minesweeper heuristic reports a `confident` flag from certain constraint
deductions versus fallback guesses (zero-clue cells now participate), so a
cascade graph can guard the model node and skip inference entirely on confident
turns; trial evidence records `evidence.graph.nodes` plus tick totals. Also
add bounded experiment `context` declarations plus context-scoped
recommendation filtering and `route --context` constraints, so evidence can be
scoped to platform/app/task/hardware and an unmatched context returns an honest
`routed:false` instead of borrowing unrelated measurements.

*Alternatives.* Hardcode each candidate architecture as another controller
kind: rejected because every variation would add code branches and no
component-level attribution. Let the model or handler self-report cost: rejected
because per-node calls/tokens/duration must be engine-owned evidence. Run every
policy node in a graph and let the router pick the output: rejected for the
first slice because it would pay the model cost on turns the router could skip;
`when` guards make skipping part of the declared topology. Scope context by
overwriting global recommendations: rejected because global and scoped evidence
answer different questions; context filtering happens at read time from stored
snapshots.

*Remaining.* Graph components currently cover only oracle observation and the
two turn-based fixtures; visual/OCR/VLM observers, continuous-control graphs,
partial/conditional node config, graph-level search-space dimensions and
held-out router evaluation remain. Persistent interactive agent sessions with
steering are still separate from benchmark graphs.

### D-087 — Persistent interactive agent sessions own goal, context, observations, batched actions and steering (2026-12-23)

*Finding.* One-shot CLI calls (`device follow`, `device tap`, `flow run`) and a
synchronous bounded agent run could execute work, but there was no persistent
object a coding agent or person could return to with retained goal, context,
selected modalities and steering, nor a way for a human to pause or take over
without abandoning or reconstructing the run. The ChatGPT architecture also
called for session-level `observe/act/steer/pause/resume/cancel/takeOver/release`
semantics rather than only primitive commands.

*Decision.* Add an operator-owned in-memory session manager in the control
service (`/api/v1/agent-sessions`, CLI `agent-session`) with explicit state
(`active`, `paused`, `taken_over`, `cancelled`), automation flag, bounded
context, goal, selected live observation modalities, steering notes, action
history and monotonic replayable events. `observe` returns compact state and
semantics projections (bounded control list, counts, omitted fields) and honest
`not_projected` items naming `device follow` for other live modalities;
supplying modalities updates the persistent selection. `act` accepts an ordered
batch of coordinate-free actions (up to 32), refuses pointer-coordinate gestures
and confirmed steps, acquires one lease for the batch, maps each action onto the
existing flow step/validation owner and checks session state before every
action; `take_over`/`cancel` cancel the batch context so an action in flight is
interrupted, and `pause` stops at the next boundary. `steer` appends a correction
or replaces the goal; `configure` updates goal/context/modalities without
discarding history; `take_over` disables automation while observation stays
available, and `release` returns control. Sessions are process-owned like active
runs and end on API restart or cancel; no durable DB schema is added in this
slice. Along the way, fixed `RunDesktopOwner` so cancellation while still
fenced returns cleanly instead of surfacing `context.Canceled`, which had made
owner quiescence fail and left a provider lifecycle fence closed after an
interrupted restart.

*Alternatives.* Persist sessions in SQLite immediately: deferred because
actions, leases and safety state are process-owned; a restart must not resume
mid-action authority, so durable session snapshots would need a stale-state
protocol first. Let `act` pass arbitrary flow steps including coordinates:
rejected because coordinate-free control is the session contract; use a flow for
raw gestures. Execute the whole batch as one multi-step flow: rejected because
it cannot honor pause/takeover between actions; per-action flows under one lease
provide checkpoints while preserving one lease. Emit raw semantics JSON: rejected
for context economy; the compact projection bounds controls while preserving
actionable identity/state fields. Let sessions own the device turn continuously:
rejected; short lease per batch matches existing authority and avoids an idle
session occupying exclusive control.

*Remaining.* Sessions are not yet persisted across API restarts and do not yet
consume steering automatically in a delegated autonomous goal loop; compact
observation projection covers `state` and `semantics` while logs/console/
network/property remain live stream gaps; delegated `run-goal` inside a session
and a Studio session UI remain.

### D-088 — Interactive sessions are durable, stale-action safe, and own delegated steering runs (2026-12-23)

*Finding.* D-087 sessions lived only in process memory, so an API restart erased
the interactive context and an action batch planned before a steering/configure
mutation could execute against a newer plan. There was also no way to hand an
entire goal to the bounded agent loop from inside a session, and four live
observation channels still returned only a `not_projected` gap.

*Decision.* Persist each agent session snapshot in
`device_control_agent_sessions`, writing after every mutation and rehydrating on
`NewWithDB`. A non-terminal session restored after an API restart becomes
`suspended` with automation disabled, its active run marked `interrupted`, and a
new revision appended; `resume` re-arms it. Every action batch and delegated run
must carry `expected_revision` matching the snapshot it was planned against, so
a retry after success or a plan overtaken by steering/configuration returns 409
`agent_session_stale` without actuating. Steering present in the caller's
snapshot is acknowledged at batch start; steering appended mid-batch stops the
batch at the next action boundary. Add `POST /api/v1/agent-sessions/{id}/run`
(`agent-session run`) to delegate the session goal to the existing bounded agent
loop in the background through internal before/after-iteration hooks: pause and
suspension wait without losing the run, takeover/cancel interrupt it, and new
steering is marked consumed and passed into the planner world model at the next
iteration boundary. Add compact bounded projectors for `logs`, `property`,
`console`, `network` and `screenshot`, reusing the declared reader interfaces,
the shared live CDP channel and the evidence-owning capture flow; screenshot
returns evidence metadata and optionally a bounded inline data URL. Session
selections may include one-shot direct modalities such as screenshot.

*Alternatives.* Resume restored sessions as active automatically: rejected
because actions and leases are process-owned and a restart must not silently
resume mid-action authority. Persist a separate event table: rejected for this
slice because bounded in-snapshot events preserve replay and revision around
the one record that is mutated under a lock. Let the session run bypass the
existing agent loop: rejected because lease, validation, readback and evidence
belong to that owner. Build a second streaming implementation for the new
projectors: rejected; they reuse the declared readers/CDP channel/capture flow
and only compact the result.

*Remaining.* Sessions are not yet shown in Studio, delegated runs use the
current planner/direct routes (no session-specific decomposition or voice
input), and `recording`/`sensor`/`performance` still return honest
`not_projected` items. Multi-worker benchmark execution, offline observation
replay, graph component expansion and physical-device session qualification
remain open.

### D-089 — Benchmark rounds parallelise across independent arms with isolated worker sessions (2026-12-23)

*Finding.* Screening a benchmark × controller matrix ran every arm trial
serially, so a four-arm browser experiment paid four trial wall clocks even
though the arms are independent and the managed browser already supports
isolated sessions per owner. A single shared `ScriptedRunner` page could not be
used concurrently, and early stopping must still observe each arm's completed
results rather than racing a later trial of the same arm past a target.

*Decision.* Add a bounded `workers` count (1–16, default 1) to experiment and
optimization requests and the CLI. Each screening wave schedules at most one
trial per active arm and executes those trials across at most `workers` worker
slots concurrently. `TrialSpec.Worker` carries the zero-based slot, and
`ScriptedRunner` lazily opens and reuses one managed browser session per slot,
closing every session when the experiment ends. Results are applied and events
emitted in deterministic scheduling order so SSE sequences, budget accounting,
early stopping, winner selection and persisted records stay reproducible. The
worker count is recorded in `experiment.environment.workers`.

*Alternatives.* Give every trial a fresh browser session: rejected because
cold browser startup and claim overhead would dominate short playground trials.
Parallelise all trials of an arm in one wave: rejected because a target or
failure stop could then be overtaken by in-flight trials of the same arm. Use
one shared browser page behind a mutex: rejected because it serialises action
and observation latency while pretending to add workers. Silently ignore a
non-concurrent executor's lack of thread safety: rejected; executors can read
`TrialSpec.Worker` and own isolation per slot, and stateful executors must do
so before claiming concurrent support.

*Remaining.* Wall/action/cost budgets are checked before each wave, so a
concurrent wave may overshoot a very tight action or cost budget by its
in-flight trials; `max_total_trials` accounts for pending wave tasks exactly.
Offline observation replay, graph component expansion, external-adapter live
qualification and physical-device qualification remain open.

### D-090 — Frame observation traces are recorded per trial and replayed offline against declared perception detectors (2026-12-23)

*Finding.* Evaluating a perception change (threshold, crop, detector,
resolution) required rerunning live browser trials, and no trial retained the
observations that produced a decision. Perception and policy evaluation need a
cheap offline loop over captured observations without contacting a browser,
device or model endpoint, while remaining honest about the observation source.

*Decision.* Add `record_trace` to `scripted-browser` for the `reaction-time`
and `whack-a-mole` frame loops; any other controller, observation mode or
fixture fails closed. A trace is a bounded deterministic per-label reservoir
(up to 16 positive and 16 negative entries, 32 total; JPEG data URL <=128 KiB)
of frames with the fixture phase, oracle label, dimensions, bytes and SHA-256,
persisted in `device_control_benchmark_traces` and referenced from trial
evidence as `trace_id`/`trace_entries`. Add a declared `replay_detectors`
catalog vocabulary (`green-target`, `brown-mole`) and an offline evaluator that
decodes each stored frame, runs the requested detector, compares the decision
with the recorded oracle label, reports confusion counts/accuracy/precision/
recall/mean and p95 decision latency plus bounded predictions, and persists
evaluations in `device_control_benchmark_replays`. Expose list/get/replay/list
through the operator API and `benchmark traces|trace|replay` CLI. Labels are
fixture logical state at frame capture time; visual-vs-logical render lag is
reported as disagreement rather than hidden.

*Alternatives.* Store base64 frames inside the experiment JSON: rejected
because list/get experiment responses would balloon and every mutation would
rewrite the payload. Record every frame: rejected because a 2 s loop at 5 ms
polling produces hundreds of frames; per-label reservoirs keep rare positive
frames bounded. Derive the label from the detector under evaluation: rejected
because it would make replay tautological. Reuse the live browser for replay:
rejected because offline replay's purpose is to avoid device/browser cost.

*Remaining.* Turn-based recorded-state decision replay, model-backed perception
detectors and graph-level replay remain; detector agreement includes browser
render latency because labels come from fixture logical state.

### D-091 — Turn-based trials record ordered state+action traces replayed by declared state policies (2026-12-23)

*Finding.* D-090 replayed frame-perception observations but turn-based game
agents (`2048`, `minesweeper`) still required live browser trials to compare
policies. Their fixtures publish exact oracle state maps, so decisions can be
evaluated offline if the state seen and action taken are recorded together.

*Decision.* Extend observation traces to source `state` for `2048` and
`minesweeper` when `record_trace=true` on `scripted-browser`, `graph-browser` or
`ollama-browser`. Record up to 512 ordered entries (64 KiB per entry) holding
the fixture state map and canonical action (direction or reveal/flag+row/col).
Add declared `replay_policies` (`heuristic-2048`,
`deduction-minesweeper`) and evaluate them over recorded states with matched/
mismatched/errors counts, action agreement and mean/p95 latency. Replay requests
accept `{"policies":[...]}`; frame detectors on state traces, state policies on
frame traces, and wrong-fixture evaluators fail closed. Record each graph host
action only on the observation that produced it so skipped/guarded policy ticks
do not create phantom decisions.

*Alternatives.* Replay only frame traces: rejected because turn-based policies
would still need live games for every comparison. Store the policy output
instead of the input state: rejected because offline replay must test a
different policy on the same observations. Replay through a headless game
simulation: rejected for this slice because recorded-state decision replay is
cheaper and honest about open-loop limits; closed-loop simulation remains a
separate capability.

*Remaining.* Model-backed detectors/policies (e.g., offline Ollama decisions),
graph-level replay over recorded states, and turn-based trace hooks for the
remaining games (`snake`, `tetris`, `chrome-dino`, ...) remain open.

### D-092 — Recorded turn-based states can replay an Ollama model policy offline (2026-12-23)

*Finding.* D-091 replayed deterministic state policies over recorded traces,
but evaluating local model quality, prompt style or history on the same states
still required live browser games. The trace already stores every state map and
prior actions, and the `ollama-browser` controller already owns prompt, JSON
validation and token accounting, so an offline model policy can reuse that
contract without touching the device.

*Decision.* Extend `ReplayRequest` with an optional `model` declaration
(`id` and `ollama-browser` options). For state traces, probe the endpoint and
model via `/api/tags`, construct the same fixture prompts with recorded prior
actions as history, validate each JSON action through the existing
one-corrective-retry path, and report a `kind: "ollama"` policy result with
model/prompt/history, inference calls, input/output tokens, action agreement
and end-to-end decision latency. When `model` is declared without named
`policies`, only the model runs; named policies plus model evaluate both. Model
replay on frame traces and model declarations on frame traces fail closed, and
the CLI exposes the declaration as `--model` flags.

*Alternatives.* Reimplement a separate Ollama prompt/validator for replay:
rejected because prompt/validation drift would make live and replay measurements
incomparable. Replay model predicates on frame traces: rejected because this
slice's model policy vocabulary is turn-based state; frame perception needs a
separate image-message contract. Run models closed-loop from recorded actions:
rejected because recorded states do not follow model actions; open-loop decision
agreement is explicit and honest.

*Remaining.* Offline Ollama policies and frame vision detectors are implemented, while
graph-level replay of recorded states, trace hooks for remaining games and
closed-loop simulation remain open.

### D-093 — Frame traces can replay an Ollama vision detector offline (2026-12-23)

*Finding.* D-092 replayed Ollama decisions over recorded turn states, but
perception comparisons on recorded frames only had deterministic detectors.
The model option contract and `/api/chat` path already support images, so a
declared vision model can score a frame trace's oracle labels with the same
token/latency accounting and corrective retry as live model controllers.

*Decision.* Interpret a `model` declaration on a frame trace as an Ollama
vision detector (`kind: "ollama-vision"`). Build a fixture-specific prompt
asking for `{"positive": true|false}` for ready/mole vs waiting/empty frames,
send the stored JPEG as an Ollama image, validate the boolean response with one
corrective retry, and report confusion counts, `model_errors`,
accuracy/precision/recall, per-frame latency, inference calls and tokens in
`results`. When `model` is declared without named `detectors`, only the model
runs; detectors plus model evaluate both. Extend `ollamaMessage` with optional
`images`; keep the option vocabulary and CLI flags shared with state replay.

*Alternatives.* Introduce a separate vision-replay request shape: rejected
because one `model` declaration with source-dispatched behavior keeps the
operator contract small. Reuse the deterministic detector interface for models:
rejected because model calls need context, retry, error and token fields.
Silently raise `max_tokens`: rejected; the model error is reported honestly and
callers choose a budget large enough for thinking models (live qwen3-vl:4b
needed 256 tokens rather than 24).

*Remaining.* Graph-level replay over recorded states, trace hooks for remaining
games, closed-loop simulation and physical-device session qualification remain
open.

### D-094 — Declared agent graphs replay offline over recorded state traces (2026-12-23)

*Finding.* D-091/D-093 allowed offline replay of individual deterministic,
model and vision policies, but comparing whole agent architectures (observer,
projection, memory, routing, model guards, verification and execution) over
recorded states still required live browser games. The agentgraph engine and
graph-browser handlers are already topology-driven, so only state feeding and
action capture need to change for replay.

*Decision.* Add `graphs: [{id, spec, options}]` to `ReplayRequest` for state
traces and a repeatable CLI `--graph <yaml|json>`. Evaluate each graph by
constructing the normal agentgraph engine and `graphHandlers` with a replay
host derived from `graphBrowserHost`: each recorded state becomes the oracle
observation, `History` returns recorded prior actions for `memory.recent`,
`ValidateAction` canonicalizes through existing verifiers, and `ExecuteAction`
captures the canonical action instead of browser input. Validate specs with the
same `resolveGraphConfig` rules, probe Ollama only when the graph contains
`policy.ollama`, and report action agreement/errors/latency plus ticks,
duration and per-node telemetry. Graphs declared without named policies run
alone; graphs with `model` options inherit the `ollama-browser` option
vocabulary; graphs on frame traces fail closed.

*Alternatives.* Write a second graph interpreter for replay: rejected because
topology validation, ordering, guards and telemetry belong to `agentgraph`.
Replay graphs against re-simulated game state: rejected for this slice because
recorded-state decision replay is deterministic, cheap and honest about open-
loop limits; closed-loop simulation is a separate capability. Execute browser
actions in replay: rejected because offline replay must not touch devices or
browsers.

*Remaining.* Trace hooks for remaining games (`snake`, `tetris`, ...),
closed-loop game simulation and physical-device session qualification remain.

### D-095 — Trace hooks and deterministic replay policies cover every playground fixture (2026-12-23)

*Finding.* D-091 covered recorded-state replay for `2048` and `minesweeper`
only. The remaining six turn-based games already have deterministic scripted
solvers and compact oracle states, so their decisions can be recorded and
replayed offline the same way if actions are canonicalized and wall-clock
cooldown decisions are handled honestly.

*Decision.* Extend `record_trace` to `scripted-browser` on `snake`,
`chrome-dino`, `flappy-bird`, `pong`, `tetris` and `rhythm` (graph/model
controllers remain limited to `2048`/`minesweeper`). Record canonical action
strings: directions for snake, `space`/`wait` for dino and flappy, `up`/`down`/
`wait` for pong, `up`/`left`/`right`/`space` for tetris, and lane keys `d/f/j/k`
for rhythm. Record every decision including `wait` where the decision is a
pure function of the state (`chrome-dino`, `pong`, `tetris`); for games whose
actuation depends on a controller-local wall-clock cooldown or note tracking
(`snake`, `flappy-bird`, `rhythm`), record the state and action at each actual
press so replay evaluates the state-to-action decision rather than an
unrecorded cooldown timer. Add declared replay policies
`heuristic-snake`, `heuristic-chrome-dino`, `heuristic-flappy-bird`,
`heuristic-pong`, `heuristic-tetris` and `heuristic-rhythm` reusing the same
solver functions as the scripted loops and reporting action agreement/errors/
latency.

*Alternatives.* Record only key presses for every game: rejected for dino/pong/
tetris because `wait` is a meaningful state-dependent decision that should be
scored. Reimplement solvers inside replay: rejected because policy drift would
make live and replay agreement meaningless. Simulate full closed-loop games
from recorded actions: rejected for this slice; recorded-state replay is
open-loop and honest about that limit.

*Remaining.* Closed-loop deterministic simulation, Android screen-sleep
readback anomaly and broader physical-device qualification remain open.

### D-096 — Closed-loop deterministic fixture simulation and offline simulated-policy experiments (2026-12-23)

*Finding.* Offline replay scored policies against recorded states only, so it
could not tell how a different policy or prompt would change future states,
game length or score. The eight turn-based fixtures are fully described by
seeded deterministic mechanics, so they can be modeled in Go and evaluated
closed-loop without a browser or device while still using the declared policy
and benchmark contracts.

*Decision.* Add one simulator vocabulary (`simulators` in the catalog) with
deterministic Go models of `2048`, `minesweeper`, `snake`, `chrome-dino`,
`flappy-bird`, `pong`, `tetris` and `rhythm` matching each fixture's rules,
tick/step semantics and mulberry32 seed consumption order. Add
`POST /api/v1/benchmarks/simulations` supporting three explicit modes: declared
policies over explicit/derived seeds (with summaries including median/mean/best
metric and decision latency), one explicit action script, and closed-loop
replay of a recorded state trace using its persisted fixture `seed` (reporting
state match rate and first divergence). Persist evaluations in
`device_control_benchmark_simulations`, expose list/get endpoints and CLI
`benchmark simulate|simulations|simulation`, and declare the
`simulated-policy` controller kind so the existing experiment engine (seeds,
early stopping, budgets, Pareto frontiers, recommendations and routing) can
screen and optimize policies offline with no managed browser. Models state
their honest limits: continuous fixtures advance one fixed tick per decision,
tetris has no wall-clock gravity, and trace replay reports divergence instead
of hiding missed browser ticks.

*Alternatives.* Execute the browser fixture in headless Node for simulation:
rejected because it adds a runtime/browser dependency, ties offline evaluation
to DOM timing and cannot seed-rebuild recorded traces without the page.
Reimplement solvers inside the simulator: rejected; simulated policies call
the same declared solver functions as live/replay so policy drift is
impossible. Treat open-loop agreement as a closed-loop outcome: rejected;
recorded states cannot reveal the result of different actions.

*Remaining.* Held-out task sets, learned context routing, additional physical
device qualification and the Android screen-sleep readback anomaly remain open.

### D-097 — Closed-loop trace replay exposed and fixed two live 2048 fixture bugs (2026-12-23)

*Finding.* Replaying a live `2048` state trace through the seeded Go simulator
matched the initial grid and first four moves, then diverged. Investigation
found two bugs in the browser fixture itself: `anyMove()` called the mutating
`move()` helper to probe legal directions, so every published state had also
been slid left/up by the probe; and the vertical move branch reversed the
`ArrowDown` column twice, effectively moving tiles the wrong way. These bugs
corrupted live 2048 play and made the browser fixture disagree with the solver
and simulator.

*Decision.* Make direction evaluation pure (`slideDirection` returning a new
grid; `move` assigns it on change; `anyMove` never mutates) and map the
bottom-to-top slide result once in the vertical branch so ArrowUp and ArrowDown
are both correct. Lock the Go down-move semantics and the fixture's pure probe
with regression tests. Requalify on the restarted scenario: live trace seed
108057 now replays 241/241 states at 1.0 agreement with matching metric 512 and
outcome; live minesweeper trace seed 108274 matches 2/2 states and metric
0.0185; a live `heuristic-2048` trial reaches the same 512 tile as the
simulator.

*Alternatives.* Reverse-engineer the buggy probe/down behavior into the
simulator: rejected; that would preserve corrupted gameplay and hide two real
fixture defects. Weaken trace comparison to ignore the board: rejected; exact
state agreement is the fidelity check that found the bugs.

*Remaining.* Other continuous games can still diverge honestly where
wall-clock tick sampling is not reproducible; practice/held-out trace suites
and physical-device qualification remain.

### D-098 — Android screen verification trusts wakefulness and uses a narrow screen-state probe (2026-12-23)

*Finding.* On the Moto G7 (Android 10), `KEYCODE_SLEEP` enters
`mWakefulness=Dozing` and `mHalInteractiveModeEnabled=false` immediately, but
`dumpsys power` keeps reporting `Display Power: state=ON` for ~8.4 s during the
doze transition. The old `screenState` regex returned `on` whenever any line
matched ON/Awake, ignoring the authoritative wakefulness line, so
`screen`/`sleep` waited the full 5 s timeout on a full `ReadState` loop and
failed even though the device was already non-interactive and would later
report `Display Power: state=OFF`.

*Decision.* Make `screenState` parse wakefulness and display power explicitly
instead of first-match regexes: contradictory duplicates fail closed;
Awake is on unless display power explicitly says OFF; Asleep/Dozing/Quiescent
are off even with `Display Power: state=ON`; Dreaming is on only when
`mHalInteractiveModeEnabled=true` (preserving Android TV ambient-mode
readiness), otherwise off; devices without wakefulness fall back to display
power. Add the declared optional `strategy.ScreenStateReader` narrow contract
and prefer it over `StateReader.ReadState` in screen flows, `Service.Screen`
and `readDeviceTargetScreen`, using only `dumpsys power` plus the keyguard
probe and opportunistically keeping a focused window package for Home
verification. Tests cover parser precedence/contradictions, the narrow probe
call set, and narrow-reader preference.

*Alternatives.* Increase the sleep timeout past 9 s: rejected as the primary
fix because it hides wrong parser semantics and multiplies the ~1.1 s full
`ReadState` probes. Treat `Display Power: state=ON` as on during Doze:
rejected; it contradicts `unlockDisplayReady`/`workspaceScreenReady` and
reports a non-interactive device as ready. Treat Dreaming as always off:
rejected because Android TV ambient mode legitimately runs with an awake,
interactive display while power reports Dreaming.

*Verified live.* Restarted scenario on the Moto G7: direct `device screen
sleep` verified in 3.0 s (`on` -> `off`, matching/verified), `wake` in 2.9 s;
a session's `screen`/`wake`, `screen`/`sleep`, `screen`/`wake` actions all
passed at ~3 s each with state observation reporting `on`.

*Remaining.* Richer session delegation/voice, `recording`/`sensor`/
`performance` projectors, held-out routing datasets and broader physical
target qualification remain.

### D-099 — Held-out task sets and router-gap evaluation over stored evidence (2026-12-23)

*Finding.* Routing could choose the best measured configuration under hard
constraints and scope evidence by context, but it could not answer whether a
router policy generalizes: there was no declared held-out task split, no
train/holdout isolation, and no report of the gap between a policy's selection
and the best configuration on unseen tasks. Measuring routing on the same
evidence used to fit it hides overfitting and leaves the "gap to best" claim
unfalsifiable.

*Decision.* Add declarative `task_sets` to the catalog (overlay-mergeable and
overlay-only capable) with `train`/`holdout` context selectors, optional
`benchmarks` restriction, and `strip_context_keys` scope-only keys removed from
task features. Held-out membership always wins: any experiment matching
`holdout` is excluded from training, even if it matches `train`. Evaluation
tasks are the distinct `(benchmark, context)` pairs in held-out experiments
with valid measurements. Add five declared router policies: `global`,
`context-exact`, `context-nearest` (Jaccard similarity over context key=value
pairs, similarity-weighted metric, hard-constraint filtered per training task),
`rules` (ordered `when`/`config_key` rules with global fallback) and the
non-deployable `oracle` upper bound. Evaluate every policy against the best
eligible measured configuration on each held-out task under the same hard
constraints, reporting `uncovered`, `unrouted`, `constraint_violations`,
`optimal_rate`, `coverage_rate`, `mean_metric_gap`, `mean_relative_gap`,
`max_relative_gap` and per-task selection/measurement evidence. Persist results
in `device_control_benchmark_route_evaluations`; expose
`POST/GET /api/v1/benchmarks/route-evaluations`, get-by-id, catalog `task_sets`
and `route_policies`, and CLI `benchmark evaluate-router`,
`router-evaluations`, `router-evaluation` (with `--request` for rules
documents). Recommendations and route evaluation now read all stored
experiments rather than silently truncating at the bounded list API's 100-row
page.

*Alternatives.* Evaluate on the same evidence used for selection: rejected
because the gap is then zero by construction and cannot detect overfitting.
Strip every selector key unconditionally: rejected because asymmetric selectors
(such as holdout by platform) would erase real task features; explicit
`strip_context_keys` keeps split metadata out of task features without magic.
Let a rule select a config that violates constraints: rejected; rules validate
the config against training evidence and held-out eligibility is reported as a
violation with no gap score. Invent a score for uncovered selections: rejected;
unmeasured selections stay `uncovered` and `scored` excludes them.

*Verified live.* Ran matched `simulated-policy` experiments for `2048`
(`max_moves=40` metric 32 vs `max_moves=120` metric 128) on training contexts
(`linux/chromium`, `windows/edge`, `split=train`) and held-out contexts
(`linux/chromium`, `macos/safari`, `split=holdout`). Catalog task set
`simulated-context-holdout-v1` evaluated 2 training / 2 holdout experiments /
2 held-out tasks: `global`, `context-exact`, `context-nearest` and `oracle`
selected `simulated-policy:640ba6909925` (gap 0, optimal rate 1.0); a `rules`
request selecting `simulated-policy:ad8ce678fab9` reported
`mean_metric_gap=96`, `mean_relative_gap=0.75`, `max_relative_gap=0.75`,
`optimal_rate=0`, per-task gap 96, while its companion `oracle` stayed at 0;
evaluation + persistence + CLI/HTTP took 19 ms. Tests cover nearest beating
global on context tasks, held-out outlier exclusion, exact/rules/fallback/
oracle behavior, constraint violations, uncovered/unrouted handling, catalog
task-set validation/overlay merge, service persistence and handler/CLI flows.

*Remaining.* Applying an evaluated router policy at request time for new tasks,
richer learned routers (decision trees/bandits) and broader physical-device
qualification remain open.

### D-100 — Deployable router policies can route new task contexts (2026-12-23)

*Finding.* Held-out router-gap evaluation could score policies against the best
known held-out configuration (D-099), but a policy could not be applied to a
new task: `benchmark route` only selected the best evidence strictly filtered
by exact context containment, so an unseen context returned `routed:false` even
when a context-nearest or declared-rules policy had been evaluated as useful.

*Decision.* Add `RouteWithPolicy` and `Service.RouteUsingPolicy` plus
`POST /api/v1/benchmarks/{benchmark}/route-policy` and CLI `benchmark
route-policy <benchmark>`. A request carries `policy`, target `context`,
optional hard `constraints`, optional `task_set_id` and optional inline
`strip_context_keys`. Runtime selection shares the evaluation evidence builder
and policy selector: with a task set, the train selector is required, holdout
evidence is excluded and task-set strip keys are applied; without one, all
stored evidence is eligible (with optional strip keys). The `oracle` policy is
refused because it depends on held-out outcomes. Decisions report `routed`,
`selected`, `selected_config_key`, `selection_source`, optional `rule_index`,
training `evidence`, `reason` and `evaluated_at`; no eligible training
configuration returns `routed:false` with a reason rather than a fallback.
CLI accepts `--policy`, repeated `--context`, `--task-set`, repeated
`--strip-context-key`, route constraint flags, or `--request <yaml|json>` for
rules documents.

*Alternatives.* Let `oracle` route production requests: rejected; it selects
using held-out measurements that do not exist for a new task. Reimplement
nearest/rules selection for runtime routing: rejected; sharing
`buildRouteTrainingEvidence` and `selectRoutePolicy` guarantees evaluation and
runtime cannot drift. Require exact context evidence in `benchmark route`:
rejected as the only path because it cannot route unseen contexts that a
similarity or rules policy can handle.

*Verified live.* On the restarted scenario with the stored training/holdout
`simulated-policy` 2048 evidence from D-099:
`benchmark route-policy 2048 --task-set simulated-context-holdout-v1 --policy
context-nearest --context platform=linux --context app=chromium` routed to
`sim-large` (`simulated-policy:640ba6909925`, training median 128 tile, 2
trials) in 0.08 s; `global` on `macos/safari` routed to the same config in
0.02 s; a rules request selecting `simulated-policy:ad8ce678fab9` routed to
`sim-small` with training median 32 tile in 0.02 s; `--allowed-kinds
scripted-browser` returned `routed:false` with "no training configuration
satisfies the constraints"; `--policy oracle` was refused with "not deployable".
Tests cover runtime selection, constraints, task-set scoping, oracle refusal,
errors, stored-evidence service use, handler and CLI request merging.

*Remaining.* Richer learned routers (decision trees/contextual bandits) and
broader physical-target qualification remain open.

### D-101 — Learned router policies: context decision tree and LinUCB contextual bandit (2026-12-23)

*Finding.* D-099/D-100 supplied declared policy baselines (`global`,
`context-exact`, `context-nearest`, `rules`), but none *learned* a model from
training task outcomes. A learned router needs a normalized objective across
contexts, a bounded claim about generalization, and an inspectable artefact
that can be evaluated held-out and applied at runtime.

*Decision.* Normalize each training task's eligible measured configurations to
a per-task reward in [0,1] (1 best, 0 worst or missing/ineligible) respecting
metric direction and hard constraints. Add two deployable learned policies in
the shared evaluation/runtime selector: `context-tree` greedily builds a
deterministic binary tree over context `key=value` equality splits maximizing
weighted mean normalized reward, bounded by `max_depth` (0–8, default 3) and
`min_samples` (1–64, default 2), storing the best per-leaf configuration and
returning the tree in `RoutePolicyEvaluation.Models[benchmark]`; `context-linucb`
fits ridge per-configuration linear models (LinUCB) over bounded binary context
`key=value` features plus bias, selecting highest predicted reward plus
`alpha * sqrt(x^T A^-1 x)` with configurable `alpha` (default 0.2), `ridge`
(default 1.0) and `max_features` (default 64), returning feature/pair metadata.
Candidates are bounded deterministically to 32 configurations by mean reward,
policy options are validated strictly, both policies fall back to `global` when
no eligible training measurements exist, and runtime `route-policy` returns the
fitted `model`. Default evaluation now includes both learned policies.

*Alternatives.* Treat missing/ineligible measurements as successes: rejected;
they get reward 0 so uncovered configurations are not rewarded. Implement only
hand-authored rules: rejected; cannot generalize beyond declared splits. Use
unregularized least squares for the bandit: rejected because small context
matrices are singular; ridge regularization plus partial-pivot Gaussian
elimination keeps selection deterministic. Hide fitted models: rejected; tree
structure and bandit feature metadata make learned decisions inspectable.

*Verified tests/live.* Unit tests with three training contexts where two
configurations trade wins show `context-tree` splits on `app=chromium` (depth
1) and both learned policies achieve 3/3 optimal held-out selections with gap 0
while `global` scores 2/3 with mean gap 10 / relative gap 0.111; task-set
scoping, constraint exclusion, max_depth 0 degradation, runtime `route-policy`
model output and strict option validation are covered. Live on the restarted
scenario over the stored D-099 simulated-policy 2048 evidence: default
evaluation ran six policies in 0.08 s; `context-tree` produced a 2-sample/2-
candidate depth-0 root leaf selecting the held-out winner (gap 0);
`context-linucb` fitted 4 context feature pairs and selected the same winner
(gap 0); `route-policy --policy context-tree` and `--policy context-linucb`
returned fitted models and routed to `sim-large` (training median 128 tile) in
0.02 s each.

*Remaining.* Online contextual-bandit updates from live routing outcomes,
richer hybrid feature models and broader physical-target qualification remain.

### D-102 — Durable route feedback, adaptive model refit and regret/drift state (2026-12-23)

*Finding.* D-100/D-101 could apply and evaluate learned router policies, but
runtime decisions were ephemeral and live outcomes never influenced future
routing. Without a durable decision/outcome link there is no honest way to
measure selection regret, detect drift, or evolve a fitted model from
production evidence.

*Decision.* Persist every `Service.RouteUsingPolicy` decision with a
`decision_id`, policy, context, task-set scope, constraints and selected
configuration. Add `RouteFeedbackRequest`/`RouteFeedback` and operator endpoints
`POST/GET /api/v1/benchmarks/route-feedback`, `GET route-feedback/{id}`,
`GET route-decisions[/{id}]` and `GET /api/v1/benchmarks/router-state` (CLI
`route-feedback`, `router-feedbacks`, `router-feedback`, `route-decision`,
`route-decisions`, `router-state`). Feedback is scored against the best eligible
configuration known for the same benchmark/context under the decision
constraints, recording normalized `reward` in `[0,1]`, `regret = 1 - reward`,
metric/relative gap, optimality and best-known evidence. Successful measured
feedback is converted into the existing experiment evidence shape and joins
runtime training evidence for the same benchmark/task-set scope after task-set
train/holdout isolation; task-set live target contexts inherit missing train
selector keys. Failures remain in adaptive state/regret with reward 0 and never
fabricate a metric. Learned policies refit through the existing selector and
persist the resulting `model` with a per-stream `model_version`. Adaptive state
summaries group by `(benchmark, policy_id, task_set)` and compare recent versus
previous windows (`drift_window` default 5, bounded 1–50) to classify
`improving`/`degrading`/`stable`/`insufficient`; cumulative and mean regret are
persisted via the feedback stream. Held-out route evaluation deliberately stays
isolated from live feedback so historical comparisons remain reproducible.

*Alternatives.* Keep models mutable only in process memory: rejected because
restarts and audits would lose the decision/outcome lineage. Inject feedback
into held-out evaluations: rejected to avoid contaminating benchmark splits and
breaking reproducibility. Fabricate a worst metric for failures: rejected;
failures are explicit reward-0 observations without fake measurements. Store
only cumulative counters: rejected because rolling drift and inspectable
per-outcome gaps/models are required for diagnosis.

*Verified tests/live.* Unit/service tests prove a learned `context-linucb`
route initially selects `fast` on `linux/firefox`, a live feedback metric 10
yields gap 60, relative gap 0.857, reward 0.143, regret 0.857, version 1 with a
refitted model, and the next route selects `model`; decision/feedback/model
state survives a service restart. Summary tests cover improving/degrading/
stable/insufficient drift, validation covers missing/unknown decisions, bad
metrics, failures, notes and held-out/train isolation. Handler tests cover all
new endpoints and CLI tests cover request merging/validation. Live on the
restarted scenario: rules-small route selected `sim-small` in 0.08 s; ten
outcomes (five metric 32, five metric 128) recorded in 0.02 s each; state showed
10 observations, mean reward 0.625, mean regret 0.375, cumulative regret 3.75,
recent regret 0, previous regret 0.75, regret drift -0.75 and drift improving;
a context-linucb decision returned refitted model version 1 (2 samples) in
0.02 s.

*Remaining.* Richer hybrid/feature-expansion contextual models, automatic
outcome capture from live sessions/flows, and broader physical-target
qualification remain.

### D-103 — Graph-level search dimensions vary node configuration, guards and topology (2026-12-23)

*Finding.* D-085/D-086 made controller search spaces and declarative agent
graphs executable, but search dimensions could only set flat controller
options. Agent architectures therefore could not be optimized as architectures:
node config, memory limits, router guards/defaults or node types required
hand-written controller arms.

*Decision.* Extend `SearchDimension` with optional `path`: a dot-separated path
inside `base.options` whose segments resolve map keys, numeric array indexes or
array elements carrying an `id` field. Candidate generation deep-copies base
options before applying dimensions, so nested graphs are never mutated across
candidates; path structure and duplicate destinations are validated during
normalization and fail closed before trials. Graph semantics continue through
the existing `graph-browser` resolver/gate. `OptimizationSummary.Dimensions`
preserves the path and the generated controllers retain labels, so every
experiment remains traceable to its declared space. No new optimizer loop is
introduced: graph variants expand into ordinary arms and inherit targets,
budgets, early stopping, Pareto frontiers and recommendations.

*Alternatives.* Add a graph-specific search API: rejected because ordinary
`SearchSpace` already owns expansion and max-candidates bounds. Mutate the
shared base graph while generating candidates: rejected because combinations
would leak into each other and the caller's document. Allow arbitrary JSON
pointer syntax only: rejected as unnecessary; dotted map/array IDs cover graph
nodes and router rules cleanly while keeping documents readable. Search node
addition/removal immediately: rejected for this slice because the base schema
describes fixed nodes; varying node type/config/guard values already exercises
meaningful topology and schedules, while structural add/remove can become a
future `op` mutation.

*Verified tests/live.* Unit tests prove nested node config dimensions
(`prompt_style`, memory `max`), topology defaults (`route.config.default`),
numeric and id-addressed array paths, base-graph immutability and fail-closed
validation (missing nodes, scalar traversal, empty/whitespace segments,
out-of-range indexes, duplicate destinations, empty base options). A service
optimization test runs two cascade graph candidates against a fake Ollama:
guard `true` skips the model node (0 calls) while guard `false` reaches the
model endpoint, both completing through the experiment engine. Live on the
restarted scenario, `cascade-guard-live-warm` varied
`graph.nodes.route.config.rules.0.value` over `[true,false]` on `2048`
(`max_moves=2`, local `mistral-nemo:12b-instruct-q4km`): both arms reached
metric 4; `true` skipped `policy.ollama` on 2 ticks (0 calls/tokens, 159 ms)
and `false` executed it twice (2 calls, 201 input / 12 output tokens, 654 ms);
the optimizer selected `cascade-001`. An earlier cold-model run honestly timed
out at 60 s on the model arm and was rerun with the warm model/timeout, leaving
the partial experiment as recorded evidence.

*Remaining.* Visual/OCR/VLM observers and continuous-control graph components,
structural add/remove mutations and graph-aware architectural search operators
remain extension work.

### D-104 — Visual frame graph components: frame observer, declarative color detector and reactive click policy (2026-12-23)

*Finding.* The graph runtime could compose oracle-state observers and turn-based
policies, but frame-based playground fixtures (`reaction-time`,
`whack-a-mole`) could only use hardcoded scripted loops. There was no
data-declared visual perception → decision → action path and no per-node
telemetry proving which visual component did the work.

*Decision.* Add three typed frame components to the graph vocabulary:
`observer.frame` captures a bounded browser frame into an image observation;
`detector.color` scans declared logical 800×600 regions with configurable
offsets, `min_matches`, and inclusive RGB/difference threshold predicates and
returns the first matching center; `policy.reactive` converts a detector result
into `click` (detector center or fixed `click` point) or `wait`, with optional
node-state `cooldown_ms` to throttle repeated clicks. `graph-browser` now
supports frame fixtures alongside turn-based fixtures, validates component
input types and fixture/component compatibility before trials (frame graphs
require observer.frame, detector.color, policy.reactive and executor.browser;
turn-based graphs reject frame nodes; frame graphs reject state nodes), and
runs a frame-graph loop that ticks until the fixture publishes a result. Frame
actions validate finite 800×600 `click` or `wait` targets through the same
executor/evidence contract; no oracle state is read by the frame pipeline and
all existing scripted baselines remain unchanged.

*Alternatives.* Keep extending hardcoded scripted loops per fixture: rejected
because perception, thresholds, layout and timing would remain variants in
code rather than searchable graph data. Reuse the oracle map inside a visual
graph: rejected for this component path because the purpose is pixel-grounded
control; frame graphs restrict nodes to visual components and tests verify a
neutral frame waits while a green frame triggers one click. Use a VLM for every
reaction: rejected as the default; local color detection is millisecond-scale
and free, while VLM/OCR components can plug into the same graph later.
Hardcode reaction-time/mole coordinates in handlers: rejected; regions,
offsets and predicates live in graph config, and the same detector serves both
fixtures.

*Verified tests/live.* Unit tests cover frame graph execution with a fake
session (neutral first frame waits, green second frame clicks once, metric
120.5, 2 ticks and per-node executions), mole detection at a declared region
(center 600,440 region 8 matched 5), cooldown behavior, fixture/component
mismatch rejection, malformed predicate/center/offset/matches/click/cooldown
configs and input-type validation. Live on the restarted scenario over the
managed browser: `reaction-visual.yaml` measured **62.6 ms**, metric passed,
1 action, 113 ticks, 113 observations, zero errors and zero inference calls;
`whack-visual.yaml` (9 regions, `cooldown_ms=80`) measured **9 hits / 0 misses,
6.44 hits/sec**, 1.61 s wall, 151 ticks, zero errors and zero inference calls.

*Remaining.* OCR and VLM observer components, continuous-control/target-tracking
nodes, colored-target geometry beyond declarative regions/offsets, and
structural graph add/remove search operators remain extension work.

### D-105 — Blob detection, linear target tracking and pixel-only aim-trainer graphs (2026-12-23)

*Finding.* The D-104 visual graph could only inspect declared fixed regions.
`aim-trainer` places a blue target at a random position on every hit, so it
could not run as a frame graph without oracle coordinates, and no component
retained target motion across ticks for continuous control.

*Decision.* Add `detector.blob`, a bounded ROI scanner that samples logical
800×600 pixels on a stride, groups color-matching pixels into connected
components and returns the largest blob's centroid, pixel area and bounding box.
Extend color predicates with `min_blue_over_red`/`min_blue_over_green` gates.
Add `tracker.linear`, a stateful node with exponential velocity smoothing
(`smoothing`), teleport reset (`reset_distance`), staleness (`stale_ms`) and
bounded look-ahead (`horizon_ms`, 0–1000 ms) that returns observed and predicted
coordinates. Add `policy.tracker` to click observed or predicted coordinates
with warm-up (`min_samples`) and cooldown state. Allow frame fixtures
`aim-trainer` alongside `reaction-time`/`whack-a-mole`; frame graphs may compose
`observer.frame`, detector (`color`/`blob`), optional `tracker.linear`, frame
policy (`reactive`/`tracker`) and `executor.browser`, while turn-based fixtures
reject all frame/tracker nodes. The frame host still supports click/wait only
and never reads oracle state.

*Alternatives.* Hardcode an aim-trainer blue-target scan in the scripted runner:
rejected because geometry and thresholds would not be searchable graph data and
would duplicate `detector.color`. Add fixed regions covering every possible
target position: rejected as brittle and inaccurate. Use a VLM for every click:
rejected for latency/cost; local blob detection handles this at millisecond
scale while VLM components can plug in later. Treat each frame independently
without a tracker: rejected because continuous-control targets need velocity and
teleport handling; the tracker is a separate composable node so direct and
tracked graphs can be compared.

*Verified tests/live.* Unit tests cover blue blob detection in/out of ROI and
min-pixel filtering, velocity smoothing/prediction/jump reset/miss handling,
policy cooldown/warm-up, malformed configs and input typing, plus a full
pixel-only aim-trainer graph that detects and clicks the target centroid with
per-node telemetry. Live on the restarted scenario over the managed browser:
full graph `aim-visual-graph.yaml` (`stride=6`, `cooldown_ms=80`) reached **10
hits / 0 misses, 13.46 targets/sec**, 10 actions, 62–68 ticks, zero node errors
and zero inference calls in 0.78 s. Without a cooldown the same graph produced
stale reps (10 hits / 48 misses, accuracy 0.172) because frames repeated before
repaint; explicit cooldown fixed it without hiding the issue in code.

*Remaining.* OCR/VLM observer components, moving-target fixtures that exercise
`horizon_ms` live (pong/runners), and richer tracker filters (Kalman/occlusion
handling) remain extension work.

### D-106 — Structural graph search variants add, remove and rewire graph nodes (2026-12-23)

*Finding.* D-103 path dimensions could vary existing node config, guards and
node types, but could not add, remove or reconnect nodes, so topology changes
still required hand-written controller specs and could not be screened as one
search space.

*Decision.* Add declarative `variants` to `SearchSpace`. A `GraphVariant` names
an `option`, optional graph `path` (default `graph`) and ordered `operations`
using `add_node` (node map), `remove_node` (id), `set_inputs` (id + inputs) and
`set_output`. Variants apply in order to a JSON deep copy of the graph document
in `base.options` before scalar dimensions are overlaid; variants multiply the
search space (variant fastest in grid expansion), label candidates with
`labels.variant`, and persist normalized variants in the optimization summary.
Generation validates variant options, operation shapes, node ids, duplicate
adds/missing removals, final graph through the same graph validator and
fail-closed structural errors before any trial runs; base options are never
mutated.

*Alternatives.* Only full replacement graph documents as variants: rejected
because small topology deltas would duplicate whole graphs and lose clear
operation intent. Mutating scalar `graph.nodes` paths with replacement arrays:
rejected because it cannot reference existing nodes reliably and is hard to
validate. Separate topology generator code per benchmark: rejected because the
experiment engine and graph validator already own validity; declarative
variants keep benchmark owners unchanged.

*Verified tests/live.* Unit tests cover variant ordering with dimensions,
add/remove/rewire structure, base immutability, invalid graphs and all
fail-closed validation paths, plus a service optimization where direct and
tracked reaction graphs both run and pass. Live on the restarted scenario:
`aim-visual-structural` expanded two variants (`direct` and `tracked`) on
`aim-trainer`; both ran pixel-only with 10 hits / 0 misses and zero node errors
(`direct` 13.34 targets/s, `tracked` 13.26 targets/s), and the optimizer selected
`aim-visual-001` (direct). Persisted optimization reported `space_size=2`,
`candidate_count=2` and both normalized variants.

*Remaining.* Structural operators are add/remove/rewire/output over graph
documents; automatic node-config synthesis, cross-graph factorial composition
and mutation-aware caching remain extension work.

### D-107 — OCR perception and typed-action frame graphs for typing-test (2026-12-23)

*Finding.* Frame graphs could perceive color blobs and targets but could not
read text or type text. `typing-test` still had to read the prompt from the
oracle state map, so text recognition and input were not part of the searchable
agent architecture and could not be benchmarked from pixels.

*Decision.* Add `observer.ocr`, a local tesseract-backed frame observer that
crops a declared logical 800×600 ROI, nearest-upscales it (default 2×), invokes
tesseract TSV mode with configured language/psm and bounded timeout, parses
line/word/confidence rows, and returns normalized text, lines, logical word
centers/sizes, weighted confidence and duration. Add `policy.text`, which
consumes `observer.ocr`, normalizes text (`trim` or `collapse`, default
collapse), emits a wait on empty text, enforces `max_chars` (default 500), and
optionally attaches a focus `[x,y]`. Extend the frame browser host with a
canonical `text` action that optionally clicks focus, increments actions and
submits text through the managed browser session. `typing-test` is now a frame
fixture with a closed component set (`observer.frame` → `observer.ocr` →
`policy.text` → `executor.browser`); visual click graphs reject OCR/text nodes,
typing graphs reject detectors/trackers, and turn-based fixtures reject all
frame nodes. The tesseract binary defaults to `tesseract` and can be overridden
with `DEVICE_CONTROL_BENCHMARK_TESSERACT`.

*Alternatives.* Read typing-test text from fixture state and keep OCR as a
replay-only detector: rejected because the task must be solvable from pixels
and graph components should be composable. Use a VLM for OCR: rejected as the
default for crisp UI text because local tesseract is deterministic, ~110 ms and
free; VLM observer components remain useful for visual understanding but not
needed for fixed-font text. Allow OCR/click nodes to mix freely in any frame
graph: rejected for fail-closed fixture/component compatibility and clarity.

*Verified tests/live.* Unit tests cover tesseract TSV parsing (lines, weighted
confidence, min-confidence filtering), ROI/scale cropping, OCR/text policy
normalization, empty/oversized text, text action validation (focus/empty/length)
and all malformed OCR/policy configs, input typing and fixture mismatches, plus
a full typing-test graph trial using an injected OCR result that focuses the
input, types normalized text once and records per-node telemetry. Live on the
restarted scenario over the managed browser: `typing-ocr-graph.yaml` solved all
four typing-test sentence seeds (1–4) with accuracy 1.0, one tick, two actions
(focus click + text), zero node errors and zero inference calls; OCR took
111–114 ms per frame, total wall ~218 ms, and metrics were 10,762–12,468 WPM
(first run 11,506.85 WPM, experiment `5257944b-3d8c-461b-bf29-d27c4c8f1c0f`).

*Remaining.* VLM observer/policy components and OCR confidence-driven retry or
word-box target selection remain extension work; arbitrary-language packs
depend on installed tesseract language data.

### D-108 — Continuous keyboard control graph: dual blob/tracker chains, policy.control and live pong prediction (2026-12-23)

*Finding.* The frame runtime could click and type but could not drive a
continuous keyboard-controlled target. `pong` still relied on a hardcoded
state-based runner even though its ball and paddle are visually distinct, and
`tracker.linear` prediction had no live moving-target qualification.

*Decision.* Extend frame graphs with a continuous-control component set:
`observer.frame` → two independent `detector.blob` → `tracker.linear` chains
(ball and paddle) → `policy.control` → `executor.browser`. Add red-dominant
channel-difference predicate `min_red_over_blue` for amber ball detection. Add
`policy.control`, which requires exactly two `tracker.linear` inputs (target
then actuator), compares target predicted coordinates (when present) against
actuator observed coordinates on `axis` (`x`/`y`), applies a bounded `deadband`
and `cooldown_ms`, and emits a bounded `key` action with configurable
negative/positive keys (defaults `ArrowUp`/`ArrowDown` or
`ArrowLeft`/`ArrowRight`). Extend the frame host with canonical `key` actions
whitelisted to arrows, Space, Enter and Escape (`up`/`down`/`left`/`right`/
`space` aliases normalize). `pong` is now a frame fixture with a closed
component set requiring at least two trackers, `policy.control` and
`executor.browser`; visual click graphs, typing/OCR graphs and turn-based
fixtures reject control nodes (and vice versa). No oracle state is read.

*Alternatives.* Hardcode a pong vision loop in the scripted runner: rejected
because perception, prediction horizon, deadband and action mapping would not
be searchable graph data. Reuse `policy.tracker` for keys: rejected because
target tracking and actuator tracking are distinct typed inputs; a generic
two-input control policy keeps the graph contract clear. Allow arbitrary key
strings: rejected; a bounded canonical whitelist avoids unsafe or accidental
key injection. Use oracle ball velocity for prediction: rejected because the
graph must run from pixels and tracker state; live qualification uses
`horizon_ms=100`.

*Verified tests/live.* Unit tests cover blob detection predicates, dual-chain
pong graph execution on a synthetic frame (amber ball below white paddle emits
`ArrowDown` once with all node telemetry), control decisions (predicted target,
deadband, cooldown, x-axis keys, missing target/actuator), key action
normalization/whitelist, policy configs and fixture/component mismatches, and
the control fixture requires two trackers. Live on the restarted scenario over
the managed browser: `pong-control-graph.yaml` (`horizon_ms=100`, `stride=4`,
deadband 14, cooldown 25 ms, `poll_ms=5`) returned **10/10 serves (100%)**,
zero misses, 321 key actions, 1,592 ticks/observations, zero node errors and
zero inference calls in 19.2 s; experiment
`09aac0cd-d9cb-48bf-bdbe-ffcf5a60722f`.

*Remaining.* VLM observer components and richer tracker/occlusion filters
(Kalman/occlusion handling) remain extension work; other continuous fixtures
(Dino/Flappy) can reuse the dual-tracker control contract.

### D-109 — VLM detector graph component and per-controller trial timeout override (2026-12-23)

*Finding.* The graph runtime had deterministic visual detectors and OCR but no
model-based visual understanding component, so VLM perception could only run in
offline trace replay. Live VLM trials also expose longer latency than fixed
benchmark protocol timeouts (the local `qwen3-vl:4b` image projector without
GPU offload takes ~20 s per image), causing honest timeouts before a first
action.

*Decision.* Add `detector.vlm`, a frame detector that encodes the current frame
as raw base64 JPEG (quality 80), sends a system+user prompt with the image to
the configured Ollama model, validates structured JSON for `mode: presence`
(`{"found": bool}`) or `mode: point` (`found` plus `x`/`y` inside 800x600), and
retries once with corrective feedback on invalid output. It requires a
non-empty prompt (<=2000 chars), composes with `policy.reactive`/`tracker.linear`
as a detector input, marks the graph as model-using (Gate probes Ollama and
evidence records model/endpoint/calls/tokens), and carries calls/tokens on the
node's engine telemetry. Frame visual fixtures allow it; typing/control frame
sets and turn-based fixtures reject it. Add controller option
`trial_timeout_ms` (100–600,000) validated fail-closed in request validation
and used by the experiment runner to override the benchmark protocol timeout
for that arm; expose CLI `--trial-timeout-ms` plus model tuning flags
`--max-tokens`, `--timeout-ms`, `--temperature` on `benchmark run`.

*Alternatives.* Build a separate VLM controller: rejected because VLM is one
perception component that should compose with trackers, policies, verifiers
and executors. Use the fixed offline vision replay prompt only: rejected
because live graph nodes need task-specific prompts and direct integration with
actions. Increase benchmark protocol timeouts globally: rejected because it
would slow deterministic gates and split budgets from controller needs; a
per-controller override is explicit and bounded. Hardcode a specific model or
endpoint: rejected; controller options keep it data-driven.

*Verified tests/live.* Unit tests cover VLM presence detection with a fake
Ollama server (two ticks: waiting→click, image payload without data URL prefix,
per-node calls/tokens and global inference accounting), point-mode coordinate
validation with one corrective retry and exhaustion failure, prompt/mode/input
validation, model requirement/probe and fixture incompatibility, plus experiment
timeout override validation and propagation. Live on the restarted scenario:
the reaction-time VLM graph with `qwen3-vl:4b` and `trial_timeout_ms=90000`
returned success with 1 action, 2 ticks, 3 inference calls, 3,640 input / 270
output tokens, zero node errors and reaction metric 30,352 ms; experiment
`ac07fa1b-2d6a-4c6e-b88f-24cfde58d8ec`. Two earlier attempts with the default
15 s timeout failed honestly with zero actions (`2121efdd-...`,
`a717fa1a-...`), which motivated the bounded override.

*Remaining.* VLM latency on this host is constrained by Ollama's
`--no-mmproj-offload` vision projector (~20 s/image); enabling GPU image
projector offload or a lighter vision model would make VLM graph loops
practical. VLM point mode has unit coverage but no live moving-target graph
qualification yet.

### D-110 — Normalized VLM point grounding, pixel refinement and thinking control (2026-12-23)

*Finding.* Live VLM presence was qualified, but high-DPI browser frames are
1600×1200 while graph coordinates are logical 800×600. Vision models also
commonly emit grounding points on a 0–1000 normalized grid and can spend a
large thinking budget before JSON. Point mode therefore needed explicit
coordinate space, logical-frame normalization, a way to convert coarse VLM
localization into pixel-accurate targets, and control over thinking-mode
requests.

*Decision.* Normalize every `detector.vlm` frame to logical 800×600 before JPEG
encoding. Add `coordinates: logical|normalized_1000` (default logical): in
normalized mode prompt/validate x,y in 0..1000, preserve `raw_x`/`raw_y`, and
convert to logical coordinates before policy/refinement. Add optional point
refinement config (`refine` color predicate, `refine_radius` 16–300, default
80; `refine_stride` 2–20, default 4; `refine_min_pixels`, default 2): after a
found point, run the deterministic blob detector in a ROI centered on the
coarse point and replace x/y with the refined blob center when found, recording
`refined`, `coarse_x`/`coarse_y`, `refine_delta` and area. Add controller option
`thinking` (`auto|true|false`) mapped to Ollama's `think` request field and CLI
`--thinking`; raise the controller `max_tokens` ceiling from 1024 to 4096 for
thinking models. All normalization/coordinate/refinement behavior is fail-closed
validated and tested.

*Alternatives.* Ask the model for 0..800 coordinates and trust them: rejected
once live frames revealed 1600×1200 input and 0–1000 grounding outputs. Use
VLM raw coordinates directly for clicks: rejected because synthetic/live
measurements showed ~30 px error, outside the 24 px aim radius. Add a separate
post-processing node: rejected for now because refinement is specific to VLM
point grounding and keeping it configurable on the detector preserves a compact
graph; it can still be decomposed later. Always disable thinking: rejected
because accuracy varies by model/prompt; make it explicit controller data.

*Verified tests/live.* Unit tests cover logical-frame normalization from
1600×1200 to 800×600, normalized 0–1000 conversion (712,693 → coarse
569.6,415.8), refinement to a blue blob at 533,436, invalid coordinates/mode
and refine configs, thinking option parsing, and existing VLM presence/point
retry/telemetry tests. Live on the restarted scenario: `qwen3.5:4b` presence on
reaction-time succeeded in 14,424 ms (2 ticks, 2 calls, 2,635/16 tokens, 1
action, zero node errors; experiment `4b72c590-c1bd-4b87-8afb-c450da4853a5`).
Point mode on aim-trainer with `coordinates: normalized_1000`, refine predicate
and `thinking=false` returned **10 hits / 0 misses, accuracy 1.0**, 10
actions/calls, 5,900/219 tokens, zero node errors in 81.9 s (`0.14 targets/s`;
experiment `7e29823f-20bb-4970-bf23-51584c10f417`). Earlier point attempts
failed honestly after two invalid/no-JSON model responses; the fixes were
logical-frame normalization and normalized-grid interpretation.

*Remaining.* Local VLM latency is still ~7–8 s/image on `qwen3.5:4b` and
~20 s/image on `qwen3-vl:4b` because Ollama runs the vision projector without
GPU offload; a faster vision backend or offloaded projector is needed for
competitive continuous VLM loops. Other moving-target fixtures and richer
tracking filters remain.

### D-111 — Moving-target visual control: gap/select detectors and range/directional actuator-predicted control (2026-12-23)

*Finding.* Continuous visual control was qualified only on Pong. Extending it
to Dino and Flappy exposed three missing graph capabilities: multi-obstacle
blob selection (largest blob was wrong for a line of obstacles), a way to
locate a vertical navigation gap between colored obstacles, and control that can
depend on direction/range and compensate for screenshot capture latency. The
first Flappy graph over-flapped on stale frames; the first Dino graph fired
outside its useful distance window, and actuator prediction was silently unused
because `policy.control` only consulted predicted target coordinates.

*Decision.* Extend `detector.blob` with `select`
`largest|leftmost|rightmost|topmost|bottommost` (default largest). Add
`detector.gap` to scan columns for a vertical gap between two color-matching
obstacle runs and return the nearest gap ahead with `after_x` filtering. Extend
`policy.control` with `max_delta` (upper range bound), `trigger`
`both|positive|negative`, and `actuator` `observed|predicted`; the config is
fail-closed validated and observed defaults preserve Pong behavior. Add
`chrome-dino` and `flappy-bird` to the frame-control fixture set and allow
`detector.gap` there. Document exact predicates, after-x clearance, range
windows, cooldowns and actuator prediction as data in controller graphs.

*Alternatives.* Hardcode Dino/Flappy motion in Go: rejected; the benchmark
owner stays fixed and graph topology/config remains data. Use oracle state:
rejected; frame graphs read pixels only. Use a larger tracker horizon alone
without exposing actuator prediction: rejected because policy.control still
ignored predicted actuator coordinates. Treat `max_delta` as a minimum range:
rejected because Dino must jump when the obstacle enters a finite window, not
when it is still far away.

*Verified tests/live.* Unit tests cover leftmost/rightmost blob selection,
synthetic pipe gap detection with `after_x`, directional/range control waits,
predicted-actuator gating, validation failures, and Gate acceptance/rejection
of Dino/Flappy control graphs. Live on the restarted managed browser:
Dino control graph passed **6/6 obstacles in 3/3 trials** (scores 767, 767, 777;
5.6–5.9 s; 26–29 actions; zero node errors/inference; experiment
`0bbc43b3-c5d8-4f11-a586-b63d0a402a85`). Flappy control graph passed **6/6
obstacles in 3/3 trials** (9.9–10.6 s; 19–23 actions; zero node
errors/inference; experiment `9fe2956f-cd20-4489-9814-315525b3e085`). Failed
intermediate live attempts (over-flapping / wrong jump window) were fixed by
range/directional gating, larger Flappy deadband with actuator prediction, and
Dino horizon/cooldown tuning.

*Remaining.* Still-local continuous fixtures beyond Dino/Flappy/Pong, richer
tracker/occlusion filters, and GPU/faster VLM throughput remain.

### D-112 — Local OpenAI-compatible GPU VLM backend and live fast vision graphs (2026-12-23)

*Finding.* Ollama deliberately launches vision runners with
`--no-mmproj-offload` when free GPU memory is at or below 10 GiB
(`shouldDisableMMProjOffload` in Ollama 0.30.10), leaving the projector on CPU:
~7–8 s/image for `qwen3.5:4b` and ~20 s for `qwen3-vl:4b`. The installed
`lib/ollama/llama-server` can load the same model/projector on CUDA directly
when the Ollama CUDA backend is placed on the process environment
(`GGML_BACKEND_PATH`, `LD_LIBRARY_PATH`, `OLLAMA_LIBRARY_PATH`), exposing an
OpenAI-compatible `/v1/chat/completions` API. Two launch details mattered:
`--no-jinja --chat-template chatml` stalled longer point-mode generations,
while `--jinja --reasoning off --reasoning-budget 0` completed reliably. Device
Control previously supported only Ollama's native API.

*Decision.* Add model controller option `backend: ollama|openai` (default
`ollama`; aliases `llama`, `llama-server`, `llama_server` normalize to
`openai`) for both `ollama-browser` and graph model nodes (`detector.vlm`,
`policy.ollama`). OpenAI-compatible requests use `/v1/chat/completions`,
`messages` content parts with `data:image/jpeg;base64,...` images,
`max_tokens`/`temperature`/optional `seed`, `chat_template_kwargs.enable_thinking`
for `thinking`, and strip `<think>` blocks before JSON parsing; usage maps to
input/output token telemetry. Gate probes `/v1/models`, accepting standard
`data` or llama-server `models` shapes with deduplication; multi-model servers
require the requested model name, while a single loaded server model is
authoritative for the request alias. Expose `--backend` on CLI `benchmark run`
and `benchmark replay`, update manifest/evidence and catalog options.

*Alternatives.* Patch or reconfigure shared Ollama to ignore its 10 GiB guard:
rejected because GPU memory is shared with other workloads and changing shared
resource behavior has wider risk. Keep only native Ollama API and accept CPU
projector latency: rejected after a direct CUDA llama-server completed a vision
request in 0.32 s cold / 0.08 s warm. Implement CUDA server lifecycle inside
Device Control now: deferred; the operator-launched server command is
documented and live-qualified, while process supervision belongs to the model
resource owner. Reuse Ollama's `--no-jinja` chatml invocation for the direct
server: rejected after live point-mode stalls; use the model's Jinja template
with reasoning disabled.

*Verified tests/live.* Unit tests cover backend parsing/aliases, invalid
backend rejection, OpenAI `/v1/models` probe (single and multi-model), image
content-part encoding, seed/temperature/max-token/thinking mapping, `<think>`
stripping, token telemetry, and existing Ollama behavior. Full benchmark
internal/handler and CLI/domain tests pass; CLI manifest/evidence regenerated.
Live on the restarted scenario with GPU `llama-server` at `127.0.0.1:11555`:
reaction-time VLM presence passed **3/3 trials at median 275.2 ms**
(343.5/275.2/203.9 ms, 10–17 calls, zero node errors; experiment
`641e41f1-ecda-4cf2-8103-6a4fa744e92a`); aim-trainer point mode with
`normalized_1000` grounding and blue refinement passed **3/3 trials with 10
hits / 0 misses, accuracy 1.0**, 10 actions/calls, 5,910 input / 219–220
output tokens, zero node errors at **2.55–3.79 targets/sec** in 2.97–4.34 s
(experiment `2a1f10b3-411a-47d1-b68f-432dee004a0b`), roughly 20× faster than
the CPU-Ollama path. OpenAI-compatible `2048` model controller also executed
live (2 actions, 2 calls, 226/12 tokens, 350 ms).

*Remaining.* The direct GPU server is operator-launched rather than
lifecycle-managed and needs enough free GPU VRAM; integrating supervision or a
dedicated model resource remains follow-up.

### D-113 — Lifecycle-managed local CUDA VLM server (2026-12-23)

*Finding.* D-112 qualified fast GPU VLM inference through an OpenAI-compatible
`llama-server`, but the server had to be launched by hand with hardware-specific
environment and arguments, no preflight or health wait, and no durable status
or cleanup. That left a reproducibility and operational risk.

*Decision.* Add a Device Control-owned `LocalVLMManager` with API
`GET /api/v1/benchmarks/local-vlm`, `POST .../local-vlm/start`, `POST
.../local-vlm/stop` and CLI `benchmark local-vlm [status|start|stop]`. Start
auto-discovers the newest installed Ollama `llama-server` plus CUDA backend
(overridable via `lib_dir` / `DEVICE_CONTROL_LOCAL_VLM_LIB_DIR`), resolves the
model blob (`model_blob` / `DEVICE_CONTROL_LOCAL_VLM_MODEL_BLOB`), validates
port and free GPU memory via `nvidia-smi` (default minimum 4,600 MiB), starts
detached in its own process group with Ollama's CUDA library environment and
the proven `--jinja --reasoning off --reasoning-budget 0` flags, waits for
`/health`, then persists pid/config/log under the Device Control state dir.
Status loads durable state and rechecks process liveness and health so it works
across API restarts. Stop sends SIGTERM to the process group, waits bounded,
falls back to SIGKILL, clears state and reports whether anything was running.
Artifact, port, memory and unhealthy-process failures are explicit.

*Alternatives.* Keep documentation-only manual launch: rejected because
arguments/environment are error-prone and no durable health/cleanup exists.
Modify Ollama's shared resource policy to bypass its 10 GiB guard: rejected as
higher blast radius for shared workloads. Auto-start from a benchmark request:
rejected because starting a multi-GB GPU process should be an explicit
operator lifecycle action.

*Verified tests/live.* Unit tests cover detached start/status/stop with a fake
server script and health endpoint, idempotent start, unhealthy detection,
force/stop cleanup, insufficient GPU memory, invalid ports/timeouts, missing
artifacts and missing discovery; handler tests cover authorization, status,
validation and stop; API handler and CLI suites pass with endpoints + CLI
manifest/evidence regenerated. Live on the restarted scenario: CLI start
preflighted 5,049 MiB free GPU, auto-discovered artifacts, started pid 1800284
and reported healthy; aim-trainer VLM point mode passed 3/3 trials with 10 hits
/ 0 misses, 2.58–2.78 targets/sec in 4.10–4.29 s, 10 calls, 5,910/219–220
tokens and zero errors (experiment `569c96f8-82ce-42e4-9cdf-5952249785f8`);
CLI stop reported `stopped:true`, status returned `running:false` and `/health`
was unreachable.

*Remaining.* Starting still requires enough free GPU memory for the model
projector; GPU-memory arbitration across competing workloads remains a shared
resource concern.

### D-114 — Automatic route outcome capture from live flows and agent sessions (2026-12-23)

*Finding.* D-102 persisted runtime route decisions and accepted explicit
feedback, but a live flow or interactive agent session could not carry its
routing lineage or report its own outcome. Callers had to copy telemetry into a
manual `route-feedback` request, and nothing tied a benchmark score to the
actual execution that produced it.

*Decision.* Add a narrow shared `routecapture` contract between control and the
benchmark feedback owner: `Request {decision_id, metric?, note?}` binds an
execution, `Binding` resolves a persisted routed decision before any device
action, and `Outcome` records source/source-id, success, metric, wall time,
actions, cost, inference calls and tokens. The composition root injects the
benchmark service as the control service's sink. Flows accept a top-level
`route` field (CLI `flow run --route-decision/--route-metric/--route-note`) and
return `route_capture`; agent-session delegated runs accept the same nested
`route` (CLI `agent-session run` flags), retain `route_decision_id`, the
captured receipt/error on the run summary and emit a `route_capture` event.
Unknown or unrouted decisions fail closed before execution; preview flows and
dry runs refuse route capture; a capture failure never masks the device
outcome and is reported explicitly. Flow success requires disposition `passed`
and counts chapters; session success requires completed state plus independent
goal verification and aggregates inference calls/tokens/cost. The task harness
supplies the benchmark metric because execution telemetry cannot invent a score;
failed runs capture without a metric. Benchmark feedback persists `source` and
`source_id` and treats a retried `(decision, source, source_id)` outcome as
idempotent, while reusing D-102 scoring, model refit, regret and drift state.

*Alternatives.* Derive a benchmark metric from wall time or actions: rejected
because it would fabricate incomparable scores. Let the control package import
the benchmark package directly: rejected to keep ownership explicit and
testable; the shared contract keeps scoring and persistence with benchmarks.
Fail open when capture cannot record: rejected because silent evidence loss is
worse than an explicit `route_capture.error` alongside the preserved device
result. Bind by session creation: rejected because one durable session can run
multiple tasks; binding belongs to one delegated run/execution.

*Verified tests/live.* Unit and handler tests cover validation, idempotent
source lineage, fail-closed unknown decisions, preview/dry-run refusal,
capture-error preservation, flow capture (source/source-id/metric/actions) and
agent-session capture (goal verification, inference usage, summary/event
retention); CLI tests cover the shared flag parser and flow/session bodies.
Live on the restarted build: `route-policy 2048 --policy context-linucb
--context platform=linux --context app=chromium` produced decision
`b25167a5-e255-4970-84c3-6b57ae2bd185`; a one-step DPAD flow on the Moto G7
passed and returned `route_capture` with feedback
`5d3c011d-f1f0-4dab-9e8f-c8f3c2a6a350`, source `flow`, source_id `7050b01a-
22f9-4c50-a9a0-4c21db78f7e6`, metric 64, wall 3,099 ms, actions 1, reward 0.5,
regret 0.5 and model version 1; `router-state` showed one observation, success
1, cumulative regret 0.5, mean reward 0.5 and model version 1. A missing
decision failed with `route_decision_not_found` before device execution.

*Remaining.* Applying a selected controller configuration to a live session
or flow is still caller-driven; automatic discovery of flow/session benchmarks
and richer Studio capture visibility remain open.

### D-115 — Route-bound benchmark execution closes the selection-to-feedback loop (2026-12-23)

*Finding.* D-102 and D-114 could persist route decisions and capture outcomes
from flows/sessions, but a persisted decision still did not execute its own
selected benchmark configuration. Callers had to reconstruct a controller arm
from `decision.selected` and then submit feedback manually, which risked
measuring the wrong arm, context or benchmark.

*Decision.* Add `route_decision_id` and `route_note` to `ExperimentRequest`.
When present, the benchmark service resolves the persisted decision before
normal validation: unknown/unrouted decisions fail closed; the decision owns
the single benchmark, selected controller and task context; callers may supply
only policy/seed/workers/note, and conflicting benchmarks, controllers or
context are rejected. The ordinary experiment engine runs the selected arm.
On completion, `recordExperimentRouteOutcome` aggregates the arm's median
metric, wall time, actions, cost, inference calls and tokens into D-102
feedback with `source=benchmark-experiment` and `source_id=<experiment id>`,
attaches `route_capture` to the experiment, and persists it. Benchmark-derived
feedback is excluded from `routeFeedbackExperiments` so the original
experiment remains the single measurement evidence rather than being
double-counted; scoring/regret/model refit still use all known evidence.
Add CLI `benchmark route-run <decision-id>` (policy/seed/workers/route-note
flags, normal watch or `--no-watch`) over `POST /api/v1/benchmarks/experiments`.

*Alternatives.* Let callers pass a controller alongside the decision: rejected
because the decision's selection must be the thing measured. Force route-bound
runs to one benchmark trial: rejected because the ordinary early-stop policy
is useful and median/trials are preserved; callers can set `--max-trials 1`.
Duplicate benchmark feedback as synthetic training evidence: rejected because
it would double-count observations; source lineage lets training skip it while
the original experiment remains. Auto-run inside `route-policy`: rejected
because selection and execution are separate operator decisions/budgets.

*Verified tests/live.* Unit tests cover decision-owned request resolution,
fail-closed unknown decisions, mismatched benchmark/controller/context
rejection, async experiment execution using the selected simulated-policy
controller, attached `route_capture`, persisted feedback source/source-id/note,
single experiment row (no synthetic duplicate) and router-state updates.
Handler tests cover 404 mapping for unknown decisions and orphan-note
validation; CLI tests cover the route-run request shape. Live on the restarted
build: `route-policy 2048 --policy context-linucb --context platform=linux
--context app=chromium` produced decision
`ad01dc28-2a2c-474b-a441-3b511204a116` selecting `sim-small`
(`simulated-policy`, `max_moves=40`); `benchmark route-run <id> --max-trials 1
--seed 7 --route-note "route-run live verification"` ran experiment
`dc31d54d-8705-4833-988e-028e5b75b961`, one arm/trial with median metric 64,
and auto-captured feedback `84a116bb-1624-4e2f-8ae7-89e79cea5f89`
(`source=benchmark-experiment`, wall 247 ms, actions 40, reward 0.5, regret
0.5, model version 2). Feedback readback and `router-state` showed 2
observations/successes, cumulative regret 1, mean reward/regret 0.5 and model
version 2. A missing decision failed with `route_decision_not_found` before
creating an experiment.

*Remaining.* The live flow/session path (D-114) still requires the caller to
apply a selected controller configuration to the session itself; Studio
visibility for route runs/feedback and cross-workload GPU arbitration remain.

### D-116 — Studio exposes routing state, route runs and offline evidence (2026-12-23)

*Finding.* D-099 through D-115 added held-out router evaluation, learned
policies, durable decisions, route feedback, flow/session route capture,
route-bound benchmark execution, replays and simulations, but Studio only
showed the catalog, recommendations and experiments. Operators could not see
routing state or act on a persisted decision from the interface.

*Decision.* Extend the `/benchmarks` page and typed benchmark API client to
load `route-decisions`, `router-state`, `route-feedback`, `replays` and
`simulations`. Render adaptive state cards (drift, observations, mean reward,
cumulative regret, model version), recent route decisions with selected
controller/context/reason and a **Run selected config** action that POSTs
`route_decision_id` plus a one-trial policy to the existing experiment
endpoint, and recent feedback rows with metric/reward/regret/source/model
version. Experiments show route binding and `route_capture` receipts or capture
errors. Add replay/simulation evidence lists with honest empty states. Extend
the benchmark i18n strings for English, Arabic and Japanese and regenerate the
string registry; no new API endpoints or selector contracts are introduced.

*Alternatives.* Duplicate route execution logic in the browser: rejected
because the route-bound experiment API owns validation, selected controller
application and feedback capture. Add a separate routing page: rejected
because routing evidence and benchmark experiments are one workflow and belong
together until the page grows independently. Poll experiment SSE in the UI:
rejected for this slice; existing experiment list refresh plus one-shot route
run is sufficient and keeps the page simple.

*Verified tests/build/live.* `BenchmarksPage.test.tsx` now covers routing state,
selected decision, feedback, replay/simulation rendering, one-click route-run
request body and honest empty states (4 tests passing); the complete UI suite
passes (62 files / 445 tests); affected files pass ESLint, `pnpm selector:check`,
`pnpm strings:check` and `pnpm build` (4.95 s). Live on the restarted scenario:
`/benchmarks` returned HTTP 200; the served `dist-live` asset
`index-DBLFU875.js` contained "Routing & adaptive state" and "Run selected
config"; live APIs returned 3 route decisions (selected `sim-small`/`sim-large`),
router state for 2048/context-linucb (2 observations, mean reward 0.5,
cumulative regret 1, model version 2) and 3 feedback rows including
benchmark-experiment and flow sources. Remaining: live browser interaction
qualification of the new controls and streaming experiment updates.

### D-117 — Route decisions apply a typed runtime to live agent sessions (2026-12-23)

*Finding.* D-114 bound live flows and agent-session runs to a persisted route
decision for automatic outcome capture, but a session run still executed its
own caller-supplied/default planning mode, observation preference and bounds.
The selected benchmark controller was never applied, so `agent-session run
--route-decision` could report feedback for a decision whose configuration was
not the one actually executed. Benchmark-only controllers (for example
`simulated-policy` or `scripted-browser`) also have no legitimate mapping to a
live agent session and silently ignoring their options would manufacture
routing evidence.

*Decision.* Add a typed, engine-neutral `routecapture.Runtime`
(`planning_mode`, `observation_preference`, `max_iterations`,
`max_duration_ms`) and an optional `RuntimeSink` contract implemented by the
benchmark service. `benchmarks.RuntimeFromController` maps only
`agent-session` controllers and rejects other kinds, unknown options, wrong
types, non-positive limits and out-of-vocabulary values with typed
`ErrRuntimeNotApplicable`; `ResolveRouteRuntime` returns the binding plus the
mapped runtime. Route decisions are annotated on write/read with `runtime` or
`runtime_error` so deployability is queryable. `StartAgentSessionRun` now
requires runtime-capable resolution for any route-bound run, resolves it before
mutating the session, merges it with explicit run settings, rejects conflicts
with `ErrRuntimeConflict`, validates final bounds through the existing policy,
and records the effective runtime in the run summary and `run_started` event.
Flows keep capture-only binding because they do not use the agent planner. CLI
and Studio omit the default `planning_mode` so a selected runtime can apply;
HTTP errors map to `route_runtime_not_applicable`, `route_runtime_conflict` and
`route_runtime_unavailable`. Declare an `agent-session` controller vocabulary
in the catalog (`status=planned` until a benchmark runner executes it) and
surface runtime/deployability on Studio route decisions.

*Alternatives.* Ignoring unsupported controller options: rejected because a
session would run an unmeasured configuration while attributing feedback to the
route decision. Letting route runtime overwrite explicit caller settings:
rejected because conflicting intent must fail closed before any device action.
Requiring runtime resolution on flows: rejected because flows carry their own
steps and never load the agent planner. Adding a synthetic benchmark runner for
`agent-session` today: deferred until it can drive a real device/browser target
rather than fake measurements.

*Verified tests/live.* `internal/routecapture`, `internal/benchmarks`,
`internal/control`, `handlers/control` and CLI suites pass, including runtime
normalization, controller mapping/rejection, annotation readback, route-bound
session runtime application, conflict rejection before run creation and
handler error codes. Affected UI files lint clean, `pnpm selector:check`, `pnpm strings:check`
and `pnpm build` (4.75 s) pass, and the full UI suite passes (62 files / 445
tests). On the restarted scenario: route-decisions API returned
`runtime_error` for existing `simulated-policy` decisions (no fake runtime);
a live `agent-session run --route-decision` failed closed with
`route_runtime_not_applicable` before creating a run; `/benchmarks` returned
HTTP 200 and the served `dist-live` asset contained the new deployability
label. Remaining: execute `agent-session` controllers in a real benchmark
runner, map model/provider/graph settings, and qualify the UI deployability
display live; full UI `type-check` remains blocked by the concurrent
`SessionsPage.test.tsx` mismatch.

### D-118 — Live device benchmarks execute the real agent-session runtime (2026-12-23)

*Finding.* The benchmark engine could screen browser/model/graph/simulated/
external controllers, but the `agent-session` controller declared for live
sessions had no real runner. Route decisions could therefore never be trained
from actual Device Control agent-runtime outcomes on physical devices. Live
route capture also required a harness-supplied metric even when the benchmark's
primary metric was execution telemetry such as wall time, so a successful
route-bound session could not record feedback automatically. The first live
attempt also exposed a stale device identity being chosen ahead of the
reachable device because the resolver trusted aggregate rows instead of the
control service's actionable-observation invariant.

*Decision.* Add a `device` benchmark family with declarative `live` tasks
(goal plus exactly one independently verified terminal assertion: foreground
package, selected control, or screen state) and telemetry metric sources
(`wall_ms`, `actions_per_second`, `inference_calls`). Declare
`android-open-settings` as the first live task with `metric.source=wall_ms`
and `reset=home`. Add a narrow `DeviceAgentBackend` seam and
`AgentSessionRunner`: Gate validates the task/controller/metric/reset, resolves
a reachable device by surface, and Execute optionally resets to home, runs the
bounded agent loop with the controller's typed runtime, extracts stage/inference
telemetry, derives the metric from telemetry, and returns ordinary trial
evidence including the selected device. Production
`ControlDeviceAgentBackend` adapts the control service and resolves devices via
a new `ActionableDevices()` view built from the same current-observation
invariant as device operations. Wire the runner into `CompositeRunner` and the
service, add `CatalogStats.device`, and mark the `agent-session` controller
available. Extend `routecapture.Metric` with `source` and
`TelemetryValue(...)`; flow and agent-session route capture derive the score
from measured telemetry when the benchmark declares a telemetry source and the
caller omitted `route.metric`. Caller-supplied metrics still take precedence.

*Alternatives.* Implement live tasks only as external-command adapters:
rejected because it would bypass Device Control's own agent runtime and
routing evidence. Let the agent self-report success: rejected because the
benchmark requires an independent terminal assertion. Hardcode a device ID in
the catalog: rejected; the runner resolves the matching surface from
actionable inventory and records the selected device in trial evidence. Use a
synthetic metric for live sessions: rejected; only declared telemetry sources
are derived, otherwise the harness must supply the score.

*Verified tests/live.* `internal/routecapture`, `internal/benchmarks`,
`internal/control`, `handlers/benchmarks`, `handlers/control` and CLI suites
pass, including live-task validation, runner gate/execution/reset/metric
coverage, device-surface filtering, service experiment execution, telemetry
metric derivation and catalog counts. Live on the restarted scenario with the
Moto G7: `android-open-settings` × `agent-session`
(`planning_mode=direct, observation_preference=semantic-only, max_iterations=2,
max_duration_ms=20000`) completed a trial in 4,471 ms with goal verified
(experiment `8ff77e1d-1bbf-479f-8e1f-cd4f080273ce`, device
`android-6affcac615a281a2`). Route policy created decision
`5412b124-3a07-4062-9924-af4138aa3cec` with mapped runtime; route-run
experiment `33b4121c-1d16-4bae-9ca2-afbf620debfb` passed in 4,559 ms and
captured feedback `bdd6fa76-e0c1-42bd-9100-7eb6dcf72e9a` (reward 1, regret 0,
model v1). Route-bound agent session `3f8c95f4-2db7-4258-b31e-44e65dbf96b8`
applied the same runtime, verified foreground Settings, auto-derived
`wall_ms=4753` without `--route-metric`, and captured feedback
`82adfa52-4fa3-470b-8f4a-b68fa2c15850` (reward 1, regret 0, optimal, model v3,
source agent-session). Remaining: more live task declarations, model/provider/
graph runtime mapping, cross-workload GPU arbitration and the concurrent
untracked `SessionsPage.test.tsx` type-check blocker.

### D-119 — Local VLM startup uses the shared capacity ledger (2026-12-23)

*Finding.* `device-control benchmark local-vlm` managed its own CUDA
llama-server using only an nvidia-smi free-memory probe. Other model workloads
report and arbitrate VRAM through the shared host capacity ledger, so a local
VLM start could race or ignore existing claims. Scenario shutdown also left the
detached server running without an accounting owner.

*Decision.* Add a narrow `LocalVLMArbiter`/`LocalVLMReservation` seam and a
production `CapacityLocalVLMArbiter` built on
`packages/capacity.AcquireScoped`. Start admits a renewable service-tier,
no-reclaim VRAM claim sized from the declared minimum free requirement before
spawning the server; denial fails before any process or state file exists.
The reservation is held for the server lifetime, reported in local-vlm status
(`capacity_claim_id`, `capacity_claim_bytes`, `capacity_gpu`), released on
stop or failed start, reused for idempotent starts, and released by scenario
cleanup through `LocalVLMManager.Shutdown`. The explicit free-GPU preflight
remains as a second guard after admission. Local managers constructed without
an arbiter keep isolated behavior for tests.

*Alternatives.* Keep the private nvidia-smi probe only: rejected because it
cannot coordinate with active claims from Ollama/reranker/kokoro. Reclaim
other owners' VRAM: rejected; local VLM is a service-tier utility and should
not displace active workloads. Leave the server detached across scenario
shutdown: rejected because it would outlive its capacity claim; graceful
shutdown now stops it.

*Verified tests/live.* Benchmark/control/handler/CLI suites pass, including
hold/status/idempotent start/stop release, denial-before-start, failed-health
release, and idempotent stop tests. On the restarted live scenario,
`benchmark local-vlm status` reported not running with no claim; `local-vlm
start` failed closed with the shared ledger verdict
`insufficient vram: needs 4.49 GiB and 3.66 GiB is free (no-reclaim request:
other owners' claims were not reclaimed)`; `vrooli capacity list` contained no
device-control local-vlm claim and no llama-server process on port 11555.
Remaining: a dedicated long-lived supervisor/reattach path for a server that
survives an API crash rather than graceful shutdown.

### D-120 — Local VLM lifecycle is owned by a detached supervisor (2026-12-23)

*Finding.* D-119 moved VRAM admission into the shared capacity ledger, but the
API process still spawned and owned llama-server directly. An API crash (or
ungraceful kill) left a GPU server running after its claim holder died, and a
restarted API could not reliably reattach; the server could also become
unaccounted while still occupying VRAM.

*Decision.* Start now launches a detached supervisor as a re-execution of the
API binary (`DEVICE_CONTROL_LOCAL_VLM_SUPERVISOR=1`) in its own process group.
The supervisor admits and renews the shared-capacity VRAM claim, runs
preflight, starts llama-server as an inherited-group child, waits for health,
persists state (`supervisor_pid`, `socket_path`, server PID, capacity fields)
and serves status/stop over a private Unix socket. The API only orchestrates:
Status and Start query the supervisor socket and reattach to a surviving
supervisor after API restart without re-admitting; Stop sends a socket stop
(falling back to supervisor process-group cleanup if the socket is
unreachable). On Linux the child also receives `Pdeathsig` so supervisor
death cannot orphan the CUDA process. Shared state writes are atomic.

*Alternatives.* Keep the API as the lease holder and re-admit on restart:
rejected because the old claim is tied to the dead API holder and the running
server becomes unaccounted; a second admission can also race the orphan's
actual VRAM. Add VRAM reattach to the generic capacity package: rejected for
now because the supervisor owns both the lease and the process, which matches
the ledger's holder semantics without widening the shared contract. Rely on
`nvidia-smi` only: rejected for cross-workload coordination.

*Verified tests/live.* `go test -race ./internal/benchmarks -run TestLocalVLM`
and the benchmark handler suite pass. Real helper-process tests cover
start/status/stop, capacity hold/release and denial, failed-start release,
idempotent start, API-restart reattachment and stop (fresh manager reuses the
surviving supervisor and releases once), and socket-loss stop fallback that
terminates both supervisor and child. Live on the restarted scenario,
`benchmark local-vlm status` reported not running with no supervisor or claim;
`start` launched the real API binary in supervisor mode and failed closed with
the shared ledger's `insufficient vram` verdict, leaving no state/socket,
claim, or port-11555 process.

### D-121 — Settings device benchmarks verify the page title, not just the app (2026-12-23)

*Finding.* The first live Android task (`android-open-settings`) proved only
that the Settings package was foreground. Adding Wi-Fi, Display and
Accessibility routes exposed three weaknesses: page-specific verification
existed only for Wi-Fi; Android reports `Wi‑Fi` with a non-breaking hyphen;
and a long unrelated Settings summary clipped at the 160-rune label bound set
`snapshot.Truncated`, causing an intact action-bar title to be rejected. A
root Settings menu row (for example `Display`) could also otherwise satisfy a
naive substring/text check.

*Decision.* Live settings routes now map to explicit page proofs (`Wi-Fi
settings`, `Display settings`, `Accessibility settings`). Verification requires
the expected foreground package and an exact normalized title label; when
bounds are present the title must sit in the top action-bar region, so a
same-named root-menu row cannot pass. Unicode hyphens/spaces are normalized for
label matching. A bounded snapshot that is merely clipped is not rejected if
the early action-bar title evidence is present; missing title evidence still
fails closed with the truncation state disclosed. `freshSemantics` returns the
bounded snapshot even when empty/truncated so verification can report the exact
reason. Direct settings routes whose expected foreground is the phone Settings package
request fresh post-action semantics and retry readback for all page-proof
routes, not only Wi-Fi; TV settings routes keep foreground-only verification.

*Alternatives.* Verify only `com.android.settings` foreground: rejected because
it cannot distinguish the intended page from the Settings root or another
page. Require an untruncated entire tree: rejected because unrelated long
summary text or later rows would invalidate valid top-bar evidence. Match text
anywhere in the tree: rejected because root-menu rows carry the same labels.

*Verified live.* Four live tasks on the Moto G7 through `agent-session`
(`planning_mode=direct`, `observation_preference=semantic-only`, experiment
`475db0ed-1a27-4253-82e2-7ad94aed868e`): `android-open-settings` passed in
3,908 ms; `android-open-wifi-settings` passed in 5,002 ms;
`android-open-display-settings` passed in 6,477 ms; and
`android-open-accessibility-settings` passed in 4,853 ms, each with
`goal_verified=true` and one direct route step. Unit tests cover root-row
rejection, Unicode hyphen normalization, top-bar position, truncation handling
and foreground mismatch.

### D-122 — Failed trials never satisfy target or win early-stopping arms (2026-12-23)

*Finding.* Arm metric statistics included measured values from failed trials.
A live accessibility trial that failed its terminal assertion finished fast
(3,479 ms) and the experiment stopped the arm with `target_met` against the
5,000 ms lower-is-better target, even though no successful measurement existed.
The same inclusion allowed failed arms with fast metrics to enter winners,
recommendations and route feedback.

*Decision.* Arm metric statistics (`ValidTrials`, median, p95, best and target
eligibility) are computed only from passed trials. Failed, error, timeout and
invalid outcomes remain in `TrialsRun`/success-rate denominators and on their
trial records, but never count as valid measurements. `target_met` additionally
requires every trial so far to be passed; a mixed pass/fail arm cannot stop on
target. Recommendation aggregation uses the same passed-only `trialMetricValid`
rule, so failed arms cannot win or feed route success. Route-bound experiment
feedback therefore reports failure honestly when the selected configuration's
trial fails.

*Alternatives.* Count failed metrics but add checks only in the target stop:
rejected because winners, recommendations, Pareto and route feedback would
still treat a fast failure as improvement. Drop failed trials from the
denominator: rejected because success rate must stay honest.

*Verified tests/live.* Regression tests cover a fast failed trial (no
`target_met`, no winner, zero valid trials) and a mixed pass/fail arm (cannot
meet target). The prior route-bound experiment test now uses a passing
simulated 2048 configuration instead of relying on a failed trial's metric.
Benchmark suites pass; the live four-task experiment `475db0ed-1a27-4253-82e2-7ad94aed868e`
stopped only passed target-met arms and left the slower Wi-Fi/Display arms to
`max_trials`.

### D-123 — Studio embeds the public playground same-origin (2026-12-23)

*Finding.* Live browser qualification of Studio `/benchmarks` found the
playground iframe blocked: the public page inherited the API middleware's
`X-Frame-Options: DENY`, producing a browser frame refusal even though the
Studio proxies `/benchmarks/playground` on its own origin for embedding.

*Decision.* Only the public playground HTML response overrides framing to
`X-Frame-Options: SAMEORIGIN` and CSP `frame-ancestors 'self'`, keeping
cross-origin framing refused while allowing the Studio's same-origin iframe.
All other API responses retain the global `DENY` baseline; the oracle API and
operator-protected benchmark routes do not relax framing. The playground test
asserts both the CSP directive and `SAMEORIGIN` header.

*Alternatives.* Remove the global `DENY` header: rejected because JSON/API
routes should stay unframed by default. Allow any origin via CSP: rejected;
only same-origin Studio embedding is needed.

*Verified tests/live.* Playground and middleware suites pass. On the restarted
scenario, the UI proxy returned `X-Frame-Options: SAMEORIGIN` and CSP
`frame-ancestors 'self'`; headless Chrome loaded
`http://localhost:20698/benchmarks/playground/reaction-time` inside the Studio
`iframe.benchmarks-stage`, found the playground content, and reported zero
console/page errors. Live Studio route-run qualification also clicked the
persisted Android route decision's Run selected config, completed experiment
`606d7766...`, and showed captured feedback `49204609` with reward 1 and
regret 0.

### D-125 — Android Settings benchmark coverage extends to seven more independently proved pages (2026-12-23)

*Finding.* The live Android benchmark catalog stopped at four Settings pages
even though the bounded agent runtime and settings route map already offered
only a handful of direct intents. The device could prove more useful Settings
workflows cheaply and independently.

*Decision.* Extend the single allowlisted Android settings route map with
`sound`, `battery`, `storage`, `apps`, `security`, `location` and `about`
intents, map matching goal names (`open_*_settings`) to typed direct routes,
and require the same top-action-bar normalized page-title proof for each
(Sound, Battery Saver, Storage, App info, Security, Location, About phone).
Add seven declarative device tasks to `catalog.yaml`, expose the same direct
goals to scheduled workbench jobs, and keep unknown routes fail-closed.

*Alternatives.* Use free-form semantic/LLM navigation for common settings
pages: rejected because direct intents are faster, deterministic and already
allowlisted. Accept foreground package only: rejected because all pages share
`com.android.settings` and a root-menu row cannot prove the page.

*Verified tests/live.* `strategy/androidadb`, `internal/control`,
`internal/workbench` and `internal/benchmarks` suites pass. The restarted
scenario advertised 11 device tasks and live experiment
`671d479e-ace1-4bdc-803f-327c72b86ce1` passed all 11 single-trial direct
`agent-session` tasks on the Moto G7 (`goal_verified=true` each): Settings
10,173 ms; Wi‑Fi 5,222 ms; Display 3,553 ms; Accessibility 6,058 ms; Sound
3,939 ms; Battery 3,432 ms; Storage 3,882 ms; App info 3,595 ms; Security
6,349 ms; Location 3,485 ms; About phone 3,495 ms.

### D-124 — Live experiment list and Studio cancellation match the live runner (2026-12-23)

*Finding.* Live Studio qualification found two gaps between the benchmark
service and its UI: `ListExperiments` read only the persisted row written at
start/finalization, so pollers could not see arm trial updates while an
experiment was running; and Studio had no way to cancel a running experiment
even though the API and CLI did.

*Decision.* `ListExperiments` overlays live in-memory experiments over stored
rows and snapshots them under the live lock so JSON encoding cannot race
trial updates; `GetExperiment` uses the same detached snapshot. Studio now
shows a **Cancel experiment** action on running experiment rows, posts to the
existing cancel endpoint, and invalidates the list. The public SSE event
contract is unchanged.

*Alternatives.* Persist on every trial event: rejected as unnecessary write
amplification for a read overlay. Use SSE only for Studio: rejected because
one-second polling is already the page's running-state contract and works
across reconnects; SSE remains available for CLI watch and deep telemetry.

*Verified tests/live.* New Go test with a gated session proves live list
status/arm updates while running and cancellation persistence; UI test proves
the cancel POST and invalidation. Headless Chrome against live Studio saw a
running multi-arm experiment update from 5 to 6 trials per arm through polling,
clicked **Cancel experiment**, observed the row switch to `cancelled`, saw zero
console/page errors, and API status reported both arms stopped with
`context_cancelled`.

### D-126 — Route runtime maps planner limits and navigation-memory policy (2026-12-23)

*Finding.* D-117 wired the route runtime into live sessions, but the runtime
vocabulary stopped at planning mode, observation preference and run bounds.
The control runtime and gateway planner already have per-run planner timeout
and output-token limits, and the agent loop has confirmed navigation-memory
replay that could only be disabled internally after a stale transition. Route
decisions therefore could not express those measured configurations without
silently ignoring them, while model/provider/graph controller options needed a
clear fail-closed explanation.

*Decision.* Extend `routecapture.Runtime` with `planner_timeout_ms`,
`planner_max_output_tokens` and `navigation_memory` (`auto|disabled`), with
bounded validation and conflict checks in session runtime resolution. Per-run
planner limits travel on the run context (`flows.AgentRuntimeOptions`), are
applied only inside `GatewayPlanner` for that run, and never mutate the shared
planner. `navigation_memory: disabled` initializes the agent iteration with
memory replay off so graph tables are not queried. Live sessions, the live
device benchmark runner, CLI flags and Studio runtime display carry the new
fields; the run summary and `run_started` event record them. `model`,
`provider`, `backend`, `endpoint` and `graph` remain rejected as not
agent-session runtime settings, with explicit reasons (ai-gateway owns
provider/model selection; benchmark graphs are not a live session runtime).

*Alternatives.* Add provider/model overrides to `GatewayPlanner`: rejected
because the generated inference contract explicitly forbids concrete model or
credential selection by callers; the gateway owns provider routing. Mutate the
shared planner for one run: rejected because concurrent sessions would leak
limits. Persist runtime settings in the global observation policy: rejected
because they are per-route configuration and must remain versioned evidence.

*Verified tests/live.* Routecapture, flows, benchmarks, control, handlers,
CLI and UI suites pass; new tests cover normalization/range rejection, per-run
gateway timeout/token overrides, navigation-memory-disabled graph bypass,
runtime conflict rejection, runner evidence and CLI request wiring. On the
restarted scenario, live Moto G7 experiment `0aa575df-73aa-42e9-a16b-855e8d1e1705`
passed `android-open-settings` with all three fields in trial evidence
(`planner_timeout_ms=12000`, `planner_max_output_tokens=128`,
`navigation_memory=disabled`, 4,598 ms). Route-policy decision
`a9861344-a9e6-4453-ad52-9353b3bcd50e` selected that configuration and exposed
the full runtime; a route-bound agent-session run applied it, verified Settings
foreground, recorded the effective runtime in `run_started`, and captured
feedback `b4f1ba15-686f-4cea-bfd3-21a8b6a60cd7` (reward 1, regret 0, 4,462 ms).
Headless Chrome saw the Planner limits line in Studio with zero console/page
errors.

### D-127 — Live agent sessions execute validated declarative graphs (2026-12-23)

*Finding.* D-126 left `graph` as the only rejected agent-session runtime
option because benchmark graph controllers were tied to browser playground
fixtures. The `agentgraph` engine is domain-neutral, however, and the bounded
agent loop already has a clean `AgentPlanner` seam, declared step kinds, and
independent action verification. Refusing every graph prevented operators from
configuring deterministic rule policies, semantic policies, or mixed
semantic-plus-gateway cascades for live devices without changing Go code.

*Decision.* Add a live graph runtime owned by the control loop. The live
vocabulary is `observer.world`, `observer.semantics`, `memory.recent`,
`transformer.project`, `policy.semantic`, `policy.rules`, `policy.gateway`,
`router.rule`, `select.first` and `verifier.action`; `live_graph_components`
is exposed in the benchmark catalog. Graph specs are strictly decoded and
validated (node/input typing, config keys, plan shapes, one gateway maximum)
before a run or route decision is accepted. `LiveGraphPlanner` runs one
`agentgraph` tick per agent iteration and returns one typed `AgentPlan`; the
control loop keeps observation, policy/confirmation, lease, execution and
terminal verification ownership, and `verifier.action` validates against the
current world's declared step kinds. Configured graphs own planning (typed
direct shortcuts and the decision-controller fallback do not preempt them) and
require `planning_mode: automatic`. Per-node telemetry is recorded in
`AgentStageMetrics.Graph`, run chapters and live benchmark trial evidence;
`policy.gateway` only calls the service's configured planner (gateway still
owns provider/model selection) and limits graphs to one gateway node for
unambiguous inference evidence.

*Alternatives.* Import benchmark fixture handlers into control: rejected
because those components assume playground oracle/browser state and would
smuggle fixture semantics into live devices. Let graph nodes execute actions
directly: rejected because leases, policy checks, risk confirmation and
transparency belong to the control execution owner. Allow arbitrary
`agent-session` controller graph documents without schema validation: rejected
because unsupported topologies must fail before device actions with explicit
evidence. Mutate the service planner with graph-selected settings: rejected
because graphs are per-run and concurrent sessions must stay isolated.

*Verified tests/live.* Control unit tests cover vocabulary rejection, semantic
fast-path with gateway fallback, per-node telemetry, graph rules execution, and
route conflict/invalid-graph rejection before run creation; routecapture,
benchmarks, handlers, CLI (including `agent-session run --graph`) and UI tests
pass. Live Moto G7 experiment `de6cce56-f32e-45dc-9078-94e1cb6f4890` passed
`android-open-settings` with `direct_route_steps=0` and graph evidence
(`ticks=1`, `observer.world`/`policy.rules`/`verifier.action` each executed
once, `graph_spec_hash=sha256:d101e221...`, `graph_used_gateway=false`). Route
policy decision `4866436d-f98f-4536-9170-6c0dc99f631b` exposed the three-node
graph in `runtime.graph` with no `runtime_error`; a route-bound session run
applied it, verified Settings foreground, recorded `graph` in `run_started`
and captured feedback `a7fcf280-a325-48de-b8bd-c0d7d02f773c` (reward 1, regret
0, 4,148 ms). A second live CLI run (`agent-session run --graph`) passed in
session `b9d255ce-2104-430b-88ad-b3a4e24489af` with the graph in its runtime
and `run_started` event, and headless Chrome Studio rendered `Live graph: 3
nodes · output verify` with zero console/page errors.

### D-128 — Local VLM context is configurable and live-qualified under host VRAM contention (2026-12-23)

*Finding.* D-120's detached supervisor had live evidence only for the
fail-closed refusal path: the host held 4,577 MiB physically free, below the
default 4,600 MiB guard and the shared ledger's ~3.72 GiB free, while the
actual managed llama-server used about 4.01 GiB. Its context window was also
hard-coded to 8,192 despite context sizing being a direct lever for fitting a
constrained GPU window. The lifecycle therefore had no successful live
start/health/inference/stop qualification.

*Decision.* Add `context_size` (512–32768, default 8192) to
`LocalVLMStartRequest`, `LocalVLMSupervisorConfig` and `LocalVLMStatus`, CLI
`benchmark local-vlm start --context-size`, and pass it to llama-server `-c`.
Stopped status reports the default context size for discoverability. Keep the
conservative default `min_free_gpu_mib=4600`; when the host ledger has a
smaller admissible window, the operator may explicitly choose a smaller
reservation and context size. Also fix the concurrent `SessionsPage.test.tsx`
fixture typing so full UI `tsc --noEmit` is green.

*Alternatives.* Auto-shrink context based on free GPU: rejected because it
silently changes model input capacity; an explicit request is auditable and
versioned. Lower the global min-free default: rejected because the guard
exists to protect concurrent services. Stop other GPU workloads to free VRAM:
not authorized and unnecessary once the request is explicit.

*Verified tests/live.* Local VLM unit tests cover context validation, default
status, start/status/stop, denial and reattach. Live on the restarted scenario:
`benchmark local-vlm start --context-size 4096 --min-free-mib 3400
--timeout-ms 120000` returned `running=true`, `healthy=true`, pid 4185989,
supervisor_pid 4185861, context_size 4096, capacity claim
`clm-af6e85fe17a779bdfbdd6df7c3556d54` (3.32 GiB granted / 4.01 GiB observed).
The API status endpoint reported the same supervisor/claim, a direct
`POST /v1/chat/completions` returned `OK`, and `benchmark local-vlm stop`
returned `stopped=true`/`was_running=true`; both processes exited, the claim
and state file were removed, and physical free GPU returned to 4,577 MiB.
Full UI `tsc --noEmit` now passes after the SessionsPage fixture typing fix.

### D-129 — Pixel-only frame components are shared between benchmarks and live graphs (2026-12-23)

*Finding.* D-127 gave live sessions a declarative graph runtime, but the
pixel-only components (`observer.frame`, color/blob/gap detectors, linear
tracker, reactive/tracker/control/text policies, OCR) existed only inside the
benchmark graph controller. Live graphs could not use visual control without
duplicating algorithms and validation, and `AgentPlan` had no typed way to
express a coordinate tap or text action. Duplicating those components would
have created two coordinate systems and two config contracts.

*Decision.* Add domain-neutral `api/internal/framegraph` with the shared
config types, strict validators, pixel/detector/tracker/policy/OCR algorithms,
handler constructor and canonical `Action` parser. Benchmark frame graphs now
delegate validation, handlers, actions and OCR to this package; thin internal
wrappers remain for existing benchmark tests. Live graphs validate and register
the same components plus `bridge.plan`, which consumes the shared action map
and produces a plan envelope: `click` becomes a typed `tap` with normalized
`point` coordinates (0..1), `key` supports an explicit optional platform
`key_map` (for example `ArrowDown -> KEYCODE_DPAD_DOWN`), `text` becomes a
text plan, and `wait`/not-found returns a `confident=false` envelope so a
declarative fallback can handle it. `AgentPlan` gains a typed `point` field;
`tap` and `text` are declared agent-capable operations and map through
`agentFlowStep` to the existing flow input contract. Control still owns
observation capture, policy/confirmation, leases, execution and terminal
verification; graph nodes only produce candidate plans. `bridge.plan` rejects
`policy.text` focus coordinates because one plan carries one typed step (use a
separate tap step instead; focused text is staged as tap-then-text by D-132).

*Alternatives.* Copy the pixel handlers into `control`: rejected because
validation and coordinate behavior would drift. Let frame nodes execute pointer
actions directly: rejected because leases, policy checks and verification belong
to the control execution owner (D-127). Encode tap coordinates in an action
string or arbitrary value map: rejected because a typed normalized `point` is
bounded and cannot smuggle step arguments. Hardcode platform key names in frame
policies: rejected because the same frame topology must work across browser,
desktop and Android; an explicit validated `key_map` keeps platform adaptation
data-driven.

*Verified tests/live.* `internal/framegraph`, strategy, flows, benchmarks,
control, routecapture and handler suites pass; new control tests cover frame
graph validation, pixel-to-tap planning, platform key-map bridging, end-to-end
tap execution through the agent loop, and invalid topology/config rejection.
Live on the restarted scenario with the Moto G7 (`android-6affcac615a281a2`),
session `eea49a10-9bbd-4040-bcad-a0194b5ff9bb` ran the eight-node frame graph
with `observation_preference=image-only` and `expect-foreground-package=
com.android.settings`: `detector.blob` found the Settings icon, `policy.reactive`
emitted a click, `bridge.plan` produced a normalized `tap`, the control loop
executed it and the next iteration matched `state.foreground_package ==
com.android.settings` into `goal_met`; run
`5e458dd5-a2f1-479d-ab5c-218318936479` finished `passed`, `goal_verified=true`,
1 action attempt/completion, 1 planner call, 0 inference calls in 11,356 ms,
and the device foreground confirmed `com.android.settings` before being
returned home.

### D-130 — Live graphs expose gateway-owned visual grounding as detector.visual (2026-12-23)

*Finding.* D-129 let live graphs use deterministic pixel heuristics, but
general app localization still required a model. Device Control already had a
provider-neutral visual grounding resolver in `flows.Resolver` (ai-gateway
`locate.visual` role, canonical normalized bounds, locator payloads, privacy
provenance) used when `semantic-target` falls back from the accessibility
tree. That capability was not available as a declarative graph component, so
live topologies could not combine visual grounding, pixel trackers and typed
actions without leaving the graph runtime. A live qualification attempt also
showed the failure summary was opaque because `select.first` and
`bridge.plan` did not carry a detector's reason through policy wait actions.

*Decision.* Add `detector.visual` to the live graph vocabulary: one
`observer.frame` input; config requires exactly one of `target` or
`from_goal=true` and optional `confidence_threshold` (0..1, default 0.70). It
lives in the control graph runtime because it calls ai-gateway through the
service's `visualInferenceRunner` seam (injected as `LiveGraphVisualLocator`,
using `flows.NewResolver` with fresh frames so stale anchors cannot replay
across layouts); provider/model selection remains gateway-owned. The node
returns logical `x`/`y` (derived from the resolver's normalized bounds),
`bbox`, `bounds`, `confidence`, `provider`, `model`, `rung` and `duration_ms`,
or `found=false` with a bounded `reason` for unresolved/unavailable routes so a
declarative fallback can handle it. `policy.reactive` accepts it as a detector
input and `tracker.linear` accepts it for tracked visual targets; `bridge.plan`
still turns policy action maps into typed plans. A graph containing
`detector.visual` is reported as gateway-using even when no `policy.gateway`
node is present. Also propagate detector/policy reasons through
`policy.reactive|tracker|control -> bridge.plan -> select.first/verifier.action`
errors so live failures name the blocked rung instead of only "no input
matched".

*Alternatives.* Put a provider SDK or model pin in live graph config: rejected
because ai-gateway owns provider/model selection and privacy routing (D-126,
D-127). Use the benchmark `detector.vlm` handler directly: rejected because it
reads a benchmark controller model config, not the live gateway seam. Resolve
the frame through durable anchors: rejected for this node because anchors are
target-keyed and could replay stale coordinates after the UI changes.
Swallow unresolved results as errors: rejected; fallback graphs need a
`found=false` value with a reason, while invalid resolver responses still fail
closed.

*Verified tests/live.* Control tests cover config/input validation, missing
resolver rejection, resolved bounds -> normalized tap plan with node `calls=1`,
unresolved/unavailable fallback without error, reason propagation, and an
end-to-end agent loop with the fake gateway response fixture asserting the
`locate.visual` request, attachment and resulting normalized tap. Full affected
API suites pass. After fixing the local gateway role selection (D-131), live on
Moto G7 with `observation_preference=image-only`, session
`ff069829-499e-467d-93a4-8c0cc44f2a9f` (agent run
`3fa64a98-c12f-4aa6-b71e-e711de8170ec`, session run
`d5c81b88-ffc9-44f8-b391-58cebf3afb64`) grounded the Settings gear icon in
8.13 s (`calls=1`, confidence 0.95), bridged the click to a normalized tap,
verified `com.android.settings` foreground and finished `passed` with
`goal_verified=true`, 1 action attempt/completion, 1 planner call in 18.45 s.
The initial attempt failed closed because `locate.visual` used `qwen3-vl:4b`,
which emits thinking-only text under Ollama 0.30.10; that routing defect is
fixed by D-131.

### D-131 — ai-gateway locate.visual uses a dedicated local vision.locate role (2026-12-23)

*Finding.* LLM visual grounding through `locate.visual` was unusable locally:
its Ollama candidate resolved `vision.default` to `qwen3-vl:4b`, which under
Ollama 0.30.10 populated the thinking channel for the whole 512-token cap and
returned an empty response even with the gateway's `think:false`, producing
`INFERENCE_ERROR_CODE_UNAVAILABLE` after 28–59 s (route evidence
`rt-9667a5b2c8ef080d`, `rt-66d4f39f0480b0b1`). Direct probes of installed
`qwen3.5:4b` with thinking disabled returned valid normalized bounds JSON for
the same frame in 16.2 s.

*Decision.* Add a scoped Ollama resource role `vision.locate` using
`qwen3.5:4b` with `coordinate_convention: normalized_1000` and a 1024-token
cap, and point `locate.visual`'s Ollama candidate at it while leaving
`vision.default` (and its other consumers) unchanged. Regenerate the provider
catalog and capability reference, update the `locate.visual` catalog test
expectation, and update the resource-ollama model census test to the current
22-model policy. The gateway still owns provider/model choice; Device Control
only requests the role.

*Alternatives.* Change `vision.default` globally to `qwen3.5:4b`: rejected
because other visual roles have separate qualification policy and
`vision.qwen35.critic-probe` exists for that evaluation. Bypass the gateway in
Device Control with the managed local VLM directly: rejected because provider
and model selection stay gateway-owned (D-126, D-127). Keep retrying the empty
response: rejected because it is deterministic and wasteful.

*Verified tests/live.* `resource-ollama policy resolve --role vision.locate`
resolves `qwen3.5:4b` with `normalized_1000`; `make verify-provider-catalog`
and `make verify-gateway-catalog` pass; ai-gateway inference/providers/
rolecatalog/catalog/gatewaycatalog/gen-provider-catalog tests pass;
resource-ollama policy/models/policycmd tests pass. A live Device Control
resolver probe on the Moto G7 frame returned `resolved/vision` bounds
`[0.254, 0.078, 0.396, 0.131]` confidence 0.95 provider `ollama` model
`qwen3.5:4b` in 19.6 s. Live detector.visual graph qualification then passed
on Moto G7 session `ff069829-499e-467d-93a4-8c0cc44f2a9f` in 18.45 s
(`goal_verified=true`, one tap, one gateway call, `graph_used_gateway=true`).

### D-132 — Focused frame text bridges as a staged tap then text tick (2026-12-23)

*Finding.* The shared frame graph could express `observer.ocr` ->
`policy.text` with a focus point and benchmark `executor.browser` handled the
focus and text in one step, but live `bridge.plan` refused any focused text
action. That blocked live OCR/typing graphs even though one typed plan cannot
represent two independent device operations. An initial live OCR attempt also
showed why failing closed was necessary: a tight ROI clipped the rendered
heading and produced an empty plan instead of guessing.

*Decision.* Keep one typed `AgentPlan` per tick and stage the focus in the
`bridge.plan` node's persistent graph state. When a text action carries
`focus [x,y]`, the first tick emits a normalized `tap` at that point and
records the armed focus; the next tick emits the `text` only if the policy
still proposes the same focus. A changed focus emits a fresh tap; a wait,
click, key or unfocused text clears the stage. The shared `observer.ocr` and
`policy.text` components remain unchanged and live graph authors can still
explicitly split focus and text steps.

*Alternatives.* Extend `AgentPlan` to carry a multi-step script: rejected for
this change because tap and text are separate policy/lease/readback steps and
the control loop already sequences verified steps safely across iterations.
Make `bridge.plan` silently emit only text and depend on the host to focus:
rejected because it silently drops an explicit graph config. Keep rejecting
focused text: rejected because it made the shared typing component unusable in
live sessions.

*Verified tests/live.* Unit tests cover validation, focused text v1 emitting a
normalized tap in 800x600 space, the next tick emitting text, focus movement
re-tapping, unfocused text clearing state and wait clearing state. Live on Moto
G7 Chrome with a local test page: session
`9d0c5a70-a17c-46ec-9d6f-561342c3ce27`, run
`804fcb24-61a1-46ab-a760-b0040bc152aa` (agent run
`00c403ee-12f8-4e9e-9a6b-ffaf4ee18ebb`) completed `passed` with
`goal_verified=true` in 10.35 s; two action attempts/completions (tap focus,
then text), three planner calls, two OCR executions, zero node errors, zero
inference calls, and the resulting input screenshot OCR read `HELLO`.

### D-133 — Live graph planner owns terminal completion for assertions (2026-12-23)

*Finding.* With a graph run and `--expect-foreground-package com.android.chrome`,
a foreground assertion already true before the run, the control loop's
post-action auto-verification credited the first unrelated tap with satisfying
the assertion and ended before the graph's text step. That made an operator
assertion a precondition check rather than evidence that the graph reached its
terminal condition.

*Decision.* For runs using `LiveGraphPlanner`, skip the non-graph post-action
assertion auto-verification. Only the graph's `goal_met` result can satisfy
the operator assertion through `verifyReportedGoal`; graph topology must
include a terminal rule when it needs to finish. Direct routes and non-graph
planners keep their existing early-verification behavior.

*Alternatives.* Reject assertions that are already true at the start: rejected
because some assertions (such as selected-control state) are not cheaply
available in the initial device state and because assertions are terminal
evidence, not preconditions. Always require graph authors to omit assertions:
rejected because terminal assertions remain valuable independent verification.
Remove post-action verification for all planners: rejected as a wider behavior
change outside the graph runtime.

*Verified tests/live.* A regression graph with a pre-satisfied foreground
assertion and two key steps now executes both actions and completes only after
the third tick's `goal_met` (3 ticks, 2 attempts/completions,
`goal_verified=true`). The existing graph runtime launch test now expects two
graph ticks. Live OCR run `804fcb24-61a1-46ab-a760-b0040bc152aa` executed both
tap and text and passed with `goal_verified=true`; live visual grounding run
`999c62bc-e352-4101-8f10-2ec83a3432b6` executed one tap, confirmed its graph
terminal rule on tick two and passed with `goal_verified=true`.

### D-134 — Attribute live visual grounding to agent inference evidence (2026-12-23)

*Finding.* Live `detector.visual` graph telemetry reported node `calls=1`, but
the agent run and session summary reported `inference_calls=0` and route
capture recorded no tokens or cost. The gateway response carried provider,
model, usage and `provider_calls_made`, but the flow resolver lowered it to
bounds/provider/model only, so the live planner had no evidence object to
return to the agent loop.

*Decision.* Add a typed `Inference *AgentInferenceEvidence` to the resolver
`Result`, populated from the gateway response with role `locate.visual`,
provider/model, provider call count, usage tokens/cost/provenance, billing
operation, latency and the resolver's privacy provenance. `detector.visual`
copies that evidence onto the graph planner when the vision rung ran;
semantic and visual-anchor-only resolutions leave it nil so no inference is
attributed without a gateway call. Existing `AgentRun.InferenceCalls`, session
summary counts, route capture and usage aggregation then report the call
without a parallel accounting path. Custom/test locators that return a vision
rung without usage still synthesize minimal routing facts.

*Alternatives.* Keep node telemetry as the only accounting: rejected because
session summaries, route feedback and token/cost budgets read
`AgentRun.InferenceCalls`. Re-query the gateway for usage: rejected because the
response already carries authoritative values. Count the call inside Device
Control without the resolver response: rejected because tokens, model and
privacy provenance would be invented.

*Verified tests/live.* Resolver tests assert usage tokens/cost and provenance
are captured on a vision result and remain nil on semantic/anchor paths; live
graph tests assert `locate.visual` evidence on the planner and session run
summary. Live Moto G7 session `28034dfb-971b-4d50-b0f7-008171c58723`, run
`999c62bc-e352-4101-8f10-2ec83a3432b6` reported `inference_calls=1` with
provider `ollama`, model `qwen3.5:4b`, one provider call, 759 input / 44 output
tokens, 19.998 s latency, outcome `selected` and zero cost; graph telemetry
recorded one visual execution with `calls=1` and 20.008 s.

### D-135 — Managed browser targets join the live agent device path (2026-12-23)

*Finding.* Managed browser targets already owned frames, input and a claimed
control lease, and the surfaces API exposed them to people, but live agent
sessions and graphs could only address Device Control inventory records and
strategy overrides. A browser target could not be passed to
`agent-session create` or run through the shared live graph planner even though
its frame/input path was suitable for image-only graphs. The host desktop
remains on a separate signed portal/Agent Manager grant path, so it was not a
substitute for browser target support.

*Decision.* Add `strategy/browsertarget`, a narrow strategy adapter over the
managed target service that implements `Strategy`, `Observer`, `StateReader`
and `InputActuator` with only the modalities it can prove: `screenshot` frames
and `tap`/`key`/`text` input (no fabricated semantic tree or foreground
package). Each actuation claims the target's own human-control lease with an
empty token, forwards one pointer/keyboard event, and releases in a bounded
cleanup path even when input fails; the target service still rejects a target
already held by a person or another driver. Observation decodes the target
JPEG frame, and state reports an awake/unlocked screen with the latest frame
dimensions rather than inventing a foreground package.

Control gains `SetBrowserTargets`, wired from the browser runtime, and
`resolveAgentSessionDevice` accepts `browser:<target-uuid>` selectors.
`ensureBrowserTargetDevice` opens an offline retained target, registers or
refreshes a synthetic `browser` device record with local transport metadata,
and attaches the per-device strategy override. Create, observe, act and
delegated-run paths call the same refresh so sessions restored after an API
restart reopen the retained target, restore its saved URL and reattach their
truthful state observation. Browser targets stay in the surfaces inventory;
the synthetic device record exists only to route the live agent/flow owner
through its existing lease, policy and verification boundaries.

*Alternatives.* Call the browser target service directly from the agent loop:
rejected because it would duplicate typed plan validation, policy, device
leases and readback outside the flow owner. Add browser targets to the normal
device discovery inventory: rejected because browser ownership and lifecycle
belong to the browser target service, and idle profiles should not appear as
physical devices before an agent addresses one. Implement the host desktop as
a strategy instead: rejected for this change because desktop access requires
the signed portal/Agent Manager handoff, not a direct browser target lease.

*Verified tests/live.* Adapter tests cover modality declarations, frame/state
mapping, normalized tap/text/key translation under claim/release, release on
input failure, rejected actions and target-service errors. Control tests cover
offline-target opening, invalid selectors, missing targets and a live graph
session executing tap then text through the managed-browser adapter. Live on
the local managed browser target `a9e1ede6-c4c3-4a87-8448-39c84402a23f`
(800x600 local page), session `00ed2397-5f4d-42f7-a82c-0d868d6df951` run
`6c60927f-be25-453c-a74f-1462aeeb5cee` passed an image-only OCR/typing graph
in 335 ms (`goal_verified=true`, 2 action attempts/completions, 3 planner
ticks, 2 OCR executions, zero errors/inference calls); frame OCR confirmed the
input value `HELLO`. After an API stop/start the session restored as
`suspended` with automation off; `resume` and
`observe --modality state` reopened the retained target at its saved URL,
re-registered the synthetic device and returned `screen_state=on`,
`lock_state=unlocked`. A second run `af9239d4-cdd3-44f0-8f0d-32c7280c3682`
passed in 400 ms with the same two actions and input OCR `HELLO`.

### D-136 — Browser accessibility semantics and reference activation join the shared graph vocabulary (2026-12-23)

*Finding.* Managed browser targets exposed frames and pointer/key/text input to
live sessions, but their normalized accessibility tree was only reachable
through an Agent Manager workspace handle. Live graphs and semantic policies
therefore could not use browser semantics or activate an accessible control
without coordinates or a VLM call. The driver also requires an active
workspace control scope for accessibility observation and typed run actions on
managed-target sessions; without one the observation fails closed with
`browser viewing is disabled`.

*Decision.* Add `browsertargets.Service.AccessibilityTree`, a read-only
normalized tree observation that installs or reuses a short-lived,
origin-bound, view-only owner workspace scope for the current target page and
verifies the exact live session/page in the response. Add
`browsertargets.Service.ActivateSemanticRef`, a typed click-only instruction
over a current opaque accessibility ref under the target's claimed control
lease and the same observed scope. Navigation and retained-target restoration
clear the owner scope before moving so a stale or expired workspace scope
cannot block navigation.

Extend the shared semantic snapshot/element contract with an optional opaque
`Ref` and a `SemanticRefActuator` interface. `strategy/browsertarget` now
declares `semantic-tree`, advertises `semantic-target` input, maps the
normalized browser tree (roles, names, states, refs, bounded element count)
into `SemanticSnapshot`, and activates a reference under claim/release. The
semantic-target flow path tries a unique actionable reference from the
current/reused snapshot before falling back to coordinate or visual
resolvers, so `observer.semantics` and `policy.semantic` graphs can execute on
managed browser targets without pixel inference while retaining the existing
visual fallback when the target is absent from the tree.

*Alternatives.* Map accessibility nodes into synthetic pixel bounds: rejected
because the normalized tree intentionally carries no geometry and inventing
coordinates would be unsafe. Call the Agent Manager workspace route from the
live session: rejected because operator-owned browser targets are not Agent
Manager runs; the target service owns their claim lifecycle. Let the owner
workspace scope expire without clearing on navigation: rejected because the
driver's document navigation guard blocks cross-origin navigation while an
expired scope is installed; navigation now clears it first.

*Verified tests/live.* `browsertargets` tests cover origin validation, scope
install/reuse, navigation scope clearing, typed ref activation, invalid refs
and wrong leases; adapter tests cover tree-to-snapshot mapping, ref action,
claim/release and failure cleanup; control tests cover a full semantic live
graph through `browser:<target-uuid>`. Live on managed target
`a9e1ede6-c4c3-4a87-8448-39c84402a23f` at
`http://127.0.0.1:18081/browser-semantic.html`: `agent-session observe
--modality semantics` returned one actionable button (`Activate target`), and
session `fc2c191d-0253-4254-a7d5-2b25333fd3ea` run
`73d0c875-6361-4876-bec5-e299fd38332b` passed a semantic-only graph in 114 ms
with one action attempt/completion, two planner calls, zero inference calls
and `goal_verified=true`; frame OCR read `Done` and `ACTIVATED`. After an API
restart and reload of the same page, run
`7fbe2d22-98c3-4157-a708-8f7d4cdafa30` passed in 118 ms with the same action
and result.

### D-137 — Approved signed desktop turns drive live graphs through the existing desktop lease (2026-12-23)

*Finding.* Host desktop surfaces already had a signed helper and Agent Manager
review path (`DesktopAgentTurn`), but live agent sessions and graphs resolved
`host-desktop` only through the discovery strategy, which has no observer or
input actuator. The flow owner also acquires a competing exclusive device
lease, which an approved desktop turn already holds. Directly exposing the
human desktop claim to agents was rejected because the desktop helper's
reviewed share is a human-only decision bound to one Agent Manager run.

*Decision.* Add a per-device `desktop-agent` strategy backed by the current
`DesktopAgentTurn`: observe requests one fresh single-use frame revision
through the signed helper, state reports awake/unlocked screen and display
dimensions, and tap/navigation-key actuations consume that exact revision.
`ensureDesktopAgentDevice` binds `host-desktop` only when a current approved
turn exists and a service-injected verifier confirms the calling request's
verified Agent Manager run holds the turn's exact grant. The verifier is wired
in `main` using `provenance.ForwardedIdentityToken` and
`agentAuthority.VerifyDeviceTargetGrant`; local operator or foreign-run
callers fail closed before any session binding or effect. The agent loop
reuses the held desktop turn lease rather than acquiring a competing Device
Control lease, while expired/revoked turns fail closed at both the binding
refresh and the signed helper boundary.

*Alternatives.* Expose `DesktopViewer.Claim` (the human claim path) to agent
sessions: rejected because it would bypass the reviewed Agent Manager desktop
share decision. Let the agent loop acquire a second normal lease: rejected
because the approved desktop turn already holds the exclusive device lease
and a second lease would break the single-owner invariant. Cache desktop
authority in the synthetic device record: rejected because the turn can be
revoked or expire; every session operation refreshes the binding and verifier.

*Verified tests/live.* Signed helper tests on a private Xvfb display cover:
- `TestDesktopAgentSessionRequiresApprovedTurn` (no turn fails closed with
  explicit guidance);
- `TestDesktopAgentLiveGraphRunsThroughApprovedSignedTurn`: start a real
  signed helper, approve a desktop turn through the fixture review callback,
  deny one foreign authorizer, then create a `host-desktop` session and run a
  graph (`observer.frame` → `policy.rules` normalized tap →
  `verifier.action`). The graph passed in **37 ms** with one action
  attempt/completion, two planner calls, zero inference calls,
  `goal_verified=true`; `xdotool` confirmed the pointer landed at `320,240`.
  The live desktop CLI check without an approved turn now returns the explicit
  guidance error instead of an unknown-device failure. Live host-desktop graph
  execution still needs an eligible Web Console run plus the local person's
  desktop share approval; the current environment's Agent Manager request was
  refused and no human approval can be supplied by the agent.

### D-138 — Local operator desktop graphs bypass Agent Manager approval and use the signed helper directly (2026-12-23)

*Correction.* D-137 required an eligible Web Console run, a host-desktop
turn request, and a reviewed desktop share before a live graph could use the
local desktop. That over-gated the machine's own operator and contradicted the
existing desktop-access rule: an agent running as the machine's user is
already authorized to use that desktop, and the interactive desktop consent
switch defaults to disabled. The local signed helper, OS peer identity,
verified login, exclusive lease, and fresh-frame revision are the structural
boundaries; an Agent Manager identity/share decision is not required for the
local operator path.

*Decision.* When the local signed helper is available to the local operator,
`host-desktop` live sessions use a `desktop-local` strategy directly:
- each observation opens/holds the helper's exclusive local control claim via
  the signed desktop owner and captures a fresh frame,
- each tap or navigation key captures one fresh frame revision and consumes it
  through the signed helper,
- the agent loop reuses the helper's held Device Control lease rather than
  trying to acquire a second lease,
- the claim is released when an observation/action batch or delegated run
  ends, leaving the surface idle.

The approved `DesktopAgentTurn` verifier path remains for Agent Manager runs
that already hold a desktop grant, but no local desktop graph run is gated on
creating one. Local desktop access still fails closed on unavailable helper,
non-local callers, active competing claims, expired leases, and unsupported
inputs.

*Verified live.* With `DEVICE_CONTROL_DESKTOP_CONSENT` disabled (the declared
default), no Agent Manager run, no desktop turn request, and no share prompt:
`agent-session create host-desktop` succeeded; session
`0a3c7ab1-a127-454b-b27b-1c3e1f2ed28d` ran graph
`observer.frame` → `policy.rules` `ArrowUp` → `verifier.action`, and run
`aefeea5b-0d82-4147-aac4-e0bf7ba4af6c` passed with `goal_verified=true`,
1 action attempt/completion, 2 planner calls, 0 inference calls and 4,407 ms;
`/api/v1/surfaces/host-desktop` returned `driver=idle` afterward and no live
session remained. Signed-helper Xvfb tests cover both the local path and the
approved-turn fallback, plus fail-closed cases.

### D-139 — Interactive sessions own a live, switchable observation stream (2026-12-24)

*Context.* A session could take one-shot compact observations with `observe`, and
a device could be followed with `device follow`, but the session itself had no
live channel. Selecting another modality meant polling or opening a second
stream, so an agent could not keep one persistent control context while
watching the cheapest channel and switching to another as the task changed.

*Decision.* `GET /api/v1/agent-sessions/{id}/follow` and
`device-control agent-session follow <id>` stream the session's selected live
modalities using the existing `StreamObservations` owner. Preparation validates
the session, modality catalog, required arguments and device binding before any
streaming headers commit; an optional initial modality list updates the
session's persistent selection like `observe`. While streaming, the service
watches session events and, when `observe` or `configure` changes the selection
(or a package/CDP context value), cancels and replaces the underlying source on
the same connection, emitting a `selection` event naming the new modalities.
Channels that gain an unsatisfied argument requirement emit an honest `gap`
event while the remaining channels continue. Cancelling the session closes the
stream. `observe` also returns the same deduplicated transport `references` for
its selected modalities, so a first one-shot observation carries the guidance
for the chosen path without dumping the whole catalog. Semantic projections now
include `ref` and non-zero `bounds`, and semantic-target resolution accepts an
exact opaque `ref`.

*Alternatives.* Require clients to reconnect `device follow` after every
selection change: rejected because it loses session context, guidance and the
single channel a coding agent is already consuming. Stream raw device events
without session state: rejected because pause/takeover/cancellation and the
persistent selection live in the session owner. Add a second transport or
custom SSE envelope per modality: rejected because the existing
`ObservationEvent` vocabulary already carries modality, kind, transport, data
and honest gaps. Push every command catalog into the stream: rejected in favor
of the existing declared guidance references for the selected transports.

*Switch costs.* Clients that only call `observe` are unchanged. A client using
`follow` must understand `selection` events as control events, not device
observations. Adding a new live modality requires a projector in the existing
observation owner; the session stream needs no per-modality branch.

### D-140 — A local interactive action batch is one flow run with step-boundary hooks (2026-12-24)

*Context.* `agent-session act` advertised a batch under one lease, but executed
each action as its own flow run: repeated preflight, lease registration,
evidence/publish and session persistence. That fixed overhead made short key
batches far slower than the device transport itself, while the device path
already supports multi-step flows at roughly 10 actions/s on the Moto bridge.

*Decision.* Validate the ordered batch up front and execute the valid prefix as
one flow on locally hosted targets. The flow owner gained optional
`beforeStep`/`afterStep` hooks; `beforeStep` checks session state, pending
steering and cancellation before any effect and can stop with a typed
`not_executed` chapter, while `afterStep` projects each chapter to an action
outcome and event. Pause, steering and cancellation still stop before the next
action; the batch keeps per-action outcomes/history and one run id, evidence
bundle and publish. Invalid actions still stop the batch after the valid prefix
with an `invalid` outcome. Remote-hosted devices keep one bounded per-action
dispatch because the node owns its local session and cannot enforce a
control-plane mid-batch hook.

*Alternatives.* Keep one flow per action and only coalesce session
persistence: rejected because preflight, lease registration, evidence and
publish remain per action. Bypass the flow owner and call adapters directly:
rejected because it would duplicate authority, readback, evidence and audit
rules. Dispatch the whole batch to a remote node as one flow: rejected for now
because pause/steering cannot stop between actions at the node without a new
node-side hook; batching remains a local optimization until that contract
exists. Persist the session after every action: rejected because the flow
result is not durable until the run publishes; one final persist matches the
run lifecycle and live events still stream per action.

*Switch costs.* Local batches now share one `RunResult`, so tooling that
assumed a distinct run id per action must read `outcomes[].index` and `kind`.
Remote behavior and the public `act` payload are unchanged. Adding a new
per-step halt reason is a data value (`flowStepHalt`), not a new execution
branch.

### D-141 — Benchmark sandbox is a live composition surface over declared suites and events (2026-12-24)

*Context.* The engine already declared twelve local fixtures, controller options,
early-stop policies, search, routing and an SSE experiment event stream, but
Studio only exposed a public game iframe, catalog cards and a polled experiment
list. An operator could not compose a multi-arm experiment or watch trial and
early-stop events arrive live, and benchmark selection guidance lived only in
prose.

*Decision.* Add declared `suites` to `catalog.yaml` (validated and overlayable
like benchmarks/task sets) and return them from the catalog. Build the Studio
sandbox from catalog data: suites and available benchmarks select the matrix,
controller arms are seeded from `controllers[].options` defaults and edited as
JSON, and early-stop policy/budget, workers, seed and context are sent through
the ordinary `POST /benchmarks/experiments` contract. The page subscribes to the
existing `GET /benchmarks/experiments/{id}/events` SSE stream, displays live
trial/arm/stop events, and closes the stream on terminal events so completed
experiments do not reconnect. No benchmark, controller or policy branch exists
in the sandbox.

*Alternatives.* Keep only polling the experiment list: rejected because trial
metrics and `arm_stopped` reasons arrive only after a poll delay and operator
feedback during screening is delayed. Add a separate sandbox execution endpoint:
rejected because it would duplicate validation, budgets, early stopping,
persistence and routing evidence owned by `Service.CreateExperiment`. Hardcode
suite buttons in the UI: rejected because suite membership belongs with the
benchmark declarations and must be operator-overlayable. Auto-generate full
option-form controls: deferred because graph/policy/model options are nested
documents; seeded JSON from declared defaults keeps the surface data-driven
without inventing a second schema.

*Switch costs.* Existing catalog/experiment API clients remain compatible
(`suites` is additive). Operators see raw JSON option text; malformed options
fail in the browser before the request is sent, and backend Gate still rejects
unsupported combinations honestly. Completed experiments expose only the
synthetic state event over SSE; durable event replay remains separate if added
later.

### D-142 — Completed benchmark experiments replay their persisted event ledger (2026-12-24)

*Context.* D-141 noted that a completed experiment still in the live registry
returned its full in-memory backlog, but after an API restart (or any path where
the process no longer owned the runner) `Subscribe` ignored the persisted
`events_json` column and emitted only one synthetic `experiment_state` event.
That made durable progress history unavailable for exactly the runs an operator
returns to later.

*Decision.* `Service.Subscribe` reads `events_json` for a non-live experiment,
filters by the requested `after` / `Last-Event-ID` sequence, and closes the
stream immediately after replay. `Service.publish` checkpoints the experiment
snapshot and event ledger after every event, so a process crash or interrupted
run replays the events that actually happened rather than only a synthetic
state. A legacy row with no parsed events keeps the honest single
`experiment_state` event (respecting `after`). The existing SSE endpoint and CLI
`benchmark watch <id> [--after <seq>]` become the explicit event-query
contract; no new endpoint or event format is introduced.

*Alternatives.* Keep only the synthetic state event and require callers to
reconstruct history from arm trials: rejected because stop reasons, gate
failures and interleaving order are only in the event ledger. Add a separate
JSON events endpoint: rejected because the SSE contract already carries
sequence ids and resume semantics, and EventSource clients already consume it.
Persist only at terminal completion: rejected because a crash or cancellation
before final persistence leaves an interrupted experiment with an empty ledger;
event-granular checkpoints cost one small local SQLite write per event and
benchmark events are per-trial, not per-frame.

*Switch costs.* Clients that assumed a single `experiment_state` event for
completed experiments now receive the real recorded sequence on rewatch; they
must treat `experiment_finished` (or the closed stream) as terminal just as
live clients do. The synthetic `experiment_state` remains for legacy rows with
no stored event ledger.

### D-143 — Benchmark comparisons are explicit per-arm deltas and architecture stress benchmarks are declared gaps (2026-12-24)

*Context.* The evaluation engine could rank configs and fit routers, but it had
no first-class regression check between a new run and a baseline, and the
architecture-resilience benchmarks discussed for collaboration and
fault-injection behavior were absent from the catalog. Declaring them as
available without a harness would make the catalog dishonest.

*Decision.* Add read-only experiment comparison at
`GET /api/v1/benchmarks/experiments/{id}/compare` and CLI
`benchmark compare <id> [--baseline <id>] [--tolerance-percent <n>]`. Comparison
keys arms by benchmark/controller id, reports config drift, metric/success/
latency/cost/inference deltas, added/removed arms and a per-arm and overall
verdict (`improved`, `regressed`, `mixed`, `unchanged`, `incomparable`,
`changed`). The service default tolerance in the HTTP contract is 5% to keep
timer noise from producing false regressions; passing 0 gives exact arithmetic.
Auto-baseline selection only considers older runs with the same
benchmark/controller/context signature.

Add a new declared `architecture` benchmark family with seven `planned` entries
(`dynamic-capability-loss`, `interface-disagreement`, `live-steering-latency`,
`model-switching`, `shared-hardware-pressure`, `human-interference`,
`delegation-efficiency`) and an `architecture-resilience` suite. Each entry
states the fault-injection or instrumentation harness it needs and its primary
metric; none is runnable or claimable until that harness exists.

*Alternatives.* Gate regression purely on recommendation rank: rejected because
one arm improving can hide another arm regressing and because latency/cost
budgets are not ranking inputs. Auto-select a global prior run: rejected because
it silently compares different matrices/contexts; the auto baseline requires an
exact signature and falls back to an explicit baseline id. Implement
architecture benchmarks as hardcoded test runners or simulated stand-ins:
rejected because a synthetic stand-in would not measure the real authority,
steering or resource path; declared planned entries keep the missing contract
queryable until real harnesses land.

*Switch costs.* Existing callers are unaffected; the catalog grows by seven
planned entries (available count stays 23) and the sandbox only offers available
benchmarks. Compare results are computed, not persisted, so recomputing is
cheap and there is no stale snapshot. Studio renders the comparison under the
watched experiment timeline when a terminal experiment is selected. Future
live fault harnesses can turn a planned entry available without changing the
family, suite or comparison code.

### D-144 — Benchmark experiments export a checksummed portable record (2026-12-24)

*Context.* Experiments, events, traces, deterministic models and routing
decisions were durable in SQLite, but retrieving a run for archival, external
replay or comparison required stitching several APIs and the live process's
database. The reproducibility contract discussed for this work calls for an
immutable record that travels with the run (config, environment, events,
observations, result).

*Decision.* Add `Service.ExportExperiment`, `GET
/api/v1/benchmarks/experiments/{id}/export?include_traces=1` and CLI
`benchmark export <id> [--out <file>] [--include-traces]`. The export uses one
versioned schema (`vrooli.device-control.benchmark-experiment-export/v1`) and
contains the experiment, live-or-checkpointed event ledger, trace summaries,
optionally bounded full traces (50 traces / 8 MiB with `traces_truncated`), the
referenced route decision and related route feedback, and a canonical
`checksum_sha256` verified by `VerifyExperimentExportChecksum`. Studio exposes
an **Export record** download link on each experiment row.

*Alternatives.* Return raw database rows: rejected because it leaks storage
layout and couples consumers to SQLite. Include every full trace unbounded:
rejected because frame traces can be large; summaries are always present and
full traces are explicit and bounded. Sign the bundle cryptographically:
deferred; the SHA-256 checksum establishes integrity against accidental
mutation/truncation while operator auth already controls creation and reading.
Import the bundle back into SQLite: not needed for replay/archive; the exported
schema is self-contained and offline evaluation can consume it directly.

*Switch costs.* Additive read endpoint/command; existing clients unchanged.
The export's canonical checksum depends on struct field order and JSON map
sorting, so schema changes require a new `schema` version rather than mutating
v1.

Import is the write half of the same contract: `POST
/api/v1/benchmarks/experiments/import` and CLI `benchmark import <file>`
verify schema, catalog version, checksum and identity before a transactional
store of the experiment, event ledger, included full traces and compatible
routing decision/feedback rows. Existing experiment ids are always refused
(`ErrExperimentExists`) so imports cannot overwrite shared evidence; conflicting
trace/decision/feedback rows are refused (`ErrExportConflict`), while
byte-equivalent shared rows are skipped idempotently. A running export is
normalized to `interrupted` because no runner owns it in the target process.
Import requires the persistent store (no silent memory-only restore), and trace
summaries without `include_traces` are informational only because the summary
does not contain the replayable observation payload.

### D-145 — Architecture-resilience benchmarks run on a deterministic in-process agentgraph harness (2026-12-24)

*Context.* Seven architecture-resilience benchmarks were declared `planned`
because no fault-injection/instrumentation harness existed. Keeping them
unrunnable left the resilience claims unmeasured; wiring each one to a bespoke
runner would add benchmark-ID branches and fake results.

*Decision.* Add a generic `ArchitectureRunner` and the
`architecture-harness` controller kind. Every architecture benchmark declares
one `architecture` scenario object in `catalog.yaml` (harness kind, checklist
workload, steps, fault window, lag, channels, delegation levels). The runner
builds one observer → select → policy → executor graph per trial and executes
it on the real `agentgraph.Engine`, injecting the declared fault at the tick
boundary. All seven benchmarks are `available` and share the same
instrumentation; controller options select the architecture policy under test
(`observation_preference`, `disable_fallback`, `staleness_policy`,
`steering_policy`, `takeover_policy`, `cadence`, `delegation`,
`pressure_workers`, `tokens_per_round_trip`). Metrics are measured by the
harness: recovery via fallback, stale-observation detection ratio, steering
latency/unwanted actions, policy-switch overhead and retained engine state,
completion under real CPU contention, human-takeover yield latency and withheld
actions, and parent round trips/device actions for delegation. Evidence states
`surface: in-process`, `engine: agentgraph`, `deterministic: true`.

*Alternatives.* Treat the workloads as live browser/device tasks: rejected for
this increment because faults such as capability loss, stale interfaces,
steering, model switching, shared pressure, takeover and delegation need
injectable boundaries that the live transports do not expose uniformly; the
catalog keeps live/external cohorts separate. Report arbitrary simulated
numbers: rejected; every metric comes from engine ticks/handler outcomes, and
delegation tokens are explicitly labelled modeled from counted parent round
trips. Add one branch per benchmark: rejected; the scenario is data and the
runner is generic.

*Switch costs.* Additive controller kind and catalog field; existing
playground/device/external benchmarks are unchanged. Tests cover each harness,
negative controls (disabled fallback, ignored staleness, cached steering,
ignored takeover), catalog validation/stats, CLI options/manifest/evidence and
a full experiment over the suite. The benchmark remains an in-process
architecture microbenchmark; live-device and external-suite claims still
require their own measurements.

### D-146 — External benchmark adapters expose a versioned describe/trial contract and setup probe (2026-12-24)

*Context.* External suites (`OSWorld`, `WebArena`, `AndroidWorld`, ...) plug
into Device Control through `external-command`, but the contract only covered
one trial request/response. Operators had no way to verify setup readiness,
inspect the upstream task inventory or test task selection without spending
trials, and real adapters could not report outcome granularity, selected task
identity, metric agreement or token usage.

*Decision.* Version the contract as
`vrooli.device-control.benchmark-adapter/v1` with two operations: `trial` and
`describe`. Requests carry schema, operation, optional `task_id`/`task_set`
(controller options) and timeout; trial output accepts optional
`schema`/`outcome`/`task_id`/`metric_name`/`input_tokens`/`output_tokens`
while remaining backward compatible with legacy adapters. Validation fails
closed on unsupported schema, unknown or success-mismatched outcome, metric
name mismatch, requested-task mismatch, trailing JSON, non-finite metrics and
oversized output. `describe` returns adapter identity/version, `ready`, bounded
task inventory (≤2000), capabilities and actionable issues; it never consumes a
trial. Expose it as `POST /api/v1/benchmarks/{benchmark}/adapter-check` and CLI
`benchmark adapter-check <benchmark>` with `--command/--arg/--working-dir/
--env/--task-id/--task-set/--probe-timeout-ms`; the CLI exits non-zero when not
ready. Ship `adapters/reference_adapter.py` and `adapters/README.md` as a
local conformance fixture documenting the contract.

*Alternatives.* Probe by running a real trial: rejected because it consumes
budget and may mutate upstream state. Require all new fields on legacy
adapters: rejected because existing adapters would break; optional fields are
validated when present. Bundle upstream suites in-tree: rejected; upstream
owners keep their environments and Device Control keeps the contract boundary.

*Switch costs.* Additive endpoint/response fields/CLI command; existing
external adapters that ignore extra request fields and emit the original output
shape still run. `describe`-unsupported adapters fail the probe honestly.

### D-147 — Controller option schema drives generated sandbox controls (2026-12-24)

*Context.* Studio's benchmark sandbox seeded controller options from catalog
defaults but edited them only as a raw JSON textarea, so operators had to know
option names, value domains and which numbers were integers. The catalog already
declared option names, descriptions, enum values and defaults, but not enough
type metadata to generate controls for booleans, un-defaulted numerics or
multiline JSON options.

*Decision.* Extend `benchmarks.Option` with `type` (`string`, `integer`,
`number`, `boolean`, `enum`, `json`) and `multiline`, and declare full schema
metadata for every controller option. Studio `/benchmarks` renders generated
controls per declared option: enum selects with a **Default** choice, boolean
checkboxes, number inputs with integer/decimal steps, text inputs and multiline
JSON editors (parsed on blur with an invalid-JSON hint), all updating the same
controller options object sent to the API. Raw JSON remains under an
**Advanced JSON** disclosure for undeclared or complex edits. Catalog tests
validates every declared option's type coherence (enum values/default, boolean
defaults, numeric defaults parse, JSON multiline).

*Alternatives.* Keep raw JSON as the only editor: rejected because it pushes
catalog knowledge onto operators and the UI cannot validate domains. Hardcode
input types in Studio per option name: rejected because new controllers would
require UI branches. Infer types only from defaults: rejected because
un-defaulted integer options (for example `max_moves`) would become untyped
strings that break backend option parsing.

*Switch costs.* Additive JSON fields on controller options; existing API clients
ignore them. Option tests constrain future controllers to declare coherent
schema metadata.

### D-148 — Architecture resilience adds live-session fault injection on real agent sessions (2026-12-24)

*Context.* The architecture-resilience family ran only on a deterministic
in-process agentgraph harness. Steering, human takeover, shared hardware
pressure and delegation measurements were reproducible but not exercising real
Device Control sessions, leases, step boundaries, event timestamps or device
transports.

*Decision.* Add `architecture-harness` controller option `transport` (`in-process`
default, `live-session`) plus a narrow `LiveSessionBackend` seam. Production
`ControlLiveSessionBackend` wraps `control.Service` session create/act/steer/
take-over/release/cancel/get APIs, resolving a stored/actionable device without
an unbounded discovery probe. `live-session` supports:
- `live-steering-latency`: real `wait` batch, inject `SteerAgentSession` after
  the first action starts, measure request-to-stop latency, require no action
  start after acknowledgement and retained pending steering.
- `human-interference`: real batch, inject `take_over` after first action start,
  measure yield latency, reject agent actions after acknowledgement, `release`
  and require active state again.
- `shared-hardware-pressure`: baseline and pressure batches on a real session
  under real host CPU contention workers.
- `delegation-efficiency`: direct (one session act per action) vs semantic (one
  batched act) with counted parent round trips/device actions; skill/agent fail
  closed.
Evidence is labelled `surface=live-session`, `engine=control-agent-session`,
`deterministic=false` with device/session ids and outcomes. Scenarios whose
provider fault injection is not implemented (capability loss, interface
disagreement, model switching) fail closed for `live-session` while keeping the
in-process harness.

*Alternatives.* Claim live measurements from the in-process harness: rejected
because it cannot observe leases/device timing. Inject faults by raw ADB or
bypassing session authority: rejected; all live operations run through the
session owner. Block all live work until every provider supports fault
injection: rejected; four scenarios now exercise real session boundaries and
fail closed elsewhere.

*Switch costs.* Additive backend seam and controller options; no change to
existing in-process trials. Live runs require an explicit device selector;
tests combine a deterministic fake backend for semantics with live Moto G7
verification.

### D-149 — Live provider faults and runtime variant switch complete live architecture coverage (2026-12-24)

*Context.* D-148 added live-session execution for steering, human takeover,
shared hardware pressure and delegation, but capability loss, interface
disagreement and model switching failed closed because their provider fault
seams were not wired live.

*Decision.* Wire session-scoped provider faults and a switchable session runtime
into `control.Service`:
- `AgentSessionFault` + `SetAgentSessionFault` injects `capability-loss` (the
  selected observation provider refuses the read before calling the device
  provider) or `observation-lag` (the real provider is still read and the
  session serves an authentic earlier observation from a lag window). Faults
  are audited with `fault_injected` events and never persisted across restart.
  Per-item `observed_at` timestamps (now also on state projections) make
  staleness measurable without trusting a channel label.
- `AgentSessionRuntime` + `SwitchAgentSessionRuntime` adds a persisted,
  revision-guarded switch of the session's runtime variant (variant name,
  observation preference, planning mode) that retains goal, context, steering,
  action history, state and unbroken revision history, and feeds delegated-run
  defaults when run input/route runtime does not specify them. Exposed at
  `POST /api/v1/agent-sessions/{id}/runtime` and CLI `agent-session runtime`.
- The live architecture harness now supports all seven scenarios:
  `dynamic-capability-loss` runs a real observation checklist with fallback
  recovery required; `interface-disagreement` compares per-item timestamps and
  counts stale observed/detected/stale-actions under `staleness_policy`;
  `model-switching` switches the live session runtime variant mid-task and
  measures switch overhead plus first post-switch step while verifying retained
  goal/context/steering/history/state. Live model-switching is explicitly
  labelled as the session runtime variant switch, not a remote LLM provider
  swap; the in-process agentgraph policy variant remains the model/planner
  swap harness.
- CLI exposes `--transport`, `--device`, `--batch-actions`,
  `--action-settle-ms` and `--inject-delay-ms`; catalog marks all seven
  harnesses `live_session: true`.

*Evidence.* New control tests cover capability-loss provider blocking, authentic
lagged observations and runtime switch retention/run defaults; fake-backend
harness tests cover the three new live scenarios and negative controls. Live
Moto G7 (`android-6affcac615a281a2`) experiment
`57524edc-0cdb-4c74-9dae-3ca088a77ccc` passed all seven scenarios (capability
loss recovered via semantics at step 0 with 6/6 actions; interface
disagreement 2 stale observed / 2 detected; steering 19.568 ms; model switching
retained all state with 0.079 ms switch overhead, 3,421.922 ms first post-switch
step and 4 post-switch actions; pressure 8/8 + 8/8; takeover 0.802 ms;
delegation 1 round trip / 8 actions).
Live negative controls failed honestly: `disable_fallback` experiment
`b91e7ef2-4849-42d7-8340-048c99554f51` (2 skipped, no recovery) and
`staleness_policy=ignore` experiment `0cddcf61-389f-4579-b304-cc3e6855720c`
(2 stale observed, 0 detected, 2 stale actions).

*Alternatives.* Marking model-switching live-supported while only changing
benchmark-local state: rejected; the switch goes through the real persisted
session runtime and is named honestly. Serving a fabricated stale timestamp:
rejected; lag serves authentic earlier provider observations. Retaining a
blanket fail-closed path: rejected now that provider seams exist.

*Switch costs.* Additive session fault/runtime fields and one new POST route;
existing sessions default to the `primary` runtime and no fault. Live
delegation `skill`/`agent` levels still require a delegated-run backend.

### D-150 — Live session action throughput is a declared benchmark (2026-12-24)

*Context.* Session batching was qualified only by ad-hoc live probes, and
Android/browser/desktop throughput could not be compared through the catalog,
sandbox, CLI or experiment store. Browser targets were also invisible to live
architecture resolution because the synthetic device is registered through the
operator-owned session path, not stored device discovery.

*Decision.* Add the architecture-family benchmark
`session-action-throughput` (`level: 0`) and the `live-session-throughput`
suite. Its `session-throughput` harness is live-session only:
- Controller options `action_kind` (`wait`/`key`/`text`/`semantic-target`),
  `action_target`, `action_settle_ms`, `transport=live-session` and `device`
  (2–32 actions from `architecture.steps`).
- Trial execution measures a single `wait` setup probe (fixed lease/preflight
  overhead), one warmup action of the configured kind, then one measured batch
  of N coordinate-free actions in a single session `act` flow. Evidence reports
  `surface=live-session`, `engine=control-agent-session`, `device_id`,
  `session_id`, action kind/target, passed/failed/not-executed counts,
  `setup_wall_ms`, `warmup_wall_ms`, `batch_wall_ms`, `actions_per_second`,
  `fixed_overhead_ms` and `incremental_ms_per_action`.
- Catalog option metadata and CLI `benchmark run` flags expose
  `--action-kind`/`--action-target`; `--transport`, `--device` and timing flags
  already exist for architecture trials.
- `ArchitectureRunner` carries the authenticated experiment owner into live
  trials, and `control.Service.ResolveSessionDevice` resolves synthetic
  `browser:<uuid>` and `host-desktop` selectors through the same registration
  path agent sessions use, so operator-owned browser targets work in live
  architecture benchmarks without weakening target isolation.

*Evidence.* Unit/harness tests cover throughput measurement, warmup, validation
and gate fail-closed behavior; catalog/handler expectations update to 39 total
/ 31 available / 8 architecture. Live experiment
`63bf1ae5-510f-479e-a0fc-6d35728dfe0a` on Moto G7, a managed browser target page
and the local host: all 32/32 actions passed for browser `key` (11.63 actions/s;
batch 2,750 ms; setup 24 ms; incremental 87.9 ms), browser `semantic-target`
(8.74 actions/s; batch 3,661 ms; incremental 117.4 ms) and Android `key`
(12.08 actions/s; batch 2,649 ms; fixed setup 2,345 ms; incremental 9.8 ms).
An earlier sample (`8b1e0524-affb-44c8-9f33-b569663832cf`, without warmup)
measured browser key 31.66 actions/s and semantic 14.61 actions/s, showing host
load variance; the warmup run is the declared benchmark record.

*Alternatives.* Keep ad-hoc timing only: rejected because it cannot be
replayed, compared, routed or shown in Studio. Measure `wait` actions only:
rejected because it cannot qualify real input transports. Hide cold fixed setup:
rejected; setup and warmup wall times are reported separately from the
measured batch.

*Gaps.* Desktop throughput remains blocked in the benchmark path because async
experiments lose `operator.Local(ctx)` (Gate rejects local signed desktop
helper) and a local desktop session's viewer claim is released between batches
while the helper cannot reopen the screen; this is recorded in PROBLEMS for the
desktop runtime owner. Semantic-target throughput is sensitive to host load and
accessibility-tree latency (8.7–14.6 actions/s).

### D-151 — Session batches own one browser-target turn; local desktop authority survives async experiments (2026-12-24)

*Context.* Matched live throughput exposed three separate costs. Browser target
actions claimed, checkpointed and released the target's control turn around
every action: `semantic-target` measured 8.74 actions/s in D-150 and `key`
11.63 actions/s. The async benchmark runner created its goroutine with
`context.Background()`, losing the local-operator marker at `operator.Local(ctx)`,
so the local signed desktop helper was refused at Gate. Even when desktop
trials ran, `desktopLocalStrategy.AgentLease` returned a stored session whose
bearer material is stripped, so the flow tried to acquire a competing lease on
the same desktop; minting a replacement bearer instead invalidated the signed
helper grant. An idle Wayland desktop also waited up to the PipeWire stream's
500 ms keepalive before each observation frame.

*Decision.*
- Experiment runs retain the creating caller's request authority with
  `context.WithoutCancel(ctx)` inside `experimentRunContext`; a remote/signed
  caller keeps its narrower identity and never gains the local operator marker.
- `LocalDesktopAdmission.HeldLeaseToken` returns the exact bearer for one
  active owner-issued lease, and `desktopLocalStrategy.AgentLease` restores that
  token on the matching held lease. The flow and helper claim share one
  lease; the claim is still released at batch end.
- Add the optional `strategy.ControlBatch` seam. `browsertarget.Adapter`
  implements it by claiming one target control turn for the whole session
  batch, carrying its token in context for per-step input and semantic
  activation, and releasing it once at batch end (including cancellation,
  steering or failure). Strategies without the seam keep per-operation claims.
- PipeWire capture uses a 50 ms keepalive (the declared 20 fps preview ceiling)
  instead of 500 ms so an idle local desktop observation completes promptly;
  input still observes and consumes one fresh frame revision per effect.
- Generic flows on the local desktop reuse the helper claim's owner lease
  (`executeWithBinding` acquires through `desktopLocalStrategy.AgentLease` and
  releases the claim at flow end) instead of holding a normal flow lease and a
  competing helper lease, so screenshot capture and plain desktop flows work.

*Evidence.* Unit regressions cover local desktop batch claim release/reopen,
owner lease-token lookup, one control turn per batch, local desktop screenshot
observation through a flow lease and local-operator context preservation. Live
experiment `3274c522-7f02-4f7e-b84e-d3e095edb04f` passed 32/32 actions in all
four arms: browser key 322.67 actions/s (99 ms batch), browser semantic-target
28.52 actions/s (1,122 ms batch), Android key 12.67 actions/s (2,524 ms
batch), local desktop key 12.50 actions/s (2,559 ms batch). Post-restart live
agent-session screenshot observation on `host-desktop` returned available
1280x720 evidence in 1,734 ms.

*Alternatives.* Keep per-action browser claims: rejected because release
checkpoint and claim persisted profile storage dominated semantic latency.
Mint a fresh desktop bearer per batch: rejected because it changed the lease
verifier and invalidated the signed helper grant's `Active` check. Drop fresh
desktop observations for keys: rejected; the helper still requires a current
geometry revision, and the 50 ms keepalive preserves observation semantics.

*Gaps.* Live delegation `skill`/`agent` levels still require a delegated-run
backend, and remote-hosted session batches still dispatch per action. See
PROBLEMS.

### D-152 — Live skill and agent delegation execute real delegated turns (2026-12-24)

*Context.* Live `delegation-efficiency` supported only `direct` (one real
session `act` call per action) and `semantic` (one batched `act` call); `skill`
and `agent` failed closed at Gate because there was no delegated-run backend.
The benchmark also needs a side-effect-free workload that works on any surface
without requiring a paid/inference planner.

*Decision.*
- `wait` is now a declared agent flow step (`Agent: AgentFlow`) with an
  optional bounded `settle_ms` value validated by `ValidateAgentPlan`. A
  bounded live graph can plan wait steps, and the ordinary agent loop still
  owns its lease, readback and terminal assertion.
- Add `Service.RunAgentSessionSkill`: execute one named coordinate-free
  workflow as a session turn through the same flow owner/lease/steering path
  as an act batch, returning the updated session and recording a
  `skill_executed` event with skill, run id, action and pass/fail counts.
- Add `LiveSessionBackend.RunArchitectureDelegation`. In
  `ControlLiveSessionBackend`, `skill` calls `RunAgentSessionSkill` for the
  declared workload; `agent` starts a bounded live-graph agent run
  (`StartAgentSessionRun`) that plans one wait per iteration up to the
  declared count and terminates with an independent screen-state assertion,
  then waits for the terminal run summary. Evidence records
  `delegated_framework`, `delegated_run_id`, skill pass/fail counts or agent
  run state/goal_verified/action/planner/inference telemetry alongside the
  existing parent round trips and modeled tokens.
- Gate permits all four live delegation levels; the existing job-group
  benchmark workload is shared across levels.

*Evidence.* Unit tests cover `wait` agent plan validation, `RunAgentSessionSkill`
recording and a live wait-graph agent run (`TestAgentSessionSkillAndWaitGraphDelegatedRun`),
plus fake-backend skill/agent harness gate and result tests. Live experiment
`1e67cb8b-a521-4bcd-931c-1ad73af71d58` on managed browser target
`browser:c0a98d16-8b59-52bb-a83b-59acc20dcb83` passed all four arms with
`batch_actions=4`: direct 4 parent round trips / 4 actions (400 modeled
tokens), semantic 1/4 (100), skill 1/4 through `skill-flow` (100, skill
`delegation-workflow`, event/run present), and agent 1/4 through `agent-run`
(100, run completed/passed, `goal_verified=true`, 4 action attempts and
completions, 5 planner calls, 0 inference calls).

*Alternatives.* Alias `skill` to the semantic batch: rejected because it would
not exercise a distinct workflow boundary or record a skill event. Fabricate an
agent summary in the harness: rejected; the agent level runs the real bounded
agent loop over a live graph with independent terminal verification. Require
an LLM planner for the benchmark agent: rejected because the deterministic
graph exercises the same control loop without paid inference; gateway planners
remain available when a model is configured.

*Gaps.* `RunAgentSessionSkill` executes a caller-supplied action sequence under
a skill name; a richer reusable device-skill catalog can layer on it later.
Remote-hosted session batches still dispatch per action, live model-switching
still measures the session runtime variant rather than a remote LLM provider
swap, and upstream external benchmark adapters still require operator setup.

### D-153 — Declared coordinate-free device-skill catalog with session projection and API/CLI execution (2026-12-24)

*Context.* D-152 made live `skill` delegation run a named sequence of
caller-supplied actions, and sessions had no queryable reusable skill catalog.
The coordinate-gesture exclusion was also a hardcoded kind switch in the
session step builder, and skill applicability could not be projected with exact
gaps before actuation.

*Decision.*
- Add `api/internal/skills`, embedding `skills.catalog.json`
  (`device-control.skills.catalog/v1`) with nine declared coordinate-free
  skills: `settle`, `launch-app`, `focus-app`, `open-settings`,
  `select-control`, `type-into-control`, `send-key`, `assert-foreground` and
  `assert-control-text`. Parameters are typed (`string`/`integer`/`boolean`
  with required/default, enum and min/max), steps are native step templates
  with `${name}` placeholders that preserve whole-value types and bounded
  repeat expansion, and resolved turns fail closed above 64 actions. An
  operator overlay (`DEVICE_CONTROL_SKILL_CATALOG_FILE`) may add or replace
  skills by id; the merged catalog is validated as one document.
- Add `NativeOperation.Coordinate` as the single declaration for pointer
  gestures; both the session step builder and catalog validation read it,
  removing the duplicated kind switch.
- `Service.SkillCatalog`/`SetSkillCatalog`/`Skill` expose the catalog;
  `AgentSessionSkills` projects it against the session device's selected
  executable surface (shared `resolveExecutableSurface` with the deterministic
  plan/agent route) with exact gap reasons; `RunCatalogAgentSessionSkill`
  resolves typed arguments, refuses inapplicable skills before any actuation,
  and delegates execution to `RunAgentSessionSkill`, recording
  `skill_executed` with `source=catalog`, `catalog_version`, `arguments`, run
  id and pass/fail counts. The low-level method remains for backend callers.
- Expose `GET /api/v1/skills`, `GET /api/v1/skills/{id}`,
  `GET /api/v1/agent-sessions/{id}/skills`, and
  `POST /api/v1/agent-sessions/{id}/skill`; CLI adds `skill list|get`,
  `agent-session skills <id>`, and `agent-session skill <id> <skill>` with
  repeatable `--arg key=value` (JSON scalar parsing) or `--args` JSON.
- The live `delegation-efficiency` skill arm now executes the declared
  `settle` catalog skill (`settle_ms`, `count`) instead of an arbitrary
  caller-supplied wait sequence, and evidence records the skill id and
  resolved arguments.

*Evidence.* Package tests cover catalog validity, defaults/typing/repeat,
fail-closed invalid shapes, overlay merge and action bounds; control tests
cover projection, stale/inapplicable/owner refusal and catalog execution;
handler and CLI tests cover all four endpoints and three commands; primitive
evidence and endpoint catalogs were regenerated. Live API catalog returned all
nine skills; session `990b2f98-cdc1-4815-b34d-315aaf0b6f26` on managed browser
target `browser:c0a98d16-8b59-52bb-a83b-59acc20dcb83` projected applicability
with gaps (`launch-app` missing `app-lifecycle`), ran `settle` with
`settle_ms=1,count=4` (4/4 passed under one run id
`bb779108-e78b-4211-a943-9539c004c0c8`, `skill_executed` recorded), and CLI
`skill list/get` plus `agent-session skills/skill` succeeded. Live experiment
`be88b2b7-ec08-44c6-9195-240379ff1a71` passed semantic, skill and agent arms
4/4: skill ran catalog `settle` (`count=4`, `settle_ms=1`, `skill-flow`, run
`b84ac9b6-8b14-4ff3-8fad-b171fb49b7f3`); agent completed/passed with
`goal_verified=true`, 4/4 actions, 5 planner calls, 0 inference.

*Alternatives.* Implement built-in skills as Go functions: rejected because
the catalog must be declarative, overlayable and queryable before execution.
Keep D-152's arbitrary action sequence as the only skill surface: rejected
because callers cannot discover valid skills/arguments or applicability.
Add an implicit skill list to every observation: rejected to avoid context
bloat; callers query `skill list`, `agent-session skills` or the API only when
choosing a workflow.

*Gaps.* Remote-hosted session batches still dispatch per action; live
model-switching still measures the session runtime variant rather than a
remote LLM provider swap; upstream external benchmark adapters require
operator installation; Studio does not yet render the skill catalog.

### D-154 — Remote-hosted session batches batch under a token-authenticated step hook (2026-12-24)

*Context.* Locally hosted interactive-session batches execute one flow run with
step-boundary hooks, but remote-hosted devices still dispatched one flow per
action because the node had no way to consult the session owner before each
step. That preserved pause/steering safety at the cost of per-action Bridge
dispatch, lease and flow overhead.

*Decision.*
- Add a node-side step-hook contract: a `StepHookBinding` (`url`, `token`)
  travels only in the internal dispatched `flow run` arguments
  (`--step-hook-url`, `--step-hook-token`). The node's flow owner calls the
  hook before every step, sends `{step_id, kind}` with the single-batch bearer
  header `X-Device-Control-Batch-Hook`, and fails closed before any device
  effect when the hook is unreachable, non-200, malformed or returns an
  unsupported disposition. A `halt` decision becomes a `flowStepHalt` with the
  returned chapter disposition/message; a transport failure stops the next
  step rather than continuing unguarded.
- Add `SessionHookModule` mounting
  `POST /api/v1/agent-sessions/{id}/batch-hooks` outside `operator.Native`; the
  unguessable 256-bit batch token is the authority and is compared in constant
  time. `Service.AgentSessionBatchStep` admits or halts one boundary through the
  active session hook, so pause, takeover, cancellation and new steering are
  observed at the next step boundary exactly like local batches.
- `Service.SetRemoteStepHookBaseURL` (API env
  `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`) supplies the control-plane base
  URL reachable by trusted nodes. When set, `ActOnAgentSession` registers one
  hook for the batch, dispatches the entire step list as one `flow run` with
  the hook target, maps returned chapters to per-action outcomes/events, and
  expires the token when the batch returns. When unset or the value is unsafe,
  the existing bounded per-action remote dispatch remains as a fail-safe
  fallback (never a silent local run).
- The hook only controls admission; the node still confirms the Bridge lease
  before every step, and the control plane still owns lease, session, readback,
  evidence and run publication. The hook URL forbids credentials, query and
  fragment; tokens are URL-safe 8–256 characters (generated as 32 random bytes
  hex).

*Evidence.* New tests cover binding validation and fail-closed hook errors,
node flow continuation/halt before effects, remote batch success under one
dispatch, remote steering mid-batch halting at the next boundary with
`action_started`/`action_finished`/`action_batch_stopped(reason=steered)`, hook
token expiration after the batch, per-action fallback when no hook base URL is
configured, unsafe base URL refusal, the hook module's token/JSON failures, the
node flow handler forwarding `step_hook`, and CLI flow-run binding
round-trips. The remote-batch tests run under `-race`.

*Alternatives.* Query session state directly from the node: rejected because
sessions and steering live only in the control plane's database and authority.
Let the node batch without a hook: rejected because pause/steering/cancel
boundaries would silently disappear on remote targets. Use a public unauthenticated
callback: rejected because a single-batch random token bound to one session is
narrower and expires automatically. Require a tunnel/public URL for all remote
nodes: rejected as a hard dependency; explicit base URL configuration keeps the
existing safe fallback.

*Gaps.* The hook requires a control-plane base URL reachable from the remote
node; without it remote session batches keep the bounded per-action lane. Live
model-switching still measures the session runtime variant rather than a remote
LLM provider swap; upstream external benchmark adapters still require operator
installation; Studio does not yet render the skill catalog.

### D-155 — Studio renders the declared skill catalog and executes typed session skills (2026-12-24)

*Context.* D-153 made the coordinate-free skill catalog queryable and executable
through the API/CLI, and projected applicability/gaps against a session's device
surface. Studio `/sessions` still exposed only raw action-batch JSON, so the
operator could not discover which declared skills applied to a device or run one
with schema-generated arguments.

*Decision.*
- Studio fetches the session-scoped skill projection
  (`GET /api/v1/agent-sessions/{id}/skills`) keyed by the session id and current
  revision, and refetches after every session update.
- Each skill card renders its declared name/id/category/tags, description,
  applicability, exact gaps, and step templates. Applicability comes only from
  the API projection; Studio does not infer capabilities from a device kind.
- Skill arguments are generated from the declared parameter schema (string,
  integer, boolean, enum, required, defaults, min/max, descriptions). The UI
  validates required values and integer shape client-side, then sends parsed
  typed arguments with the session's current `expected_revision` to
  `POST /api/v1/agent-sessions/{id}/skill`. Inapplicable skills expose no run
  action; execution still goes through the session flow owner, lease, readback
  and event ledger.
- Outcomes from a catalog skill reuse the existing session outcome list and
  update the session cache/revision. All user-facing copy and placeholder
  examples live in the string registry with locale parity.

*Evidence.* `ui/src/pages/SessionsPage.test.tsx` covers catalog summary and
applicability/gaps, integer/enum/boolean schema-generated inputs, disabled
required fields, typed request bodies with the current revision, outcome
rendering, and absence of a run button for an inapplicable skill. The full UI
suite passes (64 files, 459 tests), locale parity passes, strings check passes,
changed files lint clean, `tsc --noEmit` and production build pass. The live
restarted scenario serves the updated `/sessions` bundle, and live
`GET /api/v1/agent-sessions/{id}/skills` returns nine projected skills for the
browser session.

*Alternatives.* Build a separate Skills page: rejected because applicability,
revision and outcomes are session-scoped; keeping it beside observation,
steering and actions makes the single session surface cohesive. Let Studio
resolve skill templates client-side: rejected because the control plane owns
catalog overlays, validation, applicability and revision guards. Keep raw JSON
only: rejected because schema-generated controls remove avoidable copy/paste
errors without hiding the underlying action batch surface.

*Gaps.* Remote step-hook batching still requires a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; live model-switching measures the
session runtime variant rather than a remote LLM provider swap; upstream
external benchmark adapters still require operator installation. Owner:
Device Control runtime/benchmark and deployment teams.

### D-156 — Studio sessions stream selected live observations without reconnecting (2026-12-24)

*Context.* D-139/D-140 gave interactive sessions a switchable live observation
stream and CLI `agent-session follow`, but Studio `/sessions` only exposed
one-shot `observe`. The operator could select modalities but could not watch
the live channel or see selection/gap events arrive as `observe`/`configure`
changed the selection.

*Decision.*
- Add `followAgentSession` in the Studio API client. It uses the same same-origin
  `requestRaw` path (so operator auth and generation guards stay identical) to
  open `GET /api/v1/agent-sessions/{id}/follow` with an abort signal, parses SSE
  `data:` frames incrementally, validates event shape, ignores malformed frames,
  and stops cleanly on close or abort.
- Studio `/sessions` renders a **Live observation stream** panel beside the
  existing observation controls with Follow/Stop live, a Live/Idle pill, honest
  start errors, and the latest 50 events. Events show modality, kind, transport,
  timestamp, data and guidance (`next_action`); selection and gap events render
  through the same event row.
- Starting follow uses the current modality selection, package argument and
  connection; changing the selection through `observe` switches the server-side
  source on the same connection and the new `selection` event appears in the
  panel. Switching sessions, cancelling a session or unmounting aborts the
  stream and clears stream state.

*Evidence.* `ui/src/pages/SessionsPage.test.tsx` streams selection → state
snapshot → selection change → logs snapshot through the mocked SSE response,
asserts one follow connection carries both selected modalities, and checks all
events render. The full UI suite passes (64 files, 460 tests), strings/parity,
changed-file lint, `tsc --noEmit` and production build pass; the live restarted
scenario serves the updated bundle. Live SSE follow on the restarted API with
host-desktop session `4d1768e8-792a-43e8-8df2-9c60aedc6eaa` emitted a
`selection ["state"]` event then a `state` snapshot on the same connection; the
verification session was cancelled afterward.

*Alternatives.* Use `EventSource`: rejected because it cannot carry the
operator-generation guard or abort a generation-scoped request and its
automatic reconnect can loop on pre-stream validation errors. Poll `observe`:
rejected because it duplicates observations, misses change/gap events and does
not exercise the switchable stream topology. Keep live follow CLI-only:
rejected because interactive human/operator steering and live observation are
the same session surface.

*Gaps.* Remote step-hook batching still requires a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; live model-switching measures the
session runtime variant rather than a remote LLM provider swap; upstream
external benchmark adapters still require operator installation. Owner:
Device Control runtime/benchmark and deployment teams.

### D-157 — Runtime switching is revision-guarded and operable from Studio (2026-12-24)

*Context.* D-149 exposed `SwitchAgentSessionRuntime` as a persisted runtime
change and described it as revision-guarded, but the input carried no expected
revision and the service never compared it with the stored snapshot. Studio
also could not switch runtime settings or inspect the session event timeline,
so live configuration changes were CLI/API-only.

*Decision.*
- Require `expected_revision` on `AgentSessionRuntimeInput` and enforce it
  inside the session lock before validating or mutating runtime state. A
  missing revision is rejected before any mutation; a stale revision returns
  the same `ErrAgentSessionStale` (HTTP 409 `agent_session_stale`) used by
  action batches, skills and delegated runs. CLI `agent-session runtime`
  resolves the current revision unless `--expected-revision` is supplied and
  sends it with the switch; the live architecture model-switching harness
  passes the snapshot revision it already read.
- Studio `/sessions` now shows the current runtime (`variant ·
  observation_preference · planning_mode`), edits all three fields with
  declared bounded selects, and sends the switch with the session's current
  revision. Success updates the session cache, refreshes the skill projection
  and shows the `runtime_switched` event; failures use the normal error
  surface (including stale-revision conflicts).
- Studio renders the session event timeline from the session snapshot (latest
  50 events, sequence/type/timestamp plus expandable detail JSON). Polling
  while a delegated run is active and every mutation update keep the timeline
  current without a second stream.

*Evidence.* Control tests cover missing/stale revisions leaving runtime state
unchanged, successful revision-guarded switch, retained state and event
recording; handler tests cover 400/409 error codes; CLI test verifies the
runtime command reads and sends the current revision; UI tests cover switching
variant/observation preference/planning mode with the current revision and
showing the runtime event. Full API suite, full CLI suite (after primitive
evidence refresh), full UI suite 64 files/461 tests, strings/parity, lint,
`tsc --noEmit` and production build pass. Live verification on restarted API:
session `7f2bbd39-1778-4755-bcc6-c9544bc1ce7e` rejected missing revision 400
and stale revision 409, accepted CLI switch to `alternate / image-first /
direct`, retained goal/context and recorded `runtime_switched`; the served
Studio bundle contains the updated runtime controls. Verification session was
cancelled afterward.

*Alternatives.* Keep revision optional: rejected because the operation would
silently overwrite a concurrently changed session, contradicting its contract.
Add a separate Studio-only revision check: rejected because the control plane
must own the revision guard for every caller. Stream session events over a
second SSE connection: deferred; the snapshot plus active-run polling already
carries the same durable events with less connection complexity.

*Gaps.* Remote step-hook batching still requires a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; live model-switching measures the
session runtime variant/planning configuration rather than a remote LLM
provider swap; upstream external benchmark adapters still require operator
installation. Owner: Device Control runtime/benchmark and deployment teams.

### D-158 — Declared optimization spaces and Studio search runner (2026-12-24)

*Context.* The optimizer, search-space validation, structural graph variants and
early-stop engine existed, but a Studio operator had to hand-compose controller
arms. Search spaces were only discoverable as CLI files/requests, so the
benchmark sandbox could launch a manual matrix but not a declared search.

*Decision.*
- Add `OptimizationSpace` declarations to the benchmark catalog
  (`optimization_spaces`): each pairs a name/description and benchmark targets
  with one normal `SearchSpace`. Catalog validation rejects duplicate ids,
  unknown/unavailable benchmarks and malformed spaces, and normalizes each
  space through the optimizer's existing validator; operator overlays can add
  or replace presets like suites and task sets. Six built-in presets cover
  observation polling, nested graph path plus structural topology variants,
  typing input modes, offline 2048/minesweeper depth and delegation levels.
- Expose `optimization_spaces` from `GET /api/v1/benchmarks`. CLI
  `benchmark optimize` accepts `--preset <id>` (resolved from the catalog and
  targeting the preset benchmarks unless `--benchmark` overrides) as an
  alternative to `--space <file>`; both feed the same `POST
  /api/v1/benchmarks/optimize` contract and early-stop engine.
- Studio `/benchmarks` adds an **Optimization search** section built from the
  declared catalog: choose a preset, see its base controller, dimension/variant
  counts, sampler, candidate cap and target benchmarks, optionally edit the
  selected space JSON under Advanced JSON, reuse the existing policy/workers/
  seed/context fields, and start the search. The created experiment flows
  through the existing SSE watch and comparison surfaces and records the
  optimization summary for traceability.

*Evidence.* Catalog tests validate every built-in preset, candidate generation,
graph config resolution and fail-closed invalid declarations; handler tests
assert the catalog surface; CLI tests resolve a preset from a served catalog and
verify benchmark override; UI tests select the declared preset, submit the exact
optimization request with policy and render the summary. Full API and CLI suites
pass, UI suite 64 files/462 tests passes, changed UI lint, string parity,
`tsc --noEmit` and production build pass. Live restarted API exposes six
declared spaces (including `reaction-graph-topology` with one nested path
dimension and two structural variants). CLI `benchmark optimize --preset
2048-simulated-depth --min-trials 1 --max-trials 1 --seed 11` created experiment
`cbb1869d-0335-4af1-8155-9228e07340ac`, which completed all three candidates
validly with `max_moves` 80/120/160 producing metrics 128/128/256 and winner
`simulated-policy-003`; the persisted optimization summary records the space id,
dimensions and grid sampler. The served Studio bundle contains the optimization
controls.

*Alternatives.* Hardcode preset definitions in Studio: rejected because the
catalog and optimizer would drift and overlays would not work. Add a separate
optimization execution endpoint: rejected because `POST /benchmarks/optimize`
already owns expansion, bounds and experiment creation. Generate nested
per-node graph form widgets: deferred; the selected space JSON remains editable
under Advanced JSON and is validated fail-closed by the API before trials.

*Gaps.* Remote step-hook batching still requires a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; live model-switching measures the
session runtime configuration rather than a remote LLM provider swap; upstream
external benchmark adapters still require operator installation. Owner: Device
Control runtime/benchmark and deployment teams.

### D-159 — Schema-generated nested agent-graph editor (2026-12-24)

*Context.* D-147 made flat controller options schema-generated, but graph
controllers still exposed the whole topology as one JSON textarea. Graph
components were discoverable only by description, not by config-field schema,
so Studio operators had to hand-author node ids, inputs, types and config for
every topology change.

*Decision.*
- Add `framegraph.FieldInfo` metadata (`name`, `description`, `type` in
  string/integer/number/boolean/enum/json, optional `values`, `default`,
  `multiline`) and expose `fields` on `graph_components` and
  `live_graph_components`. Shared frame components own one metadata definition;
  benchmark and live vocabularies reuse it and add their own node fields.
- Add `Option.Format` (`graph` or `live-graph`) to controller option metadata
  so the UI chooses an editor from declared data rather than an option-name
  branch. Graph-browser `graph` declares `graph`; agent-session `graph`
  declares `live-graph`.
- Extract the shared schema field control into
  `ui/src/components/AgentGraphEditor.tsx`/`ui/src/lib/schemaField.ts`.
  Studio renders graph options as an output-node select and ordered node cards
  with id, type, inputs and schema-generated config fields, add/remove node
  controls, component descriptions and preserved unknown node keys. The raw
  graph JSON editor remains under Advanced JSON as the escape hatch for
  guards, composite fields and exact patches. Runtime validation remains with
  the existing component handlers and gates.

*Evidence.* Framegraph, benchmark and control schema tests assert coherent
field metadata and option formats; the catalog handler exposes 20 benchmark
components (16 with fields) and 22 live components (17 with fields). UI test
composes a graph-browser topology through the nested editor, edits a node
config integer and submits the exact graph document. Full API and CLI suites,
UI 64 files/463 tests, changed-file lint, string parity, `tsc --noEmit` and
production build pass. Live restarted API serves the metadata and graph option
formats; the served Studio bundle contains the nested editor controls.
Verification stopped at metadata/bundle live checks because connected device
targets were unreachable in this window.

*Alternatives.* Hardcode per-component forms in Studio: rejected because new
graph components would require UI changes and drift from the runtime.
Recursive widgets for every nested array/map (regions, predicates, rules):
deferred; those fields are declared as `json` with descriptions and validated
by the API, while the node/topology structure and scalar config are generated.

*Gaps.* Graph component fields of type `json` (for example detector regions,
color predicates, router rules and live policy rules) still use JSON textareas
rather than recursive structured editors. Remote step-hook batching still
requires a configured reachable `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`;
live model-switching measures the session runtime configuration rather than a
remote LLM provider swap; upstream external benchmark adapters still require
operator installation. Owner: Device Control runtime/benchmark and deployment
teams.

### D-160 — Recursive structured graph fields for objects, arrays and maps (2026-12-24)

*Context.* D-159 made node topology and scalar graph config schema-generated,
but important composite fields (color predicates, detector regions, OCR/action
points, router rules, conditions and live key maps) were still declared as
`json` textareas. Operators could add nodes without editing raw topology, yet
common perception and routing configuration still required JSON.

*Decision.*
- Extend `framegraph.FieldInfo` with recursive `object`, `array` and `map`
  types backed by `fields` (object properties) and `item` (array element or map
  value schema). Add shared metadata helpers (`ColorPredicateField`,
  `NumberArrayField`, `StringArrayField`, `ConditionField`, `RouterRulesField`)
  and `ValidateFieldInfo` recursive metadata validation.
- Declare real composite schemas: detector predicates (all 12 thresholds),
  color regions with center/offsets/min_matches, numeric ROI/click/focus points,
  transformer field lists, router rule arrays, declarative conditions and live
  `bridge.plan.key_map` maps. Free-form plan/default payloads remain `json`.
- Studio renders recursive fields through `SchemaValueEditor`: object property
  grids, ordered array item cards with add/remove, and map key/value rows with
  add/rename/remove. Unknown keys are preserved, array items get typed defaults,
  and scalar controls reuse the existing schema-generated input family. The
  whole-graph Advanced JSON fallback remains.

*Evidence.* Go schema validation now recursively checks every built-in
benchmark/live graph component; UI tests edit nested color predicate values,
add a region, append center coordinates and edit min_matches through form
controls, and edit a live `bridge.plan.key_map` map through the live-graph
format. Full API and CLI suites pass; UI 64 files/465 tests, changed-file lint,
string parity, `tsc --noEmit` and production build pass. Live restarted API
serves `detector.color.regions` as array<object>, `predicate` with 12 nested
integers, `router.rule.rules` as array<object>, live `bridge.plan.key_map` as
map<string> and `policy.rules.rules` as array<object>; served Studio bundle
contains the recursive editor labels. Only the Moto G7 was reachable (degraded)
and no managed browser target was available for a live graph-browser trial.

*Alternatives.* Stop at scalar node config and leave predicates/regions as
JSON: rejected because those are the most frequently varied perception fields.
Build component-specific predicate/region editors: rejected because the same
recursive schema vocabulary covers routers, conditions, maps and future
components. Recursive schemas with arbitrary runtime inference: rejected;
metadata is declared and validated with the components.

*Gaps.* Free-form plan payloads and arbitrary operator JSON remain JSON
editors. Remote batch step-hook batching still requires a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; live model-switching measures the
session runtime configuration rather than a remote LLM provider swap; upstream
external benchmark adapters still require operator installation. Owner: Device
Control runtime/benchmark and deployment teams.

### D-161 — Gateway inference-profile switching in the runtime and model-switching harness (2026-12-24)

*Context.* D-149's runtime switch and D-159/D-160's graph editor left one
architectural gap: Device Control always requested the gateway confidentiality
profile `local-only` and had no caller-owned way to choose a locality/cost
stance during a live session or model-switching benchmark. Provider/model
selection correctly belongs to AI Gateway, so Device Control must not accept
concrete model/provider names; it can only forward a bounded caller profile.

*Decision.*
- Add `inference_profile` to the bounded runtime vocabulary with values
  `local-only` (default), `local-first`, `cheap-first` and `quality-first`.
  `routecapture.Runtime` validates it; `flows.AgentRuntimeOptions` carries it
  per run; `GatewayPlanner` maps it into the generated gateway `RunRequest`
  `Profile` and records the requested profile in `AgentInferenceEvidence`. AI
  Gateway still owns candidate resolution, provider/model choice, privacy,
  consent and spend enforcement.
- Persist it in `AgentSessionRuntime`, require/retain it through revision-guarded
  `SwitchAgentSessionRuntime`, and support it as a delegated run default and
  explicit run field with conflict rejection against route-selected runtimes.
  Emit it in `runtime_switched`/`run_started` evidence. Add the controller
  option metadata, route-runtime mapping, device-benchmark request/evidence
  propagation and CLI flags on `agent-session run`, `agent-session runtime`
  and `benchmark run`.
- Studio `/sessions` displays the current profile, edits it with bounded
  select values and sends it in the revision-guarded runtime switch; benchmark
  route runtime cards display a selected route's profile. The live
  `model-switching` harness now switches both runtime variant and gateway
  inference profile mid-task, requires a profile switch, and records
  `from_inference_profile`, `to_inference_profile` and `profile_switched`.

*Evidence.* Flows tests verify each profile maps to the matching gateway enum
and evidence; routecapture/route-runtime tests validate mapping and rejection;
control tests cover invalid profile rejection, persisted switch retention and
delegated-run defaults; benchmark tests cover live profile-switch evidence;
CLI/UI tests submit the new field. Full API and CLI suites, UI 64 files/465
tests, lint, string parity, `tsc --noEmit`, production build and refreshed
CLI primitive evidence pass. Live restarted API exposes the agent-session
`inference_profile` option; session `809a31ff-236a-4330-a089-b829b7fab747`
switched from `primary/local-only/semantic-first/automatic` to
`alternate/local-first/image-first/direct` with goal retained and a
`runtime_switched` event, then cancelled; session
`1867b5b6-1ae9-43af-a781-de2646583533` rejected `remote-only` with HTTP 400 and
the vocabulary error; the served Studio bundle contains the profile controls.

*Alternatives.* Accept arbitrary model/provider/endpoint strings in Device
Control: rejected because it bypasses gateway routing, privacy and spend
authority. Hardcode profile switching in the benchmark only: rejected because
live sessions and route-selected runs need the same bounded stance. Claim a
provider/model swap from the profile switch: rejected; the gateway may resolve
different profiles to the same local model, and selected provider/model remains
gateway evidence.

*Gaps.* A live planner inference call under a switched profile is not yet part
of the `model-switching` trial (forwarding is covered by planner tests); the
benchmark still measures the real session/profile transition and state
retention. Remote step-hook batching still requires a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; upstream external benchmark
adapters still require operator installation. Owner: Device Control
runtime/benchmark and AI Gateway teams.

### D-162 — Live gateway planner probe in sessions and the model-switching harness (2026-12-24)

*Context.* D-161 added the caller-owned `inference_profile` and exposed it in
runtime switching, but the live `model-switching` architecture harness only
switched session configuration and observed/acted; it never made a real
inference call under the switched profile, so gateway provider/model/privacy
evidence was verified only by unit tests.

*Decision.*
- Add `Service.ProbeAgentSessionPlanner` (`AgentSessionPlannerProbe`): one
  bounded gateway planner call using the session's persisted runtime
  `inference_profile` with a minimal non-actuating `AgentWorld` (one harmless
  declared `wait` step). It returns the validated plan and the planner
  `AgentInferenceEvidence` (profile, role, provider, model, privacy
  class/provenance, provider calls, usage and cost) without changing session
  revision or action history. AI Gateway still owns provider/model selection,
  privacy, consent and spend enforcement.
- Expose `POST /api/v1/agent-sessions/{id}/plan` and CLI
  `agent-session plan <id>` as an operator check of a live session's planner
  path.
- Extend `LiveSessionBackend` (`ProbeArchitecturePlanner`),
  `ControlLiveSessionBackend`, and the live `model-switching` harness: after
  the runtime variant + profile switch, run one real planner probe and require
  `planner_profile_matched`, `planner_gateway_call_verified`,
  `planner_provider_verified` (non-empty provider/model),
  `planner_privacy_verified` (confidential) and `planner_verified`.
- Make the live `model-switching` harness observe the declared fallback channel
  when the preference's channel is unavailable (for example, semantics on the
  desktop) while recording `observations`, `observation_fallbacks` and
  `observation_fallback_reason`; `disable_fallback` remains strict.

*Evidence.* Control, handler, benchmark and CLI tests cover the probe,
runtime-profile forwarding, non-actuation, channel fallback, strict failure and
profile-mismatch rejection; full API and CLI suites pass. Live restarted API:
session `4a83e05a-c9dc-480c-a6a9-8405d9379e4b` probed at `local-only` then
switched to `local-first` and probed again — both returned
`device-control.plan`, provider `ollama`, model `qwen3.5:4b`, provider calls 1,
privacy `PRIVACY_CLASS_CONFIDENTIAL`, cost 0, validated `goal_met` plan (1.29s
then 370ms); `agent-session plan` returned the same evidence. Live
`model-switching` experiment `e5db2be9-88e2-47b3-9f86-c5352e6fe07b` passed:
valid 1/1, 6 actions, metric 419.64ms, session
`96b41653-4f37-46a6-a8fe-6b68449bc828`, profiles local-only→local-first,
`planner_verified=true`, provider `ollama`/`qwen3.5:4b`, 425 input/7 output
tokens, cost 0, privacy confidential, 2 semantics→state observation fallbacks.

*Alternatives.* Running a full agent action under the switched profile inside
the harness: rejected because it would enlarge the trial surface and mix
planner validation with device actuation; the minimal non-actuating probe is
deterministic and bounded. Treating missing gateway evidence as a soft warning:
rejected because the benchmark is meant to prove the profile actually reaches
the gateway. Requiring both declared observation channels on every device:
rejected because it hides genuine capability gaps instead of using the declared
fallback; strict mode still fails closed.

*Gaps.* The probe goal asks for a non-actuating goal-complete verdict rather
than planning a task step, so it validates gateway profile/provider/privacy
plumbing, not planning quality. Concrete provider/model swaps still depend on
gateway candidates, credentials and consent. Remote batch step-hook batching
still requires a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; upstream external benchmark
adapters still require operator installation. Owner: Device Control
runtime/benchmark and AI Gateway teams.

### D-163 — Session planner probe plans against the live session world (2026-12-24)

*Context.* D-162 proved the switched gateway profile reaches AI Gateway, but
the probe used a static goal-complete world, so it validated gateway plumbing
rather than live session planning. The session probe should answer "what
would the planner do next?" from the session's actual goal, state, semantics,
declared steps and steering, without actuating or changing revision.

*Decision.*
- `ProbeAgentSessionPlanner` now builds a read-only live world: refresh or
  resolve the session device, read the declared executable step kinds from the
  device strategy, read state on the selected transport (falling back to device
  state), observe semantics when the declared capability is available, include
  pending steering and preserve TV D-pad context. Without a frame it excludes
  coordinate `tap`; `semantic-target` requires semantics or a frame; `observe`
  is excluded so the probe returns one next plan.
- Add `ProbeAgentSessionPlannerInput` with an optional `goal` override. The
  default wraps the session goal to make the non-actuating check explicit; an
  explicit goal is used as-is. The probe returns goal, offered step kinds,
  state/semantics observation facts, steering count, context error, validated
  plan and gateway evidence without changing session revision or history.
- Expose the optional `{"goal"}` body on `POST /api/v1/agent-sessions/{id}/plan`
  and CLI `agent-session plan <id> [--goal <text>]`.
- The live `model-switching` harness calls the probe with a deterministic
  planning-check goal and requires `planner_context_verified` (live state or
  semantics observed) in addition to the gateway profile/provider/privacy
  evidence, recording goal, step kinds, state/semantics facts, steering count
  and context error.

*Evidence.* Control/handler/benchmark/CLI tests cover live-context world
construction, non-actuation, goal override, context fields and model-switching
evidence requirements; full API and CLI suites pass. Live session
`f5e95d69-d60e-4741-b088-489bf5405bef` (desktop, goal "Open the Settings
application and enable dark mode") probed with `--goal "Wait for the screen to
settle"`: state observed, step kinds `[wait, key]`, validated plan `wait`,
profile local-only then local-first, provider ollama, model qwen3.5:4b, 1
provider call, `PRIVACY_CLASS_CONFIDENTIAL`, cost 0. Live model-switching
experiment `d04b0171-d82e-480c-a855-404e6705190c` passed 1/1 trial on desktop
(6 actions, 461.43ms, `planner_context_verified=true`, state observed,
semantics unavailable, steering count 1, step kinds `[wait,key]`, plan `wait`,
local-only→local-first, 2 semantics→state fallbacks). Live Moto G7 experiment
`88fda81e-01af-49aa-b364-611a40f68bb2` passed 1/1 trial (6 actions, 7535.74ms,
0 fallbacks, observations semantics 2/state 4, `planner_context_verified=true`,
state and semantics observed with 1 element, plan `goal_met`, local-only→
local-first, session `978b3944-14a2-49a5-9bd3-fcc39815004f`). Free-form
task-goal probes with qwen3.5:4b returned malformed plans (`key` with an action,
`tap` without a point) and correctly failed validation, exposing honest model
schema-adherence quality rather than masking it.

*Alternatives.* Keeping the static goal-complete world: rejected because it
could not surface live planning quality. Executing the planned action: rejected
because the probe must remain read-only and revision-safe. Requiring the
harness to accept arbitrary malformed model output: rejected; the harness uses
the deterministic non-actuating check goal and still requires a validated plan.

*Gaps.* Default free-form session-goal planning quality depends on the gateway
model's schema adherence (qwen3.5:4b failed some arbitrary task goals; callers
can pass a bounded `--goal` for a deterministic check). Concrete provider/model
swaps remain gateway-owned; remote step-hook batching still requires a
configured reachable `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; upstream
external benchmark adapters require operator installation. Owner: Device
Control runtime/benchmark and AI Gateway teams.

### D-164 — Canonical planner world-prompt ordering (2026-12-24)

*Context.* D-163 exposed that qwen3.5:4b sometimes returned malformed plans
for real session goals (for example `step_kind=key` with an `action` field).
Isolation showed the failure was deterministic for a serialized world but
disappeared when the same world JSON used alphabetically sorted object keys;
the local model is sensitive to prompt field order. Planner prompts should be
canonical and stable across serialization changes rather than tied to Go
struct field order.

*Decision.* Add `encodeAgentWorldPrompt` in `flows`: marshal the `AgentWorld`,
decode with `json.Decoder.UseNumber()` to preserve numeric precision, and
re-marshal so object keys are alphabetically sorted at every level before the
world becomes planner prompt text. `GatewayPlanner` uses this canonical
encoding; validation, frame digesting, size limits, privacy provenance and
gateway request shape are unchanged. Add a test asserting canonical key order
and round-trip world decoding.

*Evidence.* Flow tests verify canonical prompt order and round-trip decoding;
full API and CLI suites pass. Live default session-goal probes on desktop
session `39051ff3-f9a5-4be2-898d-339e6a7ac67e` now return validated plans for
the default goal ("Open the Settings application and enable dark mode" →
`wait`), `--goal "Go back to the previous screen"` → `wait`, and `--goal
"Report whether the current screen already shows the Settings application"` →
`goal_met`; each used local-only, provider ollama, model qwen3.5:4b,
`PRIVACY_CLASS_CONFIDENTIAL`, 1 provider call and cost 0. Live Moto G7 session
`861ca0b4-f403-4243-a153-2964ede3f6e1` probed the default goal at local-only
and then local-first: state and semantics observed (1 element, 15 declared
step kinds), validated `goal_met` plan, provider ollama/qwen3.5:4b, 1199 input/7
output tokens, cost 0. Live model-switching experiment
`5de3faae-1edc-4b5e-a1ad-678f8a9c0aef` passed 1/1 trial on desktop (6 actions,
471.97ms, `planner_verified=true`, `planner_context_verified=true`, local-only
→ local-first, 445 input/7 output tokens, cost 0).

*Alternatives.* Reordering `AgentWorld` struct fields: rejected because field
order remains fragile across future fields and still relies on Go serialization
details. Retrying malformed planner output: tested against the live model and
found unreliable; canonical prompt encoding fixes the deterministic order
sensitivity directly. Changing AI Gateway provider/model selection: out of
Device Control authority; provider/model selection remains gateway-owned.

*Gaps.* Small local models may still produce malformed plans for some prompts;
the probe surfaces validation failures honestly and the model-switching
harness uses a deterministic planning-check goal. Concrete provider/model swaps
remain gateway-owned; remote step-hook batching still requires a configured
reachable `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; upstream external
benchmark adapters require operator installation. Owner: Device Control
runtime/benchmark and AI Gateway teams.

### D-165 — Isolated ephemeral managed browser target per benchmark worker (2026-12-24)

*Context.* The benchmark runner opens one managed browser session per worker
slot so concurrent trials never share navigation or input. The production
`ManagedBrowserFactory` reused one fixed request ID (`benchmarks-playground`),
so a second worker received the same target and failed `Claim` with
`browser target already has a driver`; live two-worker graph-browser evidence
showed one arm failing before its trial while the other ran. The target
profiles also accumulated after experiments.

*Decision.* Add `browsertargets.Service.Remove(ctx, owner, id)` as an internal
lifecycle hook that refuses claimed targets, closes the live browser, deletes
the persisted profile and drops retained history. `ManagedBrowserFactory.Open`
derives a unique bounded request ID per call, retires the target on claim or
viewport failure, and `managedBrowserSession.Close` releases then removes the
target. The factory now depends on a narrow `managedBrowserTargets` interface,
keeping production wired to `*browsertargets.Service` while allowing a
concurrency-aware fake in tests. Target naming/options and the workspace target
HTTP contract are unchanged.

*Evidence.* New tests cover parallel `ManagedBrowserFactory.Open` calls getting
distinct targets, release+removal on close, target retirement when claim fails,
and `Remove` refusing claimed targets while retiring idle targets and history.
Full API suite passes. Live verification on the restarted API: managed browser
target opened through the Web Console workspace proxy; single-worker
graph-browser 2048 heuristic experiment
`dcd01246-e97b-40fc-95a0-87c9f0c0a857` passed 1/1 (80 actions, 128 tile,
730 ms, 109.6 actions/s, all five graph nodes 80 executions/0 errors); two-arm
two-worker experiment `7fa168a0-c5ba-4464-9f34-7b1dfe82f4ab` ran both arms
concurrently (30 actions each, 32 tile, ~331–335 ms, ~90 actions/s) with no
claim collision and no ephemeral targets left in the workspace target list.

*Alternatives.* Serializing browser trials: rejected because it disables
parallel arm screening and early-stopping throughput. Keeping a persistent
benchmark profile and pooling workers by target: rejected because it adds
worker-affinity state and leaves stale workspace browsers. Deleting targets via
the HTTP workspace contract: rejected because target lifecycle stays internal
to the benchmark service and the owner-facing workspace surface must not lose
browser profiles unexpectedly.

*Gaps.* Remote step-hook batching still requires a reachable configured
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` plus a trusted node with
`device-control:read`; upstream external benchmark adapters require operator
installation; concrete provider/model swaps remain AI Gateway-owned. Small
local models may still return malformed plans for some prompts (probes surface
validation honestly). Owner: Device Control runtime/benchmark and AI Gateway
teams.

### D-166 — Managed-browser perception graph qualification and truthful typing timing (2026-12-24)

*Context.* With D-165's isolated ephemeral browser targets, the live
managed-browser graph-browser path could be qualified. Reaction-time, typing and
optimization trials exposed a benchmark measurement defect: the typing fixture
started its timer on the first input event and clamped elapsed time to 1 ms, so
a single whole-text insertion reported 10,762–12,468 WPM and made text versus
per-key input modes incomparable.

*Decision.* Start the typing fixture timer when the fixture boots, before the
input listener, and never reset it on first input so end-to-end observation,
dispatch and input time are included in WPM. Keep the existing elapsed_ms
details and accuracy calculation. Share one `graphBrowserFixtureSummary` string
for graph-browser unsupported-fixture errors so Gate/Execute messages stay
aligned with the supported fixture set. Add a fixture regression test asserting
the timer is initialized at fixture start and not reset on first input.

*Evidence.* Full API suite passes. Live on the restarted API over a managed
browser target: reaction-time frame graph `e98d06b7-7421-41cb-a9a1-8343de83b043`
passed 1/1 (30 ms, 395 zero-error ticks, 4 nodes, 0 inference); typing-test OCR
graph `41af81e8-6e19-4c67-9240-cd92c5fcc9bd` passed 1/1 (2260.95 WPM, 224 ms,
1 tick, 4 nodes, 0 errors); two-worker typing modes experiment
`6388adee-1c8f-4ac5-a020-efaa40809eb1` ran text mode 5454.55 WPM (2 actions,
111 ms) and keys mode 3715.17 WPM (51 actions, 150 ms) concurrently; declared
`reaction-graph-topology` optimization ran 4/4 candidate variants over 2
workers (medians 26.4–70.4 ms, all target_met) with no leftover ephemeral
targets. The earlier 10k+ WPM figures in D-107/PERFORMANCE are superseded as
timer-clamp artifacts.

*Alternatives.* Measuring from first focus only: rejected because reading and
observation latency is part of computer-use throughput. Keeping the timer
clamp: rejected because single-action paste makes WPM unbounded. Disabling
whole-text insertion: rejected because agents legitimately use typed insertion
and both modes should remain measurable.

*Gaps.* Remote step-hook batching still needs a configured reachable
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` plus a trusted node with
`device-control:read`; upstream external benchmark adapters require operator
installation; concrete provider/model swaps remain AI Gateway-owned. Small
local models may still return malformed planner plans for some prompts. Owner:
Device Control runtime/benchmark and AI Gateway teams.

### D-167 — Bounded corrective planner retry and failed-probe evidence (2026-12-24)

*Context.* Live planner probes on qwen3.5:4b were returning malformed contract
responses for some goals (for example a `key` step with no value, or a `wait`
with an object schema placeholder). `GatewayPlanner` failed immediately after
one gateway call, so a session probe or agent turn could not recover from a
small-model JSON/field mistake, and `agent-session plan` returned only a plain
400 error without the attempt/validation evidence.

*Decision.* Keep gateway/transport failures fail-closed without retry, but retry
one successful gateway response that fails typed plan decoding or
`ValidateAgentPlan`. The retry appends a bounded correction turn with the exact
validation error, declared step kinds and rejected JSON (bounded to
`maxAgentPlanCorrectionBytes`); the original instruction/schema stay unchanged.
Evidence adds `planner_attempts` and `validation_errors` and aggregates
`provider_calls_made`, input/output tokens, cost/credits, gateway/latency
milliseconds, and provider/model metadata across attempts. Typed decoding
canonicalizes empty optional `wait` placeholders (empty object/array/string or
a structural schema placeholder object) to an omitted settle value; non-wait
fields and non-empty wait strings remain strict. Failed HTTP planner probes
return the partial probe/evidence alongside the existing `agent_session_failed`
error, and the live `model-switching` harness copies `planner_attempts` and
`planner_validation_errors` into trial evidence.

*Evidence.* Full API and CLI suites pass. New flow tests cover retry success
with prompt correction and aggregated usage, two-attempt failure evidence,
no-retry on gateway errors, and wait-placeholder normalization; handler tests
cover failed probe evidence; benchmark tests cover model-switching evidence
propagation. Live on the restarted API with session
`2b135ea8-0975-4838-bcac-25b665040575` (`host-desktop`, ollama/qwen3.5:4b):
the goal `Type hello into the focused field` failed first validation
(`agent key requires a value and no action`), retried, and returned a validated
`wait` plan in 988 ms with 2 provider calls, the validation error recorded,
1,001 input / 36 output tokens, cost 0; goal/revision/action history were
unchanged. The other four probe goals returned valid plans in one attempt.
CLI `agent-session plan` showed the same `planner_attempts=2` evidence. Live
model-switching experiment `6f0ad76e-8d71-47b1-922c-2be968e1999e` passed 1/1
on `host-desktop` (6 actions, 638 ms, metric 431.135 ms, planner verified
against live context, profile local-first, ollama/qwen3.5:4b).

*Alternatives.* Retrying gateway errors indefinitely: rejected because
transport/provider failures are not contract mistakes and would multiply cost
without changing the outcome. Accepting malformed plans by guessing missing
values: rejected because key/text/action values cannot be invented safely.
Weakening the wait contract for arbitrary strings/numbers: rejected; only
omitted-equivalent placeholders are canonicalized.

*Gaps.* Small local models still make weak semantic choices or conservative
waits for some goals (for example `Press the Enter key` returned `goal_met`);
the retry fixes contract violations, not reasoning quality. Concrete
provider/model swaps remain AI Gateway-owned; remote step-hook batching needs
configured `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a trusted node with
`device-control:read`; upstream external benchmark adapters require operator
installation. Owner: Device Control runtime and AI Gateway teams.

### D-168 — Declarative live planner decision-quality benchmark and guided prompt improvement (2026-12-24)

*Context.* D-162/D-163/D-167 qualified gateway planner plumbing, live session
world context and bounded contract retry, but those checks prove a plan is
valid rather than semantically correct. Live D-167 probes already showed small
local models choosing an unrelated `wait` or `goal_met` for explicit goals, and
there was no objective metric for planner reasoning quality.

*Decision.* Add the live-session-only `planner-quality` architecture harness and
the `planner-decision-quality` benchmark in a `planner-quality` suite. Cases are
catalog data (`architecture.cases`: `id`, `goal`, either `expect_goal_met` or
`expect_step_kind`, optional `accept_actions`/`accept_values`). The harness
probes every case through a new `LiveSessionBackend.ProbeArchitecturePlannerGoal`
against the real session world and scores validated plans (`plan_quality_rate`),
recording per-case plan, error/mismatch, observed state/semantics, attempts,
validation errors, calls, tokens, cost and latency. Contract failures after the
bounded planner retry remain zero-quality semantic failures when the gateway was
reachable; gateway/transport errors fail the trial closed. Validation rejects
empty/duplicate/ambiguous cases and rejects cases on other harnesses; Gate
requires `transport=live-session` plus `device`. Using the new metric, clarify
the planner instruction that wait/key requests are actions that must be performed
before `goal_met=true`, and that `step_kind` must come only from the declared
`step_kinds` list.

*Evidence.* Full API and CLI suites pass; catalog, validation, fake-backend
scoring and contract-vs-semantic failure tests cover the new harness. Live on
the restarted API over `host-desktop` with local ollama/qwen3.5:4b, baseline
experiment `01548e79-3045-4cb8-af3c-f70e0c009908` ran 1 trial in 1,697 ms with
4 cases: `plan_quality_rate=0.25` (1/4; only already-complete passed), 0
contract failures, 3 semantic mismatches, 4 calls, 1,746 input / 28 output
tokens, cost 0. After the instruction clarification, experiment
`8c5ba5f2-9903-4bf5-93bc-8a3751f68cfa` measured `plan_quality_rate=0.5` (2/4;
settle-wait and already-complete passed), 1 contract failure (explicit-enter
retry still returned `key` with an action), 1 semantic mismatch (timed-wait
chose `wait` without `250`), 5 calls, 2,527 input / 67 output tokens, cost 0,
2,703 ms. Follow-up live probes retained one-attempt validated `wait` plans for
"Open the Settings application and enable dark mode" and "Go back to the
previous screen" (about 440 ms each), validated `wait` for "Wait for the screen
to settle" and recovered "Type hello into the focused field" on attempt 2;
"Press the Enter key" now fails honestly on the malformed key retry instead of
claiming `goal_met=true`. Live model-switching experiment
`fcaad60d-1e0a-45a2-90b3-f2df8fafa71e` also passed 1/1 under the clarified
instruction (6 actions, 851 ms, metric 628.561 ms, planner/context verified,
1 attempt, local-first ollama/qwen3.5:4b). Catalog reports 40 benchmarks / 32 available / 9
architecture benchmarks and exposes the `planner-quality` suite, harness and 4
cases.

*Alternatives.* Treating valid-but-wrong plans as passing: rejected because it
hides reasoning failure behind contract success. Hard-coding expected answers
in the harness: rejected; declared cases keep the evaluation data-driven.
Calling the planner in-process without a session: rejected because the benchmark
must test the live session world (state/semantics/step kinds) and persisted
profile plumbing. Tuning without a measurement: rejected because the benchmark
captured the baseline and verified the instruction change doubled semantic
quality without regressing normal session goals.

*Gaps.* Planner semantic quality remains 0.5 on qwen3.5:4b: key-value contract
adherence after retry and instruction-following of numeric wait durations remain
open; further prompt/model routing optimization can use this benchmark. Concrete
provider/model swaps remain AI Gateway-owned; remote step-hook batching needs
configured `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a trusted node with
`device-control:read`; upstream external benchmark adapters require operator
installation. Owner: Device Control runtime and AI Gateway teams.

### D-169 — Declarative planner contract derived from step kinds and expanded decision-quality benchmark (2026-12-24)

*Context.* D-168 measured planner semantic quality at 0.5 on local
`ollama/qwen3.5:4b`. The remaining failures came from a static unconstrained
JSON schema and prose-only guidance: models could invent undeclared step kinds,
put a key name in `action` instead of `value`, or omit a requested wait
duration. A direct gateway probe showed that deriving the schema enum and field
descriptions from the declared step kinds, plus route-derived contract
examples, removed those failures without weakening validation.

*Decision.* Generate the planner's structured-output schema from
`world.StepKinds`: `agentPlanSchema` emits a deduplicated `step_kind` enum and
field descriptions for `goal_met`, `step_kind`, `action`, and `value`, staying
inside gateway-supported schema keywords. `agentPlanInstruction` derives
contract-valid examples from the declared operations' routes (wait, key, text,
scroll-to, tap, semantic-target, observe), bounded to at most six examples and
never adding benchmark-specific branches. The planner instruction now states
the key/text/timed-wait value shapes explicitly. Validation remains unchanged
and strict. Expand `planner-decision-quality` from four to nine declared cases:
Enter, Tab and Escape key contracts, 250 ms and 1.5 s (1500 ms) waits, untimed
wait, and two already-complete cases.

*Evidence.* Flow tests cover schema enum generation, dynamic instruction
examples, narrow declared-step schemas and validation of every generated
example. Full API and CLI suites pass. Live on the restarted API over
`host-desktop` with local `ollama/qwen3.5:4b`, experiment
`14b38aa5-452c-4cae-a0ee-30ecc3a70cff` scored `plan_quality_rate=1.0` across
3/3 trials on the original 4 cases (12/12, 4 calls and 2,678/53 tokens per
trial, 0 contract/semantic/gateway failures). With the expanded 9 cases,
experiment `7eb21cf8-d287-4e2b-847c-35b9dd8d9999` scored 1.0 across 3/3 trials
(27/27, 9 calls and 6,028/123 tokens per trial, 0 failures, 4,409–4,609 ms
wall, stopped on `target_met`). Direct session probes for Tab, Escape,
1.5-second wait (`1500`), untimed wait, completion and normal goals all
validated in one attempt. Live model-switching experiment
`55eee0ec-6a51-4b36-b9c9-3ec740875df4` passed 1/1 (6 actions, 716 ms, metric
527.575 ms, `planner_verified=true`, `planner_context_verified=true`, 1
attempt, local-first).

*Alternatives.* Keeping a static unconstrained schema and relying only on
prompt wording: rejected because the model could still propose undeclared step
kinds and field-shape errors. Adding conditional JSON Schema branches or
post-processing model output into a different plan: rejected; the gateway
schema subset is intentionally small and silently rewriting model intent would
hide errors. Adding benchmark-specific prompt examples: rejected; examples are
derived from the declared step-kind routes and validated by tests.

*Gaps.* The live planner-quality benchmark currently exercises a
`host-desktop` world whose offered steps are `wait` and `key`; richer live case
sets for semantics/semantic-target, text, property/media and browser/Android
worlds remain. Concrete provider/model swaps remain AI Gateway-owned; remote
step-hook batching needs configured `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`
and a trusted node with `device-control:read`; upstream external benchmark
adapters require operator installation. Owner: Device Control runtime and AI
Gateway teams.

### D-170 — Isolated-target VLM and continuous-control qualification plus declared Flappy control space (2026-12-24)

*Context.* D-165/D-166 isolated one ephemeral managed browser target per
benchmark worker and qualified pixel perception, OCR and optimization paths,
but VLM visual grounding and continuous-control graphs had only earlier
managed-browser evidence, and Flappy reliability was noisy. D-168/D-169 also
recorded continuous-control and VLM qualification as the next evidence gap.

*Decision.* Qualify the existing declared VLM and continuous-control graph
topologies through the D-165 isolated-target path, and make Flappy control
tuning an explicit catalog searchable space, `flappy-control-topology`, over
`deadband`, bird-tracker `horizon_ms` and `cooldown_ms` nested graph paths
(8 grid candidates, max 8). The preset uses the same declared optimization
machinery and isolated-worker experiment engine; no benchmark-specific runner
branch or hard-coded tuning was added.

*Evidence.* API catalog tests validate preset shape, target benchmark,
dimensions and all 8 generated candidates through graph resolution; full API
and CLI suites pass. Live on the restarted API over isolated ephemeral managed
browser targets:
- Pong continuous-control graph, experiment `206c278b-e3eb-46cb-8da9-76658efd9947`:
  passed 1/1, 100% returns, 391 actions, 19,248 ms, 7 nodes with 0 errors.
- Dino continuous-control graph, experiment `a01f850c-c6c6-4732-a90c-b371366ce0cb`:
  passed 1/1, score 776, 28 actions, 5,896 ms, 7 nodes with 0 errors.
- Flappy baseline, experiment `94a1b79f-56d0-42fa-ac31-93712433a0b0`: passed
  4/5 (median 6 obstacles, 10,115–10,537 ms, 16–22 actions, 0 node errors; one
  early collision at 3,896 ms), confirming residual stochastic variance.
- `flappy-control-topology` optimization, experiment
  `054add5f-0ca0-4cc6-9996-d66e072fa614`: all 8 candidates ran over 2 workers
  with early stopping. Candidate `deadband=45, horizon_ms=40, cooldown_ms=50`
  passed 2/2, stopped on `target_met`, median 6 obstacles; most alternatives
  stopped `too_many_failures`.
- Winner confirmation, experiment `246eefee-0ed2-4763-ba00-485678d136fd`: 4/5
  passed (median 6 obstacles, 10,114–10,554 ms, 24–31 actions; one collision at
  4 obstacles), showing parameter search alone does not eliminate the remaining
  variance.
- Local CUDA VLM started under the shared capacity ledger (`clm-935bb61e...`,
  6,744 MiB free preflight, pid 207870) and stopped cleanly after trials.
  Reaction-time VLM graph, experiment `d062795d-a7a1-4811-b7d9-29e6e254d4ff`:
  3/3 passed, median reaction 225.2 ms (211.6/225.2/231.6 ms), 2 actions,
  24–29 inference calls, 13,584–16,414 input / 144–174 output tokens, 0 node
  errors. Aim-trainer VLM point graph, experiment
  `79c3fb72-534e-4123-b227-b7d7d6892f30`: 3/3 passed, median 2.81 targets/s
  (3.76/2.81/2.73), 11 actions/calls, 6,501/242 tokens per trial, 0 node errors.

*Alternatives.* Treating the earlier single-trial Flappy pass as stable:
rejected; repeated trials exposed real variance. Hard-coding a tuned Flappy
graph without measurement: rejected; the catalog preset lets the optimizer
produce and compare candidates with early stopping. Claiming parameter tuning
solved reliability: rejected; the promoted candidate still passed 4/5, so the
control-law/fixture-timing gap remains explicit.

*Gaps.* Flappy continuous-control reliability remains about 80% (early
collision on some randomized gap sequences); a gravity-aware/bounded-flap
control law or fixture timing review is needed to close it. Planner-quality
cases for richer worlds (semantics/semantic-target, text, property/media,
browser/Android) remain undeclared. Concrete provider/model swaps remain AI
Gateway-owned; remote step-hook batching needs configured
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a trusted node with
`device-control:read`; upstream external benchmark adapters require operator
installation. Owner: Device Control runtime and benchmark teams.

### D-171 — Compact structured planner controls, deterministic semantics summary and ordered schema (2026-12-24)

*Context.* D-170 left planner-quality coverage for richer device worlds open.
Probing a real managed browser target (9 semantic controls; steps `wait`,
`semantic-target`, `key`, `text`) exposed that local `qwen3.5:4b` returned
`goal_met=true` for explicit goals such as activate, type, navigate, press and
wait. Direct gateway probes isolated three prompt issues: raw semantic
`elements` trees caused false completion, alphabetically sorted JSON-schema
properties made the model put `action` inside `value`, and wall-clock
`observed_at` in the semantics summary also correlated with false completion.

*Decision.* Keep full semantics in runtime state for resolution/evidence, but
project it for the planner prompt: `encodeAgentWorldPrompt` now derives a
bounded, structured `available_controls` list (class, text, resource_id, ref,
clickable, editable, focusable, focused, scrollable, selected, checked) for
enabled actionable controls; replaces `semantics.elements` with a deterministic
summary (`available`, `element_count`, `actionable_count`, `truncated`,
`source`; no wall-clock timestamp); and `agentPlanSchema` emits properties in
decision order (`goal_met`, `step_kind`, `action`, `value`) with the declared
step enum. Validation remains strict and unchanged.

*Evidence.* Flow tests cover structured control projection, disabled/static
filtering, bounded cap (64), no raw elements in prompt, no `observed_at`, and
ordered schema properties; full API and CLI suites pass. Live managed browser
target `672fccb8-9260-5590-a9ab-fec4ad7493e5` (fixture page with 9 semantic
controls) and session `10669fbe-27f0-4ead-9a05-1e48691c989c`, local-only
`ollama/qwen3.5:4b`, all validated in one attempt: "Activate the Save changes
button" → semantic-target Save changes (589 ms); "Type hello into the Search
notes field" → text hello (511 ms); "Navigate to the Account page" →
semantic-target Account (548 ms); "Press the Tab key now" → key Tab (627 ms);
"Click the Enable dark mode control" → semantic-target Enable dark mode
(536 ms); "Wait for the screen to settle" → wait (466 ms); "The Save changes
button is visible; report completion without acting" → goal_met (452 ms).
Host-desktop `planner-decision-quality` experiment
`ca51f096-c159-40e0-a56a-55325ba3dfe1` still scored 1.0 across 3/3 trials
(27/27, 0 failures); model-switching experiment
`c7f2c9d1-1825-4e6d-a374-448f9666417e` passed 1/1 (6 actions, 809 ms, metric
551.721 ms, planner/context verified).

*Alternatives.* Keeping raw semantic elements and adding more prose: rejected;
the model continued to equate visible controls with completed goals. Sending a
compact string list only: rejected because editable/focused fields were lost
and text goals became semantic-target guesses. Chronological or sorted schema
properties: rejected because small-model field mapping drifted.

*Gaps.* The browser rich-world planner checks are live probes against a local
fixture page, not yet a declared reusable benchmark fixture; enriching the
catalog/benchmark path remains. An attempted interactive `agent-session run` on
the browser session failed after 30,101 ms with 0 actions, `planner_calls=1`,
`inference_calls=2`; this exercised the separate semantic-option decision path
(not the fixed `GatewayPlanner` prompt) and needs its own qualification. Flappy
reliability (~80%), remote step-hook batching and external adapters remain as
recorded in D-170. Owner: Device Control runtime and benchmark teams.

### D-172 — Interactive semantic fallback, planner completion invariants and declared rich browser planner benchmark (2026-12-24)

*Context.* D-171 left the interactive `agent-session run` failure on a rich
managed browser world: run `f9baf0d0-32a7-45cc-8d06-227d01a7bc39` failed after
30,101 ms with 0 actions, `planner_calls=1`, `inference_calls=2`. The agent
record (`cbb58292-73d6-4f7d-81f6-a3413adf690e`) showed the semantic-option
decision lease was refused (`decide.local.accurate`: `winnow:e4b` requires GPU
but `ollaya` was running CPU) with `provider_calls_made=0`, after which the loop
captured a frame and switched the planner to `device-control.visual-plan`; that
call hung for the full 30 s planner timeout. The session summary also reported
`error=""` because the failure existed only in a failed chapter. A follow-up
live run showed repeated `Save changes` actions because the planner could not
see non-actionable status text, and browser accessibility refs changed on every
observation so snapshot-change detection always looked changed.

*Decision.*
1. Only a model-evaluated semantic abstention (`ProviderCallsMade > 0`) may
   trigger a post-decision image fallback. Residency, gateway, policy or
   deadline refusals fall through to the semantic planner without capturing a
   frame or switching to the visual-plan role (`semanticDecisionAllowsImageFallback`).
2. The live agent and non-actuating planner probe share
   `agentOfferedPlannerSteps`: omit `observe` when model planning owns the turn,
   omit coordinate `tap` when no frame is captured, and omit `semantic-target`
   when complete semantics or a frame is unavailable.
3. Planner prompts include a bounded deterministic `visible_text` projection of
   non-actionable readable semantics (max 32 lines, 160 runes each, deduped,
   redacted text excluded) so the planner can recognize action results such as
   `Status: saved`. The instruction states visible text/control presence is not
   proof an action goal is complete and prefers `semantic-target` over `tap`.
   `validateAgentWorldPlan` rejects `goal_met=true` for imperative action goals
   before any action has been performed, retrying once with the exact contract
   correction; explicit report/no-action goals remain one-call completions.
4. `SemanticSnapshotFingerprint` identifies screen content for agent history
   while ignoring transport-ephemeral refs, layout bounds and volatile focus,
   restoring repeated-action blocking on ref-based browser transports.
5. Session run summaries and `run_finished` events surface the failed chapter
   message (`agentRunFailureMessage`) instead of an empty error.
6. The rich browser planner world is now a declared reusable benchmark fixture:
   embedded `fixtures/rich-browser.html` is served at
   `/benchmarks/playground/fixture/rich-browser`; `ArchitectureSpec.Fixture`
   declares fixture-backed architecture benchmarks; `ArchitectureRunner` opens
   one isolated managed browser target, navigates the fixture page, resolves its
   `browser:<uuid>` device selector for the live session, and retires the target
   after the trial. The catalog declares `rich-browser-planner-quality` (9
   goal cases) and suite `rich-browser-planner-quality`.

*Evidence.* Flow/control/benchmark tests cover refusal/abstention fallback,
visible-text projection/bounds/redaction, action-goal completion retry,
fingerprint stability, fixture serving, fixture runner open/navigate/retire,
and remove duplicate probe/live step filtering. Full API and CLI suites pass.
Live gate: before the fix run `f9baf0d0-32a7-45cc-8d06-227d01a7bc39` failed at
30,101 ms with 0 actions; after the fix session
`e00dbb46-9cc7-40c4-91a6-5f6aea5be638` run
`8a8d4b68-7fdc-4f0a-840b-8f3acb095970` completed 1/1 semantic-target action in
1,776 ms across 2 planner calls, observed `Status: saved`, and planner-reported
`goal_met` on iteration 2 (session state `unverified` because no independent
terminal assertion was supplied). Declared benchmark experiment
`0c1bd26c-3fc0-452e-9877-eacce8bd513a` (`rich-browser-planner-quality`,
`transport=live-session`, 3 trials) scored 9/9 on all 3 trials
(`plan_quality_rate=1.0`, `target_met`; 5,628–6,625 ms per trial, 1 validation
retry in trial 1, 0 cost micros) with distinct isolated targets retired afterward.
Host-desktop `planner-decision-quality` experiment
`45421f04-76a0-4b20-872a-7bee49c7f554` remained 1.0 (3/3 trials, 27/27, 0
validation errors); model-switching experiment
`d648d600-76b3-48ff-be37-b797381f54e3` passed 1/1 (6 actions, 714 ms, metric
501.805 ms, planner/context verified).

*Alternatives.* Keeping image fallback for every non-selection: rejected;
infrastructure refusals must not escalate to a slower visual role. Relying on
prompt wording alone for completion: rejected; small local models falsely
completed imperative goals when status text was visible, so a deterministic
world-level invariant is retained as defense in depth. Dropping visible text to
avoid false completion: rejected; without status content the agent repeated
actions and could not recognize results. Hardcoding a benchmark-only fixture
server: rejected; fixture pages are embedded and served by the existing public
playground module, and architecture benchmarks declare their fixture by name.

*Gaps.* Browser action runs without a terminal assertion remain honestly
`unverified`; a fixture or app control that exposes selected/checked terminal
state is needed for `completed`/`goal_verified` runs on browser targets. Flappy
reliability (~80%), remote step-hook batching (`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`
plus a trusted `device-control:read` node) and upstream external adapters remain
as recorded in D-170/D-171. The `decide.local.accurate` residency role still
requires GPU; CPU-only local deployments intentionally fall through to the
semantic planner. Owner: Device Control runtime and benchmark teams.

### D-173 — Verified browser selection outcome, stale-frame tracker fix and Flappy control reliability (2026-12-24)

*Context.* D-172 closed the rich-browser planner fixture but left two gaps:
browser agent runs without a terminal assertion stayed `unverified`, and
Flappy continuous control remained ~80% reliable. Live diagnostics on the
Flappy graph showed the control loop polling at ~11 ms while managed-browser
frames refreshed only every ~60 ms. Treating repeated identical frames as fresh
zero-motion samples collapsed tracker velocity and made prediction unreliable;
tight deadbands/cooldowns then re-fired on stale observations or missed a flap
before the corridor edge. The offline deterministic simulator initially used a
different PRNG implementation and did not expose this timing issue.

*Decision.*
1. Add a native selectable listbox (`role=option`, `aria-selected`) to the
   declared rich browser fixture and a 10th planner case (`select-workspace`,
   goal "Select the Team workspace.", accepted action "Team workspace").
   Managed-browser accessibility already maps `aria-selected` to
   `SemanticElement.Selected`; the existing `expect_selected` operator
   assertion now qualifies independently verified browser completion
   (`goal_verified=true`, state `completed`). No new branch or assertion type
   was required.
2. `tracker.linear` now treats repeated identical observations within
   `stale_ms` as the same frame: it keeps its last-change timestamp and
   velocity instead of decaying velocity against a zero-motion sample. After
   `stale_ms` without change, velocity resets to zero. This keeps velocity
   estimates from slow compositor frames and lets bounded look-ahead prediction
   work against real capture latency. `samples` counts fresh observations.
3. Add two declarative continuous-control primitives: `detector.gap.skip`
   selects a later visible gap (e.g. lookahead), and `policy.control` accepts an
   optional third `tracker.linear` preview input with bounded `preview_bias`
   that shifts the target toward the next target. Both are config-driven and
   fail-closed; the default Flappy preset remains a two-tracker search.
4. Retune the declared `flappy-control-topology` preset base topology for the
   measured ~60 ms observation cadence: `gap after_x=156`, bird tracker
   `smoothing=1.0`/`horizon_ms=40`, `policy.control` `deadband=30`,
   `actuator=predicted`, `cooldown_ms=80`. Search dimensions remain deadband
   `[30,40]`, bird-tracker horizon `[40,80]` and cooldown `[60,80]` (8 grid
   candidates).

*Evidence.* Full API and CLI suites pass. Live browser agent session
`ecca5fa0-e495-4565-911c-12a26c37c620` run
`3c48e277-d209-4a33-bc0d-b5a344a97034` against managed target
`d4d3157c-e1fc-5053-b886-4267f0e1c2c1` (fixture page): state `completed`,
`goal_verified=true`, 1/1 semantic-target action in 745 ms, 1 planner call,
chapter `operator-specified selected control "Team workspace" independently
observed`, fresh semantics `Team workspace selected=true`. Re-qualified
`rich-browser-planner-quality` experiment
`c743d5ed-08ad-4af2-867b-9e904cea7df9`: 3/3 trials at 10/10 cases,
`plan_quality_rate=1.0`, `target_met`, isolated targets retired.
Live `benchmark optimize --preset flappy-control-topology` experiment
`5d6a5acd-6fd7-488c-b2e9-d360f41756c4` ran 8 arms over 2 workers, 3 trials per
arm: 7 arms passed 3/3 (`target_met`), one arm passed 2/3, total 23/24
(95.8%). Fresh confirmation experiment
`88091974-e3a9-4c92-9b87-93d55878dbd3` (preset base arm, 6 new trials) passed
6/6 (`target_met`, median 6 obstacles, 9.9–10.3 s, 17–26 actions, zero cost),
for 29/30 (96.7%) across both runs versus the prior 4/5 (~80%) baseline.

*Alternatives.* Raising only `deadband`/cooldown: rejected as a patch; it
still acts on stale or decaying velocity. Treating duplicate observations as
fresh zero-motion samples: rejected; it destroys predicted actuator position
under the real compositor cadence. Hardcoding Flappy gravity or bird position
in Go: rejected; the controller stays declarative and fixture-agnostic.
Changing browser frame capture infrastructure in this slice: deferred; the
tracker fix makes stale-frame control correct and measurable while preserving
the existing capture path. Using the preview tracker in the default preset:
not selected by measured evidence; retained as an optional declarative
primitive for architectures that want lookahead.

*Gaps.* Rare extreme gap transitions can still collide under ~60 ms capture
latency (1/24 optimization trial and 0/6 confirmation); residual risk is
reported honestly rather than hidden. Remote step-hook batching still needs
an operator-granted `device-control:read` node and
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`; external suites still require
operator adapters/setup; concrete remote provider/model swaps remain AI
Gateway-owned. Owner: Device Control runtime and benchmark teams.

### D-174 — Multi-step browser agent progress, editable focus and visible-text completion verification (2026-12-24)

*Context.* D-173 made single-control browser runs independently verifiable, but
a live multi-step workflow ("Select the Team workspace, type hello into Search
notes, and activate Save changes.") failed in three revealing ways. First,
`AgentHistory` recorded a `text` step without the typed value, so the planner
could not recognize that the text step was already performed and repeated it.
Second, selecting the workspace option moved browser focus; `text` only sends
keys to the focused element, while `semantic-target` rejected editable controls
even though the declared `type-into-control` skill composes `semantic-target`
→ `wait` → `text`. Third, the planner had no deterministic guard against
repeating text or typing without a focused field, and no terminal assertion
existed for a workflow status/outcome line.

*Decision.*
1. Record `key`, `text` and timed `wait` operands in `AgentHistory.Target` and
   tell the planner that history lists completed actions, that multi-part goals
   take one unmet action per turn, and that editing a visible field requires
   focusing it with `semantic-target` before `text`.
2. Allow `semantic-target` on enabled editable controls when they are clickable
   or focusable, in both agent target validation and the browser semantic-ref
   path. This removes the contradiction with the `type-into-control` skill;
   policy label checks still apply. The planner rejects `text` when complete
   semantics show no focused editable control, with one bounded corrective
   retry.
3. Reject an exact repeated `text` action (and a repeated `semantic-target`
   whose snapshot did not change) in world-plan validation so the planner gets
   a typed correction instead of looping on an unobserved no-op.
4. Add a fourth mutually exclusive operator terminal assertion,
   `VisibleText` (`agent-session run --expect-text` / JSON `expect_text`),
   which requires exactly one non-redacted semantic element matching the
   normalized expected text in a complete snapshot. The rich browser fixture
   now exposes an `Outcome:` status updated on save from the actual selected
   workspace and note DOM state. The planner-quality case formerly expecting a
   bare `text` decision now checks the correct first action: focusing the
   Search notes field with `semantic-target`.

*Evidence.* Full API and CLI suites pass. Live managed-browser session
`5c3d9e39-c33a-4852-8e37-2564364ad263`, run
`34ba0219-309c-4e40-99fc-19607dcb6dca`, target
`ac5de07a-b5c0-55fc-9a11-e5e9b5995a74`: state `completed`,
`goal_verified=true`, 4 actions/4 planner calls in 5,045 ms; both typed
corrections fired once (focus required; repeated text rejected) and the final
chapter observed `Outcome: Team workspace saved with note hello`. Fresh
semantics matched `Team workspace selected=true`, focused Save changes, and the
exact outcome text. `rich-browser-planner-quality` experiment
`1b198964-13c5-41fb-b6a5-df80c006e2d4` scored 10/10 on 3/3 trials
(`plan_quality_rate=1.0`, `target_met`, 5.4–5.7 s per trial, zero failures).
Earlier live baselines in the same turn showed history-only progress still
typed repeatedly (failed budget), and editability without focus/precondition
validation still looped with text sent to an unfocused page.

*Alternatives.* Hardcoding workflow-specific planner branches for the fixture:
rejected; the fixes are generic history, focus, preconditions and semantic text
assertion. Allowing `text` to guess a field when nothing is focused: rejected;
silent misdirected typing is unsafe and hides focus defects. Making `text`
itself focus a target in the same action: deferred; explicit focus then type
matches the declared skill contract and keeps each step independently verified.
Changing the planner-quality fixture case to accept either focus or text:
rejected; after the focus precondition, focusing the field is the one correct
safe next plan.

*Gaps.* The Connect protobuf `agent start` parity gap and direct browser-target
resolution gap were closed by D-175. Remote step-hook batching, external
adapters and concrete remote provider/model swaps retain their earlier
blockers. Owner: Device Control runtime and benchmark teams.

### D-175 — Shared-proto visible-text assertion and direct agent-start target resolution (2026-12-26)

*Context.* D-174 added the visible-text terminal assertion to the JSON agent
start path and `agent-session run`, but the shared Connect proto and
`device-control agent start` CLI lacked `expect_text`. Live qualification also
showed that direct `agent start browser:<uuid>` failed on a fresh managed target
because the direct start handler did not resolve the operator-owned browser
target into the device inventory; creating a session first happened to
register it, masking the gap.

*Decision.*
1. Add `string expect_text = 14` to `StartAgentRequest`, regenerate all proto
   outputs through `packages/proto`, map it through `agentConnect` into
   `AgentOutcomeAssertions.VisibleText`, expose `--expect-text` on
   `device-control agent start`, and refresh the CLI manifest and primitive
   evidence.
2. Add `operator.LocalOwner(ctx)` returning the local operator partition only
   when the request context already carries verified local-operator proof. The
   direct HTTP handler uses `operator.Authorize(r)` and the Connect handler uses
   this verified local-owner check.
3. Resolve the operator-owned device through `ResolveSessionDevice` before
   starting a direct agent run. This registers or refreshes managed browser
   targets and the local desktop through the same owner-scoped path sessions
   use; unverified callers keep their previous no-owner behavior.

*Evidence.* `make -C packages/proto verify-committed-gen` passes. Live on the
restarted API (`build_identity` `sha256:c9b1dab76ffa29388`), a fresh managed
browser target `a779f060-32ed-5014-bb80-b57b5aeaba7b` (no session
pre-registration) ran `device-control agent start --expect-text "Outcome: Team
workspace saved with note hello"`: agent `f02ad9f3-a436-43e9-a20c-e71f52d7f20e`
reached `completed`, `goal_verified=true`, 4/4 actions, 4 planner calls,
9,974 ms, with both bounded planner corrections and exact final semantics. Full
CLI suite and all changed API packages pass. The full API run has one unrelated
pre-existing failure in `api/browser/services/workflow` because the shared
credential provider is unavailable on this host (`credential provider is not
implemented on this host`) before workflow logic executes.

*Alternatives.* Requiring a throwaway session to register a browser target
before `agent start`: rejected; direct agent start should resolve its own
operator-scoped target. Trusting a caller-supplied owner header: rejected;
`LocalOwner` requires existing verified local context. Adding only a CLI flag
without the shared proto field: rejected; the typed wire contract is the
source of truth.

*Gaps.* Remote step-hook batching still needs an operator-granted
`device-control:read` node plus `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`;
external suites require operator adapters/setup; concrete remote provider/model
swaps remain AI Gateway-owned. Owner: Device Control runtime and benchmark
teams.

### D-176 — Agent trust by default; protection is an opt-in exception (2026-12-30)

*Context.* D-007 says humans and agents use the same owner, but the operator
gate still treated every verified agent run as non-operator. `operator.Local`
admitted only the OS owner, the personal browser and the UI fail-open
principal, and `operator.delegated` marked any agent provenance as delegated, so
`authorize` answered every agent with 403. An agent was refused the device list,
sessions and browser observability; `browser open` reached a valid managed
session only through a separate Agent Manager grant. The operator directed that
agents are trusted operators of the local tools by default and that anything
refusing them must be removed or simplified at the identity layer.

*Decision.*
1. A provenance-verified agent run (`provenance.IsVerifiedAgent()`) is a trusted
   local operator: `operator.Local` returns true for it, so `authorize`, the
   `Native`/`Private`/`Open` gates and the browser `isPrivateOwner` check admit
   it as the machine's operator by default.
2. Protection is an opt-in exception on a specific resource, not a default gate.
   `operator.Protect` names request targets that stay refused to a verified
   agent; the registry is empty unless an owner names one, and
   `DEVICE_CONTROL_AGENT_PROTECTED_RESOURCES` configures it. The local human
   operator is never affected. This is the single exception; do not add another.
3. An asserted identity header without a verified agent run stays delegated, and
   a cross-site request never becomes the operator. Broader consumer-facing auth
   stays disabled.

*Evidence.* Operator unit and Native-ingress tests
(`TestVerifiedAgentIsLocalOperatorByDefault`,
`TestProtectingAResourceStillRefusesAgent`,
`TestUnverifiedAgentHeaderIsStillRefused`,
`TestNativeAdmitsVerifiedAgentByDefaultAndKeepsAnOptedInResource`) and every
dependent device-control package pass. Live, as a verified agent over the
lifecycle: `device list` and `browser observability status` return data (were
`owner_required`/`permission_denied` 403); the agent opened real Chrome
(`browser open`), navigated `https://example.com` → the local UI and read state
(`observe` URL/title changed; `browser elements` returned a 278-node tree).
Handoff `WS-29-agent-default-chrome.md`.

*Alternatives.* Adding a per-run grant every agent must present: rejected; that
is the patch being removed, not a topology. Bypassing the broker's target grant,
lease, URL scope or browser profile checks: rejected; agent trust changes the
identity layer, not the effect checks. Auto-consenting an agent onto the
operator's personal signed-in tab: rejected here; that exposes the person's own
session and stays the person's explicit share.

*Gaps.* Attaching to the operator's own signed-in tab still needs the person's
tab share; `--backend installed`/`remote` remain bound by the Agent Manager run
profile. Owner: Device Control runtime team.

### D-079 — Host Bluetooth pairing through BlueZ D-Bus (2026-12-30)

*Context.* Controller pairing previously meant leaving Studio for `bluetoothctl`.
The host's patched MediaTek adapter is powered and BlueZ healthy, but no paired
controller existed. A shell-out wrapper would duplicate BlueZ's error handling,
and background scanning or silent pairing violates the app's session rules.

*Decision.* Add `api/internal/bluetooth` with a narrow `Backend` interface and a
BlueZ D-Bus implementation (`godbus`, no shell). Discovery is bounded by a
60-second handler window with explicit stop and timer auto-stop. Pair registers
a one-request `org.bluez.Agent1` object accepting confirmation only for the
requested device object path (PIN/passkey requests are refused), then trusts and
connects that exact device. Forget removes one device. `GET /api/v1/bluetooth`,
`GET /api/v1/bluetooth/devices`, `POST /api/v1/bluetooth/discovery`,
`POST /api/v1/bluetooth/pair`, `DELETE /api/v1/bluetooth/devices/{address}` and
`device-control bluetooth status|devices|discover|pair|forget` expose it. The
memory backend makes the whole flow testable without hardware.

*Evidence.* Package and handler tests cover address normalization, controller
classification, bounded discovery auto-stop, filtering (controllers + paired,
`all=1` for everything), explicit pair, forget and powered-off refusals; API and
CLI builds pass. Live pairing a physical controller is still pending the
operator's controller (P0).

*Alternatives.* Shelling out to `bluetoothctl`: rejected; parsing prose and
losing the agent lifecycle is a patch. Auto-pairing on discovery: rejected;
pairing stays one explicit operator action. Using device names to decide what is
a controller: rejected; BlueZ Icon/Class of Device is the declared fact.

*Gaps.* No passkey/PIN entry path, no adapter power toggle, and no hardware pair
proof yet. Owner: Device Control runtime team; P0 needs the operator's pad.

### D-080 — Device capability packs and the generic pack strategy (2026-12-30)

*Context.* Adding a device type meant a new Go strategy package and conformance
registration. The product wants any device type — ESP32, Raspberry Pi, photo
frame, pixel speaker, drone — and a setup agent that builds reusable, reviewed
capabilities. Assuming capabilities from a device class hides abilities the app
actually exposes.

*Decision.* Add `api/internal/packs` as the single local pack authority:
`device-control.pack/v1` schema, strict validation (paths, tools, action
templates, safety, fixtures), declarative verification with opt-in fixture replay
and `EVIDENCE.md`, activation state with an exact enabled-capability subset, and
bounded JSON-stdin/stdout tool invocation that enforces the most restrictive of
capability/action/tool safety. Expose `/api/v1/packs*` and `device-control pack
list|show|verify|activate|deactivate|invoke`. Add generic `strategy/pack`
registered over transport `pack`, scope `pack` and class `custom`, projecting
property/sensor/media/screenshot capabilities onto the ordinary contract and
declaring only enabled capabilities. Ship a hand-built example pack with fixture
replay in tests, plus the `device-capability-setup` skill and Agent Manager
profile/workflow. Activation and physical grants remain explicit operator
actions; tools never exceed their declared path or safety envelope.

*Evidence.* `internal/packs`, `strategy/pack`, `handlers/packs` tests cover
validation failures, fixture replay/evidence, activation/safety envelope, schema
rejection, conformance for every modality, disabled-capability projection and
the example pack; endpoint/CLI manifests and primitive evidence regenerated and
tests pass. The generated routing reference includes the new transport kind.

*Alternatives.* A bespoke Go adapter per device type: rejected; it defeats the
long-tail goal. Letting a pack declare arbitrary shell commands: rejected; argv
arrays with positional containment and JSON stdin are bounded and testable.
Replaying fixtures during every verify: rejected; static verification must never
touch hardware. Letting an activation omit safety: rejected; `ask` stays explicit
and `never` is final.

*Gaps.* The `POST /api/v1/device-types/setup` endpoint and notification ask rail
that submit the setup workflow are not wired yet; the first real pack needs a
hand-built device. UI flows wait on the operator's UX decisions. Owner: Device
Control runtime and setup-agent teams.

## Superseded Decisions

| Date | Superseded choice | Current decision |
| --- | --- | --- |
| 2026-12-17 | A separate scenario owns web actions. | D-003 assigns them to Device Control. Existing workflow documents retain their meaning. |
| 2026-12-17 | A person needs a private launch link to open the local workspace. | D-026 uses the existing local entry boundary. |
| 2026-12-17 | A saved login alone can supply a helper generation for maintenance. | D-030 checks the current runtime before draining. |
| 2026-12-22 | Routed guest records remain process-local. | D-078 persists control-plane metadata with an authority-held reach token; node-side guest processes still end with their node API process. |

## Cross-References

See [Architecture](../concepts/ARCHITECTURE.md), [Capabilities](../reference/capabilities.md) and [Security](SECURITY.md).
