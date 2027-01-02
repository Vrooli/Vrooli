# Working on Brand Manager

## Initialization Protocol

Read the [quickstart](QUICKSTART.md) and open the live library. For a particular discrepancy, compare the managed brand, the app catalog result and the actual delivered files. These answer different questions and can legitimately disagree.

## Architecture Rules

- Use the repository contract to enumerate scenarios. The library also contains independent brands.
- Keep the draft, its last approved version and each installed version distinct. Only delivery writes an app.
- Keep presentation effects out of flat previews. Share layer analysis with Image Tools.
- Run the same five questions for the browser and Test Genie. Layout and theme diagnostics belong in UI Health.
- Exercise delivery against a temporary scenario. The [browser test](../api/manual_browser_test.go) and [CLI test](../api/workspace_e2e_test.go) set up isolated storage and real handlers.

## Where to change a workflow

The [UI guide](concepts/UI-ARCHITECTURE.md) maps screens to code. For service operations use the [API reference](reference/api-endpoints.md). For storage and recovery start with the [runbook](operations/RUNBOOK.md).
