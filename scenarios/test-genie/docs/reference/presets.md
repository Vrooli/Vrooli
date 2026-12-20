# Test Presets Reference

Test Genie presets define common validation loops. Quick and smoke are adaptive budget profiles selected from applicable phases and recent measured history; architecture-audit and comprehensive have concrete registry-derived membership. This document is generated from descriptor-backed phase specs plus Test Genie-owned preset declarations; edit provider `.vrooli/test-genie.json` descriptors or preset/profile code instead of hand-editing these tables.

Timeout values are runtime budgets, not estimates. Runtime estimates are calculated from recent per-phase history when available. Use `test-genie phases plan "test-genie" --preset comprehensive` to inspect selected and omitted phases before execution.

## Available Presets

### Quick

Fast sanity check during development.

```bash
test-genie execute my-scenario --preset quick
```

- Strategy: `budget_fast_feedback`
- Budget: 3m
- Candidates: applicable descriptor-backed phases after `.vrooli/testing.json` enablement and skip filters.
- Selection: required/gating phases first, then budget-fitting phases using conservative measured duration estimates.
- Omitted phases: reported by plan output with stable reason codes such as `omitted_budget_exceeded` or `omitted_unknown_estimate`.

### Smoke

Core validation before pushing or handing off changes.

```bash
test-genie execute my-scenario --preset smoke
```

- Strategy: `budget_smoke`
- Budget: 7m
- Candidates: applicable descriptor-backed phases after `.vrooli/testing.json` enablement and skip filters.
- Selection: required/gating phases first, then budget-fitting phases using conservative measured duration estimates.
- Omitted phases: reported by plan output with stable reason codes such as `omitted_budget_exceeded` or `omitted_unknown_estimate`.

### Architecture Audit

Surface conformance and architectural shape without runtime-heavy phases.

```bash
test-genie execute my-scenario --preset architecture-audit
```

| Phase | Description | Timeout |
|-------|-------------|---------|
| Structure | Validates scenario skeleton and lifecycle wiring through structure-health. | 1m |
| Contracts | Validates CLI manifest, proto bindings, and runtime CLI surface through cli-health. | 2m |
| Experience | Owns the single served-UI experience verdict: static UI contracts plus runtime evaluation and evidence. | 15m |
| API Health | Validates API readiness, health contracts, route semantics, and runtime hygiene through api-health. | 2m |
| Architecture | Validates structural cohesion through architecture-cartographer. | 3m |
| Documentation | Validates documentation Markdown, Mermaid, links, references, and manifests through knowledge-observatory. | 90s |
| Proto | Validates proto contracts through proto-health. | 2m |

### Comprehensive

Full validation before release or deployment.

```bash
test-genie execute my-scenario --preset comprehensive
```

| Phase | Description | Timeout |
|-------|-------------|---------|
| Portability | Runs the deployability resolver against declared resource inputs and the observed host OS. Control-plane scope is intentionally excluded because this provider's contract is scenario/resource deployability-specific and does not expose control-plane validation. | 2m |
| Structure | Validates scenario skeleton and lifecycle wiring through structure-health. | 1m |
| Contracts | Validates CLI manifest, proto bindings, and runtime CLI surface through cli-health. | 2m |
| Code Facts | Validates target-aware code evidence and fact provenance. | 2m |
| Experience | Owns the single served-UI experience verdict: static UI contracts plus runtime evaluation and evidence. | 15m |
| Go Code Graph | Validates live Go graph extraction for declared targets. | 2m |
| TypeScript Code Graph | Validates live TypeScript graph extraction for declared targets. | 2m |
| API Health | Validates API readiness, health contracts, route semantics, and runtime hygiene through api-health. | 2m |
| Architecture | Validates structural cohesion through architecture-cartographer. | 3m |
| Dependencies | Validates dependency readiness, governance, runtime status, release-age policy, and graph drift. | 15m |
| Quality | Validates static quality contracts, lint and type policy, and strict config through quality-health. | 2m |
| Documentation | Validates documentation Markdown, Mermaid, links, references, and manifests through knowledge-observatory. | 90s |
| Long-form dictation soak | Runs the provider-owned accelerated browser qualification for the virtual-replay dictation cell and gates on its complete conformance artifact. | 15m |
| Performance | Validates API/UI build performance and Lighthouse budgets through performance-health. | 5m |
| Unit | Validates test execution, coverage, architecture, quality, and runtime diagnostics through unit-health. | 15m |
| Storage | Validates storage conventions, migration hygiene, persistence seams, and test isolation through storage-manager. | 2m |
| Workflow | Validates browser workflow assets and safe execution through workflow-health. | 15m |
| Business | Validates PRD, requirements registry, OT linkage, and evidence traceability through business-health. | 2m |
| Channel Conformance | Runs the shared seven-case adapter contract for every registered Switchboard channel. | 2m |
| Experience Contract | Validates authored scenario-experience-spec/v1 contracts and their maturity; served-UI verdicts belong to the experience phase. | 10m |
| Tidiness | Validates file and function quality checks through tidiness-manager. | 2m |
| Security | Validates scenarios and the control plane for secrets, Go SAST, Go vulnerability data, and JavaScript dependency risk through one path-first Security Health scanner pipeline. | 10m |
| Measures | Validates measures coverage and per-measure tiering through measures-health. | 3m |
| Programs | Validates declared program contracts, sources, and fixture evidence. | 6m |
| Proto | Validates proto contracts through proto-health. | 2m |
| AI Conformance | Validates AI-using scenarios for provider-neutral routing, resource boundary hygiene, embedding metadata safety, and AI Gateway adoption readiness. | 90s |
| Branding | Validates brand identity, design tokens, typography, logos, favicons, contrast, and applied brand markers through brand-manager. | 2m |
| Skill Set | Validates scenario skill declarations and their reachable sources. | 90s |
| Launch Video Media Gates | Consumes catalog-published LV3 production-gate evidence and verifies the synthetic planted-defect matrix plus exact score-A baseline. | 10m |
| Monetization Conformance | Validates monetization trust boundaries, declarations, and meter admission/reporting posture. | 90s |
| Search | Validates search-enabled scenarios through Search Hub's search maturity contract. | 90s |
| Provider Conformance | Validates Test Genie phase-provider descriptors: descriptor structure, embedded maturity, policy safety, stale-file absence, and live provider-contract conformance. | 90s |
| Stripe Test Outcomes | Reconciles the LPBS test-mode catalog against Stripe and executes payment outcome journeys with durable provider evidence. | 30m |
| Cloud Production Health | Runs the CL3 owner contract suites and fails closed until staging and production showcase receipts exist. | 30m |
| Component Tests | Runs version-pinned React component and hook contracts through the React Component Library provider. | 30m |
| React Consumer Contracts | Runs the usage-contract fleet lint and downward-only per-contract ratchet across every React UI in the repository. | 10m |
| Paid Credential Leak Proof | Uses synthetic canaries derived only from declared credential identity/field/scope metadata, runs LPBS and migrated service-owner identity contracts for audience, scope, source, versioned overlap, outage, restart and recovery, and scans every bounded subprocess output before returning metadata-only receipts. | 30m |
| Agent Conformance | Validates that coding-agent consumers use Agent Manager through declared, portable role-based profiles. | 45s |
| Templates | Validates scenario template provenance, orientation standing, drift, migration lag, and inherited template debt through template-manager. | 90s |
| Event Capture Conformance | Validates opt-in receipt-capture declarations against published protobuf contracts and the reconciled global policy snapshot. | 45s |
| Library Fault Injection | Runs Data Backup Manager recovery simulators and a generated library-wide Program Runtime child-envelope matrix with per-program capability requirements and observable fallbacks. | 4m |
| Local Model Evaluation | Censuses observed runtime models and checks independently reviewed retrieval, policy-role, gateway-task-role and real consumer evidence, then remains blocked until separate LM2 inference admission allows execution. | 90s |

