# Inspect a deployment secret plan

Use the scenario name from the selected profile. This read returns the credential declarations for a target. Provisioning and rotation stay with the credential owner.

```bash
deployment-manager secrets plan --scenario hello-desktop
deployment-manager secrets plan --scenario deployment-manager --tier tier-4-saas --include-optional
```

The default is `tier-2-desktop`. The optional `--resources` flag accepts a comma-separated list of additional resource names. Use `--include-optional` to see declarations that are unnecessary for a basic launch. Never pass credential values as arguments.

## Interpret the result

- Check that the scenario and tier match the build. A cloud plan cannot establish desktop readiness.
- Review each required declaration and its proposed source. Infrastructure credentials stay on the host. Each installation must generate its own local secrets or use an approved provisioning flow.
- When a required key has no safe source, correct the [deployment declaration](../api/deployment-secrets.md) and run the same plan again. An empty list alone cannot establish that the packaged app will launch.
- Exercise the target's first-run and recovery flows independently. Record any missing key by name without including its value in the evidence.

The CLI exposes one secret operation, `plan`. Older instructions to identify, template or validate profile secrets separately are retired. See [secret handling](../guides/secrets-management.md) for the runtime contract.
