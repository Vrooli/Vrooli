# Known Problems and Follow-ups

## Open Contract and Traceability Gaps

### PRD does not describe the current scenario (2026-12-08)

- **Status:** Open at W0 (product contract)
- **Evidence:** `PRD.md` defines an AI SEO audit product with PostgreSQL audit history, while `README.md` describes a source-attributed measurement hub with a fixture-backed daily archive and durable 404 alert receipts. The current PRD's stack section also fails the canonical content check because its preferred-stack label is formatted as a bold heading rather than the required `- Preferred stacks: ...` entry.
- **Impact:** The contract cannot reliably direct implementation or acceptance review for the current measurement-hub behavior.
- **Next step:** Reconcile the product scope with the operator through Business Health's PRD wizard before changing the PRD or regenerating the requirements registry.

### Requirements registry is stale and evidence links do not trace current behavior (2026-12-08)

- **Status:** Open at W2 (requirements traceability)
- **Evidence:** `requirements/index.json` has a legacy flat registry of ten SEO audit requirements. The requirements validator reports the three P0 operational targets as uncovered. Most registry validation paths point to files that do not exist; `SEO-KEYWORDS` points to a real provider contract test, but that test does not establish live demand data, API wiring, authorization, scoring, or adoption. The registry has no `requirements/README.md` or tier module files.
- **Impact:** The registry does not provide a trustworthy path from the current PRD targets to implementation and acceptance evidence. Adding generated stub requirements would duplicate existing IDs and preserve inaccurate scope.
- **Next step:** After the PRD scope is agreed, migrate the existing requirement records into the supported tier modules, preserve IDs where their meaning still applies, remove or replace stale validation references, and attach only evidence that directly verifies each target.

## Review Constraints

- With the authorized local runtime route, Business Health is healthy and the requirements validator runs. It reports the preferred-stack anchor error, P0 orphan errors for OT-P0-001 through OT-P0-003, orphan warnings for the remaining seven targets, a missing requirements README, and a stale evidence snapshot.
- The wizard currently has an unanswered session (`wiz-seo-optimizer-1796714872815581107`); no answers, preview, or apply were submitted. The deterministic fix preview proposes ten new stub requirements plus a README and module import. It was not applied because that would duplicate the existing registry and retain its disputed scope.
- The initial wizard/API failure occurred without the approved local runtime access; access was restored for this review.
- No live provider query, adoption claim, or requirement pass status is inferred from source code or fixture-backed checks.
