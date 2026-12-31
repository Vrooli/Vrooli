# The research model

Every research topic describes its work in one data model, and one evaluator turns that model into status and a next move. Supervisors, owners, the steward, the money model and the weekly report all read the result. No agent rebuilds "where are we?" from prose. This page is the standard. The data shapes are in [`model.schema.json`](../../skills/research-coordination/references/model.schema.json), the evaluator is [`model.py`](../../skills/research-coordination/scripts/model.py), and the rules are proved in [`Research.lean`](../../skills/research-coordination/verification/Research.lean).

Design record: `.vrooli/work/research-model/` (pages `index.html`, `part-2.html`, `part-3.html`; `PLAN.md`; `LEDGER.md`).

## Why

Before this model, no workstream had a finish line a machine could check. Supervisors spent about 31% of their attention on record-keeping. Nobody recorded what a book or film cost to make. The money model had no making cost. A commission could promise 860 hours of work in a 90-hour window. The model makes each of these a computed fact, and makes "unknown" visible instead of silent.

## Files

Each topic has a `model/` folder.

| File | Kind | Writer | Holds |
|---|---|---|---|
| `MODEL.json` | definitions | the topic's owners and architect, rarely | workstreams and their five slots, capabilities and routes, reference tiers and corpora, checks, options, band |
| `readings.jsonl` | events | `model.py collect` from the tools' own records; `model.py reading` for a sourced measurement no tool makes | one measurement per line |
| `moves.jsonl` | events | `model.py move`, by owners at each checkpoint and by `closeout.py` when it resolves a held commission; never at packet build | what the rule said, what was done, and the reason for any override |
| `BUDGET.json` | definitions | the portfolio steward only | the budget card: the plan's date for each reference the topic serves, and the most a unit may cost |
| `STATUS.json` | computed | `model.py status` only | everything below; certified by Lean |

Operator ratings and critic verdicts stay in the deliverable records, which remain their only owner. Readings point to them. `MISSION.md` keeps the operator's words, the end state, mode, boundaries, exemplar and traps. Its scorecard and workstream tables live in `MODEL.json`, and the topic's `README.md` carries a generated status block.

## Five slots, four shapes

Every workstream fills five slots:

- **Measure:** the number that shows progress, with its unit.
- **Judge:** what produces that number and keeps it honest.
- **Pace:** the expected gain per 10 agent-hours, as a guess until measured.
- **Finish line:** where the work stops, by shape.
- **Serves:** what it serves in the portfolio plan, as typed references in the plan kernel's one grammar ([`tools/plan-kernel`](../../../../tools/plan-kernel/README.md)): `step:O3:M2`, `line:O3`, `cap:cap.book-engine` or `goal:monthly-income`, each with an optional `why`. The date lives in the plan, never here.

The shape decides what the measure is and how work ends.

| Shape | Measure | Judge | Finish line |
|---|---|---|---|
| `climb` | blind win rate against the current frozen reference tier, with no critical defects | a fresh critic calibrated on absolute ratings or frozen anchors | none. When the rate reaches the bar, the next tier is frozen; the bar never drops |
| `reach` | checks passed on real targets | the checks themselves (test commands, test-genie suites, device runs) | every check passes on every target, then watch for regressions |
| `answer` | each option's low–high range against the decision line | the proof checker, the income engine, or measured inputs | the leading option cannot be overtaken (ranges separated), or every input that could change the answer is measured |
| `run` | output per period against its band | counted outputs, with a quality floor | held inside the band for `hold_periods`, then handed to operations |

A topic mixes shapes across its workstreams. A workstream whose measure cannot be stated yet is `define`. It is a short Answer-like workstream that ends when the measure exists. Such a workstream is never shrunk.

Some details the shapes rely on:

- **Checks on other shapes.** Checks can attach to any shape. For reach they are the measure and the finish line. For the other shapes they are guards, and a guard that fails or regresses sends the workstream to rung 2.
- **Answer decisions.** Answer decisions are blocks in `options[]`: `{id, workstreams, source, decision: {line, unit, better, by?}, items?}`.
  - Several workstreams can share a block. For example, the income model's PA2 holds the options and PA3 measures the inputs that could change them.
  - A workstream can be in several blocks, and it finishes only when all of them are finished.
  - `items` are left out when `source` already holds the options, so the list is never copied.
- **Climb references.** References are frozen tiers, optionally per `lane` (for example workbook or picture book).
  - A tier is frozen when it has both `frozen_on` and `frozen_by`. An unfrozen tier is a candidate pool and is never scored.
  - A lane's bar is its highest frozen tier.
  - A frozen tier can never be unfrozen or removed, and it keeps its items, so the bar never drops. Attaching a local copy (`path`) to an item is the one permitted edit, because it changes no item and makes the reference citable.
  - An item is acquired when its `path` (absolute, or relative to the topic folder) is an existing file or folder, so a critic can cite it by `#p=` or `#t=`. A URL alone is not a copy. Every item of a frozen tier must be acquired: `model.py check` fails on one that is not, and Lean refuses the status, naming it. In an unfrozen tier, `check` only warns: acquire before freezing. Status lists the items without a copy per tier as `unacquired`.
