# Persistent-State Compatibility

Status: target design. Supersedes the identity-hash contract described in
`docs/resources/deployment-contract.md` §"Persistent-state contract".

## 1. Problem

The root control plane may keep the previous executable as its rollback image.
Automatic activation is safe only when that previous image can read everything
the candidate writes before activation verifies. The current implementation
answers that question with a single digest:

```
prior.persistent_state_contract_sha256 == candidate.persistent_state_contract_sha256
```

Identity is sufficient, but it is not the question. It produces three classes
of false refusal:

1. **Additive storage changes.** A SQLite migration that adds a column with a
   default is readable by the older binary, but the version stamp moves and the
   digest changes.
2. **Behaviour changes in whole-source owners.** About forty packages are
   hashed completely. An edit to `internal/gocache`, `internal/lifecycle`, or
   `packages/cli-core/cliutil` changes the contract even when no stored byte
   changes.
3. **Build-model noise.** The contract is scanned from a live worktree before
   `go build` compiles it. With several agents editing one worktree, the stamp
   can describe source the binary did not compile. Contract-format changes and
   Go minor releases also differ once for reasons unrelated to data.

The result is a human-only transition that fires on ordinary work and stalls
every agent at once.

## 2. Invariant

For every persisted store:

> the rollback image can read and correctly interpret everything the candidate
> writes before the activation verifies.

Compatibility is **directional** and **per store**. It is not identity.

## 3. Model

Each persisted format family is a `Store`:

```go
type Store struct {
    Name         string
    Write        Version            // format this binary writes
    Reads        []Version          // formats this binary decodes identically
    MigratesFrom Version            // oldest format it upgrades in place
    AdditiveFrom Version            // oldest version whose reader can read Write
    Schemas      map[Version]string // canonical schema digest per known version
    Vocabulary   []string           // stored values a reader must understand
    StatePaths   []string           // files (or glob families) under the runtime home
    ContractOnly bool               // declares a format, owns no bytes
    Discardable  bool               // owns derived bytes that need no recovery
    External     bool               // owns authoritative bytes outside the transition
}
```

`Manifest.Coverage()` is the single classification of what a transition can
restore: declared stores (paths to snapshot), contract-only stores (no bytes),
discardable stores (derived bytes), external stores (authoritative bytes outside
the runtime home), and unmigrated stores (still opaque). The receipt, the
console warning and `vrooli doctor` all read it, so they cannot drift apart.

`ContractOnly` is an explicit claim, not a default. A store whose shapes live
inside another store's files — a scenario CLI contract inside a resource
manifest, the supervisor identity inside the runtime registry database — declares
its format and vocabulary and says it owns no bytes. Without it, "we forgot the
paths" and "there are no paths" would look identical.

`Discardable` is the third kind and the second explicit claim. A cache, a
generated report or a stamp owns bytes but makes no compatibility promise: its
reader treats a missing, corrupt or unknown-version file as a miss and
regenerates. Such a store is never snapshotted and never breaks a rollback. The
claim is reviewed like `ContractOnly`, because it removes the store from the
gate; the descriptor must name the readers that tolerate a miss. Declaring an
authoritative store discardable is itself a breaking change
(`candidate-discards-store`) and needs a transition, so a cache conversion is
reviewed once and then stops forcing transitions for unrelated edits.
`lifecycle-cache` (install digests, shared-package stamps, closure caches and
locks) and `host-facts-cache` (version-stamped host inventory) are the two
current members.

`External` is the fourth kind. The resource control plane's managed-update
ledger and service state live in project trees, user XDG roots and privileged
directories; `host-wireless` journals live under `/var/lib/vrooli`. Those bytes
are authoritative and format-sensitive, so they participate in compatibility
exactly like any other store, but the root transition does not own them and
cannot restore them. Declaring the store external records that boundary instead
of either pretending the bytes live nowhere (`ContractOnly`) or pretending a
forced transition can recover them. `resources` is the first member: its shape
digest now covers the compiled envelopes and the format facts, and its reviewed
vocabulary covers 129 stored values, so an edit to unrelated resource code no
longer forces a transition.

`StatePaths` entries are concrete files where the names are static. When they are
not — one directory per scenario, one record per step — an entry names a family
with a shell glob (`processes/scenarios/*/*.json`). Patterns expand at snapshot
time, match one segment per wildcard, and are rejected if absolute or if any
segment is `..`. The snapshot preserves the home-relative layout, so two matched
files with the same base name cannot collide, and a receipt written before that
layout existed still restores from the base name.

