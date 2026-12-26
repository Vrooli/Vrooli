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
test-genie eligibility check graphics-studio
```

Workflow Health validates `bas/cases/` and Device Control runs the browser. Mutating cases need an isolated lease. See [the browser workflow guide](../../../docs/testing/BROWSER-WORKFLOWS.md).

## Performance capture

Use a scenario-local observer flow with `metadata.labels.intent` set to
`performance`. A capture can navigate, wait and scroll. The selected UI
resolves `@selector/<key>`. Keep assertions in functional cases and require
isolation for scripted or mutating journeys.

## Customize Safely

Keep performance flows assertion-free and isolated from the functional
Playbooks suite. Use literal selectors for capture paths, review the trace
before setting a budget, and mark any flow that changes application state as
`mutating` so it cannot be executed as an observer check.

> **Rule:** NEVER bind a perf flow as a requirement `automation` validation —
> that would run it in the functional Playbooks pass/fail suite. Perf flows are
> continuous, out-of-band capture targets, not assertions.
