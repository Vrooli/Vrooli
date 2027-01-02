# Governed composition and measurable reuse

**Status:** partial implementation; no P0 acceptance is claimed.

## Current owner boundaries

Portal's `portal.do-task` program uses Device Control to execute the selected
browser workflow and replay the saved desktop flow. Its contract
requires immutable workflow and flow revisions, owner receipts, and completion
of the browser step before the desktop step. Program Runtime owns session
admission and orchestration. Device Control owns the browser and desktop
sessions, effects and separate execution receipts. A contract file and a fixture are not evidence that a live
run or real operator reuse occurred.

Task route selection in `api/internal/taskrouting` preserves target, account,
residency, authorization, outcome, capability, and acceptance-check identity.
The route resolver does not execute a task or create a receipt.

## Learning measurement honesty

The browser-only `learningSensors` implementation has been removed from
production. Portal now reports admitted task learning through the durable
`/reports/new` and `/reports/:id` Studio route, backed by actor-scoped SQLite
records and declared Program Runtime and Memory operations. The report retains
producer-derived acceptance/context identity, task/attempt receipt, browser and
desktop execution receipts, evaluator-derived assertion counts, measurements,
baseline/current windows and denominators, reliability, truncation, integrity,
failures, and explicit unknowns. It reconciles an uncertain operation using
the same persisted idempotency key and contract digest.

Focused tests prove source behavior and fake-runtime reconciliation, not live
learning. Program Runtime caller authority, owner receipts, the `portal-usage`
Memory scope and read binding, and a served authenticated report reload remain
unverified. The scope must be provisioned only through the supported
owner-authorized operation. Until that evidence exists, the product marks
measurement and comparison values unknown/unavailable; source class remains
caller-declared and synthetic fixtures are never operator evidence.

## Assistant capture and support claims

`assistantmigration` inventories, exports, reconciles, and reviews only local
Assistant records. It does not import Agent Inbox or App Monitor history. Its
copy-based producer fixture reconciles source/task/context counts, stable
identifiers, and linked evidence; then creates one stable local export and
proves a retry returns the same export without creating another file. The CLI
states that no current owner is contacted. Export rejects destination overlap,
symlinked roots/parents/subtrees,
and hardlinks to any source record before overwriting a target; context capture
rejects traversal and symlinked paths. Rejection regressions compare source
bytes and modes before and after. The original fixture is rechecked unchanged.
This is fixture evidence, not a live owner receipt or permission to migrate an
operator's corpus.

`LocalFileExporter` prepares context bytes without writing, then checks the export
JSON, export directory, and every evidence target before the first output. It publishes
evidence files before the export JSON, using atomic same-directory links, and
attempts to remove files and directories it created if a later write fails.
Conflicting changed payloads return `ErrConflict` without altering a prior
receipt; identical retries keep the receipt. Regressions cover task-file and
task-directory symlinks, unchanged destination/source, successful retry after
removing the symlink, and changed-payload conflict. Path swaps after preflight,
process termination between file publications, and cleanup failures are not
covered by these tests; this local exporter does not claim a multi-file durable
transaction against those conditions. It writes files under owner-named
folders, but does not contact an owner or create an owner receipt. Export files
are marked `operation=local_export` and `owner_contacted=false` and are placed
under `exports/`, separate from task directories.

`docs/operations/DEPLOYMENT.md` marks desktop Linux as a staging candidate,
mobile, managed cloud, and enterprise as deferred, and explicitly requires a
native receipt before claiming a platform row. Windows, macOS, and Wayland
rows remain unclaimed. The current document has no release-ready support claim
for those rows. The Portal claim-check command currently fails closed because
it has no trusted native producer verifier; candidate JSON and artifact hashes
cannot authenticate producer acceptance.

The shared `assistantmigration.CheckSupportClaim` gate and CLI
`assistant-migration claim-check` validate candidate receipt fields and exact
artifact bytes, then fail closed because Portal has no trusted native
producer verifier. Receipt SHA-256 detects field edits but does not
authenticate the producer or run. A fabricated self-hashed receipt cannot
unlock a platform claim. All rows remain unclaimed until a real owner-backed
verification route is available and accepted.

## Evidence

See [producer receipt](../../evidence/completion/2026-11-22-governed-composition/README.md)
for requirement mapping, source fingerprints, exact scoped command results,
and the current proof limits. The receipt supports only code-level producer
behavior for `LEARN-01..05` and copied-fixture behavior for `MIG-01..03`; it
does not close `OT-P0-008`, `OT-P0-009`, or any requirements registry row.