`Reads` and `MigratesFrom` are separate because upgrading is not decoding. A
candidate that upgrades a v16 database is not claiming to interpret v16 bytes
as v17; it is claiming the upgrade preserves what the v16 reader consumed, which
is what `AdditiveFrom` and its downlevel fixture prove.

A `Manifest` is the sorted set of stores compiled into an executable, plus a
digest over that set. Descriptors are generated from compiled types and SQL
DDL and are part of the binary. Nothing is scanned from source at activation
time.

### Compatibility rule

```
compatible(prior, candidate) iff for every candidate store S:

  (a) S is new to the candidate; or
  (b) candidate.write(S) ∈ prior.reads(S); or
  (c) prior.write(S) >= candidate.additiveFrom(S)
      and candidate.write(S) >= prior.write(S); and

  for every version v known to both sides, schema digests match.
```

A store present in `prior` but absent from `candidate` is breaking: a rollback
to the prior may still read it.

Rule (c) is the additive chain. It is a **test-backed claim**, not a runtime
guess:

- `candidate.additiveFrom = N` asserts that a reader of version `N` can read
  every version through `candidate.write`.
- A downlevel test decodes candidate-written fixtures with the `N` reader and
  asserts that every field the `N` reader consumes round-trips unchanged.
- For SQL stores, the `N` query set is executed against the migrated schema.

Anything not covered by (a), (b), or (c) is `breaking` and cannot use automatic
rollback.

### Why shared-version digests matter

Rule (c) allows a reader to consume a newer version, but it must never
reinterpret a version both sides already know. If the candidate changes the
schema recorded for `v` without bumping the version, the digest check fails and
the candidate is unqualified. This catches silent retroactive changes at build
time, not activation time.

### Operator policy: the shared-version gate

The shared-version digest check is the strict reading. By operator policy it is
configurable and **off by default**: `VROOLI_REQUIRE_STATE_CONTRACT_COMPAT` set
to a truthy value restores it. With the gate relaxed, a declared contract change
— a store whose write version bumped, or a same-version digest that moved because
a bundled type changed — installs through the ordinary path instead of refusing.
This matches the architecture's own bias: a compatible edit should install
normally, and the shared-version check exists to make a silent retroactive change
*visible*, not to gate ordinary work on a host whose operator has chosen the
relaxed policy.

Two results stay fail-closed in every configuration, because neither is a
compatibility question:

- an **uncomparable** manifest (a format this image cannot validate), which
  admission must treat as `unknown`; and
- a candidate that **discards an authoritative store**
  (`candidate-discards-store`), which is unrecoverable data loss.

The version bump remains the honest declaration, and the default-off gate does
not excuse its absence: when a bundled type changes, bump the store's write
version, freeze the prior version's digest, add the downlevel fixture when the
change is additive, and re-pin the write-version digest. Three stores had changed
at a shared version and now declare the bump:

| Store | Before | After | Change |
| --- | --- | --- | --- |
| `setup-state` | v1 | v2 (`additive_from 1`) | additive `needs_sudo_requirements` field |
| `installation-inventory` | v2 | v3 | legacy uninstall-plan alias removed (not additive) |
| `agent-catalog-assets` | v1 | v2 | regenerated harness descriptor projection |

## 4. Descriptor generation

A store's descriptor is compiled, not scanned. `stateformat.DescribeTypes` walks
the stored Go types and emits a canonical description of their wire shape:
JSON field names, value kinds, and container element and key kinds. The
description deliberately ignores declaration order, a type's Go name and an
embedded type's name, so moving or renaming a Go declaration cannot force a
state transition, while adding, removing, renaming or retyping a stored field
can.

The digest is therefore a function of the binary's compiled data shapes:

- Behaviour-only changes, comments, formatting and the Go toolchain cannot move
  it. That removes the two false-refusal classes that identity hashing produced.
- SQL stores additionally keep a checked-in canonical DDL snapshot per declared
  version (`schema_history/v<N>.sql`). The write version's snapshot must equal
  the live schema, and a third snapshot fails the test: support exactly N-1.
- Each converted store pins its write-version digest in a constant and asserts
  it in a test. A shape change fails that test until the author either restores
  the shape or bumps the format version, adds the downlevel fixture that earns
  the additive claim, and re-pins.

