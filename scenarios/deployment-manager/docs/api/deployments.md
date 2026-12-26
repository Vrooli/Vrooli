# Desktop execution

The [DeploymentsService contract](../../../../packages/proto/schemas/deployment-manager/v1/deployments/) exposes DeployDesktop. Supply the profile ID, source commit, platform selection and dry-run choice. See the [CLI example](../cli/deployment-commands.md).

Use ReleasesService for durable operation state and release history. A build response alone gives no evidence of public availability.
