# Configuration — Device Control

Open Studio on the local machine without signing in. Vrooli sets the required ports, service addresses and private data roots. Use this page to check a deployment or diagnose an override. Keep the operator UI private. Use a protected tunnel for another device and a dedicated worker for commercial checks.

## Environment variables

### Required at runtime (set by the lifecycle)

See the [canonical port allocation reference](../../../../docs/reference/port-allocation.md) for API and UI ranges and the full listener policy.

If the scenario adds WebSocket channels on the existing API or UI server, do
not add another `ports` entry. Declare an additional port only when the
scenario starts a separate listener process.



### Optional overrides

| Variable | Default | Purpose |
|---|---|---|
| _(none)_ | — | The SQLite file location is **not** configurable through the environment. It is resolved from the scenario's own identity by `api-core/storage`, so no inherited variable can point one scenario at another's database. To relocate storage for a test run, set `VROOLI_STORAGE_ROOT`, which redirects the whole class tree and stays scenario-agnostic. |
| `UI_BASE_URL` | (resolved by `@vrooli/api-base`) | External UI URL when the scenario is iframe-embedded. |
| `VROOLI_DEVICE_CONTROL_EXTENSION_DIR` | bundled/repository extension directory | Optional explicit local source directory for the Device Control Chrome extension. Device Control and Web Console inspect its manifest key, version, channel, protocol versions and capabilities for the connection UI and release verification. |
| `VROOLI_DEVICE_CONTROL_EXTENSION_STORE_URL` | unset | Optional HTTPS Chrome Web Store listing URL. When set and valid, the connection UI offers the Store install/update action and exposes `install_mode: "store"`; the unpacked folder remains available only as an advanced fallback. An invalid URL is ignored. |
| `DEVICE_CONTROL_WORKSPACE_PREPARE_OWNERS` | unset | Optional JSON restriction mapping exact physical Android target IDs to the lowercase SHA-256 hex of a verified Web Console writer's canonical subject. An unset policy lets the verified Web Console writer and the Studio operator of that workspace wake and unlock their own devices. A malformed policy denies all workspace Prepare requests. |
| `DEVICE_CONTROL_TOOL_DIR` | unset | One or more directories the host-tool resolver searches for `adb`, `ffmpeg` and `ffprobe` before `PATH`, separated by the platform path-list separator (`:` on macOS/Linux, `;` on Windows). A packaged desktop build sets this to the `host-tools` directory it ships so a television or phone works without an SDK install. Unset, the resolver still checks the `host-tools` and `resources/host-tools` directories beside the executable, then the governed-host locations (`ANDROID_HOME`/`ANDROID_SDK_ROOT` `platform-tools`, and `~/.vrooli/resources/android-sdk/platform-tools`), then `PATH`. A resolution is cached once found; a miss is not, so installing the SDK mid-session is picked up on the next attempt. `GET /api/v1/strategies` reports each tool's source and availability; `GET /api/v1/components` resolves its platform artifact, consumers, health probe and guided install/repair/verify action, and — for a bundled install whose stager wrote a release manifest — the `staged` provenance (target platform, whether it was a reviewed release staging, the resolved executable's recorded digest and its license). |
| `DEVICE_CONTROL_ADB_SERVER_MODE` | `private` | `private` makes Device Control own an ADB daemon on loopback with its own per-process port and key/state directory, so it never collides with Android Studio or a stale operator daemon. `shared` uses the ambient ADB server. Setting `ADB_SERVER_SOCKET`, `ANDROID_ADB_SERVER_ADDRESS` or `ANDROID_ADB_SERVER_PORT` also keeps shared/operator mode so the explicit configuration is honored. The private daemon is stopped during API cleanup; shared daemons and isolated guests are left untouched. |
| `DEVICE_CONTROL_ADB_SERVER_PORT` | free loopback port | Optional explicit port for the app-owned private ADB daemon. When empty a free loopback port is selected once per adapter process. |
| `DEVICE_CONTROL_ADB_HOME` | `~/.vrooli/device-control/adb` | Private ADB state and key directory exported as `ANDROID_USER_HOME` for app-owned ADB commands. It is created with owner-only permissions; an operator who previously authorized devices in `~/.android` may need to accept the TV/phone prompt once in shared mode or with the prior home. |
| `DEVICE_CONTROL_KEEP_CONNECTED` | `true` | Keeps saved phones, TVs and Cast devices connected. Every 30 seconds Device Control reads the local ADB listing and retries the saved route of each absent device, verified against its stored identity, backing off to 10 minutes for one that stays away. It never browses for new devices, pairs, wakes a screen or sends input, and skips a device waiting for USB authorization. Set `false` on a host that must contact devices only when asked. Any other value prevents API startup. |
| `DEVICE_CONTROL_RELOCK_ON_LEAVE` | `true` | A physical Android device that was found locked and unlocked from the workspace has its screen turned off again when its Live page is left, or after 45 seconds with no watched picture and no control turn. A device found unlocked is never locked. `false` leaves every device to its own screen timeout. The record is kept in memory and does not survive an API restart. |
| `DEVICE_CONTROL_MAX_VOLUME_PERCENT` | `15` | Safety ceiling for semantic volume operations, as a percentage of normalized volume (`0`–`100`). Absolute requests above it are refused; upward property setpoints clamp to it; upward remote-key operations refuse when state is unavailable and are bounded by the selected transport's key step. Device Control's manifest sets `15` for the household TV. Invalid values prevent API startup. Omit this variable only to raise the limit deliberately for a trusted target. |
| `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` | unset | Externally reachable control-plane base URL (scheme + host, optional path) a trusted remote node can call back for interactive-session batch step boundaries. When set, remote session batches dispatch as one flow run with a single-batch token-authenticated step hook; when unset or unsafe, they retain bounded per-action remote dispatch. |

