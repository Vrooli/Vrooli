# Browser workflows

Put validation cases in `bas/cases/` and reusable workflows in `bas/flows/` or `bas/actions/`. Test Genie delegates the workflow phase to Workflow Health. Workflow Health checks each case and its dependencies, owns isolation and selects cases for Device Control. Declare the execution mode on each case. Mutating cases require confirmation and routed isolation.

## Workflow Contract

Workflows must use **V2 proto-JSON format**. Legacy V1 format (with `node.type` + `node.data`) and steps format (with `steps[]` array) are rejected by preflight validation.

### Required Format (V2 Proto-JSON)

```json
{
  "metadata": {
    "name": "workflow-name",
    "execution_mode": "observer",
    "description": "What the workflow validates",
    "labels": {
      "reset": "none",
      "requirements_json": "[\"REQ-001\"]"
    }
  },
  "settings": {
    "viewport_width": 1440,
    "viewport_height": 900
  },
  "nodes": [
    {
      "id": "step-1",
      "action": {
        "type": "ACTION_TYPE_NAVIGATE",
        "navigate": {
          "destination_type": "NAVIGATE_DESTINATION_TYPE_SCENARIO",
          "scenario": "my-scenario",
          "scenario_path": "/",
          "wait_until": "NAVIGATE_WAIT_EVENT_NETWORKIDLE",
          "timeout_ms": 30000
        },
        "metadata": { "label": "Navigate to home" }
      }
    },
    {
      "id": "step-2",
      "action": {
        "type": "ACTION_TYPE_ASSERT",
        "assert": { "selector": "[data-testid=app-title]", "mode": "ASSERTION_MODE_VISIBLE" }
      }
    }
  ]
}
```

### Action Types

| Action Type | Description | Key Fields |
|------------|-------------|------------|
| `ACTION_TYPE_NAVIGATE` | Navigate to URL or scenario | `navigate.destination_type`, `navigate.scenario`, `navigate.url` |
| `ACTION_TYPE_CLICK` | Click an element | `click.selector` |
| `ACTION_TYPE_INPUT` | Type text into an element | `input.selector`, `input.text` |
| `ACTION_TYPE_WAIT` | Wait for an element state | `wait.selector`, `wait.state`, `wait.timeout_ms` |
| `ACTION_TYPE_ASSERT` | Assert element condition | `assert.selector`, `assert.mode`, `assert.expected_value` |
| `ACTION_TYPE_SUBFLOW` | Call another workflow | `subflow.workflow_path`, `subflow.params` |
| `ACTION_TYPE_HTTP_REQUEST` | Make HTTP request | `http_request.method`, `http_request.url` |
| `ACTION_TYPE_SHELL` | Execute shell command | `shell.command` |

### Common Enum Values

- **Navigate destination**: `NAVIGATE_DESTINATION_TYPE_URL`, `NAVIGATE_DESTINATION_TYPE_SCENARIO`
- **Wait events**: `NAVIGATE_WAIT_EVENT_NETWORKIDLE`, `NAVIGATE_WAIT_EVENT_LOAD`, `NAVIGATE_WAIT_EVENT_DOMCONTENTLOADED`
- **Wait states**: `WAIT_STATE_VISIBLE`, `WAIT_STATE_HIDDEN`, `WAIT_STATE_ATTACHED`
- **Assertion modes**: `ASSERTION_MODE_VISIBLE`, `ASSERTION_MODE_EXISTS`, `ASSERTION_MODE_TEXT_CONTAINS`, `ASSERTION_MODE_TEXT_EQUALS`
- **Edge types**: `WORKFLOW_EDGE_TYPE_SMOOTHSTEP`

### Runtime Context

Workflow Health supplies the scenario's `bas/` directory as the project root and passes the proven seed inputs when the selected case requires them. A simple ordered list can omit edges. For branches or loops, declare all transitions explicitly. See [Run a browser workflow](../docs/reference/workflow-runner.md).

After adding or moving a case under `bas/cases/`, regenerate the registry from the scenario directory:

```bash
test-genie registry build
```

This regenerates `bas/registry.json` (tracked), which test-genie uses to determine which `bas/cases/**` files to execute.

When every playbook declares the same `metadata.execution_mode`, the registry builder carries that mode into `bas/registry.json` automatically.

The registry builder prefers requirement refs declared in `requirements/**/*.json`, then falls back to `metadata.labels.requirements_json` for legacy workflow packs that have not yet linked those refs in the requirement registry.

If a scenario does not need custom seed setup, do not keep an empty `bas/seeds/` directory around. Omit the directory entirely until `seed.go` or `seed.sh` exists.

## Workflow ownership

Workflow Health owns workflow execution, seed setup, and restart recovery. Test
Genie consumes the delegated workflow phase and its artifacts; it does not
provision isolated databases or run seed scripts. See the [Workflow phase](../docs/phases/workflow/README.md)
for workflow-health ownership and the current validation contract.
