# Desktop preparation

```bash
deployment-manager deploy-desktop --profile "$PROFILE_ID" --commit "$COMMIT" --platforms linux --dry-run
```

Supply the source commit even for a preview. The command calls `DeploymentsService.DeployDesktop`. For a store build, select the matching platform and distribution, such as `--platforms win --distribution microsoft-store`.

A preview cannot authorize publication. Review the [release evidence](../guides/evidence-contract.md) and [commercial workflow](../workflows/commercial-release.md) before a real release.
