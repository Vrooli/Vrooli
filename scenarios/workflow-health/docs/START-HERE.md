# Working on Workflow Health

Use the [quickstart](QUICKSTART.md) for a local check. For a reported failure, record the scenario and instance, source path, validation run ID, browser execution ID and first failed assertion when available.

## Ownership

| Change | Owner |
|---|---|
| Authored cases, selectors, flows, actions and seeds | Target scenario under `bas/` |
| Source identity, bounded reads, V2 decoding and observer classification | [Shared workflow reader](../../../packages/api-core/workflows/) |
| Static findings and remediation policy | [Validation](../api/internal/validation/) |
| Durable run lifecycle, case preflight and evidence | [Run storage](../api/internal/validationrun/) and [execution](../api/internal/execution/) |
| Browser navigation, typed actions, execution records and timelines | [Device Control browser](../../device-control/browser/) |
| Registry generation, phase orchestration and seed authority | [Test Genie](../../test-genie/) |

## Reviewed observer suites

The Device Control Workbench submits reviewed suites to Workflow Health's local owner socket through `StartSelectedValidationRun`. The request carries `capability_subset = ["workflow.observer"]`, the exact target instance and a `browser_case_selector` with one to eight distinct case paths and an `observer_digest`. Compute the digest with [ObserverSelectionDigest](../../../packages/api-core/workflows/selection.go) from the catalog under review. It binds the scenario, ordered paths and source bytes. The capability makes older providers reject a request they cannot verify.

Every selected case must be a standalone observer. The owner checks the review before admission, again when work starts, and compares the source bytes immediately before each dispatch. A changed case receives no browser execution. A suite with missing proof cannot pass. A new review needs a new idempotency key. Retrying a matching key retrieves the original receipt even if files later changed.

Use the same private connection to retrieve, wait for or cancel the run. A reviewed selection cannot supply credentials, initial data, environment overrides, desktop bindings, seeds or write access.

## Verify a change

Start with the failing contract and a small fixture. When changing a shared reader, verify that a persisted envelope and a bare graph decode to the same definition. Include refusals for malformed parameters and mutation hidden behind an observer label.

For execution changes, cover admission, the first failed action and retrieval of the matching evidence after a disconnected wait. Use the provider's wait operation to collect terminal results. A retry with the original key must preserve run identity.

See [domains](concepts/DOMAINS.md), [flows](concepts/FLOWS.md) and the [CLI reference](reference/cli-commands.md) for the relevant owner interfaces.
