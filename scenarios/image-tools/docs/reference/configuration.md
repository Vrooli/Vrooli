# Configuration — Image Tools

How this scenario is configured — env vars consumed by the binaries,
the `.vrooli/service.json` manifest, and the per-user CLI config file.

The lifecycle (`vrooli scenario start`, `make start`) sets every
required variable automatically. You only need this reference when
running a binary by hand or when a scenario adds a new variable.

## Environment variables

### Required at runtime (set by the lifecycle)

See the [canonical port allocation reference](../../../../docs/reference/port-allocation.md) for API and UI ranges and the full listener policy.

### Home, shared installations and Guest view

Both server processes read `VROOLI_AUTH_MODE`. Keep their values together in
the lifecycle configuration. A misspelled mode stops the API at startup.

| Mode | Connection | Owner |
|---|---|---|
| `personal_local` or unset | The UI relay and API listen on `127.0.0.1`. Reach the UI from a phone through the protected tunnel. | The desktop, CLI and phone share one home library without a sign-in screen. |
| `local_multi_user` or `remote_vrooli` | The UI can accept network traffic. The API requires the configured Vrooli identity provider. | Each verified person has a separate library, jobs, results, prepared photographs and refused results. |

At home, anyone who can reach the relay or API acts as the owner. Protect the
tunnel and keep both listeners local. Opening either port to the LAN would
give that network the same access. Switching modes preserves existing owner
partitions and keeps separate collections apart.

Shared deployments use the [Vrooli authorization model](../../../../docs/concepts/AUTHORIZATION.md).
For a person, the provider supplies a verified subject and the
`image-tools:read` or `image-tools:write` capability for the operation.
A client that creates and reads a collection needs both capabilities. Desktop
fallback is disabled. Health probes remain public.

An app on a home installation sets `X-Image-Tools-App` to its scenario name.
A program using the CLI can set `IMAGE_TOOLS_APP` on the child process.
Image Tools applies that app's safety settings and attributes its jobs to it.
The declaration is voluntary at home. Omitting it gives a normal local request
the owner's profile. Verified agents keep their agent identity.

On a shared installation, a service presents a Scenario Authenticator bearer
token for the principal `<scenario>-image-tools`. The only audience must be
`scenario-authenticator:image-tools` and the only scope must be
`image-tools:write`. A service may run tools, inspect the catalog and read
its own jobs and results. An app header cannot grant access to a person's
photos, settings or quarantine. A service receives its own storage partition.

#### Guest view

Read `GET /api/v1/access` before displaying any personal data. The response
contains `mode` and `guest`. The owner can enter Guest view through
`POST /api/v1/access/guest` with a JSON body of the following form.

```json
{"guest": true, "code": "604237"}
```

Choose a fresh code of 6 to 12 digits. To leave, send the same code with
`guest` set to `false`. Keep the code until you exit. The server stores a
salted verifier and removes it on exit. Guest view covers that owner across
tabs, devices and restarts, including CLI calls at home. Deleting browser
data does not end it. Only visible photos and albums can be browsed.
Private items, trash, names, jobs, settings and direct result links stay closed.
A wrong code returns HTTP 403. After five failures the server asks the client
to wait, with HTTP 429 and a `Retry-After` interval.

#### Reproducing the access and caller checks

Run this check from the repository root. It uses synthetic pictures, temporary
storage, isolated listeners and test identities. The caller check also needs
the local Tesseract executable with English data, Python with Pillow, Node
and the Go workspace.

```sh
make -C scenarios/image-tools access-check
```

The fault checks change sources in temporary build overlays and require the
corresponding behavior test to fail. The binary check uses a local signing
key to exercise the production verifier across all three installation modes.
The caller check builds the CLI and client programs, follows an edited image
from its job to its bytes, and verifies the adapter registration receipt.
The OCR and quality clients use an isolated production analysis handler and
queue with the same result bytes. The generation commands use read-only
model resolution. A disabled 3D provider must report that it is unavailable.
The paid command is checked through its help flags. These runs do not
exercise a real tunnel, an external device, paid inference or a model download.

### Optional overrides

