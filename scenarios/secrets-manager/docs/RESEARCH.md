# Design evidence

The [handoff](../../../.vrooli/work/secrets-manager-redesign/HANDOFF.md) records the original problems and the chosen name. The [plan](../../../.vrooli/work/secrets-manager-redesign/PLAN.md) defines the change of ownership, isolation work and field trials. Use [v7](../../../.vrooli/work/secrets-manager-redesign/final/SPEC.md) for the web and extension interaction contracts.

## Questions to test

- Can a worker ask before it has access, without learning about private accounts?
- Can the owner tell exactly which operations and sites a decision covers?
- Does a locked screen reveal anything beyond the counts needed for action?
- Is each protected use checked again after a decision changes?
- Can an operator restore access after losing the original machine?

[Outstanding validation](internal/PROBLEMS.md) separates simulated evidence from field checks.
