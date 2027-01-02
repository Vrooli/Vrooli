---
name: "video-research"
description: "Decide what the film should claim and prove from current sources and the real product; produce a source-bound claims ledger, product brief and approved truth before story or capture work."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "research", "video-production", "video-prose"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "offer-desk", "content-desk", "brand-manager", "landing-page-business-suite", "search-hub"]
    commands: ["prompt-manager skill read offer-desk", "brand-manager assignments status", "search-hub query", "python3 tools/media-production/launch/product_brief.py --help"]
  origin:
    kind: "authored"
---
## Video capability: Evidence and Offer Research

Decide what the film should claim and prove from current sources and the real product; produce a source-bound claims ledger, product brief and approved truth before story or capture work.

**Concern:** research what should be in the video — A film says only what current evidence supports and proves the most useful eligible benefit, not the easiest feature to capture.

Record: `templates/video/capabilities/research.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set research=<route>` overrides a route with a recorded choice.

**Use when:** Before choosing a promise, format or scene plan. When the product, offer, target, price, availability or brand changed. When a claim, screenshot result, benchmark or implicit on-screen implication is disputed. When existing marketing copy omits useful capabilities or conflicts with the product.

### Inputs and outputs

- **Inputs:** brief/objective, scenario or product reference, offer/audience, current product surfaces and docs, existing marketing/claims
- **Outputs:** product brief, approved truth / claims ledger, source map with read time and hashes, evidence gaps and eligibility decisions

### Choose a route

- **`live-product-inspection` — Live product and repository inspection** (`owner`: target product (scenario repo + presentation instance))
  - Use when: Always for a product film: map real user-facing workflows, labels, limits and current behavior.
  - Strengths: Ground truth for behavior and implicit claims; Finds valuable workflows missing from marketing; Separates presentation-owned fixtures from real backend behavior
  - Limits: Inspection is evidence, not proof by itself; record the exact revision, build, route and demo data; Do not seed or mutate live operator data for a video
  - Read/source: `scenarios/<scenario>/PRD.md`, `scenarios/<scenario>/README.md`, `scenarios/<scenario>/ui/src`

- **`landing-page-config` — Landing page config (LPBS)** (`owner`: landing-page-business-suite)
  - skill `video-research`; scenarios `landing-page-business-suite`
  - Use when: For approved product meaning, availability qualifiers, exact-copy limits, theme and shipped assets.
  - Strengths: Approved customer-facing meaning and copy constraints; Structured route/theme/asset data
  - Limits: Read through the API, not seed files; Empty presentation means not listed; continue from claims/docs and record the gap
  - Commands/examples: `vrooli scenario port landing-page-business-suite API_PORT` | `curl -s -X POST -H 'Content-Type: application/json' -d '{"route":"<route>"}' http://127.0.0.1:$(vrooli scenario port landing-page-business-suite API_PORT)/landing_page_business_suite.v1.LandingConfigService/GetLandingConfig`

- **`content-desk-claims` — Content Desk verified claims** (`owner`: content-desk)
  - skill `content-desk`; scenarios `content-desk`
  - Use when: When campaign claims exist and approved wording/qualifiers must be reused or checked.
  - Strengths: Durable editorial ledger with cited claims and review state; Re-runnable checks for quantitative/existence/status claims
  - Limits: Stopped/unavailable is recorded as a gap, not invented; Content Desk does not write copy or grant publication authority
  - Commands/examples: `content-desk claims list`
  - Read/source: `scenarios/content-desk/skills/content-desk/SKILL.md`

- **`offer-desk` — Offer Desk offer board** (`owner`: offer-desk)
  - skill `offer-desk`; scenarios `offer-desk`
  - Use when: Before choosing the audience/offer: read current offer state, promotion gates and posture.
  - Strengths: Single address for offer graph and monetization state; Keeps offer eligibility visible
  - Limits: A board does not answer whether an offer is worth making; combine with product/audience fit; Do not infer reliability from commercial intent
  - Commands/examples: `offer-desk offers help`
  - Read/source: `scenarios/offer-desk/skills/offer-desk/SKILL.md`

- **`brand-manager` — Brand Manager assignment and assets** (`owner`: brand-manager)
  - skill `brand-manager`; scenarios `brand-manager`
  - Use when: For shipped logo/font/asset bytes and brand history; compare against the scenario's canonical design tokens.
  - Strengths: Brand record and asset upload/fetch; Scenario assignment status
  - Limits: Projection can lag newer scenario design tokens; report drift, never silently override canonical tokens; Brand assets can have rights/usage constraints
  - Commands/examples: `brand-manager assignments status <scenario> --json` | `brand-manager brands get <brand-id> --json`

