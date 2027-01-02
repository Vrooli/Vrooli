# Browser workflows

Each case in `cases/experience/` opens its declared route, checks the page and its bound result region, then waits for loading to end. Match the region selector in `experience/pages/` exactly. A selector list alone cannot identify a specific region to Workflow Health.

The main pages require a ready inventory and activity feed. Advanced tools can legitimately have no records. Their checks reject a failed primary request and require a visible ready, empty or partial result. A cached response can skip the loading screen, so wait for loading to disappear without requiring a visible spinner first.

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
