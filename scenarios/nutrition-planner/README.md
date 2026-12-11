# Nutrition Planner

## Current delivery contract

The [historical accepted specification](docs/reference/product-specification.md) records the approved product and exact visuals; D-046 now governs the single-person local product boundary. See the [progress log](docs/internal/PROGRESS.md) for implementation and validation evidence.


> Working product name **Nooch** — decide what to eat, plan a realistic week, shop, use your kitchen, and cook, around your own nutrition goals, dietary rules, effort, variety, and budget. The whole day's food and supplements, not just dinner.

Nutrition Planner exists so a person can consistently eat in a way that fits
their nutritional goals and dietary needs with near-zero ongoing research or
decision-making. The ordinary interaction is choosing whether the next meal
sounds good and pressing **Start cooking** — not maintaining spreadsheets,
re-researching food, or filling in long forms.

The capability in one sentence: capture food, recipes, supplements, prices, and
stock once (allowing incomplete information), then produce an explainable plan
whose immediate action is obvious, shop and cook from it, and improve future
suggestions from optional lightweight feedback — never by inventing personal
targets, allergies, prices, or a savings claim.

The experience is a calm cookbook in a warm kitchen: five destinations (Today,
Week, Meals, Groceries, Kitchen), photorealistic food, an editorial serif, and
Light and Evening appearances composed separately for desktop and phone. The
approved concept mockups are in [`docs/reference/mockups/`](docs/reference/mockups/README.md).

