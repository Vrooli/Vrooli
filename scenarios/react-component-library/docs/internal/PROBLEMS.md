# Problems — React Component Library

## 2026-12-08 — Workspace image rights were not portable

`workspace_assets` held image bytes and basic display metadata but no stable
content digest or per-material reuse-rights record. Cross-workspace composition
could therefore reference bytes without recording their source or whether they
could ship with a scenario. The workspace domain now records a SHA-256 digest,
an explicit rights status, source/license/attribution fields, allowed uses, and
optimistic, append-only rights revisions. Existing rows gain additive columns
with an `unspecified` rights status; their bytes remain intact and do not gain
shipping permission. API and domain tests cover rights validation, digest-bound
revision history, stale-update refusal, and additive upgrade preservation.

The workspace now has separate `export-bundle`, `verify-bundle` and
`import-bundle` commands for `rcl.workspace-package/v1`. Export binds the
source and portable workspace hashes, includes referenced content-addressed
image bytes and revisioned per-asset rights, and refuses materials without
`scenario_runtime` clearance or matching digests. Verification checks the
whole archive before an import performs writes. Import creates a fresh editable
workspace, remaps workspace and nested identities, restores image rights and
receiver URLs, and cleans up the workspace if a later step fails. Its package
schema and limits are documented in
[`workspace-package-v1.md`](../contracts/workspace-package-v1.md).

Import creates a new RCL workspace; it does not update scenario source, retain
durable source-to-receiver lineage, merge receiver-side edits, or prove a
second update. `workspaces export-seed` remains a separate curated-template
operation and continues to refuse sourced images because that seed file has no
media package contract. Whole-scenario delivery, scenario-side edits and a
safe second update remain open.

## 2026-11-22 — Eight-screen source continuation

The canonical source is
`~/.vrooli/research/topics/experience-engineering/operator-experiments/rcl-eight-screen-workspace-20261121/data/eight-screens-source/index.html`;
the supplied JPEG is retained beside it as `data/reference-HTuJxm6XoAEn9YS.jpeg`.
The served-browser journey now uses that moved bundle, and a corrected v41
comparison uses the actual eight v41 captures. A fresh uncached API suite and UI
coverage run pass; lint and TypeScript/catalog checks pass with five existing
published-catalog warnings. The imported-region mapper now preserves safe
inherited typography, color, and custom properties. Removing one unreferenced
region-node accessor brings UI function coverage to 85.05%, above its 85% floor.

The journey verified selected-region import, editing, RCL replacement, layer
reordering/reparenting, health rendering, and five destinations at 320/390 px.
Its `CaptureWorkspaceState` request returned HTTP 504 because BAS requires an
authenticated account. No admitted capture receipt or visual-drift history is
available from this run; local screenshots and descriptive pixel comparisons
are not substitutes. Seed version 42 now has a fresh local served contact
sheet, but it is not a BAS receipt or operator visual acceptance. The importer
split into facade, mapper, preview, and types modules passes its focused
92-test suite. The fresh full UI run passes 1,164 tests across 178 files and
meets coverage floors (91.82% statements, 85.02% branches, 85.17% functions).
It first exposed stale English/generated string catalogs; their owning
generators were run, after which full UI lint and type-check pass with five
existing published-catalog warnings. Two affected brief-flow test files now
use typed localized selectors and promise-returning mocks; their 63 focused
tests pass. The standard production build and supported restart succeeded. See
the journey report and v42 capture artifacts in the operator experiment, and
the latest entry in [PROGRESS.md](PROGRESS.md).

## 2026-11-22 — Current-source Test Genie receipt

`make check` admitted Test Genie run `20261122-124253-457fa6e9`. Its terminal
receipt is **FAIL**: 23 passed, six failed, one provider-unavailable, two not
evaluated, and one skipped across 33 phases. The uncached full API suite, UI
coverage, UI lint/type-check, and scenario lint completed independently. The
full receipt is available through `test-genie runs artifacts react-component-library 20261122-124253-457fa6e9`.

Current run findings include: performance score 0.61 against the 0.75 error
threshold; three `COMPANION_REIMPLEMENTED` unit errors from the known
signature-blind detector; 26 workflow cases requiring authenticated BAS;
experience-contract provider failure; a tidiness budget error; a missing Stripe
test receipt; Agent Manager provider unavailable; and component-tests not
evaluated after a 1,201-second timeout. Experience was also not evaluated without
an authenticated BAS capture. The docs phase passed, though it retains a large
advisory backlog. `SuggestAdoptions` complexity (29) was repaired after this
run by extracting cohesive helpers; focused adoptions Go tests and lint pass,
but the terminal Test Genie receipt predates that change and a fresh full run has
not been admitted.

The performance-health Connect endpoint currently skips with `no browser UI
surface`, and its CLI does not build because it references process-tree fields
missing from its audit proto. `make -C packages/proto verify-committed-gen`
passes, so the mismatch is in that neighboring scenario's source/contract, not
generated artifact drift. This leaves the low Lighthouse score without a fresh
owner-level audit breakdown. Stripe, BAS authentication, and the Agent Manager
provider are outside RCL's current authority.

## 2026-11-22 — Latest comprehensive and focused validation

Test Genie run `20261122-051646-93f4b19c` is terminal **FAIL** (24 passed,
seven failed, one provider-unavailable, one skipped). The failed phases are
experience, unit, workflow, experience-contract, tidiness, Stripe-test-outcomes,
and component-tests. Workflow errors require an authenticated BAS account;
experience-contract and Stripe outcomes remain service-owned; the component
test phase reports runner/configuration failures including an unset RCL UI base
URL and missing persisted test reports. The run predates the latest source
changes and is not a current-source readiness receipt.

Current Unit Health plan `uh-20261122-053100-ef794468c214304fecaef0dd17af4a2c`
reproduced three `COMPANION_REIMPLEMENTED` findings in review/sketch test
adapters and no `MISSING_INJECTABLE_SEAM` findings. The UI render-policy finding
reported by the older comprehensive run was fixed by using `renderWithProviders`
in `useInContextMeasurements.test.tsx`; rerunning Unit Health cleared that
finding. The three API companion findings remain tied to the signature-blind
detector issue `knw-1795321584018789519`.

The RCL component-test capture seam has two focused fixes with passing Go tests:
execution-time discovery retries the RCL UI URL when startup happens before the
UI is ready, and RCL now calls the BAS routes under `/api/v1`. Exact route
assertions cover the capture endpoint and artifact path. A Test Genie phase run
on the rebuilt RCL API (`20261122-062644-53c5a51a`, initially build
`sha256:a18279f82619963a1cff5497899f20ce2d833ecf311dae6fa648809ae2626b6c`, later
rebuilt as `sha256:b65650c804bfd63d75c827a7a0f9935fc2db08e45cb07cf94092d7691281b42a`) did
not return a component-test verdict: it reached `NOT_EVALUATED` after its
1,200-second timeout with only two observations and no findings payload. The
preceding run `20261122-061503-9cbb4bf8` did return 404s because RCL used the
root capture path; that source defect is corrected in the current build. Full
catalog capture remains unverified because the owning phase exceeds its current
timeout; focused Go coverage is current.

A targeted live component test for Button `2.2.14` produced report
`ctr_295c12808fed4a98_ad74667027088a3c1c82c189`: source and story-contract
checks passed, all three BAS review sheets passed, and ten individual story
results failed JSON decoding. The referenced frozen HTML shows BAS's phone
redactor replacing a high-precision numeric `performance.mountMs` value with an
unquoted `[REDACTED]` token. A separate one-story BAS capture of `primary`
(`37025db4-109a-466e-b662-dac1369adb11`) returned valid result JSON and a
console summary with zero errors, so the issue varies with timing data. This
dependency defect is filed as
`knw-1795330893801526706` (`bug-inbox/data-shape-mismatch/bas-redaction-corrupts-numeric-story-result-json`);
RCL does not weaken its result validation or hide the failure. The targeted
report confirms that the corrected `/api/v1` path is reachable, but component
test certification remains open until BAS preserves structured numeric result
data.

Focused current-source work also made two visible flows more truthful: Start
uses the unified SearchService page-type result for its Landing pages intent,
and legacy component-context bookmarks require explicit confirmation before a
browser-only draft is copied into a workspace. Start and component-context
tests pass (18/18), along with UI type-check, focused lint, and string registry
checks. The supported RCL lifecycle restart subsequently served the current UI
and API build (`sha256:b65650c804bfd63d75c827a7a0f9935fc2db08e45cb07cf94092d7691281b42a`);
no fresh screenshot or operator review of the corrected Start state has been
recorded yet.

## 2026-11-22 — Full validation continuation

The API and CLI unit-command failures reported by the prior full run are fixed:
API import tests now use local fixtures, and the committed CLI primitive
evidence was regenerated from the current manifest. The Ask answer now uses
human-readable prose and keeps stable IDs in citations; its 20-sample latency
gate passed at p95 5.15 s against 8 s. Compact native meters no longer count as
RCL asset adoption. Full Test Genie run `20261122-042810-9662df33` completed **FAIL** (24 passed,
four failed, two provider-unavailable, two skipped, one not evaluated). It was
admitted before the version-ledger rebuild and canvas changes and does not
certify them. Failure classes include unit test-architecture findings, 26
authenticated BAS workflow cases, an Experience Manager maturity-contract
response, and missing Stripe outcome receipts;
the run also skipped tidiness. Three `COMPANION_REIMPLEMENTED` unit findings
were independently traced to signature-blind detector matches: each adapter
embeds `databasetest.SliceRepo` and implements incompatible domain interface
signatures rather than reimplementing its store. Focused review/sketch tests
pass; the detector issue is recorded for unit-health as
`knw-1795321584018789519`. Current focused checks pass: API components and
search packages, 104 search/import/template UI tests, 10 App route tests, and
the experienceimport receipt tests. Served-browser evidence exposed a blank
Start search request that waited on semantic status and displayed a timeout.
The UI now suppresses this
request while idle; semantic readiness checks now have a 750 ms bound and a
30-second cache. After two failed attempts, lifecycle operation
`startop-ff1bee8e25cefe568f41cb5e664f07d8` succeeded with matching source and
served build identity. Direct API/UI health and Start-route requests return
HTTP 200; the API health phase took 55 seconds. The running source build includes the batched
`versionledger.Rebuild`, which propagates SQL failures. Supported restarts
`startop-da328dfb712ff9b9d4a3d098a7121da5` and
`startop-936b9cd5216507847f693b66cefc4b96` served matching build identity; API
health measured 22s and 18.6s, compared with 55s on the previous build. More
observations are needed before claiming startup reliability. The three
scenario-owned page sketches remain
unsafe to delete until native render parity and persisted conversion receipts
exist.
Since that run, the CLI evidence was regenerated and `GOWORK=off go test ./...`
passes; UI type-check and the focused workbench tests also pass. The current
source still needs a supported lifecycle rebuild/startup check and a new
comprehensive receipt after stabilization.

## 2026-11-22 — Continuation status

The earlier comprehensive Test Genie run, `20261122-013158-e43249f7`, completed
**FAIL** before the focused changes recorded here. Consolidated focused run
`20261122-022822-70e8452b` passes dependencies, docs, measures, programs,
security, and skill-set phases. The docs phase had `num[sot]:809` warnings and
`num[sot]:13` informational findings; this is not a clean-docs
claim. The usage skill is now declared and validated, and the public intent query
“find a reusable react component” returns it first. Fresh browser keyboard
validation reached `num[sot]:five` destinations and reordered a workspace layer; the
end-to-end journey remains partial because authenticated BAS capture returned
504. The running API reports `num[sot]:821` indexed documents and a READY semantic leg;
search, handler, and preview-seam focused Go tests pass. The program capture
fixture remains visible as a warning because its BAS execution needs an
authenticated account. The security exception matches only the empty specimen
line in the immutable PasswordInput version; all default Gitleaks rules remain
active. Fresh comprehensive `num[sot]:33`-phase run
`20261122-022858-49a45c8e` completed **FAIL**: unit had two API test command
errors plus three companion-helper shape findings; workflow had `num[sot]:26`
cases blocked by missing BAS authentication; experience-contract and
component-tests failed provider maturity-contract checks; tidiness and
Stripe-test-outcomes each had one error. Focused phase PASS results do not
override these full-run failures.

Remaining evidence and debt include native parity for scenario-owned
experience-page compositions, authenticated BAS capture and visual-drift
receipts, independent Ask answer-quality review and repeated latency
certification, a strict owner-attributed source-line ledger, program binding
findings, and the unmatched experience-contract/Stripe outcomes phases. The
Test Genie unit phase still reports three companion-helper shape matches in
tests; current Unit Health reports no injectable-seam findings, and the matching
test-type findings were filed for detector review. Keep the authenticated and
human-review requirements unmet until their evidence is available.

## 2026-11-21 — Workbench program: current gaps

The last terminal full Test Genie run is `20261121-132723-0599033c`: FAIL (17
passed, 14 failed, 1 skipped; experience was not evaluated). The full run
`20261121-180053-62173067` completed FAIL; its experience phase is L0→L1 because authenticated BAS capture is unavailable. The latest API profile is 75.0%
(28,569/38,092), meeting the 75% target. The self-hosting gate now measures
36/265 against its unchanged floor of 36 after six real component adoptions in
Activity and Capabilities. Fresh `go test ./...` passes in API and CLI, and
`make lint-go` passes after formatting and test-adapter cleanup. The full UI
suite passes at 163 files / 1,102 tests; `pnpm exec tsc --noEmit`, `pnpm lint`,
and `pnpm build` pass. The previous UI coverage run measured 91.51% statements,
85.03% branches, and 85.17% functions; current coverage awaits the new Test
Genie run. `make check` passed lint and UI type/catalog phases and started
Test Genie run `20261122-013158-e43249f7`; it was still in progress at
`preparing:provider_readiness` on the last status read. Storage
 validation now reports zero findings after rooted filesystem seams and RoutedDB routing for all previously reported SQL handles; isolation proof passes. The recovered source is
`~/design-studies/eight-screens/index.html`; its complete experiment copy is
`~/.vrooli/research/topics/experience-engineering/operator-experiments/rcl-eight-screen-workspace-20261121/data/eight-screens-source/index.html`.
The original `experience/design-studies/eight-screens/index.html` path is gone.
RCL is healthy on the current source build with matching source and served
identity; its database seed receipt is version 39. Two supported restarts serve
the `versionledger.Rebuild` batching change. The source tree is at version
39: it adds bottom clearance to Run-before after the v37 contact sheet showed
the Start CTA overlapping the bottom navigation. `workspaceSeeds.test.tsx`
renders the public TemplateRenderer and asserts at least 30px clearance beyond
the 58px nav. A local post-v39 contact sheet and descriptive comparison now exist in the
experience-engineering research experiment; operator visual acceptance and an
authenticated BAS capture/drift receipt remain open. The
Run-after v37 reference comparison is a CSS-injected preview. The
workbench's local tab strip now delegates to the published RCL Tabs asset, and
its duplicate tab implementation and selectors are removed. Six further real
RCL assets now serve Activity and Capabilities; self-hosting meets the reviewed
floor at 36/265. Full UI suite passes at 163 files / 1,102 tests after the
current changes; `pnpm build` passes,
and `make restart` reports healthy with the API `/health` and UI route responding.
The focused test now uses actual English labels because cimode translation keys
are longer than Tabs' declared 24-character label contract. The
Stats quality summary also now loads from the shared workbench stylesheet;
before this fix, its summary text and “Open quality” link ran together because
their only rules lived in the Design route's CSS. Desktop and phone Chromium
captures after the fix show the metric and link on separate lines. The
catalog generator also
found two missing hash entries for a new Tabs draft; the owning generator added
them, and `pnpm catalog:check` now passes. Two unit-health companion
findings were reproduced as false positives because the domain critique
repository has different method signatures from `databasetest.SliceRepo`; they
were reported as `knw-1795280428233283567`. A separate storage analyzer false
positive for the word “select” in an error string was reported as
`knw-1795280701582202396`. The scenario-qa heartbeat trigger could not run
because that team's heartbeats are globally paused by an operator hold. Current
direct validation shows:

