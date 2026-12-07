# Source distribution integration contract

Git Control Tower exposes read-only source distribution evidence and implements
a human-authorized local scenario-mirror operation. GCT does not own source
closure, recipes, artifacts, policy, or verification. The authoritative source owner is the
`scenario-to-repository` source-ramp. GCT owns the target repository mutation
because it owns repository identity, mutation authorization, and local worktree
operations.

## Ownership map

| Concern | Authoritative owner | GCT responsibility |
| --- | --- | --- |
| Source closure and dependency obligations | `scenario-to-repository` | Render the returned closure and unresolved/runtime obligations. |
| Recipe and policy identity | `scenario-to-repository` | Render `recipe_digest` and `policy_digest`; do not reinterpret policy. |
| Deterministic artifact bytes | `scenario-to-repository` | Render `artifact_id` and `artifact_digest`; never assemble or cache a second artifact. |
| Verification receipt | `scenario-to-repository` | Render the receipt and verification status. |
| Deployment Manager decision | Deployment Manager / source-ramp handoff | Render the decision/reference, including an explicit unknown or pending value. |
| Destination selection, exact preview, local file application, and read-back | Git Control Tower | Bind to the target repository/worktree, destination prefix, reviewed preimage, one-time human intent, and read-back receipt. Never stage or commit automatically. |
| Destination receipt and source/destination drift record | `scenario-to-repository` | GCT sends the exact read-back receipt after application; source-ramp records it without applying files or inferring external publication. |
| Source/destination drift | `scenario-to-repository` | Render the drift state and recommended review actions. |
| Git history, host, credential, remote, or external publication writes | No mirror authority | Mirror application writes only reviewed source files into the selected local target worktree; it does not invoke Git. |

The typed source-ramp contract is
`packages/proto/schemas/scenario-to-repository/v1/source/source.proto`.
GCT consumes its Connect read methods through the same-origin typed
`SourceDistributionService` projection (`ListDistributions` and
`GetDistributionDetails`). The detail method preserves the source-ramp's four
separate reads: distribution, contents, publication handoff, and drift.
List accepts context/scenario filters, defaults to 50 candidates, and caps the
request at 200.

The current `repository_context` and `scenario` request values are filters/context
only; they do not change source-ramp authority or create a new record. The
current API projection remains read-only. The mirror workflow is a separate
human-authorized target operation and does not inherit authority from opening a
distribution record.

## Mirror plan/apply contract

The approved operation is copy-once with explicit refresh, not a continuously
running sync:

1. GCT asks source-ramp to analyze and assemble the selected scenario using the
   source repository it resolved server-side. The UI does not send an arbitrary
   source root.
2. The source-ramp `DownloadVerifiedExport` server stream returns bounded chunks
   only for a persisted artifact with a passing verification receipt and exact
   expected digest. GCT's typed reader now checks chunk order, bounds, terminal
   frame, and archive digest while copying to a caller-owned sink. GCT verifies
   the archive manifest, paths, and exact per-file content set before extracting
   into a private temporary snapshot.
3. GCT captures the target repository and worktree identity, destination
   prefix, source artifact tuple, and exact target preimage for every source
   path. The current read-only plan classifies files as added, identical, or
   conflicting and includes unresolved obligations. It does not overwrite or
   remove destination files. Refresh and delete behavior need a persisted
   managed baseline and a separate reviewed contract.
4. A human reviews the complete plan. If unresolved obligations exist, the
   operator must acknowledge them in the confirmation request. GCT issues a
   single-use intent bound to the plan revision, source and artifact digests,
   obligations, runtime requirements, destination, and target preimage. Source,
   obligation, runtime, or target drift invalidates confirmation or apply.
5. GCT applies only manifest paths below the selected repository-relative
   prefix. It checks every file digest against the verified artifact and every
   destination path against traversal and symlink escape. Per-file writes are
   atomic; unrelated paths are untouched. GCT does not stage, commit, or alter
   refs.
6. GCT reads the destination back and compares the exact full path/digest/mode
   manifest. Only a complete match yields `applied`. Partial writes or lost
   responses enter `unknown`; reconcile from the same operation ID and target
   read-back before retry. Replay of the same plan is idempotent.