| `DEVICE_CONTROL_ANDROID_UIAUTOMATOR_COMPRESSED` | `false` | Experimental measurement switch for compressed semantic hierarchy capture. Android may omit non-important nodes, so keep it off by default and only enable it on an isolated candidate with matched semantic-assertion coverage. Set it in the scenario manifest's lifecycle environment; caller-shell variables do not propagate to scenario processes. |
| `DEVICE_CONTROL_SEMANTIC_OPTION_POLICY_FILE` | `<OS user config dir>/vrooli/device-control/semantic-option-policy.json` | Optional path override for the strict version 1 JSON policy for Device Control semantic decisions. When unset, Device Control reads that per-user config file if it exists, otherwise it uses compiled defaults. The policy sets warm, cold-start and fallback deadlines, warm-model TTL, default confidence threshold, and exact resolved-model overrides. Invalid policy prevents API startup. Restart Device Control to load changes. Each decision records `policy_revision` as the SHA-256 of the loaded file. |
| `DEVICE_CONTROL_AGENT_OBSERVATION_POLICY_FILE` | `<OS user config dir>/vrooli/device-control/agent-observation-policy.json` | Optional path override for the strict version 1 agent observation-selection policy. JSON accepts `{"version":1,"mode":"available"}` with modes `available`, `accessibility-first`, `accessibility-only`, `image-only`, or `text-only`. The policy constrains capture as well as model input: excluded images or semantic snapshots are not collected, and an incompatible strict request preference is refused. Strict accessibility/image modes fail closed when the required live observation is unavailable. The default `available` mode preserves existing capture behavior. Agent stage metrics and each inference receipt record the selected modalities, policy mode, file revision, and selection reason. Invalid policy prevents API startup. Restart Device Control to load changes. |
| `DEVICE_CONTROL_APP_STORAGE_CATALOG` | unset | Optional path to an operator-declarable desktop app-storage overlay (strict version 1 JSON with `applications`, each having `id`, `names` and/or `executables`, and per-platform `directories`). It is merged over the embedded `api/internal/appstorage/catalog.json`; an overlay entry with the same `id` replaces that entry, otherwise it is appended. Paths may use `~/` or environment variables and are reported only when the directory exists. The resolver re-reads the overlay when its file signature changes, so a valid update is picked up without restarting the helper or API; an unreadable, malformed or size-exceeding (>256 KiB) overlay fails closed (and `GET /api/v1/app-storage/catalog` reports a conflict) until fixed. Set it in the manifest lifecycle environment; an initial invalid overlay still fails helper startup. |

### Browser evidence and execution

The API reads browser settings once during startup. Configure the lifecycle
environment for the owning process, then restart Device Control through Vrooli.
An empty value uses its default. Invalid limits stop startup with the name
of the setting and leave the archive untouched. Use the manifest to change
the long-term storage policy that Storage Manager inventories.

The table uses the prefix `DEVICE_CONTROL_BROWSER_`. For example, set
`DEVICE_CONTROL_BROWSER_CAPTURES_RETENTION_MAX_BYTES=2GiB` to lower the
local capture budget while keeping the recording budget unchanged.

| Suffix | Default | Effect |
|---|---|---|
| `OWNER_RETENTION_ENABLED` | `true` | Allow automatic cleanup of local browser evidence. Turn it off to suspend automatic cleanup during a transfer. |
| `OWNER_RETENTION_INTERVAL` | `15m` | Positive duration from startup to the first check and between checks. |
| `OWNER_RETENTION_KEEP_COUNT` | `0` | Protect this many newest items in each folder in addition to active and protected evidence. |
| `OWNER_RETENTION_MAX_AGE` | unset | Override both folders using positive whole hours or days, for example `72h` or `10d`. Folder overrides take priority. |
| `RECORDINGS_RETENTION_MAX_AGE`, `CAPTURES_RETENTION_MAX_AGE` | `7d` each | Age limit for one local folder. A size limit can also make older items eligible. |
| `RECORDINGS_RETENTION_MAX_BYTES`, `CAPTURES_RETENTION_MAX_BYTES` | `20GiB` and `5GiB` | Total capacity limits per folder. Protected items can leave a folder above budget. Zero and unbounded values are rejected. |
| `EVIDENCE_RETENTION_BATCH_SIZE` | `2000` | Items per automatic pass per folder, from 1 to 100,000. |
| `RECORDINGS_ROOT`, `CAPTURES_ROOT`, `SESSION_PROFILES_ROOT` | Scenario data directories | Set explicit installation paths before importing archives. A leased test uses its own routed storage. |
| `ARTIFACT_DEFAULT_PROFILE` | `standard` | Default collection preset for workflow runs. Explicit [execution settings](../../api/browser/config/artifact_profiles.go) can override it. |
| `SESSION_STRATEGY` | `reuse` | Default for eligible workflows. `fresh` and `clean` isolate runs. A journey or a simulated browser uses a fresh session. This does not grant access to another profile. |
| `EXECUTION_MAX_CONCURRENT` | `4` | Positive workflow concurrency limit. |
| `EXECUTION_MAX_TIMEOUT_MS`, `DRIVER_EXECUTION_TIMEOUT_MS` | `7200000` in the service manifest | Ceilings for automatic workflow timeouts and individual driver requests. A shorter caller deadline still applies. Without the manifest overrides the limits are 270,000 and 300,000 ms. |
| `RECORDING_DEFAULT_STREAM_QUALITY`, `RECORDING_DEFAULT_STREAM_FPS` | `55` and `30` | JPEG quality from 1 to 100 and requested frames per second from 1 to 60. Actual rates depend on capture and transport. |