- **Reference corpora.** `references.corpora[]` registers the distilled knowledge a topic draws on: `{id, path, purpose, refreshed_on, stale_after_days?, lanes?, workstreams?}`. Corpora are never scored.
  - Status gives each one's age and state: `missing` without a local copy, `stale` once it is older than `stale_after_days` (90 by default), otherwise `current`.
  - A stale or missing corpus is a gap, and `model.py explain` prints one line for it. It never changes the rung.
- **Blockers.** `blocked_by: [{what, owner, since?, ref?}]` can sit on a workstream or on the whole topic.
  - A blocker the topic owns sends the work to rung 2.
  - A blocker someone else owns is shown as a gap with its owner, and nothing waits on it.
  - Use `ref` for the exact operator decision ID. `model.py explain` surfaces standing operator holds with matching recorded answers for owner recheck. Check the answer scope and remaining evidence before changing a hold.
- **Retirement.** A topic's `retired: {on, why, reopen_if?}` replaces the MISSION `Retired:` line. A retired topic has no moves, and no window plans hours for it.
- **Spend cap.** A topic's `limits.total` caps total spend in a currency. Over the cap, rung 4 applies to every open workstream.
- **Landed workstreams.** A `landed` workstream landed before the model existed. It needs only its core fields.

## Four readings

Every run of a recipe gives four readings. A missing value is `unknown`, never zero.

| Reading | Metrics |
|---|---|
| `good` | win rate, critic score, checks passed, range, output count |
| `cheap` | cost per unit in separate currencies: `cash_usd`, `quota_pct`, `gpu_s`, `operator_min`. Currencies are never added without a stated rate. |
| `fast` | hours per unit (`agent_h`, `wall_s`) and `loop_h`, the time for one experiment to get a verdict |
| `sound` | landing reviews passed, and retry-loop interest (`interest_h`): active time from a failed tool step to the next success of the same tool family, collected from settled commission transcripts |

The debt-interest ratio uses those collected retry-loop hours over the workstream's recorded active hours in the same seven-day window. It does not estimate all time spent fixing, rerunning, or working around problems; only the collector's defined failed-step-to-next-success spans count.

The role of each reading depends on the shape.

| Shape | good | cheap | fast | sound |
|---|---|---|---|---|
| climb | goal | limit (budget card) | limit | floor |
| reach | goal | limit only when a check names it | limit only when a check names it | strictest floor |
| answer | goal | value-of-information stop | light | light |
| run | floor | goal | goal | strictest floor |

A reading whose role is goal, limit or floor is **required**. A required reading that is unknown or stale makes the next move "fix the measuring". A `sound` reading (debt interest) is not required before the workstream has any recorded active hours or another measured reading: there is no recorded work yet from which to measure retry loops, so it is not yet applicable rather than a missing measurement. An explicit workstream `requires` override still wins.

### Run and audit a Reach check

Start with `model.py explain --topic T --json` and follow the named check and target. An unrun cell without a command or results rule needs an owner binding or exact source evidence. Use `model_checks.py run --topic T --check ID --target TARGET --json` for one bound cell. Read the row's value and receipt; an exit of zero can accompany a measured failure. A refused or unavailable check supplies no new verdict. Use `model.py status --topic T` to write and certify the new status.

Each Reach cell in computed status retains the source and timestamp of its latest verdict. Unrun cells have no verdict source. Follow the receipt to confirm it covers the exact check, target and version when present. Lean certifies the derived status from its inputs. The receipt supplies the measurement evidence.

## The next move

The evaluator stops at the first rung whose condition holds. Agents spend their time where the state of the work calls for it, with no fixed shares.

| Rung | Move | Condition |
|---|---|---|
| 1 | `measure` · fix the measuring | a required reading is unknown or stale, or a critic judge has not passed calibration |
| 2 | `fix` · fix what fails | 3 or more failures in the last 10 runs, or a check that passed now fails |
| 3 | `clean` · clean up | debt interest above 25% of the hours in the last 7 days of work |
| 4 | `cheapen` · make it cheaper or faster | a cost or time reading above its limit |
| 5 | `route` · try a new route | 5 kept attempts in a row without a gain in the measure |
| 6 | `push` · push quality, the next check, the biggest swing or the rate | otherwise |

