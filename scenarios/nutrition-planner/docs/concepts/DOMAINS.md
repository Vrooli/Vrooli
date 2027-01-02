# Domains — Nutrition Planner

> **Current direction — 2026-12-03 (D-046).** This catalog describes one person using one local install and one implicit dataset. Account ownership, authentication principals, workspace privacy, household collaboration, subscriptions, and multi-customer readiness are not product domains or active requirements. The workspace-shaped database and API identifiers that remain are compatibility implementation details for preserving existing data. Do not build new product capability on those compatibility names. See [D-046](../internal/DECISIONS.md#d-046--single-person-local-install) and the current [PRD](../../PRD.md).

This document is the canonical map of product capabilities, bounded contexts, and ownership
for this scenario. Keep it current whenever a domain is added, renamed, split, merged, or
removed.

The map follows specification ARCH-02 (module boundaries), DOM-01 (vocabulary), and the
redesign extension entities in R21.1. The `Source Paths` column names **real paths** where
code exists today and the **intended location** where it does not; the `Today` line in each
domain's details says which. Today descriptions reflect the current source and the
2026-12-01 receipts in [`../internal/PROGRESS.md`](../internal/PROGRESS.md). Focused tests,
local captures, and synthetic or disposable-runtime evidence establish only the behavior
they exercised; they do not establish end-to-end or production acceptance. Provider
configuration, live runtime behavior, and build identity remain unverified wherever the
receipts say so.


Use this document to answer:

- What product capabilities does this scenario expose?
- Which domain owns each concept, table, proto, endpoint, UI feature, CLI command, and test
  surface?
- Which domain backs each user-facing surface?
- Which concepts are shared, deferred, or deliberately not domains?

System-level architecture belongs in [`ARCHITECTURE.md`](ARCHITECTURE.md). Workflow details
belong in [`FLOWS.md`](FLOWS.md). Storage details belong in [`DATA.md`](DATA.md).

## Domain Inventory

| Domain | Responsibility | Owns Data | Primary Archetype | Secondary Traits | Glossary | Source Paths |
|---|---|---|---|---|---|---|
| health | Report runtime readiness and database reachability. | None. | reporting | query | HealthHandler | `api/handlers/health/` |
| diagnostics | Report scoped, actionable data health and configured capabilities. | None; reads other domains. | reporting | query | DataHealthFinding, CapabilityState | `api/internal/diagnostics/`, `api/handlers/diagnostics/` |
| local-dataset-compatibility | Initialize one implicit local dataset and preserve legacy dataset IDs during migration; no sign-in or dataset-selection feature. | Active local dataset settings; historical workspace-shaped IDs remain compatibility keys. | initialization | integrity, migration | LocalDataset, LegacyDatasetID, IdempotencyKey | `api/internal/workspace/` (compatibility), `api/handlers/workspace/` (compatibility), `cli/domains/workspace/` (local initializer), `packages/proto/schemas/nutrition-planner/v1/workspace/` (legacy wire names) |
| profile-and-preferences | Own the profile, the resumable setup draft, grouped preferences, priorities, and the appearance preference. | Profile, SetupDraft, preference groups, AppearancePreference. | service | crud, validation | Profile, SetupDraft, Preference, Appearance | `api/internal/profile/`, `api/handlers/profile/`, `ui/src/features/onboarding/`, `packages/proto/schemas/nutrition-planner/v1/profile/` |
| dietary-rules-and-eligibility | Compile diet presets and exclusions into required rules and evaluate recipe eligibility with evidence states. | DietRule, preset versions, exclusion assertions; eligibility results are derived. | validation | classification, scoring | DietPreset, Exclusion, AllergenEvidence, Eligibility | `api/internal/profile/rules.go`, `api/internal/eligibility/`, `api/handlers/eligibility/`, `packages/proto/schemas/nutrition-planner/v1/eligibility/` |
| equipment | Own the equipment catalog, the user's physical devices, their capabilities, and the equipment scene manifest. | EquipmentType, KitchenDevice, EquipmentSceneManifest. | classification | crud, query | EquipmentType, KitchenDevice, Capability, SceneSlot | `api/internal/equipment/`, `api/handlers/equipment/`, `ui/src/features/kitchen/` |
| food-and-product-catalog | Own food/product identities, immutable nutrient revisions, label evidence, nutrient definitions, and unit mappings. | Food, Product, revisions, NutrientDefinition, SourceArtifact. | crud | provider, validation | Food, Product, NutrientDefinition, Basis | `api/internal/catalog/`, `api/handlers/catalog/`, `api/internal/nutrients/`, `api/internal/units/`, `packages/proto/schemas/nutrition-planner/v1/catalog/` |
| recipe-library | Own stable recipe identities, immutable revisions, method graphs, components, families, favourites, and archive state. | Recipe, RecipeRevision, Component, MealFamily, favourite flags. | crud | validation, mutation | Recipe, Revision, Draft, Component, Favourite | `api/internal/recipe/`, `api/handlers/recipe/`, `cli/domains/recipe/`, `ui/src/features/meals/`, `ui/src/features/recipe/`, `packages/proto/schemas/nutrition-planner/v1/recipe/` |
| media-and-scenes | Own media assets, scene template versions, meal presentations, the asset manifest, and the deterministic presentation chooser. | MediaAsset, SceneTemplateVersion, MealPresentation. | classification | query, crud | MediaAsset, SceneTemplate, Treatment, SafeTextRegion | `api/internal/artwork/`, `api/handlers/artwork/`, `ui/src/features/media/`, `ui/public/` |
| generation | Quote, reserve, run, review, and activate bounded image-generation jobs through the image-tools adapter. | GenerationPolicy, GenerationJob, BudgetReservation. | orchestration | provider, validation | GenerationPolicy, Quote, Reservation, DedupKey | `api/internal/artwork/`, `api/internal/jobs/`, `api/internal/entitlements/` |
| nutrition-engine | Compute unit-aware contributions, known subtotals, coverage, and target evaluations over explicit scopes. | NutritionTarget; assessments are derived. | scoring | validation, reporting | Contribution, Target, Evaluation, Scope | `api/internal/nutrition/`, `api/handlers/nutrition/`, `packages/proto/schemas/nutrition-planner/v1/nutrition/` |
| routines-and-supplements | Own recurring slot templates and fixed user-defined supplement schedules. | RoutineTemplate revisions, SupplementSchedule revisions. | crud | service | Routine, Anchor, SupplementSchedule, Dose | `api/internal/routine/`, `api/handlers/routine/`, `api/internal/supplement/`, `api/handlers/supplement/` |
| planning-engine | Filter eligible candidates, run the bounded deterministic search, persist plans as dated occurrences, and explain choices. | Plan, PlannedOccurrence, PreparationTask, drafts and run metadata. | orchestration | scoring, validation | Occurrence, Slot, Draft, Lock, ReasonCode | `api/internal/planning/`, `api/handlers/planning/`, `ui/src/features/today/`, `ui/src/features/week/`, `packages/proto/schemas/nutrition-planner/v1/planning/` |
| explore | Rank curated and user-approved recipes for an explicit context through the planner's eligibility path, with structured reasons. | Curated catalog entries, RecommendationContext. | scoring | query | RecommendationContext, Section, Reason | `api/internal/explore/`, `api/handlers/explore/`, `ui/src/features/explore/` |
| cooking-sessions | Own cooking sessions, explicit step completion, durable timers, and the finish flow. | CookingSession, CookingStepCompletion, CookingTimer. | mutation | orchestration | Session, StepCompletion, Timer, BatchConfirmation | `api/internal/cooking/`, `api/handlers/cooking/`, `ui/src/features/cooking/` |
| inventory-and-batches | Own the stock ledger, qualitative and exact assertions, storage, use-soon flags, prepared batches, leftovers, and reservations. | InventoryEvent, assertions, PreparedBatch, reservations, purchase events. | mutation | reporting, validation | StockLedger, AmountMode, Batch, Reservation | `api/internal/inventory/`, `api/handlers/inventory/`, `packages/proto/schemas/nutrition-planner/v1/inventory/` |
| cost-and-price-book | Own price observations, packages, allocated portion cost, checkout estimate, and recorded actual spend. | PriceObservation, package offers. | scoring | query, reporting | PriceObservation, PortionCost, Checkout, Coverage | `api/internal/cost/`, `api/handlers/cost/`, `api/internal/money/`, `packages/proto/schemas/nutrition-planner/v1/cost/` |
| shopping-list | Derive stable shopping rows from a plan scope and inventory policy, hold Review/Shop state, and produce plan-change diffs. | ShoppingListSnapshot, rows, manual items, overrides, picked-up state. | aggregation | mutation, reporting | ShoppingList, Row, PickedUp, HaveThis, Diff | `api/internal/shopping/`, `ui/src/features/groceries/` |
| intake-and-feedback | Record consumption, corrections, deviations, and explicit preferences. | ConsumptionEvent, corrections, Feedback. | mutation | validation, classification | ConsumptionEvent, Correction, Feedback | `api/internal/nutrition/intake_sqlite.go`, `api/internal/feedback/` |
| calendar-link | Link preparation and cooking tasks to personal-planner events through a verified adapter. | CalendarLink. | provider | orchestration | CalendarLink, ExternalKey, SyncState | `api/internal/calendarlink/` |
| transfer-and-documents | Own versioned import/export, legacy migration, restore, and printable documents. | Staged imports, restore checkpoints, rendered documents. | orchestration | reporting, validation | Envelope, StagedImport, Restore, Document | `api/internal/portability/`, `api/handlers/portability/`, `ui/src/features/transfer/`, `packages/proto/schemas/nutrition-planner/v1/portability/` |
| provider-and-job-adapters | Bound external requests, structured proposals, and background job execution. | Job records, provider cache, proposals. | provider | orchestration, infrastructure | Job, Proposal, ProviderAdapter | `api/internal/providers/`, `api/internal/assistance/`, `api/internal/jobs/`, `api/handlers/jobs/` |
| local-generation-budget | Bound optional model and image-generation work for this local install. It is not a customer entitlement or billing feature. | Local allowance and reservation records; workspace-shaped storage is legacy compatibility. | validation | service | LocalBudget, Reservation, Allowance | `api/internal/entitlements/` (legacy compatibility; do not extend billing seams) |
| application-services | Compose domain modules, transactions, revision checks, idempotency, and local-dataset integrity. | Operation and idempotency records. | composition-root | orchestration, validation | LocalDatasetID, Operation, Revision | `api/main.go`, `api/internal/modules/`, `api/internal/server/` |
| ui | Compose domain APIs into the five-destination, per-medium application. | Browser preferences, drafts, the offline outbox. | query | reporting, mutation | Today, Week, Meals, Groceries, Kitchen | `ui/src/app/`, `ui/src/layout/`, `ui/src/theme/`, `ui/src/api/`, `ui/src/features/` |

## Domain Details

Each entry names what the domain owns, its load-bearing rules, the operational targets it
serves, and what exists today.

### health and diagnostics

- **Owns**: readiness, database reachability, scoped data-health findings (failed jobs,
  stale prices, unknown targets, unresolved recipes), and the capability states other
  surfaces read to decide whether an action exists (R21.3, OPS-02).
- **Key rule**: an unconfigured provider is a supported state, not an unhealthy app.
- **Targets**: OT-P0-014, OT-P0-017. **Today**: health and diagnostics handlers are present;
  diagnostics is served at `/api/v1/diagnostics` and reports findings for the implicit local dataset and
  configured capabilities. Unit/handler evidence exists. Live readiness and provider
  capability state are not established by the December receipts; the template
  `capabilities` module advertising `audio-tools` remains a remnant.

### local-dataset-compatibility

- **Owns**: startup of the one active local dataset and integrity of its persisted IDs.
- **Key rule**: the local install has no account principal, owner selection, or dataset picker.
  Legacy workspace-shaped IDs are not identities or privacy boundaries.
- **Targets**: OT-P0-001. **Today**: startup resolves the active local dataset internally;
  ordinary UI and CLI flows do not expose workspace lifecycle. Compatibility reads preserve
  older rows without allowing ordinary handlers to select their IDs. A separate internal,
  read-only recovery reader exists; an operator-facing per-dataset archive/restore workflow
  remains open. The legacy table and wire names are recorded implementation debt. The
  supported full-install backup preserves these records with their media and configuration.

### profile-and-preferences

- **Owns**: the applied profile and its revision, the resumable setup draft (Your food, Your
  kitchen, Your rhythm, Ready), the Preferences groups (R15.3: food rules, personal serving scale, time and effort, variety
  and favourites, planning routine, nutrition targets and
  supplements, shopping), priority weights, and the appearance preference (Light, Evening,
  Follow device; presentation Immersive, Editorial, Minimal; generation permission).
- **Key rule**: a draft is never active; applying is atomic and previews conflicts. Theme
  has no food or planning side effects (R05.2).
- **Targets**: OT-P0-002, OT-P0-016, OT-P0-020. **Today**: applied profile, resumable setup,
  grouped preferences, appearance, and canonical equipment selection are implemented and
  exercised in UI/API tests. Setup recovery now retains unsaved choices on failure and
  supports retry/discard. The full selected visual matrix and live identity/runtime
  acceptance remain open.

### dietary-rules-and-eligibility

- **Owns**: data-driven presets, composable exclusions, allergen evidence states, compiled
  rules, and the stateless eligibility evaluator.
- **Key rule**: missing evidence is `needs_information`, never a pass; no preference weight
  overrides a required rule (ACT-020). Planning, Explore, and swap build eligibility input
  through one shared builder (B7).
- **Targets**: OT-P0-006, OT-P0-018. **Today**: the evaluator and shared planner eligibility
  path apply exclusions, allergens, evidence states, and canonical equipment IDs; current Go
  eligibility tests cover excluded groups and legacy equipment aliases. Full visual and
  production-provider acceptance are not established.

### equipment

- **Owns**: the initial catalog (R15.2), physical devices distinct from capabilities (a
  range provides cooktop and oven; a multicooker provides only its selected functions),
  counts and capacities, and the scene manifest (slots, layers, markers).
- **Key rule**: tiles are the complete selection interface; the scene reflects selection
  from data; zero equipment is valid; removing a device previews affected future methods
  (R15.2, R20).
- **Targets**: OT-P0-020, OT-P0-021. **Today**: the profile persists appliance, cookware,
  tool, and physical-device selections; Kitchen and setup share canonical catalog IDs, and
  eligibility checks method requirements against those IDs. The UI supports the specified
  appliance and cookware/tool choices, including refrigeration/freezer and basic-utensil
  access. The scene is still a single kitchen image with a cooktop marker, not the layered
  selectable equipment scene required by R20; device records also need stricter validation.

### food-and-product-catalog

- **Owns**: food concepts, products, immutable revisions, nutrient definitions and evidence,
  source artifacts, unit mappings.
- **Key rule**: provider or model output arrives as a proposal; a generic profile and a
  label profile are never added together.
- **Targets**: OT-P0-010, OT-P1-002. **Today**: catalog CRUD, immutable product evidence,
  nutrient definitions, and unit-aware recipe/plan contribution paths are implemented and
  covered by API/UI and export fixtures. Review surfaces flag possible duplicate product
  evidence without changing counts. External catalog/provider configuration and full
  production acceptance remain unverified.

### recipe-library

- **Owns**: recipe identity and status, immutable revisions (yield, ingredients, methods,
  evidence, source), components, families, favourites, archive.
- **Key rule**: a name-only draft is valid; readiness is separate from eligibility; edits
  create revisions and never rewrite pinned history (FIX-01, FIX-07).
- **Targets**: OT-P0-003, OT-P0-004, OT-P0-005. **Today**: revisioned recipes, graph validation,
  editing, pinned source/evidence, visual Recipe Map, and explicit plan-only scaling are
  implemented. UI/API tests and disposable backup/restore journeys cover these paths; live
  production acceptance and the full visual matrix remain open.

### media-and-scenes

- **Owns**: media assets (content hash, dimensions, format, rights, provenance, approval),
  scene template versions (geometry, food region, safe regions, compatibility), meal
  presentations (recipe revision, asset, appearance, composition, crop, focal point), and
  the deterministic chooser: honor Minimal; Editorial uses an eligible photo; Immersive tries
  an approved matching scene, then an approved cutout, then an ordinary photo, then Minimal
  (R17.1).
- **Key rule**: choosing a presentation never enqueues generation; an image failure falls to
  the next treatment without shifting titles or controls; rendering eligibility is not
  recipe eligibility.
- **Targets**: OT-P0-017, OT-P0-021. **Today**: a typed starter artwork manifest, selector,
  Nooch brand assets, and a subset of reviewed interface imagery exist. The complete reviewed
  scene/equipment/ingredient inventory, full presentation matrix, and production artwork
  acceptance remain open.

### generation

- **Owns**: the generation policy (Off and manual Ask each time at launch), quotes,
  atomic budget reservations and settlement, dedup keys, job states, review, and activation
  (R18).
- **Key rule**: default Off; no generation from views, theme changes, search, hover, or
  resize; a stale result is never activated against a newer revision; execution goes through
  the image-tools adapter only (D-029).
- **Targets**: OT-P1-007, OT-P1-004, OT-P2-006. **Today**: policy, job, reservation, review,
  and Image Tools workflow code exists. The image-tools execution route and complete
  in-app generation workflow are not accepted: provider configuration, live execution, and
  reviewed production inventory remain open.

### nutrition-engine

- **Owns**: contribution arithmetic, subtotals, unresolved contributors, coverage, target
  evaluation over Selected meal, Planned day, Recorded so far, Expected day, and Selected
  week (NUT-04).
- **Key rule**: unknown is not zero; an upper bound cannot pass with unbounded unknowns; a
  dinner's protein never appears as the day's (R08.3).
- **Targets**: OT-P0-010. **Today**: unit-aware assessments cover pinned recipe and plan
  evidence, known subtotals, unresolved contributors, supplements, and scoped targets;
  recorded intake and corrections persist through native backup/restore. UI, API, and export
  fixtures exercise these paths. A dinner-only daily upper target remains unresolved, and
  this evidence is not end-to-end production acceptance.

### routines-and-supplements

- **Owns**: recurring slot templates with anchors, and supplement schedules with fixed
  user-entered doses, pause, and resume.
- **Key rule**: the optimizer never changes a dose (R23 #13); templates generate dated
  occurrences, never history.
- **Targets**: OT-P0-010. **Today**: revisioned routine and supplement schedules have UI
  flows; schedules support expected amounts while historical intake retains its recorded
  product evidence. Standalone and scheduled supplement intake preserve local dates and
  corrections through native recovery. Full visual/runtime acceptance remains open.

### planning-engine

- **Owns**: candidate filtering, bounded seed-reproducible search, persisted plans as dated
  occurrences with stable identities, locks, open and social slots, leftovers links,
  preparation tasks, swap quotes, and explanations.
- **Key rule**: generation is separate from apply; a timeout is not infeasibility; Today and
  Week read the persisted plan (D-033); Next week never replans unrelated days silently.
- **Targets**: OT-P0-007, OT-P0-008, OT-P0-009. **Today**: bounded planning, persisted dated
  occurrences, locks, open/social slots, swap/review, preparation tasks, and explicit apply
  flows are implemented. Current local and read-only public receipts exercised plan-to-cook,
  revalidation, and selected-day edits; a measured synthetic fixture estimated 271 hands-on
  minutes with reuse versus 328 without. Public optional providers, the personal baseline,
  full visual acceptance, and end-to-end release acceptance remain open.

### explore

- **Owns**: the curated catalog query, sections (For your week, Use what you have, Quick
  meals, Something different, Cook once eat twice, Affordable additions), structured reasons,
  Save (idempotent), Add to or Replace an occurrence with revalidation.
- **Key rule**: hard constraints filter first through the planner's eligibility path; a
  reason never claims more than its evaluated inputs (R11.2).
- **Targets**: OT-P0-018. **Today**: Explore provides evidence-aware sections, filtering,
  independent favorite/save actions, and explicit Add, Replace, and Adapt flows through
  eligibility and plan revalidation. Browser/component journeys cover recovery and action
  separation; the selected full visual matrix and production acceptance remain open.

### cooking-sessions

- **Owns**: sessions pinned to recipe revision, method, scale, and occurrence; step
  completion events; timers with absolute timestamps and revisions; the finish flow.
- **Key rule**: viewing a step never completes it; timer expiry never completes a step or
  meal; finishing never records intake by itself (R13).
- **Targets**: OT-P0-019. **Today**: cooking sessions pin recipe/method context and support
  step actions, durable timers, and finish flows. Current browser journeys cover timer
  expiry, offline replay, stale-write recovery, step focus, and plan-to-cook. Cross-tab timer
  synchronization and physical assistive-technology acceptance remain open.

### inventory-and-batches

- **Owns**: the event ledger, amount modes (exact, estimated, qualitative, out, unknown) with
  the original expression, storage location, use-soon flags with source, last-checked
  evidence, prepared batches, reservations, purchase events.
- **Key rule**: reservations never decrement on-hand; batches consume raw ingredients once;
  "Have some" never subtracts invented grams (R23 #8–#10).
- **Targets**: OT-P0-011, OT-P0-020. **Today**: stock assertions preserve qualitative or
  exact amounts and original source; storage, use-soon, prepared batches, leftovers, and
  reservations are represented. Disposable journeys covered partial purchases, batch use,
  restore, and plan demand. Physical accessibility and full release acceptance remain open.

### cost-and-price-book

- **Owns**: price observations with conditions and freshness, package offers, allocated
  portion cost, checkout estimate, recorded actual spend.
- **Key rule**: the three money views stay separate; unknown price is never free.
- **Targets**: OT-P0-012. **Today**: price observations feed distinct allocated ingredient,
  estimated checkout, and confirmed-spend views. Current receipts exercised grocery pricing,
  acquisition evidence, partial known prepared-batch cost, PDF, and CSV fixtures. External
  price-provider configuration and production acceptance remain unverified.

### shopping-list

- **Owns**: stable rows derived from canonical requirement grouping with source
  contributions, Review/Shop mode, picked-up state, manual items, overrides, and plan-change
  diffs (Added, Changed, No longer needed).
- **Key rule**: checking is picked-up only; Have this is a stock assertion, not a check;
  Confirm purchases is the only path to purchase events (R14.2).
- **Targets**: OT-P0-011, OT-P0-014. **Today**: stable rows derive from plan demand and stock
  policy, with source contributions, quantities, review/shop state, manual items, overrides,
  and explicit purchase confirmation. Offline retry/review/undo and repeated-trip quantities
  were exercised in disposable browser journeys. Provider and full release acceptance remain
  open.

### intake-and-feedback

- **Owns**: consumption events with pinned snapshots, corrections, deviation reasons,
  explicit dislikes, cooldowns.
- **Key rule**: a scheduled or cooked meal is not evidence of eating; missing feedback stays
  unknown.
- **Targets**: OT-P0-008, OT-P1-006. **Today**: intake records can pin planned/cooked meal or
  supplement evidence, preserve recorded amounts and dates, and accept corrections; explicit
  preference feedback is represented separately. Native backup/restore and browser journeys
  cover selected intake flows. Personal baseline and full production acceptance remain open.

### calendar-link

- **Owns**: links between a nutrition task (prep or cooking) and an external calendar event:
  source task and revision, external event id and revision, sync state, operation identity,
  and a stable idempotent external key.
- **Key rule**: deleting a calendar block unschedules time only; completing a calendar task
  never records eating; a cross-day move previews plan implications (R24.3).
- **Targets**: OT-P1-008. **Today**: the calendar handoff preserves plan, recipe, method, slot,
  and browser time-zone pins and supports explicit time/fold selection, unscheduling, and
  recovery in managed instances with disposable data. Nooch discovered Planner
  through lifecycle, retained its saved plan after restart, and kept prep work available
  when Planner stopped. Restoring and canceling a cooking block changed Planner's
  fixed busy time by the block's duration. A handoff using the operator's Planner account remains unverified.

#### Ownership Boundary With personal-planner

| Concern | Owner |
|---|---|
| Meal choices, recipes, servings, ingredient requirements, prep and cooking tasks, actual food records | nutrition-planner |
| Calendar event timing, calendar semantics, availability | personal-planner (through its verified API) |
| The link between the two | nutrition-planner `calendar-link` |

Meal slot dates alone do not require timed events. Without the adapter, prep tasks stay
untimed inside nutrition-planner; nutrition-planner never builds a competing calendar
(R24.2–R24.3).

### transfer-and-documents

- **Owns**: `daily.recipes` and `daily.workspace` envelopes, the legacy adapter, staged
  imports, restore checkpoints, recipe/week/grocery PDFs, grocery CSV.
- **Key rule**: parse and preview never mutate; restore never carries authority; exports
  include new media, equipment, and preference metadata and state omissions (R25.2).
- **Targets**: OT-P0-013. **Today**: versioned backup/restore, legacy migration, scoped recipe,
  week, and grocery PDFs, and grocery CSV are implemented. Current fixtures cover mapped
  records, checkpoint recovery, legacy formats, long A4/Letter documents, and multiline CSV;
  disposable restore journeys preserved recipe, plan, equipment, stock, and nutrition.
  Broader coverage warnings and end-to-end production acceptance remain open.

### provider-and-job-adapters

- **Owns**: external request execution, structured proposals, job state, retries,
  cancellation, and safe URL fetch.
- **Key rule**: every provider is optional; extraction success is tracked separately from
  proposal application; fetched content is untrusted data.
- **Targets**: OT-P1-001, OT-P1-002, OT-P1-003, OT-P1-004, OT-P1-005. **Today**: provider
  adapters, proposal/extraction flows, durable text-import jobs, retries, cancellation, and
  safe-fetch paths have implementation and focused tests; the local build candidate exercised
  capture/retry/save/reopen. Pasted text and text attachments use validated local-only Gateway
  proposals when configured, with deterministic manual fallback and persisted review results.
  Configured external providers, credentials, and live runtime execution remain unverified.

### local-generation-budget

- **Owns**: operator-controlled limits and reservations for optional model or image-generation
  work on this installation. Required restrictions, nutrition checks, and data export are never
  gated by the budget.
- **Key rule**: this is local resource control, not a user entitlement or subscription.
- **Targets**: OT-P2-001. **Today**: the code still stores generation allowances behind the
  legacy `internal/entitlements` package. Billing adapter types and workspace-keyed schema
  remain superseded commercialization debt; do not extend them as product capability.

### application-services

- **Owns**: module composition, transactions, revision checks, idempotency, and orchestration
  across local-domain operations.
- **Key rule**: the same idempotency key with a materially different payload is a conflict.
- **Targets**: OT-P0-001, OT-P0-014. **Today**: application modules compose dataset integrity,
  idempotency, revisions, and domain operations; focused API suites and disposable browser/API
  journeys cover selected transactions and recovery. Workspace-shaped scope checks remain
  compatibility details, not user authentication or multi-user privacy controls.

### ui

- **Owns**: routes, per-medium composition, accessible editing, i18n, honest lifecycle
  states, the offline outbox for shopping and timers.
- **Does not own**: arithmetic, eligibility, planning, cost, presentation choice, or
  authorization.
- **Targets**: OT-P0-015, OT-P0-016, OT-P0-021. **Today**: the five-destination application,
  responsive surfaces, i18n, offline shopping/timer recovery, and domain-backed editing are
  implemented and covered by the reported UI suite and focused browser captures. The selected
  full visual matrix, physical assistive-technology acceptance, BAS local-dataset journeys, public
  optional providers, and end-to-end/production acceptance remain open; see
  [`EXPERIENCE.md`](EXPERIENCE.md) and [`UI-ARCHITECTURE.md`](UI-ARCHITECTURE.md).

### Which Domain Backs Each Surface

| Surface | Route (R03.1) | Backing domains |
|---|---|---|
| Today | `/today` | planning-engine, media-and-scenes, nutrition-engine, intake-and-feedback, routines-and-supplements |
| Week | `/week` | planning-engine, nutrition-engine, cost-and-price-book, inventory-and-batches (leftovers), calendar-link (Schedule prep) |
| Meals — Your meals | `/meals` | recipe-library, dietary-rules-and-eligibility, media-and-scenes |
| Explore | `/meals/explore` | explore, planning-engine, dietary-rules-and-eligibility, inventory-and-batches, media-and-scenes |
| Recipe detail and map | `/meals/:id` | recipe-library, nutrition-engine, media-and-scenes, transfer-and-documents (print) |
| Cooking | `/cook/:sessionId` | cooking-sessions, recipe-library, inventory-and-batches, intake-and-feedback |
| Groceries | `/groceries` | shopping-list, inventory-and-batches, cost-and-price-book |
| Kitchen — On hand | `/kitchen` | inventory-and-batches, explore (Find meals) |
| Kitchen — Equipment | `/kitchen` | equipment, dietary-rules-and-eligibility (affected methods) |
| Kitchen — Preferences | `/kitchen` | profile-and-preferences, dietary-rules-and-eligibility, nutrition-engine (targets), routines-and-supplements |
| Onboarding | setup flow | profile-and-preferences, equipment, dietary-rules-and-eligibility |
| Settings | `/settings` | profile-and-preferences (appearance, units), generation, calendar-link, transfer-and-documents (Data & exports), diagnostics |

Nutrition and Data are no longer primary destinations (D-031): nutrition analysis lives in
Week › Nutrition, the Today overview, and the recipe Nutrition tab; transfer lives in
Settings › Data & exports.

## Shared Concepts

These terms are used the same way across every domain document.

| Concept | Meaning | Owner |
|---|---|---|
| Domain | Product capability boundary that should be easy to find, test, and delete. | This document defines the map; code owns implementation. |
| Surface | API, UI, CLI, or contract layer exposing the same capability. | [`ARCHITECTURE.md`](ARCHITECTURE.md). |
| Seam | Test-substitutable boundary wired once in production. | [`../internal/SEAMS.md`](../internal/SEAMS.md). |
| Requirement | Implementation-facing measurement tied to the PRD. | `requirements/`. |
| Derived assessment | A value recomputed from input revisions and a policy version, never stored as independent truth. | The computing engine. |
| Capability state | What an adapter or optional feature can actually do right now. | diagnostics. |

### Vocabulary Separation (DOM-01)

These concepts stay separate even where storage co-locates them. Collapsing any two of them
is the root defect the domain model exists to prevent.

| Concept | Meaning | Must not be confused with |
|---|---|---|
| Food concept | Generic edible item or state, such as cooked lentils. | A particular package or store offer. |
| Product | Specific branded or packaged formulation. | Every product with a similar name. |
| Food/product revision | Snapshot of composition, serving definitions, and evidence. | Mutable catalog metadata. |
| Ingredient use | Quantity of a food, product, or component in one recipe. | An extra purchase each time a step references it. |
| Recipe | Stable meal or component identity. | One immutable version of it. |
| Recipe revision | Immutable composition, yield, method, and assertions. | The current recipe pointer. |
| Planned occurrence | Date and slot, pinned recipe, servings, status. | Evidence of consumption. |
| Prepared batch | Actual output of a cooking event. | A scheduled cooking task. |
| Consumption event | What the user recorded eating or taking. | Plan acceptance or a finished cooking session. |
| Step viewed | The step on screen in cooking mode. | A step completion event. |
| Timer elapsed | A timer reached zero. | A completed step or meal. |
| Picked up | A shopping row checked while shopping. | A purchase, stock change, or intake. |
| Have this | A stock assertion with quantity or qualitative evidence. | A checked shopping row. |
| Available (inventory) | The user asserts some stock exists. | A measured quantity or food-safety claim. |
| Physical device | A piece of equipment the user owns. | A capability it provides. |
| Media asset | Bytes plus provenance and rights. | A presentation decision or recipe evidence. |
| Serving inspiration | A generated image of the meal. | Proof of ingredients, portions, or nutrition. |
| Appearance | Light, Evening, or Follow device. | Meal type, recipe, or plan. |
| Price observation | Dated package offer or user assertion. | A universally current price. |
| Target | A configured bound with scope. | A universal dietary recommendation. |
| Assessment | Evaluation against a versioned policy and input revisions. | A permanent property of a meal. |

## Deferred Personal Features

| Candidate Feature | Why Deferred | Revisit Trigger |
|---|---|---|
| scene-studio | User-created scene templates need budgets, region marking, and review (R18.5). | OT-P2-006. |
| preference-learning | Transparent explicit rules come first; learned ranking needs data and calibration. | OT-P1-006 evidence plus a measured outcome. |
| price-research-assistance | Needs a useful source, freshness evidence, and a bounded local budget. | OT-P2-005. |

Household collaboration, public recipe sharing, marketplace features, billing, and customer
accounts are outside the single-person product direction (D-046). They are not deferred
product commitments and must not be treated as active roadmap items. Reconsider them only if
the operator changes direction.

## Non-Domains

These are important but must not become product domains:

- `api/internal/server/`, `api/internal/module/`, `api/internal/modules/` — composition and
  registry substrate.
- `api/internal/database/`, `api/internal/middleware/`, `api/internal/httpc/` — cross-cutting
  infrastructure.
- `api/internal/decimalx/`, `api/internal/money/`, `api/internal/units/` — arithmetic
  substrate.
- `api/internal/testutil/` — cross-domain test harnesses.
- `api/meal_journey_test.go` — mounted end-to-end journey across planning, shopping,
  cooking, nutrition, and portability; it is validation evidence for several domains,
  not a product domain.
- `api/internal/capabilities/` — template remnant advertising `audio-tools`; remove.
- `packages/proto/` — generated wire contracts.
- `ui/src/components/`, `ui/src/test-utils/` — shared UI primitives and test support.
- `ui/src/lib/useDialogFocusTrap.test.tsx` — cross-surface keyboard interaction test for
  the shared dialog-focus hook.

If one of these starts using product vocabulary, split the product piece into an owning
domain.

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system shape and module boundaries
- [`FLOWS.md`](FLOWS.md) — journeys and state machines
- [`DATA.md`](DATA.md) — entities and storage
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — dependency contracts
- [`EXPERIENCE.md`](EXPERIENCE.md) — surfaces and composition
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — boundary registry
- [`../internal/REDESIGN_PLAN.md`](../internal/REDESIGN_PLAN.md) — current-state inventory and build order
- [`../reference/product-specification.md`](../reference/product-specification.md) — R03, R21, R24, Appendix A §12, §17
