# Device Control experience

[The index](index.json) describes the five primary destinations, Settings and two operator journeys. Live includes the connected list and the session reached by choosing a device. Library includes draft editing and review. Runs includes individual receipts.

Each page declares URL states the application can open directly. An inventory supplied by the host determines whether setup, access guidance or connected devices appear. Selection, pairing, approval, action capture and repair are interactive checks with explicit manual claims. Their starting conditions belong to the journey or an isolated test fixture.

## Maintaining a route

1. Update the component, its binding in [the selector registry](../ui/src/consts/selectors.ts) and the corresponding page description. Use the displayed role and name where applicable.
2. Run `pnpm selector:manifest` in `ui`. Keep [route cases](../bas/cases/experience-spec/) in sync with active pages.
3. From the scenario directory, run `experience-manager spec list device-control --check --path "$PWD"` for a source-only check and `test-genie registry build` to refresh the case index.
4. For interaction changes, exercise the affected [journey](journeys/) with a disposable target. Check results against the receiving fixture. Never put one-time links, credentials or private screenshots in a page contract.

See [the design guide](../DESIGN.md) for privacy boundaries, recovery and responsive behavior.
