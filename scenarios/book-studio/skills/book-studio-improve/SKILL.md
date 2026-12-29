---
name: "book-studio-improve"
description: "Run Book Studio's self-improvement loop from the routed worklist of the deliverable records: turn open findings into a fixed skill, tool or new version, and never trust a number the operator did not."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["book", "improve", "review", "assessment", "hillclimb", "self-assessment"]
  icon: "book-open"
  status: "active"
  revision: 2
  createdAt: "2026-12-17T00:00:00Z"
  updatedAt: "2026-12-21T00:00:00Z"
  requires:
    scenarios: ["book-studio", "prompt-manager"]
    commands: ["python3 tools/assessment/assessment.py", "book-studio", "prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Practice focus: Book Studio improvement

Improve the output and the capability that made it. `tools/deliverable-records` owns every judgement; `tools/assessment`
turns those judgements into one number per version and a worklist routed to the owner to change. Read
[the assessment model](../../../../tools/assessment/README.md) once, then work from the worklist.

Separate production and library evidence before selecting work. Compare `book-studio concepts list --json` with `book-studio concepts list --library --json` and `book-studio quality trust --json`. Run `book-studio quality batch --limit 3 --json` for exact study prompts ranked by open feedback, calibrated scores and breadth. Use `--book-type` to target a format. Retaining a matching title removes it from planning on sync. Follow the prompt, vary one treatment across distinct briefs, retain exact editions and route them through Review. Report the trust changes separately. For production, advance a reader-facing milestone against the registered brief and identify the exact before and after editions. Count neither library trials nor re-exports as production progress.

### Replay the reader's failure

Run `book-studio quality check <edition> --json` on the starting proof and read the exact findings before commissioning its successor. Carry qualitative preferences separately from scores. Match a repeat by reader task and earlier evidence even across titles. A second failed opening after adding contents calls for a cold read through the first action.

Choose one uncertain decision per comparison. Freeze reader, scope and resources, name the expected observable change and retain the baseline and both variants with their sources. Seed a known failure in a disposable copy (swap one character, remove the demonstration or break a key return). A check that passes the damaged copy cannot support promotion. Compare on a second title or genre before widening a recommendation. Record failures and unresolved ties alongside wins.

Reopen the retained successor in each promised format. Record the page, task or spread where the original failure disappeared or persists, then run `book-studio quality verify <finding> --json` after linking the fix. Separate mechanical results, critic judgments and operator reviews. A changed skill alone leaves the edition finding open.

### Focus and scope

Change the owner a finding names: a `skill` (its guidance), a `tool` (its shared implementation), a `scenario` (its
code and data), or a `process` (the workflow with no single file). Do not change the operator's setpoint, a frozen
reference, or another scenario's state. Improve Book Studio's deliverables and the skills that make them; route
anything else to its owner.

### Setpoint

Every active book version carries a confident number, and every high-severity worklist row has been routed at least
once. A run that produces no new version and changes no owner file has moved nothing.

### Sensors

```sh
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> worklist --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> assess --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> trust --json
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli index --json          # what each studio should improve
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run  # run the declared checks
python3 tools/review/review_reader.py --studio book-studio list                      # the reviewable editions, with their numbers
```

The worklist is the sensor. Each row names a `finding`, the `owner`, and the `action`. `index` groups the same rows by
owner across the portfolio and, for an owner with sensor work, gives the window split the reserve rule requires. `run`
executes the declared mechanical checks and records their readings, so a version moves off *unassessed* with no operator.
`trust` shows which critics have earned the right to decide; an untrusted critic's number is provisional and can steer
but never close.

### The loop

0. Run the declared mechanical checks first so the worklist reflects them:
   `python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run`.
1. Read the worklist. Take the highest `severity` row whose owner you may change.
2. If the finding is `operator open problem`, apply the operator's words: produce a new version of the same
   deliverable and register it (`tools/deliverable-records`), then record the owner disposition with `applied_version`.
3. If the finding is `mechanical check failed`, fix the recipe in the owning skill (`book-studio-book-design`,
   `book-studio-cover-design`, or `book-studio-illustration-design`) so the check passes, then re-run the check.
4. If the finding is `critic below the trust floor` or `candidate has no sensor number`, do the sensor work: add an
   operator-ordering or seeded-defect anchor the critic can be calibrated on, or declare the missing sensor in
   `tools/assessment/sensors.json`. The loop never waits for the operator to score.
5. If the finding is `is not a registered sensor`, declare it: add the judge to `tools/assessment/sensors.json`
   as a `critic` or `check`, with its `owner`.
6. Re-run the worklist. A row that remains is evidence, not success.

### Curation moves

- A critic that disagrees with a confirmed operator order loses trust; fix the critic brief, not the number.
- A process finding that names an owner edits that owner's file; the finding is not closed by re-rating the book.
- A new deliverable category or design style is data: add a `kind` to `tools/deliverable-records/kinds.json`, a sensor
  to `tools/assessment/sensors.json`, and an owner to `tools/assessment/owners.json` before the first version.

### Evidence and stop rules

- Evidence is a new registered version, a changed owner file with its diff, or a declared sensor.
- The maker never marks its own fix verified: `python3 tools/assessment/assessment.py ... worklist` re-derives the
  state, and a version is resolved only on a confident number.
- A climb in a research topic reads the same records through `model_collectors/deliverables.py`; do not write a second
  ledger. When the fix belongs to another scenario, route it there and stop.
