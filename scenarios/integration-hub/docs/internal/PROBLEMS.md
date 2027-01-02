# Known problems

## Entries

### 2026-12-14 — OAuth attempt migration ownership

Google OAuth attempt DDL now has one timestamped, forward-only Goose source embedded under `api/internal/googleauth/migrations`. The declarative bootstrap schema is derived from that migration, and `MigrationProvider` exposes its stable domain and versioned filesystem; a regression test verifies the migration identity and bootstrap SQL cannot drift. The live startup path still uses `EnsureSchemas` for compatibility with existing installs. It does not apply or baseline the versioned migration: the API Core migration contract requires a reviewed candidate digest and predecessor, and explicitly forbids silently stamping an existing database. An owner-reviewed baseline/adoption and release-fenced apply path is still required before claiming brownfield migration readiness. Durable backup/restore ownership is separately unresolved.

### 2026-12-14 — Backup discovery missed the running SQLite location (fixed)

The Hub process declares `SCENARIO_DATA_DIR`, and its SQLite database exists under scenario data. Data Backup Manager now uses API Core's `ResolveOwnerStorageLocations` when scanning owner declarations, checks the canonical owner path first, and falls back to the declared lifecycle data location when that is where the non-empty file exists. The focused discovery test and API Core storage suite pass. After a managed Data Backup Manager restart, live discovery returns `oauth-attempt-database` at the lifecycle path as `SOURCE_KIND_SQLITE`, marked sensitive, with size 16,384 bytes. This fixes discovery only: the target is not registered or backed up. Use the existing verified sensitive-review flow, then verify destination coverage and complete an owner-approved backup/restore drill. The registration-vs-discovery policy conflict remains separately open.

### 2026-12-14 — Current integration maturity

Integration Hub and API Library tidiness scans both pass at L4 with no findings. The Hub's JSON connection state now has an explicit schema version: unversioned v0 is migrated in memory to v1, state writes persist v1, and unknown future versions fail closed. A regression test exposed and fixed a decoder bug where the new-store v1 default masked a missing version in existing files, skipping legacy-owner quarantine. Full API tests pass; managed restart, lifecycle wait, and live health pass. OAuth SQLite migrations and durable backup/restore ownership remain unresolved; the latest repository-wide hygiene gate fails at complexity 1,639 against a baseline of 1,424, with 1,941 warnings.

### 2026-12-13 — Latest maturity snapshot

Latest Test Genie `20261213-211455-2678da24` passes all 23 runnable phases; optional proto is skipped. Tidiness Manager reports 32 complexity findings, zero duplication, zero technology debt, and one local debt item. CLI/API tests pass, and the current Hub was rebuilt, restarted, waited healthy, and checked live. MCP refresh confirms current protocol/tool surfaces; GitHub host OAuth remains unprobed, GSC requires its owner credential, template provenance is unknown, and owner credential verification, migration/backup governance, independent API Library search review, and remaining complexity findings are open. The package-wide lifecycle test suite previously exceeded its 10-minute timeout in scenario-start tests; focused auth tests pass.

### 2026-12-13 — Latest maturity snapshot

Comprehensive Test Genie `20261213-210630-b440a14d` passes all 23 runnable phases; optional proto is skipped in this environment. Latest Tidiness Manager scan reports 37 complexity findings, zero duplication, zero technology debt, and one local debt item. The current API was rebuilt, restarted and waited healthy. MCP refresh matched all nine catalog rows; eight endpoints have protocol-matched tool surfaces. GitHub remains host-managed/unprobed, GSC needs its owner credential, template provenance remains unknown, and the API Library search-case review, backup/migration governance, and remaining complexity findings are still open. The broad lifecycle Go package suite timed out after ten minutes in scenario-start tests; focused authentication tests pass.

### 2026-12-13 — Latest maturity snapshot

