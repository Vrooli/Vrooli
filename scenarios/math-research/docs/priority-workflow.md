# Review priority for an exact claim

Run this workflow before allocating substantial research time or drafting a publication. Discovery gathers candidates and coverage. A named reviewer compares the evidence against the exact question. Math Research stores an immutable reviewed claim, which preflight reads without contacting any provider.

## Pin the question and collect public candidates

Import a catalog entry after checking its preview. For Written on the Wall II Conjecture 268, include Definitions 38 and 61 so the distinction between the center-to-all-vertices mean and the between-centers mean is explicit.

```bash
math-research catalog preview wowii 268 --definition 38 --definition 61 --skip-priority --json > preview.json
math-research catalog import wowii 268 --definition 38 --definition 61 \
  --sha256 "$(jq -r .sha256 preview.json)" --json > snapshot.json
```

For the first review, put the nine exact pins in a JSON file. Use the saved `catalogSnapshotId` and the catalog's exact `catalogReferenceUrl`. Include `sourceLocator` with the document version and section or item where available, `sourceVersion`, the exact `sourceDocumentSha256`, `subproblem`, `statement`, `scope`, and `outOfScope`. For a refresh with unchanged pins, supply `claim_id` instead of the claim object.

```bash
program-runtime library run math-research.priority-discovery \
  --input "claim=$(jq -c . exact-claim-pins.json)" \
  --input 'public_queries=["total domination average distance between centres"]' \
  --input arxiv_category=math.CO --json > discovery-run.json
jq -r '.program.stdout' discovery-run.json | jq . > discovery-envelope.json
```

Use public phrases and citation identifiers as the optional query list. The first phrase goes to web search and the scholarly indexes. Without a phrase, they use the saved public catalog title. Palomar receives the catalog aliases and the public phrases. GitHub searches the public indexes and, for Unsolved Science, the venue's pull requests. A lead prefixed `github-pr:` supplies a public GitHub pull request through its full URL. A `github-file:` lead supplies a GitHub file URL pinned to a commit and a full blob SHA. Both kinds of lead go only to GitHub. The saved claim statement, scope, and exclusions remain local to the collection and review. [Pinned GitHub file syntax](../README.md#capture-and-review-a-catalog-statement)

Add `--input 'public_scholarly_alias=readout time XY chain Bohr frequencies uniform mixing'` when the same question has distinct terms in another field. This case pairs the graph terminology for continuous-time quantum walks with spin-chain terminology. The research packet preserves a dated coverage row for each phrase within each of the three scholarly indexes. Each provider's first result from either phrase can reach the existing two-candidate limit. [Quantum-walk search regression](../../web-search/scripts/scholarly-eval/results-arxp-30034-2026-11-30.md)

Add `--input 'public_citation={"url":"https://…","title":"…"}'` when a known public result needs review even if the indexes miss it. Discovery preserves the citation as a caller-supplied candidate. Its exact evidence is inspected during review.

The discovery packet names the source, timestamp, query, status, and any gap for each provider. It lists at most two candidates per provider and reports when rows were dropped. An empty provider row covers the bounded query performed. `partial` leaves missing coverage visible even when another source discovered a strong candidate. Save the packet, digest, and execution ID together.

## Compare the evidence and record the review

Inspect the versioned primary document. For each candidate, inspect the cited result and compare its hypotheses, quantifiers, definitions, and conclusion with the pinned question. Also inspect the proof of a close candidate for shared constructions, reductions, or certificates. A candidate's title, snippet, similarity score, host, or registry status cannot make either comparison. Record the outcome and reasoning in a JSON object keyed by candidate ID. Use these dispositions.

| Outcome | Evidence to record |
| --- | --- |
| `direct_match` | The external result answers or implies the exact selected question. Supply `attribution: "external"`, `evidence_url`, `evidence_sha256`, and the supporting comparison in `notes`. |
| `related` | State which part is shared and which hypothesis, conclusion, or subproblem differs. A shared construction for a different instance belongs here even when it supplies no direct answer. |
| `unrelated` | Explain the mismatch that excludes the result. |
| `own_submission` | Identify the current team's public contribution and use `attribution: "own_submission"`. |
| `unresolved` | Identify the inaccessible source or comparison still needed. Use `attribution: "unknown"` when authorship cannot be verified. |

