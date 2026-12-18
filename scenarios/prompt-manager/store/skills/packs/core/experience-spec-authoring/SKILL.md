---
name: "experience-spec-authoring"
description: "Judgment guide for authoring scenario experience contracts in experience/ through experience-manager: route/page identity, communication priorities, elements, claims, bindings, states, journeys, enforcement tiers, validation, and anti-gaming rules."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["experience","ux","scenario-experience-spec","experience-manager","routes","claims","bindings","validation"]
  topics: ["experience spec","ux contract","scenario experience","experience authoring","route experience","experience-manager"]
  icon: "layout-template"
  status: "active"
  defaultScope: "work-scope"
  revision: 3
  createdAt: "2026-07-05T00:00:00Z"
  updatedAt: "2026-10-25T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "vrooli"]
    commands: ["prompt-manager", "vrooli"]
  origin:
    kind: "authored"
---
# Experience Spec Authoring

**Scope mode: `architecture`.** Hold to that row of `work-scope` for this session.

## Purpose

Use this skill when authoring or updating a scenario's `experience/` folder:
the design-first UX contract validated by `experience-manager`.
`requirements/` says what the scenario does; `experience/` says what the UI
must communicate and how evidence should prove it.

## Required Reading

- `path:docs/reference/experience-alignment.md` — doctrine, finding codes, and
  maturity model.
- `path:.vrooli/schemas/scenario-experience-spec.schema.json` — canonical JSON
  schema.
- `path:scenarios/experience-manager/docs/reference/cli-commands.md` — validate,
  render, authoring, fleet, attestation, and fix commands.
- `path:scenarios/prompt-manager/store/skills/packs/core/prd-authoring/SKILL.md`
  — PRD targets are the roof that experience specs link back to.

## Authoring Flow

Start from route truth, not prose:

Read the current product design target, including applicable user amendments, retained
capabilities and verified agent refinements (`experiential-ui-design` §2a). When a design
decision changes the expected experience, update affected claims, states, bindings and
journeys through this existing contract rather than retaining an obsolete screenshot
criterion. Preserve evidence/provenance and genuine requirements; an adopted visual
refinement is not authority to delete a capability or invent a human attestation. Keep
untested proposals distinct from verified implementation. No additional amendment store
or whole-atlas regeneration is required.

1. List user-facing routes from `ui/src/app/routes.tsx` or the scenario's route
   registry.
2. Ensure `experience/index.json` lists one page spec per real route that users
   should experience.
3. Keep each `page.prd_refs[]` linked to real PRD operational targets.
4. Check the source contract early with `experience-manager spec validate <scenario> --json`.

Then deepen each page only as evidence becomes real:

- **L0 identity** — page id, title, route, purpose, PRD refs.
- **L1 priorities** — the ranked communication priorities, capped and written
  as outcomes.
- **L2 grounded claims** — elements, claims, and bindings that can be tied to
  accessible roles/names and stable selectors.
- **L3 states** — loading, empty, partial, stale, errors, and scenario-specific
  modes users can perceive.
- **L4 journeys** — cross-page flows whose steps name existing pages/states.

## Claims And Tiers

Author claims as perceivable outcomes, not implementation inventory.

- `machine` claims must be deterministic today. They should reference elements
  with stable role/name expectations and selector bindings.
- `manual` claims need human attestations with author, rationale, and expiry.
- `aspirational` claims record intent the validator cannot check yet; they are
  useful, but never gate.
- `custom` claims are open-world and may not be machine tier.

Bindings are the volatile seam. Refactors should usually update
`bindings.elements.<id>.testid`, not rewrite the claim.

## Affordance Heuristics

Follow the shared [affordance claims guidance](path:docs/reference/experience-alignment.md#affordance-claims): declare the controls and user-visible states needed to do the intended work, not only component presence.

Encode affordances as grounded claims using the closest deterministic claim
type available, or as `custom` manual/aspirational claims when no checker exists
yet. Keep referenced controls in `elements` and `bindings` so automation can
evaluate them without rewriting page intent.

## Validation And Fix Loop

Recheck the source contract after editing with
`experience-manager spec validate <scenario> --json`. This can reconcile the
live UI through Browser Automation Studio when capture is admitted. Apply any
mechanical repair through its owning scenario or shared component, then
revalidate the affected claim.

For manual claims:

```bash
experience-manager spec attest "<scenario>" "<page>" "<claim>" \
  --author "<name>" \
  --rationale "<what was checked>" \
  --expires-at "<RFC3339 timestamp>"
```

## Anti-Gaming Rules

Never:

- invent machine-tier claims for UI that is not implemented;
- mark pages `active` before the route reconciles green;
- add fake `data-testid` bindings that no element uses;
- delete claims or states just to silence findings;
- attach expired or unverifiable manual attestations;
- leave stale route specs after a route is removed.

Passing validation is the floor. The real goal is a true UX contract that lets
future agents detect drift instead of rediscovering it by inspection.