**Upgrading an existing installation.** Remove the old `BAS_` prefix and use
`DEVICE_CONTROL_BROWSER_` on retained settings. The API rejects retired
archive, retention, profile and session settings before opening storage. It
never reads an old key as a live override. Replace `BAS_OWNER_RETENTION_MAX_BYTES`
with a separate budget for each folder. The old global limit was read and
discarded. Set per-run artifact size limits on the workflow itself.
For a CLI receipt, rename `BAS_BROWSER_CONSENT_RECEIPT` or
`BAS_BROWSER_APPROVAL_RECEIPT` to `DEVICE_CONTROL_BROWSER_CONSENT_RECEIPT` or
`DEVICE_CONTROL_BROWSER_APPROVAL_RECEIPT`. Ordinary isolated browsing needs
neither receipt. Personal access still requires the operator's decision.

See [browser process settings](../../api/browser/config/config.go),
[local retention](../../api/browser/config/retention.go) and
[driver settings](../../playwright-driver/CONFIG-TIERS.md).

### Screenshot and artifact storage

`DEVICE_CONTROL_BROWSER_SCREENSHOT_STORAGE` selects one [store](../../api/browser/storage/selector.go) at startup. The default `local` keeps files under the resolved recordings root. With `minio`, supply `MINIO_ENDPOINT` including the HTTPS scheme, `MINIO_BUCKET_NAME` and credentials through the existing secret provider (`MINIO_ACCESS_KEY` and `MINIO_SECRET_KEY`). Create the bucket first or grant permission to create it. An invalid choice or inaccessible bucket stops startup.

Back up the previous store and inventory before switching. Changing the backend does not move existing artifacts. Records remain bound to the store that published them. Local cleanup retains records with unresolved external artifacts. Set expiration on the bucket separately and verify access and removal with a disposable capture before changing production retention.

### Optional online account

Ordinary local browser sessions and Studio startup do not require a subscription. For online AI, the operator chooses the funding route and approves a budget. The [account handler](../../api/browser/handlers/ai/account.go) uses a [verified subscription](../../api/browser/services/entitlement/service.go). The current bearer and signed lease must agree. AI Gateway and the billing authority own credit reservation and settlement.

| Variable | Default | Purpose |
| --- | --- | --- |
| `DEVICE_CONTROL_ENTITLEMENT_SERVICE_URL` | Discover Landing Page Business Suite through Vrooli | Set the approved subscription authority for this deployment. |
| `DEVICE_CONTROL_ENTITLEMENT_REQUEST_TIMEOUT_MS` | 5000 | Bound the remote lease lookup in milliseconds. |

The issuing authority determines expiry. A saved lease alone cannot authorize a new online operation. Disconnecting clears the local account and lease. Review [commercial delivery](../business/MONETIZATION.md) separately from personal usage.

### Agent physical-device availability policy