Tidiness Manager reports 37 complexity findings, zero duplication, zero technology-debt findings, and one local debt finding. Integration Hub API tests pass after OAuth callback, bound-search, candidate staging/listing, and OAuth attempt lifecycle refactors. Focused CLI auth status and lifecycle authentication tests pass; the package-wide lifecycle test suite timed out at its 10-minute limit during scenario-start tests. Hub was successfully rebuilt/restarted after bound-search/candidate changes, but OAuth attempt-manager changes landed afterward and need a final managed restart. MCP refresh shows eight public servers protocol-matched; GitHub remains host-managed/unverified and GSC requires an owner credential. API Library review, backup/migration governance, and template lineage remain open.

### 2026-12-13 — Latest maturity snapshot

Tidiness Manager reports 39 complexity findings, zero duplication, zero technology-debt findings, and one local debt finding. Full Integration Hub API tests pass after OAuth callback, bound-search, credential candidate, and candidate-list refactors; the touched API files have no function above complexity 10. Focused CLI auth status and lifecycle authentication tests pass. The package-wide lifecycle suite failed to finish within its 10-minute test timeout while exercising scenario-start tests; do not treat it as evidence against the focused auth tests. The Integration Hub still has substantial API/CLI complexity debt, and owner credential verification, template lineage, backup/migration governance, and the API Library independent review gate remain open.

### 2026-12-13 — Latest maturity snapshot

Tidiness Manager reports 43 complexity findings (down from 45 before callback and bound-search cleanup), zero duplication, zero technology-debt findings, and one local debt finding. Integration Hub API `go test ./...` passes twice after the latest changes; `googleauth/callback.go` and `bound_search.go` have no function above complexity 10. Focused CLI status tests pass, but the combined lifecycle package run has remained live without a terminal result. Broad API/CLI complexity debt remains, as do owner credential verification, template lineage, backup/migration governance, and the API Library's independent search review gate.

### 2026-12-13 — Latest maturity snapshot

Tidiness Manager reports 44 complexity findings (45 before the latest Google OAuth callback cleanup), zero duplication, zero technology-debt findings, and one local debt finding. Integration Hub API `go test ./...` passes; callback functions are below complexity 10. The CLI auth status now describes an undeclared lifecycle mode without implying that the process provider is absent. Focused CLI status tests pass; the combined lifecycle test command remained active at the last observation and has not yielded a terminal result. The Hub still has broad API and CLI complexity debt, and owner credential verification, template lineage, backup/migration governance, and the API Library's independent search review gate remain open.

### 2026-12-13 — Latest maturity snapshot

The current Tidiness Manager scan reports 48 complexity findings, zero duplication, zero technology-debt findings, and one local debt finding. Fresh Test Genie `20261213-203809-6ede678d` passes 23 phases with proto skipped. The Gmail deletion refactor passes the API suite and is live; managed restart and lifecycle wait pass. Owner credential verification, unknown template lineage, and backup/migration governance remain open.

### 2026-12-13 — Previous maturity snapshot

Test Genie `20261213-203340-87396e60` passes 23 phases with proto skipped. Tidiness Manager reports 49 complexity findings, zero duplication, zero technology-debt findings, and one local debt finding; previous snapshots are historical and have been superseded. Gmail read routing and provider-check logic have been decomposed, but substantial complexity debt remains. Template lineage is unknown and must not be asserted without historical evidence. Owner credential verification and backup/migration ownership remain open as noted below.

### 2026-12-13 — Current maturity snapshot

Full Test Genie run `20261213-202251-14921eea` passes 23 phases with proto skipped. Tidiness reports 56 opportunity-class high-complexity findings, down from 57 after decomposing `Hub.bind`; the remaining hotspots still need owner-led refactoring. Template provenance remains unknown and must not be asserted without historical evidence. Owner credential status is unavailable in this session, GSC needs an owner-managed credential, and backup/migration ownership remains unresolved as documented below.

### 2026-12-13 — Current storage policy conflicts