| Variable | Default | Purpose |
|---|---|---|
| _(none)_ | — | The SQLite file location is **not** configurable through the environment. It is resolved from the scenario's own identity by `api-core/storage`, so no inherited variable can point one scenario at another's database. To relocate storage for a test run, set `VROOLI_STORAGE_ROOT`, which redirects the whole class tree and stays scenario-agnostic. |
| `VROOLI_AUTH_MODE` | `personal_local` | Selects home or shared access for both the UI and API. |
| `IMAGE_TOOLS_APP` | unset | Scenario name for a home app that invokes the CLI. |
| `UI_BASE_URL` | (resolved by `@vrooli/api-base`) | External UI URL when the scenario is iframe-embedded. |
| `IMAGE_TOOLS_CPU_WORKERS` | `4` | Maximum simultaneous local job admission/execution slots, including AI and analysis. Valid range: `1`-`32`. CPU/RAM/GPU capacity and exclusive warm-worker use can impose lower concurrency. Raising this ceiling never bypasses admission. |
| `IMAGE_TOOLS_VIDEO_DEBLUR_PROFILE` | unset | JSON model profile such as `{"model_id":"nafnet"}` enables the bounded frame-based video deblur candidate. Quality and temporal stability depend on the model; see [video](video.md). |
| `IMAGE_TOOLS_VIDEO_REVIEW_RAM_MIB` | `2048` | Estimated reviewer RAM included in reviewed video jobs; 256–65536 MiB. This is admission accounting, not a hard limit. Operators should set it for their reviewer and host. |
| `IMAGE_TOOLS_INSTALL_MB_PER_SECOND` | `15` | Assumed model-download throughput for install ETA calculation. Valid range: `1`-`10000` MB/s. Tune to measured host/network throughput; it affects ETA reporting only, not download behavior. |
| `IMAGE_TOOLS_MODEL_AUTO_ACQUIRE` | `on` | Lets an AI or analysis job download the selected model's weights through the governed installer and shared disk admission when they are missing. Only enabled, rights-permitted catalog models with a non-manual source qualify; custom, imported and manual entries always need `image-tools models install`. `on/off`, `true/false`, `1/0`, `yes/no`. A caller can opt out per request (`--no-auto-acquire`, `AIParams.auto_acquire=false`). |
| `IMAGE_TOOLS_MODEL_SWEEP_ABANDONED` | `on` | Reclaim abandoned download staging. Installed weights always require an explicit removal. Preview space with `image-tools models storage` before using `models offload --apply`. |
| `IMAGE_TOOLS_MODEL_OFFLOAD_RESERVE` | `24GiB` | Target headroom above the shared disk floor for an owner-requested offload plan. |
| `IMAGE_TOOLS_MODEL_OFFLOAD_AMPLE` | `96GiB` | Headroom at or above which no model idles out. Must exceed the reserve. |
| `IMAGE_TOOLS_MODEL_OFFLOAD_MIN_IDLE` | `24h` | Idle threshold at (or below) the reserve. Go duration syntax. |
| `IMAGE_TOOLS_MODEL_OFFLOAD_MAX_IDLE` | `720h` | Idle threshold just below ample headroom; between reserve and ample the threshold shrinks geometrically from this toward the minimum. |
| `IMAGE_TOOLS_MODEL_OFFLOAD_INTERVAL` | `30m` | Interval for abandoned staging checks. This schedule never removes installed weights. |
| `IMAGE_TOOLS_MODEL_STAGING_GRACE` | `2h` | How long an acquisition staging directory (`staging/models/.acquiring-*`, `staging/adapters/.acquiring-*` in the data root; earlier releases staged beside the weights and those leftovers are swept too) with no owning install in this process must go without any write before it is abandoned. Abandoned staging is reclaimed about 2 minutes after boot, on every periodic pass and when an acquisition needs space (only while staging cleanup is on; otherwise it is only reported by `image-tools models storage`). An install of the same repository revision within the grace period resumes the partial snapshot instead of restarting. Go duration syntax. |
| `IMAGE_TOOLS_VIDEO_GENERATION_PROFILE` | unset | JSON with `model_id`. Use `wan21-t2v-13b-q8` for the qualified 480p profile or `wan21-t2v-13b-q4` for a smaller checkpoint with a measured CPU preview. Requests up to 384×384 and 33 frames can run on CPU when GPU admission is unavailable. Larger requests wait for an admitted GPU. |
| `IMAGE_TOOLS_IMAGE_TO_VIDEO_PROFILE` | unset | JSON with `model_id` enables still animation. A configured VACE model uses its CUDA worker; the experimental `wan22-ti2v-5b-q8` model uses the native GPU worker and explicit generation dimensions, frame count and steps. See [video](video.md#animate-an-image). |
| `IMAGE_TOOLS_VIDEO_CONTINUATION_PROFILE` | unset | JSON with a qualified VACE `model_id` enables continuation of a source clip with an admitted CUDA device. See [video](video.md). |
| `IMAGE_TOOLS_VIDEO_FACE_PROFILE` | unset | JSON with `model_id`, `minimum_similarity` and `minimum_margin`. The optional `minimum_pose_similarity` and `minimum_iou` let a single continuous subject match a pose verified by the original identity anchor. |
| `IMAGE_TOOLS_VIDEO_APPEARANCE_PROFILE` | unset | JSON with the parser `model_id` and `minimum_iou`. Set `appearance_method` to `color` for color transfer that preserves target textures. The `texture` setting composites reference textures inside the tracked semantic regions. |
| `IMAGE_TOOLS_CLOUD_FALLBACK` | `on` | Allow eligible work to consider the cloud when local compute is unavailable. Leaving the machine and paid use still need permission. `--fallback-policy local_only` disables the route. |
| `IMAGE_TOOLS_CLOUD_WAIT_BUDGET` | `10m` | How long a job may wait for local admission (queue plus capacity) before it is re-routed to the cloud. `0` disables the wait trigger. Go duration syntax. Per request: `--max-wait`. |
| `IMAGE_TOOLS_CLOUD_MAX_JOB_USD` | `0.25` | Per-job cloud spend cap in USD, compared with a per-role cost estimate before the call. A caller can lower this cap with `--max-cost`. Zero closes the route. |
| `IMAGE_TOOLS_CLOUD_MAX_DAILY_USD` | `3` | Rolling 24-hour cloud spend cap across all owners in USD, from recorded `cost_usd` plus the estimates of cloud jobs in flight. Not settable per request. |
| `IMAGE_TOOLS_CLOUD_COOLDOWN` | `30m` | How long automatic cloud routing pauses after a cloud route is refused before any billing (no credits, bad credentials, provider or gateway unreachable, rate limited). The pause is read from the job table, so it survives restarts and covers every waiting job. `0` disables it. A caller who demands the cloud (`--byok` or a named `--role`) is never held back by it. |
| `IMAGE_TOOLS_CLOUD_COST_ESTIMATES` | built in | Strictly positive per-role cost estimates used before a call, `role=usd,role=usd` (for example `image.edit.identity=0.14,image.edit.default=0.05`). Built in: identity edit 0.14, default edit 0.05, quality generate 0.14, default generate 0.05, fast generate 0.03, default vision 0.005, any other role 0.15. A malformed cloud routing value stops the service at boot. |
| `IMAGE_TOOLS_DEPLOYMENT_TIER` | legacy only | An existing public preset retains stricter checks at home. Shared installs always use the strict preset. Choose owner and app permissions in Settings. |
| `IMAGE_TOOLS_NSFW_SCAN` | on for shared | Enable the additional content scan at home. A false value cannot disable a required check. |
| `IMAGE_TOOLS_RATE_LIMIT_PER_MIN` | 0 home, 60 shared | Set a lower positive cap on AI submissions. Zero means unlimited only on an unrestricted rate preset. |
| `IMAGE_TOOLS_MINOR_SAFETY_CMD` | unset | Additional local check, given JSON on standard input. Runs after the required bundled checker. A refusal or error blocks release. |
| `IMAGE_TOOLS_SAFETY_PROFILE` | [embedded profiles](../../api/internal/safety/profiles.json) | Path to a stricter profile set. Startup rejects settings below the [compiled minimum](../../api/internal/safety/checkers.json). |
| `IMAGE_TOOLS_SAFETY_PROFILE_NAME` | `local` or `public` | Select a validated profile by name. |
| `IMAGE_TOOLS_SAFETY_MODE` | `enforce` | The only accepted mode. Remove any previous shadow setting before startup. |
| `IMAGE_TOOLS_SAFETY_QUARANTINE_HOURS` | 24 home, 0 shared | Keep eligible adult-only holds for 0–24 hours. Under-18 refusals are discarded immediately. |
| `IMAGE_TOOLS_SAFETY_QUARANTINE_TOKEN` | unset | Shared access to eligible holds needs both owner authority and an admin token. With no token shared installations discard these holds. |
| `IMAGE_TOOLS_OLLAMA_URL` | `http://127.0.0.1:11434` | Loopback URL for the face-independent age second opinion when the AI Gateway's `vision.default` route cannot execute. The call is always local-only; no hosted URL is accepted by the reviewer path. |
| `IMAGE_TOOLS_AGE_JUDGE_MODEL` | `qwen3-vl:2b` | Ollama model used by that loopback age question. It fits beside the resident models on this 16 GB card and returns the JSON answer; the 4B primary needs about 7.4 GB and was not reliable as a cold load here. |
| `IMAGE_TOOLS_AGE_JUDGE_FALLBACK_MODEL` | `llava:7b` | Second loopback model when the primary spends its answer on prose or fails; it returns JSON reliably but reads some adult bodies younger, so an uncertain reading still refuses. |

[Permissions](permissions.md) describes the owner settings, calling app
profiles, named agreements and AI marking rules. Previous `REQUIRE_*` and
`IMAGE_TOOLS_SAFETY_ON_REFUSAL` switches cannot change those decisions.
`image-tools safety policy` reports deployment defaults for existing clients.
The Rules page reads the decision rows from `/api/v1/safety/rules`.

The browser UI does not read `API_PORT` directly. It resolves API calls through
the UI origin, and `ui/server.js` proxies `/api/*` plus the scenario's Connect
RPC namespace to the API process using the lifecycle-provided `API_PORT`.

### Disk floor

Image Tools names no floor. The shared capacity ledger holds every ordinary
disk job to the host's `disk_floor` policy (50 GiB by default; change it with
`vrooli capacity policy set disk_floor <bytes>`). `api/internal/diskpolicy`
shapes each reservation and reads the floor from the broker wherever Image
Tools shows or plans headroom: the offload planner, the pre-acquisition check
and `image-tools models containment`, which prints the value with its reasons.