- **Authenticated browser evidence is unavailable.** BAS capture and workflow
  execution both report that an authenticated account is required. UI-driven
  interaction and local Chromium screenshots remain useful evidence, but do not
  count as BAS capture or drift receipts.
- **Interrupted workspace capture attempts need same-token recovery.** A live
  database inspection found 30 attempts still marked `in_progress`, including
  requests whose browser call had already returned. The capture handler now
  looks up the active attempt server-side and resumes it with its stored BAS
  request token, even when a new tab sends a different session attempt ID. This
  avoids creating a competing BAS workflow and preserves the original attempt
  receipt identity. Existing records are preserved; the handler regression test
  covers loss of the client attempt key. The service has restarted healthy on
  this implementation, but an end-to-end BAS recovery remains unverified while
  BAS requires an authenticated account.
- **Asset adoption meets the reviewed floor; wider selected-core certification remains open.** The self-host gate sees 36/265 RCL assets against its unchanged floor of 36 after six real integrations into Activity and Capabilities. The eight imported design-study workspaces now include source-native Button nodes; Money-night measures 9.3% RCL share in its current editor view. That per-workspace ratio does not certify the full template collection or selected-core consumer requirements. API and UI coverage results remain historical until the current Test Genie run completes. Do not lower reviewed floors; add only semantically correct RCL usage and behavior coverage.
- **Storage validation is clean.** The latest `storage-manager validate scenario react-component-library --json` run passes with zero findings. The remaining filesystem writers were moved to rooted or atomic seams, including generator output, component source-root creation, and temporary report cleanup; all seven captured SQL handles were removed through request-aware RoutedDB ports or narrow SQL interfaces. Isolation proof passes. The API self-hosting floor and broader Test Genie failures remain separate from storage validation.
- **Ask answer quality still lacks independent review.** A repeated citation ID
  previously caused HTTP 503; the answer decoder now deduplicates redundant IDs
  in first-seen order while retaining strict rejection of unknown IDs and
  malformed citation fields. Two sequential post-fix live 20-query gates pass
  20/20 with unique citations resolving to supplied results, p95 2.88 s and
  2.34 s against the 8 s target. Current metrics are in
  `artifacts/ask-latency/2026-11-22-postfix-summary.md`. Broader repeated-run
  certification and an independently reviewed answer denominator remain open;
  do not weaken rights checks. Hybrid retrieval is a separate SLO.
- **Scenario-wide certification is unresolved.** The latest retained 33-phase
  run (`20261122-124253-457fa6e9`) completed **FAIL**: performance, unit,
  workflow, experience-contract, tidiness, and Stripe-test-outcomes failed;
  experience and component-tests were not evaluated, and agent-conformance was
  unavailable. Workflow/BAS requires authentication, the performance receipt
  has no owner breakdown, and provider-owned findings need their respective
  owners. This run predates later source edits and does not certify the current
  worktree; preserve those distinctions when reporting readiness.

The workspace is now the studio's authoring model: assets, AI assist, HTML
import, page/display/state editing, curated templates and forking all belong to
it. These are the gaps that remain; none is hidden behind a passing UI.

- **Legacy experience-page composition has no native parity yet.** Supported
  Switchboard dashboard and conversations pages can be explicitly adopted into
  Workspace with an immutable recovery receipt; the original source page stays
  intact. The converter verifies source bytes/revision, target aggregate/hash,
  binding, state adapter, and retained contract evidence before persistence.
  Agent-detail remains unsupported because its composition is a placeholder.
  Source obligations are now inventoried and retained as evidence in ordinary
  Workspace State data, but the importer does not execute them. Dashboard's
  CollectionPage template has five render ports, empty bindings, and no
  placements or explicit element-to-port mappings; the workspace renderer only
  exposes empty slots and cannot execute the catalog template shell. The
  conversations page also has interactive handlers, story fixtures, and
  placements without equivalent native action semantics. Import and
  PreviewService adapter tests prove recovery and request equivalence, not
  native rendering, accessibility, or behavior parity. Keep source pages until
  Workspace can render template exports/bindings/fixtures and explicitly map
  the required behavior, then compare rendered output before any source
  retirement.

- **Full interactive journey certification remains incomplete.** A real Chromium
  smoke now exercises Ctrl+K, G→Design, the five desktop destinations, phone
  navigation at 390 px, and import of the exact “money dark” article from the
  eight-screen HTML bundle after filtering 959 regions to one. These journeys
  had no browser errors or horizontal overflow. Unit coverage and responsive
  captures also exist. A live workspace smoke also created a temporary
  workspace, imported “money dark” from the source bundle (1 of 959 regions),
  added a phone display and second state, verified the persisted aggregate, and
  deleted the temporary workspace. It recorded no browser errors. Authenticated
  BAS state capture still needs an Agent
  Manager/browser grant; the available BAS step interface does not send keyboard
  input. The 320 px workspace inspector edit is now exercised in Chromium: the
  mobile Inspect action opens the text inspector, accepts a changed value,
  saves it, and stays within the viewport. This does not certify every phone
  workflow or virtual-keyboard case; the broader interactive journey remains open.
  During the follow-up, the Design index overflowed to 435 px at a 390 px
  viewport when it rendered all 16 curated phone previews. The preview wrapper
  now clips and scales the authored 390 px compositions; a served-source
  Chromium smoke confirms document width is 390 px with all 16 previews.
- **Eight-screen visual review remains open for interactive states and operator acceptance.**
  The source bundle and supplied screenshot are retained in the
  experience-engineering operator experiment under
  `~/.vrooli/research/topics/experience-engineering/operator-experiments/rcl-eight-screen-workspace-20261121/data/`.
  Seed version 43 updates Plant-day facts and thumbnails, Plant-night
  composition/selection, and Phrase-practice navigation as ordinary editable
  workspace data. Fresh local v43 captures cover all eight screens at 390×844;
  the paired comparison reports descriptive MAE values, not a parity verdict.
  The existing v41 contact sheet is local Playwright evidence. Its paired image
  is mislabeled: it uses normalized v28 captures, so its MAE figures are
  withdrawn as v41 evidence. No authenticated BAS receipt or operator visual
  acceptance is recorded. Source-baseline persistence and
  source-to-capture comparison now retain candidate/accepted status and
  immutable history; authenticated capture remains outstanding.
  Existing renderer/source tests prove specific structures and artwork, not
  pixel parity or design quality. Retain custom nodes where no published RCL
  component preserves both the source appearance and interaction semantics.
- **Ask answer quality and broader live latency certification remain open.** A separate 8,000 ms p95 target and 20-sample minimum are configured in `.vrooli/search.json`; `make ask-latency` measures end-to-end explicit-Ask requests and citation integrity. Hybrid retrieval is separate: the latest recorded 100-query gate passed 100/100 at p95 370.4 ms against its 1,500 ms target. Earlier Ask runs include timeouts and provider failures and remain incident history. A repeated citation ID caused a current HTTP 503; the RCL answer decoder now deduplicates repeated IDs in first-seen order while retaining strict rejection of unknown IDs and malformed/missing fields. Two sequential post-fix 20-query runs pass 20/20 with unique citations resolving to supplied results, p95 2.88 s and 2.34 s against the 8 s target. See `artifacts/ask-latency/2026-11-22-postfix-summary.md`. These samples resolve the immediate reliability regression but do not close broader repeated-run certification, cold-path analysis, or the independently reviewed answer-quality denominator. Prompt and index evidence distinguish source screen regions from workspace displays and document candidate replacement; focused contract tests cover both. The hybrid search SLO does not certify generated Ask responses.
- **The self-hosting gate remains below its floor; API coverage meets its floor.** The
  latest full UI coverage run passes the unchanged 85% floors at 91.51% statements,
  85.03% branches, and 85.17% functions. UI lint and type-check pass, with
  four existing catalog warnings. The production UI build passes with the
  existing oversized CodeEditor chunk warning. Full API coverage is 75.0%
  (28,569/38,092),
  meeting the 75% floor; focused version-ledger tests found and fixed a broken
  relative/absolute path comparison that prevented retired-materialization
  reclaim. The only API suite failure is
  `TestLiveSelfHostingDoesNotRegressBelowReviewedFloor`, at 30 consumed RCL
  assets out of the unchanged reviewed floor of 36 (265 assets implemented).
  Added behavioral coverage exercises theme route/error mappings, sketch
  verification, candidate/reference-asset routes, authored-quality gate
  validators, catalog checks/evidence capture, adoption Reapply/BatchApply,
  and locally owned calibration fixture materialization, candidate acceptance,
  story-argument drift, version-shape gate behavior, source-root resolution,
  stamp-report classification, screenshot-based visual-review evidence
  revalidation, component-manifest updates, and version-presence reconciliation.
  The committed 75% API floor is met.
  The last completed comprehensive Test Genie run, `20261121-132723-0599033c`,
  failed 14 phases, passed 17 and skipped 1; the newer run
  `20261121-180053-62173067` completed FAIL; its experience phase reached L0→L1 with `runtime_skipped_bas_unavailable`.
- **HTML import SVG paint references were dropped by contradictory sanitizer checks.**
  A CSS `url(#local-id)` was intended to survive for SVG paint and reference
  properties, but a preceding generic URL rejection removed it first. The
  sanitizer now allows only a single local fragment URL on `clip-path`, `mask`,
  `filter`, `fill`, or `stroke`; remote references and URLs on other properties
  remain rejected. All 67 HTML import tests pass after the fix.
- **Strict net-negative source-line gate remains open.** A fresh code-only
  inventory of `scenarios/react-component-library` and
  `packages/react-component-library` versus HEAD (excluding tests, docs,
  generated files, and build output) is **+8,054 lines**: 7,592 tracked additions,
  19,600 tracked deletions, and 20,062 lines in 126 untracked production-source
  files. This is a shared-worktree measurement, not attributable to the
  workbench task; the full feature worktree is not yet supported by an accepted
  owner-by-owner replacement and deletion ledger.
- **Proto-health cleanup — closed 2026-11-21.** The eight shared support
  messages were moved into the canonical shared domain; descriptor comparison
  confirmed all 26 moved messages retain field numbers, proto types, field
  names, and JSON names, and all 160 Connect procedure paths remain unchanged.
  `proto-health` reports zero findings, `buf lint` passes, and the breaking
  check reports zero wire/JSON breaks and zero unreconciled consumers. The
  independent `brand_get` REST payload declaration is included in generated
  endpoint inventory, and `make endpoints` passes. Committed proto generation
  verification also passes. Consumers importing the old message FQNs must
  regenerate against the canonical shared package.
- **Test-infra seams — closed 2026-11-20.** API startup/reindex and catalog
  warning paths now receive logger dependencies; BAS dispatch, observer, Brand
  and search code use injectable HTTP/logger seams. CLI time/environment access
  is behind `runtimeenv` and scenario-root lookup accepts an injected resolver.
  The `VisualDriftPanel` test now uses the canonical provider renderer, and the
  component-context bookmark bridge ignores stale lookup completions. Latest
  Unit Health plan-only run `uh-20261121-122253-f02585fbf5089ffc731c14d49da7faef`
  reports zero findings across API, CLI, and UI. The run caught a direct Testing
  Library render in a new `WorkspaceStudioPageContent` test, which now uses
  `renderWithProviders`. Uncached API tests still stop at the reviewed
  self-hosting floor; full UI lint, type-check, build, and coverage are recorded
  above. The non-hermetic fleet scan remains
  the explicit `make test-fleet-contract` integration check.
