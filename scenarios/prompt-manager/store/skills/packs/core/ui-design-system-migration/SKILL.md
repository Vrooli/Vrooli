---
name: "ui-design-system-migration"
description: "Adopt mature shared UI assets, repair them at their owner, and remove duplicated scenario styling and tests"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["steer","react","ux"]
  tags: ["skill"]
  icon: "palette"
  status: "active"
  defaultScope: "work-scope"
  revision: 4
  createdAt: "2026-02-07T00:00:00Z"
  updatedAt: "2026-12-09T00:00:00Z"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager skill", "prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Steer focus: UI Design System Migration

Adopt governed shared assets to make `scenarios/{{TARGET}}/ui/` easier to redesign; delete local copies while preserving product tasks. Names and catalog entries alone do not prove fit.

Required reading:
- `prompt-manager skill read experiential-ui-design` — product composition, shared ownership, and task evidence.
- `docs/agent-system/RULES.md` — especially R1, R7, R8, and R10.

### 1. Scope

Adopt fitting RCL assets and tokens; repair reusable defects or variants at RCL; delete replaced wrappers, styles, and tests. Product data, APIs, capabilities, and unrelated flows remain with their owners.

### 2. Migration path

1. Name the user task and scenario behavior to preserve.
2. Inspect the exact shared version in real caller states: resolved layout, surface and interaction assets; implementation, API, variants, styles, stories, and owner tests. If tools are unavailable, inspect checked-in assets and owner tests; name uncertainty instead of inventing a duplicate.
3. Assign one owner per behavior: RCL owns reusable appearance, interaction, accessibility, variants, stories, and invariant tests; the scenario owns data, routes, and composition; the theme owner owns token values.
4. Repair a shared defect or missing variant in an RCL draft (`react-component-library components draft-begin <asset>`) and verify the contract once at its owner.
5. Drafts stay out of scenario builds. When authorized, publish the exact changed pins with `react-component-library components draft-publish-batch react-component-library:Asset@1.2.3-draft.1`. Keep unrelated drafts out unless requested. Report failed gates immediately. Never point production imports at drafts.
6. Use the released public export, rebuild the governed package and refresh the consuming install (see `packages/react-component-library/README.md`). Run `node packages/react-component-library/tooling/check-consumer.mjs {{TARGET}} Asset@1.2.3` for the actual released pins. A stale version means the installation still needs attention.
7. Retire the superseded adapter and exercise the released imports with the same assertions as the preview. Rebuild and compare the served entry and relevant lazy chunks against local output, then operate the journey within capture permissions. Repeat this for the first surface before expanding. Record exactly which step was reached.

Do not create a migration brief or audit. Record an exception in the scenario's [`experience/design.json`](path:scenarios/{{TARGET}}/experience/design.json) `change` field, not a new document. Record a durable decision there when the shared contract, token ownership, or exception policy changes.

### 3. Choose the smallest useful migration

Use and delete when the contract fits; repair reusable defects or variants at their owner. Keep local behavior only for product differences the contract cannot express, named as exceptions. Do not stage rewrites; fix repeated theme responsibility at its owner. Parallelize only after the shared contract is stable and consumer write sets do not overlap.

### 4. Owner boundaries

```text
RCL asset owner -> shared behavior, variants, stories, invariant tests
Theme owner -> semantic token values and theme mapping
Scenario -> domain data, routes, page composition
Local exception -> only behavior the shared contract cannot express
```

### 5. Verification and net change

- Verify shared behavior once at the owner and consumer routing/behavior at its integration points. Preserve tasks, focus, keyboard use, responsive behavior, and affected selectors.
- Report consumer wrappers, styles, tests, and instructions removed; owner code/tests changed; and remaining exceptions. Count each invariant once. If duplicated maintenance grows, change the approach.
- Update an existing design target only for a durable contract or user-facing claim. A local adoption does not warrant PRD, README, architecture, progress, or audit documents.
- If no variant fits, verify the product difference; repair reusable behavior at RCL and record a local exception in `experience/design.json` `change`.
