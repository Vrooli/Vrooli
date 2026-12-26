---
name: "rcl-adopt-assist"
description: "Adopt a React Component Library asset into a scenario with integration and baseline-aware verification."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["contract"]
  tags: ["react-component-library","catalog","adopt"]
  icon: "package"
  status: "active"
  requires:
    scenarios: []
    commands: []
  origin:
    kind: "authored"
---
## Tools focus: RCL Adopt Assist

Adopt one React Component Library component, hook, or other catalog asset into a target scenario. Integrate scenario code freely, but use the RCL CLI as the only catalog mutation authority.

## Boundaries

In scope: target integration, local usage replacement, imports and theme wiring, RCL adoption, and no-regression verification.

Out of scope: direct catalog storage changes, claiming adoption without CLI evidence, and starting another assisted workflow.

## Workflow

1. Record build and test results for every scenario you will touch. Existing failures are a baseline, not a success condition.
2. Inspect the selected catalog asset and target scenario integration points.
3. Replace compatible local implementations with the pinned asset. Inspect its stories and variants, including responsive layout and theme behavior. If a shared defect prevents adoption, open an RCL draft with `react-component-library components draft-begin <component-id>` and verify the repair before linking. Follow the publication and consumer verification steps in `ui-design-system-migration`. A draft cannot be consumed by a release alias. A registry link alone proves neither the installed version nor the served bundle.
4. Run `react-component-library adoptions preflight <component-id> <scenario>` and inspect the complete adoptability verdict. If tokens are missing, run `react-component-library adoptions tokens-sync <scenario> --dry-run true`, review collisions, then apply the sync before retrying preflight.
5. Link the selected pinned version with `react-component-library adoptions link <component-id> <scenario>`. The link must install the managed locale bridge and derived English keys, and must generate and compose `ui/src/consts/selectors.library.ts` into the adopter selector registry.
6. Keep scenario-specific behavior in scenario-owned composition when the published contract and `className` cannot express it. Use the draft path for shared defects.
7. Verify the link with `react-component-library adoptions obligations <scenario>`. Check tokens, the locale bridge, and selectors. For an application shell, inspect `shell_status`. The shell entry must import the recorded package subpath. Run `ui-health validate scenario <scenario> --static-only --json` and inspect `standard_shell_ownership` for mount and entry-point reachability evidence.
8. Re-run the baseline checks. Resolve new failures or report the adoption as incomplete.

## Requested operation

{{.operation}}

## Output expectations

Return only this JSON object: `{"summary":"non-empty string","outcome":"completed|blocked|failed|needs_review","evidence":["string evidence"]}`. Include the adoption CLI result and before/after validation evidence.

## Troubleshooting & Edge Cases

If a target file already exists, use explicit CLI overwrite controls only when the request authorizes replacement. If the requested catalog asset cannot be integrated without an unreviewed behavioral change, return `needs_review`; do not bypass the RCL CLI.
