# Integrations — Nutrition Planner

> **Current operator direction (D-046, 2026-12-03):** This scenario is a single-person local install with one dataset. No account/workspace chooser, multi-user isolation, or tenant integration is in scope. Local storage and optional providers support this one person's use; demo data stays in a separate explicitly invoked demo environment. Preserve data integrity and backup/restore.

This document is the canonical dependency contract for resources, other scenarios, and
third-party services used by the scenario.


Use this document to answer:

- What does the scenario depend on, at runtime and during development?
- Which dependencies are required versus optional?
- Which domain uses each dependency, and through which contract?
- What degrades when a dependency is absent, and how is that reported?
- Where is the dependency declared or configured?

The core loop — setup, capture, eligibility, planning, groceries, inventory, cooking, intake,
portability — runs on local data with bundled curated artwork. Image Tools is optional for
local artwork generation. Diagnostics checks local model readiness with a bounded, read-only request.
With their server configuration present, USDA food lookup and local-only assisted meal capture
are available in Meals. Capture also reviews recipe URLs and text attachments. Photo text
recognition uses the local Image Tools analysis service when available.

**Capability-state rule (R21.3).** The API reports what each adapter can actually do right
now — configured, unconfigured, unavailable, or access revoked — through its capability and
diagnostics endpoints. The UI reads that state and shows an honest disabled explanation or
omits the action; an unconfigured adapter never produces a dead button, a fake success, or a
hardcoded provider response presented as real.

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | When Absent |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | every persistence-backed domain | `api-core/database`, per-domain schemas and migrations | API reports unhealthy; UI shows a load error, never a fake empty state. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile, `vrooli scenario start` | Direct binary starts bypass ports and health checks; unsupported. |
| Local dataset identity | local implementation | yes | persistence-backed domains | One local database and one active dataset; no user-selectable workspace or account identity. | The single local dataset remains usable; storage errors are reported clearly. |
| `image-tools` | scenario | optional | Artwork generation, diagnostics, and photo text recognition | Connect artwork jobs with `local_only` and the multipart `POST /api/v1/analysis/ocr` endpoint for explicitly attached images | Bundled assets and manual capture remain available. |
| `ai-gateway` | scenario | optional | assisted meal capture | Connect `InferenceService.Run` with the local-only `extract.structured` role | Meal notes and recipe ingredients remain editable by hand. |
| `personal-planner` | scenario | no (P1) | calendar-link | Verified owner confirmation and event command recovery in the Personal Planner UI | Prep and cooking tasks stay untimed inside nutrition-planner. |
| `notification-hub` | scenario | no (P1) | provider-and-job-adapters, cooking-sessions | Proposed external delivery | Weekly draft badges and timer alerts stay in the app. |
| `document-manager` | scenario | no (P1) | transfer-and-documents | Optional attachment custody | Local blob storage. |
| `@vrooli/react-component-library` | shared package | yes (UI build) | ui | Linked package imports; contribution through its draft workflow | n/a — build dependency. |
| USDA FoodData Central | third-party API | optional | food-and-product catalog | Search, review, save to catalog, and pin a revision to a recipe ingredient | Use existing catalog entries or enter an ingredient manually. |

## Vrooli Resources

The service manifest declares no resource dependencies. SQLite is embedded storage;
`resource-openrouter` and `resource-ollama` are not Nutrition Planner dependencies.

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| None required at runtime | not-applicable | One person's dataset on in-process SQLite with bundled artwork. | A measured single-user capacity limit or an explicitly commissioned product change. |
| `resource-openrouter`, `resource-ollama` | indirect, optional | Model execution for image generation and assisted import. nutrition-planner never calls them; ai-gateway routes to them, and image-tools calls ai-gateway. | Only if routing ownership changes. |

Provider credentials live in the platform secret store and are resolved by the owning scenario;
they never appear in nutrition-planner config, its database, exports, logs, or client bundles
(R25.3).

## Scenario Integration Targets

The sections below cover optional and proposed integrations. The Image Tools edge is
declared with startup policy `ignore`, so starting Nooch does not start Image Tools.

### image-tools (with ai-gateway behind it)

