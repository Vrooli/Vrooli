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
vrooli scenario test notification-hub --phases structure,workflow
```

The server-owned suite rebuilds and validates the playbook registry. The tracked
`bas/registry.json` lets other agents see which files exist, which requirements
they validate, and what fixtures they depend on. Workflow Health discovers runnable cases in `bas/cases/`. Keep reusable steps in `flows/` and `actions/`.

For a changed existing case, iterate with `workflow-health validate start-selected
notification-hub --case-paths bas/cases/<path>.json --idempotency-key <source-attempt>`
and wait on the returned run with `workflow-health validate wait <run-id>`.
Reuse that receipt while its source remains unchanged; broaden at integration.
The validation owner waits for routed fixture contention and owns browser cleanup.

E4's anonymous fixtures use `/settings?view=all&vrooli_test_mode=1` for the
registered radio theme controls before returning to the journey under test. Keep
the fixture query and routed-test context. This precondition sets browser-local
appearance; it does not prove the separate public Preferences composition or
grant owner mutation authority. Linked answered asks are checked through the
registered `asks.question` and `asks.status` elements; no `pages.ask` container
is rendered by the current answered-ask view.

## Performance capture

Use a scenario-local observer flow with `metadata.labels.intent` set to
`performance`. A capture can navigate, wait and scroll. The selected UI
resolves `@selector/<key>`. Keep assertions in functional cases and require
isolation for scripted or mutating journeys.
