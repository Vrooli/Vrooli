# Problems / Risks

## Work ladder — VPS delivery certification execution, 2026-09-09

- Rung: W1 (obligations declared, evidence attaching per phase).
- Evidence: PRD operational targets OT-P0-007..017 and requirement modules 10–18 declare the launch contract; `business-health validate scenario scenario-to-cloud` passes. Package-lane certification receipts exist for RUN, REACH, RELEASE (via P10 tests), DATA, SECRET, EDGE and GOV families under `certification/evidence/`; `api/certification` reports `not_ready` (158 missing, 55 stale, 53 unavailable of 266 required cells; `certification-report-2026-09-09-final.json`) because every QEMU, real-VPS, relay, Device Control-UI, independent-review and soak lane is pending external inputs.
- Blocker: no disposable VPS, delegated DNS zone, QEMU host tools, independent reviewer or soak window is available (plan-artifacts `ledgers/external-inputs.md` EXT-01..11). The only enrolled cloud target is the production LPBS host and is never used as a fixture.
- Measured: 2026-09-09.

### 2026-12-09 owner-claim and dependency-gate follow-up

- Rung: W1 remains valid after correcting the false-green `STC-P0-025` claim (`complete`/`implemented` to `in_progress`/`planned`); business-health validation and the business Test Genie phase pass with zero unproven claims. No manual target-repair attestation was fabricated.
- W3 evidence: comprehensive Test Genie run `20261209-173727-d516ab9c` fails at multiple owner gates. The focused unit run `20261209-175339-ebb7e927` was a cache hit on `20261209-174932-d0c1475a`, despite dependency manifests in the cross-scenario LPBS and ai-gateway modules changing afterward; Test Genie therefore did not execute fresh code. A direct compile-only check of `scenarios/ai-gateway/api/handlers/routing` passes after owner-managed SDA reconciliation, while S2C and ai-gateway dependency checks converge.
- Debt: Test Genie phase identity does not capture this cross-scenario module dependency, allowing a stale failed verdict to be reused. Keep unit execution unresolved until the owner can force a fresh run or the cache input model includes imported scenario modules. Do not count the cache hit as regression proof.
- Other unresolved W3 findings from the comprehensive run include 143 duplicate unowned-domain architecture errors, proto/CLI exposure mismatches, workflow viewport/timeout findings, security advisories, and blocked target-receipt health. The production profile reader denied inventory access, so target identity and installed schema remain unknown. No cloud target was read or changed.

## Current certification profile — 2026-11-15

The September report above is historical and counted the pre-ground matrix as 266 case/lane cells. The current matrix revision `cloud-launch-v2-two-grounds` keeps those 266 obligations and explicitly requires each on both target grounds: **532 case/lane/ground verdicts**. Schema-v1 receipts remain readable as historical evidence but cannot satisfy the new profile. Schema-v2 passes bind the release, configuration and closure digests, proving-ground identity, machine generation, validation receipt, exact matrix requirement refs, at least one operation ref, artifacts and non-empty assertions. The QEMU and Bridge-fenced real-VPS qualification programs now read fresh target-owned operation receipts; they still leave matrix cells pending until owner assertions exist. Current readiness is still not ready: QEMU and disposable VPS resources/images are not provisioned and no current target-ground receipts exist yet.

## Open Issues

- **Remaining SSH-era surfaces**: the executor runs every effect as typed argv through `api/reach`; the preflight disk routes and their CLI/UI consumers are retired, while the remaining transport, repair, and error-classifier work stays tracked in deletion-ledger rows DL-02/DL-03/DL-08.
- **Pre-enrollment egress check**: preflight cannot observe outbound reachability through the read-only observation set before a host is enrolled; the check reports `warn` and `host.prepare` surfaces a blocked egress at apply time.
- **Legacy data bindings**: the production deployment's mutable directories are only inventoried (`cloud-target data inventory`); mapping them to declared `persistent_data` bindings has not been executed.
- **Operator console**: the console, plan review and durable operation view shipped (phase 19); the independent operator walkthrough (EXT-08) and a real Device Control run are still pending.
- **Governance**: cloud → Deployment Manager calls need a service bearer for the `scenario-to-cloud` principal; Deployment Manager now independently verifies Ed25519 receipt signatures, while publication remains fail-closed until a qualification lane drives the ramp Driver.
- **Production TLS renewal**: the live edge observation on vrooli.com reports `renewal_failed` (tls-alpn challenge) while the certificate is valid until 2026-12-07.
- **A Caddy reload cuts open requests (2026-12-25)**: applying a route reloads the shared Caddy, and requests open at that moment can fail for the visitor, for every website on the computer. Measured in a closed box with 20 visitors at a time and 40 reloads: Caddy 2.11.9 cut 41 of 1,149 requests, 2.6.2 (the version Ubuntu 24.04 installs) cut 1 of 1,045. No failed order was stored, so repeating one was safe there. Every release that applies a route has this cost; it is not repaired. Caddy's `shutdown_delay` and the kernel's `tcp_migrate_req` were tried and did not help.
- **A name with an IPv6 record is asked at one address only (2026-12-25)**: the check of who answers under a public name (`api/apphealth/answer.go`) connects like any program, over IPv6 or IPv4. If the other record leads to another server, some visitors get another website and this check passes. The edge observation compares both kinds of records with the target, and preflight warns; the health report's DNS check (`api/dns/evaluate.go`) is content when one address matches. A repair asks every address, and must not count an IPv6 address that doesn't answer as broken, because browsers then use IPv4.
- **Scope governance**: `cli/manifest.json` now declares the scenario scopes; destructive verbs (`deployment apply|rollback`, `recovery-points restore`) are run-eligible only with confirmation under `scenario-to-cloud:destructive`, so a governed program applying against a fixture needs a session grant.
- **Browser-automation dependency**: UI smoke and browser journeys require device-control; only observer API cases are registered today.
- **CLI reference catalog**: the manifest and generated command reference contain the recovery, edge, credential and inspection leaf commands, but the current CLI Health catalog does not expose all of them. Its validator reports `unknown_command` for those current paths, and a scenario-scoped reindex is denied because the search control plane is unavailable. The generated examples now quote required placeholders; rerun the docs phase after the owner restores reindex authority.

