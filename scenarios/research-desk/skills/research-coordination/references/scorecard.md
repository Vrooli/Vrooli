# SW23 scorecard formatter (historical)

One workstream's tool, kept for its retained receipts; no current manager step uses it. `python3 -I scripts/scorecard.py` reproduces the versioned eight-row baseline of workstream SW23 (topic `standing-teams-work-routes`) from `templates/scorecard-baselines/standing-teams-work-routes-2026-11-09-v1.json`. It reads files only. Without caller-supplied inputs, every current value and line-accounting result stays `unknown`.

```sh
python3 -I scenarios/research-desk/skills/research-coordination/scripts/scorecard.py \
  --out <evidence folder>/baseline-report.json
```

To include current rows, pass `--observations FILE` with this JSON shape:

```json
{
  "schema": "vrooli.sw23.current-observations/1",
  "observed_at": "2026-12-02T10:00:00Z",
  "rows": [
    {"id": "authority-approval-and-instruments", "value": "<measured value>", "as_of": "2026-12-02", "source": "evidence/current.json#/authority"}
  ]
}
```

Only supplied rows become `measured`; an omitted row remains `unknown`. The caller owns the source and interpretation of every value.

For line accounting, pass `--changes FILE` with schema `vrooli.sw23.line-accounting/1`, `evidence_kind` (`measured` or `synthetic`), an `evidence_note`, distinct `before_revision` and `after_revision`, named `boundaries` with unique repository-relative paths and nonnegative `added`/`deleted` counts, plus optional `moves` entries `{from_path,to_path,lines,evidence}`. Added/deleted counts exclude lines classified as moved. Each move is counted once in project totals; its source path reports `moved_out`, its destination reports `moved_in`, and a boundary reports the move if either endpoint is inside it. A cross-boundary move therefore appears in both boundaries but once in the project total. Movement is never reduction. Pairings and counts are caller-asserted; the script does not inspect diffs or revisions.

The output's `baseline_status` records historical reproduction separately from current coverage. `status` is `measured` only when all eight current rows and line accounting were supplied; otherwise it is `partial`. This is an evidence formatter, not a live scorecard, canary, or readiness verdict.
