# Math Research

Math Research registers a source and its Lean statement, records bounded attempts, and independently checks proof terms. A verified receipt binds the target, proof, Lean release, Mathlib commit, verifier source, and axioms. The first research result is [Written on the Wall II Conjecture 268](examples/wowii-268/statement.md).

## Local setup

Use Linux with Bubblewrap and working unprivileged user namespaces. Vrooli documents the [Bubblewrap host safeguard](../../docs/configuration/host/safeguards.md#native-bubblewrap-namespaces).

```bash
vrooli resource install mathlib
resource-mathlib profile inspect --json
vrooli scenario start math-research
```

The Mathlib resource provisions the pinned toolchain and cache. The verifier uses a fresh filesystem and network namespace for each check. It gives Lean read-only access to the pinned imports and verifier inputs and clears inherited environment variables.

## Verify or replay

From the scenario directory:

```bash
math-research problem register wowii-268 \
  --source-url 'https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/' \
  --statement examples/wowii-268/statement.md \
  --target examples/wowii-268/Target.lean --json

math-research proof check wowii-268 --proof examples/wowii-268/Proof.lean --json
math-research proof replay wowii-268 RECEIPT_ID --json
```

Registration pins the original target bytes under the problem ID. The target supplies its imports, definitions, and `MathResearchTarget.Goal`. The prover supplies a single Lean term, typically a `by` block. The checker elaborates the term against the pinned goal, replays the candidate module in Lean's kernel, and audits the replayed theorem in a fresh process. It accepts `propext`, `Classical.choice`, and `Quot.sound`. Review the correspondence between the Lean goal and the source statement before reporting a result.

## Capture and review a catalog statement

```bash
math-research catalog preview wowii 268 --definition 61 \
  --priority-query 'total domination average distance centre' --json
math-research catalog import wowii 268 --definition 61 --sha256 PREVIEW_SHA256 --json
math-research catalog get SNAPSHOT_ID --json
math-research problem get wowii-268 --json
math-research problem review wowii-268 --snapshot SNAPSHOT_ID \
  --statement-sha256 STATEMENT_SHA256 --target-sha256 TARGET_SHA256 \
  --reviewer REVIEWER --notes review.md --json
```

The catalog commands also accept `left-to-solve` with the ID in a problem's page URL, such as `Erdos101.erdos_101`. Import fetches the same record again and requires the preview digest. The snapshot preserves the published statement, catalog status, and referenced definitions. For Written on the Wall II, repeat `--definition` to include definitions used to interpret the statement. For Conjecture 268, Definition 61 specifies how to average distances between centers.

Preview searches Palomar by the published title and catalog aliases. Repeat `--priority-query` to add up to four public leads. A theorem name or distinctive phrase goes to Palomar. The preview reports the publisher's status and includes a separate `priority_check` with the registry query revisions and links to candidate records. For example, UHD lists Conjecture 268 as `open`, and Palomar has a registered candidate under [PALOMAR-2026-11-28-000041](https://data.palomar-registry.org/entries/PALOMAR-2026-11-28-000041-v1.json).

The preview also reports `github_priority_check` for public GitHub issues, pull requests, and commit messages. Written on the Wall II searches use the conjecture ID with a provider name and check commit aliases individually. Preview reads up to ten indexed GitHub hits per query and reports rate limits and additional pages. For 268, 269, 434a, and 434b it also checks known Lean files at pinned commits and reports their blob IDs. [Dated priority review and reproduction commands](examples/priority-review.md)

To check a public file, pass `--priority-query 'github-file:https://github.com/OWNER/REPO/blob/COMMIT/PATH#BLOB_SHA'`. Substitute the complete 40-hex-digit commit and Git blob SHA. Percent-encode characters such as spaces in the file path. The preview sends this lead only to GitHub's Contents API and reports the source as a `repository_file` candidate when the returned path, object type and blob SHA match. Each file lead counts toward the four-lead limit and allows up to 1,024 UTF-8 bytes. [GitHub Contents API](https://docs.github.com/en/rest/repos/contents)

Use `math-research catalog search-priority SNAPSHOT_ID --json` for live Palomar and GitHub searches against the saved source. Repeat `--public-query` for public leads, including `github-pr:https://github.com/OWNER/REPO/pull/NUMBER` for a public pull request and its current head and status.

With `candidate_matches`, compare each relevant record's statement, hypotheses, and definitions with the catalog entry. `no_matches` reports an empty result for the queries performed. Establishing that a problem is open also takes a literature and source review. `incomplete` and `unavailable` report gaps in the search. A candidate can also accompany incomplete coverage, which appears in the per-query issues. Preview reads the first results page for each query. Import and offline retrieval use the publisher snapshot hash independently of the live search.

The review records who checked the correspondence, their notes, and the hashes of the exact registered statement and target. For sources outside the supported catalogs, omit `--snapshot` and give the source and interpretation in the notes.

## Review an Unsolved Science problem

```bash
math-research catalog preview unsolved-science PHYS-0001 --json
math-research catalog import unsolved-science PHYS-0001 --sha256 PREVIEW_SHA256 --json
math-research catalog get SNAPSHOT_ID --json
```

This provider searches the flagship and physical-sciences shards. The digest covers the publisher's statement, status, verification criteria, references, dead ends, milestones, and published verifier results for the selected problem. Related records retain their publisher labels. A verified contribution can address a milestone while the parent problem remains open. [Unsolved Science catalog](https://unsolvedscience.org/problems/#PHYS-0001)

For PHYS-0001, use the registered finite CSS verifier. Save its pinned version and pass it alongside your JSON matrices. Run from the scenario's `api` directory on a Linux host with Bubblewrap and system Python 3.10 or newer.

```bash
curl -fLo verify-phys-0001.py \
  https://raw.githubusercontent.com/Okidoki9903/unsolved-science/b85742e2961a36d117d7f582c92b353e4e8127ad/verifiers/phys-0001-qldpc/verify.py
go run ./cmd/check-candidate --problem PHYS-0001 \
  --candidate candidate.json --verifier verify-phys-0001.py
```

The command checks that the input contains literal binary matrices, validates the verifier's SHA-256, and runs it offline with read-only inputs. Save the JSON receipt with the input and verifier for replay. The report distinguishes the verifier's verdict from the rate target, exact distance from a distance upper bound, and finite-instance checks from circuit-level threshold and family scaling. The executable exits `0` for an accepted candidate, `1` for a rejected candidate, and `2` for invalid input or a worker failure.

## Record a reviewed catalog claim and its replay evidence

Import the reviewed catalog snapshot first. Use [`ReviewedClaimInput` and `ResearchReplayInput`](../../packages/proto/schemas/math-research/v1/research/research.proto) for the two JSON files:

```bash
math-research claim record --input reviewed-claim.json --json
math-research claim list SNAPSHOT_ID --json
math-research claim record-replay --input replay-observation.json --json
math-research claim get CLAIM_ID --json
```

The claim records the catalog's reference, the exact primary-source locator and version, the document SHA-256, the selected question, and its scope and exclusions. Include dated observations about active work, published results, and primary sources. Advise callers of any search limits in the observations. Refresh the prior-work review before allocating more research, and use the new claim ID when it changes.

Use [exact-claim priority discovery and review](docs/priority-workflow.md) to collect and compare Palomar, GitHub, web, arXiv, OpenAlex, and Delphi candidates. The workflow validates public query scope, distinguishes earlier independent results from an own submission, and records both candidate comparisons and provider coverage through the claim owner.

Use the read-only Program Runtime preflight before allocating exploratory compute or drafting a submission.

```bash
program-runtime library run math-research.priority-preflight --input claim_id=CLAIM_ID
```

`prior_work_found` identifies a documented direct match, including when other search observations have aged. `refresh_required` identifies missing, incomplete or stale observations. `reviewed_search` means the bounded searches were reviewed and recorded no direct match. The program reports the exact claim and source digest and uses a default freshness window of 48 hours, adjustable with `--input max_age_hours=HOURS`.

Use the claim ID as `claim_id` in each replay observation. A replay records the formal proof, exact computation, or simulation checker, its version and SHA-256, the fixed inputs and report hashes, the command, the result, and the coverage limits. The record preserves the reporter's observation. Commands and artifact locations are stored as text. The `proof status` command continues to track Math Research proof receipts and their external events.

Identical record requests return the same ID and original recording time. The saved records and catalog snapshot are readable offline. Follow `next_after_claim_id` or `next_after_replay_id` with `--after` to read the next page.

## Review an exact draft revision

Use the [PeerReviewInput contract](../../packages/proto/schemas/math-research/v1/research/research.proto) to record a review. Supply the claim ID, SHA-256 of the exact reviewed target, SHA-256 of the draft bytes, author and reviewer, evidence kind, reviewed scope, coverage limits and verdict. Author and reviewer labels are declarations. Governed workflows keep independent execution receipts for the identities they observed.

```bash
math-research claim record-peer-review --input peer-review.json --json
math-research claim peer-reviews CLAIM_ID --target-sha256 TARGET_SHA --draft-sha256 DRAFT_SHA --json
math-research claim peer-reviews CLAIM_ID --json
```

An exact read reports dispositions for manuscript, formal proof, exact computation and simulation separately. A missing evidence kind has no review for the selected pins. An open finding prevents acceptance, and any current changes-required or inconclusive review for the same evidence kind prevents an accepted aggregate. A reported Lean pass covers the facts stated in its replay. For ARXP-30076, the narrow formal replay can be accepted while the draft still needs a manuscript review of the further analytic results.

Record a new review under the new digests when the draft or target changes. Within one revision, the same reviewer may supersede an earlier record by carrying forward every open finding and giving reasons for any resolution. The old record and its original timestamp remain readable. The `current` field applies within the record's own revision. Use `--after` with `next_after_review_id` to read the next page. The exact revision's dispositions reflect all pages.

## Export a proof and inspect its status

```bash
math-research proof status wowii-268 RECEIPT_ID --json
math-research proof export wowii-268 RECEIPT_ID --output wowii-268-receipt.zip --json
math-research proof replay-export --bundle wowii-268-receipt.zip --sha256 ZIP_SHA256 --json
```

Export requires a verified receipt and the recorded statement review. The ZIP contains the exact statement, target, proof term, replay command, and manifest with toolchain and checker pins. It includes the review, any linked catalog snapshot, and any external evidence recorded for the receipt. Keep its printed SHA-256 with the bundle for transfer. Replay works with a second Math Research instance using the recorded checker and Mathlib profile, even with an empty research database.

The proof status shows the kernel verdict, the statement review, and locally recorded events from external destinations. After a separately authorized submission, `math-research proof record-provenance PROBLEM_ID RECEIPT_ID --destination DESTINATION --state submitted --evidence EVIDENCE` records the submission reference. Use `--state upstream-accepted` with the acceptance reference after the same destination accepts it.

For a reader-facing paper, use the [proof manuscript template and PDF build](manuscript/README.md).
The [peer-review workflow](docs/peer-review.md) runs a separate author and
reviewer against an exact claim and retains the findings for each draft.

## Ownership

| Component | Responsibility |
| --- | --- |
| Mathlib and elan | Install the pinned Lean and Lake release and maintain a reusable Mathlib cache. |
| Math Research | Store source statements, catalog snapshots, reviewed claims and replay observations, exact targets, attempts, and proof receipts. Serve the CLI and Connect operations. |
| Program Runtime | Run `math-research.prove` with a declared budget and a stable attempt ID. |
| Agent Manager and Workspace Sandbox | Run the scenario's prover in a protected draft workspace and return a proof term or a checkpoint. |
| Lean and leanchecker | Elaborate a proof and replay kernel declarations independently of the prover's workspace. |

Use the same attempt ID to retrieve an existing result. Continue a saved checkpoint with a new ID:

```bash
program-runtime library run math-research.prove \
  --input problem_id=wowii-268 --input attempt_id=first --json

program-runtime library run math-research.prove \
  --input problem_id=wowii-268 --input attempt_id=second --input resume_from=first --json
```

A delegated attempt uses Agent Manager's configured runner and admission policy. Inspect the declaration with `agent-manager declarations plan --scenario math-research`. A verified local owner can activate it with `agent-manager declarations reconcile-scenario --scenario math-research --local-owner`. If Program Runtime started before Math Research's CLI manifest was available, its binding registry needs a normal restart to discover the two new attempt commands. The [proof-research skill](skills/math-research-proof-research/SKILL.md) covers source checks, decomposition, and handoff.

If the bounded wait returns a pending execution ID, use it to inspect the existing Agent Manager workflow. Retry `math-research.prove` with the same problem, attempt, and predecessor under the same verified Agent Manager run. A fresh Program Runtime session can recover the owner execution even if the first launch response was lost.

Ending the local wait or reclaiming the Program Runtime session leaves the owner execution running. Cancel the execution through Agent Manager with authority for that operation, then retry the attempt to collect its terminal checkpoint. A finished checkpoint can seed a new attempt with a different ID. Local tests cover lost acknowledgements, cancellation, and one-time charge settlement. Live subscription-backed cancellation and recovery still need verification.

The checker is for locally reviewed targets and proof terms. Public submissions require a separate publication decision and review.

## Compare a candidate independently

Use the second pinned profile for an independent check against an already reviewed target. For a Left to Solve entry, pin the catalog snapshot and compare its statement, definitions, and hypotheses with the local Lean target. The snapshot captures published metadata. Treat any supplied Lean skeleton as a separate draft for review. Pass the reviewed module defining `MathResearchTarget.Goal` as `--target` and the candidate's proof term as `--proof`. A candidate written as a complete Lean module needs its proof term extracted and its helper definitions reviewed before they can be added to the local target.

Run these commands from the scenario directory.

```bash
resource-mathlib profile install --profile v4.36.0
cd api
go run ./cmd/compare-proof --target ../examples/wowii-268/Target.lean \
  --proof ../examples/wowii-268/Proof.lean
```

The comparator compiles the challenge and candidate in separate offline workers. Their expected module files pass read-only to separate export workers. Another offline worker gives Lake's paranoid comparator only the two exports and the comparison configuration. The result reports the target, candidate, and checker SHA-256 values plus the Lean release and Mathlib commit. Use a separate statement review to record how the target corresponds to the catalog statement.

## Test the live checker

```bash
cd api
MATH_RESEARCH_TEST_RESOURCE=resource-mathlib go test -count=1 -v ./internal/verify
```

This runs the isolated verifier with the installed Mathlib profile. It checks the full conjecture, a known proof, and negative cases that plant an unfinished term, a proof of a weaker proposition, and an extra axiom.

With the second profile installed, run the comparator controls from `api`.

```bash
MATH_RESEARCH_TEST_COMPARATOR=resource-mathlib go test -count=1 -v ./internal/verify -run '^TestOfflineComparator'
```

The controls check acceptance by all six kernels and rejection of unfinished terms, weaker propositions, extra commands, and disallowed axioms. They also check that an invalid target returns a setup error and that the comparison worker has access to the exports and configuration inside its isolated filesystem.

Run `vrooli scenario test math-research unit business --wait` for the unit and business checks. Use `test-genie phases plan math-research --preset comprehensive --json` to preview the full suite. Test Genie marks experience and workflow inapplicable to this headless scenario and keeps the performance phase available for non-browser checks.

From the repository root, run `scripts/test-math-research-clean-host.sh EVIDENCE_DIR` to reproduce the Linux CI proof check with an isolated home and a fresh Mathlib profile. It records the profile, the Euclid and conjecture replays, and all verifier controls.
