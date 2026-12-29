# CLI Commands — Data Backup Manager

The scenario CLI is a thin Go wrapper over the API. Every command
calls a single API endpoint and renders the result; there is no
business logic in the CLI. If a command needs to make a decision the
API doesn't expose, the correct fix is to add the API endpoint —
**not** to compute it locally.

The CLI binary is built from `cli/`, installed by `make setup` to
`~/.vrooli/bin/data-backup-manager`, and rebuilt automatically when its
sources change (cli-core's stale-detection rebuilds before any command
that touches the API).

## Source of truth: `cli/manifest.json`

The CLI's command surface (groups, commands, positionals, flags,
RPC bindings, governance metadata) is declared in
[`cli/manifest.json`](../../cli/manifest.json) and validated against
[`.vrooli/schemas/cli-manifest.schema.json`](../../../../.vrooli/schemas/cli-manifest.schema.json)
(schema id `cli-manifest/v1`). The manifest is loaded at startup by
`cliapp.LoadFromManifest`, which:

- builds each domain's `SubcommandGroup` from its manifest group
- wires each command's `binding.method` (e.g. `TargetsService.ListTargets`)
  to a handler registered in the domain's `register.go` bindings map
- fails loudly on missing handlers, dead handlers, or unknown groups

Per-domain tests use `cliapp.RequireProtoServiceCoverage` to assert
that every RPC on the bound proto service either has a manifest command
binding or appears in the manifest's `omitted[]` list with a reason —
adding a new RPC without exposing it as a CLI command (or explicitly
omitting it) fails the test.

The manifest's `governance` block (`effect`, `run_eligible`,
`permissions`, `requires_confirmation`) is consumed by prompt-manager
to derive action certainty automatically; scenarios that adopt the
manifest don't need hand-classified action-safety lists.

`binding.kind` is currently `connect-rpc` only. REST-exception commands
would be appended to the loaded group outside the manifest path in the
domain's `register.go` and documented in the manifest's `omitted[]`
array.

For environment-variable precedence and CLI config-file shape, see
[`configuration.md`](configuration.md).

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start data-backup-manager` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `data-backup-manager status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
data-backup-manager status
data-backup-manager status --json
```

### `data-backup-manager configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
data-backup-manager configure api_base http://localhost:15001/api/v1
data-backup-manager configure token "token-value"
```

Read values back without an argument:

```bash
data-backup-manager configure api_base
```

## Scenario Commands — Backup Management

The CLI serves two audiences: **scenarios** self-register the state
they own (typically at their own lifecycle), and **operators** manage
destinations, plans, runs, and restores. The vocabulary is Target,
Destination, Plan, Run, Restore.

### `data-backup-manager targets ...`

Self-registration and catalog inspection.

```bash
# Scenario self-registration (idempotent upsert, owner+name keyed)
# Scenario self-registration (idempotent upsert, owner+name keyed)
data-backup-manager targets register --owner prompt-manager --name store-teams --kind filesystem --locator store/teams
data-backup-manager targets deregister --owner prompt-manager --name store-teams

# Operator inspection
data-backup-manager targets list
data-backup-manager targets get target-id
```

`--kind` is one of `filesystem`, `sqlite`, `postgres`, `redis`,
`qdrant`, `object-storage`.

### `data-backup-manager destinations ...`

Manage backup destinations (kopia repositories). Encryption is always
on; repository passphrases and S3 access keys come from the credential
authority, never flags or config.

```bash
# --name must be slug-safe (lowercase, digits, hyphens) — it is also the kopia
# repository name. --location is the operator-facing bundle root for filesystem.
# --name is slug-safe; --location is the filesystem bundle root.
data-backup-manager destinations create --name nightly-local --backend filesystem --location /var/backups/nightly --cap-bytes 53687091200
# On a replacement catalog, attach an existing repository from non-secret
# catalog metadata and exact snapshot proof. It connects; it never creates it.
# On a replacement catalog, attach exact existing repository metadata and snapshot proof.
data-backup-manager destinations import-existing --id destination-id --name nightly --backend s3 --location 's3+https://endpoint/bucket/prefix?region=us-east-1' --created-at 2026-01-01T00:00:00Z --snapshot-ids snapshot-id
data-backup-manager destinations list
data-backup-manager destinations get destination-id
data-backup-manager destinations usage destination-id
data-backup-manager destinations update --id destination-id --cap-policy alert-block

