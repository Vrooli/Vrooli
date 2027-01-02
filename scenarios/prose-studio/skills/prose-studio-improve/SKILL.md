---
name: "prose-studio-improve"
description: "Run Prose Studio's self-improvement loop: turn open prose findings, untrusted prose critics and unassessed drafts (including the outreach waiting for review) into a fixed style, profile or new draft, from the routed worklist."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["writing", "prose", "improve", "review", "assessment", "outreach", "self-assessment"]
  icon: "fileedit"
  status: "active"
  revision: 3
  createdAt: "2026-12-17T00:00:00Z"
  updatedAt: "2026-12-29T00:00:00Z"
  requires:
    scenarios: ["prose-studio", "prompt-manager"]
    commands: ["python3 tools/assessment/assessment.py", "prose-studio", "prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Practice focus: Prose Studio improvement

Use **Needs review** in Library for unfinished pieces. A personal final read belongs to that revision. A linked deliverable still needs its owner’s verdict. Preserve outstanding flags until their reviewer addresses them. See [review and revision](../../docs/guides/studio-v5.md).

Own the quality of every styled draft Vrooli produces and of the styles that make it. The drafts of others — content-desk
outreach, proposals, posts and scripts — live in the deliverable records under their topic (for example
`~/.vrooli/research/topics/outreach-and-email`); `tools/assessment` turns their judgements into one number and a
worklist routed to the owner to change. Read [the assessment model](../../../../tools/assessment/README.md) once.

### Review writing examples separately

Run `prose-studio write showcase --json`. Choose a format with a coverage gap or a recurring problem in the review notes. Start with a real reader decision and check the relevant owner's current instructions. Give the writer the smallest source excerpt that resolves the decision. Remove private details and keep paths relative to the repository. Never invent a customer account, incident, endorsement or outcome to give the draft a premise.

From the scenario directory, run `python3 -m unittest scripts/test_showcase_batch.py` to check the bundled excerpts against their source files. Use `scripts/showcase-batch.py evals/showcase/reader-decisions.json` to inspect the requests. Each row supplies a `situation`, a `message` and optional plain-text `context`. Check every excerpt before queuing new work. Append `--submit` to queue two local drafts per brief. Keep each printed ID. After an interruption check the catalog before submitting only the remaining briefs.

Read both versions with `prose-studio write status ID --wait --json`. Check the provider and model receipts for each step. A role name alone cannot establish authorship. For the manuscript email, could the reader resume with the same key and distinguish an accepted chapter from an assembled book? For a short post, count every character and run through the suggested action against the source. Reject a fluent answer if an omitted argument changes the operation.

Use `evals/showcase/field-observations.json` for transfer to another decision. Trace each conclusion to the supplied excerpt. A responding service can belong to the old generation. A completed manuscript can still need its owner's approval. Reject a draft that merges these judgments. Retain both versions and identify the precise sentence that would lead a reader astray.

Leave scoring to the operator in **History → Example library** at `/classic`. Archived runs remain readable by ID. Their ratings no longer contribute to the catalog or new local guidance. Earlier revisions keep their guidance snapshots. Read the latest version scores and notes before the next batch. Compare like situations and check the number rated alongside the mean. An unrated draft is unknown. After changing guidance, repeat the brief and test a fresh one. Cite the original and new run IDs, the change and any remaining weakness. Keep example text out of production prompts unless explicitly approved for reuse. A showcase run never counts as delivery of a real commission.

### Focus and scope

Change the owner a finding names: a `style` or `profile` declaration, the `prose-studio` engine, a critic brief, or the
consumer that owns the brief. Do not decide editorial content (the consumer owns the brief), publish, or send. Prose
Studio stops at a converged draft; the channel owner delivers.

### Setpoint

Every active prose version carries a confident number, and every waiting draft (a `candidate has no sensor number`
row) has a sensor run on it. A run that adds no draft and changes no style or critic has moved nothing.

### Sensors

```sh
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> worklist --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> assess --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> trust --json
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli index --json          # every prose draft, by owner
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run  # tokens/substance/bytes/detect
```

The worklist is the sensor. `prose-studio` owns the drafts; the records own the judgements. `run` executes the declared
mechanical checks (unresolved tokens, text substance, artifact bytes, and — when a `prosedetect` binary is present —
humanlikeness) and records their readings, so a waiting draft moves off *unassessed* with no operator. Use the
deterministic text metrics the scenario already computes (in `packages/textmetrics`) for the deeper critic; the built-in
checks are the floor.

The operator reviews and rates these drafts at the studio's `/review` surface, which reads the same records through
[`scripts/review_ledger.py`](../../scripts/review_ledger.py); the operator's verdict is the one calibration signal the
records carry. The waiting Content Desk copy is brought under this owner by
[`scripts/copy_deliverables.py`](../../scripts/copy_deliverables.py), which registers each prepared packet and proposed
post as a `copy` deliverable; a `candidate has no sensor number` row for one of those is answered by a check run, not by
editing the draft.

When a finding on one draft also concerns another that shares a template or situation, record a **related-work flag**
rather than editing the second draft blind: `python3 scripts/review_ledger.py flag --from <source> --aspect <aspect>
--to <target>`. A flag opens work on the target until it is independently assessed for that aspect or dismissed; it
carries no score, so it never changes the target's number. The rule is proved in
[`Assessment.lean`](../../../../tools/assessment/Assessment.lean).

The humanlikeness sensor is `critic:check-detect`: it scores a draft with the local detector in
`packages/prosedetect` and reads the *humanlike* share (10 = reads human, 0 = reads fully machine-like). It abstains on
text too short to certify, so it never passes a short draft by default. Build the binary with
`go build -o packages/prosedetect/prosedetect ./packages/prosedetect/cmd/prosedetect`, then either put it on `PATH` or set
`PROSEDETECT_BIN`; set `PROSEDETECT_CALIBRATION` to a fitted calibration. To hillclimb a style, fit a calibration on a
labeled corpus with `resources/model-forge/tools/fit_detector.py` and treat a rising `check-detect` score as evidence the
draft reads more human. See `docs/guides/ai-detection.md`.

### The loop

0. Run the declared mechanical checks and the critic briefs first so the worklist reflects them:
   `python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> loop` (or `run` and `critique`
   separately). A trusted critic's score makes a draft's number confident with no operator;
   `python3 tools/assessment/calibrate.py --critic critic:prose-reader-v1` earns that trust from planted defects, and
   `... critics` shows where a critic disagreed with the operator.
1. Read the worklist. Take the highest `severity` row whose owner you may change.
2. If the finding is `operator open problem`, revise the draft and register a new version, then record the owner
   disposition with `applied_version`. A process-level finding (`owner: prose-studio` or a style) edits that owner, not
   the draft alone.
3. If the finding is `candidate has no sensor number`, run a prose critique or the deterministic checks and register the
   result as a `critic:` verdict (`rate_only` with an `aspect` such as `prose`, `hook`, or `mechanics`).
4. If the finding is `critic below the trust floor`, calibrate the prose critic on operator orderings or planted
   defects before trusting its numbers.
5. If the finding is `is not a registered sensor`, declare it in `tools/assessment/sensors.json`.
6. Re-run the worklist. A row that remains is evidence, not success.

### Curation moves

- "Prose in general is weak" is a process finding: give it an `owner` (for example `prose-studio` or a style id) so it
  edits the style or the engine, and flags the drafts that used it.
- A style is a versioned data record; change the style, not the prompt. Prose Studio refuses a mutation by name, so
  create a new style version and point the profile at it.
- Keep monetized writing on an eligible model; check the run receipt for the provider before claiming which writer
  served a draft.

### Evidence and stop rules

- Evidence is a new registered draft, a changed style or critic file with its diff, or a declared sensor.
- The maker never marks its own fix verified: re-running the worklist re-derives the state.
- A climb in a research topic reads the same records through `model_collectors/deliverables.py`; do not write a second
  ledger. When the fix belongs to a consumer's brief, route it there and stop.
