---
name: "web-studio-improve"
description: "Run Web Studio's self-improvement loop from the routed worklist: turn open page findings, untrusted web critics and unassessed previews into a fixed component, styling rule or new build."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["web", "improve", "review", "assessment", "ux", "hillclimb", "self-assessment"]
  icon: "layout"
  status: "active"
  revision: 1
  createdAt: "2026-12-17T00:00:00Z"
  updatedAt: "2026-12-17T00:00:00Z"
  requires:
    scenarios: ["web-studio", "prompt-manager"]
    commands: ["python3 tools/assessment/assessment.py", "web-studio", "prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Practice focus: Web Studio improvement

For library improvements, read [Folio](../../docs/folio.md). Check `web-studio lab list` and `web-studio evidence list` for current specimen gaps and confirmed task assessments. Use the [worker protocol](../../docs/lab-worker.md) when assigned a Lab job. Keep showcase judgments separate from production evidence.

Improve the page and the capability that made it. `tools/deliverable-records` owns build-level judgements; `tools/assessment`
turns those into one number per build and a worklist routed to the owner to change. Read
[the assessment model](../../../../tools/assessment/README.md) once.

### Focus and scope

Change the owner a finding names: a `skill` (the web guidance), the `web-studio` engine, a shared component or design
token, or the `process` that assembled the page. Do not change another scenario's page; route the finding there.

### Setpoint

Every active build carries a confident number, and every unassessed preview has a critic run on it. A run that
publishes no new build and changes no component or rule has moved nothing.

### Sensors

```sh
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> worklist --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> assess --json
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli index --json          # every page, by owner
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run  # run the declared checks
python3 tools/review/review_reader.py --studio web-studio list --portfolio          # the reviewable pages (web kinds), with their numbers
```

The worklist is the sensor. `run` executes the declared mechanical checks (the bytes floor; the studio's own contrast,
breakpoint and budget checks when it declares them) and records their readings, so a build moves off *unassessed* with
no operator. A design critic is `critic:web-reviewer-v1`; the mechanics checks record the measured conformance as their
`score` and `pass_at`.

### The loop

0. Run the declared mechanical checks first so the worklist reflects them:
   `python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run`.
1. Read the worklist. Take the highest `severity` row whose owner you may change.
2. If the finding is `operator open problem`, rebuild the page and register a new version, then record the owner
   disposition with `applied_version`. A finding about a component or token edits that owner, not the page alone.
3. If the finding is `mechanical check failed`, fix the component or rule the check caught (contrast token, breakpoint,
   budget) so the next build passes.
4. If the finding is `candidate has no sensor number`, run the design critic or the mechanics checks and register the
   result as a `critic:` verdict with an `aspect` such as `layout`, `copy`, or `accessibility`.
5. If the finding is `critic below the trust floor`, calibrate on operator orderings or planted defects.
6. Re-run the worklist. A row that remains is evidence, not success.

### Evidence for independent improvement

Record how much coaching each version needed. Personal Planner v4-shell and Nooch v3-shell are
operator-approved, heavily coached examples. Use them to design tests, never as independent wins.
For example, test whether logging a run affects food totals and whether edited hours survive reload
in both views. Capture checks alone cannot answer either question.

Keep browser measurements, independent critic judgments and operator choices separate. Leave
untouched ratings absent. When operator comparisons are unavailable, test the critic on planted
failures and working controls and continue without waiting. Reserve recurring research time for
improving those tests. Before claiming a reusable gain, compare old and new methods blind on an
unseen task with the same resources and no coaching. Record losses and regressions too.

### Check what the judge can actually see

For every claim, name the observed outcome and a counterexample the test should reject.
The Works gallery and queue replay in Web Studio → How Web Studio improves → experiment
showed that disabling search and hiding previews each left web-reviewer-v1 at 6/10.
Keep this HTML pattern score separate from behavior and visual judgment. Replay one critical
task on phone and desktop, check the resulting state and inspect the rendered result. On
isolated copies, remove its handler and separately hide the key visual. The working control
must pass and each counterexample must fail its corresponding check. A critical task left
unobserved is an assessment gap even when the capture suite passes.

When explaining the system, trace a real request through the agents, skills, artifacts,
judgments and owner changes. Show where the chain stops. Distinguish the recorded run
from proposed controls and test whether another agent can reproduce the claim.

### Curation moves

- "Our landing pages under-convert" is a process finding: give it an `owner` so it edits the page pattern or the
  engine, and flags every active page that used it.
- A recurring visual fix belongs in the shared component or design token, not in one page's CSS.
- A new page type or style is data: add a `kind`, a sensor and an owner before the first build.

### Evidence and stop rules

- Evidence is a new registered build, a changed component or rule with its diff, or a declared sensor.
- The maker never marks its own fix verified: re-running the worklist re-derives the state.
- A climb in a research topic reads the same records through `model_collectors/deliverables.py`; do not write a second
  ledger. When the fix belongs to another scenario, route it there and stop.