7. GCT retains the receipt in its durable mirror operation. Reporting that
   receipt to source-ramp is a remaining integration seam. A later refresh is a
   new plan; it never overwrites target edits silently.

The destination must be a selected local repository already known to GCT. The
first apply may target an empty prefix or an existing prefix whose files are
identical to the reviewed artifact. For refreshes, modified, untracked, or
removed destination files are surfaced as conflicts and preserved by default.
No arbitrary resource target is supported until an owning closure API can
produce a complete manifest.

### Implementation status and remaining seams

- Implemented in source-ramp: `DownloadVerifiedExport` is keyed by artifact ID
  and expected digest; it requires the stored passing receipt, re-verifies one
  bounded byte snapshot, emits ordered 256 KiB chunks, and terminates with the
  checked archive digest.
- Implemented in GCT: streamed chunks are bounds/offset checked and hashed
  while copied; GCT verifies and extracts the exact archive manifest into a
  private snapshot, then builds a read-only plan bound to a stable target
  identity and each destination preimage. Apply uses atomic no-replace file
  creation, refuses stale/conflicting targets, and verifies full read-back.
- Implemented in GCT's typed `SourceMirrorService`: durable plans bind the
  selected distribution, source/closure/recipe/policy/artifact tuple,
  unresolved obligations, runtime requirements, destination, and file plan.
  Only a human can confirm. Acknowledging unresolved obligations is part of the
  RPC contract. A single-use `policygate` intent is consumed before writes;
  application runs under the repository mutation lock. Interrupted writes are
  reconciled by target read-back and require a new confirmation to resume.
- Implemented in the operator UI: select an exact source-ramp distribution,
  choose a destination repository and folder, preview files/conflicts, review
  unresolved obligations, and explicitly confirm the copy. Unverified exports
  and destination conflicts cannot proceed. The UI restores durable operation
  status after reload.
- Remaining: add a source-ramp receipt method for GCT's operation ID,
  destination repository identity/prefix, artifact digest, complete read-back
  manifest digest, and read-back time. It must not receive content or request a
  target write. GCT currently retains its receipt locally.
- GCT audit records include stable error category, operation/plan identity,
  stage, target repository, artifact digest, safe summary, and elapsed time.
  They do not store artifact bytes, credential material, or raw archive paths.

Source closure and package creation remain source-ramp responsibilities. GCT
accepts the exact verified distribution selected by the operator; it does not
offer arbitrary filesystem paths or compute a second dependency closure. The
mirror API is covered by normal human authentication and its domain-level
consumed-intent check.

## Evidence and operator journey

The existing workspace entry is labelled **Source distributions** and is
available from desktop and mobile chrome. It provides candidate/evidence
inspection and the mirror plan/apply/read-back workflow. The operator can:

1. Open the candidate list and see source authority, freshness, publication
   standing, artifact identity, and drift.
2. Open a candidate and inspect the complete tuple: scenario, source digest,
   closure digest, recipe digest, policy digest, artifact digest, verification
   receipt, Deployment Manager decision, destination, publication standing,
   and drift.
3. Distinguish admitted application/shared/generated/documentation content
   from excluded private/secret content and unresolved or runtime obligations.
4. Select a target repository and destination folder, inspect the exact
   file-level change plan and conflicts, and explicitly confirm application.
5. Read back every destination file and retain a receipt bound to the verified
   artifact and target revision. A source record is not called applied until
   that read-back matches.

Local mirror application is not external publication. A distribution is not
marked applied unless target read-back matches the complete verified manifest.
External publication retains its separate source-ramp handoff. An unavailable
or partial source-ramp read is surfaced as unavailable; GCT does not invent a
local record.

## Non-goals and support boundary

Source closure and package creation still run through the source-ramp owner API;
GCT must not reimplement closure, read an owner `archive_path` directly, create
repositories, handle credentials, or imply external publication. Artifact bytes
must be requested through a bounded source-ramp API and matched to the verified
manifest. GCT's local file writes use its normal human authority fence, preserve
unrelated target content, and remain separate from Git history operations.
Unsupported connectors remain unavailable. Deployment Manager may reference
the same distribution identity through `delivery.source_repository`, but it
must not create a parallel source wizard or infer source readiness from a visual
or binary release.
