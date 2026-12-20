# Browser workflows

Keep scenario-owned browser checks and their fixtures here.

- `cases/<operational-target>/<surface>/` mirrors operational targets (rename folders as needed).
- `flows/` contains multi-surface user flows.
- `actions/` hosts fixtures referenced via `@fixture/<slug>`.
- `seeds/` includes optional setup scripts when deterministic data is required.

A read-only case can use this metadata.

```json
{
  "metadata": {
    "description": "What the workflow validates",
    "requirement": "REQ-ID",
    "version": "1",
    "execution_mode": "observer"
  }
}
```

Use `@selector/<key>` from the UI selector manifest. Run this command in the scenario directory after changing a case.

```bash
test-genie registry build
```

Workflow Health validates `bas/cases/` and Device Control runs the browser. Mutating cases need an isolated lease. See [the browser workflow guide](../../../docs/testing/BROWSER-WORKFLOWS.md).

## Mobile conformance

The delivery ramps read the case paths below directly. Keep the paths and
flow IDs stable. Test Genie links the cases to the [fixture requirements](../requirements/01-foundation/module.json).

| Case | Requirement | Setup and expected result |
| --- | --- | --- |
| [Conformance](cases/mobile/conformance-flow.json) | MOBILE-002 | In an isolated session, enter `android`, dismiss the keyboard and submit. The result must contain `DIORDNA`. |
| [Keyboard focus](cases/mobile/keyboard-visible-flow.json) | MOBILE-001 | Focus the fixture input in an isolated session. Scenario-to-Android checks native keyboard coverage in the resulting frame. |
| [Update preservation](cases/mobile/update-preservation-flow.json) | MOBILE-003 | Reopen the installed profile with `android` already saved. Verify the saved value before any new submission. A fresh profile should fail this check. |

## Performance capture

Use a scenario-local observer flow with `metadata.labels.intent` set to
`performance`. A capture can navigate, wait and scroll. The selected UI
resolves `@selector/<key>`. Keep assertions in functional cases and require
isolation for scripted or mutating journeys.