Every comparison includes `outcome`, `attribution`, and `notes`. Add `method_comparison` for a material proof-method comparison, identifying the earlier proof's section or declaration, the shared steps, and the part that differs. Supply `evidence_url` and `evidence_sha256` for both direct matches and method comparisons. Use a public artifact pinned to a version or commit and hash the bytes actually inspected. For a web document, `web-search research pin-source URL --json` can find exact passages and return their hashes and the extracted document hash. Read the access status and use the digest for the bytes you reviewed. For a PDF or formal artifact, retain the source document or pinned file and its SHA-256.

```bash
program-runtime library run math-research.priority-review \
  --input "packet=$(jq -c .signals.packet discovery-envelope.json)" \
  --input "packet_sha256=$(jq -r .signals.packet_sha256 discovery-envelope.json)" \
  --input 'reviewer=REVIEWER' --input 'reviewed_at=REVIEWED_AT_UTC' \
  --input 'primary_reference_notes=How the versioned document fixes the exact question and scope' \
  --input "comparisons=$(jq -c . comparisons.json)" --json > reviewed-run.json
claim_id="$(jq -r '.program.stdout | fromjson | .signals.claim_id' reviewed-run.json)"
program-runtime library run math-research.priority-preflight --input "claim_id=$claim_id" --json
```

Use the same packet, reviewer, timestamp, notes, and comparisons to retry a recording. A refreshed search creates a new reviewed claim and retains any earlier direct-match evidence for the same pins. Replay records remain attached to the original claim that the checker actually used. Read the new claim and its source observations with `math-research claim get "$claim_id" --json`.

`prior_work_found` reports a recorded comparison to a direct-match artifact, including when other sources are stale. `refresh_required` reports missing, stale, or incomplete coverage. `reviewed_search` means the reviewed, dated scope yielded no independent direct match. It leaves the wider priority question open.

## Controls from observed sources

- **WOWII 268.** The publisher still listed the problem as open on November 30, 2026. The Palomar v1 archive and its pinned Lean challenge match the floor, finite connected simple graphs of order at least two, total domination, and average distances between center vertices. Zhu and Wang's Hexagon v1 preprint proves the equivalent strict inequality over the same domain. These are `direct_match` comparisons even when the GitHub and wider web indexes report incomplete coverage. [Registered proof](https://data.palomar-registry.org/entries/PALOMAR-2026-11-28-000041-v1.json) · [Exact challenge](https://github.com/Ari-Gilchrist/wowii-conjecture-268/blob/1d00277a9ab290950e681de9e4bcd890350ba3d7/Challenge.lean) · [Hexagon preprint](https://hexagonmath.org/2611.01277v1) · [Dated comparisons](../examples/priority-review.md)
- **Dinov 3.12.** Import `unsolved-science ARXP-30076`. The paper's exact locator is Problem 3.12 in arXiv v1. PR 1307 is a different question in the same catalog item. Its fixed-spectrum symplectic interlacing scope makes it `related` to 3.12. PR 1838 concerns the expected-bracket inequality and is an `own_submission` in this review. A gap in search coverage remains a gap. [Exact question](https://arxiv.org/html/2607.07851v1#S3.Thmtheorem12) · [PR 1307](https://github.com/Okidoki9903/unsolved-science/pull/1307) · [PR 1838](https://github.com/Okidoki9903/unsolved-science/pull/1838)

The [replay controls](../.vrooli/program-runtime/tests/priority-workflow-controls.json) pin the source digests and observed comparisons. The [workflow test](../.vrooli/program-runtime/tests/test_priority_workflow.py) replays them through collection, explicit review, and preflight with controlled provider coverage.

## Isolated validation

When testing in a named instance, start Math Research and Web Search under the same instance name. Start Program Runtime with `--variant-dependencies math-research,web-search` and invoke its CLI with `--instance NAME` or the isolated API URL. Without the dependency selection, an isolated Program Runtime can read a live Math Research instance, where a canary-only snapshot will be absent. Use the same instance when importing the snapshot and reading back the recorded claim.
