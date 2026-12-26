# Deployment Manager requirements

The active [registry](index.json) maps each [operational target](../PRD.md) to requirements through its `prd_ref`. Each validation names the evidence and the phase that checks it. Test Genie uses auto-sync after a suite run to refresh the evidence snapshot. Keep unverified device journeys pending until the attached receipt covers the promised behavior.

| Module | Evidence |
| --- | --- |
| [Evidence governance](15-evidence-governance/module.json) | Shared disposition contract and desktop journey |
| [Adaptive readiness](16-adaptive-readiness/module.json) | Policy, immutable approval, promotion and predecessor checks |
| [Nashira](17-nashira/module.json) | Shop operations, customer experience, listings and rollout |

The previous planning backlog covered dependency graphs, substitution wizards, generic deployment and telemetry screens. Its IDs remain retired. Never reuse them for shop work. The old registry remains available in repository history. Cloud update review and recovery continue under the release obligations.

An implemented test is evidence for its own assertions. Keep a target open until the full behavior, including applicable device and store receipts, has been verified.
