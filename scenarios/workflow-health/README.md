# Workflow Health

Find browser workflows, check their definitions and run selected cases against a scenario. Workflow Health owns validation decisions and run history. Device Control runs the browser. Test Genie orchestrates the workflow phase and owns seed coordination.

## What You Get

```bash
workflow-health workflows search "library" --scenario device-control
workflow-health validate scenario device-control --json
```

Search returns scenario-owned files. Validation checks the catalog without opening a browser. For an isolated execution, follow the [quickstart](docs/QUICKSTART.md). A successful static check says nothing about whether a live page satisfies its assertions.

## Customize Safely

Keep browser definitions under the target scenario's `bas/` directory. Rebuild its registry with `test-genie registry build` after adding or moving cases. Declare the execution mode and any required isolation, seed or confirmation policy. An observer label alone cannot authorize an action that changes state.

## Documentation Map

- [Run and inspect one case](docs/QUICKSTART.md)
- [Choose the owning package](docs/START-HERE.md)
- [CLI commands and instance selection](docs/reference/cli-commands.md)
- [Catalog, evidence and execution contracts](docs/concepts/DATA.md)
- [Integrations and failure modes](docs/concepts/INTEGRATIONS.md)
- [Product requirements](PRD.md)
