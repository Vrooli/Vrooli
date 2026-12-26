# Fleet policy shadow replay

`test-genie phases plan <target> --preset <preset>` shows resolved phase
selection, omission reasons, and descriptor policy before execution. Human
output includes selection, result-gating, and unavailable behavior; `--json`
retains the complete plan. Selected phases identify the request, preset,
default, or adaptive decision that selected them. Static omissions carry a stable reason for
scenario configuration, environment, fleet defaults, request skips, or
exclusion from the requested phase set. An explicit selection that bypasses
a fleet default records that override if the phase is still selected after
applying request skips. Adaptive omissions retain the
planner's budget and history reasons.

A nonempty preset declaration can resolve to zero phases after target
applicability and configuration are applied. In that case planning fails
with the preset name. An explicit request skip that removes the final
phase reports the phase and its skip reason.

Replay a proposal against the owning run receipt and canonical findings
artifact:

```bash
test-genie policy replay --scenario web-console --run-id <run-id> \
  --proposal policy-proposal.json --json
```

The command reads `GetRun`, its frozen descriptor snapshot, and the typed
`findings.report` artifact through the Runs API. It binds output to the
scenario, run ID/status, Git SHA, tree digest and scope, capture profile,
evidence tier, phase-set digest, descriptor snapshot version/digest, execution
configuration fingerprint, artifact ID/provenance/size, and a digest of the
artifact bytes.
It does not write a second receipt or policy store.

Artifact states are explicit. Missing, unreadable, identity-mismatched, invalid,
or partial findings artifacts cannot produce a passing replay. Test Genie
records zero-finding phases in the canonical artifact. Replay checks that the
artifact covers completed phases and flags unknown or duplicate phase rows.
A planned phase absent from the retained phase results is an evidence gap,
even when the phase is optional or the proposed policy omits it. Replay requires the phase projections to match the frozen plan in order.
A descriptor snapshot whose identity contradicts the run receipt is rejected.
Missing descriptor policy remains unknown and cannot be overridden.
Unstable or degraded source provenance also prevents a complete verdict.
A known blocker still fails replay, and any missing release coverage is
reported alongside that failure. When a high-confidence provider phase
retains an error without its gate decision, replay reports unverified
finding gating, including when the proposal omits that phase. New findings
artifacts record whether the delegated provider gate applied when that
decision is known. An explicit false resolves the phase’s high-confidence
errors as advisory. For an applied gate, the findings artifact records the gating occurrence IDs
when all can be matched uniquely to canonical findings. Replay preserves
those blockers and treats missing or conflicting attribution as an evidence gap.
Phase-cache audits also compare the gate decision and its occurrence IDs.

Proposal fields keep phase selection and finding disposition separate. A phase
can be omitted only when its frozen descriptor policy does not make it required.
`ruleGroups` names exact stable finding codes from the retained findings
artifact. ERROR/BLOCKER gating findings cannot be suppressed; raw finding stable
IDs and the source artifact remain available. Each disposition requires a
reason, owner, and RFC3339 expiry. Expired dispositions have no effect and the
effective policy digest returns to baseline.

The result shows baseline and proposed verdicts, missing coverage, exact
suppressed codes, recorded work in omitted phases, and a rollback check that
recomputes the baseline digest and verdict. The phase total includes completed
executions with positive timing and usable cache provenance. The report names
omitted phases without usable execution timing. Use paired suite wall-clock
measurements to assess elapsed-time savings. A skipped or cached omitted
phase also leaves a coverage gap because the retained run did not execute it
fresh. The versioned digest binds the
frozen descriptor, ordered phase policies, and effective dispositions. Run
outcomes and durations do not change that digest. This proves evaluator rollback; it
does not authorize promotion. For a paired shadow bound, runs must have the
same scenario, exact tree digest, capture profile, source scope, phase-set
digest, descriptor snapshot digest, execution-configuration fingerprint, and
evidence tier. Both runs need usable retained evidence. Retries are not
independent samples. Keep sparse cohorts in shadow and report the observed
denominator and bound before making any rollout decision.

Omitted phase duration measures recorded phase work. Measure elapsed suite
duration across matched executions to assess a wall-clock improvement.

Find retained runs suitable for investigating same-build replay repeatability.

```bash
test-genie policy pair-candidates --scenario web-console --json
```

The run index locates repeated tree digests. The command then reads the owning
terminal receipts and groups only runs with equal capture profile, source
scope, phase plan, descriptor snapshot, execution configuration, and evidence
tier. Several
retries or groups on one tree still contribute one candidate build. These are
metadata matches. Before counting a pair, verify its artifacts, bind both
policy exposures, and independently adjudicate the outcome.

