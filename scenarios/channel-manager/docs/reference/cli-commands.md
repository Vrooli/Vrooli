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
| `queue`, `complete` | Queue and record a non-publication action. Use the release commands for posts. |
| `observe` | Record an identity measurement. A change against a baseline can pause work. |
| `metric` | Record a post metric for a completed release. Reuse the original sample ID on retry. |
| `assign-automation`, `dispatch-browser` | Apply an approved profile and dispatch a due action only after [operator preflight](../operations/RUNBOOK.md#live-browser-execution-acceptance-operator-gated). |

## Publication and recovery

Use `channel-manager release <command> --help`. Inspect the chosen operation before acting. The following lookups send no publication.

```sh
channel-manager release eligibility --identity-id "$IDENTITY_ID" --lane launch --route manual --action publish --format-kind video --json
channel-manager release get --release-id "$RELEASE_ID" --json
```

| Command | Use |
| --- | --- |
| `eligibility` | Check one identity, lane, destination, format, action and route. A local attestation cannot establish a provider grant. |
| `activate` | Owner-only attestation or disconnect. Use a proof reference. Preserve the publisher's binding revision when changing it. |
| `preview`, `admit` | Prepare a saved workspace post, then reserve its exact reviewed digest and time with a stable key. Admission records an owner decision. |
| `get` | Read by release ID or the exact original idempotency key. |
| `begin`, `cancel` | Start one authorized handoff inside its window or cancel a reservation before it starts. |
| `report`, `reconcile` | Record an actual manual outcome, or look up independent evidence for the original attempt. |
| `deliver` | Redeliver a pending publication observation to Content Desk. |
| `recover-browser` | Recover the original Device Control execution reference by action ID without rerunning the workflow. |

## Output and recovery

Use `--json` for structured output where available. After an interruption, read the original release and timeline. Never repeat an uncertain send. A successful dispatch alone cannot tell you that a post appeared.

## Cross-references

[Implementation](../../cli/domains/channelmanager/register.go) · [Runbook](../operations/RUNBOOK.md) · [Configuration](configuration.md)