The [shared read-only demo](https://nutrition-planner.itsagitime.com/) shows the
plan-to-cook journey; it is separate from your local data and does not accept
edits. See the
[progress log](docs/internal/PROGRESS.md) for the verified serving build and
journey evidence, and the [problems log](docs/internal/PROBLEMS.md) for open
issues. The [redesign plan](docs/internal/REDESIGN_PLAN.md) and
[delivery archive](docs/internal/REDESIGN_LEDGER.md#retired-delivery-records)
preserve the October 2026 prototype audit and original commission.

## What You Get

- **A canonical specification.** [`docs/reference/product-specification.md`](docs/reference/product-specification.md)
  holds the v2.0 redesign (R01–R30), the retained domain specification
  with its calculation fixtures (Appendix A), and repository notes (Appendix C).
- **An approved visual target.** Thirty exact registered candidate0.3 families plus accepted Today Sunroom v02 for
  Today, Week, Meals, Explore, recipe detail, cooking, Groceries, and Kitchen, in
  Light and Evening, with a reading guide that resolves their inconsistencies.
- **A binding design language.** `DESIGN.md` (Warm Kitchen) defines tokens,
  typography, spacing, the appearance model, media treatments, and the component
  grammar.
- **A traceable contract.** The [PRD](PRD.md) defines the operational targets.
  The [requirements registry](requirements/README.md) links them to evidence
  and records the status of each requirement.
- **An experience contract.** `experience/` defines the redesigned pages and
  journeys with states, elements, claims, and test-id bindings.
- **A recorded delivery history.** The original build order and engineering bar are in the [redesign plan](docs/internal/REDESIGN_PLAN.md). See the [progress log](docs/internal/PROGRESS.md) for verified journeys and the [visual acceptance contract](docs/reference/selected-2026-10-03/VISUAL-ACCEPTANCE.md) for release comparisons.
- **A deterministic core by design.** Business rules, nutrition arithmetic,
  cost, eligibility, and planning are pure domain logic callable without a
  browser, database, network, or model; image generation, calendar links, and
  assisted import are optional adapters with honest fallbacks.
- **Honest data semantics.** Unknown is never displayed as zero; required
  dietary rules cannot be traded against cost, effort, or variety; history uses
  immutable revisions unless explicitly corrected.

## Documentation Map

| Need | Start Here |
|---|---|
| Accepted scope and acceptance criteria | [Product specification](docs/reference/product-specification.md), [requirements](requirements/README.md), [visual acceptance](docs/reference/selected-2026-10-03/VISUAL-ACCEPTANCE.md) |
| Current implementation evidence and findings | [Progress log](docs/internal/PROGRESS.md), [problems](docs/internal/PROBLEMS.md) |
| Historical redesign evidence | [plan](docs/internal/REDESIGN_PLAN.md), [ledger](docs/internal/REDESIGN_LEDGER.md), [feedback](docs/internal/OPERATOR_FEEDBACK.md) |
| Canonical product/implementation spec | [`docs/reference/product-specification.md`](docs/reference/product-specification.md) |
| Visual target (concept mockups) | [`docs/reference/mockups/README.md`](docs/reference/mockups/README.md) |
| Design language (binding tokens) | `DESIGN.md` at this scenario's root |
| Product charter and targets | [`PRD.md`](PRD.md) |
| Requirements registry | [`requirements/README.md`](requirements/README.md) |
| UX contract (pages and journeys) | [`experience/README.md`](experience/README.md), [`docs/concepts/EXPERIENCE.md`](docs/concepts/EXPERIENCE.md) |
| UI structure | [`docs/concepts/UI-ARCHITECTURE.md`](docs/concepts/UI-ARCHITECTURE.md) |
| Architecture and boundaries | [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) |
| Domain map | [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) |
| Workflows and state machines | [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md) |
| Data model, storage, portability | [`docs/concepts/DATA.md`](docs/concepts/DATA.md) |
| Dependencies and adapters (image-tools, personal-planner, …) | [`docs/concepts/INTEGRATIONS.md`](docs/concepts/INTEGRATIONS.md) |
| Monetization and launch strategy | [`docs/business/MONETIZATION.md`](docs/business/MONETIZATION.md), [`docs/business/GO-TO-MARKET.md`](docs/business/GO-TO-MARKET.md) |
| Deployment and operations | [`docs/operations/DEPLOYMENT.md`](docs/operations/DEPLOYMENT.md), [`docs/operations/RUNBOOK.md`](docs/operations/RUNBOOK.md), [`docs/operations/OBSERVABILITY.md`](docs/operations/OBSERVABILITY.md) |
| Security, performance, testing | [`docs/internal/SECURITY.md`](docs/internal/SECURITY.md), [`docs/internal/PERFORMANCE.md`](docs/internal/PERFORMANCE.md), [`docs/internal/TESTING.md`](docs/internal/TESTING.md) |
| Decisions, progress, known problems | [`docs/internal/DECISIONS.md`](docs/internal/DECISIONS.md), [`docs/internal/PROGRESS.md`](docs/internal/PROGRESS.md), [`docs/internal/PROBLEMS.md`](docs/internal/PROBLEMS.md) |
| Run the scenario | [`docs/QUICKSTART.md`](docs/QUICKSTART.md) |

## Running The Scenario

```bash
# Build API + UI, install pnpm deps, install scenario CLI
make setup   # wraps `vrooli scenario setup`

# Start API + UI in the background
make start   # wraps `vrooli scenario start`

# Machine-readable initialization gates
make orient
```

The local install opens the one personal dataset and does not seed demo plans,
intake, stock, or targets. It includes bundled starter recipes for exploration.
To inspect a populated example plan, use the
[shared read-only demo](https://nutrition-planner.itsagitime.com/). Changes made
there are not part of your local dataset. Ingredient composition in the bundled
starter recipes uses the [USDA FoodData Central SR Legacy
release](https://fdc.nal.usda.gov/download-datasets/); example targets in the
shared demo are illustrative.

Run tests with `make test` (which wraps `vrooli scenario test`), or use
`vrooli scenario test nutrition-planner --phases <relevant-phases>` for scoped
validation. Requirements are validated with
`vrooli scenario requirements validate nutrition-planner --json`.

Nooch opens without sign-in. Anyone who can reach the local instance can read
and change its single local dataset. See [deployment guidance](docs/operations/DEPLOYMENT.md).
The Transfer page's JSON file is a structured data export with declared
omissions, not a complete backup of generated or retained image bytes and
operator prompt edits. Use the stopped-service full backup in the
[runbook](docs/operations/RUNBOOK.md#backup-and-restore) for complete local
recovery; its ZIP is unencrypted and must be stored securely.

## Customize Safely

Keep these seams:

- **Connect-RPC is the default transport.** Every domain endpoint goes through a
  proto service; author proto first, prefer typed messages over opaque JSON
  strings, and never write literal REST paths except the sanctioned
  `RESTException` cases.
- **API owns business rules.** The CLI and UI are translation layers; do not put
  a second planner, cost engine, or eligibility check in either.
- **Pure domain core.** Nutrition, cost, eligibility, and planning calculations
  stay callable without a browser, database, network, or model.
- **Unknown is not zero.** Keep unknown, zero, partial, and complete distinct in
  every serializer, form, total, and claim.
- **Required rules are hard constraints.** Exclusions, equipment, and explicit
  caps can never be optimized away by preferences.
- **Immutable revisions and real persistence.** Recipe edits create revisions;
  history and pinned occurrences are never silently rewritten; schema changes go
  through versioned migrations; multi-record operations are transactional.
- **One design system.** Tokens from `DESIGN.md` only, shared components built
  once, per-medium composition, i18n for every string, and the
  `react-component-library` where it fits.
- **Artwork is data.** Images are manifest-tracked assets with provenance and
  rights. Optional in-app generation is Off by default and currently uses the
  local-only Image Tools route; it is never invoked per view. See
  [`docs/concepts/MEDIA.md`](docs/concepts/MEDIA.md) for the prompt, storage,
  and portability contract.
- **Dependencies flow through Scenario Dependency Analyzer** — never raw package
  managers or hand-edited governance JSON.

## pnpm Everywhere

This scenario assumes pnpm. Scripts use `pnpm` directly (no `npm` fallbacks) to
reduce drift.
