# Folio and Library Lab

Open the [Design library](https://web-studio.itsagitime.com/#/library) to inspect a record. Select a study and use **Add to brief**, then choose more resources or preview the selection. State which property to borrow from each. **Use in brief** also works on one study. A poster demonstrates an interpretation. It has no task rating until a confirmed use is assessed.

## Reproducible inputs

The UI build generates `dist/library/catalog.json` and the browser's records from the same definitions. Read the file to get exact, case-sensitive `type`, `id` and `revision` values. The revision includes the skill text or kit manifest where applicable. Each specimen is a separate, content-addressed SVG. Add a style definition first and an edition in `ui/src/library/posters.js` when a suitable visual exists. Missing art remains discoverable under **Needs example**. Keep source records and use repository history to recover past builds. The current build contains only current specimens.

```sh
web-studio inputs compose "$folder" "$label" --request "$request"
web-studio inputs confirm "$folder" "$label" --uses uses.json --model "$model" --execution "$run_id"
web-studio works sync "$folder" --dry-run --json
web-studio works sync "$folder" --json
web-studio evidence list --version-id "$work--$label"
```

Supply the actual generating model (provider and exact model ID) and execution ID when known. Omit unavailable flags. Never infer a model from the agent name. Use `web-studio quality --json` → `generators` to compare analogous reviewed versions before the next design. Inspect the linked feedback and vary one choice at a time. Compose records the planned resources in a saved request. An additional `--plan FILE` uses the same array format as `--uses`. Each use has `kind` (catalog type), `resourceId`, `revision` and `reason`. Confirm only what contributed to the final result. For a visual reference, record the style and the specific specimen separately if both mattered. A specimen uses kind `Specimens`, its `folio:ID:INDEX` identifier and the SVG digest. Record other inputs such as tools, skill combinations and experimental methods with stable names and fixed revisions. Confirm replaces the full list. An empty list withdraws attribution. Composing a new label preserves the old trace.

## Evidence

From Feedback, **Rate a design input** appears on versions with confirmed uses. The equivalent control in [Quality](https://web-studio.itsagitime.com/#/quality) is **Evaluate**. Give a reason and rate the dimensions observed. Use fidelity for adherence, execution for craft, effectiveness for task outcomes and reliability for repeated trials. Missing dimensions are unknown. The CLI writes AI assessments via `web-studio evidence rate --file assessment.json`. Use the target returned by evidence list plus `source` set to `ai`, `note`, and at least one observed dimension, from 1 to 5. Identify self-assessments and independent critics in the note. Only the latest assessment per source on each exact target counts. An operator assessment requires a browser request. The source check relies on the existing trusted access boundary.

`GET /api/v1/evidence` returns confirmed uses, current entries and support by exact resource revision and source. For each dimension only the most recently updated observation per distinct work counts. Ties use the lower score. A repeated signal requires at least two works and all those current observations at 4 or 5. This conservative discovery rule is not a calibrated probability. Inspect fit, sample size, contrary judgments and context. A general verdict, a finding owner or a Lab example cannot establish task performance.

The first upgrade backs up legacy full score maps to `legacy_score_backup` before clearing historic placeholder values without explicit ratings. Input and snapshot changes stop obsolete assessments appearing in current results. Work deletion also removes its backup and work assessments.

## Experiments

Use **Plan a batch** from the library, an entry or a comparison. Quality tracks scheduled checks, claims, completed studies and follow-ups. A scheduled sweep rotates through the catalog, verifies guidance, parses SVGs, checks hashes, and flags new failures. Missing or invalid assets need inspection. Schedule changes queue the first batch immediately. Recurring creative dispatch is a separate deployment choice covered by the [worker protocol](lab-worker.md). Experiments stay out of Works.

```sh
web-studio lab list
web-studio lab batch plan.json
web-studio lab dispatch --dry-run
web-studio lab claim AGENT
web-studio lab complete JOB_ID result.json
```

The batch format is an object with a `resources` array of `{kind,id,revision,title}` and optional `prompt`. For a particular study include `specimenId` and use the specimen revision. Schedules add `enabled`, `batchSize` and `intervalHours`. Omit resources on a schedule to rotate over the catalog. Claimed jobs expire after 24 hours. Results are an existing URL or a self-contained document saved with the job. Review a poster using **Keep**, **Revise** or **Reject**. The newest vote on the exact image controls which study the gallery features. Review history remains available, and new test plans include previous observations. A completed Lab job can receive a separate showcase assessment.

## Validation

Run `lean +leanprover/lean4:v4.37.0 proofs/Evidence.lean` from this scenario. The abstract specification proves update idempotence, isolation by source, context, target, revision and snapshot, withdrawal, absence and conservative support properties. Go tests exercise the SQLite implementation and the actual built assets. There is no formal equivalence proof between the Lean specification and Go, or proof of visual quality.

Run `make verify-folio` to check the specification and rebuild the gallery before executing the asset and lifecycle tests. The browser regression uses the live Studio and intercepts writes to avoid creating reviews.
