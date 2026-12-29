# Research model verification

`Research.lean` states the research model's rules ([MODEL.md](../../../docs/concepts/MODEL.md)) and checks every status. `scripts/model.py status` certifies each `STATUS.json` it writes and `scripts/model.py plan` certifies each window plan; the receipt is stored at `STATUS.json` `certificate`. To replay a summary by hand:

```bash
python3 -I scripts/model_verify.py summary.json [--proof-output Status.lean]
```

The runner is the repo's one Lean runner, [`tools/lean-runner`](../../../../../tools/lean-runner/README.md): it pins Lean 4.33.1 (`~/.elan/toolchains/leanprover--lean4---v4.33.1`; `VROOLI_LEAN` selects another install of the same version). It compiles the plan kernel, [`tools/plan-kernel/Kernel.lean`](../../../../../tools/plan-kernel/README.md), from its source (the checker starts `import Kernel`), then imports the compiled checker into a fresh snapshot with the summary as Lean data, a `#eval` that names every failing row, a `decide +kernel` theorem that `certificateValid` holds, and `#print axioms` for that theorem and every proved rule. The receipt binds the checker (`checker_sha256`), the kernel (`kernel_sha256`), the witness and the summary by SHA-256 and keeps the axiom audit. A failing row, an axiom outside `propext`, `Classical.choice` and `Quot.sound`, or a missing toolchain is never reported as verified: the status is `refused` (with the failing rows) or `unverified` (Lean did not run; `status` keeps the previous verified receipt under `last_verified`, and `model.py certify --stale` lists what needs certifying again).

The runner can reuse the compiled checker when the toolchain, kernel and
checker sources match. Each invocation checks the new witness and repeats
the axiom audit. `proof_sha256` always identifies the standalone replay
source containing both checker and witness. Use `--proof-output` to compile
that source directly without reading the build cache.

## Proved once

Names with `PlanKernel.` are the kernel's: every plan shares them, and `Research.lean` imports them rather than restating them.

| Theorem | States |
|---|---|
| `unpublishableNeverReady` | a work whose candidate the operator called unpublishable is never ready |
| `tierNeverDrops` | when every previously frozen tier is kept frozen with its items, no lane's bar falls |
| `frozenTierAcquired` | in a valid certificate, every item of every frozen tier has a local copy |
| `noRuleWaitsOnOperator` | every open workstream has a move now; the summary has no operator-pending field |
| `planFitsWindow` | whole owner shares, `min(remaining, window / owners)`, never exceed the window |
| `planAtMostOwners` | a window plan chooses at most one workstream per owner |
| `urgentNeverPassedOver` | in a valid plan, a behind or at-risk workstream with a positive share is chosen whenever one that is neither is chosen |
| `PlanKernel.behindNeedsBothDays` | a workstream is called behind or on time only with a needed-by day and a projection; behind means the projected day is later, or the projection is beyond the horizon |
| `PlanKernel.projectValid` | every projection within the horizon is a range with earliest ≤ expected ≤ latest that ends within a century |
| `PlanKernel.beyondClass` | a projection beyond the horizon is behind any needed-by day, and without one ranks as an unknown projection does |
| `PlanKernel.beyondNeverPushed` | work beyond the horizon with a needed-by day is never pushed as if on pace |
| `PlanKernel.needTotal` | every projection, needed-by day and basis has exactly one need: measure, unblock, respond or push |
| `PlanKernel.unknownNeedsMeasure` | an unknown projection or needed-by day needs `measure` |
| `PlanKernel.guessNeverActs` | behind or at risk on an `assumed` or `unknown` basis needs `measure`, never `unblock` or `respond` |
| `reachAllPassFinishes` | a reach workstream whose cells all pass is finished (or watching) |
| `answerSeparatedFinishes` | an answer workstream whose decision blocks are all separated is finished |
| `unknownRequiredMeansMeasure` | an unknown or stale required reading gives `measure` (when no closure entry holds) |
| `ruleTotalFirstRung` | the move rule is total and stops at the first rung that holds |
| `PlanKernel.unknownPropagates` | a sum with an unknown term is unknown |
| `PlanKernel.currenciesNeverAdd` | two amounts in different currencies have no sum |
| `PlanKernel.staleIsUnknown` | a value past its recheck moment (a reading older than its stale limit) is not known |
| `overrideHasReason` | a move line that overrides the rule is valid only with a reason of 8 or more characters |
| `terminalNeedsOperator` | a terminal Decided state was terminal before closure, or a `decide` (not continue) made it, naming the hash of the packet that was newest and fresh at that moment; landing or handing over also needs a complete packet whose gates pass |
| `askingNeverIdles` | while asking, a workstream has a move: `watch`, or a climb pushes at the ask share |
| `continueResets` | after a `continue` with a new target, with nothing changed since, the closure entry does not hold |
| `freshAsking`, `staleReentersProving` | asking needs a fresh, complete, passing, asked packet; a stale packet returns to proving while the entry holds |
| `itemSetNeverShrinksSound` / `dropAndSplitHaveReasonsSound` | a previously live item cannot disappear without a drop event, and drop/split events carry at least 8 reason characters |
| `doneNeedsIndependentVerifySound` | a done item has a different verifier, an evidence hash, submit before verify, and a proof rerun after submit |
| `dispatchBoundedSound` / `unknownNeverActsSound` | dispatch count is bounded by `min(cap, ready, quota_slots)`, shared scope paths are refused, and unknown quota, route, or age permits no dispatch |

