| Date       | Author            | Status Snapshot | Notes |
|------------|-------------------|-----------------|-------|
| 2026-12-09 | Codex | Narrow legacy Sandbox no-start receipt recovery | A live 75-file workflow had an exact private lifecycle socket HTTP 503 and a child event proving `execution_started=false`, but `StopReasonCrash` projected it as `child_runner_failed`; the metering fallback only handled `child_failed`, so GCT received a generic nonretryable failure. Permit only this exact typed legacy no-start receipt to replace `child_runner_failed`. The regression matches the live stop reason and receipt. Focused workflow metering/failure-summary tests pass. The fix is not deployed: Agent Manager reports 20 executing runs. No restart or new run was issued. |
| 2026-12-09 | Codex | Rechecked legacy receipt recovery in the live runtime | Read-only scenario status now reports the Agent Manager served build `sha256:0de3fc5b7dc068637ecf5a0085aeb61b07555cc4d3136f45957c00515c1e75b8` healthy, and source freshness is current. The prior fix is therefore present in the runtime now; GCT metrics and no new 75-file job do not establish that a retry succeeds. Agent Manager reports 19 executing runs. No restart, run, queue mutation or Git operation occurred. |
| 2026-09-05 | Codex | Supervision hardening implemented; acceptance incomplete | Added durable reviewed plan-family execution, atomic admission and intervention reservations, cancellation/restart recovery, immutable evaluator archives, prospective incumbent comparison and five-family rollout admission, explicit outcome coverage/unknown benefit, bounded case/experiment programs and revised skills. Focused supervision/orchestration/database packages and executable program fixtures pass. Fixed isolated database tests, shared UI context resolution, watch inspection response races, and Unit Health UTF-8 evidence serialization. UI branch coverage remains 83.59% against 85%; shared Test Genie admission prevents a fresh suite receipt. Real independently assessed rollout and never-watched-child telemetry remain open; no policy promoted. Evidence is attached to validation-coordination-plan-family-supervision. |
| 2026-08-04 | Codex | Investigation evidence calibration | Completed command unwrapping/redirection safety, exit-code and duration evidence, conservative time residuals, imported-goal reconstruction, receipt confidence/unmatched accounting, preferred-primitives and owner-confidence detection, quality signals, and full governed transcript import/replay. The live corpus now reports 4,948/4,948 imported with a clean idempotent resync; recurring friction publication filed 10 records with 174 additional candidates withheld by cap. Empty imported runs are projected with explicit projection-time watermarks. Scenario and meta validation remain release gates. |
| 2026-07-16 | Codex | Agent-workflow runtime foundation | Implemented durable authored workflows with provider-aware final-output collection, schema-validated structured results and explicit abstention, fresh/continue/child/wait/branch semantics, bounded bindings and budgets, restart-safe dispatch, and immutable definition digests. Added persistence, HTTP/CLI/config documentation, workflow catalog/reconciliation, and race coverage. Focused and race gates pass; comprehensive run `20260716-083058-10914815` remains red on inherited scenario debt, with its two changed-surface findings fixed afterward. |
| 2025-12-19 | Generator Agent | Initialization complete | Scenario scaffold & PRD seeded |
| 2025-12-18 | Claude Opus 4.5   | Core implementation complete | main.go wired to orchestration, in-memory repos, all tests passing |
| 2025-12-18 | Claude Opus 4.5   | Runner & Sandbox integration | ClaudeCodeRunner and WorkspaceSandboxProvider implemented |
| 2025-12-18 | Claude Opus 4.5   | UI fully functional | Fixed API resolution using @vrooli/api-base, all CRUD operations working via UI proxy |
| 2025-12-18 | Claude Opus 4.5   | WebSocket support added | Real-time event streaming via WebSocket, UI shows live connection status |
| 2025-12-19 | Claude Opus 4.5   | Health check schema compliance | Fixed API /health endpoint to match health-api.schema.json (status, service, timestamp, readiness) |
| 2025-12-19 | Claude Opus 4.5   | Handler integration tests | Added comprehensive API endpoint tests with [REQ:ID] tags for profiles, tasks, runs, health |
| 2025-12-18 | Claude Opus 4.5   | Requirement validation wiring | Linked 11 P0 module.json files to passing tests with proper ::TestFunc format |
| 2025-12-18 | Claude Opus 4.5   | Resource wrapper integration | All runners now use resource-claude-code, resource-codex, resource-opencode instead of raw CLIs |
| 2025-12-18 | Claude Opus 4.5   | Production-ready agent features | Rate limit awareness, cost tracking, real-time progress streaming via WebSocket |

## Implementation Summary

### Phase 1: Core Infrastructure (Completed)

