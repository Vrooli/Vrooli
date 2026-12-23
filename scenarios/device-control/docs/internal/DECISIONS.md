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


## Superseded Decisions

| Date | Superseded choice | Current decision |
| --- | --- | --- |
| 2026-12-17 | A separate scenario owns web actions. | D-003 assigns them to Device Control. Existing workflow documents retain their meaning. |
| 2026-12-17 | A person needs a private launch link to open the local workspace. | D-026 uses the existing local entry boundary. |
| 2026-12-17 | A saved login alone can supply a helper generation for maintenance. | D-030 checks the current runtime before draining. |
| 2026-12-22 | Routed guest records remain process-local. | D-078 persists control-plane metadata with an authority-held reach token; node-side guest processes still end with their node API process. |

## Cross-References

See [Architecture](../concepts/ARCHITECTURE.md), [Capabilities](../reference/capabilities.md) and [Security](SECURITY.md).
