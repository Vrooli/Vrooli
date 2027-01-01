# Requirements

Requirement modules live here, one folder per group of operational
targets, imported by `index.json`. Every requirement links back to a PRD
operational target via `prd_ref` and carries at least one validation entry
pointing at its proof.

- Statuses are earned, not asserted: test-typed validations point at an
  `api/` or `cli/` test file whose source contains the literal `[REQ:ID]`
  tag. Newly mapped test validations start `pending`; literal auto-sync
  updates validation and requirement statuses when tagged suites run. Example:
  a test tagged `// [REQ:PS-P0-001]` syncs that requirement after it passes.
  Do not hand-edit statuses or claim completion without evidence.
- Genuine manual gates stay manual. Journeys that require paid compute,
  external services, human acceptance, or attended browser/device evidence
  remain `manual` validations and are attested through the manual-validation
  ledger; do not replace those obligations with a test ref.
- Unrelated validations are retained. A requirement may carry multiple test
  refs for different files or phases.

## Owner commands

Run from the repository root unless noted.

```bash
# Run the scenario suite and sync earned statuses from tagged evidence
vrooli scenario test prose-studio
vrooli scenario requirements sync

# Inspect status, snapshot, contract, and traceability
vrooli scenario requirements snapshot prose-studio
business-health validate scenario prose-studio
business-health matrix show prose-studio --format summary
business-health matrix show prose-studio --phase unit
business-health drift show prose-studio

# Attest a genuine manual gate (paid, external, human, attended journey)
business-health manual-log add prose-studio PS-P0-044 \
  --by "<attester>" --notes "<what was performed and observed>"
```

`business-health validate scenario prose-studio` is the authoritative
registry/linkage/evidence check. `business-health matrix show prose-studio`
renders the requirement × validation × evidence traceability matrix, and
`business-health drift show prose-studio` reports stale snapshots, expired
attestations, and unproven completion claims.