Storage Health now passes file and database test isolation. It still flags a direct-SQL heuristic finding at `api/hub.go` (the current line points at JSON error handling and no SQL calls are present in that file; recheck on the next provider refresh), and reports missing migration and backup posture. An initial SQL migration has been added, but applying future migrations is not yet an owned startup workflow. Backup registration policy conflicts within Data Backup Manager's active documentation; resolve that policy with its owner before registering targets or claiming restore readiness.

### 2026-12-13 — Owner connection checks unavailable in this agent session

Live Hub reports owner connections blocked by `permission_denied`; the verified owner session is not available here. Local MCP health and public protocol checks work independently. A real owner must verify credential health and configure missing GSC credentials.

### 2026-12-13 — Refreshed maturity evidence

Test Genie run `20261213-170304-72b7d5d7` passed all seven requested phases (API, docs, storage, security, unit, business, structure). The MCP public health receipt now follows the leased file root; `TestMCPReceiptsUsePinnedTestFileRoot` verifies that it creates no primary-root receipt during test mode. Dependency approval validation passes. Backup ownership remains unresolved as described above; security phase still reports advisory-only standard-library notices and one subprocess review item.


### 2026-12-13 — Latest cleanup and verification

Latest managed restart and lifecycle wait pass. API and CLI module tests pass; Test Genie `20261213-213735-cb644d00` passes 23 phases (optional proto skipped). Live MCP refresh matches nine catalog entries and eight public tool surfaces; GitHub host-managed OAuth remains unprobed, and GSC still needs the owner credential. The long `api/hub.go` was split into lifecycle and binding files; current file is 427 lines. Light scan has zero long files, zero duplicate groups, zero TODO/FIXME/HACK, and code-facts shows no production functions over complexity 10. Six high-complexity functions remain, concentrated in tests, and Test Genie keeps the tidiness standing open. `make lint`/`make type` are not declared by this scenario, although the Test Genie quality phase passes. The API Library independent search review, template provenance, and backup/migration governance remain open; owner credentials and independent review cannot be fabricated by implementation work.

### 2026-12-13 — Current local debt status

The earlier snapshot's six high-complexity functions have been addressed. Final Test Genie `20261213-214222-f2cddf8b` passes 23 phases and reports Tidiness L4: local maintainability debt is clean. The latest light scan confirms zero high-complexity functions, zero long files, zero duplicate groups, zero TODO/FIXME/HACK, and a maximum complexity of 10. No non-test, non-generated API/CLI function exceeds gocyclo 10. Managed restart/wait and the public MCP health refresh pass. The scenario does not define `make lint` or `make type`; these probes fail because the targets are absent, while Test Genie's quality phase passes. Remaining items are external or governance-bound: GitHub host OAuth remains unprobed, GSC owner credential is unavailable, API Library's independent search review is pending, template provenance is unresolved, and backup/migration governance remains open.

### 2026-12-14 — Current scenario state and portfolio hygiene

A fresh Tidiness Manager scan reports Integration Hub L4 with zero findings, superseding the historical complexity counts below. `integration-hub status --mcp-only --refresh-public --json` refreshed 9 catalog rows: 7 public MCP servers now match their expected protocol/tool surfaces; GitHub remains host-managed OAuth unverified and GSC lacks credentials. In this session, owner connection status returns `permission_denied`; the combined report preserves MCP evidence and correctly marks private connection state unknown/unavailable. No credentials were provisioned or altered. The latest root `make hygiene` still fails on complexity 1,672 versus baseline 1,424; 1,984 warnings remain, including shared-path findings. SDA approved and converged the existing `github.com/jackc/pgx/v5` use in funnel-builder, and its Go tests pass. Repository-wide complexity and warning remediation remains open beyond this scenario's clean local scan.

Fresh API Health validation including the live health probe and Security Health validation both pass for Integration Hub with zero findings; Security Health reaches L3. The same checks pass for API Library, whose Tidiness Manager scan is L4 zero. Scenario maturity is clean; repository hygiene and owner-only credential status remain separate open evidence.