Pass `--proposal policy-proposal.json` to compare replay on the first two run
IDs in each group, ordered by ID before looking at replay outcomes. The
command uses the canonical artifacts and keeps both replay reports in JSON.
It reports differences in policy digests, verdicts, phase outcomes, and each finding occurrence’s gate disposition.
For UI Health findings with retained capture evidence, it also compares the requested and observed viewport dimensions. Capture execution IDs and screenshot hashes remain available in the source artifact for traceability. Historical findings can lack viewport evidence. Invalid or conflicting evidence from a recognized capture record makes the comparison incomplete.
A different occurrence can block the same rule even when the verdicts agree.
A rule observed in just one of the two receipts is valid for the comparison.
Both receipts use the same proposed policy, and a blocking or potentially
blocking occurrence in either receipt prevents suppression. The wall-clock durations describe the two retained
executions. They do not estimate savings from a replayed omission.
When a receipt or artifact is unavailable, the comparison stays incomplete
and does not substitute a retry. Cached phase results retain their source run
ID when available. A pair with reused evidence stays incomplete for
repeatability, though each retained verdict can still be inspected. This checks retained replay repeatability.
It contributes zero independent exposure pairs to the rollout bound.

An omitted phase can contain findings already observed on the retained run.
The replay lists its affected advisory rules and keeps its known blockers in
the proposed verdict. This makes the coverage lost through phase omission
visible, alongside any exact rule suppressions.

Calculate the required sample before inspecting outcomes.

```bash
test-genie policy budget --miss-limit 0.01 --confidence 0.95 \
  --cohorts 1 --looks 1 --illustrative-pairs 60 --json
```

The command reports the required count per cohort for a zero-miss decision.
For one cohort and one look at 95% confidence, a 1% miss limit takes 299
independent pairs. With 60 pairs and zero misses, the upper rate is 4.870%.
Multiple preregistered cohorts and decision looks split the familywise error
budget equally. A retry of the same scenario/build contributes no additional
pair. The calculation plans sampling and does not read runs or count defects.

For one preregistered cohort at one declared decision look, supply both
`--observed-pairs` and `--observed-misses` to compute the one-sided
Clopper–Pearson upper limit using the allocated alpha. For example, one
miss in 60 independent pairs gives a 7.664% upper limit at 95% confidence
for one cohort and one look. Keep the source adjudications with the counts.
The numeric result checks the supplied limit and does not qualify evidence
or authorize a profile change. JSON marks this as
`evidenceStatus=counts_only_not_run_verified`; the counts are not bound to run
receipts.

Example proposal:

```json
{
  "revision": "ux-policy-pilot-1",
  "phaseRules": [
    {
      "phase": "performance",
      "enabled": false,
      "reason": "Compare the profile without the optional performance sweep",
      "owner": "ux-fleet",
      "expiresAt": "2026-12-16T00:00:00Z"
    }
  ],
  "ruleGroups": [
    {
      "name": "known-hint-group",
      "ruleIds": ["performance.example_warning"],
      "reason": "Measure the effect of this exact warning group",
      "owner": "ux-fleet",
      "expiresAt": "2026-12-16T00:00:00Z"
    }
  ]
}
```

## Retained receipt proof

On 2026-12-09, run `20261129-161527-ba655527` from `web-console` was replayed
through `GetRun`, the descriptor snapshot, and the owning `findings.report`
artifact. The artifact was available (1,437,608 bytes; SHA-256
`05c1a6d7d282c5b02df570b4db192e2a82babed76ca517b2b819208fc47ffe64`). The
receipt was failed, `evidenceTier=degraded`, and `sourceStable=false`, so it is
diagnostic evidence, not release-eligible evidence. Replaying the exact
`LOW_COVERAGE` warning group left the verdict `fail` and retained both
`TEST_EXECUTION_FAILURE` and `UNIT_POLICY_PROJECTION_DRIFT` as blockers.
Rollback recomputed the original failed verdict and policy digest.

The retained Web Console history returned 11 runs and 11 distinct tree
digests. There were 0 exact same-build pairs, so the paired miss bound is
unavailable. The Git Control Tower history returned 10 runs across nine
tree digests. Its repeated tree had different descriptor snapshots and
execution configuration fingerprints, so it also yielded zero candidate
builds. These inventories leave the policy in shadow. CLI
command-path tests cover optional phase omission, exact warning disposition,
rollback, and a synthetic missing-required negative control. The negative
control confirms a planned required phase with no phase result and no findings
artifact remains incomplete.
