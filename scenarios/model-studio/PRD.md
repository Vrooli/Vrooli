# Product Requirements Document (PRD)

> **Template Version**: 2.0.0
> **Status**: Active

## 🎯 Overview

Model Studio is the interactive operator surface for Vrooli's model
transformation plane. It makes the durable state of local training and model
modification visible and gives the operator the safe controls that already exist
in `resource-model-forge`.

**Purpose**: let an operator run and compare small-model experiments, inspect
lineage and gates, materialize adapters for a serving target, and promote or
roll back a variant without reading five separate CLI command groups.

**Primary Users**: operators and agents who own local model experiments, and
engineers reviewing whether a derivative is safe and useful to serve.

**Deployment Surfaces**: local API, embedded dashboard, and a thin `model-studio`
CLI. The resource CLI remains the programmatic contract.

**Intelligence Amplification**: every experiment, adapter, and serving decision
is visible in one place, so the next experiment can build on measured evidence
instead of repeating it. The studio does not become another model registry or
router; it projects the owners' durable facts.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability

- [x] OT-P0-001 | Read projection | Show jobs, experiments, adapters, variants, serving plans, and attention items from the transformation data root
- [x] OT-P0-002 | Delegated control | Compare experiments, promote winners, roll back roles, register/materialize adapters, qualify engines, and verify datasets only through supported `resource-model-forge` commands
- [x] OT-P0-003 | Lifecycle health | Serve the standard health envelope, report the forge dependency, and stay reachable when the forge binary is missing
- [x] OT-P0-004 | Local-only security | Bind loopback, accept a closed action vocabulary, and pass arguments as argv rather than a shell
- [x] OT-P0-005 | Operator documentation | Explain the read/control boundaries, environment, and explicit owner-only actions

### 🟠 P1 – Should have post-launch

- [x] OT-P1-001 | CLI parity | `model-studio report`, `health`, `actions`, and `action` mirror the API surface
- [x] OT-P1-002 | Adapter materialization from the UI | Prompt for the base model and write the target-specific adapter recipe
- [x] OT-P1-003 | Job progress streaming | Follow a running job's events and logs without leaving the studio
- [x] OT-P1-004 | Resumable jobs | Discover a checkpoint, start a new attempt, and continue an interrupted run
- [x] OT-P1-005 | Pinned toolchains | Pin executable digests in the plan, write a host receipt, and refuse a changed toolchain
- [x] OT-P1-006 | Honest experiment evidence | Show paired per-case wins/losses/ties and a bootstrap confidence interval
- [x] OT-P1-007 | Image handoff visibility | Show image adapter handoffs, the owner import command, receipt state, and pending readiness without owning import
- [x] OT-P1-008 | Measured resource evidence | Show measured peak VRAM, wall time, throughput, and abliteration strength from durable receipts instead of only authoring estimates

### 🟢 P2 – Future / expansion

- [x] OT-P2-001 | Visual lineage graph | Render base → dataset → recipe → job → evaluation/adapter/variant → serving as an interactive graph
- [x] OT-P2-002 | Side-by-side evaluation drill-down | Show per-case outputs and verdicts between arms
- [x] OT-P2-003 | Multi-host worker view | Show registered workers, assignments, liveness, and shared-root dispatch control

## 🧱 Tech Direction Snapshot

**Preferred Stacks**:
- API: Go standard library HTTP server with a subprocess seam to `resource-model-forge`
- Dashboard: embedded, dependency-free HTML/CSS/JS served by the API
- CLI: Go standard library client over the same API

**Data Storage Expectations**:
- No model weights, job ledger, or variant catalog in this scenario.
- The transformation data root is owned by `resources/model-forge`.
- The API is read-only except through the forge CLI; it does not write model
  state.

**Integration Strategy**:
- Read: `resource-model-forge studio report --json`
- Mutate: the supported forge command for the action
- Route: AI Gateway, never this scenario
- Train: `resources/model-forge` and its pinned engines, never this scenario

**Non-Goals**:
- Not a training runtime, model downloader, or artifact store.
- Not a second router or policy editor.
- Not a public multi-tenant service.
- Not a replacement for the `resource-model-forge` CLI.

## 🤝 Dependencies & Launch Plan

**Required Local Resources**:
- `model-forge` CLI on `PATH` (or `MODEL_FORGE_BIN`), and a readable
  transformation data root. When missing, the API starts degraded and explains
  the repair.

**Optional Local Resources**:
- None. The studio must not require a GPU, database, or model runtime to show a
  report.

**Launch Sequencing**:
1. Install the `model-forge` resource CLI.
2. Start the scenario; the control plane assigns `API_PORT`.
3. Open the dashboard or run `model-studio report`.
4. Use actions for comparisons, promotion, rollback, adapter materialization,
   qualification, and dataset verification.
5. Run training, serving apply, and image-tools import through their owners.

**Risks**:
- A stale report can look healthier than the underlying ledger; the attention
  list and the resource's own gates remain authoritative.
- A browser action can promote a variant; the studio re-checks the forge gate,
  but the operator still owns the decision.
- The data root may be large; the report is bounded by the resource's own
  projection.

## 🎨 UX & Branding

**Visual Palette**: Neutral canvas with a blue primary action and semantic
green/amber/red status colors. Light and dark schemes follow the system.

**Typography Tone**: Compact, technical, and calm. Section labels are uppercase
and small; data uses monospace for identities and digests.

**Accessibility Commitments**: Native controls, visible labels, keyboard
reachable actions, `aria-live` action output, and no color-only status.

**Voice/Personality**: An operator console, not a marketing page. It says what
is true, shows the exact command, and points at the owner when the studio cannot
act.

**Target Feeling**: "I can see the whole transformation plane, and I know which
button is safe to press."

## 📎 Appendix

The read projection is the `model-variant-studio-report/v1` schema from
`packages/modelvariant/studio`. The action list is closed in
`api/server.go`. The dashboard is a single embedded document in
`api/static/index.html`.