### Stored vocabulary

A shape digest cannot describe a stored *value*: adding `draining` to a status
column leaves every column identical while making the older reader meet a value
it does not know. `Store.Vocabulary` therefore carries the sorted set of values
the store can write, and the compatibility rule is directional:

```
candidate.Vocabulary ⊆ prior.Vocabulary
```

A reader only has to understand what the writer produces, so dropping a value is
safe and adding one is a transition. An owner builds its vocabulary from its own
constants (`stateformat.CanonicalVocabulary(...)`), so renaming a constant
changes nothing while changing its value moves the vocabulary. A package test
parses the owner's own source and fails when a new string constant is neither in
the vocabulary nor in a reviewed "not stored" list, so silence is not an option.
SQL text and environment-variable names are the usual non-stored exceptions.

SQL stores compose two digests into their version entry:
`stateformat.ComposeDigest(DigestDDL(schema), DigestTypes(payload types))`, so a
column change and a JSON-payload change each move it. `stateformat.CanonicalDDL`
strips comments and layout before hashing, so documenting a schema keeps its
digest while changing a declaration does not.

Per-OS stores are described by the same reflection under build tags, so the gate
compares same-`GOOS`/`GOARCH` binaries.

Conversion is tracked in one place, `versionedStateStores` in
`internal/app/runtime/stateformat.go`. That registry is now the *only*
inventory: the executable builds its manifest by iterating it, so there is no
second, source-derived list to drift from it. Converting an owner adds its store
to that map and its state paths to the forced-transition snapshot; it does not
add a second decision path.

Owners whose stored promise is code rather than records — where resources keep
state, which acquisition values are accepted, how native identity is
recomputed — pin a **frozen source contract** through
`internal/sourcecontract`: the owner's non-test Go source is canonicalised to its
token stream (comments, layout and test files excluded; every declaration and
function body included) and the digest is pinned beside the store, with a test
that recomputes it. A reviewed change re-pins the digest at the same write
version; a breaking one bumps the version. This is strictly stronger than an
enumerated vocabulary, because a changed literal moves the token stream even
when nobody remembered to add it to a list.

The forced-transition receipt records `stores_with_state` and `stores_total`
next to the snapshot, and the console prints the gap when they differ. A forced
transition can only restore the stores that declare paths, so the receipt states
that instead of implying "every declared path" means all state.

What an executable reports as its `persistent_state_contract_sha256` is the
versioned manifest's own digest, not a digest of its source. Two consequences
follow. Compatibility is decided by the directional manifest comparison, so a
compatible edit (a new store, an additive version, a removed stored value)
installs through the ordinary path. And an image that cannot assemble a manifest
reports nothing, so admission treats it as unqualified instead of silently
comparing an empty string.

## 5. Build snapshot

Builds run from an immutable snapshot of the worktree, not the live tree:

- The snapshot is the fingerprint's compiler input set
  (`buildinfo.CompilerInputPaths`): non-test Go sources, the files they embed,
  module files, and the repo contract. Both the live tree and the snapshot are
  therefore fingerprinted over the same paths, so the artifact's build identity
  equals the checkout it came from.
- It is a byte-for-byte directory copy, not a git checkout. Checkout filters
  (`.gitattributes`) can change the bytes a fingerprint hashes, so a checkout
  would silently produce an artifact that does not match the file the live tree
  compiled. The copy also means no temporary index, ref or worktree can be
  leaked or observed.
- The snapshot directory is removed after the binaries are published. What
  remains is the injected fingerprint plus the base commit, which identify the
  moment exactly.

Agents continue editing the shared worktree while the build runs. Ordinary
commits remain the operator's choice; they are not a build boundary.

## 6. Authority proportional to reversibility

Safety and authority are separate questions.

| Level | Condition | Who acts | Controls |
|---|---|---|---|
| 0 | Compatibility proven, reversible | Automatic | none |
| 1 | Unproven but bounded/additive | Automatic | retain prior, notify |
| 2 | Breaking but recoverable | Agent may force | state snapshot, retained prior, receipt, restore on failed verify |
| 3 | Irreversible or external blast radius | Human, asynchronous and queued | never blocks unrelated work |

Rebaseline is level 2, not level 3.

### Force contract

`--force` is not a bypass. It is an explicit downgrade of guarantees and is
valid only when its compensating controls are present and verified:

- a consistent state snapshot (SQLite backup API or tree copy) must succeed;
- the prior binary, watchdog, and unit are retained with the snapshot;
- the receipt records both image digests (serving and candidate), the reason,
  the actor, the snapshot digest,
  reason, and scope;
- automatic rollback is disabled, and an explicit restore path is installed;
- a failed post-activation verify triggers restore;
- scope and time are bounded.

A prepared bundle is bound to its checkout by **path**, not by re-fingerprinting
the live tree at admission. The bundle is an immutable compiler-input snapshot;
re-deriving freshness from the working tree reintroduced exactly the signal this
architecture exists to remove, and on a shared worktree another agent's unrelated
edit would refuse a coherent bundle. Drift is reported, not refused.

A forced transition must record a reason: a receipt that names the actor and the
images but not the justification records the act and omits the part a later
reader needs. If a snapshot cannot be taken, force refuses. That keeps the operation
recoverable by construction.

A forced transition never hands itself back to the ordinary installer. The
caller forced it *because* the ordinary path refused, and the deciding rule
belongs to the *installed* coordinator, which this build cannot evaluate — an
older coordinator is legitimately stricter (it treated a contract-only store's
retirement as breaking, for example). Delegating on the candidate's own
judgement installed through a coordinator that then refused, leaving a half-run
bundle. So `--force` always takes the forced route; only an unforced request
whose manifests are identical reports "no transition needed".

### Standing delegation

Authority comes from the canonical operation/target authorization evaluator,
not a bespoke human-only check. The operator grants once, for example:

- agents may force recoverable root transitions on this host for 30 days;
- agents may force in development, never in production;
- credential and identity operations remain human-only.

Agents then act within the grant. Receipts and asynchronous notices provide
accountability. Human approval remains for level 3 only, and it must not block
work that does not depend on the gated operation.

## 7. Rebaseline collapses into install

When compatibility is proven, there is nothing special to do: stage, verify,
atomic swap, restart the supervisor, verify. Automatic rollback is valid by
construction.

When compatibility is not proven, the operation is the ordinary installer with
rollback disabled and the prior retained. It is a bounded, idempotent
transaction that re-derives its state from the serving image. There is no pause
marker and no authority-mode backfill: enrollment is the only owner of pause
intent, and a `restore` step re-enables what the transition disabled.

## 8. Debt removed

Deleted once the versioned manifest became the only authority:

- **The entire source-contract pipeline.** `internal/statecontract` (owners,
  source inventories, codec stamping, constant/literal inference, manifest
  diffing), `internal/buildinfo/statecontract*.go` (≈9,500 lines of scanners and
  their tests), `PersistentStateBuildFlag` and its four build call sites,
  `statecontract.CodecStamp`, the ~40 package `PersistentState()` declarations,
  `vrooli version --state-manifest`, `coreactivation.ProbeStateManifest` and
  `ExplainStateContractChange`, and `stateformat.Opaque`.
- **The false-transition classes that pipeline produced.** Every non-test Go
  edit under a whole-source owner moved the contract, so an unrelated edit to
  `internal/lifecycle` refused an ordinary install. The manifest now moves only
  when a declared store's shape, version or value set moves, and admission
  decides directionally, so compatible edits install normally.
- **The rebaseline pause marker.** `pause.json`, its schema type and
  `legacyPauseMatches` are gone. Nothing had written the file since pause
  intent moved into enrollment, so `legacyPauseMatches` existed only to read an
  artifact that no longer had a producer. Enrollment is now the sole owner of
  pause intent, and `restore` has no marker to clear.

Still to remove, each blocked by a named live population rather than by the
store model:

- `internal/app/runtime/prepared_rebaseline.go`, `internal/rebaselineprogress`,
  continuation and finishing decisions.
- The Hub decision protocol and `root-rebaseline` service principal. Keep at
  most a thin approval token if remote approval is still wanted.
- `packages/api-core/rootrebaselinedecision` and its Notification Hub
  integration, unless retained as the thin approval token.

No unnamed legacy branch remains: `authority-mode backfill` and the old
contract-format readers went with the Hub mode and the source stamp.

Known limit accepted with the deletion: the old pipeline cross-checked the
native path's packages for durable writers that no owner declared. With no
source inventory there is nothing to compare against, so a brand-new persistence
owner that is never added to `versionedStateStores` is invisible to the
manifest. Registering a store is a review obligation, not a machine-checked
one.

