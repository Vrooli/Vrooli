# Playwright Driver - Architectural Seams

This document defines the **architectural boundaries** (seams) within the playwright-driver package. A "seam" is a place where you can alter behavior without editing existing code - understanding these boundaries helps you know where to make changes.

> **Last Updated**: 2026-01-26 (Coverage-driven seam review for telemetry, injection, recording diagnostics, and input handling)

## Module Boundaries

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                          PLAYWRIGHT-DRIVER                                   │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                              │
│  ┌────────────────┐    ┌────────────────┐    ┌────────────────┐            │
│  │     PROTO      │    │    HANDLERS    │    │    OUTCOME     │            │
│  │  (Wire Format) │───▶│  (Execution)   │───▶│  (Results)     │            │
│  └────────┬───────┘    └───────┬────────┘    └────────────────┘            │
│           │                    │                     ▲                      │
│           │                    │                     │                      │
│           ▼                    ▼                     │                      │
│  ┌────────────────┐    ┌────────────────┐    ┌──────┴─────────┐            │
│  │   RECORDING    │    │    SESSION     │    │   TELEMETRY    │            │
│  │ (Capture/Play) │    │  (Lifecycle)   │    │  (Observability)│            │
│  └────────────────┘    └───────┬────────┘    └────────────────┘            │
│                                │                     ▲                      │
│           ┌────────────────────┴─────────────────────┤                      │
│           │                                          │                      │
│           ▼                                          │                      │
│  ┌────────────────┐    ┌────────────────┐    ┌──────┴─────────┐            │
│  │   EXECUTION    │    │     INFRA      │    │     UTILS      │            │
│  │  (Pipeline)    │    │(Infrastructure)│    │ (Cross-cutting)│            │
│  └────────────────┘    └────────────────┘    └────────────────┘            │
│                                                                              │
└─────────────────────────────────────────────────────────────────────────────┘
```

## Test Helper Boundary

**Location**: `tests/helpers/`

**Responsibility**: Test-only fakes and builders for deterministic unit tests.

The helper boundary is enforced by `tests/unit/boundaries/no-prod-testutil-imports.test.ts`; production files under `src/` must not import from `tests/helpers`.

| File | Seam | Use For |
|------|------|---------|
| `playwright-mocks.ts` | Browser object fakes | `Page`, `Browser`, `BrowserContext`, `Frame`, request/response, recording initializer mocks |
| `http-mocks.ts` | HTTP route harness | Incoming request body streams, response body capture, route assertions |
| `fetch-mocks.ts` | Fetch/API harness | Global fetch installation, JSON/text responses, request body/header inspection |
| `instruction-factory.ts` | Action/proto builders | Typed `HandlerInstruction` setup for handler tests |
| `test-config.ts` | Config fixture | Deterministic driver config with deep partial overrides |
| `index.ts` | Compatibility barrel | Existing test imports while helpers remain file-scoped by responsibility |

New helpers should be added only for recurring seams. One-off fakes stay local to the test file.

Current route-contract coverage uses this helper boundary for deterministic HTTP tests:

- `tests/unit/routes/recording-validation.test.ts` covers selector validation on a recording lease.
- `tests/unit/routes/recording-lifecycle.test.ts` covers recording status, idempotent stop, cleanup, and session phase reset behavior.

## Seam 1: Infrastructure Module (NEW)

**Location**: `src/infra/`

**Responsibility**: Cross-cutting infrastructure concerns that don't depend on domain logic

### Files and Their Boundaries

| File | Boundary | Can Change | Cannot Change |
|------|----------|------------|---------------|
| `index.ts` | Central exports | Re-exports | Public API surface |
| `routes/session-run.ts` | Lease operation receipts | Browser effect and HTTP response | Session lease, operation number and payload binding |
| `session-cleanup-registry.ts` | Session cleanup coordination | Registration logic | `SessionCleanupFn` signature |
| `operation-tracker.ts` | Handler operation deduplication | Tracker implementation | `OperationTracker` interface |
| `circuit-breaker.ts` | Failure isolation | Breaker logic | `CircuitBreaker` interface |

### Key Patterns

#### Session Cleanup Registry

The session cleanup registry creates a seam between session management and handler-specific cleanup:

```typescript
// In handlers - register cleanup at module load
registerSessionCleanup('my-handler-cache', (sessionId) => {
  myCache.clearSession(sessionId);
});

// In session manager - call cleanup without knowing handler details
await cleanupSession(sessionId);
```

**Benefits**:
- Session manager doesn't import handler modules directly
- Handlers own their cleanup logic
- Easy to add new cleanup operations

#### Operation Tracker

The operation tracker extracts the common pattern of tracking concurrent operations:

```typescript
// Create a tracker for your handler
const myTracker = createOperationTracker<HandlerResult>({
  name: 'my-handler',
  cacheResults: true,  // Optional: cache successful results
});

// In handler execute():
const inFlight = myTracker.getInFlight(sessionId, operationKey);
if (inFlight) return inFlight;  // Await pending operation

const cached = myTracker.getCached(sessionId, operationKey);
if (cached) return cached;  // Return cached result

