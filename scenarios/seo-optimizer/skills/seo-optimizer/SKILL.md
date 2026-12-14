---
name: "seo-optimizer"
description: "Audit page indexability signals, schedule baseline-linked rechecks, and read source-attributed search measurements"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["skill", "search", "measurement", "analytics"]
  icon: "search"
  status: "active"
  revision: 5
  createdAt: "2026-03-19T00:00:00Z"
  updatedAt: "2026-12-11T00:00:00Z"
  requires:
    scenarios: ["seo-optimizer", "program-runtime"]
    commands: ["vrooli scenario port", "program-runtime library run"]
  origin:
    kind: "authored"
---
## SEO Optimizer measurement hub

Use this scenario to read the daily measurement archive and check a URL. A source reports `missing` until it is actually connected. Fixture rows are synthetic and cannot be used as evidence of traffic, indexing, rankings, or citations.

### Audit and recheck a release candidate

1. Record the target URL, intended visibility, release revision, and receipt directory. Audit the actual served URL.
2. Use `seo-optimizer audit <url> --json` for inspection. Use the repository's `scenarios/seo-optimizer/scripts/audit-recheck.py capture` for a timestamped `preview` or `public` release gate. Fix the owned template or offer data identified by stable issue code and rerun against the same URL.
3. Use the same script's `schedule` command with `--baseline` to run a second audit from a Linux user systemd timer. Keep the registration, execution journal, and receipt. Check `comparison.resolved_issue_codes`, `comparison.new_gate_failures`, and the final HTTP status before closing the release task.
4. Carry observed, partial, fixture, and missing evidence to the handoff. For static builds, match the audit response-body SHA-256 to the shipped page. Validate the rendered page independently and record Search Console index status only from a provider receipt.

[Commands, release profiles and diagnosis](../../docs/reference/page-audit-rechecks.md)

### Read yesterday's archive

Before reading the archive, run `program-runtime library run program-runtime.supervision-sweep --input scenarios=seo-optimizer`; continue only when `signals.scenarios[0].status` is `running` and the envelope is complete.

Read a property's latest archived daily record:

```bash
curl 'http://localhost:${API_PORT}/api/measurement/summary?property=vrooli.com'
```

The response includes its reporting date, collector timestamp, provider name, overall status, and per-source records. The seeded `o14-first-site` property is explicitly marked as not launched; its sources report `missing`.

### Collect and inspect sources

Collection runs at API startup and every 24 hours. A manual fixture collection is available for an operator-directed rehearsal:

```bash
curl -X POST 'http://localhost:${API_PORT}/api/measurement/collect'
```

The current providers are `fixture-v1` and `fixture-v2`; they exercise the same normalized adapter contract. Swap them without changing the summary consumer:

```bash
curl -X POST 'http://localhost:${API_PORT}/api/measurement/provider' \
  -H 'Content-Type: application/json' \
  -d '{"provider":"fixture-v2"}'
```

No Google or Bing feed is connected to the SEO Optimizer archive. The separately registered GSC MCP has not been authenticated. Do not treat fixtures as operator or customer data.

### Query Search Console through the read-only MCP

The shared MCP catalog declares `gsc` as a read-only server pinned to `open-gsc-mcp==1.4.0`, with `GSC_ENABLE_WRITES=0`. Start with `vrooli mcp inventory` to see catalog availability, local configured servers, harness support, and operator attention; `vrooli mcp update-check gsc` checks official PyPI metadata only. Neither command authenticates or queries Google. Use `vrooli mcp probe gsc` only when you need a fresh protocol listing: it starts the configured server and lists tool metadata without calling a tool or contacting Google; the first run may download the pinned package. Inventory only reads its local, definition-bound probe receipt. For this pinned package, confirm `probe_state=protocol_ok` and `probe_tool_surface=matches_expected` before selecting it. If the surface differs or has not been compared, review the added/missing tool names and refresh the probe before relying on the read-only setup. Tool-name matching still does not prove tool semantics, authentication, scopes, or property access. Inventory checks declared credential-file presence and Unix permissions without reading credentials; `credential_present_unverified` does not prove token validity, scope, or property access. An unauthenticated temporary stdio handshake verified 18 read tools and no package write tools under this setting; it did not query Search Console or verify property access. The catalog is centrally managed in the user's config directory and can be selected for supported Claude runs. Explicit per-run selection is supported by `vrooli agent launch --runner claude --mcp gsc ...`, `resource-claude-code run --mcp gsc -- ...`, and Agent Manager `run create --runner claude --mcp gsc ...`. Selection on Agent Manager requires network access. Codex, OpenCode, Grok, and Antigravity do not yet have a verified strict per-run adapter; direct platform `spawn_agent` is outside Vrooli's control. Agent Manager network-denied runs intentionally strip MCP configuration; do not weaken that policy.

The operator must complete Google authentication separately with the read-only OAuth scope before tools return live data. To sign in, create or select a Desktop OAuth client with the Search Console API enabled, keep its JSON outside the repository, then run `GSC_ENABLE_WRITES=0 uvx open-gsc-mcp==1.4.0 auth login --read-only --client-file <absolute-private-client-file>`. Authentication is not verified until the operator signs in. If tools are unavailable, use the SEO Optimizer archive and treat its provider status as authoritative; do not fabricate or substitute fixture values.

Use the MCP for on-demand first-party Google evidence such as `query_search_analytics`, `inspect_url`, and sitemap status. State the exact property and date range, keep the returned request and reporting window with the result, and label when data was observed. Search Console impressions describe that property's observed exposure; they are not total market keyword demand. Average position is not a ranking guarantee.

