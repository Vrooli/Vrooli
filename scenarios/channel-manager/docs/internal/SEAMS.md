# Seams — Channel Manager

## Accepted Marketing I16 scope — 2026-10-04

Full owner approval Sentinel_7062584135208191865fc82f43a4ded8 at 20:54 UTC governs the added canonical PRD/requirements targets. See ../../../content-desk/docs/internal/goal/GOAL.md and its exact materials. This is desired contract reconciliation; no new implementation, live qualification or activation is claimed. Existing implementation inventories and historical decisions below remain historical evidence where superseded.

Required new targets own exact immutable package/actor/destination/window admission, final eligibility/cadence/consent/asset reservation, stable ordered-item/attempt identity, uncertain/partial/cancellation reconciliation and versioned observation corrections. Immediate release plus unrelated enqueue is insufficient. Keep manual, provider-held/scheduled and verified outcomes distinct; unsupported provider controls remain explicit. No Marketing-private release or metrics implementation replaces this owner.


## Service contracts

Use [the generated release contract](../../../../packages/proto/schemas/channel-manager/v1/channelmanager/channel_manager.proto) for cross-scenario RPCs. The [browser interface](../reference/api-endpoints.md) covers the workspace, results, settings and assistance. Keep the real [workflow transitions](../concepts/FLOWS.md) under test. Substitute a remote owner or a clock at its boundary.

## Current seams

### Content Desk delivery client

| | |
|---|---|
| **Seam** | Delivery of completed release outcomes and metric samples to Content Desk. |
| **Interface** | `api/integrations/contentdesk/client.go::Deliverer`; generated `ArtifactsService.RecordReleaseOutcome` and `LedgerService.IngestMetricSample` Connect clients. |
| **Production wiring** | `handlers/channelmanager/module.go::Module` constructs `contentdesk.NewClient()`. The client resolves Content Desk per request through `api-core/discovery`, uses a bounded timeout, and retries only safe availability/deadline failures. |
| **Test fake** | `handlers/channelmanager/module_test.go::deliveryStub`; `integrations/contentdesk/client_test.go` mounts generated Content Desk handlers and verifies both wire calls. |
| **Why it exists** | Channel Manager owns the durable release/metric outbox. It marks a receipt delivered or a metric acknowledged only after Content Desk accepts its idempotent inbound record; failed delivery stays pending and visible for retry. |

### Device Control and credential-authority execution handoff

| | |
|---|---|
| **Seam** | Optional browser dispatch and credential retrieval; neither is used by the P0 manual executor. |
| **Interface** | Channel Manager implements `BrowserDispatch` and `BrowserInspector` through Device Control’s generated `WorkflowsService.ExecuteWorkflow`, `ExecutionsService.GetExecution` and `ExecutionsService.GetExecutionReplayPackage` Connect contracts. Device Control resolves credentials. Channel Manager retains only an opaque authority reference. |
| **Production wiring** | `integrations/browser.Client` connects only to the private Device Control socket. It sends the same identity-bound profile for `session_profile_id` and `save_session_profile_id`. The `ACTION_ID` variable carries the durable queue action ID. Review returns the status and safe evidence identifiers. Channel Manager's scenario-owned declaration supplies permitted profile keys, while its runtime assignment alone holds the opaque browser profile/workflow references. |
| **Test fake** | `internal/channelmanager.fakeBrowser` and `handlers/channelmanager.inspectingBrowserStub` supply synthetic execution IDs/status/artifact IDs. They make no platform request and supply no credential. |
| **Operator shape** | Create a Device Control protected session profile for exactly one sanctioned identity, then choose a profile key from `.vrooli/device-control/consumer-declaration.json`. Assign its opaque browser profile ID and approved workflow UUID only after D-009. Device Control owns cookies and browser state in protected storage. Only verified operators can assign profiles, dispatch due actions or review execution identifiers. |
| **Why it exists** | Separates a human-authorized platform login and secret read from deterministic queue policy. A dispatch, review, or credential error cannot mark an action complete; only the operator's completion evidence does that. |

### Clock

| | |
|---|---|
| **Seam** | Wall-clock time |
| **Interface** | `github.com/vrooli/api-core/schedule::Clock` (`Now() time.Time`, timer methods). |
| **Production wiring** | `main.go` constructs one `schedule.System()` and passes it to `server.Deps`, `channelmanager.NewWithClock`, and `handlers/channelmanager.ModuleWithClock`. |
| **Test fake** | `internal/testutil/mocks::FakeClock` (`Now`, `Advance`, `SetNow`) for middleware; `api-core/scheduletest::FakeClock` via `NewWithClock` and `moduleWithClock` for service and handler timestamps. |
| **Why it exists** | Middleware computes request-duration log lines from two `Now()` calls. Channel Manager handlers stamp admissions, completions, observations and snapshots, check verified-principal expiry, and the service records its own lifecycle timestamps. Direct `time.Now()` made these production decisions non-deterministic in tests. Injecting the shared `schedule.Clock` lets tests assert exact timestamps. See `internal/middleware/logging_test.go::TestLoggingMiddleware_LogsDuration` and `handlers/channelmanager/module_test.go::TestEligibilityAndReleaseOverConnect`. |

### Workspace, settings and assistance

| Boundary | Production dependency | Test strategy |
| --- | --- | --- |
| Conditional writes | Routed SQLite executor in `api/internal/channelmanager/sqlite.go` | Exercise real SQLite conflicts, process reopen and invalid requests in [workspace tests](../../api/handlers/channelmanager/workspace_test.go). |
| Media and captions | Asset Studio and Content Desk clients | Substitute search and resolution at the [composer handler](../../api/handlers/channelmanager/composer_test.go). |
| Agent tasks and execution reads | Generated Agent Manager and Device Control clients on local sockets | Exercise exact replay, failed authorization and untrusted readings in [assistance tests](../../api/handlers/assistance/module_test.go). |
| Business account, notification rules and discovery | Settings handler with verified session, resolver and bounded HTTP client | Assert account isolation, receipt verification and scoped preferences in [settings tests](../../api/handlers/settings/module_test.go). |

## UI-side seams

Use [request.js](../../ui/src/v7/request.js) for browser requests. Stub this module in component tests. Exercise ordered writes against both successful and failed responses. Use the actual [writer](../../ui/src/v7/workspace.js) in tests of persistence order.

## Adding a new seam

Introduce a substitute at an actual external operation. Keep caller identity, deadlines, error recovery and response validation in the exercised path. Test the smallest credible failure, such as an owner returning the previous payer’s receipt.

## API contract manifest

Update the owning handler descriptors and [registry](../../api/internal/modules/registry.go), then run `make endpoints`. Preserve explicit reasons for omitted CLI bindings.

## Cross-references

[Testing](TESTING.md) · [Integration owners](../concepts/INTEGRATIONS.md)