const promise = doWork();
const cleanup = myTracker.trackInFlight(sessionId, operationKey, promise);
try {
  const result = await promise;
  myTracker.cacheResult(sessionId, operationKey, result);
  return result;
} finally {
  cleanup();
}
```

**Benefits**:
- Eliminates module-level global Maps in handlers
- Automatic session cleanup via registry integration
- Testable (create isolated instances for testing)

### Change Axes

1. **Adding a new infrastructure service**
   - Create new file in `infra/`
   - Export from `index.ts`
   - Register with cleanup registry if session-scoped

2. **Adding handler cleanup**
   - Call `registerSessionCleanup()` in handler module
   - No changes to session manager needed

## Instruction boundaries

| Owner | Test the contract at this point |
| --- | --- |
| [HTTP admission](../../src/routes/session-run.ts) | Lease, permission, operation sequence, duplicate, conflicting payload, stale target and cancellation. |
| [Registry](../../src/handlers/defaults.ts) | Every typed browser action resolves on a fresh router. A caller's timeout stays local to that execution. |
| [Executor](../../src/execution/instruction-executor.ts) | Selected document, handler result, optional telemetry and private input. |
| [Telemetry](../../src/telemetry/) | Bound bytes and exclude credential-bearing network metadata. Keep element counts, bounds and measured contact distinct. |
| [Receipt builder](../../src/outcome/outcome-builder.ts) | Typed assertions, conditions, failure classes, extracted data, raw screenshot bytes and operation identity. |
| [Receipt cache](../../src/session/instruction-receipts.ts) | Identical retries return identical bytes. Expired or conflicting operations cannot repeat an effect. |
| [Go decoder](../../../api/browser/automation/driver/outcome.go) | Reject malformed, oversized or mismatched receipts. Confirm consumption through real execution and agent clients. |

Use the [private contract](../API.md) for wire details and
[implementation guide](../EXTENDING.md) for handler and evidence changes.

## Recording and session boundaries

The [recording owner](../../src/recording/README.md) captures typed
entries and acknowledges durable writes. The workflow owner authorizes
execution of reviewed actions. Keep live selection, capture and read-only
review separate from commands with browser effects.

The [session manager](../../src/session/manager.ts) owns lease transitions.
Context setup, frame caches, recording callbacks and evidence finalization
must stay on that generation. Exercise a revoked or released lease on the
same test target, including when a previous action remains in flight.
Use the [real owner test](../../../api/browser/automation/driver/outcome_integration_test.go)
or [standalone fixtures](../../README.md#run-targeted-checks) for a
cross-process contract check.

## Testing Boundaries

Driver test-only infrastructure lives under `tests/` and must not be imported
by production modules under `src/`; `tests/unit/boundaries/no-prod-testutil-imports.test.ts`
enforces that boundary. Jest also loads `tests/setup/silent-logger.ts`, which
installs the no-op driver logger and suppresses routine console output unless
`DEVICE_CONTROL_BROWSER_JEST_VERBOSE_LOGS=1` is set for a debugging run.

| Module | Test Type | Location |
|--------|-----------|----------|
| Infra | Unit | `tests/unit/infra/` |
| Execution | Unit | `tests/unit/execution/` |
| Telemetry | Unit | `tests/unit/telemetry/` |
| Proto | Unit | `tests/unit/proto/` |
| Handlers | Integration | `tests/integration/handlers/` |
| Recording | Unit + Integration | `tests/unit/recording/` |
| Outcome | Unit | `tests/unit/outcome/` |
| Session | Integration | `tests/integration/session/` |

## Evolution Guidelines

## Seam: Service Worker Control (CDP Boundary)

**Location**: `src/service-worker/controller.ts`

**Responsibility**: Thin adapter over the Chrome DevTools Protocol ServiceWorker domain.

**Why it matters**:
- The controller owns all CDP-specific behavior (event wiring, unregistering, stopping workers)
- Callers should treat it as a **CDP boundary** and avoid reaching into CDP session internals
- Tests should mock `getCachedCDPSession()` rather than reimplement CDP details

**Change axis**:
- Allow additive monitoring logic (new events or metadata) without changing callers
- Avoid changing public methods (`enable`, `disable`, `unregister`, `unregisterAll`, `setupBlockingForContext`) without coordinating with handlers

### Safe Changes (Won't Break Other Code)

- Adding new handler files
- Adding new param extractors
- Adding new action type mappings
- Adding new error codes
- Internal refactoring within a module
- Adding new cleanup registrations
- Adding new operation trackers
- Adding new telemetry collectors (via orchestrator)
- Adding optional fields to `HandlerContext`

### Dangerous Changes (May Break Other Code)

- Modifying `HandlerResult` interface
- Modifying `TimelineEntry` structure
- Renaming exported functions
- Changing handler registration pattern
- Modifying the `ACTION_TYPE_MAP` key format
- Changing `OperationTracker` interface
- Changing `SessionCleanupFn` signature
- Modifying `StepTelemetry` interface (affects execution pipeline)
- Changing required fields in `HandlerContext`

### Requires Coordination

- Wire format changes (Go API must change first)
- New instruction types (proto schema + param extractor + handler)
- Recording format changes (affects UI and API)
- Execution pipeline changes (affects all instruction execution)
