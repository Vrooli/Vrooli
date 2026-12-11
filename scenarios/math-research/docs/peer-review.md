# Peer review for math and physics claims

Use a saved Math Research claim to draft or review a short research argument.
The Program Runtime workflow runs a fresh reviewer for each exact draft. It
can delegate one author revision when the first reviewer requests changes,
then asks another fresh reviewer to check the revised manuscript and each
previously open finding. Math Research records both dispositions.

```bash
program-runtime library run math-research.peer-review \
  --input claim_id=CLAIM_ID --input cycle_id=CYCLE_ID --input revise=true --json
```

To start with an existing draft, add
`--input "draft=$(jq -Rs . < draft.md)" --input author=AUTHOR`.
The JSON string preserves the draft's exact bytes, including final newlines.
The author and reviewer runs return structured results within the configured
run budget. Their outer protected sandbox allows the model transport. The
runner denies command networking and remote tools, and the workspace policy
grants zero write paths. Both prompts require one response using the supplied
material without tools. Codex can still invoke local tools. Judge tool use
and gross tokens from the execution receipt. [Protected runner policy](../../agent-manager/docs/PROTECTED_MODE_RUNNERS.md)

For formal proof, exact computation or simulation, also supply
`--input evidence_kind=formal_proof` (or `exact_computation`, `simulation`),
`--input "target=$(jq -Rs . < target.txt)"` and `--input replay_id=REPLAY_ID`.
The replay must be recorded against the selected claim, have the same kind,
and pin the target hash in an input artifact. If the replay is on a later
owner page, supply `--input after_replay_id=CURSOR`. The manuscript mode
defaults to the registered claim statement as the target text.

For a submission package, use the [publication pin generator](../manuscript/README.md)
with `--review-input-dir REVIEW_INPUT`. Review the frozen package's exact
inventory and all its text manuscript files together. Include the pinned
proof-method comparisons and linked text artifacts needed to assess material
overlap with earlier results.
The encoded workflow input has a 64 KiB ceiling, including the claim and
replay context supplied by Math Research.

```bash
program-runtime library run math-research.peer-review \
  --input claim_id=CLAIM_ID --input cycle_id=CYCLE_ID --input author=AUTHOR \
  --input "draft=$(jq -Rs . < REVIEW_INPUT/draft.txt)" \
  --input "target=$(jq -Rs . < REVIEW_INPUT/target.txt)" \
  --input "package_sources=$(cat REVIEW_INPUT/package-sources.json)" --json
```

For a typed evidence review of that package, include the evidence kind and
replay ID. If the target is a local replay inventory, each inventory SHA-256
must appear among the same-claim replay's input artifacts. The exact package
pins from the review match the pins checked by the publication packager.
The owner review keeps the manuscript's method attribution and novelty scope
assessments. Typed reviews also keep separate assessments of central replay
coverage and portability. These assessments cite exact archive paths. After
a manuscript or inventory change, generate a new review input and use a new
cycle ID. Existing exact-revision acceptance without those assessments needs
a new publication review cycle before packaging.

For a directly recorded full-package review, follow the general coverage
limits with a blank line and the heading `Publication assessment`. Use the
format below with a specific comparison and paths from the frozen inventory.
For typed reviews, append `Central replay coverage` and `Replay portability`
in that order. Both cite the local replay entry point or `proof/Proof.lean`.
The central replay line also cites the manuscript. The entire recorded
coverage limits field is bounded to 4096 UTF-8 bytes.

```text
Publication assessment
- Method attribution (supported) ["manuscript/main.tex"] — The proof credits the earlier reduction before applying it to the new instance.
- Novelty scope (supported) ["manuscript/main.tex"] — The abstract names the new instance and cites the earlier method.
```

Read `signals.drafts` for the draft digests, peer-review record IDs and
verdicts. Read `signals.executions` for the Agent Manager executions that
retain the author and reviewer results. A `partial` response with a pending
execution can be reattached by using the same cycle and inputs under the same
verified Agent Manager run. A `partial` response with a terminal review
preserves the inconclusive or changes-required disposition. An accepted
review covers the stated scope. Replay, Lean verification and venue status
continue to be recorded through their owner operations.

Research Desk exposes a read of the exact review identities and finding
counts. Run it once for each draft digest to inspect a revision's history.

```bash
program-runtime library run research-desk.claim-review-evidence \
  --input claim_id=CLAIM_ID --input target_sha256=TARGET_SHA256 \
  --input draft_sha256=DRAFT_SHA256 --json
```

Use `math-research claim peer-reviews CLAIM_ID --target-sha256 TARGET_SHA256
--draft-sha256 DRAFT_SHA256 --json` for the full owner findings.

Use the [seeded controls](../.vrooli/program-runtime/tests/peer-review-controls.json)
to qualify a reviewer. They cover theorem weakening, finite-to-asymptotic
overreach, undisclosed method reuse, abstract overclaim, and replay coverage
and portability. Record the fixture statement, scope, and supplied prior work
on a local claim and supply the fixture's draft and sources in the indicated
review mode. For a frozen typed case, record a passed fixture replay with the
fixture entry point pinned as input. The first review must record
`changes_required` and the expected finding kind before a revision starts.
The local tests use controlled owner responses to verify the evidence path.
Live qualification requires reconciled Agent Manager declarations and an
authorized verified caller with a runner budget. [Agent rule R6](../../../docs/agent-system/RULES.md#the-ten-rules)