Greenfield rule: support exactly one prior version (N-1). A `legacy` branch
requires a named live population and an expiry, or it fails review.

## 9. Migration

Complete:

1. The engine landed and the runtime registry emitted its descriptor through
   `vrooli version --state-format`, beside the old manifest.
2. Admission preferred the new manifest when both images reported one, and fell
   back to the old identity rule otherwise — the one forced transition that
   crosses the bootstrap.
3. Stores moved one owner at a time. Unmigrated owners were emitted as `opaque`
   identity entries and stayed breaking on change, so safety held throughout.
   All 53 owners are now declared.
4. The build snapshot and the force contract landed.
5. Cutover: the old manifest, the source scanners, the build stamp and every
   `opaque` fallback were deleted in one change. A forced transition installed
   it; the manifest is now the only inventory.

## 10. Non-goals and residuals

- The engine cannot detect a semantic change that preserves type shape and
  skips a version bump. The current hash cannot either. The schema-history
  check makes the omission visible and the downlevel fixture is the guard.
- State snapshots are not a substitute for backup policy; they exist to make a
  single transition recoverable.
- Cross-store transactional consistency is unchanged. Each store is judged on
  its own readability.

## 11. Implementation status

Landed:

- `internal/stateformat`: the store/manifest model, the directional
  compatibility rule, canonical digests. Unit-tested against additive bumps,
  additive chains, migration reach, shared-version rewrites, store
  addition/removal, unknown formats and tampered digests.
- `internal/scenarioruntime`: the runtime registry as a versioned store.
  `schema_history/` freezes the write version's canonical DDL; `Reads` is
  exactly the frozen set; `MigratesFrom` is `Write-1`; `AdditiveFrom` is pinned
  to 16 and earned by `TestRuntimeRegistryAdditiveFromFixture`, which replays
  the v16 column list against v17 data.
- `internal/stateformat` compiled descriptors: `DescribeTypes`/`DigestTypes`
  describe a store's wire shape from its Go types, so a behaviour, comment,
  layout or toolchain change cannot move the contract. Covered by tests for
  field reordering, renames, additions, codec-skipped fields, embedded types,
  containers and recursion.
- `core-activation` is the first converted non-SQL store: its digest comes from
  `Record` and `Enrollment`, it declares the four files its store owns, and its
  digest is pinned so a shape change is a review event. Conversion is tracked by
  `versionedStateStores`.
- `vrooli version --state-format`: emits the manifest to admission without
  touching PATH shims, sessions or host state.
- `internal/coreactivation`: `QualifyRollbackImages` decides compatibility from
  the versioned manifests when both images report one, and falls back to the
  identity rule only when an image cannot report one. `ProbeWorkerIdentity`
  follows the same rule for the retained watchdog: the watchdog's
  `--core-update-capability` response carries its state-format manifest, and a
  watchdog whose legacy identity moved but whose formats are compatible is
  admitted. Before that, an ordinary install that changed only the root left the
  watchdog one contract behind, and the *next* install was refused; the only
  recovery was a forced rebaseline that republished the watchdog. The identity digest is no
  longer part of the metadata every image must carry: on the manifest path it is
  absent and irrelevant, and equal identities cannot override a manifest that
  says the rollback image cannot read the candidate's writes. Build identity and
  the runtime-home layout digest remain mandatory on every path, because they
  govern more than persistent state. Every admission site with both image paths
  uses it.
- Force contract: a transition may be forced by an agent without a grant. The
  compensating controls are the boundary: a per-store state snapshot, the
  retained prior image, a receipt naming the agent session and run, and
  automatic restore on a failed verification. `internal/rootauthority` still
  verifies a `root-state-transition` grant when one is present and records its
  approver; an operator terminal is recorded the same way. The target is
  `root-state:transition/<host>/<runtime-home-without-leading-slash>`.
- Force contract: `vrooli runtime update rebaseline CANDIDATE --force
  --reason=TEXT` (and `make rebaseline-force`) refuses unless the grant
  verifies, every declared store path is snapshotted with SQLite's consistent
  copy, and a receipt is written before any effect. A failed transition
  restores the snapshot; a successful one retains it. Store paths are resolved
  against the runtime home, and a restore stages the restored bytes before
  replacing the file, so a failed copy cannot destroy the file it was meant to
  restore.
