# Security and data handling

Identify the boundaries crossed by an import, review, backup or app delivery.

## Data Sensitivity

Unreleased marks, prompts, candidate references, draft copy and app metadata may be private. Backups may include discarded attempts and archived identities. Keep them in a location with access comparable to the live workspace.

## Auth And Authorization

Use the local operator model or an authorized Vrooli tunnel. The CLI allows anonymous local connections. Anyone who can reach mutation routes may affect managed state or app files. Keep direct API access within the intended trust boundary.

## Secrets

Provider keys belong in lifecycle-managed configuration. Avoid tokens in website input, prompts, URLs captured as evidence or shared CLI configuration. Inspect a portable export before sending it outside the workspace.

## Threat Model

| Boundary | Control |
|---|---|
| Website intake | Public HTTPS destinations, socket address checks, bounded downloads and redirect validation |
| Managed documents | Restricted identifiers, request size limits and exclusive approval creation |
| App writes | Validated scenario slugs, repository path resolution and rooted file operations |
| Images | Content type restrictions and sandboxed responses on managed and catalog asset routes |
| Optional services | DNS and store queries can disclose a proposed name. A second review sends selected guide fields to a local text model. |

## Security Gaps

The workspace is shared. It has no per-brand user permissions. Treat uploaded media and website text as untrusted. Version hashes detect file changes but do not authenticate the person making them. Use disposable scenario fixtures for mutation tests.

## Cross-References

[Data](../concepts/DATA.md) · [Integrations](../concepts/INTEGRATIONS.md) · [Runbook](../operations/RUNBOOK.md)
