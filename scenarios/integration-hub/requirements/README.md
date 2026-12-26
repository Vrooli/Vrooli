# Requirements

The `01-core/module.json` file retains the stable requirement IDs for this
scenario. Every requirement links back to a PRD operational target via
`prd_ref` and carries at least one validation entry pointing at its
proof.

- Statuses are earned, not asserted: auto-sync updates them from
  `[REQ:ID]`-tagged test results on comprehensive suite runs.
- Test validations point to test files whose matching test cases carry the
  exact `[REQ:ID]` tag.
- Validate with `business-health validate scenario <scenario>`; inspect
  traceability with `business-health matrix show <scenario>`.