# Delete is precise about what it removes:
data-backup-manager destinations delete --id destination-id
data-backup-manager destinations delete --id destination-id --delete-repository true
#   ^ also removes LOCAL kopia metadata/config/cache + credential-authority
#     repository-passphrase and S3 secret refs.
#     The encrypted repository bytes on the backend are NEVER deleted by DBM.

# Read-only drive readiness before creating a filesystem destination.
data-backup-manager destinations readiness --location /media/user/USB --json

# Non-mutating preparation planning. Execution stays separate and guarded.
data-backup-manager destinations prepare-plan --location /media/user/USB --action create-subdir --subdir vrooli-backups --json
data-backup-manager destinations prepare-execute --plan-json '{plan-json}' --confirm 'exact phrase' --dry-run true

# Durable recovery orchestration (start persists only; resume defaults dry-run).
data-backup-manager destinations recovery-start --location /media/user/USB --identity-json '{identity-json}' --plans-json '[{plan-json}]'
data-backup-manager destinations recovery-get journal-id
data-backup-manager destinations recovery-resume journal-id --confirmations-json '{"0":"exact phrase"}' --dry-run true

# For an unmounted or replugged drive, bind the plan to stable identity too.
# On Linux UUID/serial can resolve the current device even without --device.
data-backup-manager destinations prepare-plan --location /media/user/USB --action check-filesystem --device /dev/sda1 --uuid 'filesystem-uuid' --serial 'device-serial' --json
```

For a filesystem backend, `create` builds a self-describing **bundle** at the
bundle root (`location`): `README.txt`, `RECOVERY.txt`,
`vrooli-backup-destination.json`, plus the vanilla kopia repository nested under
`repositories/<slug>.kopia` (shown as `repository_location`). The create output
lists the bundle root, the nested repository path, and the metadata files
written.

A destination is rejected if its path would fall under the storage root
it is meant to protect (separate-root rule), if its name is not slug-safe, or if
the bundle root is already a kopia repository at its root. The cap defaults to
alert + block. For removable drives, run `destinations readiness` first
and prefer the recommended `vrooli-backups` subdirectory instead of a
raw mount root. `prepare-execute` is marked destructive governance and is not
prompt-manager runnable; real non-dry-run execution requires the server-side
plan identity checks and confirmation phrase to pass. Volume recovery is
explicitly split into `unmount`, `check-filesystem`, optional
`repair-filesystem`, and `mount-read-write`. Each step is revalidated by the
control plane, and an unmounted path is never allowed to retarget the host
root volume.

On startup, the manager reconciles legacy destination credential references to
the canonical credential-authority identity (`vrooli/kopia/<name>` plus
`repository-passphrase`). For filesystem bundles it first verifies the
destination manifest identity, then refreshes only the generated manifest and
`RECOVERY.txt`. A read-only destination remains usable for inspection and is
reported as a pending migration; it is retried after the volume is writable.

### `data-backup-manager discovery ...`

Onboarding suggestions, discovered read-only from the local environment.
Use these on a fresh install to see what's worth protecting and where to
back it up, instead of wiring the five nouns by hand.

```bash
# Well-known runtime state worth protecting.
data-backup-manager discovery targets
# Mounted volumes and plugged-in drives to back up to.
data-backup-manager discovery destinations
data-backup-manager discovery dismiss --id suggestion-id
```

There is intentionally **no `accept` command**. Each suggestion prints the
exact values to enable it — accepting one is just the existing
`targets register …` (using the suggestion's owner/name/kind/locator) or
`destinations create …` (using its location, `--backend filesystem`). This
keeps a single source of truth and reuses their validation (separate-root
rule, encryption-on). Suggestions are derived every call and filtered
against the live catalog + dismissals, so once you register/create one it
stops appearing. A destination suggestion flagged `separate-root=UNSAFE`
overlaps protected data and `destinations create` would reject it.

### `data-backup-manager coverage ...`

First-real-backup readiness. Where `discovery` lists raw suggestions, `coverage`
is the decision surface: it composes discovery with the targets/plans/runs/
restores catalogs into one report and bulk-registers the recommended
non-sensitive defaults — so a plan protects *all* known non-regenerable durable
state, not just one self-registered target.

```bash
data-backup-manager coverage report
data-backup-manager coverage accept-defaults --dry-run
data-backup-manager coverage accept-defaults
data-backup-manager coverage review-sensitive
data-backup-manager coverage sensitive-policy
data-backup-manager coverage adopt-sensitive-consent --ask HUB_ASK_ID
data-backup-manager coverage revoke-sensitive-policy
data-backup-manager coverage exclude-sensitive --owner OWNER --name NAME --reason WHY
```

`coverage report` separates sensitive targets from the default-coverage score and
marks them review-only. Reacquirable suggestions show owner recovery commands,
evidence, and byte/age bounds when declared; missing command or evidence is
reported as an incomplete reacquisition proof. A generic `regenerable` flag is
not an executable reacquisition receipt. Credential recovery is reported
independently by `vrooli credentials doctor`; do not register a recorded recovery
bundle as a filesystem target. Restore it through `vrooli credentials recovery restore`.

Sensitive credential/token suggestions are **never** registered through bulk
acceptance. `review-sensitive` raises one batched decision only when the signed
verified-human callback is configured. The callback revalidates the candidate
set, registers only approved targets, records reacquire/exclude dispositions,
and publishes a result notice. Bulk acceptance remains idempotent and reads no
file contents — registration stores locators only. Per-item failures are
reported, never swallowed.

The decision's answers include a **standing rule**: "back up anything that holds
secrets from now on, and tell me what was added". The verified-human answer is
the consent, recorded with who answered, through which identity, when and which
decision (`coverage sensitive-policy` shows it). While it is on, a sweep every
six hours registers new sensitive candidates itself, never one you excluded, and
sends one note per week listing what was added; `review-sensitive` then applies
the rule instead of asking. `revoke-sensitive-policy` ends it (what it added stays
registered) and `exclude-sensitive` keeps one item out. `adopt-sensitive-consent`
records the operator's own free-text answer on a review as that consent (verified
with the Hub, kept verbatim, `grant_basis` free_text). Without a recorded
consent nothing sensitive is ever added. The decision also offers group-level
answers (for example everything except host settings); per-item exceptions stay
available through Other.

### `data-backup-manager plans ...`

Bind targets to destinations with a schedule and retention.

```bash
data-backup-manager plans create --name nightly --targets target-id --destinations destination-id --schedule "24h" --keep-latest 7
# Membership by rule: every registered target (minus exclusions), evaluated on every read
data-backup-manager plans create --name declared-targets --target-selector registered --destinations destination-id --schedule "24h"
data-backup-manager plans update --id plan-id --excluded-target-ids target-id,target-id
data-backup-manager plans list
data-backup-manager plans get plan-id
data-backup-manager plans update --id plan-id --keep-latest 7
data-backup-manager plans delete --id plan-id
```

`plans update` is a partial update: flags you omit keep the plan's current
values (pass `--recovery-drill-schedule ""` or `--enabled false` to clear or
disable explicitly).

Plan creation defaults to enabled. An empty schedule creates a manual-only plan
that the scheduler will not run; use `plans update --enabled false` when the
plan itself must be disabled. The create command does not accept `--enabled`:
the API's proto3 contract cannot distinguish an omitted `false` from an explicit
request to create a disabled plan.

`--keep-latest N` keeps at most N snapshots per target and destination. Each
run sets that bound on the exact kopia source the snapshot was recorded under
(every GFS bucket at 0, so the repository's global hourly/daily/... policy
cannot keep more), expires older snapshots immediately, and marks the run
`partial_failed` with a `retention_failed:` outcome warning if the source still
holds more than N. Kopia's own auto-maintenance (owned by the repository's
creating `user@host`) then frees the unreferenced blobs; space returns after
two full maintenance cycles because kopia keeps a safety delay before deleting.

A target may be bound to several plans (e.g. daily-to-local and
weekly-to-offsite).

Use `--protection-tier critical-primary|critical-secondary` only with targets
explicitly approved as critical. `--recovery-drill-schedule 168h` enables the
durable automated recovery-drill policy for the plan.

### `data-backup-manager drills ...`

Recovery drills select the latest successful snapshot and run the existing
scratch-only verified restore. Results persist across restarts.

```bash
data-backup-manager drills preview --plan plan-id
data-backup-manager drills run --plan plan-id --idempotency-key stable-key
data-backup-manager drills get drill-id
data-backup-manager drills list --plan plan-id
data-backup-manager drills retire drill-id --reason "orphaned plan reference"
```

Retirement is limited to completed drills. It records the retirement time and
reason without deleting the row or changing the original result, snapshot,
restore link, or notification receipt. Retired drills remain available through
`get` and `list` as durable evidence.

**Coverage guard.** `plans create` / `plans update` are blocked
(`failed_precondition`) while any non-sensitive recommended target is still
unregistered, so a plan cannot silently omit default coverage. Run
`coverage accept-defaults` first, or pass `--allow-incomplete-coverage` to
proceed deliberately with a narrow plan. Sensitive unregistered suggestions warn
but never block.

### `data-backup-manager runs ...`

Trigger and inspect plan executions.

```bash
data-backup-manager runs trigger --plan plan-id
data-backup-manager runs list
data-backup-manager runs get run-id
data-backup-manager runs status
data-backup-manager runs browse --destination destination-id --snapshot snapshot-id
```

### `data-backup-manager restores ...`

Restore a target, or verify it can be restored.

```bash
# Verify (test-restore to scratch + checksum) — the gate before removing data from git
data-backup-manager restores verify --target target-id --destination destination-id --snapshot snapshot-id