**Domain Layer (100%)**
- Types: AgentProfile, Task, Run, RunEvent, Policy, ScopeLock, RunCheckpoint ✅
- Validation: Comprehensive validation for all domain entities ✅
- Decisions: State transitions, approval logic, run mode decisions, scope conflicts ✅
- Errors: Structured error types with recovery hints and user messages ✅

**Repository Layer (100%)**
- Interface definitions for all repositories (ProfileRepository, TaskRepository, RunRepository, StatsRepository, etc.) ✅
- SQLite-backed implementations in `database/` package ✅
- List filters and pagination support ✅

**Adapter Layer (100%)**
- Runner interface and registry ✅
- Mock runner for testing ✅
- Stub runners for unavailable runner types ✅
- Event store interface and SQLite implementation ✅
- Sandbox provider interface ✅
- **ClaudeCodeRunner** - Via resource-claude-code wrapper ✅
  - Uses `resource-claude-code run` with --tag for agent tracking
  - Stream-based JSON output parsing via OUTPUT_FORMAT env var
  - Status checks via `resource-claude-code status --format json`
  - Install hints when unavailable
- **CodexRunner** - Via resource-codex wrapper ✅
  - Uses `resource-codex run` for execution
  - Status checks via `resource-codex status --format json`
  - Install hints when unavailable
- **OpenCode** (`codecs/opencode.go`) - Raw `opencode` binary ✅
  - Uses `opencode run … --format json --print-logs` for execution (no wrapper)
  - Availability via `exec.LookPath("opencode")` (no status shell-out)
  - Streaming + cost-tracking supported; `--session <id>` continuation
  - Install hints when unavailable
- **WorkspaceSandboxProvider** - HTTP client for workspace-sandbox ✅
  - Sandbox CRUD operations
  - Diff generation and approval workflows
  - Health monitoring

**Orchestration Layer (100%)**
- Service interface fully defined ✅
- Orchestrator implementation with dependency injection ✅
- Run executor with phase-based execution ✅
- Approval workflow (approve, reject, partial approve) ✅

**HTTP Layer (100%)**
- Handler for all API endpoints ✅
- Structured error responses with request IDs ✅
- CORS middleware for development ✅

**Wiring (100%)**
- main.go wired to orchestration service ✅
- SQLite database with auto-schema initialization ✅
- Preflight checks integrated ✅

### Tests
- All domain tests passing ✅
- Decision helper tests comprehensive ✅
- Validation tests comprehensive ✅
- Handler integration tests added ✅
  - Profile CRUD operations (create, get, list, update, delete)
  - Task management (create, get, list, cancel)
  - Run creation and listing
  - Health endpoint compliance with schema
  - Error response format validation
  - Request ID middleware

### Phase 2: UI Layer (Completed)

**React UI (100%)**
- Dashboard page with health status and quick stats ✅
- Profiles page with CRUD operations ✅
- Tasks page with task creation and management ✅
- Runs page with execution monitoring ✅
- Tab-based navigation using shadcn/ui components ✅
- API resolution via @vrooli/api-base for proper proxy routing ✅
- Full CRUD operations working through UI server proxy ✅

