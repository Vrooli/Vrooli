# test-genie seam registry

Seams declared in `scenarios/test-genie/api/internal/`. Drift is gated by
`// seam:` tags; if you add a new tag, add a row here. The reconciliation is
enforced automatically by `internal/seamregistry/seam_registry_test.go`, which
walks every `// seam:` tag in the codebase and fails the build if its name is
not documented below.

## Runnability gate

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| `Resolver` | `orchestrator/runnability/runnability.go` (`Resolver` interface) | `runnability.StandardResolver` (`orchestrator/runnability/resolver.go`) | `mocks.FakeResolver` (`orchestrator/runnability/mocks/resolver.go`) | The single per-phase RUN/RUN_DEGRADED/SKIP decision: `PhaseCapabilities × RunContext → Verdict`. Absorbs the old `runtimeNeeds` switch, the `EnsureRunning` self-clobber, the playbooks routed-vs-fallback `PathDecision`, and the requirements skip vocabulary. Pure; exhaustively unit-tested. |

## Phase execution

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| `DelegatedClient` | `orchestrator/phases/phase_validationprovider.go` (`DelegatedClient` type) | Default client calls `ScenarioValidationService` | Validation-provider tests inject fake clients through catalog specs | Keeps delegated phases on the same provider result, finding, summary, and pointer-writing path while preserving a narrow test seam. |
| `MergePresets` | `orchestrator/phases/presets.go` (`MergePresets`) | Orchestrator `loadPresets` supplies file/testing.json/default preset maps and the available-phase set | `TestMergePresetsPrecedenceAndFiltering` pins replacement, deletion, filtering, and default fill behavior | Keeps preset precedence beside the catalog-owned preset declarations so selection does not carry a second preset policy. |

