# Workflow export preflight

Client Rehearsal owns this package. Its API and CLI share the export document parser and exact JSON Pointer connection checks here. The package uses Go's standard library. It has no runtime, network, credential, import, persistence or execution dependency.

Provide an explicit local node catalog to check versions. The catalog describes its named reference distribution, not an installed target. The separate Client Rehearsal simulator performs deeper graph and execution-shape checks.
