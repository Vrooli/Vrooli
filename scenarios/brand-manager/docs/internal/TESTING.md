# Brand Manager testing

## Shared guidance

Use [Test Genie](../../../../docs/TESTING.md) for scenario suites. Follow the wait command returned for a server-owned run. Use focused tests for the changed boundary and retain a browser replay for user-facing workflows.

## Scenario-specific testing

Run these focused checks from the scenario directory.

```bash
(cd api && go test ./internal/workspace ./internal/catalog ./internal/delivery ./internal/intake ./internal/validation ./handlers/validation)
(cd ui && node --test tests/brand-workflows.test.mjs)
(cd cli && go test ./...)
```

For an opt-in comparison with the saved repository classifications, set `BRAND_AUDIT` to the absolute path of `.vrooli/work/brand-manager-redesign/audit/apps-sorted-by-real-icon.json` and run `go test -count=1 -run TestSavedAudit ./internal/catalog` from `api/`. Inspect changed apps individually. A new delivery can legitimately change the expected answer.

The [runbook](../operations/RUNBOOK.md) describes the separate archive migration rehearsal. It requires the original files and uses a temporary database. Include interrupted approval recovery, stale writes and alias resolution in persistence checks.

For browser acceptance, follow the [workflows](../concepts/FLOWS.md) at desktop and phone widths. Open a migrated identity, inspect an attempt, edit a layer in a disposable brand, reload it, approve, and compare an exported file to the flat proof. Verify preview leaves a disposable app unchanged. After delivery, alter one file in the fixture and confirm the version check detects drift. Keep real provider charges outside routine regression runs.