The Connect/Defer question is governed at the agent boundary, not by a device
API operation. The operator policy is stored in
`.vrooli/device-test-access-policy.json` and documented in
[`agent-skill.md`](../agent-skill.md#device-access-decisions). It is keyed by
the stable Device Control ID and defaults to requiring an explicit decision.
An exact device entry may skip that question for listed reversible tests.
This does not grant pairing, OS consent, destructive, or high-load authority.
Consumers must fail closed on a missing or invalid policy and must not match by
model, serial, or endpoint. Validate it against the
[version 1 schema](../../.vrooli/schemas/device-test-access-policy.schema.json).

Example semantic decision policy:

```json
{
  "version": 1,
  "warm_timeout_ms": 2500,
  "cold_start_timeout_ms": 20000,
  "fallback_timeout_ms": 2500,
  "warm_model_ttl_ms": 240000,
  "default_acceptance_threshold": 0.75,
  "models": {
    "laya:8b-instruct-q4_K_M": {
      "warm_timeout_ms": 900,
      "cold_start_timeout_ms": 20000,
      "acceptance_threshold": 0.8
    }
  }
}
```

Model keys must match the model name returned by AI Gateway exactly. Confidence thresholds use the current response's model. Since deadlines must be chosen before inference returns, warm/cold overrides use the last resolved model or the model named by a valid residency lease; evidence records that deadline policy model separately from the current response model. Deadlines are bounded to 50–15,000 ms warm, 50–120,000 ms cold-start, and 50–15,000 ms fallback. Warm-model TTL is bounded to 1,000–3,600,000 ms. Confidence thresholds must be between 0.5 and 1. Use measured task cohorts to tune thresholds; an unconfigured model uses the explicit default and is not evidence of calibration.

The browser UI does not read `API_PORT` directly. It resolves API calls through
the UI origin, and `ui/server.js` proxies `/api/*` plus the scenario's Connect
RPC namespace to the API process using the lifecycle-provided `API_PORT`.

### Android workspace transport

On the same Linux host, Web Console calls the Android workspace through a
private Unix socket. Device Control uses the same transport to check a handed-off
turn with Agent Manager. The lifecycle pairs processes in the same scenario
variant, and these calls require no service credential enrollment. Android
control still uses the workspace owner's exclusive device lease.

### Android workspace Prepare

The local Web Console gateway uses the current verified human session's write
permission. Device Control selects the active numeric profile already bound to
the exact handset and verifies the resulting screen and keyguard state under
an exclusive lease. The browser sends the target ID and receives the resulting
state.

For an installation that needs a narrower operator policy, configure an exact
target-to-owner map in Device Control. Use the durable ID from Android workspace
discovery and hash the Web Console identity principal's canonical
`OwnerSubject()` as UTF-8. The map contains target IDs and owner hashes.
Manage credentials through the Device Control authentication profile operations.

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `device-control` the prefix is the scenario id upper-cased with
hyphens replaced by underscores (so `my-scenario` → `MY_SCENARIO`).
The following are recognised, in precedence order (first-found wins);
substitute your scenario's prefix for `<PREFIX>`:

The standard variable names and order come from `cliapp.StandardScenarioEnv`; see the [CLI Core scenario environment contract](../../../../packages/cli-core/README.md#scenario-cli-environment). Keep scenario-specific additions in this reference.

> **Do not** set the un-prefixed `API_PORT` for a CLI invocation —
> when CLIs run inside web-console terminals it leaks across scenarios.
> Use the scenario-prefixed form or the `--api-base` flag.
## Service manifest (`.vrooli/service.json`)

Single source of truth for everything the lifecycle needs to know.

| Section | Owns |
|---|---|
| `service` | name, display name, description, version, category, maintainers, repository URL |
| `ports` | port-name → env-var + range mapping (lifecycle allocates from these) |
| `cli` | command name, install scripts (per OS), invoke shape, freshness inputs |
| `lifecycle.health` | `/health` endpoint, startup grace period, periodic checks |
| `lifecycle.setup` | build steps + idempotency conditions (binary present, UI bundle fresh) |
| `lifecycle.develop` | how to start the running scenario |
| `lifecycle.stop` | how to shut down cleanly |
| `environment` | static env vars set for every lifecycle step |
| `dependencies.resources` | shared local resources (postgres, redis, qdrant, …) |

The local data store uses SQLite. Consult [integrations](../concepts/INTEGRATIONS.md) for which operations need another scenario or provider.

## Schema bootstrap

[Startup](../../api/main.go) initializes each routed database in this order.

1. Apply the [module schemas](../../api/internal/modules/registry.go), including surfaces, verification and Workbench.
2. [Initialize browser tables](../../api/browser/database/connection.go), accounting for projects, workflow files and earlier execution metadata in an existing store.
3. Apply [Workbench retention](../../api/internal/workbench/browser_retention.sql) once the browser storage it references exists.

Keep schema, reader and writer changes together. Verify the change on a fresh database and on a private copy with older rows. Confirm repeated startup is safe. Use the [data inventory](../concepts/DATA.md) and [recovery procedure](../operations/RECOVERY.md) for an upgrade that changes stored state or referenced files.

## CLI config file

The scenario CLI persists per-user configuration to a JSON file.
Resolution order (first match wins):

1. `${<PREFIX>_CONFIG_DIR}/config.json` (the scenario-prefixed env var; see "Scenario-prefixed CLI variables" above)
2. `${XDG_CONFIG_HOME}/vrooli/device-control/config.json`
3. `~/.vrooli/config/device-control/config.json`
4. `~/.config/vrooli/device-control/config.json`

## API selection and authority

Local operators need no configuration and no sign-in. Opening the interface
makes the person its local operator; `device-control studio --open` opens it.
Use `device-control --instance <name> ...` to choose a running workspace.
Verified agent and service identities keep their own bounded access, and a
request from another website never receives operator access. Reach from
another device goes through the access-protected tunnel.
On supported hosts the local operator CLI uses the operating system owner
socket. An explicit API base selects an endpoint and conveys no authority.

Agent Manager supplies the current identity for agent requests. Shared
targets require the matching active grant and control ID. Fresh Android
guests have isolated in-memory inventory, a separate temporary profile and
a private ADB server. The resource command `resource-android-sdk avd-session`
requires an installed Android image and a host guest substrate (Linux KVM,
Windows WHPX or macOS HVF). See
[agent commands](cli-commands.md#android-controls-for-agents) for creation,
input, duration limits and release.

## Test/CI configuration

| File | Owns |
|---|---|
| `.vrooli/testing.json` | Test categories — lint, unit, business checks (endpoints, CLI commands), Lighthouse, bundle size |
| `.vrooli/lighthouse.json` | Lighthouse pages, thresholds, Chrome flags |
| `.vrooli/endpoints.json` | API endpoint manifest (path, method, status codes, request/response shapes, CLI mapping) |
| `.github/workflows/test.yml` | CI gate — UI lint + test, Go vet + race + coverage, E2E binary smoke |

These files are read by tooling (`vrooli scenario test`, `test-genie`,
the doc viewer) — keep them in sync with the code they describe.

### Temporary Android acceptance check

Run the focused opt-in check from the repository root on a Linux KVM host
with the Android 36 system image already installed. The test uses a fresh
profile, private ADB and a synthetic owner inventory. It verifies changed
pixels after an upward swipe and a bounded Back hold, then checks that the
controller released. An owner approves one agent, reclaims and returns
control, and verifies that a second run cannot attach, observe or release.
After closing the guest, the test reviews and replays the recorded key,
swipe and controller hold on a second clean profile. It never selects an
existing device or launches an inference runner. See the
[Android workspace bridge](../../api/internal/androidinput/README.md)
for the guest display and encoder prerequisites.

```bash
(
  set -eu
  work=$(mktemp -d)
  trap 'rm -f "$work/resource-android-sdk" && rmdir "$work"' EXIT
  (cd resources/android-sdk/cli && go build -o "$work/resource-android-sdk" .)
  cd scenarios/device-control/api
  export DEVICE_CONTROL_TEST_ANDROID_SDK_CLI="$work/resource-android-sdk"
  export DEVICE_CONTROL_TEST_ANDROID_SDK_ROOT="$HOME/.vrooli/resources/android-sdk"
  go test ./internal/surfaces -run '^TestStudioAgainstIsolatedAndroid$' -count=1 -timeout=360s -v
)
```

### Unit testing policy profile

The `unit.policy_profile` block in `.vrooli/testing.json` declares the
template's unit-test policy. It is not a list of surfaces. Code Facts discovers
the actual `api`, `cli`, `ui`, and any additional code surfaces; Unit Health
joins those observed surfaces to the profile and reports drift.

The React/Vite template requires three roles:

| Role | Policy class | Baseline |
|---|---|---|
| `api` | `go_service` | Go `go test`, 75% total coverage, `api/internal/testutil`, production-import guardrail. |
| `cli` | `go_cli` | Go `go test`, 75% total coverage, `cli/internal/testutil`, app smoke test, production-import guardrail. |
| `ui` | `react_vite_ui` | Vitest through pnpm, jsdom setup, V8 coverage, 85% coverage thresholds, `ui/src/test-utils/renderWithProviders.tsx`. |

Scenario customizations are monotonic: they may add surfaces, add stricter
checks, or raise thresholds. They may not weaken the template baseline unless
the policy includes a waiver with an owner, reason, expiry or revisit trigger,
and the Unit Health finding evidence it addresses.

`unit.policy_profile` is the only unit-infrastructure contract emitted by this
template. Test orchestration knobs such as phase timeouts and presets stay in
their own top-level blocks; unit surfaces are discovered by Code Facts and
governed by the policy profile.

## Cross-references

- [`QUICKSTART.md`](../QUICKSTART.md) — boot the scenario in 5 minutes
- [`api-endpoints.md`](api-endpoints.md) — endpoint reference
- [`cli-commands.md`](cli-commands.md) — CLI command reference
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for env/port/lifecycle issues
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — why these surfaces exist


## Desktop accessibility binding

For first-time Linux setup, [verify the login and prepare the Portal owner](../guides/portal-desktop-owner.md).

The protected owner bootstrap may set paired `helper.accessibility_socket` and
`helper.accessibility_bus_id` values for the explicitly selected local desktop
accessibility bus. The generated helper config retains its signing-key pin.
During a managed restart, owner provisioning can reconcile only these two
fields; destination/session/authority changes remain refused. Reconciliation
requires the helper lock to be free. The sidecar waits for generated config to
match the protected owner bootstrap before acquiring its lock, avoiding startup
with an old binding. Preserve both configured owner/helper environment paths
on managed lifecycle restarts. Do not delete generated key-pin witnesses.

A replaced accessibility daemon requires an explicit new bus-ID binding. A
mismatch at the same path is refused. Removing both optional binding fields
through the protected bootstrap and managed restart returns to plain X11.


### Native application discovery and semantic resolution

Use `device-control desktop applications --socket <owner.sock> --request <request.json>`
with the `session` returned by desktop open. The catalog returns opaque
application IDs, a revision and expiry, ordered focused-first. Each application
also carries the window facts its backend can establish: `focused` and
`minimized` (present as booleans only when known, absent when unknown), `bounds`
(screen `x`, `y`, `width`, `height` when the window has a real size), and
`data_dirs` (persistent-storage paths the backend can declare; the paths are
reported, never read). Desktop `data_dirs` come from the declared known-app
storage catalog (`api/internal/appstorage/catalog.json`): a running app is
matched by display-name alias or executable basename, and only declared
directories that actually exist on the helper host are returned (an unmatched
app stays unknown rather than guessing a path). Observe with `session`, `application_id`
and `application_revision`, plus `--output <new.png>`. Do not combine application
selection with `process_id`. Choose a window from the semantic observation using
its opaque `window_id`.

`device-control desktop app-data --socket <owner.sock> --request <request.json>`
takes the same `session`, `application_id` and `application_revision` plus an
optional root-relative `path` and `limit` (default 50, maximum 200). It returns
a bounded, read-only metadata listing below the application's declared
`data_dirs`: `name`, resolved absolute `path`, `directory`, `size_bytes`,
`modified_at` and a `sqlite` flag for regular files that begin with the SQLite
header, with `truncated` when more entries exist. File contents are never
returned; traversal, absolute paths and symlinks leaving the declared root are
refused or skipped, and the call requires an active observation lease and the
retained application catalog revision.

`device-control desktop app-data-read --socket <owner.sock> --request <request.json>`
reads at most `max_bytes` (default 64 KiB, maximum 256 KiB) of one regular file
below those roots. `path` must be a clean root-relative path (an empty path, a
directory, traversal, and symlinks resolving outside the root are refused).
The response returns base64 `data` in JSON with the resolved `path`,
`size_bytes` and `truncated`; reads are governed by the same observation lease
and application revision.

`device-control desktop app-data-query --socket <owner.sock> --request <request.json>`
runs one bounded read-only SQL query against a SQLite file below those roots.
The request adds `query`, optional `max_rows` (default 50, max 200) and
`max_bytes` (default 64 KiB, max 256 KiB). Only a single `SELECT` or `WITH`
statement is accepted and the database opens read-only with `query_only`
enabled; writes, schema/file directives and multiple statements are refused.
Rows are returned as scalar arrays with `columns`, `path`, `truncated` and
`query_authority: "on-device"` from the desktop helper's own read-only SQLite
engine; no host snapshot copy is created.

`device-control desktop app-data-export --socket <owner.sock> --request <request.json>`
reads one resumable bounded chunk of a regular file below those roots without
loading the whole file. The request adds `path`, optional `offset` (default 0;
offsets above 32 MiB are supported) and `max_bytes` (default 1 MiB, maximum
4 MiB). The response carries base64 `data`, `offset`, `next_offset`,
`size_bytes` and `eof` for progress/completion plus `sha256`, the hex digest of
the returned chunk bytes only. A changing file fails with `app_data_export_changed`;
traversal, outside-root symlinks and non-regular files are refused.

`device-control desktop app-data-write --socket <owner.sock> --request <request.json>`
applies one confirmed, control-lease-owned SQLite write or bounded migration
below those roots. The request adds `statement` (one
`INSERT`/`UPDATE`/`DELETE`/`REPLACE`), or `statements` (up to 64 atomic
`INSERT`/`UPDATE`/`DELETE`/`REPLACE`/`CREATE`/`ALTER`/`DROP` entries), plus
`confirmed: true` and optional `expected_changes` (single statement only).
Optional `max_snapshot_bytes` raises the pre-write backup bound from the
default 32 MiB up to 512 MiB; oversized images are refused before work starts.
It requires a control session with the `act` authority; observation-only
leases and unconfirmed requests are refused. The helper creates a consistent
standalone pre-write backup beside the live database as
`<path>.dc-backup-<suffix>` using SQLite's online `VACUUM INTO`, then applies
the change in one immediate live transaction through its own SQLite engine,
checking `expected_changes` and `PRAGMA integrity_check` before commit and
rolling back on failure. It does not copy the database to a temporary snapshot
or replace the live file. The response returns `path`, `backup_path`,
`rows_affected`, `bytes_written`, `snapshot_bytes`/`backup_bytes` and their
hashes for the pre-write backup, `written_sha256`, `snapshot_chunks`,
`snapshot_limit_bytes`, `write_authority` (`on-device`), `verified` and an
`app-data-write` application receipt (`receipt`). A post-write verification
failure reports `verified: false` and names the backup rather than inviting a
blind retry; quiesce or close the application before writing because it may
retain stale in-memory state after an external live write. With `--stream`, the CLI calls the
owner/account streaming RPC, prints bounded `progress` events as JSON lines
followed by one `result` event, and prints an `error` event with a non-zero exit
when the write fails after progress begins.

`device-control desktop resolve --socket <owner.sock> --request <request.json>`
accepts `session` and `selector` containing `observation_revision`, `window_id`,
`name` and optional `editable_only`, `role`, `match_mode`, and `refresh_epoch`.
Names match exactly by default; `normalized` and constrained `fuzzy` modes are
explicit opt-ins. Known hidden, disabled, or off-screen elements are rejected
unless the matching `allow_hidden`, `allow_disabled`, or `allow_offscreen`
policy flag is explicitly set. The result explicitly reports absent, unique or
ambiguous and returns matching `element_ids`. Only a unique result identifies a
single field; ambiguous candidates require further selection. A stale
observation or changed tree returns an error. Obtain a fresh observation before
resolving again. References confer no authority and remain bound to the
original lease. Stop the lease when work ends. Semantic invoke actions may set
`action_name` (for example `select` or `expand`); the helper accepts it only
when that action was present in the observed native action set.


### Admitted desktop flows

`device-control desktop run-flow --socket <owner.sock> --request <flow.json> --json`
uses the current session and application catalog references. The request contains
`session`, `application_id`, `application_revision`, a unique `run_id`, and
`flow` with `transport: "desktop"`. Each `desktop-text` step has an `id`, exact
field name in `target`, and arguments `window`, `text`, and optional Unicode
character `position`. All steps are validated before execution; max32 steps
and30 seconds per run. Each step resolves its window/field afresh.

Repeat the identical request and run ID to retrieve the existing record without
re-execution. Changing the request under that ID refuses. A `claimed` record
after interruption is not permission to restart; an `incomplete` record requires
state inspection. Do not automatically retry with a new run ID. `passed` means
all expected native commands have applied receipts. Call desktop stop to end
the lease.

A `desktop-text-assert` step checks exact current field text without inserting
it. It accepts `window` and `text` (including an empty expected value), with no
`position`. Promotion requires a complete passing run ending in this assertion.

The following commands use the same explicit `--socket` and `--request` flags:

- `promote-flow`: supply the current `session`, original `source_session`,
  `source_run_id`, and comparison `context_key`. Omit `id` and use
  `expected_version: 0` for a new revision family. Repairs supply the saved `id`
  and exact `expected_version`; they must preserve outcome assertions and policy.
- `get-saved-flow`: supply current `session`, saved `id`, exact positive
  `version`, and matching `context_key`.
- `run-saved-flow`: supply those same fields, a new `run_id`, and current
  `application_id` and `application_revision`. Execution uses the immutable
  saved procedure and existing control lease. Duplicate requests return the
  prior run record without repeating steps.

Saved revisions retain authenticated actor, device, and surface scope. Current
owner admission remains required; a saved procedure grants no control authority.
To use the same account-owned revision as Portal, add `--access-token-file`
with a private regular file containing the account access token. On Unix, remove
all group and other permission bits (for example, mode 0600). This selects the
account service on the explicit owner socket; an invalid or denied token never
falls back to local Unix authority. Without this flag, commands use the local
principal and its separate library. Tokens are read from the file, not arguments.
Portal forwards these operations through its authenticated desktop session
service. The context key is an explicit comparison label, not automatic proof
of application compatibility across machines.


### Verify a Pan AppImage enrollment candidate

Run the local desktop helper's `verify-pan-enrollment` command with the exact
release selection from the release owner and the files produced by the Linux
signing hook. Supply the expected SHA-512 and signing fingerprint from
independent installer policy. The Linux metadata supplies the matching artifact
and detached signature record.

```sh
device-control-desktop-helper verify-pan-enrollment \
  --release-id "$release_id" --version "$release_version" --channel "$release_channel" \
  --architecture x64 --appimage "$appimage" --signature "$appimage.asc" \
  --linux-metadata "$linux_metadata" --keyring "$trusted_public_keyring" \
  --fingerprint "$signer_fingerprint" --sha512 "$approved_sha512"
```

Use absolute file paths. The verifier checks the AppImage's ELF architecture,
approved digest, and detached signature against the pinned signer. It emits a
JSON `candidate_verified` receipt to standard output. Pass `--installed` to
require the exact AppImage in its protected, root-owned install location and
receive `protected_install_verified`. Both checks are read-only. Device Control's
private launcher independently verifies the enrolled image before granting its
insertion channel.

### Desktop cleanup readback

After an uncertain Stop reply, use the same typed session request file to read
owner evidence without repeating Stop:

```sh
device-control desktop read-cleanup --socket /absolute/path/desktop-owner.sock --request session.json --json
```

For account-authorized sessions, also pass `--access-token-file` with a private
file containing a current token for the original actor. The command uses the
account namespace and does not fall back to local authority. `released: false`
means cleanup is still unconfirmed; a missing receipt or failed lookup also remains
unknown. Only `released: true` for the exact session confirms cleanup. Reading does
not restore input permission, acquire a replacement session, or send Stop.

To discover session references after a client restart, use a bounded admission
history page. The request file may contain `{}` for the default 50 entries, or
`{"page_size": 25, "page_token": "<previous next_page_token>"}`. The maximum page
size is 100. Continue until `next_page_token` is empty; cursors represent traversal
positions, not a snapshot of concurrent admissions.

```sh
device-control desktop list-admissions --socket /absolute/path/desktop-owner.sock --request page.json --json
```

Use the same account token option for account-owned sessions. The owner selects
the actor from authenticated context and limits results to its configured surface.
Entries include expired sessions and admissions whose helper Open reply was lost.
Each entry exposes only a session reference, expiry, and original control mode;
it contains no credential and does not authorize renewed control. Read cleanup
for each discovered session before treating it as released. Missing evidence
remains unresolved, even when the recorded expiry is in the past.

For new Open requests, include a unique canonical UUID in `request_id` and retain
the exact surface, control mode, and TTL request. If the reply is uncertain, use
that same request file with admission reconciliation:

```sh
device-control desktop reconcile-open --socket /absolute/path/desktop-owner.sock --request open-request.json --json
```

This operation cancels admission if the request has not reached the helper. The
`not_admitted` result prevents a later arrival of that request from executing.
A `forwarding` result returns the exact session reference; it remains unresolved
until exact cleanup evidence is available. Reconciliation does not repeat Open or
Stop and cannot relabel a forwarded request as never admitted. Use the original
account's current private token file for account-owned requests. Changing the
request payload while reusing its ID is rejected.


If a historical lease was never admitted by the helper, cleanup readback can
confirm absence only after an owner-signed permanent revocation. The helper
persists that revocation under the same exclusion boundary as Open and input,
so a delayed request or stale grant publication cannot revive it. An existing
lease or failed cleanup remains pending until the helper releases held input.
Ordinary historical credentials cannot manufacture this absence proof, and a
revocation credential cannot authorize Open or input.

Desktop activation context uses the current observation lease. Observation-only
sessions coexist with the exclusive controller (up to 64 per desktop destination).
Observer Open and Stop never release held input. Observation expiry or revocation
removes only that membership and records its own cleanup proof. The helper epoch
allocates unique admissions; admitting an observer does not invalidate control.
Owner sessions persist their observation-only classification, and input validators
reject observation tokens after reconstruction as well. The helper retains
one ephemeral context per destination and returns an opaque reference with display
geometry, pointer coordinates, client-content `source_bounds` in root pixels,
and a maximum 30-second lifetime bounded by the
lease. Source bounds translate through window-manager frames and are checked
before and after capture. Negative root coordinates are valid; bounds are not
DIP coordinates or authorization for future input. A new capture replaces the reference. Native window and process IDs stay
inside the helper; the reference grants no focus or input authority. Owner capture
and read operations recheck the exact session and actor on every request.
The helper lifecycle loop erases expired context without requiring a read. Stop,
shutdown, and admitted takeover erase context before input release, including
when release fails; cleanup receipts remain available for reconciliation. Companion
reference dismissal clears the shell reference immediately and sends DeleteActivation
using the original capture binding. Deletion affects only that exact reference;
a newer capture survives a delayed deletion. Failed deletion is not retried.
If an aborted capture never returns its reference, helper lifecycle expiry still
bounds retention; cancellation alone does not prove immediate helper erasure.

Use `device-control desktop capture-activation --socket /absolute/owner.sock
--request session.json --json` with an `OwnerStopRequest` JSON object containing the
exact `session`. Use `desktop read-activation` with the same session and
`context_id` to read the returned reference without capturing again. Both commands
accept `--access-token-file` for explicit account authority and never fall back to
local authority. Capture replaces ephemeral context; it does not inject input.

`CaptureCompanionActivation` is a local-owner-only operation. Its request contains
the native companion window identity, never a process ID. The owner obtains the
process ID from Linux Unix peer credentials and the helper checks XRes window
ownership before and after capture. Account-forwarded requests are refused.


The native companion also accepts a version 2 private activation configuration
through `VROOLI_DESKTOP_ACTIVATION_CONFIG`. Set `socket` to the local owner socket
and copy the exact `surface` reference returned by `device-control desktop describe`:

```json
{
  "version": 2,
  "socket": "/absolute/local/desktop-owner.sock",
  "surface": {
    "ownerScenario": "device-control",
    "surfaceId": "desktop-surface-id",
    "target": {
      "ownerScenario": "vrooli-bridge",
      "resourceId": "host-node-id",
      "hostNodeId": "host-node-id"
    }
  }
}
```

The file must be a regular file owned by the companion user, with no group or
other permissions (mode 0600), and must not be a symlink. Version 2 is an opt-in
to observation admission on each shortcut activation: one Open, control false,
30-second TTL, then native-window-bound capture before Portal takes focus.
There is no background capture or automatic renewal. The renderer cannot provide
the socket, target, or native window identity. Existing explicit-session bindings
remain supported.

Dismiss deletes the exact context and stops its observation session. Capture
failure stops a known session; a lost Open reply triggers one ReconcileOpen for
the original request ID. Cleanup requires an exact released receipt. An unreachable
owner can leave observation authority until its bounded expiry; the companion
must not describe that as confirmed immediate cleanup. Missing configuration
continues to open chat with context unavailable.


For explicit selected-window pixels, the local-owner `CaptureCompanionActivation`
request accepts `includeImage: true`. The default remains metadata-only. The
returned `hasImage` flag indicates that the helper cached pixels in the same
bounded native operation as the source metadata. This requires an existing X
Composite backing pixmap with a supported visual; unavailable image capture fails
without substituting a screenshot of overlapping windows.

`ReadActivationImage` accepts the same exact session and context ID as
`ReadActivation`. It returns `reference` and PNG bytes under current observation
authority. The helper limits native images to 16 million pixels and encoded PNGs
to 32 MiB. Reads preserve original pixels and expiry; they never capture again.
The helper rechecks the context after encoding, and the owner rechecks it after
transfer. Replacement, deletion, lease expiry, and Stop make the cache unavailable.
This temporary cache is not durable attachment storage. The native template accepts `includeImage: true` in the private binding or
version 2 source configuration. This opt-in is independent of input authority.
The template exposes a main-frame-only `readContextImage` method for the current
reference; image bytes are excluded from presentation snapshots. Portal preview
UI and attachments are not yet integrated, and existing packages require
regeneration before using this template capability.
