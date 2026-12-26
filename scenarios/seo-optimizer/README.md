# SEO Optimizer

## Overview
An existing SEO scenario being rebuilt around source-attributed measurements. The verified SP1 surface is a fixture-backed daily archive, a property dashboard, provider adapters, and a durable HTTP 404 alert receipt.

## Purpose
This scenario provides a foundation for:
- Reading an append-only daily archive by web property
- Seeing per-source missing/fixture/connected status without fabricated values
- Swapping providers behind one normalized adapter contract
- Recording HTTP 404 detections in durable alert storage

## Key Features
- **Measurement Hub**: Yesterday's queries, indexing, site analytics, and citation rows are visible with source attribution
- **Archive**: `SCENARIO_DATA_DIR/measurement/archive.jsonl` retains each daily collector response
- **404 alert receipt**: `SCENARIO_DATA_DIR/measurement/alerts.jsonl` records actual HTTP 404 checks
- **Adapter contract**: Fixture providers exercise the same normalized read path; changing provider does not change the consumer

The current search and analytics rows are fixtures and are visibly labeled synthetic. Search Console, Bing, IndexNow, production analytics, rank, backlink, and AI citation sources are not yet connected. Notification Hub delivery is not yet wired.

## Runtime dependencies

PostgreSQL stores the demand archive and scenario schema. The measurement collector writes to the scenario data directory. The HTTP audit fetches and parses the target directly. The scenario currently declares required Ollama for the PRD's AI analysis target and optional Qdrant for legacy semantic analysis. Browser and search-provider measurements have independent evidence paths.

## UX Design
Professional, clean interface optimized for business use:
- Modern, minimalist design with data visualization
- Dashboard-style layout with clear metrics
- Professional color scheme (blues, grays)
- Clear navigation between SEO tools
- Real-time analysis feedback

## Use Cases
1. **Digital Marketing Agencies**: Provide SEO services to clients
2. **Content Teams**: Optimize blog posts and web content
3. **E-commerce Sites**: Improve product page rankings
4. **Small Businesses**: DIY SEO improvements
5. **SEO Consultants**: Professional SEO auditing tool

## Measurement API
- `GET /api/measurement/summary?property=vrooli.com`: Read the latest archived daily record
- `POST /api/measurement/collect`: Collect yesterday's fixture readings for configured properties
- `GET|POST /api/measurement/provider`: Read or swap the fixture adapter for the provider drill
- `POST /api/measurement/check-url`: Check an absolute HTTP(S) URL and durably record a 404 alert

The page audit and competitor comparison use observations from fetched pages. Keyword volumes, rankings, and search traffic require evidence from a connected provider.

The SEO audit now reports HTTP request-to-body transfer time with its measurement basis. Browser page-speed, mobile, DOM-content-load, and Core Web Vitals stay explicitly missing. Its rule-based technical/content score is labeled as a heuristic, not a ranking, performance, or demand measure. Competitor keyword overlap and performance comparisons remain unavailable until evidence sources are connected; no sample measurements are substituted.

## Page Audit and Rechecks

`POST /api/seo-audit` and `seo-optimizer audit <url> --json` inspect the final status and URL, title and description, canonical links, robots directives, headings, links, and image alt attributes. The release tool retains an audit receipt and schedules a follow-up against the same URL with a baseline diff. [Page audit and scheduled recheck runbook](docs/reference/page-audit-rechecks.md)

SEO-owned, revisioned due work is served as a durable read-only projection for Portfolio and Planner. [Due-work source contract](docs/reference/due-work-projection.md)

## Future Enhancements
- Backlink analysis integration
- Page speed optimization recommendations
- Mobile SEO analysis
- Voice search optimization
- Local SEO features
- Automated reporting system
