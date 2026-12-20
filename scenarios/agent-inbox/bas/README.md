# Browser workflows

Keep scenario-owned browser checks and their fixtures here.

- `cases/<operational-target>/<surface>/` mirrors operational targets (rename folders as needed).
- `flows/` contains multi-surface user journeys.
- `actions/` hosts fixtures referenced via `@fixture/<slug>`.
- `seeds/` includes optional setup scripts when deterministic data is required.

## Directory Structure

```
bas/
├── cases/
│   ├── 01-inbox-list/
│   │   └── ui/
│   │       ├── chat-list-display.json      # [REQ:INBOX-LIST-001]
│   │       └── read-unread-toggle.json     # [REQ:INBOX-LIST-002,INBOX-LIST-003]
│   └── 02-chat-creation/
│       └── ui/
│           └── create-new-chat.json        # [REQ:BUBBLE-001]
├── flows/
│   └── basic-chat-flow.json                # Multi-requirement E2E flow
├── seeds/
├── actions/
└── registry.json
```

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
