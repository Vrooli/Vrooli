# Data — Vrooli Bridge

This document is the canonical data ownership and storage map for the
scenario. Update it when domains add tables, files, blobs, external
records, retention rules, migrations, imports, or exports.


Use this document to answer:

- What data does the scenario persist?
- Which domain owns each data shape?
- Where is the source of truth?
- What is the retention/deletion story?
- How are schema changes handled?

## Storage Overview

The template default is embedded SQLite through `modernc.org/sqlite`.
The database path is resolved from the scenario id by `api-core/storage`, and
the API applies schemas on startup through `api-core/database`.

External storage resources should be introduced only when a real
domain needs them. Document those decisions in
[`INTEGRATIONS.md`](INTEGRATIONS.md) before editing
`.vrooli/service.json`.

## Data Ownership

Each domain owns its own tables and is the source of truth for its data.
The `health` domain owns no product data — it only probes configured
database reachability. As you build real domains, add a row per data
shape they persist: name it, name the owning domain, the storage backend,
the schema file that is the source of truth, the retention rule, and any
remarks. Keep blob/opaque bytes outside proto payloads, behind a seam
such as BlobStore.

Control-plane metadata lives in SQLite via `api-core/storage`. The inbound
distribution path remains metadata-only in the control plane: build artifacts
move through device-sync-hub, Bridge stores only their delivery reference and
placement metadata, and the signed target instruction tells the node agent to
pull and atomically write the bytes at the requested destination path. Typed
outputs produced by an authenticated run are the deliberate exception: bridge stores
their bounded bytes in the artifacts domain, keyed by run and name, so an
owner can retrieve plan evidence without reading a node-local path. The audit
trail is routed to workspace-sandbox, not a bespoke local table.

| Data | Owning Domain | Storage | Source Of Truth | Retention | Notes |
|---|---|---|---|---|---|
| Node records | registry | SQLite | `api/internal/registry/schema.sql` | Until revoked | `scopes` grants execution rights. `*` gives full control. An empty list grants none. `limited_at` records when Bridge first observed the current owner-side limit, which may be the upgrade date for older nodes. |
| Pairing codes | pairing | SQLite | `api/internal/pairing/schema.sql` | Single-use, short TTL | Out-of-band bootstrap; expire/burn on redeem. |
| Node credentials | pairing | SQLite (public key only) | `api/internal/pairing/schema.sql` | Until node revoked | Ed25519 public key for verification; the private key never leaves the node. `machine_id` is what the computer says about itself, never proof. |
| Questions for a higher level | access | SQLite, at the asking side | `api/internal/access/schema.sql` | Kept; an open one ends after 7 days | One open question for each node and level. |
| Questions received, and the limit of this node | access | Files in the agent's state folder, `access/` | `packages/platform-go/nodestate/access.go` | A question until its answer is home; the limit until a person there lifts it | `limit.json` names the level, who set it, and when. No file means no limit; one that cannot be read means look only. |
| Presence + health | presence | In-memory (optionally Redis) | live channel state | Ephemeral | Not persisted; rebuilt on reconnect. |
| Run records | runs | SQLite | `api/internal/runs/schema.sql` | Configurable policy | Durable server-owned run state; survives disconnect. |
| Run logs / artifact refs | runs | SQLite (refs); bytes via device-sync-hub | `api/internal/runs/schema.sql` | Configurable policy | Bytes stay out of the control-plane store. |
| Provisioning ops + version history | provisioning | SQLite | `api/internal/provision/schema.sql` | Retained for drift/rollback | Per-node revision history. |
| Gate runs + per-OS verdicts | gate | SQLite | `api/internal/gate/schema.sql` | Configurable policy | Aggregated cross-OS results. |
| Folder transfers | artifacts | SQLite (state); file index and unfinished pieces on disk | `api/internal/artifacts/schema.sql` (`folder_transfers`) | The index goes when a transfer settles | A folder is staged beside its destination as `.vrooli-incoming-<id>` and renamed into place once every file was read back. A folder it replaces waits beside it as `replaced-<id>` until then. Bridge keeps no copy of the files. |
| Audit records | audit | workspace-sandbox (append-only) | workspace-sandbox | Immutable | Every dispatch + provisioning op; not a local mutable table. |
| Machine intent + locators | machines | SQLite | `api/internal/machines/schema.sql` | Until archive/removal policy completes | Stable UUID and ordered normalized locators; no copied Node, Presence, or capability facts. |
| Machine Node lineage | machines | SQLite | `api/internal/machines/schema.sql` | Immutable until exceptional purge | At most one current Node per Machine; re-pair appends lineage and supersedes/revokes the prior Node. |
| Enrollment attempts + checkpoints | enrollment | SQLite | `api/internal/onboard/schema.sql` | Immutable history until exceptional purge | Input snapshots, correlation IDs, typed checkpoints, diagnostics, retry lineage, and reconciliation state. No passwords, pairing codes, or private keys. |
| SSH private material / host trust | trust store | Filesystem secret store | machine trust-store adapter | Rotated/revoked by lifecycle policy | Per-Machine private key material stays outside SQLite/API/logs. SQLite holds only opaque references and public fingerprints. |

## Schema Map

Each domain's schema file lives beside the code that interprets it. The
`system schema` is the only cross-cutting, non-domain table set.

