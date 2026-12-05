# Scholarly discovery evaluation

This benchmark compares the general Web Search API with the scholarly paper and statement routes. It also probes the public indexes directly to show which source contributed a result and where an integration lost coverage. The corpus covers Written on the Wall II, Dinov 3.12 and 3.17(a,b), a withdrawal with a retained historical revision, an absent identifier, and held-out mathematics and physics queries. [Labeled cases](cases.json)

## Run

From the repository root, set the URLs to your running Web Search API and SearXNG instance, then run the standard-library Python evaluator.

```bash
python3 scenarios/web-search/scripts/scholarly-eval/evaluate.py \
  --general-web-url "$WEB_SEARCH_URL" \
  --scholarly-url "$WEB_SEARCH_URL" \
  --searxng-url "$SEARXNG_URL" \
  --output /tmp/scholarly-discovery.json
```

Omit a URL to record that route as unrun. Repeat `--route` or `--case` for a targeted check. The default result limit is 10 and the evaluator reports cutoffs 1, 3, 5, and 10. The response includes the corpus SHA-256, per-case request and latency, request count and successful response bytes, any observed quota headers, coverage receipts, ranks, and candidate labels. Public search requests use the frozen queries in `cases.json`. Search-only POSTs to TheoremSearch and Matlas send no feedback or publications. Exact lookup and query-language transformations are listed alongside the cases. Direct arXiv and Crossref starts are spaced by three and one seconds respectively. The live service routes run before the direct routes to limit competition for provider quotas. After HTTP 429, the remaining direct queries for that source are recorded as skipped. The general Web Search baseline disables synthesis. Monetary cost is unknown when the route reports no billing data.

```bash
python3 -m unittest discover -s scenarios/web-search/scripts/scholarly-eval -v
```

The offline tests exercise quota, malformed responses, partial outages with and without surviving results, all-source failure, and genuine empty coverage. The scholarly service uses independently injected transport tests for its own provider behavior.

## Read the report

- **Exact recall at k** is the fraction of labeled targets retrieved in the first k positions. An exact label can list several acceptable identities for the same target. Aliases earn one hit. Operational recall includes failed and rate-skipped cases. Available-only recall includes responses with healthy or partial provider coverage. An entirely unrun route has no score. Direct routes have different applicable case sets, so compare their counts and case IDs alongside their rates.
- **Related candidates** include known statement variants, supporting lemmas, and source context. A candidate outside the frozen labels is unjudged. A mislabeled candidate is a known neighboring, supporting, or contextual item promoted explicitly as exact, a result with conflicting version fields, or a result with an explicit publication status contradicted at the requested revision. A routed result can be useful even when its relationship is unjudged.
- **Revision and withdrawal** are assessed separately from work identity. A DOI or unversioned arXiv URL can identify the work. Exact revision requires a versioned identifier or another explicit revision field. For the withdrawal case, the source must also supply an explicit withdrawal status at that revision.
- **Absence** requires a completed empty lookup. Partial or failed coverage cannot certify absence. The two WOWII 434 controls have no labeled resolution from the checked sources and sit outside the recall denominator.
- **Statement retrieval** is based on the pinned statement locator or a matching statement and paper identity. Paper-level mentions are recorded as context. An exact citation hit supplies a candidate for checking the original statement and hypotheses. For open problems, publication, proof applicability, and acceptance require reviewing the cited evidence.

The holdout labels were fixed before the managed run and cover mathematics and physics beyond the development cases. The first managed run informed provider improvements, so the rebuilt run is a regression measurement on the same cases. Live results may shift with indexing, quota, and cache changes. [Recorded run](results-2026-11-30.md)

The ARXP-30034 cohort replays a prior-work miss from the quantum-walk study. It grades a graph-language search and an XY-chain search against the same paper identity, then checks narrower literature and contribution leads. Select it with `--cases scenarios/web-search/scripts/scholarly-eval/cases-arxp-30034-2026-11-30.json`. [Labeled cases](cases-arxp-30034-2026-11-30.json) · [Recorded run](results-arxp-30034-2026-11-30.md)