## Resolved in current execution

- **Governed LPBS activation contract (2026-09-16)**: a production redeploy
  initially failed for three independent contract gaps: the remote lifecycle
  inherited the checkout's dynamic port ranges instead of the release's fixed
  ports, the minimal release omitted the `templates/` source-root marker used
  by credential validation, and production API startup required
  `CONSUMER_AUTH_KEY_ID` without a declared value. The activation environment
  now pins `VROOLI_SOURCE_ROOT` to the staged release, bundles
  `templates/.keep`, and LPBS declares the versioned consumer key ID. Regression
  tests cover the source-root environment and bundle marker. Governed
  operation `da57c47d-f3fc-4d63-afcc-7663928ac2a5` completed all 13 steps;
  public health, landing routes, and Linux/macOS/Windows update feeds returned
  200 after activation.

- **False disk-capacity refusal (2026-09-16)**: preflight previously treated a
  fixed 5 GiB floor and the analyzer's low-confidence PostgreSQL 8 GiB
  persistent-footprint estimate as the free space needed for every release.
  It now calculates a transaction budget from the built archive (three archive
  copies plus 256 MiB staging headroom), keeps analyzer disk data advisory,
  and re-runs after typed cleanup. Focused preflight/deployment regressions
  pass, and LPBS redeployed successfully with approximately 4.3 GiB free.

- **Health call cost (2026-09-11)**: the health path now compares the declared
  scenario version and defers the full local bundle fingerprint to the explicit
  release-freshness workflow; the version-only regression proves it does not
  hash the local bundle on interactive health calls.

## Deferred (explicitly out of scope for the certification plan)

- Delta uploads, managed-service swaps, bastion hosts, Kubernetes/multi-region, billing and mobile packaging.

## Preserved visual sources

Historical HTML and editable canvas sources live beneath the protected
control-plane runtime home (`~/.vrooli` for the invoking user).
These are dated evidence or design supplements; this relocation does not
change plan status or establish release readiness.

- `plan-artifacts/docs-html-progress-20260908/scenarios/scenario-to-cloud/docs/internal/cloud-readiness-2026-09-07.html`

The originating installation must retain these artifacts with its durable backups.
Exact originals and SHA-256 hashes are in `backups/docs-html-progress-20260908/manifest.json`.

## Deployment performance Measures — deferred work (2026-12-29)

- **Substrate coverage debt (pre-existing)**: `measures-health validate scenario
  scenario-to-cloud` reports status=passed (0 errors) with 9
  `measures.undeclared-substrate` WARNINGs for other persisted entities
  (`cloud_credential_bindings`, `cloud_credential_rotations`, `cloud_instances`,
  `cloud_operations`, `cloud_publications`, `cloud_recovery_operations`,
  `cloud_recovery_points`, `cloud_restore_receipts`, `deployment_investigations`).
  These are not waived: each may hold historical/countable value, so waiving
  them would be suppression. The deployment timing domain (`deployments`) is
  covered by the `performance` group.
- **Behavioral probe unverified against the running build**: the `/measures`
  serve endpoint is wired in `api/main.go`, but the running API was started
  before this change, so `POST /measures/execute` returns 404 and the
  measures-health probe skips (honest "unverified", not a pass). A scenario
  restart re-verifies it; the endpoint shape is proved locally by
  `performance.TestRegistry_HTTPEndpoint`.
- **Fallback architecture**: scenario-to-cloud has no
  `packages/proto/schemas/scenario-to-cloud/v1/domain/` folder, so the
  `deployment` domain is declared through the manifest `measures.domains[]`
  fallback and carries the standing `measures.architecture-fallback` advisory.
  Adopting screaming architecture would let the domain derive automatically.
- **First-run history**: the deployment history (prior runs) begins from the
  first operation completed after this change; older runs predate the derived
  timing and are not backfilled (the operation rows are durable, so a backfill
  is possible if the history is ever needed).
