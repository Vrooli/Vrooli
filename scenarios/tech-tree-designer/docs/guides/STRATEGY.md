# Compare release paths

Use **Plan** to find a buyer question, **Connect** to investigate reuse and **Systems** to set prerequisites. **Compare paths** reads those releases across the current world. It answers which releases to build first under supplied assumptions for one crew.

## Try the Learning systems case

The **Learning systems** world includes 100 proposed apps linked to 20 hypothetical budgets and 10 shortlisted releases. Fork that world to experiment without changing anyone else’s inputs. The dollar values, timing, receipts and substitution rates are illustrative. Existing system names are leads for investigation.

1. Choose **Market size** on the map. The three Seat handoff offers draw from one $1.6M budget. **Paid share** shows $4,000 ÷ $1.6M = 0.25%. Across all markets, only 10 of 20 budgets report. The complete share stays unknown.
2. Open Turn Queue, choose **Edit assumptions** and change share of reach to 25%. The preview shows $1,596,000 × 42% × 25% = $167,580 per year. Close without saving to keep the example unchanged. **Compare substitutes** records a test of another way to do the same job. **Test zero sales** removes only this offer’s sales and compares the fixed and replanned paths.
3. Choose **Compare paths** from the whole map. At 52 weeks and a $63,000 cap the best example contributes $305,447.89 after direct build costs. Move the chart cursor with the pointer or arrow keys. Select a release to see its launch date, contribution and requirements.
4. Choose **Missing receipts**. With no Calibration headroom the same sequence falls to $151,698.34. Replanning gives $237,134.19. The $85,435.85 difference is conditional on that case. **Save comparison + Investigate** records the optimistic path, the question and the affected app links in one revision. The question opens in Knowledge. Ask the ledger owner for dated receipts and repeat the comparison before funding the affected releases.
5. Require Instructor Desk. Reduce the cap to $44,999. The required work alone costs $45,000, and Atlas explains the $1 shortfall. **Clear requirements** restores free choice. Restore the original budget before continuing.
6. Open **Stress test**. Under the initial risks, Live Caption Desk ties the best start in 64 of 128 cases. Lease Broker limits the largest gap to $19,208.32. Select a start, inspect its worst case and change **Risks**. **Compare longer commitments** tests how much locking several releases before learning the case can cost.
7. **Save comparison** snapshots the assumptions, releases, weekly trace and outcome. The saved world preferences retain the horizon, budget, timing and forecast assumptions for the next ordinary comparison. **Recalculate** uses current estimates and applies the prior settings and pins. The original snapshot remains available. **Assign this path** saves the comparison and opens a contributor brief. The operator still chooses what to authorize.

### When a saved comparison changes

Atlas replays the original sequence with its saved budget, dates, pins and excluded markets. It checks the build cost, signed score and each week’s balance. A second search must find the same best score, allowing a tied order. If replay fails, **Saved paths** withholds the result and links to **World history**. Existing briefs based on that record become read-only. A valid old comparison stays available for export and recalculation. Prepare a new brief after recalculating in the current world if you have changed the shortlist or opened a fork.

## Read the model

Market identity belongs to the world. A placement retains its budget ID when moved. A budget covers distinct annual spending in USD, receipts attributed across all offers, an optional period and a source note. Use the same period for spending and receipts. Atlas flags inconsistent supplied periods. Different budget IDs are assumed disjoint. Check that assumption with the portfolio owner.

| Measure | Interpretation |
|---|---|
| Market size | Sum distinct linked budgets in scope. Sibling totals can overlap. Tile area continues to reflect application count. |
| Sales potential | At immediate launch, multiply remaining spending by reachable share and share of reach. Keep the strongest offer per budget. An asterisk means missing receipts could lower the projection. |
| Paid share | Divide all attributed receipts by spending after deduplication. A reported zero stays zero. Any missing reading or a zero denominator leaves the complete ratio unknown. |
| Substitution | Highest exposure among the priced offers. Use actual buyer task tests to justify an estimate. |
| Build effort | Unique shortlisted requirements and releases, including prerequisites outside the selected branch. Missing work blocks a complete reading. |
| Inventory overlap | Spending linked to apps with a matching name or slug. Confirm coverage and actual receipts separately. |