- **SketchService is retired.** Its 11 remaining RPCs moved to
  `WorkspaceAssistService` (four RPCs) and `WorkspaceCandidateService` (seven
  RPCs), with all command names and callers retained. `ComponentsService` has
  12 RPCs; its 10 authoring RPCs live in `ComponentAuthoringService`.
  The five scenario and discovery operations moved from `AdoptionsService`
  into `AdoptionIntakeService`, leaving 15 on AdoptionsService. All current
  RCL services are now within the 16-RPC limit; CatalogService is at the
  ceiling. See
  [the legacy-owner audit](WORKBENCH-LEGACY-OWNERS-AUDIT.md#sketch-wire-message-consumer-map-and-migration-boundary).
- **Actor identity is local.** Activity and dispositions record `local` unless a
  caller supplies an actor. Multi-user attribution remains out of scope until
  the platform identity seam is wired.

**Environment note.** The installed `golangci-lint` was rebuilt with Go 1.26 on
2026-11-20; `api` and `cli` both lint clean, so `make check` can run its Go gate.

**Closed in the 2026-11-20 migration pass.** Legacy design/template APIs,
repositories, browser shelf writes/fallbacks and SQLite source tables are retired.
Startup imports workspace data and binary assets transactionally, keeps receipts,
and drops source tables only after validation. Search semantic/Ask and
workspace-state capture are implemented; focused Go tests and the dedicated BAS
route check cover their failure and evidence boundaries. Capture rejects new
work on curated workspaces before dispatch, refuses to substitute a missing
pinned story, and verifies revision/state update counts before attaching the
receipt; tests cover these failure boundaries.

## 2026-11-18 — Workbench redesign discovery snapshot (historical)

These are the observations from the redesign discovery run, not the current
open-issue list. Fixes and remaining work were re-evaluated in the current
2026-11-20 entry at the top of this file; retain this section as provenance.

The D · Nocturne redesign preparation captured the served workbench and found these defects. They are recorded here because a redesign cannot fix a missing data contract by styling it. The 2026-11-18 implementation addressed the shell and page surface; the items marked **fixed** were repaired in source and need a served re-check.

- **Coverage unavailable — cause found and fixed in source.** The running API was stale relative to the gate registry, and then the corpus token census failed the whole report when any library component had `latest: ""`. `TokenCensus` now skips draft-only assets instead of crashing coverage; the asset's own draft checks still own its state. Regression test: `api/internal/gates/tokencensus_test.go`. Served re-check passed on 2026-11-19: `GetCoverage` returned 200 with 496 rows and 22 domains.
- **Version history empty.** Button 2.2.14's Versions tab showed the source/index check and cleanup panel, but no version history and no diff options. The new Asset data drawer reads `VersionsService.ListVersions`; a served check is still required.
- **Current-release test evidence missing.** Button 2.2.14's Tests tab said “No component test evidence yet.” The new drawer can run a focused component test and lists real reports; a fresh report is still required before the claim is earned.
- **Phone preview toolbar clipped.** At 390×844 the appearance and viewport controls collapsed into blank, overlapping boxes. The Nocturne phone composition is defined but not yet captured.
- **Pending previews.** TimeMention and RunLadder showed “Preview pending” on the home grid. The new Components gallery labels a failed capture as “Preview pending” rather than hiding it.
- **Usage-contract type map stale.** `pnpm usage-contracts:types` failed with “usage-contract type map is stale; run …”. Regenerated; the build gate passes.
- **CLI identity preflight blocked capture.** `react-component-library page inspect` and `components` commands failed with `identity_refresh_unavailable`, then “Vrooli policy denied”. The API itself was healthy; the capture used direct HTTP and headless Chromium instead.
- **Main actions unexplained.** The dialog presented Extract into library, Adopt into scenarios and Create component as three text links without descriptions. Replaced by the `/new` route with three explained, working flows.
- **Seven peer asset tabs.** Preview, Overview, Files, Versions, Experience, Tests and Relationships had equal tab weight, competing with the preview. Replaced by Fixtures/In context plus the Asset data drawer.

Evidence: the captured current-state showcase and screenshots are in `~/.vrooli/research/topics/experience-engineering/operator-experiments/rcl-workbench-redesign-20261118/data/current/`. The target page map and data-contract dependencies are in [WORKBENCH-REDESIGN.md](../concepts/WORKBENCH-REDESIGN.md#data-and-contracts).

## 2026-11-19 — Workbench implementation snapshot (historical)

This list predates workspace migration, state capture, and the current
five-destination shell. Use the current 2026-11-20 entry above for live gaps.

The D · Nocturne workbench is implemented in source, but these capabilities are deliberately not claimed yet:

- **In-context move/resize.** The component is placed in the template's declared slot; freeform move/resize inside the page is not implemented. The studio edits the composition instead.
- **Collaborators and comments.** The studio shows a local, single-user draft. Multi-user presence and comment threads are not implemented.
- **Findings disposition — fixed 2026-11-19.** Review reads server-owned findings and writes durable dispositions and owner assignments; the browser reconstruction is gone.
- **Durable activity — fixed 2026-11-19.** Activity is an append-only event log with actor, action, subject and before/after snapshots; workspace mutations write to it.
- **Phone certification — captured 2026-11-20.** Start, Library, Design, Review, Stats and the workspace studio have 1440, 390 and 320 captures; the five destinations have no horizontal overflow at 320 in Chromium; reduced-motion reports no animated element over 50 ms and forced-colors renders legibly. A full keyboard journey sweep is still owed.
- **Token leak proof.** Nocturne is scoped to `.wb-root`, but the collision/leak check that fails if a published component imports the scoped file does not exist yet.
- **Legacy page deletion.** The old page components are no longer routed but remain in source. They need focused replacement tests before deletion.

## 2026-11-14 — Overlapping package builds delete each other's compiler inputs (FIXED in source)

A non-strict `--runtime` build (reached through `vrooli package refresh`) ended
`degraded` with `TS2559` on the frozen release `StyleSheet/versions/1.0.1`
(`globalThis` has no `process`), while a strict build run minutes earlier passed.
The release was never at fault. `tooling/build.mjs` wrote its generated
`tsconfig` and the `declare var process` environment declaration to fixed names
in the package root (`.build-tsconfig.json`, `.build-environment.d.ts`), and
every build deleted them when it finished or aborted. Two overlapping builds (a
scenario start's `build --runtime --scenario`, a refresh, an agent's build)
therefore removed each other's inputs while `tsc` was about to read them; only
StyleSheet 1.0.1 reads `process` through `globalThis`, which is why only it
failed. The non-strict path then kept the previous verified artifact, so
nothing was replaced and the failure looked like a toolchain problem.

Fixed in `tooling/build.mjs`: the generated config and declaration now live in
a per-build scratch directory inside the build's own `.rcl-candidate-<uuid>`
directory (removed before publication, so the artifact never contains them), and
`typeRoots` is set explicitly. Draft type-checks already used a temporary
directory. `tooling/build-concurrency.test.mjs` freezes one build at its
compiler through a gated `tsc`, runs a second build to completion and cleanup,
then releases the first, in a throwaway package root with the real build
scripts and the real StyleSheet asset. It fails on the old code
(`TS5058: The specified path does not exist: .build-tsconfig.json`) and passes
now. The artifact store already serialised publish, select and materialize with
a lock; its timeout error now names the holder pid and whether it is still
running (`ArtifactStore` `lockTimeoutMs` option, tested). Strict build after the
fix: artifact **f2f7bb1b55fc76c704494c4c9a206eb6b28745a41dea56705be01f3459ea4354**.

Known, unrelated tooling-test failures at this point: `sync-exports` expects the
retired export `./Button/2.2.4`, and `dom-bindings` needs the repository root as
its working directory.

## 2026-10-15–16 — Overlay canvas selectors amplify Web Console work (W3)

Web Console's 574-message real-session audit traced excessive style work to
root descendant canvas queries. Narrow portal queries preserved colors but did
not reproduce the isolated removal experiment's speedup. The final repair uses
LayerManager's existing sheet/drawer stack to publish `data-rcl-overlay-canvas`
on transitions, with no second tracker or DOM observer. Nested menus retain an
underlying sheet's canvas; the last sheet/drawer closing clears the flag.

Governed releases: **LayerManager 2.0.2**, **BottomSheet 1.3.5**,
**FullPageDrawer 1.4.5**, **ResponsiveDialog 1.3.5**. Five focused lifecycle and
actual-portal behavior tests pass; strict package/declaration build verified
artifact **b900bb8d8bb4cc0a123e494a0b82e95a5686278f51eb5ceb8f533024963ad19b**.
Web Console adopted through Scenario Dependency Analyzer. Actual mobile search
and account panels, html and body match **rgb(23,32,51)**. Its final combined
journeys show mobile long tasks **1,186 → 581 / 612ms** and desktop MessagesPane
average commits **3.1 → 2.4ms**. These are combined consumer changes, not an
isolated attribution to this shared patch. Native iOS qualification and full
story certification are not claimed. Detailed evidence and retained cold-load
gate failure: `scenarios/web-console/docs/perf/2026-10-15-long-session-performance.md`.

## 2026-10-15 — Keyboard contraction of both viewports (scoped W3)

Web Console's keyboard-spacing follow-up reproduced a detector gap: editable
touch input followed by a same-width contraction from 793px to 500px in both
layout and visual viewports left `keyboardVisible=false` and safe-bottom
padding active. The regression fails against 1.1.1. Published
**useViewportEnvironment 1.1.2** through draft/content-set ownership, using a
width-qualified layout baseline and the existing focus, scale, size, and
settling gates. Width changes reset the baseline; desktop hardware focus and
unfocused layout contraction remain keyboard-negative. No release was edited.

Focused viewport cohort: **20 PASS**. Strict package/declaration build PASS;
Web Console adoption and live keyboard open/dismissal browser proof PASS.
Story **ctr_4a0ba55b2ead3e46 FAIL** retains inherited boundary-story readiness
and review-sheet capture failures; default behavior and its browser evidence,
source, closure, and contract stages pass. No full story qualification is
claimed. Detailed consumer evidence and remaining native-device confirmation:
`scenarios/web-console/docs/internal/PROBLEMS.md`, keyboard/launch entry.

Dated observations and design decisions below are historical evidence, not current readiness claims. Unchecked recommendations are **design intent**. See the [behavior claim register](TESTING.md#behavior-claim-register).

Persistent register of known issues, tech debt, and deferred work
specific to **this** scenario. Future agents read this file to avoid
re-discovering the same constraint.

This file ships empty in newly generated scenarios. Append entries as
they appear.

## What belongs here

- **Known bugs** that are real but not yet worth fixing
- **Tech debt** — workarounds that need a real fix later
- **Deferred work** — features descoped from a phase, with the reason
- **Architecture drift** — code/docs/tests that no longer line up with
  the intended capability map or boundary model
- **Constraints discovered the hard way** that aren't visible from
  the code (e.g., "this resource needs warm-up before the first call;
  see commit X")

## What does NOT belong here

- **Generic template issues** — those go in
  [`../guides/troubleshooting.md`](../guides/troubleshooting.md)
- **Open feature requests** — track those in PRD operational targets
- **Code comments** — if the constraint is local to one file, a
  comment there is more discoverable
- **Test failures** — fix them, don't document them

## Work ladder — RCL Prompt Manager UX campaign (2026-09-16)

### Guided workspace navigation replay — 2026-09-16

- Rung: W3, scoped implementation and behavior-evidence repair under the existing
  executable page-design target.
- Evidence: persisted BAS replay found that Review and Adoption anchors resolved
  against the app root and that Adoption preceded Review in DOM order. The repair
  uses scenario/page route-preserving hashes, a real Review target wrapper, and the
  intended Brief → Compose → Review → Adopt order.
- Validation: DesignPage tests 22/22; TypeScript clean; managed RCL build/start
  healthy; BAS workflow `d93816dd-75ec-443a-846a-e4ad91bc386c@4` completed
  execution `efaf11f8-618b-487a-950b-d825c752935c` with all nine steps passing.
- Limitation: this proves seeded navigation and capture only. Full authoring,
  render, critique, import/adoption mutation, state breadth, and full-corpus
  experience acceptance remain open.
- Measured: 2026-09-16.

### Durable preview artifacts for seeded candidate corpus — 2026-09-16

- Rung: W3, scoped implementation/evidence repair under the existing catalog and
  preview targets.
- Evidence: the seeded replay initially exposed missing preview responses for
  `CollectionPage` 1.7.1 and `CopyIconButton` 1.0.1. The existing capture tool
  generated story-backed `preview.png` artifacts; the valid manifest shape was
  restored after confirming `CollectionPage` is inferred from its authored root.
- Validation: managed restart re-indexed `CollectionPage` as
  `react-component-library:CollectionPage` with `catalogId=templates.collection-page`;
  both exact preview URLs returned HTTP 200; unrelated startup warnings remain for
  `AmbientDisplayShell` and `CycleController` historical versions.
- Limitation: this repairs preview evidence for the two observed assets, not the
  broader 553-finding experience corpus or full campaign acceptance.
- Measured: 2026-09-16.

- Rung: W3, scoped implementation repair under the existing executable page-design
  target.
- Evidence: live captures showed the design route reading as a long technical
  document, with preview configuration visible before a composed candidate and
  mobile containment still unproven. The campaign ledger keeps the product UX
  requirement unverified.
- Target: `.vrooli/plan-artifacts/efforts/rcl-prompt-manager-ux-design-campaign/review/critique-07.md`.
- Validation: the managed RCL runtime is healthy in degraded mode; the full lint
  gate remains red on broader repository policy violations. A configured candidate
  now auto-renders and the workspace has mobile content clearance, but valid seeded
  candidate recapture is still required.
- Measured: 2026-09-16.

## Entry template

Use this shape so entries are scannable. Append newest at the bottom.

```markdown
### YYYY-MM-DD — short title

**Symptom:** What goes wrong, observable from outside the system.

**Root cause:** What actually causes it (or "unknown" if not yet diagnosed).

**Workaround:** What to do today to keep moving.

**Real fix:** What needs to happen for this entry to be deleted.

**Owner:** Who should drive the fix (or "unassigned").

**Refs:** Code paths, related issues, prior commits.
```

## Entries
### 2026-05-12 — iframe-bridge child wiring deferred (resolved for inspection)

**Symptom:** The live-preview iframe announced first paint via a hand-rolled `postMessage({ type: "preview-ready" })` instead of going through `@vrooli/iframe-bridge/child`.

**Root cause:** Slice 3 (req PR-001/002/003) scope-cut: getting real React execution inside the iframe was the gate, and bundling the bridge child into the per-component esbuild call adds a second resolver setup that wasn't needed for first-paint. Deferring to req-06 lets the bridge work land alongside the inspector UI that consumes it.

**Workaround:** No current user workaround is required. The harness now owns a narrow, data-only inspection wire contract alongside first-paint messages.

**Real fix:** Inspection is implemented, but adopting the full generic bridge remains optional future consolidation work rather than a blocker for the preview workspace.

**Owner:** unassigned (only if full bridge consolidation is later prioritized).

**Refs:** `docs/RESEARCH.md` (Preview harness bundling — Resolved contracts), `api/handlers/preview/static.go`, `requirements/06-element-selection-via-iframe-bridge/`.

### 2026-07-15 — setup JSON has no preview runtime model

**Symptom:** Indexed examples carry optional `setup`, which can look executable
in the component editor even though the harness never evaluates it.

**Root cause:** The examples-as-data index contract was deliberately broader
than the first preview renderer's data-only resolver.

**Workaround:** Use `props` and the documented `$` vocabulary for renderable
examples. Try props is intentionally limited to a shallow JSON-object override.

**Real fix:** Specify a safe, testable setup lifecycle and failure model in a
separately scoped requirement before adding any execution semantics.

**Owner:** unassigned.

**Refs:** `docs/concepts/DATA.md#preview-session-boundary`,
`docs/concepts/FLOWS.md#preview-workspace-experiment`,
`requirements/17-examples-as-data/module.json`.

### 2026-12-08 — Section authoring still enters through generic component creation

Current-state source check: [CreatePage.tsx](../../ui/src/workbench/pages/CreatePage.tsx)
labels the route “Create a component”; [CreateWorkflowLayout.tsx](../../ui/src/workbench/pages/CreateWorkflowLayout.tsx)
offers only Create, Extract, and Adopt; and [CreateComponentForm.tsx](../../ui/src/workbench/pages/CreateComponentForm.tsx)
asks for identifiers and metadata before opening the generated source draft.
A separate reusable-section concept is recorded in
[WORKBENCH-MATURATION.md#reusable-section-authoring-concept--pending-review](../concepts/WORKBENCH-MATURATION.md#reusable-section-authoring-concept--pending-review)
and sketched in [section-authoring.html](../mockups/section-authoring.html).
It proposes preserving the existing versioned React component lifecycle while
making section intent, page context, phone composition, contract, checks, and
publishing explicit. This is a source/model finding, not served usability or
visual evidence. The concept and exact mockup need the operator’s two review
checkpoints before implementation.
## UX Issues — 2026-12-08 authoring research

The source-based authoring review is recorded in the Experience Engineering run
[`RCL-AUTHORING-EXPERIENCE-FINDINGS-20261208.md`](</home/matthalloran8/.vrooli/research/topics/experience-engineering/runs/rcl-first-experiment-20261207/RCL-AUTHORING-EXPERIENCE-FINDINGS-20261208.md>).
It read current source and existing design material; it did not run a user study,
served capture, or visual comparison.

- **Entry choice is underspecified.** Start and Design expose search, blank
  workspace, brief/template, captured source, existing work, and library assets.
  New currently offers Create, Extract, and Adopt, while section authoring is a
  separate pending concept. New authors may not know whether they are creating a
  component, reusable section, full page, or source import. Keep these intents
  distinct while retaining the current component storage and release lifecycle.
- **Variant terms cross object boundaries.** Component version/story/props and
  workspace/page/display/state describe different objects. Test whether an author
  can locate and edit a phone validation state and accurately identify what will
  be published, exported, or captured.
- **Import and checker evidence need explanation at the point of action.** Source
  distinguishes captured pixels, read-only HTML, mapped editable layers, and a
  region patch; the checker distinguishes measured from unmeasured work. Verify
  that authors can explain fidelity, rights, remaining checks, and second-update
  behavior without treating a clean subset as an all-clear result.
- **Phone composition is implemented in source but not independently observed.**
  The Studio turns side panels into sheets and keeps the canvas primary, but
  visual hierarchy, keyboard-open behavior, touch reach, recovery, and time on
  task remain unknown until an authorized served route is available.
- **Loading/error and collaboration behavior remain research questions.** The
  source supports state identity, save/conflict status, and review disposition,
  but no fresh study established async-state comprehension, reconnect recovery,
  or same-property conflict resolution.

The existing Maturation and section-authoring mockups now have an explicit shared
content/action model, distinct desktop and phone compositions, and a first task
script in [`WORKBENCH-MATURATION.md`](../concepts/WORKBENCH-MATURATION.md#authoring-content-and-action-model).
The section composition still requires the two human review checkpoints before
implementation. No product behavior or craft result is claimed from this source
research; see the EX15 readiness audit for capture and route limits.

## Architecture Drift

Use this section for deferred findings from `architecture-lenses`.
Do not create a standalone architecture-audit report unless the work is
a migration handoff with a planned retirement path back into
`ARCHITECTURE.md`, `SEAMS.md`, or this file.

| Area | Drift | Maturity Impact | Real Fix |
|---|---|---|---|
| _None yet._ |  |  |  |

## Cross-references

- [`PROGRESS.md`](PROGRESS.md) — lifecycle log (forward-looking)
- [`SEAMS.md`](SEAMS.md) — boundary registry (load-bearing for tests)
- [`TESTING.md`](TESTING.md) — test patterns
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — generic-template issues

## Work ladder

### 2026-10-28 — Draft overlay story accessibility tree

- Rung: W3, scoped story-fixture composition under the existing overlay contract.
- Evidence: report `ctr_b53cd975e900d894_42d12562bcde0b34992ed8ec` had passing visible-content assertions, but loading/error AX snapshots contained only three generic nodes. Its retained DOM showed the dialog and status/alert descendants under `#root[inert][aria-hidden=true]`. The fixture rendered overlay content under the application root instead of LayerManager's portal container. RCL draft `useOverlaySurface@1.4.9-draft.1` now portals the fixture to `#rcl-layer-root`; role-based dialog/status/alert story assertions pass. Follow-up report `ctr_215c52866574fd46_42d12562bcde0b34992ed8ec` captures the dialog plus status (loading) and alert (error) in the browser accessibility tree; all four stories and the review sheet pass.
- Limit: This is a synthetic draft story and browser AX evidence. The released 1.4.8 asset remains latest; consumer adoption and actual screen-reader announcement remain unverified.
- Measured: 2026-10-28.

- Rung: W1 — obligations registry (regression since the 2026-09-04 record below)
- Evidence: `business-health validate scenario react-component-library` reports FAILED with 40 `business_status_unearned` errors ("declared complete but no requirements-sync snapshot exists to earn it"). The snapshot path `scenarios/react-component-library/coverage/requirements-sync/latest.json` does not exist, and **0 of 127 scenarios** in the repo have ever produced one. The check is `scenarios/business-health/api/internal/checks/evidence.go:89`, fed by `internal/matrix/matrix.go` (modified 2026-09-02 20:56); the installed `business-health` binary was rebuilt 2026-09-04 18:27, i.e. after the prior W3 record was measured on 2026-09-04 — which is why that record shows W1 passing. The check fires only on `complete`: react-component-library declares 76 complete (40 flagged), web-console 8 complete (8 flagged), while command-center, prompt-manager and business-health flag 0.
- Blocker: Awaiting an operator decision. The gate's own remedy is "revert the status to what evidence supports, then earn the change through a comprehensive suite run" — either downgrade the 40 statuses or produce the snapshot via a comprehensive `vrooli scenario test react-component-library` run. Gesture defect repair (W3) is held behind this rung.
- Measured: 2026-09-05


- Rung: W3 / R0 — executable page design implementation
- Evidence: W0 now maps the approved plan outcome to `OT-P0-009`; `business-health validate scenario react-component-library` and `vrooli scenario requirements validate react-component-library` both pass after linking `requirements/24-executable-page-design/module.json`. Baseline run `20260904-033512-fa448bde` is terminal `FAIL`, and EPD-001 through EPD-004 honestly remain `not_implemented`, so implementation is the highest broken layer.
- Blocker: None. Implement the page sketch, reconciliation, search, brief, and workbench behavior, then replace manual validation placeholders with passing test references.
- Measured: 2026-09-04

- Rung: W3 / R3 (design-token vocabulary, kit compatibility, and Settings layout contract)
- Evidence: W0/W1 remain clean (`business-health validate scenario react-component-library` and `vrooli scenario requirements validate react-component-library` both pass). The live catalog now exposes calibrated blocking `fallback-parity`, `kit-compatibility`, and `affinity-compatible` gates; those gates plus `token-vocabulary` and `token-ramp-complete` report zero findings while each planted fixture is detected. The current census covers 162 components and 159 external references with zero undefined properties or affinity overclaims. Banner 1.0.12 passed focused preflight/component validation and removed the last active fallback mismatch. Browser Automation Studio executions `7b4a624d-3227-4178-9138-dcbbd9cec23d` and `445ae14d-530c-41f0-bb75-8aba52fb0379` exercised the real web-console Settings modal at 390px and 924px: narrow controls align to the trailing edge, the narrow group border is 0px, the wide border is 1px, and measured rows remain at least 48px tall.
- Blocker: None for this plan's intent. The broad scenario baseline retains unrelated historical release-provenance/index findings and other inherited suite failures; the plan-owned deterministic gates, component contract, generator check, and real consumer layout evidence are green.
- Measured: 2026-08-29.

- Rung: W3 / R0 (overlay keyboard coordinate-system regression)
- Evidence: `useOverlaySurface` placed visual-viewport variables on the panel while `data-avoid-keyboard` rules read them from the presentation root. The root therefore used fallback geometry while the child panel independently adopted the reduced visible height, producing a severe apparent shrink. Release 1.3.11 exposes root viewport props; the updated presentations use the visual viewport rectangle once and size panels against that root.
- Blocker: Manual confirmation on the operator's mobile keyboard remains pending; broad automated suites were intentionally not run for this iteration.
- Measured: 2026-08-29.

- Rung: W3 / R0 (nested overlay layer-order regression)
- Evidence: `useOverlaySurface` registered the current `close` callback as a layer-effect dependency. An inline controlled callback changed that identity when a parent drawer rendered to mount a child, so the lower parent was removed and pushed above the child. The child's swipe followed the pointer, then failed its top-layer commit check and reset. Release 1.3.10 keeps registration stable and forwards dismissal through a current-callback ref; Web Console rebuilt and reported healthy with the upgraded presentation releases.
- Blocker: Manual confirmation of the original two-drawer swipe sequence remains with the operator; broad automated suites were intentionally not run for this iteration.
- Measured: 2026-08-29.

2026-10-28 verification follow-up: added a synthetic nested-parent/child swipe control to `library/tests/overlay-gesture-lifecycle.test.tsx`. The short 25px drag leaves both layers open; the 130px commit closes the child and leaves the parent open despite inline controlled callbacks. Focused library-mode Vitest passes 9/9 (2.02s). A live Web Console attempt was not accepted as manual confirmation: the initially observed archive count was transient, and a settled read showed 20 archived sessions. No archive names or messages were retained; the isolated browser profile was removed. Physical/live nested-drawer confirmation remains pending.

- Rung: W3 / R0 (overlay contract and styling portability execution)
- Evidence: W0 remains aligned with goals `design-language-foundation` and `react-component-library-adoption-integrity`; `business-health validate scenario react-component-library` and `vrooli scenario requirements validate react-component-library` both pass. Baseline run `20260827-043742-0085352a` is terminal and records the pre-existing red implementation baseline that this plan must compare against while it builds the missing portability and overlay behavior.
- Blocker: None. The work is implementation and hardening at W3; inherited suite failures remain baseline evidence rather than permission to weaken the plan's acceptance bar.
- Measured: 2026-08-27.

- Rung: W3 (2026-08-27 cold version tier implementation)
- Evidence: The ledger now separates `materialized` and `evicted` presence, restores evicted files through a hash-verified atomic materializer, preserves evicted rows across reindex, sees evicted source imports, exposes reconcile/materialize/archive/doctor surfaces, and wires adoption lifecycle hooks. Focused Go tests, CLI tests, UI type-check, focused UI tests, package build, and `sync-exports:check` pass. Browser Automation Studio captured the corrected desktop shell at `/tmp/rcl-ui-20260827-fixed-shell-2/64d0272a-dcfe-4196-85e6-c9e845fc3d8d/screenshots/step-01-40a5b0aa-7c09-4b97-928d-a5d500d6b2fc.png` after a real grid-placement defect was fixed at the consumer boundary.
- Blocker: The live corpus still contains pre-existing released source/ledger hash mismatches and 15 authored version paths absent from the ledger, so full-corpus eviction and the strict no-overlay package census remain withheld. The scenario baseline also remains red on inherited phases; the adoptions staleness test reports its existing reviewed-divergence allowlist entries.
- Measured: 2026-08-27.

- Rung: W3 (2026-08-27 closing validation)
- Evidence: Comprehensive run `20260827-040235-59ec7d4a` passed portability, structure, component-tests, agent-conformance, and templates. The focused contracts rerun `20260827-041517-9b9e92a2` removed the archive `--out` binding error; live doctor and package export synchronization remain clean. The corrected Browser Automation Studio capture proves the workbench shell is no longer collapsed into the right-hand column.
- Blocker: The comprehensive run remains red on inherited contracts/storage/workflow/experience/security/unit findings; CLI still has the pre-existing duplicate `CatalogService.RunGate` binding. Plan validation cannot read its producer baseline (`baseline not found`). The post-suite live snapshot reports 205 evicted and 411 materialized versions because suite setup restored three versions; this is not a ledger-loss event.
- Measured: 2026-08-27.

- Rung: W3 (scenario suite remains baseline-red while the v4 plan surfaces are green)
- Evidence: W0 comparison passes for the named design-language-foundation and react-component-library-adoption-integrity goals; business-health and requirements validation both pass. The governed run `20260825-030615-63ca5e63` passes 22/24 phases, including `ui-health` and `component-tests`, while `workflow` retains expected-element failures and `experience` retains capture/binding failures.
- Blocker: No plan-specific implementation blocker identified; the remaining failures are inherited scenario-suite findings and must remain separated from the plan’s baseline-regression criterion.
- Measured: 2026-08-25.

- Rung: W3 (2026-08-26 control-contract plan remains full-suite red)
- Evidence: The fresh governed run `20260826-230145-8bb9c3e4` passed the target `component-tests` phase and the plan-specific gates/focused checks, but finished `FAIL` at 17/24 phases. Comparison against anchor `20260826-221616-8c7fb975` reports one regression in `performance`: `PERF_BUILD_FAILED` from the repository control-plane build. The new experience floors produced no `floor-content-not-clipped` or `floor-control-geometry` failures; unrelated existing tap-target, contract, and corpus findings remain.
- Blocker: Full plan closure still requires a clean/no-new-failure scenario comparison. The recorded performance regression is outside the plan’s scenario boundary and is caused by unrelated dirty control-plane work; web-console comparison `20260826-224928-742f3803` has zero regressions but remains suite-failed on pre-existing phases.
- Measured: 2026-08-26.

- Rung: W3 (2026-08-26 final control-contract re-measure)
- Evidence: The repaired control-plane build now passes (`go build ./cmd/vrooli` and affected package tests). Fresh governed RCL run `20260826-233228-c88bf50c` finished 18/24 phases passed; comparison against `20260826-221616-8c7fb975` is `preexisting` with no regression, while `performance` and `component-tests` pass. Web-console run `20260826-224928-742f3803` likewise has no regressions against its anchor. Current-version facades point to `ControlBase/1.1.0` and `VoiceInputButton/4.3.0`; focused geometry/voice checks pass 9/9 and UI catalog type-check passes.
- Blocker: None within the plan boundary. The six RCL terminal failures and nine web-console terminal failures remain pre-existing suite debt; residual catalog findings remain named by their owning gates.
- Measured: 2026-08-26.

- Rung: W3 (exploratory feature hardening — Button 2.2.0 and Preview-grid slices)
- Evidence: On 2026-08-18 Button 2.2.0 was released and indexed with a governed `Icon` path, retained custom-icon compatibility, and corrected decorative-icon semantics. Its first live preview exposed the API stamp scanner treating `forwardRef<HTMLButtonElement, ButtonProps>` as JSX and injecting attributes into the type arguments. A shared `forwardRef` regression fixture passes in both the Go preview transformer and the Vite transformer. The current preview surface is the deterministic story sheet; the focused story-selection and `tsc --noEmit` checks pass.
- Follow-up evidence: On 2026-08-19 `EmptyState@1.3.0` was published through the focused authoring flow. Its panel now composes `Card@1.1.0`, its primary action composes `Button@2.2.0`, and the story no longer supplies a raw button fixture. The component-scoped source/dependency/story/preview check passed and the live harness returned HTTP 200. A publish-cleanup defect found during this slice was fixed and covered by a focused test; superseded draft directories are removed only after the replacement release indexes successfully.
- Follow-up evidence: On 2026-08-19 `EmptyState@1.6.0` completed the same rapid loop with `Heading@1.0.0` and `Text@1.0.0` replacing hand-authored title/description typography. Raw HTML is now limited to structural wrappers and the style tag; the standard action path remains a library `Button`, while the custom `action` slot is retained for compatibility. A stale draft-content cache let an earlier preflight miss a bad primitive import path; re-indexing before the next check exposed it. The final release also uses its canonical story path, passed the source/dependency/story/preview check, and returned live preview HTTP 200; the superseded 1.4.0 and 1.5.0 releases are deprecated rather than mutated.
- Follow-up evidence: On 2026-08-19 `EmptyState@1.7.0` removed the local stylesheet and made the intended rhythm explicit through nested primitives: outer `Stack gap="lg"` separates icon, copy, and actions; inner `Stack gap="3xs"` keeps the heading and description as one copy group. `Container` owns the readable measure, `Stack` owns alignment and responsive inset, `ButtonGroup` owns action spacing/collapse, and `Text`/`Heading` own margin normalization. `Stack@1.2.0`, `Inline@1.1.0`, `Container@1.1.0`, `Text@1.1.0`, `Heading@1.1.0`, and `ButtonGroup@1.1.0` were released to supply the missing composition contracts. All seven focused component checks passed and the live EmptyState preview returned HTTP 200; full suites and visual baselines were intentionally not rerun.
- Follow-up evidence: On 2026-08-19 a focused preview screenshot exposed `EmptyState@1.7.0` overflowing its card at the preview width: `Stack` applied `inline-size: 100%` and responsive padding without `box-sizing: border-box`, so the padding was added outside the measured width. `Stack@1.2.1` now includes border-box sizing and a zero inline minimum; `ButtonGroup@1.1.1` adds the same containment guarantees for responsive action children; `EmptyState@1.7.1` pins both fixes. The focused source/dependency/story/preview checks passed, the live preview returned HTTP 200, and a targeted story-sheet screenshot confirmed the action remains inside the tile while copy wraps within its measure. Full suites and baselines remain intentionally out of scope.
- Follow-up evidence: On 2026-08-19 `EmptyState@1.7.2` added declarative `layout`/`noOverflow` expectations to all three stories, reusing the existing preview/headless assertion path rather than creating a parallel visual-test system. The focused component check now re-indexes the selected manifest before resolving source and dependencies, preventing stale catalog rows from hiding draft edits; a service regression test proves a newly added missing library dependency fails the focused check. Draft and released EmptyState checks passed, all three rendered story assertions passed, the exact draft directory was removed after publish, and the live harness returned HTTP 200. Full suites and baselines remain intentionally out of scope.
- Follow-up evidence: On 2026-08-19 the same release loop exposed a version-copy defect: `experience-contract.json` was preserved byte-for-byte, leaving `EmptyState@1.7.2` pointing at the prior version's story. The source store now rewrites version-local `storyRef` paths whenever it copies an experience contract; a service regression test covers both draft and release copies. `EmptyState@1.7.3` was published with a self-referential story path, passed focused source/dependency/story/preview and all three rendered story assertions, removed its draft directory, and returned live preview HTTP 200. Full suites and baselines remain intentionally out of scope.
- Follow-up evidence: On 2026-08-19 `Avatar@1.1.0` fixed shape leakage in image/initials fallbacks, made loading fixtures deterministic without a 404, normalized group children and bounded `maxVisible`, and rebuilt its showcase with `Card`, `Stack`, `Heading`, and `Text`. The focused source/dependency/story/preview check and all four rendered story assertions passed; the group layout contract passed while intentional presence-badge protrusion was left outside no-overflow assertions. The release removed its draft directory and returned live preview HTTP 200. Full suites and baselines remain intentionally out of scope.
- Follow-up evidence: On 2026-08-19 the Avatar named-identity screenshot exposed the remaining placeholder seam: the generic `ProgressiveImage` text placeholder wrapped inside the small avatar before the image settled. `Avatar@1.1.1` now supplies a shape-preserving shimmer whenever callers omit `placeholder`; its focused check and all four rendered story assertions passed, the draft was removed after publish, and the live harness returned HTTP 200. Full suites and baselines remain intentionally out of scope.
- Follow-up evidence: On 2026-08-19 `Avatar@1.1.2` completed the cleanup by reusing `ProgressiveImage`'s existing shimmer and `frameStyle` contracts. Avatar no longer duplicates loading animation CSS or requires a story-specific loading marker; only identity, presence, group, and compact-frame integration rules remain local. The focused source/dependency/story/preview check and all four rendered story assertions passed, the draft was removed after publish, and the live harness returned HTTP 200. Full suites and baselines remain intentionally out of scope.
- Constraint: Keep this as a narrow learning slice. Do not infer full-catalog quality or adoption integrity from these results; case order is intentionally session-local, and the full scenario suite and visual baselines were not rerun during rapid iteration.
- Follow-up evidence: On 2026-08-24 the catalog evidence endpoint was changed from a synthetic visual pass to the BAS-backed component runner. Full-catalog capture initially exceeded the synchronous client deadline after producing a partial manifest; bounded `limit`/`offset` requests, durable manifest continuation, and CLI batch orchestration now keep each request within the lifecycle boundary. A broad run advanced through offset 416 with 479 story rows and no failed rows before being deliberately stopped in accordance with the plan's System Monitor priority. The remaining corpus is resumable and is not evidence of full-catalog visual completion.
- Follow-up evidence: On 2026-08-24 the same BAS path captured selected Card, DataTable, Dialog, Tabs, List, Text, Chart, Icon, and Button versions with passed individual and review-sheet rows. The generic sheet route was inspected at desktop and mobile widths. Button's mobile long-label specimen initially exposed horizontal overflow; the constrained specimen and shared Pressable ellipsis now produce root `scrollWidth == clientWidth` with the full accessible label preserved.
- Measured: 2026-08-19.

- Rung: W0
- Evidence: Goal `react-component-library-adoption-integrity` requires “derive styling contracts from version source,” “block unsafe apply/reapply/reconverge,” and “support atomic batch and lifecycle operations”; the PRD's P0 targets cover indexing/style-affinity projections (`OT-P0-001`), adoption drift status (`OT-P0-006`), and CLI parity (`OT-P0-007`), but no P0 operational target names those three required capabilities. The goal therefore directs capabilities that the contract leaves below P0 or unnamed.
- Blocker: None operational; the contract mismatch must be repaired through `prd-authoring` before lower-rung validation is authoritative.
- Measured: 2026-08-28.

- Rung: W0 — pass
- Evidence: After contract repair, `OT-P0-001` names source-derived styling contracts, `OT-P0-006` names unsafe apply/reapply/reconverge refusal with explicit validated override, `OT-P0-007` names atomic batch and lifecycle operations, and `OT-P0-008` names token-complete templates/adopters. These P0 targets cover the capabilities named by `react-component-library-adoption-integrity`; the reconciled `design-language-foundation` goal's separate generation-gate and design-kit targets are not assigned to this scenario.
- Blocker: None.
- Measured: 2026-08-28.

- Rung: W3 / R0
- Evidence: W0, `business-health validate scenario react-component-library`, and `vrooli scenario requirements validate react-component-library` pass. The server-owned W3 run `20260828-011725-65a34ee0` finished 18/24 phases passed, 5 failed, 1 skipped. Current failures are storage (`STORAGE_PATH_UNCOVERED`, `STORAGE_BUDGET_BELOW_OBSERVED`), workflow (routed isolation unavailable plus an invalid `executionMode: "read_only"` BAS fixture), experience (587 errors including unresolved specimens and historical contract-shape errors), security (`gosec.G702` at `cli/domains/coverage/census.go:380`), and unit (validation RPC deadline exceeded). Plan-specific component-tests, package, API, CLI, and structural checks remain green.
- Blocker: None operational; repair the actionable implementation-layer findings and retain environmental/provider findings as measured evidence.
- Measured: 2026-08-28.

- Rung: W3 / R0 — latest re-measurement
- Evidence: W0, `business-health validate`, and `vrooli scenario requirements validate` remain passing. Comprehensive run `20260828-021659-16f76687` finished 18/24 phases passed, 5 failed, 1 skipped; independent owned component-tests run `20260828-022849-781f0349` passed 1/1. The remaining comprehensive findings include adjacent template-manager dependency setup, provider/unit evidence, historical experience/security/branding debt, and a current `Banner@1.0.11` catalog typecheck failure. Plan-specific package build, API/CLI suites, cache/BAS/AST/self-hosting/artifact checks remain green.
- Blocker: None operational; the plan DOD suite-green and strict historical byte-equivalence rows remain unproven and are recorded in the plan ledger.
- Measured: 2026-08-28.

- Rung: W3 / R0 — library unit-suite re-measurement
- Evidence: `pnpm --dir scenarios/react-component-library/ui run test:library` completed in 238 seconds with 1,076 passing and 143 failing tests across 3 files. A focused Banner story-contract run reproduces the historical-version `banner.icon` crash independently; the broader failures also include LayerManager portal/render errors, Text 1.1.0 restyle/ref failures, and catalog stamp/expectation mismatches. Package-owned typecheck, catalog lint, and the independent component-contract suite remain green.
- Blocker: None operational; the failures are released component/story-contract debt outside this setup-only plan's explicit scope and are retained as evidence rather than repaired by changing released component behavior.
- Measured: 2026-08-28.

- Rung: W3 / R0 — generic story-contract harness correction
- Evidence: The runner's raw-component coverage mount now runs only when a composed story supplies direct arguments; composed stories with empty args use their declared specimen as the valid construction path. The focused Banner contract suite passes 12/12 after this correction. A bounded corpus run then reaches 22 passing stories before exposing AppNavigation Mobile's component/story mismatch (`display: none` labels versus a visible-text expectation).
- Blocker: None operational; the remaining AppNavigation contract is component behavior debt and remains outside this setup-only plan.
- Measured: 2026-08-28.

- Rung: W3 / R0 — generic catalog conformance and workflow seam cleanup
- Evidence: Catalog conformance now type-checks and lints discovered current/draft sources directly, with no disposable-source allowlist, component-name branch, version-specific rewrite, or fixed component injection. The UI production build and `catalog:check` pass; catalog lint retains 13 existing warnings and no errors. The observer preview case now navigates directly to its preview route without a mutating click, and workflow static validation no longer reports `observer_content_unsafe`. Stale experience references were reconciled to materialized story IDs, with a local cross-reference check reporting zero invalid state examples.
- Outstanding: The full scenario run remains in progress or may expose additional inherited experience-contract debt; the current plan validation must use its terminal result rather than infer from this focused evidence.
- Measured: 2026-08-28.

- Rung: W3 / R0 — gate-loop declaration execution re-measurement
- Evidence: The scoped runner registry, declaration resolver, per-asset rule-set digest, generated determinism block, canonical asset-kind migration, protobuf provenance fields, and scoped gate CLI path compile and pass focused tests. The server-owned run `20260829-150711-c0e6c86f` finished 20/27 phases passed, 6 failed, 1 skipped. Remaining failures include inherited performance/unit/component-test baseline debt and an empty `react-component-library:Input@1.2.0` file mirror that prevents UI export materialization.
- Outstanding: Full suite health and the remaining historical selector/provenance corpus findings are retained as validation evidence; they are not repaired by weakening this gate-loop refactor.
- Measured: 2026-08-29.

- Rung: W3 / R0 — version-model and preview closure re-measurement
- Evidence: Preview resolution now carries the story-selected version into bundle assembly, resolves major selectors to the newest compatible release, publishes a mobile viewport contract, and the targeted preview tests pass. Workflow run `20260831-131617-f4b8e470` passed. Legacy unprotected experience contracts were collapsed to canonical references or removed when orphaned; the live corpus has one experience authority and zero vacuous-allowlist entries. Governed presence reconciliation completed without errors after the changed retired mirrors were explicitly reconciled.
- Outstanding: The current corpus snapshot reports 61 evicted versions without file mirrors and two mutated release-hash entries belonging to the pre-existing staged `VoiceInputButton@4.3.4` work; these prevent claiming I2/I11 until the owning release state is reconciled. Experience run `20260831-133255-ecdb5972` was still server-owned at measurement time, so its terminal result remains required.
- Measured: 2026-08-31.

- Rung: W3 / R0 — production lint triage
- Evidence: Removed redundant literal-union constituents from the hand-written UI API types and corrected an unnecessary optional clipboard chain. The three affected production files now lint cleanly without changing runtime behavior.
- Outstanding: Scenario-wide lint still has 198 production copy-registry findings plus test-query and catalog-key debt; these remain broad pre-existing UI hygiene work rather than version-model or retention failures.
- Measured: 2026-08-31.

- Rung: W3 / R0 — translation registry cleanup
- Evidence: Removed only entries proven orphaned by `strings/no-unused-keys` (including stale metadata-shaped top-level entries), regenerated `strings.generated.ts`, and restored the single real `components.versionLabel` callsite revealed by the catalog type-check. The generated registry now has zero orphan diagnostics; `catalog:check` and the UI build exit 0.
- Outstanding: Full UI lint still reports 328 copy-stability findings plus unrelated design/test hygiene rules. The safety rule remains enabled; no lint category was disabled.
- Measured: 2026-08-31.

- Rung: W3 / R0 — export manifest regression guard
- Evidence: Added a generic package test that checks every advertised `package.json` subpath has a corresponding built declaration. The sync-export suite is 6/6, and the authored-source projection remains at 244 assets / 280 versioned exports / zero broken imports.
- Outstanding: The DOD audit remains open only for the previously recorded broad validation and baseline-producer divergences; package build exclusions are now derived from manifest eviction metadata rather than component names.
- Measured: 2026-08-31.

- Rung: W3 / R0 — authored export projection and consumer reachability closure
- Evidence: Package export generation no longer projects cold ledger history into the published manifest. It now shares the authored source root with the package compiler, eliminating 767 advertised-but-unbuilt export warnings. The live export check reports 244 assets, 280 versioned exports, and zero broken imports; catalog conformance exits zero with only the existing 14 non-blocking lint warnings. Four template consumers were migrated from the retired `Button/1` major to `Button/2`. Package build, boundary/sync-export tests, catalog check, UI build, and `git-control-tower`, `offer-desk`, and `web-console` builds all pass. Matrix diff reports zero changed cells with a failed verdict.
- Outstanding: Scenario-wide lint/check and the comprehensive server-owned Test Genie run remain red on inherited findings. This export correction does not claim those unrelated gates.
- Measured: 2026-08-31.

- Rung: W3 / R0 — comprehensive final validation re-measurement
- Evidence: Server-owned run `20260831-141046-f498387d` reached terminal `FAIL` after 1390.6 seconds, with 234 errors and 1,729 warnings. Plan-specific catalog type-check, build, targeted API/CLI tests, cold-source recovery, doctor, and release-ledger audit pass; `catalog:check` passes after reconciling the staged VoiceInputButton authored bytes and durable mirror.
- Outstanding: inherited experience, security, unit, performance, and broad UI-quality findings remain. The fresh corpus report has I5=313 versus 290 and I6=18% versus 15%; these are reachable-corpus/fixture debt, not unreadable mirrors. The plan is not complete.
- Measured: 2026-08-31.

- Rung: W3 / R0 — retention floor and provenance re-measurement
- Evidence: `make restart` is healthy; catalog type-check, focused components/preview/gates/version-ledger Go suites, and CLI component tests pass. Governed materialization restored Icon, StatusBadge, and Tabs from exact cold archives; `versions doctor --json` is empty. Explicit governed retirement reclaimed five legacy directories and four further safe candidates. Fresh corpus report is I2=0, I13=0, and I20=1.
- Outstanding: corpus size is 313 directories against I5 target 290, superseded compiled-source share is 18% against I6 target 15%, and I11 remains two mutated staged `VoiceInputButton@4.3.4` release-hash entries. `catalog:check`/`exports:check` therefore still reject the current staged release as ledger-stale. The broad experience run retains inherited failures. The refused `ClassMerge@1.0.1` retirement is still referenced and was correctly preserved.
- Measured: 2026-08-31.

- Rung: W3 / R0 — final retention/provenance re-measurement
- Evidence: Governed cleanup reduced the retained candidate set to 278 rows: 244 latest releases, 33 source-referenced releases, and one already-retired row; no safe candidates remain. `versions doctor --json` is `{}`. The durable corpus report now records I5=290, I6=12%, I10=0, I11=0, I13=0, and I20=1. Package build, export sync, boundary tests (6/6), sync-export tests (5/5), focused API/CLI suites, experience-manager spec tests, catalog check, and all three consumer builds (`git-control-tower`, `offer-desk`, `web-console`) pass. The offer-desk failure was traced to stale lifecycle-provisioned package output and cleared by `make setup`.
- Outstanding: The server-owned comprehensive run `20260831-141046-f498387d` remains terminal FAIL with inherited experience, security, unit, performance, and broad UI-quality findings; scenario `make lint`/`make check` therefore remain non-green outside the focused plan gates. The catalog check has no errors but retains 14 lint warnings. No further retention is safe without changing declared latest/source dependencies.
- Measured: 2026-08-31.

- Rung: W3 / R0 — matrix and authoritative-command audit
- Evidence: `make ledger-audit`, `make matrix-diff`, and the scenario UI production build exit zero. The matrix diff confirms the repaired attribution invariant remains intact: no changed cell is a zero-finding `fail`; previous corpus-wide mirror/runner failures are now represented as passing or attributable/unmeasured results. The diff also identifies one current `navigation.tabs` documentation finding for exported `TabsDensity` and `TabsVariant`; it is retained as a release/documentation issue because the source is an immutable released version. Readiness remains `NOT_READY` with 2,381 omitted triage rows and inherited catalog evidence debt.
- Outstanding: D7, D38, and D39 are not complete: scenario-wide lint/check and the comprehensive Test Genie run remain red, and the matrix baseline is not behaviorally clean until the Tabs documentation delta and inherited findings are resolved or explicitly accepted by the owning workflow. Plan-specific retention, provenance, export, catalog, and consumer-stability evidence remains green.
- Measured: 2026-08-31.

- Rung: W3 / R0 — Tabs documentation regression closure
- Evidence: Opened and published `Tabs@1.2.3` through the governed draft path with documentation-only changes for `TabsDensity` and `TabsVariant`, updated the single canonical experience story reference, and retired `Tabs@1.2.2` using the exact cleanup hash. Package build, boundary/export tests, catalog check, matrix diff, and all three post-publish consumer setup/build proofs pass. The durable corpus remains I5=290 and I6=12%; `versions doctor` remains empty.
- Outstanding: D7 and D38 remain open for inherited scenario-wide lint/check and comprehensive Test Genie failures. D39's plan-owned Tabs documentation delta is resolved; the current matrix also surfaces an independent `controls.slider` documentation finding plus attribution/corpus baseline changes and inherited findings.
- Measured: 2026-08-31.

- Rung: W3 / R0 — Slider documentation regression closure
- Evidence: Opened and published `Slider@1.1.2` through the governed patch path, adding TSDoc for the public value-display type and props interface without editing `Slider@1.1.1`. Retired the predecessor with the exact cleanup hash. The immutable component test for `react-component-library:Slider@1.1.2` passed all closure, source, contract, declared-behavior, and experience-evidence stages; package build, export/boundary tests, catalog check, and the key corpus invariants pass.
- Outstanding: D7 and D38 remain open for inherited scenario-wide lint/check and comprehensive Test Genie failures. Slider's documentation finding is resolved; current matrix output shows documentation `pass` for `controls.slider`.
- Measured: 2026-08-31.

- Rung: W3 / R0 — one-asset verdict and final validation re-measurement
- Evidence: W0 goal search returns the archived `react-component-library-adoption-integrity` and `design-language-foundation` goals; the current PRD targets remain compatible with the scenario work. Targeted catalog, preview, component-test, graph-reconciliation, and CLI package tests pass. `asset check controls.button --version 2.2.6 --json` returns `PUBLISHABLE`; three cached runs complete in approximately 0.22 seconds, and fresh Button rerun `ctr_11089f797b910cba` passes.
- Blocker: The full server-owned run `20260903-014026-7e1c5531` finished 15/28 phases passed, 12 failed, 1 skipped. BAS was subsequently restored and the Button component rerun passed; the remaining API-suite failure is historical fallback-parity drift in immutable released sources. A re-anchored GCT baseline is ready, but the validation producer still reports `UNKNOWN` because its required `~/.vrooli/test-runs/react-component-library` workspace is not readable. The final machinery ceilings and fresh-agent proof remain open.
- Measured: 2026-09-03.

- Rung: W3 / R0 — semantic revision stability and test reuse
- Evidence: Catalog rebuilds previously changed only `dependencies.json.resolvedAt` yet invalidated folded revisions and forced a browser rerun. Revision hashing now canonicalizes that bookkeeping field while retaining lock dependency choices; the Button `2.2.6` check returns `PUBLISHABLE`, zero findings, and `tests ... reused=true` in 0.25 s. The API now honors `--run-tests`: a missing report without the flag returns `STALE_TESTS`, while the flag permits execution.
- Outstanding: Full scenario/UI validation, corpus ceilings, and fresh-agent proof remain open as recorded above.
- Measured: 2026-09-03.

- Rung: W3 / R0 — preview preference and focused UI recheck
- Evidence: A missing/empty persisted preview-kit preference now resolves to `vrooli-default`; the focused `ComponentEditor` suite passes 29/29 and the diagnostics contract again reports the canonical kit. The adoption dialog’s prior overwrite/override rapid-typing failures were fixed by wiring the released Dialog’s initial focus to the component-id input; the focused dialog suite now passes 5/5 sequentially.
- Outstanding: The comprehensive UI suites and server-owned scenario run remain red on the previously recorded broad findings. This focused correction does not claim plan completion.
- Measured: 2026-09-03.

- Rung: W3 / R0 — published fallback-parity repair and comprehensive re-measurement
- Evidence: Governed patch releases were published for `AsyncBoundary`, `BottomSheet`, `ErrorState`, `FormWizard`, `FreshnessArc`, `FullPageDrawer`, `PasswordInput`, `ProvenanceInk`, `RadioGroup`, `ResponsiveDialog`, `RollingNumber`, and `SampleSeries`; superseded exported versions were marked deprecated and catalog build regenerated 254 projections / 310 versioned exports with 0 broken imports. Full API and CLI Go suites pass, and the fallback-parity gate reports 467 inspected files with zero findings.
- Outstanding: The server-owned run `20260903-025030-d84f53c5` is terminal FAIL (14 passed, 13 failed, 1 skipped) with inherited UI, dependency, docs, unit, storage, workflow, business, experience, tidiness, security, measures, and component-test findings. UI suites remain red (general: 25 failures / 499 passes; library: 49 failures / 1,058 passes). Corpus targets and fresh-agent proof remain open.
- Measured: 2026-09-03.

## 2026-09-07 — Shared selector consolidation

W3 implementation review under the existing selector contract; no W0–W2 maturity promotion is claimed. UI manifest loading moved to api-core/uimanifest. Adoption uses the shared selector registry, preserves actual DOM IDs, supports versioned selectors.json and common default testId props, and rejects missing runtime dependencies or unsupported composition. Focused adoption tests and API compilation pass. Unit run 20260907-213023-23e603c2 remains FAIL for catalog/provenance, missing BaseStyles test input, other CLI/UI failures and an API timeout; published component releases were not edited. Shared evidence and limitations: `packages/ui-selectors/README.md`.

### 2026-09-07 — Tabs stylesheet collision and draft blocker repaired (W3)

**Evidence:** The stylesheet codemod rewrote two distinct injection keys in each
of Tabs 1.2.2, 1.2.3 and 1.3.0 to one owner/version key. StyleSheet retained only
baseStyles. The same uncommitted edits violated the recorded release hashes and
blocked `components draft-begin Tabs`.

**Recovery:** All current Tabs files were copied to
`~/.vrooli/data/react-component-library/recovery/tabs-stylesheet-rzzjesj6`.
The three displaced source inodes and a SHA-256 receipt remain there. HEAD bytes
were independently verified against existing attestations before restoring those
three sources. No hashes were changed to bless drift, and no Git history/index
mutation was performed. The governed draft command then succeeded.

**Upstream fix:** Published Tabs 1.3.1 with one combined base/component sheet.
Codemod writes are restricted to active drafts and multi-injection sources are
refused for manual review. The stylesheet gate now recognizes draft semver keys.
Git Control Tower's governed dependency refresh selects 1.3.1; its CSS bridge was
removed. Compact styling is unchanged in intent.

**Validation:** Draft browser reports ctr_5d9eec12a7e24711 and
ctr_825bfa8de35ed556 passed. The upstream stylesheet/keyboard unit regression and
codemod preservation regression passed. Go stylesheet gate regressions passed
with an isolated cache after the shared Go cache lost an entry during compilation.
Test Genie structure run 20260907-233631-a4765521 passed. Isolated browser capture
aeecc4c3-f17c-4aeb-90b6-2d78542db791 verified published-package compact sizing,
padding and selection without consumer CSS. No whole-library certification claim.

**Additional environment repair:** During consumer dependency refresh, generated
Git Control Tower protobuf types contained a minimal test-shaped API despite the
full authored schema remaining intact. Regenerated the scoped bindings and
refreshed proto-types through SDA; prior installed bytes are retained under
`recovery/gct-installed-proto-before-fk7i1f9s`. Unknown overwrite trigger reported
as knw-1788824292169563287. TypeScript and the consumer compact-tabs regression
pass after repair.

**Final release validation:** Published Tabs 1.3.1 browser report ctr_10c39c2fb68f7a06 returned passed. Final 19 recovery/history UI tests, the compact-tab regression, and whole-app TypeScript passed after dependency repair. No live GCT restart was performed.

## Work ladder — shared consumer styling investigation (2026-09-07)

- Rung: W3, scoped diagnosis requested by the user; no W0–W2 assessment or production repair.
- Expected: Published controls retain variant, size and shape styling in Tailwind consumers, while explicit consumer classes can override defaults. Tabs mounts its navigation stylesheet.
- Prior evidence: This document's 2026-09-07 Tabs stylesheet collision repair identified the owner/version-key codemod collapsing two sheets. Current installed consumer bytes show that recurrence still deployed in web-console and plan-manager.
- Hypotheses: (1) missing tokens or Tailwind extraction: inspect mounted sheets and resolved tokens; (2) cascade regression: disable host CSS and experimentally change selector precedence; (3) stylesheet-key collision/stale installed package: compare actual consumer distributions with current source. AppShell-specific effects are tested by reproducing without AppShell.
- Confirmed cause 1: ControlBase 1.1.3 moved variant/size/shape defaults from 1.1.2 inline styles into zero-specificity `:where(...)` rules. Tailwind 3's unlayered button reset overrides background, color and padding. BaseStyles' `[data-rcl-control]` reset independently overrides recipe border color, radius and typography. StyleSheet prepends sheets, but moving sheets alone cannot fix a specificity loss. Resolved primary token is present and the control sheet is mounted; this is not missing CSS generation for these rules.
- Browser evidence: An isolated Chromium harness bundles web-console's actual installed Button/2, Tabs/1 and BaseStyles/1 with its compiled stylesheet and design tokens, without AppShell. Primary Button starts transparent with 0px padding and 6px corners. Disabling host CSS restores blue background and 16px horizontal padding, but leaves the wrong 6px pill radius. Raising control recipes to one attribute of specificity and lowering the foundation reset to zero, while keeping library sheets before host CSS, produces cyan background, 16px horizontal padding, 9999px corners and 14px text. Explicit consumer classes still produce red background, 32px horizontal padding and square corners. These are temporary browser experiments, not shipped fixes.
- Confirmed cause 2: Installed web-console and plan-manager Tabs/1 resolves to 1.3.0 with two calls using the same owner/version key. The browser logs a collision; the sole Tabs-keyed sheet is baseStyles (16,785 bytes), with no Tabs component rules. Tabs 1.3.1 combines the sheets and is installed in git-control-tower and react-component-library UI. All four inspected consumers resolve ControlBase/1 to 1.1.3.
- Attribution limit: The concrete code delta and installed-byte failure are established. Concurrent uncommitted work and catalog retirement prevent reliable attribution to a particular agent or commit. AppShell is unnecessary to reproduce these failures; this does not certify every AppShell surface.
- Recommended bounded repair: Publish governed ControlBase and BaseStyles drafts that establish reset < component default < consumer override precedence. Use one attribute outside `:where` for recipes and a lower-priority foundation reset, or equivalent explicit library-layer ordering. Keep consumer class overrides verified. Roll out Tabs 1.3.1 and the new control releases through governed dependency refresh and consumer rebuilds; a browser refresh alone cannot replace bundled stale packages.
- Alternative: Define an explicit fleet cascade-layer contract spanning host reset, library reset, library components and host utilities. This offers stronger ordering but requires coordinated consumer/template migration; wrapping only library CSS in a layer leaves unlayered Tailwind reset above it. Temporary containment can restore prior inline recipes through a governed release, at the cost of class override flexibility. Per-app patches and disabling Tailwind reset do not repair the library contract.
- Prevention: Add browser consumer-contract regressions using shipped packages, Tailwind preflight, BaseStyles, both foundation/component mount orders, primary/secondary/ghost and size/shape defaults, explicit class overrides, and Tabs stylesheet/selection assertions. Existing catalog-only or source-presence checks do not establish consumer cascade behavior.
- Evidence artifacts: `/tmp/wc-shared-style-investigation.cjs`, `.html`, `.dom`, and `.results.json`. No application/library source was changed by this investigation. No scenario certification run was needed for this diagnostic-only work.

## 2026-09-08 — Shared consumer styling repair (W3)

- Published governed patch releases: `ControlBase@1.1.5` gives component recipes one host-attribute of specificity and uses an explicit versioned stylesheet identity; `BaseStyles@1.2.5` keeps its control reset at zero specificity. `Tabs@1.3.1` removes the duplicate stylesheet owner/version collision.
- Refreshed the local-file dependency through Scenario Dependency Analyzer for `web-console`, `plan-manager`, `react-component-library`, and `git-control-tower`. Export resolution now selects ControlBase 1.1.5, BaseStyles 1.2.5, and Tabs 1.3.1 in all four consumers. AppShell source inspection confirms its explicit versioned stylesheet identity; web-console does not import it and plan-manager uses its local shell, so AppShell was not the cause.
- Added a focused ControlBase cascade regression covering foundation reset precedence and consumer override compatibility. The focused RCL geometry suite passes 8/8; the web-console renderer/markdown suites pass 48/48. All four consumer UI production builds pass. The isolated Chromium harness confirms library defaults, host-reset interaction, Tabs mounting, and consumer overrides after the refresh.
- Governed component tests pass for BaseStyles 1.2.5 (`ctr_3d82d78252267969`), Tabs 1.3.1 (`ctr_401ac675ba6f95ec`), and ControlBase 1.1.5 (`ctr_4d14439a4ea8ee34`).
- Outstanding validation is inherited suite health: Test Genie unit runs for RCL (`20260908-040907-45b7a589`) and web-console (`20260908-041111-163e72aa`) remain failed on existing Go/type-check/coverage and policy findings before this styling contract is exercised. Existing package boundary/consumer hook failures are also unrelated to the repaired cascade. No whole-scenario certification claim is made.

## 2026-09-08 — Observable library closure and remaining limits

Closed with focused and live evidence in the make-the-library-observable plan:

- Captured DOM now preserves bounded data attributes; ui-health no longer silently captures `/` for an unresolved surface.
- `page inspect` returns a screenshot, bounded DOM and consumer-resolved library source together; unstamped nodes remain unattributed.
- Shared UI/library token conflicts and the phantom hand-authored generator banner are removed. The token drift/collision check and generated header are authoritative.
- Selector bindings resolve through supported literal prop forwarding. Proven custom source has its own verdict, required regions default correctly, and zero proven source coverage cannot pass.
- The workbench has one asset tree, semantic catalog tabs, readable labels, actionable Coverage failure/retry and compact Design links ranked by declared pages. All declared URL patterns have executable page stories; the native page-subject runs pass.

Enforcing checks are linked in [TESTING.md](TESTING.md#behavior-claim-register). Before/after captures, command outputs and exact subject run identities are retained under `<runtime-home>/plan-artifacts/react-component-library-make-the-library-observable/`.

Remaining: a cold live Coverage report exceeded the bounded request, so the page truthfully shows Retry coverage; fixture-driven healthy rendering passes. Existing CollectionKeyboard/CollectionList test indexing errors prevent a clean whole-UI typecheck. The broader experience-owner validation still has historical contract/specimen findings, and Go-generated preview harness source is outside the TSX binding resolver. Capture bounds and current-major resolution are explicit limits, not full-page or historical-build certification. Source binding coverage alone does not establish visual quality; the successor design plan must re-anchor its baseline.

## 2026-09-16 — Experience-contract drift found during UX campaign continuation

Fresh `experience-manager spec validate react-component-library` evidence found
stale story refs after governed releases, retired `custom` claim types, missing
component state examples, and broader historical capture/binding/floor debt. The
campaign repaired the exact affected version refs and added the `brief-to-adoption`
journey contract, but does not claim scenario-wide experience certification. The
remaining validator findings are now explicit W2 evidence debt rather than hidden
behind passing page captures.

The completed validation reported 571 findings (495 errors, 76 warnings). The
experience-manager scaffold now provides observer BAS cases for the seven active
pages that lacked them; execution and the broader historical contract repair remain
outstanding.

At the time of this historical entry, the comprehensive Test Genie run
`20260916-143427-cebbb319` was server-owned and active; its later terminal result
is recorded below.

## 2026-09-16 — Fresh experience validation remains red

The post-repair `experience-manager spec validate react-component-library --json`
run completed with `FAILED`: 610 findings (514 errors, 96 warnings). The dominant
classes are 399 unjoined accessibility-capture bindings, 17 unresolved references,
31 horizontal-overflow floor failures, 37 failed machine claims, and six unresolved
bindings. The highest capability remains `structure_reconciliation` at L0.

This is broader historical experience-contract debt, but it is still authoritative
scenario evidence. Generated observer BAS cases are scaffolds only; they do not
constitute executed receipts. Active campaign pages and components must be repaired
or explicitly separated from historical debt before the RCL experience contract can
be described as healthy.

The subsequent post-metadata validation completed as a fresh report with `FAILED`
status: 588 findings (231 errors, 66 warnings, 291 informational
capture-unavailable findings). Stale reference errors fell from 17 to 8. Required
debt remains in capture joins, overflow/tap-target floors, failed claims, vacuous
portable contracts, and pinned-chrome checks; the experience contract is improved
but not clean.

The post-restart validation then completed `FAILED` with 582 findings (486 errors,
96 warnings). Its active DesignPage report no longer includes the Verify or filter
tap-target failures; a final workflow-label target repair was applied afterward.
RCL was rebuilt and restarted through managed lifecycle at 11:32:30 EDT with zero
failed dependencies. The 582 receipt predates that last label adjustment; it is
the latest complete contract result, not a green acceptance result.

The comprehensive Test Genie run `20260916-143427-cebbb319` has since terminalized
`FAIL`. Its component-tests phase hit a validation RPC deadline while the scheduler
reported swap pressure; the experience phase recorded 609 findings (513 errors, 96
warnings) from its pre-repair snapshot. This receipt is retained as terminal
evidence, but it is not interpreted as a product assertion failure or a completion
gate. A scoped rerun is required after the current metadata and mobile-shell repairs.

## 2026-09-16 — Historical multi-file versions needed explicit catalog entries

The managed restart after the seeded preview repair exposed two genuine startup
index warnings: `AmbientDisplayShell/0.1.2` and `CycleController/0.1.2` each contain
two TSX files, so filename inference could not select an entry file. The authored
files were already identifiable by their preserved library headers
(`AmbientShell.tsx` and `BoardController.tsx`). Adding explicit manifest entries
removed the warnings without changing the component source. A managed stop/start
re-indexed both assets at `0.1.2`; the focused indexer tests for walking, entry plus
companion files, and legacy component resolution pass. The full indexer package still
has a pre-existing `DrawerShell` dependency-version expectation failure, which is
recorded as separate validation debt.

## 2026-09-16 — Design workspace short-viewport chrome exceeded the floor

The current experience report identified two active DesignPage defects: the `sm`-
breakpoint sticky header could pin a workflow block below a short landscape viewport,
and the measured `Brief` workflow target was below the 44px interaction floor. The
workspace now pins its header only at the `lg` breakpoint and gives each workflow card
an explicit touch-height minimum. DesignPage tests pass 23/23 with TypeScript clean.
The independent experience validator could not produce a post-change receipt: both
scenario and `--path` invocations entered a repeated `GetReadinessProfile` HTTP 400
loop and were stopped. This tooling failure is retained separately from the product
repair.

## 2026-09-16 — Reference generation was available but not bound to RCL

The placeholder editor previously recorded image-tools / AI Gateway generation as
unavailable without checking the host. On the current managed host, image-tools exposes
`text_to_image` and reports `sd-1.5` installed. RCL now resolves that scenario through
discovery, submits a local-only generation, waits once on the durable job, stores the
returned PNG using the existing reference-asset store, and returns job/model/tier/
warning provenance to the UI. The live proving request completed as job
`c2f8ee71-ab74-4979-bc7f-7962984ade65`; the stored 512x512 PNG returned HTTP 200.
The adapter preserves an honest unavailable/error state when the provider or model is
not available. The broader candidate approval and independent-review gates remain open.
## Experience readiness compiler rejected orphaned component bindings

- **Status:** repaired; canonical validation completed with inherited corpus debt
- **Observed:** the experience-manager readiness compiler rejected the RCL corpus
  before it could assess the browser surfaces because `collection-list` and
  `filter-bar` declared `surface` elements without bindings. The previous campaign
  record incorrectly described this as a validator outage.
- **Remedy:** bound `collection-list.surface` to
  `[data-rcl-collection-container]` and `filter-bar.surface` to
  `[data-rcl-filter-bar]`, matching the authored component DOM and story contracts.
- **Evidence:** direct managed `GetReadinessProfile` now returns a compiled
  `experience-readiness-profile/v1` for the RCL scenario. The latest canonical
  validator completed and reports 421 errors, 96 warnings, and 18
  capture-unavailable informational findings; the orphaned binding findings are
  absent from that result.
- **Remaining:** do not claim corpus readiness. The remaining required findings
  are broad capture-join and floor debt outside the campaign-owned proving path.

## Local page compositions were registered as reusable component harnesses

- **Status:** repaired; canonical validation completed
- **Observed:** `capabilities-page`, `settings-page`, `design-page`, and
  `preview-popout-page` are route-owned local compositions, but the experience
  index marked them `active` components. Reconciliation therefore attempted to
  render them through the reusable library component harness and produced false
  `capture_bindings_unjoined` findings.
- **Remedy:** classified those local compositions as `draft` component entries;
  their owning page contracts remain active and continue to carry the page-level
  validation target. Added concrete `runtimeRoutes` for the design workspace and
  replaced the placeholder BAS route with the seeded `switchboard/dashboard` route.
- **Evidence:** the scoped design fixture no longer reports unresolved references
  or local-composition capture-binding findings; only capture-unavailable info
  remains because the temporary target has no live BAS observer registration.
- **Remaining:** the canonical validator still reports inherited capture/floor debt;
  route-owned page composition findings are no longer being counted as reusable
component-harness failures.

## 2026-09-16 — Design observer selectors were registered but not executable

- **Status:** repaired; observer receipts completed
- **Observed:** the generated design, design-scenario, and design-workspace BAS
  observer cases referenced kebab-case selector keys absent from the typed selector
  manifest. The page roots also exposed only experience-surface attributes, so the
  experience-specific observer path could not join them.
- **Remedy:** added canonical `design`, `designScenario`, and `designWorkspace`
  selector definitions, emitted matching page-root test IDs, and corrected the
  observer references to the typed keys.
- **Evidence:** managed receipts completed for design
  `d04e863f-47a4-4863-b6ed-9a0b662e5125`, design-scenario
  `1eb41a61-a442-433d-a46d-83113e6dbd3e`, and design-workspace
  `2baf6a12-fabf-4ee8-bf99-c286fee85061`; DesignPage remains 27/27 with TypeScript
  clean and the production build/start is healthy.
- **Remaining:** the broad experience corpus still has inherited capture/floor
  debt and independent campaign acceptance is still unavailable.

## UX campaign RCL acceptance remeasurement — 2026-09-17

- Focused DesignPage, Capabilities, Coverage, and Settings validation passes
  37/37 with TypeScript clean. Fresh persisted BAS observer executions
  `d315cb04-ad18-4b65-9ef1-dfc09301222e` and
  `855fd22b-e462-4353-9df0-bc9f5e3eb077` complete all nine observer nodes.
- Added explicit experience surfaces/lifecycle state attributes to Capabilities,
  Coverage, Settings, and Preview Popout, and repaired RCL BAS requirement,
  safety, region, and lifecycle metadata. Static Workflow Health is L5 with
  zero error-level findings; legacy selector warnings remain.
- Managed workflow `20260917-035325-9b3615ce` still fails with ten execution
  findings. Authoring reaches canvas and phone before a BAS context deadline;
  mobile cannot find `#design-canvas`; preview cases retain interaction failures.
  This is not independent acceptance closure.

## UX campaign RCL acceptance closure after isolated remeasurement — 2026-09-17

- **Status:** campaign-owned acceptance met; broader preview corpus remains open
- **Evidence:** isolated BAS execution `108132d2-7a41-4305-8d68-1e7bfe8bbcee`
  completed all 28 authoring-to-adoption nodes through `Import applied`.
  Isolated 390px execution `f7861f84-590b-4fb7-b909-d9e3e6b70207` completed
  mobile canvas-anchor and no-overflow checks after the workflow navigation was
  changed to a 2x2 mobile grid. Focused validation is 37/37 with TypeScript
  clean.
- **Remaining:** the managed suite still reports inherited preview interaction
  failures and 60 selector-registry warnings. Those are separate follow-up
  repairs; they are not represented as RCL journey acceptance failures.

## Work ladder — rehabilitation amendment (2026-09-30)

Highest broken rung for campaign setup: W0 contract. Historical UX acceptance was being read as broader RCL maturity, while the current goal omitted selected-core, normal-entry studio, real consumer evolution and maintainability gates. Operator-authorized repair updates PRD/DESIGN and the goal home first; new W1 obligations remain unimplemented, W2 evidence is unearned and W3 implementation is outside this amendment. Missing readiness evidence is not proof of universal behavioral failure. Next delivery admission establishes exact IDs/versions, runtime baseline and executable journey gates. Prior campaign evidence is preserved in its workspace archive; no product completion is claimed here.

## 2026-10-16 — Missed presses and cancelled drawer gestures (W3)

Rung: **W3**, scoped implementation repair; work shape: bounded task.
The operator reported intermittent
second-press activation in Web Console and drawers snapping back during swipes.
Expected behavior: one deliberate press activates its control; a swipe remains
owned until release or an explicit cancellation. Prior recall found related
nested-layer registration work; its stable registration is already present.
No W0–W2 readiness claim is made.

Hypotheses and experiments:

1. An exiting overlay intercepts input after logical closure. In the original
   live Web Console, close Machines with Escape and immediately press the view
   toggle. Native Chromium touch events hit `machines-drawer.backdrop` with
   `data-state=closed`; the first press leaves Terminal unchanged and the next
   press opens Messages. This confirms a shared presentation/input lifetime bug.
2. Content rendering cancels an otherwise valid swipe. `useOverlaySurface`
   allocated `viewportStyle` on every render and depended on its identity in the
   cancellation effect. A regression against 1.4.5 loses a 50px drag on a content
   update; source inspection identifies that unconditional effect. Fresh-browser
   toggles and simulated keyboard contraction worked, so neither a permanently
   broken toggle handler nor keyboard geometry alone explains the observed miss.
3. A cancelled drag poisons its next activation. The original boolean click
   suppression survives when the browser emits no trailing click. Regressions
   confirm that the next pointer press and keyboard activation can be swallowed.

Published `useOverlaySurface` 1.4.6/1.4.7: memoize viewport style, cancel across
close/reopen, reject new disabled swipe streams, reset drag click suppression at
the next pointerdown, preserve keyboard activation, and make closed roots inert
for the retained exit animation. Dialog 1.3.9, AlertDialog 2.0.11 and CommandPalette
1.1.11 now forward shared root props; current sheets, drawers, responsive dialogs
and context menus already did. Published sources remain immutable.

Evidence: **18 focused library tests PASS**. Original kernel fails four of six
lifecycle cases, and original Dialog/AlertDialog/CommandPalette fail all three
exit-composition cases. Named type/lifecycle/composition gates and the
package/declaration build pass. Verified artifact:
`sha256:2a3754fa7c334becf715138158914f592be91eb855afffd818d41818ea3d6d65`.
Dialog story report `ctr_a4762c723784e292` and CommandPalette report
`ctr_e9384bf994531c68` pass. Kernel and AlertDialog live examples pass; their
placeholder pinned examples/review sheets fail browser capture. Retained reports
`ctr_cd2b2042420ae770` and `ctr_a563ddbb6724cc78`; capture defect filed as
`knw-1792204422313129557`. These failures were not waived into a whole-asset pass.

The installed consumer copy initially remained on 1.4.5. The governed Web Console
restart refreshed it to 1.4.7 and completed healthy. Final served-app Chromium
checks pass at 390px touch and 1440px desktop: ten immediate view toggles, first-
press navigation during exit, a 50px swipe retained across a live fleet refresh,
release-only dismissal, cancellation restoring position, and the next tap closing
normally. No page errors. This establishes an application cause across browser
input modes; physical iPhone Safari remains unmeasured. Evidence:
`/tmp/wc-interaction-final-proof.json`, `/tmp/wc-dismiss-click-red.json`,
`/tmp/wc-swipe-refresh-red.json`, `/tmp/wc-overlay-published-final.log`, and
`/tmp/wc-rcl-package-final.log`. Scenario phase receipts are terminal: Web Console had a Unit Health ownership
timeout, and RCL reported four command failures plus render-policy drift. Their
attribution remains unverified; the full details and opaque artifact reference
are retained in Web Console's repair entry. Reports: `knw-1792205023824743132`
and `knw-1792205024296433128`. The scoped interaction repair is verified; no
passing whole-scenario verdict is claimed.

Work record: `48bdf6ca-8689-4f37-9bf8-39dc965bb64a`.

## 2026-10-17 — Follow-up input ownership across retained content (W3)

Bounded continuation of the missed-press repair. Web Console still reports
sidebar-backdrop, markdown-link and view-toggle misses. Prior overlay-hook fixes
remain valid; the sidebar does not use that hook. Its click-only backdrop can
receive pointerdown and then pointercancel without a click. Native Chromium
traces reproduce this with movement during the press; changing touch-action
alone removes pointercancel but still does not restore activation. Align the
backdrop with shared overlays' pointerdown dismissal, retaining keyboard click.

A second shared boundary remains: Presence only writes pointer-events:none on
its exiting wrapper. Descendants explicitly using pointer-events:auto can still
intercept input. PopoverContent is one such consumer and does not forward
useOverlaySurface's inert root. Acceptance: logically absent Presence subtrees
immediately become inert, retain exit painting, and regain input on interruption;
test a real popover as well as the primitive. Preserve cancelled-gesture and
keyboard contracts. Native iPhone recurrence remains unmeasured; WebKitGTK is
available locally but its WebDriver touch input is delivered as mouse events,
so it cannot be presented as native iOS evidence.

Follow-up focus requirement: opening the mobile sidebar must release an editable
field. SidebarShell 2.7.4 transfers focus to its non-editable dialog once on each
open, including an edge-swipe open. Updates while open preserve a chosen drawer
field; persistent desktop navigation does not steal focus. The focus regression
failed before repair. Presence 1.0.6 supplies inert exit ownership and a stable
exit deadline; SidebarShell 2.7.3 supplies primary-press backdrop dismissal.

Focused cohort: 21 passing checks, including the real popover composition. Native
Chromium retained-content hit testing changed from `retained`/zero activations to
`underlying`/one activation during exit. WebKitGTK 2.52.6 also hits and activates
the underlying control while retained exit content remains mounted; this is mouse
input evidence, not a native iPhone test. Named types, lifecycle and composition
gates ran; their planted calibration defects were detected.

Served-app focus validation caught a gap not visible in jsdom: calling focus in
an ordinary effect while the sidebar starts its visibility transition leaves
focus on the menu trigger. Focusing the now-visible panel later succeeds. Defer
the initial focus to an animation frame and cancel that request on close.

A further shared lifecycle defect is in useFocusReturn 1.1.1: it focuses an
explicit return target even on an initially closed mount. Changing the ref
object also retriggers restoration while closed or recaptures an inner element
while open. This can steal focus without the operator opening a surface. Repair
restoration to occur only on an actual open-to-closed transition, capture the
opener once per lifetime, read the latest return target, and prevent scrolling
when returning focus. Focus lifecycle regressions must fail before this change.

Final sidebar correction (2.7.6): native tracing showed the first animation
frame still reports `visibility:hidden`, so a single deferred focus call is
insufficient. Retry only the opening transition, for at most eight frames, until
the panel is visible. A regression holds the first frame hidden, verifies the
previous field retains focus, then verifies focus transfers once visible.

Sidebar exit input also remained outside the shared overlay substrate. Native
hit testing after Escape hit `button-label` within the departing sidebar instead
of the underlying menu trigger. Closed mobile panels are now inert immediately.
The shared media-query hook distinguishes responsive desktop navigation, which
remains interactive and complementary even if a prior mobile open flag survives
a viewport change. Three exit/responsive regressions failed against the prior
release; the final focused shared cohort contains 28 passing checks.

Final follow-up artifact: `sha256:f691c4a0afd09bdbbdb8764161880a20c337dbbbddfec27494e8212994c0df73`.
Governed releases: Presence 1.0.6, useFocusReturn 1.1.2, SidebarShell 2.7.6.
Web Console rebuilt through the control plane and is healthy; its installed
consumer cohort passes 97 checks and the shared cohort passes 28. Served native
touch evidence passes eleven immediate view toggles, backdrop primary presses,
menu/edge-opening focus transfer and zero page errors. The controlled exit hit
test confirms inertness moves the hit from the departing panel to the menu
underneath, permitting immediate reopening. Evidence:
`/tmp/wc-followup-served-proof.json`, `/tmp/wc-sidebar-exit-hit-proof.json`.

Current SidebarShell story report `ctr_e9e9687a4d7f6875` retains a review-sheet
readiness timeout; its live cases pass. useFocusReturn draft story
`ctr_3665e38b537bc30f` passes. Presence retains pinned capture failures. Named
gates and publication/package verification completed; no capture failure is
waived. Scoped units remain terminal FAIL (RCL `20261017-132539-b05b24db`,
Web Console `20261017-132752-eec15c57`) and precede the last refinements.
Command-failure attribution is unverified because the returned logs have findings
without diagnostic excerpts. Earlier RCL command/policy and capture reports are
reused; the new Web Console observation is `knw-1792244510179589499`. Physical
iPhone behavior is not certified by Chromium touch or WebKitGTK mouse evidence.

Follow-up work record: `7484dde7-c00d-4054-af17-819e82ea70de`.

## 2026-11-19 — Nocturne workbench implementation (W3)

The D · Nocturne redesign was implemented in `ui/src/workbench/`. The work
surfaced defects that were not cosmetic; each is recorded with its disposition.

### Fixed — coverage could not answer, and every restart paid the full corpus

`GetCoverage` executed the whole gate corpus on every cold request, twice on the
first page load (`GetCoverage` and `ListNextWork`). On this host that pass takes
minutes, so the browser timed out while the API kept working; the page rendered
"Coverage unavailable" against a healthy service. The in-memory cache also
vanished on every restart, and concurrent callers could each start their own
pass.

The report cache now persists the last report beside runtime data
(`~/.vrooli/data/vrooli/react-component-library/coverage-report-v1.json`),
serves a matching cache immediately, serves a stale report while one background
refresh runs, coalesces cold callers, and returns an explicit
`coverage report is being prepared` (Connect `unavailable`) when the first pass
is still running. The Coverage page renders a "Preparing" state and polls; it
does not render zero. Evidence: `handlers/catalog/report_cache_test.go`
(persistence, stale serving, cold warming) and the served page.

### Fixed — primitive previews returned 404 despite a captured PNG

`ServePreviewImage` assumed every renderable asset lived in
`library/components/<slug>`. Primitives, foundations and navigation assets live
under their own category, so 14 captured previews returned 404 on the
Components gallery. The path now derives from the manifest's own directory.
Evidence: `handlers/preview/image_test.go`.

### Fixed — the consumer-pin scan walked every scenario's node_modules

`scenarioConsumerPins` walked the entire `scenarios/` tree and only read files
under `<scenario>/ui/src`. The scan was I/O-bound for minutes, and one
root-owned staging directory (`.vrooli-displaced-dist`) turned a permission error
into a failed coverage run. The walk now prunes everything except
`<scenario>/ui/src` and skips hidden, `node_modules`, `dist` and `build`
directories. Evidence: `internal/gates/consumer_helpers.go`.

### Fixed — batch evidence resolution was quadratic

`MergeExperienceEvidence` resolved the whole catalog for every asset, and
`AssetCacheFingerprints` did the same through `RuleSetDigest`. Both now load the
catalog and gate vocabulary once (`ResolveRuleSetFor`, `RuleSetDigests`).
Coverage fingerprinting dropped from minutes to seconds and is cached for 30
seconds.

### Fixed — legacy contract drift failed unrelated tests

The Tabs and TreeView usage contracts declare object items with stable ids,
while both components deliberately accept bare strings. The tests now assert the
runtime warning instead of treating it as console noise. The shared runtime also
treated an `optional` collection primary count as an exact count; it now enforces
"at most N", matching the action-slot evaluator.

### Open — governed capture evidence is unavailable on this host

`page capture` and `preview capture` return
`503 service unavailable: lifecycle admission closed`. No page-level pixel,
accessibility-tree or console evidence can be produced until the capture service
admits work. The desktop/phone browser sweep is diagnostic only and is recorded
as such in `docs/concepts/WORKBENCH-REDESIGN.md`.

### Open — released contract/implementation mismatches surface as findings

- `CommandCenterShell@1.0.5` requires `metrics[].id` in its usage contract, but
  its published type declares only `label`, `value` and `detail`. The test keeps
  the published type valid and asserts the warning.
- `AsyncBoundary@1.0.11` allows only `Card`, `EmptyState` and `ErrorState`
  children, while released `MessageList@1.0.0` and `1.1.1` compose a
  `VirtualList` inside it. The stylesheet collision test asserts the warning and
  the conflict remains open.
- `AppNotificationSettings@1.0.6` emits library-owned utility classes
  (`grid`, `gap-space-md`, `text-sm`, `divide-y`, …), which the live utility
  allowlist rejects. Its latest release also has no `usage-contract.json`, so
  the usage-contract gate reports it as uncontracted.
- `AppShell@2.1.7` carries a usage contract whose `componentId`/version still
  names an older release. Changing either would mutate a released artifact, so
  the repair is a new governed release, not an edit.
- A draft-only asset is no longer counted as usage-contract debt: the checker
  skips manifests without `latest` instead of reporting an inspection failure.
- Five released directories have no publish/backfill provenance:
  BottomSheet 1.3.7, Dialog 1.3.10, DrawerShell 1.1.9, FullPageDrawer 1.5.2 and
  OverlayActionBar 1.0.0.

These are pre-existing corpus findings, not redesign regressions. They are
visible in Review and Coverage.

### Resolved — the capture service was fenced by an 88-hour driver WebSocket

`page capture` and `preview capture` returned `503 service unavailable:
lifecycle admission closed` for every route. The message came from the shared
`api-core/lifecycle` ingress gate, not from RCL. BAS had been in
`LIFECYCLE_MAINTENANCE_PHASE_CLOSING` since 2026-11-15 because its
`GET /ws/frames` driver socket stayed admitted for 88 hours; the drain inventory
therefore never reached zero, and an abandoned restart left the process-local
fence closed.

Two fixes:

1. **BAS releases the socket on maintenance.** `HandleDriverFrameStream`
   watches `lifecycle.Closing(ctx)` and sends a 1001 close before the control
   plane waits on it. A normal restart now drains immediately instead of hanging
   or needing `--force-lifecycle`. Verified by holding a real `/ws/frames`
   connection open, observing `admitting: 1`, and completing a normal restart;
   the client received `1001 lifecycle maintenance`.
2. **Build cleanup outlives the SQLite writer window.** The capacity lease
   release was capped at 10 s by `Scope.Release` while the ledger's busy timeout
   is also 10 s, so a transient writer failed a build after its artifacts were
   already correct. The release window is now 45 s, and the lifecycle build
   cleanup uses the same bound. A normal start then rebuilt and installed BAS
   without the release timeout.

A second capture limitation surfaced after admission opened: BAS's redaction
prepass refused any page containing an iframe, so Component and Preview could
not be captured. The driver now walks the Playwright frame tree, redacts each
frame, and proves the declared iframe count matches the inspectable frames.
Pages with RCL harnesses therefore capture with `redaction_status: complete`
instead of being rejected. `TestCloseOnMaintenanceSignalEndsLongLivedSocket`
and the frame-tree redaction tests cover both fixes.

### Resolved — in-browser source editing targets a draft, not a release

The first Nocturne pass retired the legacy Monaco editor and printed the
governed commands instead. That removed a real capability: viewing an asset's
source is not the same as being able to fix it. The Source drawer now hosts a
locally bundled, lazily loaded Monaco editor over the same authoring RPCs the
CLI uses.

The boundary is the draft, not the browser. A released version stays read-only.
`BeginComponentVersion` opens a mutable draft, `UpdateComponentContent` writes
one artifact with the digest from the read (`expected_sha256`), a conflict is
surfaced with a reload action instead of overwriting concurrent work,
`CheckComponentVersion` re-indexes that manifest and reports stage verdicts,
and `PublishComponentVersion` repeats the check, compiles the preview and only
then promotes the draft. A browser save therefore cannot rewrite a published
release, skip validation or lose provenance. `OT-P0-002` is satisfied through
this path; `SourceWorkbench.test.tsx` covers begin, save, check and publish.

Monaco is supplied from the scenario bundle (editor and TypeScript workers),
not a CDN, so the editor works offline and behind tunnels. It is loaded on the
first edit, keeping the session's ordinary page load unchanged.

### Fixed — the Versions drawer read the wrong service

The workbench asked `VersionsService.ListVersions` for a library id. That
service addresses the version ledger by its own ids and returned an empty page,
so every asset rendered "Versions 0" and the diff selectors were empty. The
drawer now uses `ComponentsService.ListComponentVersions`, sorts semver
descending, distinguishes released, draft and indexed rows, and reads the
selected immutable version's own source through `GetComponentVersionContent`.
Verified on Button 2.2.14 (8 versions; selecting 2.2.9 shows its own SHA and
`@version 2.2.9`).

### Fixed — Start phone composition delayed continuation — 2026-11-20

The 320 and 390 captures at `/tmp/rcl-final-start-320.png` and
`/tmp/rcl-final-start-390.png` showed the desktop browse grid reflowed into eight
asset-domain cards before the Continue action. The phone now presents the first
six catalog-derived browse cards, Continue, then any remaining catalog cards;
the desktop grid and sidebar retain their existing composition. This uses the
existing `useIsMobile` breakpoint and keeps labels, counts, and workspace links
server-backed. `StartPage.test.tsx` asserts all eight catalog domains remain
reachable and the mobile DOM order places Continue between the first six and
remaining cards. Focused StartPage tests (9/9), `pnpm type-check`, and `pnpm lint`
pass. The production build is blocked before Vite by the existing
`strings:catalog:check` mismatch (`en.json` out of date); no live phone journey
was exercised in this slice.

### Verified — shared hybrid search reaches the authoritative workbench index — 2026-11-22

`TestSemanticRetrievalRunsThroughSharedHybridEngine` now runs an actual
`ai-go/search` hybrid `Service` behind the RCL `SearchService`, checks that the
asset-kind filter reaches the vector request, and verifies the semantic hit is
reloaded from SQLite rather than trusting vector payload text. The full
`go test ./internal/search -count=1` passes. The managed API reports 821 indexed
documents and semantic state READY. Two additional live Ask gates passed 20/20
with unique citations resolving to supplied result IDs (p95 7.91 s and 4.51 s
against an 8 s target); the measured runs are retained under
`artifacts/ask-latency/2026-11-22-semantic-slice-*.json`. The 7.91 s sample has
little headroom. The citation contract has passed four post-fix 20-query gates;
remaining work is independent human review of answer quality and longer-run
latency certification, not an observed citation integrity defect.
The semantic integration test now uses `ai-go/search/searchtest`'s shared
Embedder and VectorStore companions; its query recorder is owned by that shared
test package. Focused semantic tests, the race run, and the shared fake tests
pass. Unit Health plan-only run
`uh-20261122-140345-afdb776c87489f9c8f439a4a6416bf7b` reports 0 findings for
the RCL API workspace (execution was not requested).
The existing live hybrid owner gate separately passed 100/100 ordinary Search
queries (p50 404.3 ms, p95 522.2 ms, max 850.4 ms; unchanged 1,500 ms target)
and ranked the curated workspace first for `landing page`. Its retained summary
is `artifacts/ask-latency/2026-11-22-hybrid-100-query-semantic-slice.json`.
This hybrid retrieval gate does not call the answer model and does not close the
independent human answer-quality review.

### In progress — cohesion and tidiness debt reduction — 2026-11-22

`api/internal/components/indexer.go` was 1,375 lines and combined scan
orchestration with manifest projection, version/story readers, header parsing,
and catalog metadata. It is now split into those cohesive files: the core is
384 lines and no extracted production file exceeds 464 lines. This removes one
file over the documented 500-line production threshold in the edited scope.
The search and component Connect error mappers named by the tidiness report now
use ordered mappings; their gocyclo scores are 5 and 4, with behavior tests
passing in `go test ./handlers/search ./internal/components -count=1`.

The fresh Test Genie run `20261122-151900-186bdf42` did not scan the source:
tidiness-manager skipped after its graph-admission wait timed out. The receipt
is retained at
`artifacts/tidiness/2026-11-22-indexer-cohesion-provider-skipped.json`. The
reported 63 long files versus baseline 41 is therefore not re-certified for the
current checkout. The measurable result here is one fewer >500-line production
file among these edits; a fresh whole-scenario metric is still unavailable.

## Work ladder — Button browser contract (2026-12-02)

The PRD already calls for real-browser preview sweeps and component experience reconciliation. The draft had story obligations for long labels and icon layout, but the long-label assertion measured only the button's scroll width. This was an evidence gap. The new shared story assertions exposed actual alignment regressions in the browser.

- Browser report `ctr_e1241ca855b968f0_95f0a542cd9e78067771740b` recorded off-center content for `size-icon`, `density-compact`, `start-icon`, and `overflow`. In the live harness, block-level flex on Button's content removed the extra line-box space.
- The canonical Button experience spec pinned `2.2.15` and bound the action to an ID that neither release renders. The spec now points to release `2.2.16` and binds `controls.button`. Experience Manager reconciliation follows the exact story version in the canonical spec.
- The final draft report `ctr_51ca99a7a7bbb653_95f0a542cd9e78067771740b` passed 272 checks. Chromium also passed the 37 story assertions at 390px and 1280px in both color schemes.
- Experience Manager's pinned source walk now follows dependencies across asset roots, including Button's `VisualRecipes` foundation. Live validation no longer reports a Button source-graph warning. It still reports unavailable accessibility captures for Button and 10 errors on other experience specs.

## Work ladder — grouped actions (2026-12-02)

`ButtonGroup` supplies layout for caller-owned controls. `OverlayActionBar` owns action priority, a one-row footer, and overflow. Its visible actions previously duplicated Button styling. The overlay draft now uses published Button `2.2.17` for visible actions and the overflow trigger. Menu items retain their own role and treatment.

- `ButtonGroup@1.2.2-draft.1` passed 25 checks in `ctr_b848e20bf48c1c69_95f0a542cd9e78067771740b`. `OverlayActionBar@1.0.4-draft.1` passed 61 in `ctr_8faf4dd5ebcaa31a_95f0a542cd9e78067771740b`.
- A composite sheet has one active frame at a time. An assertion that queried the focused menu item was unreliable there. The sheet checks menu state. An isolated Chromium run checked keyboard navigation and focus return at 320 and 1280px in both themes.
- Both group experience specs are draft. Released drawer versions and consumers using custom footer markup still use their existing action treatment. Scenario-wide Experience Manager validation reports 10 errors outside the two group specs.