- **Floor = the host floor.** Installs, job output and adoptions are ordinary
  jobs, small or large, so a job is refused only when the host's own policy
  refuses it. On a 1.8 TB disk the default floor is 2.8% of the disk.
- **Small writes use the small-write class.** A write of at most 64 MiB in total
  (a link import) is declared to the ledger as a small write and held to its
  8 GiB floor, so a 5 MB import is never refused for the space a 40 GB download
  reserved.
- **Admission is sized by real bytes.** A model install reserves the artifact
  plus `max(10%, 64 MiB)` at the model root, tool scratch of
  `max(128 MiB, min(artifact/16, 2 GiB))` and a Hub cache allowance of
  `min(artifact, 512 MiB)`. If the download passes the plan, the lease is
  extended to the observed bytes plus 25% (at least 1 GiB) before the next write,
  never to a multiple of them.
- **A busy denial waits.** The ledger admits when free space is at least every
  other active reservation, plus this job's peak, plus the floor. When raw free
  space would have been enough and only other owners' in-flight reservations (a
  large install, another scenario's job) cause the denial, a job is held and
  admitted again instead of failing. When the disk really is too full above the
  floor it fails with the numbers.

### CPU and memory declared by support jobs

Every job that is not model inference holds a RAM and CPU claim on the host
ledger while it runs. The default is one core and 256 MiB. A job that is
network- and disk-bound declares what it uses instead:
`api/internal/capacity/support_profiles.json` has one row per operation, with a
reason. Model and adapter installs declare a quarter of a core, so a host with
every core claimed no longer holds a download in the queue; disk space for the
download is admitted separately (see above). Add a row when a new operation's
real need is clearly below the default; a test fails if a row names an operation
no job runs under. The scheduler ages waiting jobs (one rank per 30 seconds
queued) and backs refusals off to at most 16 seconds, so an old job is retried
at a steady rate. The shared ledger itself grants or denies on the spot and has
no queue of waiters, so a stream of small claims by other owners can still keep
one large claim waiting.

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `image-tools` the prefix is the scenario id upper-cased with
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

