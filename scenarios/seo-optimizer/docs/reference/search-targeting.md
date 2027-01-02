# Search targeting and opportunity comparison

Set `API_PORT` to the running SEO Optimizer API port.

## Read an archived opportunity sheet

Use the read-only endpoint to load persisted research, comparison plans, and archived scores together. Filter by `target_name` when reviewing one candidate:

```bash
curl "http://localhost:${API_PORT}/api/demand/opportunity-sheet?target_line=O14&target_name=R2%20public%20company%20research%20report"
curl "http://localhost:${API_PORT}/api/demand/opportunity-sheet?target_line=O3"
```

SERP composition is not search volume, revenue, or adoption. Null forecast values mean unmeasured; inspect each plan's `missing_inputs`, `cost_note`, and `compare_at`. The response does not authorize adoption, publication, or search submission. Public product-price evidence captured outside the provider archive remains a separate cited source artifact.

## Evidence-backed targeting score

`api/internal/demand.EvaluateScore` implements the SP2 formula `100 × demand × intent × winnability × line value × (1 − AI-absorption risk)`. Each factor must be a normalized 0–1 rating with a rationale and at least one evidence reference; an unset factor leaves the result `unscored` and is listed as missing. The result is a relative prioritization aid, not a probability, demand estimate, or sales forecast. Calibrate the rating anchors against observed outcomes before using a threshold as a go/no-go rule.

## Target scoring method — provisional version 1.2, 2026-11-21

Use a single target sheet with the same provider, location, language, and date window before comparing candidates. Save the comparison plan first; scoring derives its named candidate count from that matching archived plan and rejects a caller count that differs. The API keeps demand and income-line value unscored for an isolated candidate, even if a caller supplies ratings. Demand and line-value evidence must cover every candidate in that archived comparison set. The API audits archive source kinds per factor and clears unsupported values; a SERP cannot stand in for keyword volume, line economics, or task-analysis evidence. Winnability requires a complete top-ten archive. Score only supported factors with a rationale and references matching the same line, candidate name, and seed query. The score version is saved with each record. These anchors are provisional and require 60-day validation before use as go/no-go thresholds.

- **Demand:** compare multiple candidates with monthly volume from one provider and region. For comparable values `V`, calculate `log(1 + V) / max(log(1 + V))`; if the comparison lacks an alternative or any candidate's source value is missing, leave the cluster unscored. If every measured `V` is zero, assign 0 to all candidates without dividing by zero. Search Console impressions are site observations, not total market volume.
- **Intent:** label the observed job as informational (0.25), problem-solving (0.50), commercial comparison (0.75), or explicit purchase/action (1.00). Cite the query and result evidence; do not infer intent from result count.
- **Winnability:** inspect the top-ten results for exact-job matches by established products and authoritative sources. Rate `1 - exact_job_match_count / 10`; archive the SERP and rationale. This is a rough SERP proxy, not a ranking probability.
- **Income-line value:** use sourced contribution per conversion after variable fulfillment and fees, then normalize against the highest sourced contribution among comparable candidates. With one candidate there is no comparison range. Missing prices, fees, or fulfillment costs means unscored.
- **AI absorption risk:** rate the share of the searcher's job a generic agent answer can complete without external execution or unique data: 0 means the need requires an external action or unique data; 1 means a generic answer can satisfy it. Intermediate ratings need a cited task analysis and rationale.

A complete result is `100 × demand × intent × winnability × line_value × (1 − AI_absorption_risk)`. It is an evidence-indexed ordering aid, not a prediction. Do not set a go/no-go threshold until the dated 60-day actual comparison calibrates the method. Version: `SP2-target-score/1.2-2026-11-21`.
