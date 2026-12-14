# Security posture

## Identity and authorization

Owners derive from verified independent-human identity. Mutations require that identity. Consumer calls require declared service identity, exact scope, current owner binding, and current credential version. Caller-supplied owner IDs or arbitrary bearer values are not authentication.

## Secrets and data minimization

Credential Authority owns API keys, OAuth refresh tokens, and client secrets. Hub stores opaque references. Do not log or persist credential values, OAuth codes, authorization headers, MCP arguments, or provider response content. Secret input is supplied through private stdin or approved owner UI.

## Network boundaries

Provider checks use fixed destinations from reviewed connector metadata. Redirects and caller-selected URLs are rejected. MCP tools receive bounded input and one call per action; returned descriptions, schemas, links, and text are untrusted.

## Outstanding hardening

Security Health reported dependency advisories for the current API and CLI module closures. Resolve through Security Health evidence and Scenario Dependency Analyzer governance, then rerun the security phase. Verify production identity and backup boundaries before promoting beyond pilot.