- **Two uses.** (1) **Development-time asset production** of the curated kit —
  scene templates, composed Today scenes, editorial recipe photos, the equipment layer kit,
  ingredient icons — authorized by the operator on 2026-09-22 (D-029; plan in
  [`../internal/REDESIGN_PLAN.md` §7](../internal/REDESIGN_PLAN.md#7-production-artwork)).
  (2) **In-app opt-in generation** (OT-P1-007) through a nutrition-planner generation adapter.
- **Commands** for production work: `image-tools ai generate` (text to image), `ai edit`
  (identity-preserving: place a recipe photo into a scene template, relight day to evening),
  `ai inpaint` and `ai object-removal` (empty counters, cabinet infill), `ai bg-removal`
  (cutouts, ingredient icons), `ai upscale`; `image-tools ops resize|crop|convert|compress`
  (renditions, WebP/AVIF); `image-tools jobs get|wait|list|cancel|download` (durable async
  jobs — block once with `jobs wait`, never poll). Confirm flags with `image-tools ai <op>
  --help`.
- **Runtime contract.** The adapter calls image-tools' Connect services (proto under
  `packages/proto/schemas/image-tools/v1/`, including `ai` and `jobs`) and maps their job
  states onto nutrition-planner's GenerationJob; quotes, atomic budget reservation, dedup
  keys, review, and activation stay in nutrition-planner (R18). The adapter never calls a
  model provider directly and never holds provider credentials.
- **Available route.** Settings offers a text-only meal photo or Today scene after local
  opt-in and a separate quote acceptance. The quote locks the recipe revision, appearance,
  exact prompt, model, operation identity, and a maximum provider charge of $0. Submission
  pins Image Tools to `local_only` with automatic acquisition disabled. Paid routes require
  an enforceable pre-dispatch bound and explicit authorization, including reconciliation
  of D-043's cumulative artwork allowance.
- **Recovery and review.** Settings can resume an ambiguous submission using the same
  Image Tools operation ID, check an admitted job, and cancel a job with a known downstream
  ID. If cancellation follows a lost admission response, Nooch retains the pending record
  and suppresses the result. The upstream execution status remains unknown to Nooch.
  Successful images are stored with a content hash, source job, and model and execution
  references. Review and activation are separate actions. Display binds to the exact recipe
  revision and appearance, and falls back to bundled or minimal media when unavailable.
- **Rules.** Generation policy defaults Off; no spend from views, theme changes, search, hover,
  or resize; only task-relevant data is sent (a reviewed visual summary and references, never
  targets or supplement schedules); a style reference is cropped to the photograph region so
  the model does not copy UI; every result carries provenance and reported cost into the asset
  manifest and passes review before activation.
- **Absent or unconfigured.** Curated bundled assets and the editorial/minimal treatments cover
  every surface; Settings › Generation & usage shows the capability as unavailable; AT-043.

### ai-gateway

With `AI_GATEWAY_URL` configured, **Suggest from notes** sends only the pasted recipe text
to the configured local/private gateway with the confidential privacy class and local-only
profile. Public DNS endpoints are rejected by configuration validation. The gateway must
honor the local-only profile and keep inference on local providers; confirm its effective
route before sending personal recipe text. Nooch checks that
proposed titles and ingredient lines appear in the source. The operator can select any of those
details, edit the resulting draft, and save it separately. The original source is retained at
save. An unavailable model leaves the source and manual capture available.

The durable **Review notes** path also uses the local extractor when configured. It stores the
source before running extraction, saves the validated proposal in the same review job, and
replays that stored result instead of requesting another model response. When the gateway is
unavailable or returns an invalid proposal, the deterministic parser remains the fallback;
neither path saves a recipe until the user selects details and saves the draft.

### USDA FoodData Central

With `NUTRITION_FDC_API_KEY` configured, **Meals → FoodData Central** searches provider
records on request. The review shows the selected record, published version when available,
retrieval date, nutrient basis, and evidence link. A separate confirmation saves the reviewed
snapshot so it can be selected as an ingredient’s nutrition source. Retries use the saved
catalog revision and make no provider request. Nutrients missing from the source and allergen
evidence remain unknown. See the [configuration reference](../reference/configuration.md).

### Personal Planner

Nooch owns meals, servings, and prep tasks. Personal Planner owns calendar times and requires
its verified owner identity. From **Week → Time & cost**, a saved prep or cooking task opens
the typed Nutrition v1 event handoff in Personal Planner. Its URL fragment carries the stable
source event ID, workspace, planned date and slot, plan revision, pinned recipe revision,
Nooch browser time zone, and duration estimate when one is available. The owner confirms the
local start time in Personal Planner. A new ambiguous wall time requires an earlier or later
occurrence. Reopening a saved block preserves the selected occurrence.

The calendar looks up a stable typed source command key scoped to the verified owner before
creating an event. Personal Planner stores `nutrition_origin` separately from editable
calendar content. A lost response can be reconciled by checking the same key. A different or
unverified recipe source opens a review state with a link to the full calendar.
Failed status checks hide calendar write controls until access is verified again. Moving a
block across dates prompts review of the Nooch meal and leftover dependencies. Unscheduling
removes the block from the calendar and keeps its command history for recovery or restoration.
The calendar leaves the meal plan unchanged.

Set `PERSONAL_PLANNER_UI_URL` to the browser-facing Personal Planner base URL for a remote
deployment. A same-machine Nooch session can resolve a running Planner through lifecycle
discovery. The Nooch installation never holds calendar credentials. If no browser destination
is available, prep stays untimed. Personal Planner reports whether the user can access the
calendar after the handoff.

Meal, prep, cook, shopping, and fast events use Personal Planner's typed Nutrition event
contract. Prep and cook keep their local-time/DST review editor before the typed event is saved.
**Week** offers
a review link for each saved meal occurrence, and **Groceries** offers one for a saved shopping
trip. **Settings → Fasting windows** stores one-time or repeating local-time intervals with an
IANA timezone and duration; upcoming intervals appear alongside the meal plan and can be
reviewed in Personal Planner as `fast` events. These links prefill the event editor with the
Nooch workspace and source revision. Opening a link does not create an event: the owner reviews
and saves it in Personal Planner, which then owns its time, updates, and cancellation. The
typed event contract and URL fields are documented in
[Personal Planner's Nutrition event contract](../../../personal-planner/docs/nutrition-event-contract.md).

### Weekly drafts and reminders

Enable **Weekly drafts** in Week and choose a weekday, local wall time, and IANA timezone.
The worker prepares seven days starting the day after the schedule runs. It catches up only
within the current local Monday–Sunday period and runs once in a repeated daylight-saving
hour. A skipped wall time runs on the first available worker tick after that time. Changing
the timezone uses the new local schedule while retaining the one-draft-per-period key. Nooch
allows three generation attempts for each period and schedule revision, with retries after
one and two minutes. The Week screen shows one dismissible badge and requires normal plan
review and revision checks to save a proposal. This installation path delivers reminders in Week.

### document-manager

Optional custody for attachment bytes and full media backups. Absent: local blob storage behind
the seam in [`../internal/SEAMS.md`](../internal/SEAMS.md).

### react-component-library

The UI builds on `@vrooli/react-component-library` primitives (the shell is `AppShell/2` today)
when they fit the Nooch design language. A missing reusable primitive is contributed through
the library's draft workflow (`react-component-library components draft-begin <asset>`), never
by editing a release directory; nutrition-specific components stay in this scenario. Gaps are
recorded in [`../reference/component-library-gaps.md`](../reference/component-library-gaps.md).

## Third-Party Services

No third-party service is required at any release. Entries are **interfaces, not promised
vendors**; an adapter is built only after its access, terms, coverage, and maintenance cost are
evaluated.

| Service | Status | Contract |
|---|---|---|
| USDA FoodData Central | optional (P1/R2) | Meals search and food review use a server-side key, selected record details, and immutable local catalog snapshots with source identity and mapped nutrients. |
| Price sources | optional (P2) | Structured observations with package, retailer, conditions, currency, date, source. Manual package prices always work. |
| Receipt / order sources | optional (P2) | Opt-in, source-specific scope; staged proposals deduplicated by source transaction identity plus normalized line; old receipts never imply current stock. |
| Recipe URLs | optional (P1) | User-initiated read through a bounded server adapter. A saved draft can preserve the URL during a fetch failure. |
| Named retailers | potential only | No checkout or ordering in any release. |

### Controlled URL And Attachment Ingestion

In **Meals → Import a recipe source**, enter a public HTTP or HTTPS link, review pasted
recipe notes, or attach UTF-8 text or Markdown up to 24 KB. URL reads use the standard
HTTP and HTTPS ports, a ten-second limit, four redirects, and a 512 KiB response limit.
Each connection dials a validated public IP address and retains the original hostname for
HTTP and TLS. Redirects receive the same validation. Requests carry no cookies, ambient
proxy configuration, or referrer. Web extraction reads a single structured Recipe card
or supported plain text. Save the link or paste the recipe when the site has neither.

PNG and JPEG files up to 2 MiB, 4,096 pixels on either side, and eight megapixels are
checked by MIME and decoded before sending the selected image to local Image Tools. Nooch
stages the recognized text for comparison with the photo. Nutrition and allergy evidence
require independent review. Nooch retains the image locally with the import and saves the
selected recipe details only after a separate confirmation. All imported text is rendered
as plain text and has no authority to trigger actions.

The Capture service keeps workspace-scoped import jobs and proposals in SQLite. Repeating
the same source returns its existing job. An attempt number prevents a repeated or stale
command from starting the next retry. Interrupted reads can retry, and cancellation prevents
a late response from restoring a dismissed proposal. Local Image Tools may finish an OCR job
after Nooch has canceled its wait. The latest import can reopen in the same browser after
reload. Failed imports leave manual entry and link-only saving available.

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | unreachable or ping error | `/health` unhealthy; UI load error, never a fake empty account. | health handler tests; boot E2E |
| Workspace owner identity | unauthenticated request | Current handlers use `LocalOwnerSubject`; requests can succeed without an authenticated principal. Cross-user isolation is not established by this local identity mapping. | workspace handler tests |
| image-tools / ai-gateway | unavailable, over budget, malformed or incompatible output, canceled after dispatch | No activation; reservation settled or held pending honestly; ordinary photo and minimal treatment remain; capability state shown. | adapter tests with recorded responses labelled simulated; AT-040–AT-043 with real configuration when available |
| personal-planner | timeout after remote commit, cross-date move, deletion, revoked access | Reconcile by stable key; review implications; unschedule only; reconnect state; untimed tasks keep working. | isolated calendar tests; configured-instance acceptance is recorded separately |
| notification-hub | unavailable or rejected | Draft or timer state still persists; no duplicate reminders; in-app alert remains. | faked notification seam |
| document-manager | unavailable | Named failure; local blob fallback. | faked attachment seam |
| USDA FoodData Central | HTTP, auth, timeout, ambiguous match | Report unavailable; queue for manual resolution; never assign a vaguely similar food. | recorded contract tests; manual fallback tests |
| Price / receipt source | unavailable or malformed | Missing price stays unpriced; duplicate receipts cannot double-apply. | cost and receipt dedup tests |
| Controlled URL fetch | blocked destination, oversize, failure | URL preserved; fetch status separate from draft save; manual entry offered. | SSRF and limit tests (AT-049) |

Integration tests against simulated adapters are labelled as such; AT-040–AT-043 and
AT-045–AT-046 are not reported passed from hardcoded provider responses (R27.4).

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — module boundaries and the local authentication profile
- [`DOMAINS.md`](DOMAINS.md) — which domain owns each adapter
- [`DATA.md`](DATA.md) — asset manifest, privacy, and export of media metadata
- [`FLOWS.md`](FLOWS.md) — generation job and calendar link state machines
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — adapter seams
- [`../internal/REDESIGN_PLAN.md`](../internal/REDESIGN_PLAN.md) — artwork production plan (§7)
- [`../internal/DECISIONS.md`](../internal/DECISIONS.md) — D-029 (artwork authorization), D-032 (authentication profile)
- [`../reference/product-specification.md`](../reference/product-specification.md) — R18, R19, R21.3, R24, R25.3, Appendix A §16
