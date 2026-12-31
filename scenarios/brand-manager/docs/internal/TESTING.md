# Brand Manager testing

## Shared guidance

Use [Test Genie](../../../../docs/TESTING.md) for scenario suites. Follow the wait command returned for a server-owned run. Use focused tests for the changed boundary and retain a browser replay for user-facing workflows.

## Scenario-specific testing

Run these focused checks from the scenario directory.

```bash
(cd api && go test ./internal/workspace ./internal/appfiles ./internal/catalog ./internal/delivery ./internal/intake ./internal/validation ./handlers/validation)
(cd ui && pnpm type-check && pnpm lint && pnpm test)
(cd api && go test -tags=brand_manager_contract -count=1 -v ./handlers/validation -run '^TestBrandingContract$')
(cd cli && go test ./...)
```

The branding contract test builds the CLI, serves the real provider and runs the descriptor-backed Test Genie consumer against temporary apps. Inspect warnings, unknown answers, blocking findings, malformed inputs, offline lock verification and stale preview rejection independently of the suite verdict.

Build the UI before the browser tests. Python Playwright and a compatible Chromium are required. The library test verifies that browsing a discovered app leaves it unmanaged, including after a failed refresh and retry. The editor test exercises artwork recovery. The workspace recovery test covers startup failure, a rejected save, a concurrent edit, a lost response after commit and a read-only guide link.

```bash
(cd ui && pnpm build)
(cd api && go test -tags=e2e -count=1 -run '^Test(ManualBrowser|LibraryBrowser|EditorRecoveryBrowser|ChecksBrowser|WorkspaceRecoveryBrowser|ReleaseRecoveryBrowser|WorkspaceCLI)$' .)
```

Vitest's V8 coverage report measures the TypeScript files under `src`. The JavaScript feature tests use a separate VM context. Use the browser workflows to check the built module and `scripts/test_manual_exports.py` to inspect generated files.

The [Checks browser test](../QUICKSTART.md) starts with a broken manifest alongside a working app. It previews a name repair, verifies the file after application, restores a muted check at phone width and recovers from a catalog outage. Set `BRAND_UI_DIST` to exercise an alternate production build.

For an opt-in comparison with the saved repository classifications, set `BRAND_AUDIT` to the absolute path of `.vrooli/work/brand-manager-redesign/audit/apps-sorted-by-real-icon.json` and run `go test -count=1 -run TestSavedAudit ./internal/catalog` from `api/`. Inspect changed apps individually. A new delivery can legitimately change the expected answer.

The [runbook](../operations/RUNBOOK.md) describes the separate archive migration rehearsal. It requires the original files and uses a temporary database. Include interrupted approval recovery, stale writes and alias resolution in persistence checks.

For browser acceptance, follow the [workflows](../concepts/FLOWS.md) at desktop and phone widths. Open a migrated identity, inspect an attempt, edit a layer in a disposable brand, reload it, approve, and compare an exported file to the flat proof. Verify preview leaves a disposable app unchanged. After delivery, alter one file in the fixture and confirm the version check detects drift. Keep real provider charges outside routine regression runs.
