# Device Control Automation

Store automation workflows here. Keep it short:

- `cases/<operational-target>/<surface>/` mirrors operational targets (rename folders as needed).
- `flows/` contains multi-surface user flows.
- `actions/` hosts fixtures referenced via `@fixture/<slug>`.
- `seeds/` includes optional setup scripts when deterministic data is required.

Each workflow JSON must include:

```json
{
  "metadata": {
    "description": "What the workflow validates",
    "requirement": "REQ-ID",
    "version": 1
  }
}
```

Reference selectors via `@selector/<key>` from `ui/src/consts/selectors.ts`. After adding or moving a workflow, run from the scenario directory:

```bash
test-genie registry build
```

This regenerates `bas/registry.json`, which is tracked so other agents can see which files exist, which requirements they validate, and what fixtures they depend on. Workflow Health discovers runnable cases in `bas/cases/`. Keep reusable steps in `flows/` and `actions/`.

## Performance capture

Use a scenario-local observer flow with `metadata.labels.intent` set to
`performance`. A capture can navigate, wait and scroll. The selected UI
resolves `@selector/<key>`. Keep assertions in functional cases and require
isolation for scripted or mutating journeys.
