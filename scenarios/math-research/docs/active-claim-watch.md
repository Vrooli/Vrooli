# Monitor an active claim

A watch refreshes public priority evidence for one immutable Math Research claim. Use the same reviewed claim ID, ordered public search terms, and arXiv category for each check. Changing the search scope starts a distinct watch. Put the most useful public literature phrase first and add exact theorem names, citations, or pinned public GitHub leads as needed. Save the artifacts in the claim's research run so the next owner can resume the comparison. [arXiv categories](https://arxiv.org/category_taxonomy)

## Refresh on demand

Create a watch directory under the claim's research run and execute the owner recipe from the repository root. This first call establishes a baseline wherever the provider coverage is complete.

```bash
mkdir -m 700 "$CLAIM_RUN_DIR/watch"
python3 scenarios/math-research/scripts/refresh-active-claim-watch.py \
  --state-dir "$CLAIM_RUN_DIR/watch" --claim-id "$CLAIM_ID" \
  --arxiv-category math.CO \
  --public-query 'total domination average distance centre' \
  --public-query 'WrittenOnTheWallII.GraphConjecture268.conjecture268'
```

The same command compares later checks. The recipe writes a dated artifact with the execution ID and digest to `latest.json` and retains each comparison receipt as `<receipt_id>.json`. A failed check records its status in `latest.json` and retains the last comparison receipt for recovery. The command exits 2 for incomplete or unavailable coverage and prints the artifact locator. Review the outcome, coverage, and source links before acting.

The underlying read-only contract can also run without a research-home write. Carry `signals.receipt` as `previous_receipt` and associate the original `previous_program_id` when comparing manually. The previous execution locator is provenance. Program Runtime applies its own access checks to original execution rows.

```bash
program-runtime library run math-research.active-claim-watch \
  --input "claim_id=$CLAIM_ID" \
  --input 'public_queries=["total domination average distance centre"]' \
  --input arxiv_category=math.CO --json
```

## Run on an authorized cadence

Use the existing Prompt Manager heartbeat for an authorized team member whose profile can run Program Runtime and write the selected research directory. In that member's heartbeat instructions, provide the exact command above with absolute paths and `--minimum-interval-hours 20` for a daily schedule. Have the member run it once, keep the returned artifact locator, and report a material change or degraded coverage with its source link. Leave the claim and its prior-work attestations untouched.

Preview the exact instructions before enabling the timer, then trigger one check through the usual member route and inspect the latest receipt and attempt.

```bash
prompt-manager team heartbeat-instructions "$TEAM_ID" "$MEMBER_ID" --file "$INSTRUCTIONS"
prompt-manager team prompt-preview "$TEAM_ID" "$MEMBER_ID"
prompt-manager team heartbeat-enable "$TEAM_ID" "$MEMBER_ID" --schedule '15 6 * * *'
prompt-manager team heartbeat-trigger "$TEAM_ID" "$MEMBER_ID"
prompt-manager team heartbeat-attempts "$TEAM_ID" "$MEMBER_ID" --limit 5
```

The recipe acquires a claim-directory lock for the entire check. An overlapping callback returns `already_running`, and an invocation inside the configured interval returns `not_due`. Both preserve the existing latest artifact. Disable a hold or retired claim with `prompt-manager team heartbeat-disable "$TEAM_ID" "$MEMBER_ID"`. The filesystem archive remains available.

## Read the result

- `baseline` establishes comparable evidence where coverage is complete, including a source recovered after an incomplete baseline.
- `changed` reports observed material changes. `partial` coverage can coexist with positive observations.
- `unchanged` means the covered checks found no material change relative to the prior comparison. It reflects the scope and bounds of those checks.
- `inconclusive` means one or more monitored checks lacked sufficient coverage and no material change was observed.

The live catalog check compares the selected statement and definitions separately from status. When a claim pins an arXiv paper, the watch also reads the latest version of that exact base identifier. An unrelated paper or superseded index record leaves the last known version intact. Delphi adds distinct leads such as submissions. Palomar records surfaced by Delphi are already covered by the direct registry check.

Registry, repository and literature candidates use stable provider identities. A source revision, explicit withdrawal, new scoped candidate or explicit status change can generate a review lead. Missing items, index rank, query times and global feed revisions leave saved candidate facts intact. The receipt shows up to 12 changes and the total observed change count. A provider reaching the 16 retained-candidate limit reports partial coverage. A reviewer still has to check the exact hypotheses and conclusion.

Link `watch/latest.json` from the research run so Research Desk can show current coverage and the dated review leads.