## Preset Comparison

| Phase | Quick | Smoke | Architecture Audit | Comprehensive |
|-------|-------|-------|--------------------|---------------|
| Portability | Adaptive | Adaptive | No | Yes |
| Structure | Adaptive | Adaptive | Yes | Yes |
| Contracts | Adaptive | Adaptive | Yes | Yes |
| Code Facts | Adaptive | Adaptive | No | Yes |
| Experience | Adaptive | Adaptive | Yes | Yes |
| Go Code Graph | Adaptive | Adaptive | No | Yes |
| TypeScript Code Graph | Adaptive | Adaptive | No | Yes |
| API Health | Adaptive | Adaptive | Yes | Yes |
| Architecture | Adaptive | Adaptive | Yes | Yes |
| Dependencies | Adaptive | Adaptive | No | Yes |
| Quality | Adaptive | Adaptive | No | Yes |
| Documentation | Adaptive | Adaptive | Yes | Yes |
| Long-form dictation soak | Adaptive | Adaptive | No | Yes |
| Performance | Adaptive | Adaptive | No | Yes |
| Unit | Adaptive | Adaptive | No | Yes |
| Storage | Adaptive | Adaptive | No | Yes |
| Workflow | Adaptive | Adaptive | No | Yes |
| Business | Adaptive | Adaptive | No | Yes |
| Channel Conformance | Adaptive | Adaptive | No | Yes |
| Experience Contract | Adaptive | Adaptive | No | Yes |
| Tidiness | Adaptive | Adaptive | No | Yes |
| Security | Adaptive | Adaptive | No | Yes |
| Measures | Adaptive | Adaptive | No | Yes |
| Programs | Adaptive | Adaptive | No | Yes |
| Proto | Adaptive | Adaptive | Yes | Yes |
| AI Conformance | Adaptive | Adaptive | No | Yes |
| Branding | Adaptive | Adaptive | No | Yes |
| Skill Set | Adaptive | Adaptive | No | Yes |
| Launch Video Media Gates | Adaptive | Adaptive | No | Yes |
| Monetization Conformance | Adaptive | Adaptive | No | Yes |
| Search | Adaptive | Adaptive | No | Yes |
| Provider Conformance | Adaptive | Adaptive | No | Yes |
| Stripe Test Outcomes | Adaptive | Adaptive | No | Yes |
| Cloud Production Health | Adaptive | Adaptive | No | Yes |
| Component Tests | Adaptive | Adaptive | No | Yes |
| React Consumer Contracts | Adaptive | Adaptive | No | Yes |
| Paid Credential Leak Proof | Adaptive | Adaptive | No | Yes |
| Agent Conformance | Adaptive | Adaptive | No | Yes |
| Templates | Adaptive | Adaptive | No | Yes |
| Event Capture Conformance | Adaptive | Adaptive | No | Yes |
| Library Fault Injection | Adaptive | Adaptive | No | Yes |
| Local Model Evaluation | Adaptive | Adaptive | No | Yes |

## Custom Presets

Define custom presets in `.vrooli/testing.json`:

```json
{
  "presets": {
    "ci-fast": ["structure", "unit"],
    "nightly": ["structure", "dependencies", "unit", "business", "performance"]
  }
}
```
