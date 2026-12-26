# Run a browser workflow

Test Genie delegates its `workflow` phase to Workflow Health. Workflow Health checks the target's catalog and controls isolation, seeds and evidence. Device Control runs browser actions and supplies a timeline. A scenario keeps its authored files and registry under `bas/`.

## Check one case

Start with the scenario's source and a static check. The [Library case](../../../device-control/bas/cases/experience-spec/library.json) opens a local route and waits for the Library.

```bash
workflow-health validate scenario device-control --json
workflow-health workflows search "library" --scenario device-control --type workflow.test
```

Run the selected observer only after both owners and the target UI are ready. Use a new key for a new request. Reusing a key recovers the same request.

```bash
workflow-health validate start-selected device-control \
  --case-paths bas/cases/experience-spec/library.json \
  --idempotency-key "library-review-$(date +%s)" --json
workflow-health validate wait <run-id> --timeout 5m --json
```

For a named instance, use `scenario@instance` and supply the matching scenario directory with `--path`. To run all applicable cases through Test Genie, use `test-genie execute <scenario> --phases workflow` and follow the wait command it reports.

## Author a case

1. Put validation cases under `bas/cases/`. Keep reusable flows and actions under `bas/flows/` and `bas/actions/`.
2. Give each node a unique ID and a typed action. An ordered list may omit `edges` for a simple sequence. An explicit edge list defines the whole graph. Branches and loops require explicit transitions. A disconnected graph cannot run.
3. Use `metadata.execution_mode` to declare intent. For mutations, declare the reset strategy, confirmation and routed isolation. A declaration alone cannot supply an active lease. Keep human consent and credential entry with the operator.
4. Link the case from the target requirement using an `automation` validation reference. Rebuild `bas/registry.json` from the target scenario directory with `test-genie registry build`. Recheck the catalog and inspect the exact actions before executing.

The [Workflow Health observer](../../../workflow-health/bas/cases/routed-database/proves-test-pool-routing.json) demonstrates typed navigation, selector resolution, a wait and an assertion. The [project creation example](../guides/end-to-end-example.md) shows a mutating case.

## Read the result

Read the terminal validation verdict separately from the run state. Keep the validation run ID, browser execution ID and artifact references. Workflow Health verifies that the timeline belongs to the execution and records the required steps in order, including successful assertion results. A missing step or unrelated timeline cannot prove a pass. After an interrupted wait, retrieve the same run with `workflow-health validate get <run-id>`.

See the [workflow phase](../phases/workflow/README.md) for maturity and finding codes, and [Workflow Health's quickstart](../../../workflow-health/docs/QUICKSTART.md) for prerequisites.
