# Operational flows

## Connect and verify a provider

1. An owner selects a reviewed connector.
2. Hub stores metadata and an opaque credential reference; Credential Authority stores the value.
3. The owner explicitly requests a fixed-destination provider check.
4. Hub records accepted, rejected, unavailable, quota, or unsupported evidence against the credential version.

## Discover and call an MCP tool

1. Offline `integration-hub mcp find` searches local reviewed metadata.
2. An explicit schema refresh contacts the selected public endpoint.
3. The operator reviews tool name, schema, destination, and safety hints.
4. One bounded call is sent; the CLI stores an outcome receipt without arguments or response content.

## Manage public MCP health

Web Console reads saved receipts. A human Check action contacts the shown endpoint and lists tools without invoking them or sending Hub credentials. Health evidence distinguishes launcher, auth, protocol, tool surface, freshness, and call outcome.

## Google Mail

OAuth attempts bind state, nonce, verifier, and scopes to a verified owner. The owner reviews and selects a candidate, then binds it to Mail. Gmail operations recheck owner, current binding, credential version, and scopes before each bounded provider call.
