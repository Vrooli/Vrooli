# Integrations

## Current ownership

Scenario requirements are declared in `service.json#integrations[]`. Integration
Hub owns owner-scoped connection metadata and explicit scenario/context
bindings. Its reviewed key catalog covers model, search, research, media,
payments, deployment, data, analytics, and other portfolio services; selected
providers have fixed-endpoint acceptance checks. Google account selection is a
specialized Hub flow. A catalog entry alone does not promise an OAuth/device
driver, tool implementation, or supported scenario binding. API Library owns
searchable external API, MCP, and repository discovery, including unreviewed
leads that cannot create Hub connections. See the Hub owner guide at
[`scenarios/integration-hub/docs/START-HERE.md`](../../../../scenarios/integration-hub/docs/START-HERE.md),
the [connection contract](../../../../docs/configuration/integrations/connections.md),
and [API Library discovery](../../../api-library/README.md#search-outside-the-built-in-directory).

Onboarding reads declared requirements in
[`api/readiness.go`](../../api/readiness.go#L394). It emits a deferred readiness
item containing the connector name, purpose, requested scopes, required flag,
and multi-connection note. It does not query Integration Hub, compare a
manifest's requested scopes with a connection, create a binding, or prevent
scenario startup. No connection binding is stored in Onboarding's
`operator-state.json`.

This behavior is covered by
[`TestV2ReadinessReportsDeclaredIntegrationsWithoutFabricatingProviders`](../../api/v2_readiness_test.go#L397).
The UI presents the deferred status and any declared requirement. The current
Web Console consumer uses Integration Hub directly through
[`integration_hub_client.go`](../../../../scenarios/web-console/api/integration_hub_client.go).

## Deferred onboarding flow

The deferred step is intentional: it reports what a scenario declares but does
not invent a connection or imply that a supported provider flow exists. Hub
connection management and onboarding's manifest resolution have different
scopes. Owners can manage supported Hub connections directly, but onboarding
does not turn scenario declarations into Hub bindings.

For the manifest field and its present readiness behavior, see
[`docs/configuration/scenarios.md`](../../../../docs/configuration/scenarios.md#scenario-integration-declarations).
For resource-owned credential behavior, see
[`docs/configuration/secrets.md`](../../../../docs/configuration/secrets.md).
Do not change the step from deferred until the owner implements and validates an
explicit manifest-to-connection workflow, including scope and multi-binding
semantics.