The template ships with `dependencies.resources: {}` — SQLite is
in-process, so no resource is required. Scenarios add resources here
when they need shared infrastructure.

## Schema bootstrap

Schema is owned per-domain. `api/internal/<dom>/schema.sql` declares
each domain's tables and is embedded into the binary via `go:embed`
from `api/internal/<dom>/schema.go::Schema()`. Cross-cutting
infrastructure (postgres extensions, custom types, cross-domain views)
lives in `api/internal/database/system.sql` — empty by default in
SQLite scenarios.

The shared registry at `api/internal/modules/registry.go::AllSchemas()`
collects them in order (system first, then domains alphabetical), and
`apidb.EnsureSchemas(ctx, db, modules.AllSchemas()...)` from
`api-core/database` applies them at startup. The path is idempotent —
all DDL uses `CREATE TABLE IF NOT EXISTS` / `ALTER TABLE … ADD COLUMN
IF NOT EXISTS`, so re-runs on every boot are no-ops.

Adding a column lands in the same diff as the Go struct field, the
repository scan, and the proto wire shape — single location, single
edit. Drops/renames in production data need the brownfield
versioned-migration helpers (`Migrate` / `MigrationProvider` in
`api-core/database`, deferred until the first scenario hits the pain).

See [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#domain-owned-schema)
for the design rationale and [`../internal/SEAMS.md`](../internal/SEAMS.md)
for the per-seam table including `jobs.Schema`, `models.Schema`, and
`database.SystemSchema`.

## CLI config file

The scenario CLI persists per-user configuration to a JSON file.
Resolution order (first match wins):

1. `${<PREFIX>_CONFIG_DIR}/config.json` (the scenario-prefixed env var; see "Scenario-prefixed CLI variables" above)
2. `${XDG_CONFIG_HOME}/vrooli/image-tools/config.json`
3. `~/.vrooli/config/image-tools/config.json`
4. `~/.config/vrooli/image-tools/config.json`

File shape:

```json
{
  "api_base": "http://localhost:15001/api/v1",
  "token": "optional-auth-token"
}
```

The example assumes a service on port 15001. For an installation that needs
a token, set `token` privately before running the second command. The local
home installation uses its existing access settings.

```bash
image-tools configure api_base http://localhost:15001/api/v1
image-tools configure token "$token"
```

## API-base resolution precedence

When the CLI calls the API, the base URL is resolved in this order
(first match wins):

1. `--api-base <url>` flag
2. Scenario-prefixed env vars (above)
3. CLI config file (`api_base` field)
4. Vrooli lifecycle port detection (`vrooli scenario port image-tools API_PORT`)
5. Compile-time default (only set if explicitly configured in `app.go`)

If none of these resolve, the command exits with an actionable error
("API not available — try `--auto-start` or `vrooli scenario start
image-tools`").

## Test/CI configuration

| File | Owns |
|---|---|
| `.vrooli/testing.json` | Test categories — lint, unit, business checks (endpoints, CLI commands), Lighthouse, bundle size |
| `.vrooli/lighthouse.json` | Lighthouse pages, thresholds, Chrome flags |
| `.vrooli/endpoints.json` | API endpoint manifest (path, method, status codes, request/response shapes, CLI mapping) |
| `.github/workflows/test.yml` | CI gate — UI lint + test, Go vet + race + coverage, E2E binary smoke |

These files are read by tooling (`vrooli scenario test`, `test-genie`,
the doc viewer) — keep them in sync with the code they describe.

## Cross-references

- [`QUICKSTART.md`](../QUICKSTART.md) — boot the scenario in 5 minutes
- [`api-endpoints.md`](api-endpoints.md) — endpoint reference
- [`cli-commands.md`](cli-commands.md) — CLI command reference
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for env/port/lifecycle issues
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — why these surfaces exist
