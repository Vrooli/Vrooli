# Account operations from the CLI

## Read first

```sh
channel-manager status
channel-manager channel overview
```

Pass the identity ID from the overview as the positional argument to the timeline command. The CLI reports account policy and queue state. The campaign planner, conversations, results and business settings use the [browser API](api-endpoints.md).

## Commands

Run `channel-manager channel <command> --help` for the supported flags. The [CLI manifest](../../cli/manifest.json) lists command effects and bindings.

| Command | Use |
| --- | --- |
| `overview`, `timeline` | Inspect current work and redacted activity before acting. |
| `create`, `edit`, `retire` | Maintain identities. Use an opaque credential reference only. Retire to preserve history. |
| `start` | Start a declared warming program after its preconditions are met. |
| `queue`, `complete` | Schedule an action and record manual completion after checking the actual result. |
| `observe` | Record an identity measurement. A change against a baseline can pause work. |
| `metric` | Record a post metric for a completed release. Reuse the original sample ID on retry. |
| `assign-automation`, `dispatch-browser` | Apply an approved profile and dispatch a due action only after [operator preflight](../operations/RUNBOOK.md#live-browser-execution-acceptance-operator-gated). |

## Output and recovery

Use `--json` for structured output where available. Inspect an error before retrying a mutation. Read the timeline after an interrupted action and reconcile the original evidence. A successful dispatch alone cannot tell you that a post appeared.

## Cross-references

[Implementation](../../cli/domains/channelmanager/register.go) · [Runbook](../operations/RUNBOOK.md) · [Configuration](configuration.md)