The rung thresholds (`3 of 10`, `25%`, `100%`, `5`) are defaults; a workstream may override them in `MODEL.json` `rule`, and the override is visible in status. An owner may do something other than the rule's move by recording a reason (`model.py move --did X --reason "..."`). Status scores each override later: did the measure move more than the rule's move would have? A finished workstream has no move. A Reach workstream that has finished moves to `watch`, and a regression sends it back to `fix`.

## Pace across windows

A workstream sized at hundreds of hours spans many windows. Status keeps the following from readings, not from the window. The projection, behind, at risk and need are the plan kernel's, the same rules the steward uses:

- `hours_spent` (agent hours attributed to the workstream) and `hours_per_week` (those of the last 28 days, over 4);
- `rate_per_10h` (measure gained per 10 hours, over the last readings) and `remaining` (measure still to gain);
- `remaining_hours`: `size_hours` less `hours_spent`;
- `range` (`earliest`, `expected`, `latest`): `remaining_hours` placed at `hours_per_week`, as the steward's scheduler places work. The expected day comes from the measured rate when it is positive, and otherwise from the midpoint of the range. A measured day outside the range widens it. `projected` is the expected day. Both are unknown without hours in the last 28 days;
- `beyond_horizon`: true when, at this pace, the work does not finish within 100 years. It is a known state, not an unknown: `range` and `projected` are null, the basis stays `measured` or `assumed`, and the workstream is behind any needed-by date. When under one hour has been recorded the words say "not enough recorded time for a pace" instead of presenting a 100-year forecast: that is a sample limit, not a pace;
- `basis`: `measured` when a measured rate sets the expected day, `assumed` when only the size does, and `unknown` without a projection;
- `needed_by` (the soonest date the budget card gives for the workstream's references; unknown without a fresh card, while the projection still stands);
- `behind`, which is true when `projected` is later than `needed_by`, or when the workstream is beyond the horizon and has a `needed_by`;
- `need`: `measure` when the projection or the date is unknown, or when the workstream is behind or at risk on an assumed basis; otherwise `unblock` when behind, `respond` when at risk and `push` for the rest.

A commission window gets hours, not a promise to finish. `model.py plan --hours H --owners N` ranks the open workstreams in this order:

1. behind, by needed-by date, soonest first;
2. at risk, by needed-by date, soonest first. A workstream is at risk when it has a needed-by date and either its pace is unknown and the date is within 21 days of today, or its projected date comes within 7 days of the date;
3. the rest, in MODEL order, which follows the mission's priority order. In a window over several topics, each topic's first workstream comes before any topic's second, and a needed-by date breaks a tie.

The rung decides which move a workstream makes, never whether it gets an owner, and remaining size plays no part. The plan gives whole owner-shares to at most N workstreams and never allocates more hours than the window has. Each chosen workstream gets `min(remaining, H/N)` hours, so a workstream that is nearly finished is still chosen. A workstream that is not chosen carries over to the next window unchanged.

Lean certifies pace as well, through the kernel's `project`, `behind` and `need`. When an input is unknown, the result is unknown. Nothing is dropped or shrunk, and hours are never spread so thinly that no workstream can move.

## Capabilities and routes

A capability is something that can be made more than one way, such as pictures, narration, a render or device control.

- **Routes.** Each route names its tool and anything that blocks it.
- **Drivers.** Drivers change how many units a deliverable needs. A numeric driver (such as `pages`) multiplies units. A choice driver (such as picture size) carries a multiplier per option, and may block some routes for some options.
- **Status.** For each route, status keeps the measured quality, the cost per unit in each currency and the time per unit, each with its source readings. The routes chart draws cost against quality for any setting of the drivers.

## Money cards

- **Recipe card.** Research writes it to the steward: `STATUS.json` `recipes[]`. For each deliverable kind it gives cost per unit by currency, hours per unit, quality, the date measured and the source readings.
- **Budget card.** The steward writes it to research: `BUDGET.json`. It gives the date of each served reference that has one (an open step's wanted date or an open goal's date; done and option steps give none) and the most a unit may cost under a line's rule.
- **One owner.** Each number has one owner. The other side reads it by reference. A number older than its `stale_after_days` reads `unknown`.

## Climb judging

- **Scale.** Both judges’ scores keep their [recorded scale](../../../../tools/deliverable-records/README.md#judges-scales-and-blind-comparisons). Use `relative` preferences to improve the next attempt within a study. Only `absolute` scores compare work with real releases. An unstated scale or a denominator such as `score/10` gives no calibration credit. A later scale correction applies to that judge’s latest score on the exact version.
- **Calibration.** Status shows the basis in `calibration_basis`. A craft critic can calibrate without waiting on the operator.
  - **Operator.** Count pairs both judges scored on the absolute scale. The operator’s scores within 0.5 are ties. One clear pair establishes the basis and the critic must order every clear pair correctly.
  - **Anchors.** Without a clear pair, use at least three absolute scores on each side of the lane’s frozen anchors. Vetoed versions count on the lower side. Every scored upper anchor must outrank every scored lower anchor regardless of basis.
  - **Seeded defects.** Finding at least 80% of at least three planted defects can calibrate a soundness judge only. Without sufficient evidence a critic sends the workstream to `measure`.
  - **References and vetoes.** Each win or tie against a frozen reference cites pages or timestamps (`#p=` or `#t=`). Reference scores must exceed ours unless a cited result on a kept version with zero critical defects justifies an exception. An operator veto (`publish_as_is: false`) applies on every scale. A vetoed version can never be ready, win or tie against a reference, or score as high as a reference.
- **Readiness.** A tie counts as half a win. Readiness is measured separately for each work, as `<work>@<version>`: each has its own best kept version, candidate and blind win rate against its lane's current tier, with the uncertainty shown. The workstream's measure is its best work's rate. For each key, the latest reading wins, so a keep decision or scale stated later replaces the earlier one.
- **Raising the bar.** When the bar is met, the evaluator says `raise-bar`. The next tier is frozen by someone other than the maker, before production.
- **Scope of a verdict.** Put the works a judge scores in `judge.deliverable_ids`. Put related studies, components and comparison sets in `judge.feedback_only_ids` to keep their revision notes available in packets and explanations. This takes precedence for the same ID in both lists. A cover can inform the book owner and count toward a separate cover judge. Only verdicts on the overall work contribute to that work’s score. Checks of individual aspects such as file integrity remain in the source records. Changing scope also filters previously imported verdicts at read time, preserving the original ledger.
- **Version anchors.** `deliverable-records anchors` lists the following, and every critic brief reads them:
  - his rated versions in his exact words;
  - his open problems;
  - the best kept version;
  - the current candidate.

## Proof

`Research.lean` states the rules and checks every status. These statements are proved once:

- A version the operator called unpublishable is never ready.
- The reference tier never drops.
- Every item of a frozen tier has a local copy.
- No rule waits on the operator.
- A window plan never allocates more hours than the window has, and gives at most one share per owner.
- A behind or at-risk workstream is never passed over in favour of one that is neither.
- A Reach workstream whose checks all pass is finished. An Answer workstream whose ranges are separated is finished.
- A required reading that is unknown or stale yields `measure`.
- The move rule is total and picks the first rung that holds.
- An unknown stays unknown through every sum, and currencies never add.
- A stale number is unknown.
- Every projection is a valid range, every level has exactly one need, and a guess is measured before it is acted on.
- An override carries a reason.

The per-status certificate re-derives every workstream's move, finish state and pace, and every recipe card, from the frozen inputs. The following planted faults must be refused:

- a flattering critic;
- weak references;
- a frozen reference item with no local copy;
- an over-full window;
- a reading with no source;
- a stale money card;
- a ready verdict on an unpublishable version.

Outside the proof: whether a measurement is true. Sources, dates and staleness carry that. Whether a reference item or corpus has a local copy, and each corpus's age, are also outside: `model.py` finds them. Lean checks that list for frozen tiers, and no rung reads them.

## Guards against ceremony

- **Records come from tools.** A hand reading needs a source file and is counted as `manual`. Keep each source in a stable, versioned location. The recorder saves its SHA-256 digest. If the file changes or disappears, model checks flag and exclude the reading until the recorded bytes are restored. Older readings without digests retain their original meaning. Use `--field` only for additional fields. Status shows the share of readings that are manual.
- **Record-keeping has a limit.** It stays under 10% of an owner's or supervisor's hours. The `sound` reading of research itself measures it.
- **Numbers are kept only while useful.** A metric that predicted nothing for four weeks is flagged for removal.
- **The required minimum is small.** Four readings and one move per workstream; everything else is optional.
- **Topics customise through data, never with chart code of their own.** A topic that seems to need its own chart is missing a standard shape.

## Commands

```
python3 -I scripts/model.py check  [--topic T]      # validate MODEL.json, readings and moves
python3 -I scripts/model.py status [--topic T]      # recompute STATUS.json (and the README status block); certify with Lean
python3 -I scripts/model.py explain --topic T       # one line per workstream for a supervisor or owner
python3 -I scripts/model.py gaps [--topic T] [--json] # every gap grouped by the action that closes it
python3 -I scripts/model.py collect [--topic T]     # pull readings from the tools' records
python3 -I scripts/model.py move --topic T --ws ID --did MOVE [--reason TEXT] [--hours H]
python3 -I scripts/model.py reading --topic T --ws ID --reading R --metric M --value V --unit U --source PATH
```

`research-desk model <verb>` runs the same script.