## Checked per status (`certificateValid`)

- Each workstream: the state and requiredness of its four readings (roles table, `requires` overrides, stale limit); critic calibration (its basis: the operator's separated ratings in his order, with half-point ties, or without them at least four fifths of three or more seeded defects found; no win or tie against a reference without a cited page or timestamp; when reference items are scored, references above every version unless a cited win excuses it; unpublishable versions never winning and below every reference); the bar verdict, met when any work's candidate is ready, counting a tie as half a win; the finish state (decided state, with every workstream of a retired topic retired; reach cells; every decision block; run band); the rung, from failures, regressions, failing guard checks, own or topic blockers owned by the workstream or topic, debt interest, limits (including the topic spend caps) and flat attempts; and the move.
- Each recipe card, per currency and for hours: base plus units × cost per unit × tries per kept unit, unknown with any unknown part.
- Each workstream's pace, with dates as day numbers, is the kernel's `project`: the remaining hours range (size less hours spent) at the hours per week, ceil(hours × 7 / hours per week) days each way; the expected day is today when the measure has nothing left, today plus floor(70 × remaining / (rate per 10 h × hours per week)) at a positive measured rate (widening the range when outside it), else the range's midpoint; unknown when the hours per week are unknown or not positive; `beyond` (no dates, a known state) when it ends past a century. Its basis (`measured`, `assumed`, `unknown`), `behind` (expected > needed-by, or beyond with a needed-by; unknown without a needed-by day or a projection) and need are re-derived too.
- Each window plan, in hundredths of an hour with dates as day numbers: rows in the rule's order, re-derived from each row's projected day (or beyond), needed-by day and today (behind, then at risk, each soonest needed-by first, then MODEL position, a needed-by day breaking a tie, then topic order); down that order, while owners remain, a workstream whose `min(remaining, window / owners)` is positive gets exactly that, every other gets 0 and carries over; at most `owners` chosen; the total never exceeds the window.
- Every tier frozen in the previous status is still frozen with the same lane, number and items. Attaching a local copy to an item changes none of them.
- Every item of every frozen tier has a local copy. A refusal names each one without a copy.
- Every recorded override carries a reason.
- Item history, done-item verification, and packet dispatch facts are re-derived from the explicit `item_history`, `verifications`, and `dispatches` witness rows; their named failure rows are included in the same Lean certificate.

- Each workstream's closure (SPEC §7): the entry (reach: every finish check passes with no regression; answer: done; run: band held; climb: bar met at its target or top tier; any shape: rung 5 with every route tried, or the topic spend cap reached), the closure state from its newest packet's freshness, gates, completeness and ask, the move it gives (`prove`, then `watch` or a climb's `push` at the share), the ask default, and that a terminal Decided state is justified.

## Outside the proof

Whether a reading is true. Sources, dates and staleness carry that. The facts `model.py` extracts from readings are also outside: which line is latest for a key (a later verdict replaces an earlier one), ages, which win cites pages (`#p=`, `#page=` or `#t=` in its source), which cells passed before, the chosen critic and route, each work's newest kept version, the topic's spend total, which reference items and corpora have a local copy, and each corpus's age and state. The rate per 10 hours, the hours spent and the hours per week are supplied numbers (taken from readings); the explain text is not certified. Closure's extracted facts are outside too: which proof packets still match their SHA-256, the workstream's event count and newest time at each moment, which workstreams the previous STATUS already had terminal, and whether a climb's target or top tier is met.

Planted-fault canaries live in `scripts/test_model.py` and `scripts/test_model_verify.py`: a flattering critic, weak references, an over-full window, a reading with no source, a stale money card, a ready verdict on an unpublishable version, an override without a reason, a dropped tier, a frozen item with no local copy, a tampered rung and an unknown cost claimed known.