| Table/File/Object | Owner | Defined In | Used By |
|---|---|---|---|
| `nodes` | registry | `api/internal/registry/schema.sql` | registry repository/service/handlers |
| `pairing_codes`, `node_credentials` | pairing | `api/internal/pairing/schema.sql` | pairing + auth |
| `access_asks` | access | `api/internal/access/schema.sql` | access service |
| `runs`, `run_logs` | runs | `api/internal/runs/schema.sql` | runs repository/service/handlers |
| `onboarding_ops`, `onboarding_step_events` | onboard | `api/internal/onboard/schema.sql` | onboarding status, history and recovery |
| `provisioning_ops`, `node_versions` | provisioning | `api/internal/provision/schema.sql` | provisioning service |
| `gate_runs`, `gate_verdicts` | gate | `api/internal/gate/schema.sql` | gate service |
| system schema | infrastructure | `api/internal/database/system.sql` | API boot and cross-cutting DB setup |
| `machines`, `machine_locators`, `machine_node_lineage`, migration review | machines | `api/internal/machines/schema.sql` | machines service and composed projections |
| `enrollment_attempts`, checkpoints, reconciliations | enrollment | `api/internal/enrollment/schema.sql` | enrollment service and pairing recovery |

## Migrations And Compatibility

The generated template uses idempotent schema bootstrap. Domain schema
files should use `CREATE TABLE IF NOT EXISTS` and live beside the code
that interprets them.

For production data migrations that need column drops, renames, or data
backfills, add a scenario-specific migration plan here and update
[`../internal/DECISIONS.md`](../internal/DECISIONS.md) with the tradeoff.

A working-tree shipment is sent from a copy of the checkout in the cache class
(`checkout/<n>`). It is made again at any time and needs no backup.

For a working-tree shipment, Bridge stores the base commit in
`onboarding_ops.base_revision` when it creates the operation. Once the transfer
succeeds, it records the full content digest in `working_tree_digest`.
The `<commit>+dirty` label alone cannot identify the files sent. Get and List
read both fields from SQLite, including after a restart. Pinned operations
use `target_revision` and leave the two shipment fields empty.

On startup, `api/internal/onboard/migrations.go` adds each missing column
before the schema check. Both default to an empty string. Historical operations
and their events survive the migration. An empty digest means the operation
has no recorded shipment digest. Bridge never reconstructs it from the current
checkout or the display label.

Machine migration is forward-only, idempotent, and preserves historic IDs and
audit rows. It can automatically link only records with durable pairing
correlation. All other candidate relationships remain in an explicit
`needs_review` state with provenance and confidence; hostname, IP, username,
and display-name matching are forbidden adoption rules.

## Machine Ownership Matrix

| Fact | Sole owner | Allowed projection | Forbidden duplicate |
|---|---|---|---|
| Operator intent, locators, lifecycle, desired policy | machines | enrollment/API/CLI/UI reads | Registry Node fields or Presence snapshot on Machine rows |
| Attempt state, checkpoints, retry/reconciliation history | enrollment | Machine detail/history | mutable Machine lifecycle or Registry Node state |
| Paired identity and approved scopes | registry | Machine lineage/detail | Machine approval or attempt-scoped authorization |
| Live reachability and health | presence | composed readiness | persisted Machine/attempt health copy |
| SSH private key and known-host material | trust store | opaque ref + public fingerprint | SQLite/API/log/private-key field |
| Workload identity/lifecycle | owning external scenario | typed `WorkloadReference` only | Bridge-owned workload truth |

## Import / Export

| Path | Format | Owner | Status |
|---|---|---|---|
| None yet. | n/a | n/a | Add when product requirements include import/export. |

## Retention And Deletion

| Data | Delete Trigger | Retention Rule | Current Gap |
|---|---|---|---|
| Node record + credentials | Node revocation | Until revoked; credentials destroyed atomically on revoke | Revocation semantics defined at implementation. |
| Pairing code | Redeem or TTL expiry | Single-use, short TTL | — |
| Run records + logs | Configurable retention policy | Kept long enough to read verdicts/logs, then pruned | Default policy to be set at implementation. |
| Audit records | Never (append-only) | Immutable; retained for traceability | Lives in workspace-sandbox. |

## Privacy Notes

## Interactive Desktop State

Interactive desktop state is ephemeral session metadata, not a recording
store. Bridge may retain the following bounded fields for the lifetime of a
session and its audit receipt: `session_id`, node/device identity, selected
display identifier, controller/viewer role, lease epoch, ICE/relay mode,
readiness state, timestamps, revocation reason, and terminal outcome. Bridge
must never persist video frames, pointer traces, keystroke streams, clipboard
contents, private keys, SDP credentials, or Screen Recording/Accessibility
permission material. Device Control owns the session state; Bridge owns only
the transport projection needed to route and revoke it.

| Interactive data | Owner | Bridge treatment | Retention |
|---|---|---|---|
| Session/lease metadata | Device Control | Typed projection and audit-safe receipt | Ephemeral plus bounded outcome |
| WebRTC signaling/ICE | Bridge transport | Relayed transiently; never durable | Session only |
| Video/audio frames | Device Control companion | Never stored by Bridge | In flight only |
| Raw input and semantic actions | Device Control | Admission/revocation metadata only | In flight; no key log |
| Clipboard text | Device Control/operator | Explicit, transient, redacted from logs | In flight unless operator-owned history explicitly added |

Bridge stores **operational metadata about the owner's own machines** — node identities, OS/arch/revision, reachable endpoints, permission scopes, command/job history, and an immutable audit trail. It stores no third-party personal data. Three areas warrant care and are detailed in [`../internal/SECURITY.md`](../internal/SECURITY.md): (1) **node credentials** are mutual-auth secret material and are hashed at rest; (2) **distributed artifacts** remain references because device-sync-hub owns their bytes; (3) **produced run artifacts** can contain whatever the executed command emitted, so their bounded bytes inherit the sensitivity of the scenario under test and are owner-gated by run identity.

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — data ownership by domain
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — external resources and scenarios
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — privacy/security posture