**Server Configuration (100%)**
- Production bundle served via @vrooli/api-base/server ✅
- API proxy configured for /api/* routes ✅
- Health endpoint with upstream API connectivity check ✅
- Config endpoint providing runtime configuration ✅
- CORS headers properly configured ✅

### Phase 3: WebSocket Support (Completed)

**Go API WebSocket (100%)**
- WebSocket endpoint at `/api/v1/ws` using gorilla/websocket ✅
- WebSocketHub for managing connections and broadcasting ✅
- Client subscription system (subscribe to specific runs or all events) ✅
- Ping/pong heartbeat for connection keep-alive ✅
- Graceful connection handling with automatic cleanup ✅

**UI WebSocket Proxy (100%)**
- WebSocket upgrade handling via proxyWebSocketUpgrade ✅
- Automatic proxying of /api/* WebSocket connections ✅
- Seamless integration with @vrooli/api-base/server ✅

**React WebSocket Client (100%)**
- useWebSocket hook with automatic reconnection ✅
- Connection status indicator in header (Live/Offline) ✅
- Event-based auto-refresh for runs and tasks ✅
- Subscription management (subscribe/unsubscribe per run) ✅
- Exponential backoff with jitter for reconnection ✅

### Phase 4: Production-Ready Agent Features (Completed)

**Rate Limit Awareness (100%)**
- ClaudeCodeRunner detects and parses rate limit errors from Claude CLI ✅
- Supports multiple limit types: 5-hour rolling, daily, weekly, token ✅
- Parses reset timestamps and retry-after durations ✅
- Emits RateLimitEventData via event stream ✅
- Domain types: RateLimitEventData, NewRateLimitEvent() ✅

**Cost Tracking (100%)**
- ClaudeCodeRunner parses `total_cost_usd` from Claude result event ✅
- Detailed token tracking: input, output, cache creation, cache read ✅
- Server tool usage tracking (web search requests) ✅
- Cost populated in RunSummary.CostEstimate ✅
- Domain types: UsageEventData and ChargeEventData replace the retired fused cost payload ✅
- Metrics tracked: ExecutionMetrics.CostEstimateUSD ✅

**Real-Time Progress Streaming (100%)**
- WebSocket hub implements orchestration.EventBroadcaster interface ✅
- BroadcastingEventSink stores events AND broadcasts to WebSocket ✅
- Progress events emitted: run_event, run_status, run_progress ✅
- Domain types: ProgressEventData, NewProgressEvent() ✅
- Phase tracking with percent completion ✅
- Wired from orchestrator → executor → event sink → WebSocket hub ✅

### Phase 5: Quality & Testing (In Progress)

**API Health Compliance (100%)**
- Health endpoint returns schema-compliant JSON ✅
- Required fields: status, service, timestamp, readiness ✅
- Dependencies structured per health-api.schema.json ✅
- Scenario status shows ✅ healthy for API and UI ✅

**Handler Integration Tests (100%)**
- Profile CRUD tests with [REQ:REQ-P0-001] tags ✅
- Task management tests with [REQ:REQ-P0-003] tags ✅
- Run creation tests with [REQ:REQ-P0-005] tags ✅
- Health endpoint tests with [REQ:REQ-P0-011] tags ✅
- Error handling and middleware tests ✅

**Requirement Module Wiring (100%)**
- All 11 P0 requirement modules linked to passing tests ✅
- Test references use `file.go::TestFunction` format ✅
- Requirements marked as "implemented" with "passing" validation status ✅
- Modules updated:
  - 01-agentprofile-management: 9 tests linked
  - 02-task-management: 7 tests linked
  - 03-run-creation: 4 tests linked
  - 04-run-status-tracking: 4 tests linked
  - 05-sandbox-integration: 5 tests linked
  - 06-runner-adapter-interface: 5 tests linked
  - 07-runner-execution: 4 tests linked
  - 08-event-streaming: 6 tests linked
  - 09-diff-collection: 4 tests linked
  - 10-basic-approval-flow: 3 tests linked
  - 11-health-check-api: 3 tests linked

### Next Steps
1. Add CLI for agent-manager operations
2. Implement approval workflow UI with diff viewer
3. Wire WebSocket broadcasts to run executor events
4. Address "ungrouped operational targets" by grouping related requirements under shared OTs
5. Set up __test folder for test-genie integration

### Friction Investigation Substrate (2026-07-30)

- Added durable friction episodes, deterministic self-report spans, episode cohorts, and the cross-scenario receipt ledger projection.
- Added the proto-first `EpisodesService` Connect surface and generated-client CLI commands for episodes, self-reported friction, ledger disclosure, and transcript import; cohorts use `MeasuresService.EpisodeCohort`.
- Receipt projections are bounded and explicitly report availability while the vrooli-events policy engine remains unavailable.
- Validation: focused API and CLI suites pass; the UI suite passes (95 files, 398 tests). Full Test Genie validation remains non-green because of pre-existing scenario maturity debt. Endpoint inventory generation is now restored through `api/cmd/gen-endpoints`.
- Follow-up hardening completed: episode cohorts now have a typed
  `MeasuresService.EpisodeCohort` RPC, `measures select-cohort` is reachable,
  receipt ownership is constrained to the episode time window, and imported
  runs pin a manifest-index snapshot and report historical ownership.
- The final typed-transport follow-up added Connect procedures for self-report
  spans, cross-scenario ledger disclosure, and transcript import. Test Genie
  run `20260730-071202-62ccbb38` confirmed endpoint/proto generation and
  removed the transient stale-UI-bundle finding; its overall FAIL remains
  inherited scenario-wide structure/security maturity debt.
- Final validation follow-up removed the Agent Manager direct-runner probe
  bypass by routing it through the registered runner adapter, and added the
  additive SQLite migration for legacy episode rows missing
  `failed_joined_calls`. Test Genie run `20260730-073048-3b83256b` confirms
  agent-conformance is clean; its remaining FAIL is the pre-existing
  structure-health profile debt.
| 2026-12-23 | opencode | partial | Managed browser default now carries the first-party extension allowlist and exact permissions from browserextension-go (`InHouseExtensions`), with explicit extensionPermissions propagation to Device Control; third-party and user Chrome extensions remain opt-in. |
