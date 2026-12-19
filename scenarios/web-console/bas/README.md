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

## Desktop evidence authoring rules

- A case that needs a terminal session MUST compose `actions/open-workspace.json`
  followed by `actions/ensure-session.json`. The shared action owns the empty
  workspace transition; individual cases must not duplicate session probing.
- The workspace always uses its sidebar navigation. Select sessions through
  `[data-testid^="sidebar-session-"]`.
- Prefer `[data-testid="terminal-pane"]` for pane assertions. The
  `terminal-pane-container` selector is a stable focus target inside the active
  sidebar pane.
- Do not inline session-probing JavaScript expressions in a case. Put reusable
  behavior in an action or selector so it has one owner and one repair point.
- Provider-owned desktop evidence proves only the selected case against the
  selected packaged artifact, target, and profile. It does not by itself prove
  every Web Console capability, offline support, signing, or release authority.
- Each case must establish its own preconditions. Cases that create sessions
  must use `capture-session-baseline` and `teardown-test-sessions`.
