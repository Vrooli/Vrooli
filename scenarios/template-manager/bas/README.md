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

Refresh `bas/registry.json` with the current Test Genie registry command. The
registry is tracked so other agents can see which files exist, which
requirements they validate, and what fixtures they depend on. Workflow Health discovers runnable cases in `bas/cases/`. Keep reusable steps in `flows/` and `actions/`.

## Performance capture

Use a scenario-local observer flow with `metadata.labels.intent` set to
`performance`. A capture can navigate, wait and scroll. The selected UI
resolves `@selector/<key>`. Keep assertions in functional cases and require
isolation for scripted or mutating journeys.
