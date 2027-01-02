# Add a native device strategy

A strategy supplies one or more ways to interact with a target. A television can support directional keys without a screenshot. A display can supply frames without input. For a browser provider, begin with the [browser owner](../concepts/DOMAINS.md) instead.

## Decide what to implement

1. Identify the physical device and the exact surface this transport can reach. Check [identity](../concepts/DEVICE-MODEL.md) and [discovery](../concepts/DISCOVERY.md) before adding a second tile or a new ID.
2. Find the existing [operation](../../api/strategy/operations.go) and [execution interface](../../api/strategy/conformance_interfaces.go). Reuse them when the behavior matches. The adapter owns protocol details. The control service owns leases, authorization and audit.
3. Choose a deterministic fixture, a refusal case and an observable result on an approved target. The working [Cast](../../api/strategy/googlecast) and [Android](../../api/strategy/androidadb) packages illustrate separate transports.

## Declare capabilities

Implement the small [Strategy interface](../../api/strategy/contract.go). Return a stable `ID()`. Report actual host support, current prerequisites and recovery in `Describe(ctx)`. An unsupported host should return before probing tools. A missing prerequisite should identify the missing item and the next action.

If a probe can activate a device, implement `DescribeInventory(ctx)` for passive listing. Keep discovery free of input, pairing prompts, wake events and new shared sessions. Perform active preflight only inside the authorized operation. See [capabilities and proof](../internal/SEAMS.md#capabilities-and-proof).

## Implement the modality

Accept cancellation and use a bounded wait. Preserve the selected device identity, display, frame revision, region and scale through any coordinate conversion. Validate a restored connection against the original target. Release held buttons, timers and resources on cancellation or loss.

An accepted command describes delivery. When the task requires proof, use a fresh observation or a native state read. If a command times out after dispatch, preserve the uncertain outcome. Repeating an action like purchase confirmation can duplicate its effect.

For a new operation, add one authoritative definition and its executability check. Include the missing-method case in [interface conformance tests](../../api/strategy/conformance_interfaces_test.go). Regenerate the owned [step reference](../reference/capabilities.md#step-kinds-and-what-they-require) from `api/` and review the change.

```sh
UPDATE_NATIVE_OPERATIONS=1 go test ./strategy -run '^TestNativeOperationReference$' -count=1
```

## Register and verify

Wire the adapter through [DefaultWithEnvironment](../../api/strategy/registry/registry.go), injecting host prerequisites through the environment reader. Extend the [capability registry](../../api/internal/capabilities/registry.go) only if a service capability changes. Confirm an unsupported host still starts and displays an actionable status.

```sh
# From the scenario's api directory
go test ./strategy ./strategy/registry -run 'Test(Verify|ExecutableStepKinds|NativeOperationReference|ListDevicesReportsPerTargetCapabilityProfiles)'
device-control strategy verify "$strategy_id"
```

Run the adapter’s own tests too. Check [wire and UI consumers](../internal/TESTING.md) if their output changes. Record which verdict came from a fixture. A conformance result cannot certify a physical device.

## Prove the outcome

On an authorized disposable target, verify inventory, connection, one supported action, an independent observation, immediate release and reconnect. Confirm that another principal and a stale observation cannot trigger the action. Verify the owner’s original state was restored where applicable.

For capture, review [privacy](../concepts/REDACTION.md). For latency, measure [the visible result](../internal/PERFORMANCE.md) with the actual transport. Leave unsupported combinations explicit in the [issue register](../internal/PROBLEMS.md).