- **`marketing-strategy-docs` — Campaign, channel and business docs** (`owner`: repository docs)
  - Use when: For audience, angle, channel, date, pricing, voice, length, caption and disclosure constraints.
  - Strengths: Existing approved strategy and channel rules; Searchable across go-to-market and post-type catalogs
  - Limits: May be stale relative to live pages/claims; record conflict and winner; Never widen scope or certainty when paraphrasing
  - Read/source: `docs/marketing/strategy/CAMPAIGNS.md`, `docs/marketing/strategy/PRODUCT-LINE.md`, `docs/marketing/strategy/STRATEGY.md`, `docs/marketing/strategy/CHANNELS.md`, `docs/marketing/catalogs/post-types/video/`, `scenarios/<scenario>/docs/business/GO-TO-MARKET.md`

- **`search-hub` — Prior research and reusable knowledge** (`owner`: search-hub)
  - Use when: When an earlier teardown, reference film, skill or workflow could change the plan.
  - Strengths: Finds prior Vrooli research, skills and programs instead of rediscovering them; Local-first query surface
  - Limits: Retrieved notes are reference inputs; re-check currency before treating as truth
  - Commands/examples: `search-hub query "<question or task>"`

- **`archival-and-scholarly-sources` — Archival, scholarly and public-domain sources** (`owner`: research desk + search-hub + clip-harvest)
  - adapter `clip-harvest`
  - Use when: For documentary, science, history or engineering films: gather primary and secondary sources, cite them, and locate rights-cleared footage and stills.
  - Strengths: Citable evidence for factual claims; Public-domain archives reduce rights risk; Provenance captured with the asset
  - Limits: Availability varies; record gaps honestly; 'Downloadable' is not 'cleared'; the operator confirms rights; Live sources change; capture a read time and hash
  - Commands/examples: `search-hub query "<claim or topic>"` | `video-studio register-location <version> --uri file://<path> --rights <rights>`
  - Read/source: `templates/video/capabilities/sourcing.json`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Source precedence and conflicts:** Read rows in order: live landing page, verified Content Desk claims, campaign/business/voice docs. A higher row wins. Record each conflict with both values and the winner in the source map; never launder stale marketing into current truth.
- **Discover workflows before choosing a promise:** Map the major user-facing workflows (starting, monitoring, reading outputs, coordinating, recovering context). For each candidate, name the user job, current workaround, friction, outcome, value basis (observed/operator/inferred), reliability, setup and dependencies. A feature inventory is not a promise.
- **Source-bound claim ledger:** Give every claim an ID, source revision or read timestamp, approved meaning, required qualifiers, availability, verification and exact-copy status. If no source supports a claim, withhold it. Keep availability qualifications rather than quietly dropping them.
- **Eligibility is not marketing aspiration:** Qualify each selected benefit for the actual target, reliability and setup path. Supported or explicitly qualified conditional benefits may be selected; excluded/unknown benefits remain visible research. A declaration preserves provenance but does not make it true.
- **Choose the promise before capture convenience:** Select the promise from customer value and eligible evidence, not from what is easiest to record. Plan the action/result that would prove it; if capture cannot prove it, report the gap and reconsider the story explicitly.
- **Write the brief and product truth:** Store product name, brand slug/record, landing route (confirmed live), audience, offer, decision, success metric, selected benefits, setup, viewing context, evidence gaps and review status. Story benefits must match selected benefits; a changed value proposition requires a rebrief.

### Quality signals

- Every on-screen claim and number traces to a source row or approved truth record.
- Selected promise matches the product brief, offer and actual target/setup.
- Source conflicts, gaps, fixtures and read times are recorded honestly.
- The film's category, setup and benefit are understandable to the named audience without hidden context.

### Failure modes

- Using old marketing copy as if it describes the current build.
- Widening scope, certainty, availability or performance when paraphrasing.
- Letting screenshot convenience pick the promise.
- Promoting a search query, fixture name, benchmark-like number or sample result into a claim.
- Treating another product's offer or the last film's look as the default brief.
- Silently overriding newer scenario design tokens with a stale Brand Manager record.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/research.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-prose`, `video-story`, `video-capture`, `video-review`

### Sources

- tools/media-production/launch/product_brief.py
- docs/research/video/external-skills-2026-12-16.md
- tools/media-production/launch_director.py scenario-style
- scenarios/offer-desk/skills/offer-desk/SKILL.md
- scenarios/content-desk/skills/content-desk/SKILL.md


### Guidance postures (skills are launchpads, not ceilings)

The production should record one posture (`strict`, `adaptive`, default, or `open`) and its guidance block. Hard invariants apply in every posture:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative and why. `video_capabilities.py plan` and `video-studio quality prompt` resolve the same posture directive.

<!-- generated from templates/video/capabilities/research.json -->
