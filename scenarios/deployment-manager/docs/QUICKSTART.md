# Inspect an app before release

Run these commands from the repository containing the candidate commit. Use the profile identifier returned by the list command.

```bash
deployment-manager status
deployment-manager profiles list
deployment-manager profiles show "$PROFILE_ID"
deployment-manager deploy-desktop --profile "$PROFILE_ID" --commit "$(git rev-parse HEAD)" --platforms linux --dry-run
```

A preview describes the preparation requested for that commit. It gives no proof that a stranger can download, install or update the app. Inspect the [evidence](guides/evidence-contract.md) for the exact target and artifact. Public availability requires separate authorization.

For an existing release, start with the [read-only commands](CHEATSHEET.md).
