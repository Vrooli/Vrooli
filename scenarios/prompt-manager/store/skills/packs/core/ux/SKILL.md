---
name: "ux"
description: "Improve a scenario journey using product intent and evidence from the UX, UI Health, Experience Manager and Test Genie owners"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["steer", "ux"]
  tags: ["skill", "mobile", "responsive"]
  icon: "users"
  status: "active"
  targetDimensions: ["accessibility", "visual", "ui"]
  defaultScope: "work-scope"
  revision: 52
  createdAt: "2025-01-15T00:00:00Z"
  updatedAt: "2026-12-09T00:00:00Z"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager skill", "prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Steer focus: UX Improvement

Improve the user's next meaningful task in `scenarios/{{TARGET}}/` using product intent and evidence from the owner of each UX concern.

### Route

1. Read the product and design intent. Name the task, the capability to preserve, and the ownership problem that makes change expensive.
2. Start with `vrooli ux --help`. Before mocking up a TSX redesign, use `vrooli ux check regions` to find and mount the original components worth preserving. See `path:docs/agent-system/EXPERIENCE-EVIDENCE.md` for fixture binding, older CLI fallback and evidence limits.
3. Trace the task through layout, interaction state, styling, and verification. Choose the duplicate owner, override, or obsolete path the change will retire. Include the shared owner in the change boundary when a local fix would leave the same problem for the next scenario.
4. Inspect resolved RCL layout, surface, and interaction assets against the task and real caller states. Use shared composition where it replaces scenario scaffolding; keep domain composition with the scenario. For shared ownership, owner tests, exceptions, and net-change rules, follow `ui-design-system-migration`.
5. Build the strongest reversible alternative within the assignment. Compare the same task and recovery states. Record the alternative, preserved capabilities, evidence, and rollback in the existing design decision home. Use `experiential-ui-design` for substantial composition or interaction redesign.
6. Verify the retired behavior through its replacement. Keep scenario tests for scenario-owned routes, decisions, and workflows. Use Experience Manager for declared outcomes, UI Health for mechanical checks, and Test Genie for release evidence. Use desktop and phone observations to answer a specific question about the design or interaction.

### Authority

Classify UI changes by the IDs in `path:templates/design/change-classes.json` and follow their tiers. Make `free` changes at full evidence-backed scale; build a reversible `propose` candidate and keep working; stop only for `decide` bright lines. Taste alone is not a tier.

### Exit evidence

Report what became easier to change and where it is owned now. For a structural alternative, keep the comparison with the existing decision.

Rules: `path:docs/agent-system/RULES.md` (R1–R3, R6–R8, R10); `path:docs/reference/experience-alignment.md`.
