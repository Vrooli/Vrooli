# Orchestrator

The orchestrator is the core business logic of Test Genie. It plans and executes test phases against scenarios, producing structured results with per-phase logs, observations, and failure classifications.

## Architecture

```mermaid
flowchart TB
    subgraph Input
        req["SuiteExecutionRequest"]
    end

    subgraph Orchestrator["SuiteOrchestrator"]
        exec["Execute()"]

        subgraph Planning
            ws["workspace.New()"]
            cfg["LoadTestingConfig()"]
            plan["buildPhasePlan()"]
        end

        subgraph Execution
            run["runSelectedPhases()"]
            phase["runPhase()"]
        end

        subgraph PostExec["Post-Execution"]
            sync["syncRequirementsIfNeeded()"]
            summary["SummarizePhases()"]
        end
    end

    subgraph Output
        result["SuiteExecutionResult"]
    end

    req --> exec
    exec --> ws
    ws --> cfg
    cfg --> plan
    plan --> run
    run --> phase
    phase --> sync
    sync --> summary
    summary --> result
```

## Key Types

### SuiteOrchestrator

The main entry point. Holds:
- `scenariosRoot` — Path to the `scenarios/` directory
- `projectRoot` — Repository root (parent of scenariosRoot)
- `phaseTimeout` — Default timeout for phase runners (15 min)
- `catalog` — Registry of built-in Go phases
- `requirements` — Syncer for pushing results to requirements modules

### SuiteExecutionRequest

Input for a single execution:

```go
type SuiteExecutionRequest struct {
    ScenarioName string   // Required: target scenario
    Preset       string   // Optional: "quick", "smoke", "comprehensive"
    Phases       []string // Optional: explicit phase list (overrides preset)
    Skip         []string // Optional: phases to exclude
    FailFast     bool     // Stop on first failure
}
```

### SuiteExecutionResult

Output of an execution:

```go
type SuiteExecutionResult struct {
    ExecutionID    uuid.UUID              // Assigned after persistence
    ScenarioName   string
    StartedAt      time.Time
    CompletedAt    time.Time
    Success        bool                   // All phases passed
    PresetUsed     string
    Phases         []PhaseExecutionResult // Per-phase outcomes
    PhaseSummary   PhaseSummary           // Aggregated telemetry
}
```

## Execution Flow

```mermaid
sequenceDiagram
    participant Caller
    participant Orch as SuiteOrchestrator
    participant WS as workspace
    participant Plan as phasePlan
    participant Phase as phases.Runner
    participant Sync as requirements.Syncer

    Caller->>Orch: Execute(ctx, request)

    Orch->>WS: New(scenariosRoot, scenarioName)
    WS-->>Orch: ScenarioWorkspace

    Orch->>WS: LoadTestingConfig(scenarioDir)
    WS-->>Orch: Config

    Orch->>Plan: buildPhasePlan(env, config, request)
    Note over Plan: 1. discoverPhaseDefinitions()<br>2. applyTestingConfig()<br>3. loadPresets()<br>4. selectPhases()
    Plan-->>Orch: phasePlan{Definitions, Selected, PresetUsed}

    Orch->>WS: EnsureArtifactDir()
    WS-->>Orch: artifactDir path

    loop For each phase in plan.Selected
        Orch->>Phase: Runner(ctx, env, logWriter)
        Phase-->>Orch: RunReport{Err, Observations, Classification, Remediation}
        alt FailFast && phase failed
            Note over Orch: Break loop
        end
    end

    Orch->>Sync: Sync(input) [if enabled]
    Orch->>Orch: SummarizePhases(phaseResults)

    Orch-->>Caller: SuiteExecutionResult
```

## Phase Planning

### Phase Vocabulary

The descriptor-backed registry work separates decisions that were historically
folded into catalog metadata:

- **Applicability**: should this phase judge this target at all?
- **Selection**: is this applicable phase included by preset, explicit request,
  or target testing config?
- **Provider readiness**: can the selected provider be used for this execution?
- **Freshness**: is the provider current enough to trust for this run?
- **Runnability**: can this applicable selected phase execute in the current
  environment after target surfaces and resources are known?
- **Gating**: does this phase's result affect the suite verdict?
- **Unavailable behavior**: what should happen when the provider cannot be
  reached or fails its readiness contract?

Phase selection follows this precedence:

1. **Explicit phases** — If `request.Phases` is provided, use those
2. **Preset** — If `request.Preset` is provided, expand to its phase list
3. **All phases** — If neither, run all discovered phases

Phase discovery is catalog-only. `phases.NewDefaultCatalog()` declares the
provider-backed phases, their order, timeout, skip environment variable,
runnability contract, and finding source. Scenario-local
`coverage/phases/test-*.sh` files are ignored by suite planning; add or change a
phase by changing the catalog and its validation provider.

After selection, `request.Skip` filters out unwanted phases.

The `hasUI` applicability predicate recognizes an explicit UI URL, a `ui/`
directory, or a `ports.ui` declaration in the service manifest. Experience and
workflow apply to targets that expose a UI. Performance applies to headless
targets too and requests UI startup only when a UI is present.

### Presets

The [preset reference](../../../docs/reference/presets.md) describes selection
and budgets. The `comprehensive` preset selects all applicable phases, subject
to target configuration and global phase toggles.

## Configuration

The orchestrator reads `.vrooli/testing.json` from each scenario:

```json
{
  "phases": {
    "performance": {
      "enabled": false,
      "timeout": "5m"
    }
  },
  "presets": {
    "ci": ["structure", "unit", "integration"]
  },
  "structure": {
    "validateServiceName": true,
    "validateJSONFiles": true,
    "additionalDirs": ["migrations"],
    "excludedFiles": ["cli/deprecated"]
  }
}
```

## Artifacts

Each phase writes logs to:

```
scenarios/<name>/coverage/logs/<run-id>/<phase>.log
```

The latest run also updates `scenarios/<name>/coverage/latest/manifest.json` and per-phase log pointers for quick access. Log paths are returned in `PhaseExecutionResult.LogPath` for debugging.

## Directory Structure

```
orchestrator/
├── suite_execution.go       # Main Execute() logic
├── suite_execution_test.go  # Orchestrator tests
├── phase_plan.go            # Phase planning & selection
├── requirements_decision.go # Sync gating logic
│
├── phases/                  # Phase implementations
│   └── README.md            # Phase contracts
│
├── workspace/               # Filesystem discovery
│   ├── workspace.go         # ScenarioWorkspace type
│   ├── testing_config.go    # .vrooli/testing.json parser
│   ├── manifest_loader.go   # service.json parser
│   └── fs.go                # File helpers
│
└── requirements/            # Post-execution syncing
    └── requirements_syncer.go
```

## Related Documentation

- [Phases README](phases/README.md) — Phase catalog & implementations
- [API README](../../README.md) — HTTP layer & endpoints
- [Execution repository](../execution/repository.go) — State persistence