- Snapshot integrity: each captured file records its digest and permission
  bits. A restore re-hashes the retained copy and refuses a file that no longer
  matches, naming it, so bit rot in the snapshot cannot replace a working store
  with corrupt bytes while claiming the rollback succeeded. The restored file
  carries the captured mode, not a blanket `0600`. A file two stores declare is
  captured once, so the receipt cannot describe two different moments of one
  file. Capturing a SQLite database waits on `busy_timeout` because the
  transition snapshots the live serving database before it pauses anything.
- Snapshot retention: a forced transition keeps the newest two old snapshots
  plus anything less than an hour old, and prunes older copies before the next
  capture. An unfinished transition disables pruning entirely. Receipts are
  never deleted: they are the durable record, while the snapshot is a copy that
  can be retired once its transition is settled.
- Build snapshot (section 5): `internal/buildsnapshot` copies the compiler
  input set (see `buildinfo.CompilerInputPaths`) into a temporary directory and
  `RunBuild` compiles there. The copy is byte-for-byte, so it cannot introduce a
  `.gitattributes` filter that changes what the fingerprint hashes; it reads the
  checkout and never writes its index, and it is deleted after publishing. The
  artifact's build identity therefore equals the checkout fingerprint that
  produced it, verified by building the real cohort. Snapshot builds pin
  `-buildvcs=false` because Go's VCS discovery would otherwise walk out of the
  temporary directory into whatever repository it finds.

Bootstrap completed 2026-11-18: the operator ran `make rebaseline`, the
candidate `4fc15479` became the serving baseline, and the fixed build
`1b2c20ef` was then activated by an ordinary `make install` because its store
manifest was byte-identical. The identity fallback in `QualifyRollbackImages`
is now unused by any live image and is part of the deletion below.

Operator surface added with the bootstrap: `vrooli doctor` reports
`root_updates`, `root_rebaseline` and `root_supervisor` with the command each
finding needs, and `make rebaseline` finishes an interrupted transition from
its progress record instead of requiring a bundle path. It also reports
`root_bundle_recovery` for an unfinished ordinary install and, when the
installed root CLI no longer reports a qualified identity (a local `go build`
can replace the managed image outside activation), names the newest retained
qualified baseline and the one command that restores it. That state otherwise
surfaces only as a refusal on the next transition, after the serving image is
already unqualified. `internal/clifreshness`
keeps a checkout's CLI from serving an older command surface; it never refresh
in a service context or for long-lived commands, because the supervisor's
identity is its unit's MainPID and the lease it renews must name the installed
build.

Two transitions on 2026-11-18/19 were run by an agent with `--force`, no grant
and no operator terminal. Each built the state snapshot (5 declared files),
wrote the receipt, retained the prior image and completed all eight steps. The
first crossed the Hub store removal (54 -> 53 stores, serving `5855be72`); the
second installed `60685669` after the engine cleanup. The exercises found and
fixed three real defects: `--prepared` was only recognised as the sole trailing
flag, the candidate source-root check rejected the snapshot path, and the
bundle had to be detected from its manifest rather than a flag. Automatic
detection means the operator and agent commands no longer pass `--prepared`.

Landed since the bootstrap: all 53 stores are converted — twenty-one that own
bytes, twenty-eight that declare a contract only, two that hold only derived
data and two that own authoritative bytes outside the root home. Stores that own
bytes: `runtime-registry`, `core-activation`, `capacity`, `host-session`,
`process-records`, `operator-capability`, `host-lighting-intent`,
`root-rebaseline-progress`, `project-setup`, `setup-state`,
`sustain-observations`, `installation-inventory`, `peer-records`,
`watchdog-publication`, `artifact-leases`, `secure-store`, `agent-catalogs`,
`prepared-root-bundle`, `host-watchdog-state`, `companion-state`,
`cloud-target`.

Wildcard state paths let a store declare a family whose member names exist only
at runtime: per-scenario process records, per-project setup markers, per-binary
install sidecars, peer envelopes, artifact leases, companion PIDs. A forced
transition now snapshots 863 files across twenty-one stores instead of five
across two, and the receipt reports `21 of 53` plus `28` contract-only, `2`
discardable and `2` external.
`vrooli doctor` reports the same split as `root_state_coverage`, read from the
installed image's own manifest, so an operator can see how much a forced
transition would restore without starting one.

