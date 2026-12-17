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

Reference selectors via `@selector/<key>` from `ui/src/consts/selectors.ts`. After adding or moving a workflow, inspect the registry from the scenario directory:

```bash
test-genie registry
```

The tracked `bas/registry.json` records which files exist, which requirements they validate, and what fixtures they depend on.
