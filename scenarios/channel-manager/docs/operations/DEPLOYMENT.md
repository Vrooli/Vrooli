# Deployment readiness

Define where the app can be used and what evidence is required before widening access.

## Supported Tiers

Use a private Vrooli installation with a trusted operator. A responsive UI can run in a phone browser. Packaged mobile distribution, shared hosting and multi-tenant billing remain unqualified.

## Runtime Requirements

The Go API needs lifecycle configuration, writable SQLite storage, policy descriptors and the browser consumer declaration. The UI uses the installation’s API proxy. Service availability varies by operation. See [integrations](../concepts/INTEGRATIONS.md).

## Packaging

Keep bundled fonts and their licenses, local visual assets, descriptors and declared profile keys with the release. Keep customer data, login sessions and secrets out of bundles. Use the deployment coordinator for any actual deployment.

## Release Checklist

1. Back up the database and verify restoration in isolation.
2. Run the [verification matrix](../internal/TESTING.md). Check both new and existing workspaces.
3. Reconcile pending external actions before changing executors. Verify recipient, account and permission boundaries.
4. Qualify each paid operation with its owner before enabling it. Document any unsupported distribution.

## Rollback

Stop writes and preserve a consistent database copy before replacing the build. Verify the previous version can read the stored formats. Reconcile newer receipts with providers before resuming from a backup. A code rollback cannot undo publication or settlement.

## Cross-References

[Runbook](RUNBOOK.md) · [Security gaps](../internal/SECURITY.md) · [Business readiness](../business/MONETIZATION.md)
