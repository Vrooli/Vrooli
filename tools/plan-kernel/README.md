# Plan kernel

The types and rules that the portfolio steward and Research Desk share, defined once:

- `plan_kernel.py` is stdlib Python and uses exact `Fraction` wherever a value feeds Lean.
- `Kernel.lean` proves the same rules.
- `kernel.schema.json` gives their JSON shapes.
- `events.py` gives one event shape over the plan's history logs.

Callers load it by path. The steward uses `steward_runtime/repo_tools.load("plan-kernel", "plan_kernel")`. Research Desk uses `model_verify.tool("plan-kernel/plan_kernel.py")`. Repo code never imports from the portfolio.

## `plan_kernel.py`

| Name | Rule |
|---|---|
| `Ref`, `Ref.parse`, `RefError`, `REF_PATTERN` | One reference grammar. Kinds: `step:<line>:M<n>`, `line:<line>`, `goal:<id>`, `cap:cap.<id>`, `risk:<line>:R<n>`, `route:<line>:H<n>`, `proposed:<line>:P<n>`, `work:<topic>:<ws>` (a research workstream), `work:<line>:<row>` (a line's own Work row: an idea, a delegation, the operator), `topic:<slug>` and `none`. Topic slugs are lower case and line ids upper case, so the two `work` forms never collide. A line id is `^[A-Z][A-Z0-9]{0,15}$` (O1 to O15, PARTNER). `str(ref)` is canonical. Every JSON Schema copies `REF_PATTERN`, and `test_plan_kernel.py` lists each copy and pins that it equals the pattern. |
| `BASIS`, `weakest` | One grade scale, best first: `measured`, `sourced`, `assumed`, `unknown`. `weakest` returns the worst grade, and `unknown` when given none. |
| `q`, `total` | A JSON number read exactly. Any unknown part makes the total unknown. |
| `Money`, `add`, `CurrencyError` | Amounts add only in the same currency. There is no conversion. |
| `state(as_of, recheck_by, today)` | Returns `unknown` when there is no value and `stale` once the recheck moment has passed, so a stale value is never `known`. Any one ordered frame works: dates, times, or seconds since the reading. |
| `day`, `DayRange` | Day numbers (`date.toordinal()`). A `DayRange` is `earliest ≤ expected ≤ latest`, with `to_json`/`from_json`. |
| `duration_days(hours, hours_per_week)` | ceil(hours × 7 / rate), the steward scheduler's agent-hour duration. `None` in gives `None` out, and so does a rate that is not positive. |
| `project(low, high, hours_per_week, today, rate=None, remaining_measure=None)` | earliest and latest place the remaining hours range at the weekly rate. expected is set by a measurement when there is one: today when the measure has nothing left, or floor(70 × remaining / (rate × hours per week)) at a positive rate. Otherwise expected is the range's midpoint. A measured day outside the range widens it. A finish more than `HORIZON_DAYS` (a century) away is `BEYOND`: a known state with no dates, because "it does not finish within 100 years at this pace" is the fact a supervisor most needs, and unknown would hide it. `projection_json` writes a projection as `range` (or null) and `beyond_horizon`. `measured_expectation` says whether a measurement set the expected day. |
| `behind`, `plan_class`, `plan_key`, `RISK_DAYS_*` | `behind` is true when the projected day is after the needed day or the projection is `BEYOND`, and `None` without a needed day or a projection. `plan_class` returns 0 behind, 1 at risk, 2 the rest; `BEYOND` without a needed day ranks as an unknown projection does. At risk means the needed day is within 21 days of today while the projection is unknown, or within 7 days of the projected day. `plan_key` orders behind, then at risk, each by needed day; then the rest by position, with a needed day breaking a tie. |
| `need(projected, expected_by, basis)` | A total function; the projection is a day, `BEYOND` or `None`. It returns `measure` when either is unknown, or when the level is behind or at risk on an `assumed` or `unknown` basis. Otherwise it returns `unblock` when behind, `respond` when at risk and `push` for the rest. |
| `stalled(moved, n)` | True only when at least `n` judged runs exist and the last `n` all moved nothing; `n` must be a positive integer. The ladder and Research Desk use this same predicate. |

## `Kernel.lean`

Namespace `PlanKernel`. The theorems:

- `unknownPropagates`
- `currenciesNeverAdd`
- `staleIsUnknown`
- `projectValid`: every projection within the horizon is a valid range that ends within it. `project` returns an `Estimate DayRange` (`unknown`, `beyond` or `known`); an `Option` coerces to an `Estimate`, so a checker whose days are never beyond passes `Option Nat`.
- `behindNeedsBothDays`: behind or on time needs a needed-by day and a projection.
- `beyondClass`, `beyondNeverPushed`: beyond is behind any needed-by day and is never pushed.
- `sortedHead`: in a list sorted by a key that starts with the class, no later row has a smaller class. With `planKeyClass` it gives urgent work first.
- `needTotal`
- `unknownNeedsMeasure`
- `guessNeverActs`

A checker starts with `import Kernel` and passes `imports=[Kernel.lean]` to [`tools/lean-runner`](../lean-runner/README.md). The runner compiles the kernel from its source on every run and returns its SHA-256 for the receipt. Research Desk's `verification/Research.lean` is the first checker that imports it. The steward's Lean checkers are frozen, because stored receipts replay against them byte for byte, so they still carry their own copies of `total` and the money rule.

## `events.py`

`read(log_kind, path)` yields an `Event(at, subject, kind, value, source, line)` for each row of a history log, one per newline (a U+2028 inside a JSON string is not a line break). A row that is not JSON, or lacks a field its log needs, becomes a `Finding(log, path, line, problems)` and is never dropped. `validate(log_kind, row)` lists the problems in one row.

- The log kinds are `milestone_dates`, `goal_dates`, `forecasts`, `outcomes`, `worklog`, and a research topic's `readings` and `moves`.
- The subject is a `Ref`. It is `None` when a row names nothing the grammar knows, such as a packet's own line name.
- The value is the rest of the row, untouched.
- History files are never rewritten; readers only project them.
- Research Desk's `model.py` reads `readings.jsonl` and `moves.jsonl` through `read`, then holds each event to its schema shape.
- The live homes are the steward's logs and each topic's `model/readings.jsonl` and `model/moves.jsonl` (5 Dec: 4,814 rows across the seven logs, all events). Copies of those files reached through symlinked evidence, corpus or replay folders inside a topic (for example `debt-reduction/evidence/`, `design-to-implementation/background/`) are other homes' data or test fixtures, and are out of scope on purpose: a reader projects the file it is given, and nothing walks topic folders for them.

## Tests

```sh
python3 -m unittest discover -s tools/plan-kernel
```

Lean proofs are checked whenever a checker that imports the kernel runs, for example Research Desk's `test_model_verify.py`.