Use only properties already approved for the SEO work and already accessible to the authenticated Google identity. The server does not enforce a per-property allowlist, so do not enumerate or query unrelated properties. MCP results do not populate the SEO Optimizer's durable daily archive. Until the SP1 adapter writes source-attributed rows, keep the archive's Google source marked `missing` (or fixture where explicitly labeled), even when an agent can query Search Console directly. Keep credentials, tokens, and account identifiers outside the repository. Do not add properties, change access, submit sitemaps, or delete properties through an MCP.

[Shared MCP design, research, implementation checklist, and current support matrix](../../../../.vrooli/work/mcp-management/README.md)

### Check a URL

Check one absolute HTTP or HTTPS URL:

```bash
curl -X POST 'http://localhost:${API_PORT}/api/measurement/check-url' \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com/path"}'
```

A 404 response is appended to the scenario's protected `data/measurement/alerts.jsonl` archive and returned as `alert_raised: true`. The durable local alert path is implemented; a Notification Hub delivery adapter remains to be wired.

### Current limits

Search Console, Bing Webmaster, IndexNow, production analytics, rank data, free backlink data, and AI-search citation data are not connected. Values from `fixture-v1` and `fixture-v2` are clearly synthetic. The keyword research endpoint reports source readiness and missing sources only; it does not return volume, competition, CPC, intent, or difficulty guesses. The SEO audit reports one HTTP response-transfer timing and labels its technical/content score as a provisional rule-based heuristic; it does not claim a browser performance score, mobile score, DOM-content-load time, ranking outcome, or demand. Competitor keyword overlaps are missing until a source is connected. Content optimization and competitor outputs are provisional diagnostics. Use a dated provider receipt for ranking evidence.

Connection boundaries: no account creation, Google/Bing/Ads connection, publication, search submission, purchase, or renewal without the operator's one-tap approval. Keep credentials and account identifiers out of the repository.

### Read an O3/O14 opportunity sheet

Use the read-only endpoint to load persisted research, comparison plans, and archived scores together. Filter by `target_name` when reviewing one candidate:

```bash
curl 'http://localhost:${API_PORT}/api/demand/opportunity-sheet?target_line=O14&target_name=R2%20public%20company%20research%20report'
curl 'http://localhost:${API_PORT}/api/demand/opportunity-sheet?target_line=O3'
```

SERP composition is not search volume, revenue, or adoption. Null forecast values mean unmeasured; inspect each plan's `missing_inputs`, `cost_note`, and `compare_at`. The response does not authorize adoption, publication, or search submission. Public product-price evidence captured outside the provider archive remains a separate cited source artifact.

### Evidence-backed targeting score

`api/internal/demand.EvaluateScore` implements the SP2 formula `100 × demand × intent × winnability × line value × (1 − AI-absorption risk)`. Each factor must be a normalized 0–1 rating with a rationale and at least one evidence reference; an unset factor leaves the result `unscored` and is listed as missing. The result is a relative prioritization aid, not a probability, demand estimate, or sales forecast. Calibrate the rating anchors against observed outcomes before using a threshold as a go/no-go rule.

### SP2 target scoring method — provisional version 1.2, 2026-11-21

Use a single target sheet with the same provider, location, language, and date window before comparing candidates. Save the comparison plan first; scoring derives its named candidate count from that matching archived plan and rejects a caller count that differs. The API keeps demand and income-line value unscored below two candidates, even if a caller supplies ratings. Demand and line-value evidence must cover every candidate in that archived comparison set. The API audits archive source kinds per factor and clears unsupported values; a SERP cannot stand in for keyword volume, line economics, or task-analysis evidence. Winnability requires ten archived SERP rows. Score only supported factors with a rationale and references matching the same line, candidate name, and seed query. The score version is saved with each record. These anchors are provisional and require 60-day validation before use as go/no-go thresholds.

- **Demand:** compare at least two candidates with monthly volume from one provider and region. For comparable values `V`, calculate `log(1 + V) / max(log(1 + V))`; if fewer than two candidates or any candidate's source value is missing, leave the cluster unscored. If every measured `V` is zero, assign 0 to all candidates without dividing by zero. Search Console impressions are site observations, not total market volume.
- **Intent:** label the observed job as informational (0.25), problem-solving (0.50), commercial comparison (0.75), or explicit purchase/action (1.00). Cite the query and result evidence; do not infer intent from result count.
- **Winnability:** inspect the top 10 results for exact-job matches by established products and authoritative sources. Rate `1 - exact_job_match_count / 10`; archive the SERP and rationale. This is a rough SERP proxy, not a ranking probability.
- **Income-line value:** use sourced contribution per conversion after variable fulfillment and fees, then normalize against the highest sourced contribution among at least two candidates. With one candidate there is no comparison range. Missing prices, fees, or fulfillment costs means unscored.
- **AI absorption risk:** rate the share of the searcher's job a generic agent answer can complete without external execution or unique data: 0 means the need requires an external action or unique data; 1 means a generic answer can satisfy it. Intermediate ratings need a cited task analysis and rationale.

A complete result is `100 × demand × intent × winnability × line_value × (1 − AI_absorption_risk)`. It is an evidence-indexed ordering aid, not a prediction. Do not set a go/no-go threshold until the dated 60-day actual comparison calibrates the method. Version: `SP2-target-score/1.2-2026-11-21`.
