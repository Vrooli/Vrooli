# Live search provider fan-out receipt — 2026-12-07

## Decision and change

The shared checkout already contained a dirty, in-scope provider expansion. Its intended route replaces the SearXNG-only seam with a provider contract and adapters for SearXNG, Exa, and Firecrawl, with explicit opt-in for hosted calls and budget accounting per upstream. I preserved that work and fixed one defect in its receiving fan-out owner: a provider that returns useful results together with an error now contributes those results to the fair interleave and is marked unavailable. If every provider fails without a result payload, the existing joined error remains. No credentials or hosted endpoints were used.

## Evidence

- Owner source: `api/internal/livesearch/provider.go`; regression coverage: `api/internal/livesearch/provider_test.go`.
- `GOCACHE=/tmp/web-search-gocache GOTMPDIR=/tmp/web-search-gotmp go test ./internal/livesearch/...` from `scenarios/web-search/api`: PASS (`livesearch`, `hosted`, `searxng`; contracts has no tests).
- The default Go route initially failed because its build work directory resolved under a read-only installed-artifact path. Setting cache and temporary build paths under `/tmp` enabled the focused checks.
- `vrooli agent list --json`: zero active sessions. Program Runtime auto-start remained unavailable because its installed-artifact lock was read-only; no setup repair was attempted.
- Current reproducible authored-line counter, baseline `72c37288bd6cf4cb89df61dd4b4cc4a406258767`, using `scripts/debt-reduction/measure-authored-lines.py --json`: Web Search is 50,085 → 50,866 (+781 authored lines; −1.56% reduction). Buckets: implementation 31,394 → 31,817 (+423), tests 13,346 → 13,620 (+274), docs 5,345 → 5,429 (+84); evidence 10,579, generated 277, locks 5,555, and binaries 4 unchanged. This is a whole-scenario dirty-worktree snapshot, not attribution to the fan-out repair and not a reduction claim.
- The disjoint Web Search + Search Hub boundary is 147,547 → 148,675 (+1,128; −0.76% reduction). No materialized copies are counted. The two-scenario total is not attributable to one owner or change.
- A fresh lower-powered agent independently selected and fixed the partial-results-plus-error case from the browser-independent Web Search goal and normal discovery route. This is one successful transfer example. Elapsed time, compute, amount of guidance, and comparative maintenance cost were not recorded.
- `git diff --check` on the new owner files: PASS.

## Limits and next work

This fan-out repair is implementation-checked with local fakes only. Hosted Exa/Firecrawl behavior, credentials, and deployed provider behavior remain unverified. The research CLI could not run Cartographer/Code Facts or persist an external workstream receipt due to the read-only runtime installation; source and reachable service wiring were inspected directly.

Current-source integration coverage now selects Exa and Firecrawl through the same configuration resolver used by production, injects fixture HTTP responses, and verifies fan-out, service normalization, and the Connect response end to end without hosted calls. `go test . ./handlers/livesearch ./internal/livesearch/...` passes. The full API suite also passes with `GOWORK=off GOCACHE=/tmp/web-search-gocache GOTMPDIR=/tmp/web-search-gotmp go test -count=1 ./...` when local loopback listeners are permitted.

`go test ./...` was also attempted. Packages that open loopback test servers fail in this sandbox with `operation not permitted`; the root configuration/integration package and live-search handler/provider packages pass independently. This is an environment restriction, not a reported assertion failure.

Actual hosted Exa/Firecrawl behavior and deployed provider behavior remain unverified. Next work should inspect whether the broader Search Hub corpus/provider routes need expanded corpora beyond live web sources.
