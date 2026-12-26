---
name: "polish"
description: "Finish stable scenario workflows and interfaces. Remove distractions, align interaction and language, and verify feedback and recovery in the served result."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["steer","polish"]
  tags: ["skill"]
  icon: "sparkles"
  status: "active"
  targetDimensions: ["visual","tidiness","standards"]
  revision: 48
  createdAt: "2025-01-15T00:00:00Z"
  updatedAt: "2026-12-11T18:49:50Z"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager skill", "prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Steer focus: Polish

Prioritize **finished, consistent task states** in `scenarios/{{TARGET}}/`. Refine the established direction and make every affected interaction legible in use. Use `scenario-work-ladder` for R3 scope and route missing behavior to its owner.

| Evidence | Action |
| --- | --- |
| A generic composition, competing focal points, or an unclear main task | Reopen composition with `prompt-manager skill read experiential-ui-design` §2b. |
| Repeated copy, ornamental controls, or noisy chrome hides what matters | Remove the redundant layer. Preserve the information, action or orientation each remaining element supplies. |
| Similar controls or messages look or behave differently | Align terms, alignment and hierarchy. Use the fitting shared component and its existing states. |
| A task flickers, waits silently, or strands the user on failure | Reproduce the state. Show the action status and the next available step. Verify retry or recovery in context. |
| A small implementation detail produces inconsistent results | Remove dead code or consolidate the identical behavior at its existing owner. |

Compare the affected before and after renders at their intended sizes. Operate the affected controls with real-length content and inspect keyboard focus, loading, empty, and failure states where relevant. Keep evidence with the scenario's existing design or verification record. Return to the finding if the same rough edge survives on a fresh render (R2, R8).

Use `visited-tracker-tools` for multi-pass coverage with location `scenarios/{{TARGET}}` and tag `polish`.

### Troubleshooting & Edge Cases

A screenshot at rest can hide a rough transition. Reproduce the triggering action in the served build and capture the relevant state before deciding what to change. Use `experiential-ui-design` §2a for material changes and capability or authority decisions.
