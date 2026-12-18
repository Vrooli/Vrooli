# Where to test Device Control

Start with the [owner of the behavior](../concepts/DOMAINS.md). Put a test at the first place where substituting a dependency changes what the user can observe. A passing fake proves the caller’s policy. A real adapter needs its own fixture.

## Boundaries

| Decision | Exercise | Replace in the test | Verify with the consumer |
| --- | --- | --- | --- |
| Who is acting | [Local operator](../../api/internal/operator/local.go) and [browser ingress](../../api/browser/ingress.go) | Request origin, principal, grant lifetime | A fresh local tab opens immediately. Delegated requests preserve identity. A cross-site request never becomes the operator. |
| Which surface is available | [Inventory](../../api/internal/surfaces/inventory.go) and [presence](../../api/internal/control/presence.go) | Capability probes and saved device observations | Reopening shows available targets without a scan. A new address requires verified device identity. |
| Who may act now | [Agent broker](../../api/browser/automation/agentaccess) or [native control](../../api/internal/control) | Dedicated disposable browser, simulated display or transport | Ownership transfer cancels pending input. Stale approvals and unrelated sessions fail. |
| What input means | [Managed driver](../../playwright-driver), [extension](../../extension) and [native strategies](../../api/strategy) | Deterministic application and non-sensitive fields | The application sees the expected input once. A moved or disabled target causes a safe outcome. |
| What is visible | [Browser capture](../../api/internal/surfaces/browser_capture.go), [desktop viewer](../../api/internal/control/desktop_viewer.go) and [live viewer](../../ui/src/live) | Encoded frames, disconnects, display revisions and viewer speed | A slow viewer skips obsolete frames. Lock and revocation clear the view. Only actions tied to a current display are accepted. |
| What is retained | [Recordings](../../api/internal/surfaces/recordings.go) and [Workbench](../../api/internal/workbench) | Fresh store, interrupted run and missing artifacts | Verify order, private values, explicit parameters, failure evidence and redaction before export. |
| What may run again | [Jobs](../../api/internal/workbench/jobs.go) and [check policy](../../api/internal/workbench/check_policy.go) | Clock, reviewed target, available evaluators and effect boundary | A stale revision, missing required check or lost authority cannot pass silently. A failed test and a delivery failure have distinct receipts. |
| What a buyer receives | [Admission](../../api/internal/verification/module.go), [worker](../../api/internal/verification/worker.go) and [store](../../api/internal/verification/store.go) | Test-only settlement, isolated fixture and expired evidence | An interrupted response does not duplicate the order or job. Another buyer cannot read the report. |

## Capabilities and proof

The [strategy contract](../../api/strategy/contract.go) requires stable identity and a declaration. Listing may call `DescribeInventory` when an adapter offers a passive path. `Describe` can check prerequisites. [Conformance](../../api/strategy/conformance.go) compares declarations with the implemented execution interfaces. [Selection](../../api/internal/control/inventory.go) further limits steps to the serving host. [Placement](../concepts/PLACEMENT.md) decides which machine can host the adapter at all: a declared substrate requirement resolved against a local and fleet inventory.

For example, an Android TV transport can declare navigation. Even with a suitable method present, a particular television may be offline. Verify an approved reversible action on that exact target and observe its effect independently. Keep command acceptance, transport availability and observed outcome separate in the report.

## A new adapter

Keep request authorization and release in the existing owner. Let an adapter describe supported modalities and probe those available on the specific target. Supply a deterministic conformance case, a refusal case and a receipt from the strongest environment available. Document anything left unverified. Follow the [strategy guide](../guides/adding-a-strategy.md) and [integration boundaries](../concepts/INTEGRATIONS.md).

## Contracts

The [module list](../../api/internal/modules/registry.go) composes the endpoint descriptors. The [browser list](../../api/internal/modules/browser.go) reads protocol descriptors without starting a driver or opening a personal workspace. Check the [generated catalog](../../.vrooli/endpoints.json) and [CLI manifest](../../cli/manifest.json) when the wire surface changes. See the [API procedure](../reference/api-endpoints.md#adding-a-new-endpoint).

For storage, reopen a private copy with [the actual startup sequence](../reference/configuration.md#schema-bootstrap). For UI work, exercise loading, empty, refused and recovered states through [Studio](../concepts/UI-ARCHITECTURE.md). Never exercise a retry against an irreversible operation on live data.

## Choosing proof

Trace a [user journey](../concepts/FLOWS.md). Use the [architecture](../concepts/ARCHITECTURE.md) to trace the path and [testing guide](TESTING.md) for focused commands. The [performance procedure](PERFORMANCE.md) separates interaction time from the time a changed frame reaches the viewer. Keep [unconfirmed claims](PROBLEMS.md) open until the consumer observes the promised outcome.
