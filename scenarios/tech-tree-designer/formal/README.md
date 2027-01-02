# Atlas planning checks

The proof sheet shows the recorded result for the initial **Learning systems** world. The dashboard reads your current world. A comparison on a changed offer or budget needs its own check. The underlying data represent a planning assumption, including the example receipts.

## Reproduce the example

Run from the Tech Tree Designer scenario folder in a Vrooli checkout. The verifier uses Python 3.10+, Node with built-in TypeScript support (22.18+ or 24+) and the repository’s [Lean runner](../../../tools/lean-runner/README.md). The runner selects Lean 4.33.1 and audits every named declaration against the standard axiom set. The imported [Plan Kernel](../../../tools/plan-kernel/README.md) owns distinctness and freshness checks.

```sh
set -o pipefail
python3 formal/verify.py | diff -u formal/receipt.json -
```

The command exits nonzero on drift. Review changes to the rules, rates, scenario fixture and audit before replacing a receipt. An unavailable toolchain or an interrupted check gives no verdict.

## Check an edited path

Open **Compare paths → Audit calculation → Export inputs and weekly trace**. Pass the resulting JSON file to the verifier. You can also export a previous comparison from **Saved paths**.

```sh
python3 formal/verify.py --snapshot ~/Downloads/atlas-path.json
```

The input contains the world ID and revision, hypothetical market budgets, provider IDs, source notes, settings, losses, release sequence and weekly values. Treat exports as private. The receipt identifies the exact file by SHA-256. Importing a file only replays it. It cannot approve work or contact a provider. Keep the receipt with the file it describes.

Agents can [compute the same export from the Atlas CLI](../docs/guides/STRATEGY.md#compare-a-world-from-the-command-line). The reader uses the UI projection and solver and accepts an explicit forecast override. Run `python3 formal/test_replay.py -v` to exercise multi-page inputs, impossible constraints, trace edits, a mandatory loss and a free hold.

## What gets checked

| Claim | Evidence and limit |
|---|---|
| No duplicated spending | `Compass.lean` proves union, overlap and idempotence for shared budgets. It rejects missing or out-of-range receipts for a complete selected total. Market identity, distinctness in the real economy and attribution remain input assumptions. |
| Feasible build order | Each release has positive duration, unique identity and earlier prerequisites. Finishes increase strictly along a requirement path, excluding cycles. Closed schedules include the single-crew start, horizon and budget. |
| No overlapping sales | The strongest launched offer per market-week supplies the full rate once. Improvements telescope to the peak. Direct build cost enters the signed net once. Gross mode uses no debit in the objective and still checks the cap. |
| Valid evidence pair | The simulated gate requires matching revisions, normal success and a hold on missing evidence by the recheck date. A stale, expired or incomplete pair cannot qualify. These rules describe simulation behavior only. |
| Best path within the supplied graph | `Bound.lean` checks a signed allowance at each vertex. An edge’s gain plus its destination allowance cannot exceed the source allowance. A legal stop must allow at least zero more reward. The chosen walk attains the start allowance, bounding every walk from that start. Required work may force a negative outcome. |

`observe.mjs` imports the same TypeScript used by Plan, Compare paths and Systems. For an export it recomputes rates, score, cost, trace and unconstrained choice of order under the saved pins. For the example it also exercises four paths, the missing-versus-zero distinction, one blocked order and eight guard cases. Python independently rebuilds the graph from those rates and checks reachable state and transition counts. Lean checks the emitted schedules, aggregated cents and bound. No proposal text becomes Lean source. The proof boundary starts at the supplied weekly rate table and graph. The tests cover the adapter and search independently.

The default replay rejects eleven planted false claims, including overlapping sales, an early start, a lost receipt, stale evidence and a one-cent underestimate of the winner. The signed tests also replay a mandatory loss and a zero-build hold. Narrow a very large shortlist if the local runner cannot elaborate its entire graph in time. A timeout cannot produce a receipt.
