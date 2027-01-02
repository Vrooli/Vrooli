# Extend the browser driver

Decide which owner needs the change. Page operations belong to the browser
handlers. Workflow branches, loops, variable assignment and nested flows
belong to the workflow compiler and executor. Recording observes actions
and proposes a draft for review.

## Add a browser instruction

1. Check the [action schema](../../../../packages/proto/schemas/browser-automation-studio/v1/actions/action.proto)
   for an existing typed parameter case. For schema changes, verify and
   regenerate the clients through the protobuf owner.
2. Use the typed parameters in [instruction accessors](../src/proto/instruction.ts).
   Put cross-cutting permission and scope checks before dispatch. Keep the
   same checks for steps that follow a tab or frame change.
3. Implement the [handler contract](../src/handlers/base.ts). Resolve the
   selected document at execution time. Derive deadlines per call. Return
   a native result with a classified failure on error.
4. Export the handler from [the handler module](../src/handlers/index.ts)
   and register it in [the factory](../src/handlers/defaults.ts). The
   supervised server and private test driver both construct their routes
   through this factory.
5. Verify dispatch and denial in the [registry tests](../tests/unit/handlers/registry.test.ts)
   and an isolated browser case. Check that a repeated request under
   the same lease and sequence has one page effect.

## Add a recording action

Start at the [page script](../src/recording/capture/browser-scripts/recording-script.js).
Define how the event maps to the generated action in
[action types](../src/recording/action-types.ts) and
[the converter](../src/proto/recording.ts). Record only the inputs the
reviewer can safely inspect. Include a stopped-recording and fresh-document
case in [timeline validation](../tests/integration/timeline-validation.test.ts).

For a selector change, edit [selector configuration](../src/recording/validation/selector-config.ts)
and the page script that uses it. Exercise unique, ambiguous and detached
targets. A selector check must stay on the correct session and document.
Review [delivery and generation ownership](../src/recording/README.md)
before changing callback or buffering behavior.

## Extend step evidence

Check the generated [step schema](../../../../packages/proto/schemas/browser-automation-studio/v1/execution/driver.proto)
before adding a field. Keep native bytes and typed values until
[receipt construction](../src/outcome/outcome-builder.ts). Update the
[Go decoder](../../api/browser/automation/driver/outcome.go) and the
corresponding domain consumer. Preserve the 32 MiB bound and verify
private-field omission. Keep diagnostics separate from extracted page data.

For the real browser round trip, follow the
[local checks](../README.md#run-targeted-checks). Tests should verify
observable page effects and receipt fields. A successfully parsed message
can still contain the wrong node, invocation, attempt or action.
