# Browser execution in Device Control

The Go API authorizes a run and owns durable state. Its private driver
operates the selected browser and returns a receipt for each admitted
instruction. The [HTTP contract](API.md) specifies the request, response
and retry rules.

## Dispatch

1. [The browser client](../../api/browser/automation/driver/client.go)
   sends an instruction on the current execution lease. A logical invocation
   keeps its identity across dispatch and recovery.
2. [The server](../src/server.ts) requires the
   [owner channel](../src/owner-channel.ts) and builds one
   [handler registry](../src/handlers/defaults.ts) per router. An isolated
   test fixture gets the same handlers as a supervised driver.
3. [The run route](../src/routes/session-run.ts) validates the instruction,
   session, scope and operation number. A retained matching request returns
   the original receipt. A different payload cannot take over that sequence.
4. [The executor](../src/execution/instruction-executor.ts) resolves the
   typed action, invokes its handler and finalizes telemetry. Handlers
   receive the active page, selected frame, configuration and deadline from
   that call. They must not cache a previous caller's budget or document.
5. [The outcome builder](../src/outcome/outcome-builder.ts) creates a
   generated `StepOutcome`. The run route serializes it once, retains the
   bytes and sends those bytes. [The decoder](../../api/browser/automation/driver/outcome.go)
   validates the identity and maps the generated message to the executor's
   domain result.

Control flow belongs to the workflow owner. The browser can return a
conditional result, including false. The workflow owner chooses the next
edge and handles loop, variable and subflow operations.

## Ownership

| Concern | Code | Responsibility |
| --- | --- | --- |
| Admission | [Session manager](../src/session/manager.ts) | Create, release, reuse or close the session. Recheck the execution and lease on each command. |
| Browser selection | [Provider](../src/session/browser-provider.ts) and [isolation rules](../src/session/browser-isolation.ts) | Choose an admitted browser and determine whether it needs its own process. |
| Context | [Context builder](../src/session/context-builder.ts) | Apply the requested viewport, device settings, storage and permissions. |
| Network | [Header scope](../src/session/header-scope.ts) | Keep routed headers on the approved origins, including redirected requests. |
| Interaction | [Handler context](../src/handlers/base.ts) and [active page](../src/session/active-page.ts) | Select the correct document and reject stale frame identities. |
| Recording | [Recording owner](../src/recording/README.md) | Keep explicit capture separate from workflow execution. |
| Streaming | [Frame streaming](../src/frame-streaming/) | Select capture strategy and manage connection lifecycle. Verify frame ownership again after awaiting capture. |
| Teardown | [Session teardown](../src/session/session-teardown.ts) and [artifact paths](../src/session/artifact-paths.ts) | Dispose resources and finish the authorized evidence for that run. |

## Network fixtures

An isolated workflow can intercept traffic on its selected page with
[`NetworkMockParams`](../../../../packages/proto/schemas/browser-automation-studio/v1/actions/action.proto).
[The session owner](../src/session/network-mocks.ts) retains the rules for
the current lease. Each page uses its own Chromium interception session.

- A plain string matches a literal URL substring. In a glob, `*` stays
  in one path segment, `**` crosses slashes and `?` matches a query
  separator. Use `**/api/items` for the same path on any HTTP origin.
- The newest matching rule wins. A method mismatch lets earlier rules
  and other browser handlers participate. Register a broad fallback
  before a specific fixture.
- `MOCK` returns a synthetic response. `BLOCK` prevents the request.
  `MODIFY_REQUEST` and `MODIFY_RESPONSE` work on the current top-level
  document's own origin. Open the intended page before registering them.
  Chromium retains its cookie policy and the driver blocks redirects
  on those modified requests. Reserved headers stay with the browser
  and the [header owner](../src/session/header-scope.ts).
- Repeating an identical rule has no effect. Clear a rule before
  replacing its data. `CLEAR` removes registrations with the exact pattern
  across the lease's pages. A method narrows the selection. `**/*`
  selects all patterns.
- One lease retains up to 64 rules and 5 MiB of fixture data. Reset
  and release cancel delayed replies and wait for outstanding changes.
  A browser with unfinished cleanup cannot enter the reuse pool.
  Clearing the last rule detaches the page's interceptor and restores
  ordinary caching and service worker behavior.

[Browser checks](../tests/integration/network-mocks.test.ts) exercise
scope and teardown. [The lease journey](../tests/journeys/J15.test.ts)
checks that reuse preserves storage and discards mock responses.

## Observation and recording

A screenshot, a timeline entry and an instruction receipt answer different
questions. A screenshot shows the page at capture time. An entry records
an action for review. A receipt describes the effect of a particular
dispatch, including observed geometry and any typed assertion or
condition. A presentation estimate must never become an observed contact.

See the [recording owner](../src/recording/README.md) for capture and
review. An approved workflow or promoted agent replay re-enters the
instruction path under its own authority.

## Verification

Start with the [targeted checks](../README.md#run-targeted-checks).
For contract changes, update both the generated-message producer and
consumer in the same release. Preserve the published storage and API
schemas unless their owners explicitly migrate them. The direct
[receipt test](../../api/browser/automation/driver/outcome_integration_test.go)
measures the HTTP body and confirms replay has the same digest and
only one page effect. It also verifies nested values, failure classification,
selector geometry and image dimensions.