## UI smoke (BAS workflow capture)

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| `WorkflowClient` | `browsercapture/browsercapture.go` (`WorkflowClient` interface) | `browsercapture.NewLiveClient` wrapping `execution.NewClientWithConfig` (Connect-RPC over BAS `apiconnect`) | `browsercapture.FakeWorkflowClient` (`browsercapture/fake.go`) returning a canned `execution.ParsedTimeline` | The BAS workflow-engine capture seam for UI-health runtime capture. Tests exercise the capture/verdict mapping without a live engine. |
| `FakeWorkflowClient` | `browsercapture/fake.go` | (test-only) | itself | Test wiring for `WorkflowClient`; records the executed workflow definition and returns a canned timeline / errors. |
| `CaptureClient` | `browsercapture/capture.go` (`CaptureClient` interface) | `browsercapture.NewLiveCaptureClient` (BAS `CaptureService` sharing the workflow client's connection via `execution.HTTPClient.CaptureServiceClient`) | `browsercapture.FakeCaptureClient` (`browsercapture/capture_fake.go`) returning canned `CaptureResponse`s | The BAS single-location capture seam for the all-pages visual capture (one `Capture` per discovered page). Reuses the ONE BAS connection — no second client. Plain multi-page screenshots only (no host-iframe handshake — that stays on `WorkflowClient`). |
| `FakeCaptureClient` | `browsercapture/capture_fake.go` | (test-only) | itself | Test wiring for `CaptureClient`; records every request and returns canned/per-URL responses, so the all-pages loop + cost guard run without a live engine. |
| `FileReader` (page discovery) | `pagediscovery/pagediscovery.go` (`FileReader` interface) | `pagediscovery.OSFileReader` (`os.ReadFile` of `.vrooli/lighthouse.json`) | `pagediscovery.FakeFileReader` (`pagediscovery/fake.go`) mapping path→bytes | The page-discovery filesystem seam. test-genie's single source of truth for the scenario page set (`lighthouse`/`fallback`/`explicit`), consumed by the smoke all-pages capture. Tests supply page configs without touching disk. |
| `FakeFileReader` | `pagediscovery/fake.go` | (test-only) | itself | Test wiring for the page-discovery `FileReader` seam. |
| timeline → evidence mapping | `playbooks/execution/evidence_adapter.go` (`ConsoleEntries`, `NetworkFailures`, `ToEvidence`) | pure functions over `execution.ParsedTimeline` → `evidence.Evidence` | unit-tested in `evidence_adapter_test.go` (canned timelines + golden happy fixture) | Compatibility adapter for historical BAS timeline artifacts and shared diagnostics. New workflow phase findings come from workflow-health. |
| Visual-health provider | ui-health `VisualHealthService` (`AnalyzeArtifacts`, `CompareArtifacts`, `ListRules`) | ui-health owns generic visual judgment: pixel blankness, DOM blankness, and neutral visual deltas. Test Genie supplies run artifact handles/bytes only. | ui-health `internal/visualhealth` tests cover synthetic screenshots/DOM; Test Genie `compare_visuals_test.go` injects a fake ui-health comparer to verify delegation. | **Observability:** ui-health is the single visual-health authority. Test Genie records and enumerates run artifacts; BAS captures browser artifacts; neither reimplements visual judgment. Thresholds are the `UI_HEALTH_VISUAL_*` levers (see ui-health configuration/reference). |
| Visual comparison RPC | `internal/app/runs/service.go` (`CompareRunVisuals`) delegating to ui-health | Per-page comparison of two runs' captures → neutral deltas (`identical`/`changed`/`added`/`removed` + changed fraction) returned by ui-health. | `compare_visuals_test.go` against `t.TempDir()` with a fake ui-health comparer. | **Observability:** this is a Test Genie run convenience endpoint only. git-control-tower can consume the deltas, but ui-health owns the comparison math and thresholds. |

## Eligibility

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| `eligibility.FetchRegisteredRules` | `eligibility/path_decision.go` | `GET /api/v1/rules` via `RequestJSON` | tests override to return a canned `map[string]struct{}` | Used by `AssertRulesObserved` to verify the routing rules are registered + enabled in the auditor. |
| `eligibility.Checker.Invalidate` | `eligibility/router.go` | per-scenario cache eviction | unit-tested in `path_decision_test.go` | Lets routing eligibility tests and handlers pick up code fixes in the same test-genie process. |

## Run history & diagnostics

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| Run index + terminal snapshot | `internal/shared/runs/index.go` (`Index`, `TerminalSnapshot`) | Compact `coverage/runs.index.json` plus one schema-versioned atomic terminal snapshot per run. Terminal wait, show, restart hydration, history, and downstream projections share that snapshot; legacy/corrupt records carry explicit degradation. | `index_test.go`, run-manager restart/finalization tests, and RunsService parity tests use `t.TempDir()` storage. | Keeps enumeration compact while preserving complete terminal phase status/duration and one canonical durable truth after in-memory retirement. |
| Evidence retention lifecycle | `internal/shared/runs/retention.go` (`RetentionService`, `DetailStore`, `DeletedRunHistoryStore`) and `internal/execution/repository.go` | Post-SQLite-persistence collector applies count/age/size policy to complete run artifacts, logs, and compact execution rows under one indexed SQLite deletion journal. Legacy JSON pointers migrate idempotently. Active owner-scoped `PinLease`s protect a run until expiry. | `retention_test.go`, indexed retention integration tests, and execution repository tests. | Bounds durable evidence and history reads without stale index-pin bypasses; a keyset page reads bounded rows, and interrupted filesystem/database deletion converges on the next lifecycle operation. |
| Compact execution timing history | `internal/execution/phase_history.go`; `internal/execution/stage_history.go` | Transactional `suite_executions` header + `suite_execution_phases` rows for validation phases and sibling `suite_execution_stages` rows for preparation spans. Rich result data remains immutable run evidence. | `execution/repository_test.go` and aggregation tests against temporary SQLite. | Gives self-health and planning indexable bounded phase input while retaining provider-readiness and orchestration timing without misclassifying those spans as phases. |
| Post-listener advisory work | `internal/app/runtime/background.go` (`BackgroundCoordinator`) | The HTTP server invokes one once-only coordinator after binding its listener; self-health, the opt-in fleet scheduler, and Agent Manager initialization share its cancellation context. | `background_test.go`, health handler held-pool test, and self-health timeout observer test. | Keeps lifecycle serving independent of optional analytics and ensures shutdown cancels every advisory job. |
| Browser diagnostics | `internal/captureprofile/captureprofile.go` and `internal/orchestrator/suite_execution.go` | The suite resolves the capture profile and records diagnostics on the run. Workflow Health owns workflow execution through Device Control. | Capture profile and provider fixtures | Preserve the selected evidence depth without a browser endpoint in scenario test configuration. |
| RunsService RPC | `internal/app/runs/service.go` | Thin Connect-RPC wrapper over `internal/shared/runs.Index`; `scenariosRoot` resolves a slug → run index path. | `service_test.go` against `t.TempDir()`. | The HTTP surface the test-genie CLI and GCT baseline adapters consume. |
| UI RunsService client | `ui/src/api/runs.ts` | Generated `RunsService` descriptor and Connect client using `createScenarioConnectTransport`; self-health and artifact catalog readers return generated message types. | `ui/src/api/runs.test.ts` uses a router transport to verify generated request fields and response decoding. | Removes hand-written Connect procedure paths, JSON parsing, duplicate proto interfaces, and unsafe response casts from the UI boundary. |
| Run evidence catalog + opaque serving | `internal/shared/artifacts/catalog.go`; `RunsService.ListRunArtifacts` / `GetRunArtifact`; REST `GET /scenarios/{name}/runs/{runId}/artifacts/{artifactId}` in `internal/app/httpserver/run_artifact_handler.go` | Atomically persists a digest-verified, run-salted catalog of open artifact kinds. Metadata is path-free; byte access resolves only a run-scoped opaque ID and enforces containment, symlink rejection, content type, no-sniff, and active-content sandbox headers. Read-only legacy projections derive their timestamp from immutable artifact metadata, so unchanged historical bytes produce a stable digest. `ListRunVideos` remains compatibility-only and is not the GCT boundary. | Catalog, RunsService, and HTTP tests cover runtime registration, legacy discovery, unknown kinds, traversal, cross-run IDs, symlinks, missing bytes, and active content. `TestCopiedRunEvidenceRehearsal` optionally copies a real scenario's run index/artifacts/logs into `t.TempDir()`, repeats every terminal projection, resolves every opaque artifact, and proves the copied byte tree is unchanged. | Lets any consumer select stable evidence kinds across all producer phases without learning run filesystem layout or introducing a phase registry. |

## Durable run lifecycle (server-owned runs)

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| Run manager | `internal/runmanager/manager.go` (`Manager`, `ActiveRun`) | In-memory registry of in-flight runs keyed by runID, backed by the durable index, terminal snapshot, descriptor snapshot, and evidence catalog. Execution runs under a **server-lifetime** context, not the request, so a client disconnect never cancels the suite; startup hydrates terminal truth and resumes only lifecycle repair work. Before the first test phase, orchestrator progress events expose `preparing:planning`, `preparing:provider_readiness`, and `preparing:target_runtime`; those remain lifecycle `preparing` with a current stage and heartbeat. Provider readiness names each provider it checks and bounds both readiness and execution lease queueing (default two minutes); an elapsed wait becomes a provider-specific unavailable outcome with stage timing rather than unbounded preparation. A nonterminal index record without a live owner is terminalized as aborted on startup, `status`, `wait`, or `abort`; callers never receive an unprogressable running state. A preflight executor error is persisted as the terminal result's `failureReason` and returned by terminal wait status, even when no phase could start. | `manager_test.go` against `t.TempDir()` covers disconnect, multi-follower fan-out, abort/failure, terminal restart hydration, orphan recovery through status/wait/abort, preparation-stage visibility, preflight-error persistence, legacy/corrupt degradation, and idempotent finalization. Provider readiness tests cover bounded queue timeout, provider-specific diagnostics, separate probe budget, and cancellation-safe lease release. | Makes a run survive client cancellation, keeps terminal evidence available by one run ID after retirement or restart, and bounds provider preflight while preserving its useful readiness checks. |
| Event broadcaster | `internal/runmanager/broadcaster.go` | Fans compact `RunEvent`s to N subscribers and retains only a byte-and-event-bounded diagnostic tail. It never retains terminal result pointers; durable evidence owns terminal detail. | `broadcaster_test.go`, `manager_test.go`. | Lets `FollowRun` reattach safely without letting followers create unbounded run memory. |
| Execution evidence writer | `internal/executionevidence` (`Writer`, `Manifest`) | Writes size-limited immutable artifacts, digest-backed references, and the versioned run manifest. | `writer_test.go`; orchestrator findings-artifact test. | Establishes one canonical owner for detailed findings and rich evidence; projections retain only counts and references. |
| Run lifecycle RPC | `internal/app/runs/lifecycle.go` (`StartRun`/`FollowRun`/`WaitRun`/`AbortRun`/`GetRunStatus`) | Connect-RPC handlers over the run manager. Queued/running responses use live state; terminal `WaitRun` and `GetRun` use the same persisted snapshot projector, including the captured descriptor catalog and degraded metadata. | `lifecycle_test.go`, `service_test.go`, and CLI wait/show parity tests. | The owns-the-run control surface consumed by `vrooli scenario test` and `test-genie runs`; one blocking wait detaches safely and never determines execution outcome. |

For agent-initiated runs, the manager carries only the middleware-verified agent
credential pair in memory into the server-owned context. Downstream owners
reverify forwarded credentials when called, so expiry or revocation still
applies to queued and running work. Program Runtime's private agent bridge
currently carries the baseline identity, not supplemental operation proofs.
In-flight coalescing also
requires the same verified credential pair; absent or invalid credentials do
not coalesce with a verified caller. Credentials are not stored in run evidence,
and they are not recovered after a server restart. This does not provide a
human operator credential or authorize operations on its own.

Before any live historical-data migration, run the copy-first rehearsal from
`scenarios/test-genie/api`:

```text
TEST_GENIE_RUN_REHEARSAL_SOURCE=/path/to/scenarios/<scenario> \
  go test ./internal/app/runs -run TestCopiedRunEvidenceRehearsal -count=1 -v
```

The source is only copied. Production readers operate on the temporary copy,
and missing historical snapshots/catalogs remain explicit degraded/legacy
evidence rather than being backfilled or presented as canonical.

## Database handle

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| `Executor` | `internal/dbexec/dbexec.go` | `*database.RoutedDB` (wired in `app/runtime/bootstrap.go`) | `*sql.DB` fixture from `internal/testsqlite` | The narrow DB-execution seam every repository and the schema applier capture instead of a raw `*sql.DB`. Lets production route per-request to an installed test pool (the routed test-DB path) while tests keep plain `*sql.DB`; keeps test-genie clear of the `routed_database_handle_capture` rule and thus routed-eligible. |
| Lifecycle health connection | `internal/app/runtime/bootstrap.go` (`openHealthDatabase`) → `internal/app/httpserver/health_handlers.go` | Dedicated one-connection SQLite handle running bounded `PRAGMA schema_version`; normal work remains on the routed runtime pool | HTTP handler tests use the primary fallback; runtime tests open a temporary independent SQLite handle | Prevents advisory or normal runtime-pool contention from making lifecycle health queue behind Test Genie’s one runtime connection. |

## Background coordination

| Seam | Declaration | Production impl | Test double | Why |
|---|---|---|---|---|
| Serving-gated advisory startup | `runtime.Bootstrapped.StartBackground` → `httpserver.Dependencies.StartBackground` | HTTP server invokes it only after binding the listener, with a cancellable process context | App wiring tests provide a nil/no-op callback; sweeper tests use temporary repositories | Keeps self-health analytics outside dependency construction and prevents startup starvation of lifecycle health. |
| Per-sweep deadline | `selfhealthsnapshots.SweeperConfig.RunTimeout` | `RunLoop` creates one deadline context for each advisory build/persist attempt | `TestSweeperRunLoopBoundsAdvisoryBuild` blocks a fake builder until deadline | A stuck aggregation must be logged/deferred, never hold an advisory task indefinitely. |

## Related docs

- [`scenarios/test-genie/docs/reference/routed-test-db.md`](../reference/routed-test-db.md)
  — The canonical two-engine routed-storage contract and fail-closed gate.
- [`packages/api-core/docs/internal/SEAMS.md`](../../../../packages/api-core/docs/internal/SEAMS.md)
  — Substrate-level seams (`RoutedDB`, `Clock`, `TestModeMiddleware`,
  `devrouting.Register`).


## Suite replacement and lifecycle work

Test Genie supplies the shared API Core lifecycle provider with its manager-owned
Snapshot, Quiesce and Resume hooks. Quiesce closes new suite and preview admission
without canceling admitted preparation, queued work or running suites. Snapshot
covers admission tickets before registration, queued/running run identities,
previews and terminal finalization until each run's done channel closes. Queue
promotion and preview release preserve accounting. Inventory is bounded and
context-limited; missing, inconsistent or unavailable owner state refuses drain
instead of asserting zero. Resume reopens new admission under the retained fence.

The normal control-plane restart stages first, then owns the linked Prepare and
Drain generation before stop. A drain deadline leaves the existing executor
contexts intact. Shutdown cancellation is reached only after complete natural
quiescence; it is not used to manufacture a drained result. Workflow Health's
durable seed owner remains separate from nondurable suite work.

A serving image without these hooks proves HTTP ingress only. Its health route
does not inventory detached jobs, and the closed generic fence blocks ordinary
run/admission reads. Installing the source fix does not retroactively provide a
first-upgrade proof: a supported complete old-owner inventory under the linked
closed fence must be established before claiming that bootstrap is safe.

## Seed lifecycle boundary

Workflow Health owns workflow seed operations and restart recovery. Test Genie
has no seed service route, lifecycle CLI command, phase cycle, or recovery
implementation.