A release can be unpriced and still consume build time and money. Provider proposals assume availability. They add no implicit implementation cost or coverage. Encode missing integration work as explicit prerequisites. The shortlist accepts up to 12 distinct releases. A whole build takes 1–52 weeks and costs $0–$100M. A sketch with a pending cost blocks comparison until someone supplies an estimate. Explicitly enter $0 for a free build. Percentage inputs are whole points from 0 to 100. Addressable budgets use whole dollars up to $1T. Blank receipts mean unknown. Use **Link budget only** to associate additional apps without filling the comparison queue.

Each 13, 26, 52 or 104 week comparison has a fixed cap up to $1B. Work starts after a delay of 0–26 weeks. One release builds at a time. Every prerequisite must finish before its dependent starts. Holding the entire budget yields zero. A required release can force a loss. A blocked requirement has no score.

Weekly sales use the remaining annual budget times reach, attainable share and the remaining opportunity, divided by 52. Contribution also multiplies by margin before rounding. Weekly rates round to whole cents. At each week only the strongest launched offer per pool contributes. Direct build cost is debited once at start in net mode. In gross mode costs still constrain feasibility. The annual baseline repeats every 52 weeks. Rates begin at completion and run through the final week before the horizon.

With time `t` in years from now, exposure `e` and dial pressure `p` divided by 100, remaining opportunity is `exp(-e × p × growth)`. Growth is 0, `t`, `t + 0.8t²` or `exp(min(6, t + t²)) − 1`. The dial controls a sensitivity experiment. The historical capability chart is the Compass study’s monthly aggregation of the [Epoch AI Capabilities Index](https://epoch.ai/eci), March 2023 through 30 December 2026, under [CC BY](https://creativecommons.org/licenses/by/4.0/). API-access frontier observations were carried forward between records. Benchmark trends do not estimate customer loss.

For each reachable completed set the model fixes spend, elapsed time and the available offers. Retaining its highest-scoring prefix therefore preserves the optimum. Ties across sets prefer lower cost then earlier finish. **Stress test** clears pins, varies the four curves and two start dates, and removes all sales in each combination of up to three budgets. Missing markets can also be unavailable together. Identical loss sets count once. Each committed start can replan after learning the case. A blocked option receives no dollar rank. Cases carry no probabilities. Longer commitments enumerate complete levels up to 15,000 prefixes, showing any truncation.

## Verify or integrate

Use **Audit calculation** to export a path, then follow the [Lean replay guide](../../formal/README.md). The checked cost and scheduling rules require credible inputs. A production investment decision still needs owner evidence, including demand, receipts, integration feasibility, taxes, overhead, financing and available staffing.

The revisioned workspace carries `market`, `market-link`, `release`, `preference` (forecast), `substitute` and `comparison` documents. Market links and releases use application IDs. The release’s pool takes precedence over its map link. Read the concrete records with `tech-tree-designer world load learning --kind release --json` and `tech-tree-designer world load learning --kind market --json`. A comparison export uses the schema `atlas.path/1`. Settings and input offers use whole dollars and percentage points, while the objective score and trace use signed cents. Reuse [the typed solver](../../ui/src/atlas/strategy/solver.ts) and [snapshot format](../../ui/src/atlas/strategy/snapshot.ts) to keep agent calculations aligned with the UI.

### Compare a world from the command line

Run from the scenario folder with Atlas running and Node 22.18+ or 24+. This example reads the original Learning systems revision and evaluates the case where unreported markets have no sales. The commands create a private temporary export, verify the result and print the receipt. They leave Atlas unchanged.

```sh
set -eo pipefail
path=$(mktemp)
tech-tree-designer world load learning --revision 1 --limit 500 --json |
  node formal/compare.mjs --settings '{"ignore":true}' >"$path"
python3 formal/verify.py --snapshot "$path"
```

Omit `--revision` to load the latest revision. Omit `--settings` to use the saved forecast with no pinned releases. Supply a release ID in `first` or `require` to pin the start or require delivery. Set `goal` to `net` or `gross`, `curve` to 0–3 in forecast order, and `intensity` to 0–200. The other numeric keys are `horizon`, `delay` and `budget`.

For a larger world, read every page with the original filters and the returned cursor. Pass the pages in order as one JSON array on standard input. The reader rejects incomplete, duplicate and mixed-revision pages. An infeasible path produces an error. A legal hold returns an empty path and zero cents.
