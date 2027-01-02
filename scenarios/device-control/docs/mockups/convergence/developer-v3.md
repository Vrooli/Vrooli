# Device Control · Developer experience, Design B v3

Open [Library](devices-v3.html#library) locally. All data and prices are illustrative. Reload to reset. No commands, hosted sessions, purchases, model calls or schedules execute. Configuration affects the preview, not the fixed sample report. This is an interface study, not evidence of live validation.

## Product walkthrough

1. [Library](devices-v3.html#library) → New → End-to-end suite. Select cases. Change the case count and targets to see the execution count change. Search across folders, star items, and organize references in nested folders. Linked scenario tests remain in their repositories.
2. [Configure run](devices-v3.html#configure) → Environments → Evidence & AI. Compare an online baseline with a connection drop. Set a maximum inference cost. Inspect the plan before launch.
3. [Report](devices-v3.html#report) → Diagnostics. Distinguish the expected offline failure from the unexpected server error after reconnection. A target that disconnects before capture has no verdict.
4. [Usability](devices-v3.html#usability) → Show model assumptions. A matched control trace is separate from the failed offline run.
5. [Schedules](devices-v3.html#schedules) → New schedule. Try a suite, action or agent goal. Inspect the next run, time zone, missed-run handling and cost ceiling.
6. [Compute](devices-v3.html#compute). Compare owned and rented capacity. Explore expiry and deletion. UI rates are invented for comparison.

## What owns each decision

| Owner today | Preserve in the merger |
|---|---|
| [Test Genie workflow phase](../../../../test-genie/docs/phases/workflow/README.md) and Workflow Health | Catalog integrity, case-to-requirement links, safe mutation, execution and evidence. Validate separately from actually executing. |
| [UI Health experience phase](../../../../test-genie/docs/phases/experience/README.md) | One served-UI verdict covering runtime interaction, layout, captured artifacts and UI contracts. Missing runtime evidence cannot pass. |
| [Experience Manager](../../../../test-genie/docs/phases/experience-contract/README.md) | Authored experience intent. Reconcile expected journeys without issuing a competing runtime verdict. |
| [Performance Health](../../../../test-genie/docs/phases/performance/README.md) | Comparable build and runtime measurements and Lighthouse budgets. Keep throttling conditions and browser versions in the report. |
| Device Control, proposed | Resolve targets and sessions, execute cases, emit observations and correlate evidence. Present provider results without duplicating their rule engines. External users should be able to run a selected check without adopting Vrooli’s entire scenario lifecycle. |

## Production contract to design next

Store each asset with a stable ID, revision and owner. A folder holds references. A suite specifies setup, cases, order, isolation, teardown and assertions. A validation profile specifies evaluators, budgets, required evidence and exclusions. A run freezes the exact revisions, environment matrix, artifact policy and model routing. A retry links back to the first attempt. Maintain a raw event timeline with stable frame, action, network and assertion IDs. Keep redacted exports separate from raw evidence.

Before execution, distinguish incapable targets from broken instrumentation. Required unsupported profiles block launch. Report partial captures as not evaluated, never passed. Suppress expected errors by operation, route and time window rather than global ignore lists. Only gate on independently reproducible signals. Record per-target skipped, failed, passed and unevaluated counts.

**Proposed check families**

- Correctness and safety. Assert visible outcome and relevant persisted side effect. Protect reset, fixtures and isolation. Never retry an ambiguous write blindly.
- Accessibility. Scan meaningful states, overlays and focus changes. Include a keyboard journey and manual assistive technology review. [W3C evaluation guidance](https://www.w3.org/WAI/test-evaluate/tools/selecting/).
- Reliability. Capture uncaught exceptions, failed requests, duplicate writes, degraded states and recovery. Exercise partial loss, stale caches, timeouts, offline start and reconnect. Keep the control transport out of simulated failures.
- Performance. Use separate matched runs for Lighthouse and timing. Record the baseline, variance and regression budget. Do not mix cold with warm, emulated with physical, or offline with online. Test under actual resource pressure before claiming real-device equivalence.
- Effort. Compare click/tap count, tab stops, target geometry, errors and backtracks per completed journey. Retain viewport geometry and actual input origin. A DOM click has no observed pointer path. Label distances inferred from coordinates. Exclude synthetic cursor presentation and human waiting time.
- Predictive usability. Start with directional [pointing difficulty](https://www.yorku.ca/mack/hcii2018.pdf#page=5) and a documented expert action sequence. Calibrate separately for mouse, touch, keyboard and gamepad. Validate predicted direction against held-out human tasks, including users of assistive technology. Display confidence and counterexamples before recommending a redesign. No universal UX score.
- AI. Default to deterministic checks. Use a local model or approved AI Gateway route for evidence-grounded hypotheses. Show exact artifacts leaving the host, estimated spend, model revision and evidence links. Require a separate decision before sending sensitive artifacts. Preserve a useful report when a model fails or money runs out.

**Scheduling rules** — Distinguish an exact action, versioned program, test suite and open-ended goal. Pin revisions or explicitly follow a release channel. Define overlap, offline, time zone and daylight-saving behavior, retries and run deadlines. Never displace an active human. Use a dedicated profile and least privilege. Stop at approval checkpoints. A paused human checkpoint should not silently accrue rental charges.

## Commercial experiments

1. Start with local execution and a paid workspace for shared evidence, schedules, history, alerts, CI and rollback. Test whether a second teammate actually reviews a failed run.
2. Try burst browsers and Android emulators with explicit minutes, hard limits and automatic deletion. Buy capacity first. Benchmark startup and cost per successful check before committing to inventory. A persistent desktop requires separate patching, storage and support economics.
3. Offer optional managed inference through AI Gateway, with local and customer-key options. Bill only disclosed usage. Keep pass/fail and access to evidence independent of paid analysis.
4. Sell longer retention, private runners, audit exports and reserved concurrency once customers report these constraints. Avoid charging for incidental viewers or per failed assertion.

Estimate variable cost from allocated time including startup and idle, egress, storage, inference, retries and support. At a 60% target gross margin a run costing $0.40 requires $1.00 revenue before fixed overhead. This is an example, not a forecast. Benchmark cloud-browser units at [Browserbase](https://www.browserbase.com/pricing) separately from physical-device units at [AWS Device Farm](https://aws.amazon.com/device-farm/pricing/). Verify provider resale and isolation terms before an external offer.
