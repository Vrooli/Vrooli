# Decisions

## Credential values belong to Credential Authority

Hub stores only opaque references and owner-scoped metadata. This prevents catalog, status, logs, and consumer APIs from becoming alternate secret stores.

## Discovery does not imply support

API Library may index third-party directory listings and OpenAPI sources with provenance and trust status. Only a reviewed local connector catalog entry plus Hub implementation creates an actionable connection.

## Health evidence is layered

Launcher, local credential availability, provider acceptance, protocol negotiation, tool surface, and tool call outcome are separate facts. A green lower layer cannot imply authorization at a higher layer.

## Owner changes require verified humans

Agent grants may enable narrowly scoped metadata reads or declared consumer calls. They do not substitute for human consent to connect, rotate, revoke, bind, or send mail.
