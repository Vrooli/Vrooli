# Diagnose a blocked workflow

## Lifecycle and ports

Use the ports reported by `vrooli scenario port seo-optimizer`. If startup failed, inspect lifecycle logs and managed PostgreSQL health before changing configuration.

## API and CLI

Check `seo-optimizer status`. A 403 on workspace access calls for the trusted local UI or verified owner session. A 409 means the saved revision changed. Refresh and review the differences.

## Build and dependencies

Run the existing UI build from the ui directory. For a missing Go module entry, use Scenario Dependency Analyzer against scenarios/seo-optimizer/api. Avoid hand-editing the lockfile.

## Tests

Run `test-genie execute seo-optimizer unit --wait`. Check the first failed assertion and its dependencies. A skipped browser or database test leaves that behavior unverified.

## Storage

For missing history confirm the workspace, project and property. Check deleted sites in Settings within seven days. A failed migration needs an owner review of the migration ledger and recovery point.

## Proto codegen

For a missing generated protocol symbol, run `make -C packages/proto verify-committed-gen` from the repository root before regenerating through its owner.

## When to add a new entry here

Add a recurring failure after reproducing it. Include the triggering operation, a discriminating observation and the check that confirms recovery.

## Cross-references

[Runbook](../operations/RUNBOOK.md) · [Known limits](../internal/PROBLEMS.md)
