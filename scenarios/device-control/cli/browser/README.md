# Browser commands

The [Device Control CLI](../../docs/reference/cli-commands.md) owns installation, server discovery and actor identity. The commands here live under `device-control browser`. Open Studio in a local tab to watch or take over.

## Pick an entry point

| Goal | Command |
| --- | --- |
| See managed and shared capabilities | `device-control browser capabilities --help` |
| Open an isolated workspace | `device-control browser open --help` |
| Target the current page | `device-control browser observe --help` and `device-control browser act --help` |
| Follow console and network events | `device-control browser events --session <id> --modality console --modality network` |
| Run several related steps | `device-control browser sequence --help` |
| Look up an exact saved workflow | `device-control browser workflows --help` |
| Review a run and its evidence | `device-control browser executions --help` |
| Diagnose browser availability | `device-control browser observability status --depth quick` |

Use the same session reference until you deliberately switch surfaces. A personal tab requires the person's share. After any handoff, observe the current screen again before acting. Never replay a write on a timeout alone.

## Validate a workflow

Run the first command against a reviewed V2 definition. Supply the exact project identifier for project-scoped checks. Validation does not grant permission to perform the actions.

```sh
device-control browser workflows validate --flow-file "$FLOW" --json
```

For a disposable application and a reviewed test, the following command waits for the execution result. Omit `--parameters-file` for a definition with no inputs. Keep credentials out of the workflow, shell history and result.

```sh
device-control browser workflows execute-adhoc --flow-file "$FLOW" \
  --parameters-file "$PARAMETERS" --wait --json
```

Add `--seed-mode needs-applying --seed-scenario "$SCENARIO"` only for an approved fixture that needs Test Genie to apply seed data. Use [release checks](../../docs/guides/release-checks.md) for scenario-owned validation and evidence. Check the assertions and cleanup even if the command returned a run ID.

## Implementation

[Command registration](domains/domains.go) combines generated methods with the small set of custom commands that own a file, stream or interaction. Change each public method at its contract owner. Exercise its help, request and failure paths through the same dispatcher users invoke.
