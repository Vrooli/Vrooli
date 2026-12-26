# Validate a browser workflow

## Prerequisites

Use a Vrooli checkout with the scenario CLI tools installed. Static checks read the target scenario's `bas/` directory. Browser execution also needs a reachable Device Control owner on this host, a working browser driver and the target UI.

## Start Workflow Health

```bash
vrooli scenario start workflow-health
vrooli scenario wait workflow-health
workflow-health status
```

## Inspect a case

```bash
workflow-health workflows search "library" --scenario device-control --type workflow.test
workflow-health validate scenario device-control --json
```

Read the findings before launching a case. Check its registered path, assertions, execution mode and dependencies. The example below opens the Device Control Library route and checks the route container.

For a scheduled suite, review the exact observer cases in Device Control. Workflow Health rechecks the [reviewed source digest](START-HERE.md#reviewed-observer-suites) before running them. The CLI example below launches an ordinary interactive selection.

## Run one observer

```bash
vrooli scenario start device-control
vrooli scenario wait device-control
workflow-health validate start-selected device-control \
  --case-paths bas/cases/experience-spec/library.json \
  --idempotency-key library-review-001 --json
```

Use the returned run ID for a single wait. Reuse the same key only to recover the same request. Give a new run or a different instance its own key.

```bash
workflow-health validate wait <run-id> --timeout 5m --json
```

## Read the evidence

Check both the operation state and the validation result. A completed operation can report a failed assertion. Retain the run ID, browser execution ID and artifact references with the finding. If a wait times out, reattach with `workflow-health validate get <run-id>`. The provider keeps working after disconnection.

For multiple cases, supply comma-separated registered paths. Cases that change state need the declared isolation and approval. Missing evidence is a reason to stop and inspect the finding. See the [CLI reference](reference/cli-commands.md) for named instances, selection and cancellation.
