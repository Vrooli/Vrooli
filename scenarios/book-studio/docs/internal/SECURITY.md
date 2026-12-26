# Security — Book Studio

This document records the scenario's security and privacy posture.
Update it before adding auth, user data, external APIs, payment flows,
secrets, or sensitive business data.


Use this document to answer:

- What sensitive data exists?
- How is access controlled?
- Where do secrets come from?
- Which threats are known and how are they mitigated?

## Data Sensitivity

| Data | Sensitivity | Owner | Details |
|---|---|---|---|
| _(your product data)_ | classify per PRD | owning domain | Replace with real scenario data classification. |

<!-- EXAMPLE-DOMAIN:notes START -->
The shipped worked-example `notes` domain carries placeholder data only
(removed by `template-manager detemplate`):

| Data | Sensitivity | Owner | Details |
|---|---|---|---|
| Template notes data | low | notes reference | Local development data only; replace with real scenario data classification. |
| Attachment bytes | unknown | notes reference | Treat as potentially sensitive if retained in product scope. |
<!-- EXAMPLE-DOMAIN:notes END -->

## Auth And Authorization

Book Studio intentionally runs as a local, single-operator scenario with **no
authentication or sign-in gate**, matching Video Studio. `.vrooli/service.json`
declares no `authentication` profile, the API mounts no auth middleware or
`/api/session` endpoint, and the UI and CLI talk directly to the local API.
Write records use the local actor label `local`. This is an operator-specified
access posture for local development and proof review; if Book Studio is ever
exposed beyond the local operator host, add an explicit authentication profile
at the service boundary before doing so. Do not add scenario-level auth back
into the local workflow without a product decision to change this posture.

## Secrets

| Secret | Source | Required? | Details |
|---|---|---|---|
| None by default | n/a | no | Add entries when resources or third-party APIs require secrets. |

## Threat Model

| Risk | Impact | Mitigation | Status |
|---|---|---|---|
| Unsafe file upload handling | Malicious or oversized upload could affect storage. | Multipart handler validates metadata and BlobStore seam isolates bytes. | template-reference |
| Missing auth for product data | User/customer data could be exposed if the local port is exposed beyond the operator host. | Local-only scenario posture matches Video Studio; add an authentication profile if it is ever exposed externally. | accepted local posture |

## Security Gaps

| Gap | Severity | Revisit Trigger |
|---|---|---|
| No product-specific data classification | medium | Fill after PRD/domain map defines real data. |
| No auth model | accepted-local | Revisit only if Book Studio is exposed beyond the local operator host or becomes multi-user. |

## Cross-References

- [`../concepts/DATA.md`](../concepts/DATA.md) — data ownership and retention
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — external services and secrets
- [`ERROR-HANDLING.md`](ERROR-HANDLING.md) — error response behavior
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved security debt