The Hub decision path is deleted — its handler, tests,
`internal/rootdecision`, `packages/api-core/rootrebaselinedecision`, the
`root-rebaseline-hub-decision` store and the `rebaseline-hub*` targets. The
`--prepared` flag and the progress record's `Mode` field are deleted with it, so
a bundle is detected from its manifest and the record carries no authority. The
prepared transition and `make rebaseline` remain.

Not yet landed:

- Collapsing the two transition entry points. `make rebaseline` now carries the
  only recipe: `FORCE_REASON` decides whether a breaking transition may proceed,
  and `rebaseline-force` is a one-line alias for `rebaseline FORCE_REASON=...`.
  The engine still owns bundle assembly, companion publication after activation,
  and resume. The protocol has already lost its dead parts: the `--prepared` flag is deleted
  (a bundle is detected from its manifest), and the progress record's `Mode`
  field is deleted with the retired Hub mode, along with the authority-mode
  validation and the parameter that threaded it through the failure path. What
  remains is a single transition engine reached by two entry points that differ
  only in authority. This work is cheap to iterate on: `prepared-root-bundle`
  and `root-rebaseline-progress` both have descriptors, so editing the engine no
  longer moves the manifest and no longer forces a transition.
- Splitting `prepared_rebaseline.go` across files is no longer blocked: the
  prepared-bundle boundary tests that pinned its whole-source pattern went with
  the source stamp. The file is still one unit because its ordering is the
  transaction, not because a digest depends on its bytes.
- No owner is `opaque` any more. The last six needed something other than a
  type digest, and each got the truthful one:
  - `resource-storage` and `acquisition` describe a *rule* (where resources keep
    state; which acquisition manifest values are accepted) with no record of
    their own. They declare a frozen **source contract**: `internal/sourcecontract`
    canonicalises the owner's non-test Go source — comments, layout and test
    files do not participate; every declaration and function body does — and
    pins the digest beside the store. A test recomputes it, so an edit fails
    until the author decides whether the change is compatible (re-pin at the
    same version) or breaking (bump the write version). Both are `ContractOnly`:
    they own no bytes.
  - `native-operation-identities` adds that frozen source to its compiled type
    shapes and format facts, because a prior image *recomputes* identity rather
    than merely decoding it, so an algorithm change breaks even when the fields
    do not move. `ContractOnly`.
  - `host-wireless` composes the same three parts and is `External`: its journal
    lives under `/var/lib/vrooli` and its bundles outside the runtime home.
  - `agent-catalog-assets` and `agent-catalogs-asset-policy` derive their digests
    from the harness asset embedded in the binary. One projection covers the
    descriptor fields that select state readers, the other only the
    isolated-home layout; display metadata, icons and aliases are excluded, so a
    rename does not force a transition. Both are `ContractOnly`.

  A frozen source contract is not a new store kind; it is a way to produce the
  digest a `ContractOnly` or `External` store needs when the owner's stored
  promise is code. It is strictly stronger than the enumerated vocabulary it
  replaces: a changed literal moves the token stream even if nobody thought to
  add it to a list.

Converting one is self-contained: add the store to `versionedStateStores`,
derive the digest from its compiled types (and vocabulary) or its frozen source,
pin it, declare its files (or glob families), and add a downlevel fixture before
claiming `AdditiveFrom`.

Converting a store is a decision point: a value list that is too short silently
loosens the gate, so the vocabulary test that parses the owner's own package is
not optional. Those six conversions are the reference recipes — a SQLite store
with a frozen DDL snapshot and a payload-shape digest, a JSON record store with
a compiled-shape digest, an opaque token file with no shape, and a glob family
for per-scenario records.

Named live populations for the remaining legacy branches, with the condition
that retires each:

| Branch | Population | Retires when |
| --- | --- | --- |
| Identity fallback in `QualifyRollbackImages` | The serving image installed before `--state-format` existed | Retired: the bootstrap completed 2026-11-18 |
| `internal/statecontract` source stamp | Opaque stores and the recorded `persistent_state_contract_sha256` fields | Retired 2026-11-19: every store has a versioned descriptor and the recorded digest is the manifest's |
| `legacyPauseMatches` and `pause.json` | Interrupted transitions from builds that wrote a pause marker before pause intent moved into enrollment | Retired 2026-11-19: nothing wrote the file, so the reader had no population |

The notice in the level-2 controls is the durable receipt plus the retained
snapshot; no push notification is sent. The receipt is written before effects
and is the operator-visible record the transition happened.