# Restore to a chosen location
data-backup-manager restores restore --target target-id --destination destination-id --snapshot snapshot-id --location /restore/store-teams
data-backup-manager restores list
```

### `data-backup-manager kept ...`

One copy of one folder for some days. Apps use it for files of a computer that
goes away.

| Command | Does |
|---|---|
| `kept check` | Say whether a folder of a size could be kept now |
| `kept keep` | Keep a folder, 30 days unless told otherwise |
| `kept get`, `kept list` | State, last day and digest |
| `kept restore`, `kept get-restore` | Put a copy into a new folder, and see how it goes |
| `kept let-go` | Delete a copy before its day |

### Audit a snapshot (generic inventory proof)

```bash
# Restore to scratch + capture live + compare by generic inventory.
# --no-content-hash / --no-sqlite-checks trade proof strength for speed on huge trees.
data-backup-manager audits run --target target-id --destination destination-id --snapshot snapshot-id

data-backup-manager audits get audit-id
data-backup-manager audits list --target target-id
```

The audit prints an operator verdict (PASSED / DIFF / DIFF-drift / FAILED),
the generic mismatches, and the live-vs-snapshot inventory evidence. It is
scenario-agnostic and read-only on the live target.

### Gated backup proof

Run the disposable canary proof when you need operational evidence that the
installed manager can back up, verify, restore, and byte-compare a filesystem
target through the public CLI:

```bash
DBM_E2E_BACKUP=1 ./scripts/prove-backup-restore.sh
```

## Output contracts

Every scenario command should render through one of three human
contracts. Proto-backed commands should use `cliapp.RenderProtoList`
or `cliapp.RenderProtoMutation`: human consumers see the report, while
`--json` consumers receive the proto JSON response shape.

| Contract | Used by | Structure |
|---|---|---|
| **Operational** | `status`, `health`, `audit`, `validate`, `doctor` | Status → Triage → Next Steps |
| **Data Retrieval** | `list`, `get`, `view`, `search` | Summary → Results → Retrieval Hints |
| **Mutation** | `create`, `update`, `delete`, `start`, `stop` | Result → What Changed → Next Command |

For commands that aggregate multiple API calls or produce a
non-proto report, use the `RunContext` render helpers directly
(`ctx.RenderList`, `ctx.RenderMutation`, or the operational report
helpers).

## Adding a new command

For a new domain, copy the closest existing command group first, then
replace the service binding and handlers once the new API endpoint is
green.

For a command inside an existing domain:

1. If the command needs a new API endpoint (RPC), add it first per
   [`api-endpoints.md`](api-endpoints.md#adding-a-new-endpoint). The
   manifest's coverage test will fail otherwise on the next CLI build.
2. Add a command entry to the matching group in
   [`cli/manifest.json`](../../cli/manifest.json): `name`, optional
   `description`, `positionals` / `flags`, the `binding` (service +
   method), and the `governance` block (`effect`, `run_eligible`,
   `permissions`, optional `requires_confirmation`). The schema in
   `.vrooli/schemas/cli-manifest.schema.json` is authoritative.
3. Implement the handler in `cli/domains/<domain>/handlers.go` (or a
   focused sibling file) with signature
   `func(ctx cliapp.RunContext) error`. Read values with
   `ctx.Flag(...)`, `ctx.BoolFlag(...)`, `ctx.Positional(...)`, and
   `ctx.JSON()`.
4. Add the handler to the bindings map in
   `cli/domains/<domain>/register.go` keyed by `"<Service>.<Method>"`
   so `cliapp.LoadFromManifest` can wire it. Missing handler or
   dead handler both fail at startup.
5. Handler implementation should:
   - Construct generated Connect clients with
     `cliapp.NewConnectHTTPClient(core)` for proto-typed operations.
   - Use `cliapp.UploadFile` only for documented multipart REST
     exceptions (append those outside the manifest path in
     `register.go` and document them in the manifest's `omitted[]`).
   - Render proto-backed responses with `cliapp.RenderProtoList` or
     `cliapp.RenderProtoMutation`.
6. Add endpoint metadata in the API handler module and add a matching
   row to `api/cmd/gen-endpoints/cli_commands_seed.json`. Then run
   `make endpoints`; do not edit [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json)
   by hand.
7. Add a row to this document.
8. Add a handler test in
   `cli/domains/<domain>/handlers_test.go` using `clitest.NewTestApp`
   + `clitest.NewAPIServer` + `clitest.CaptureStdout` (see
   [`../internal/TESTING.md`](../internal/TESTING.md)). Driving the
   handler via `cliapp.NewTestRunContextFromArgs` against the manifest's
   schema gives the closest parity with the dispatched path.

## Command structure principles

- **Subcommand groups** (`targets list`, `plans create`) over flat
  verbs (`list-targets`, `create-plan`). Discoverability via `--help`
  is the goal.
- **Positional for required, flags for optional.** `targets get <id>`
  not `targets get --id <id>`.
- **One command per API endpoint.** If you find yourself making two
  endpoint calls, the API is missing a use-case.
- **Error messages must be actionable.** "API unreachable" is bad;
  "API unreachable at http://localhost:15001 — try `--auto-start` or
  `vrooli scenario start data-backup-manager`" is good.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) — CLI architecture
