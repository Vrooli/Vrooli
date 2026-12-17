# Workflow validation

The browser workflow CLI and Workbench use the same typed V2 validation service.
Scenario files enter through the shared `api-core/workflows` reader. It interprets
an omitted edge list only for unambiguous linear sources. Typed graphs must
already contain every edge they require.

`Validator.ValidateV2` checks node identity, action payloads and execution
routes. The compiler independently checks the graph before generating a plan.
A subflow refers to a stored workflow or a path under its owning root. Parameter
binding happens once per instruction when that plan runs.

The schema service publishes JSON schema and CLI step descriptions for clients
that request them. Its schema test compiles the public response, while the V2
validator tests exercise the execution contract. Add action behavior to the
typed owner and cover it with a typed fixture.
