# Security — Portal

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

## Auth And Authorization

The generated template does not include an auth provider. Add auth only
when product requirements identify protected data or user-specific
behavior. UI and CLI must not enforce business authorization locally;
authorization belongs at the API/service layer.

## Devices In The Home Network

Portal's page server also hands out every running app under `/apps/<name>/`,
with changes and WebSockets, to a caller nobody signed in. So it answers only:

- this computer, at any of its own addresses. The tunnel connects from here, and
  its own sign-in stands in front of it.
- the devices the person chose for Portal in the host safeguard
  `local_service_admission`. The firewall is set from the same choice.

Everyone else gets a 403 for every path, before the API or an app hears of the
request (`ui/server/homeAccess.js`). Only the address of the connection counts,
never a header. With no choice, or one that cannot be read, no other device gets
in. A changed choice counts within five seconds.

A chosen device may do what a person at this computer may do. Apps can tell it
apart: `X-Forwarded-For` holds its address, and what the device writes there
itself is dropped. `authn.FromThisComputer` in api-core reads that.

`go run ./cmd/home-devices` in `api/` says who is let in now, also while Portal is
stopped.

Limits:

- An address is no proof of which device has it. A device that takes the TV's
  address gets in.
- A choice holds one address. When the router gives the TV another one, neither
  the firewall nor Portal follows. Reserve the TV's address in the router.
- The safeguard exists on Linux only. Elsewhere nobody can be chosen, so Portal
  answers only its own computer.
- `vrooli setup` keeps withdrawn firewall permissions where Portal cannot read
  them. Such a device is stopped by the firewall, not by Portal.

## Secrets

| Secret | Source | Required? | Details |
|---|---|---|---|
| None by default | n/a | no | Add entries when resources or third-party APIs require secrets. |

## Threat Model

| Risk | Impact | Mitigation | Status |
|---|---|---|---|
| Unsafe file upload handling | Malicious or oversized upload could affect storage. | Multipart handler validates metadata and BlobStore seam isolates bytes. | template-reference |
| Strange device in the home network | It could open and change every running app. | Only chosen devices are answered; see [Devices In The Home Network](#devices-in-the-home-network). | mitigated, by address |
| Missing auth for product data | User/customer data could be exposed if added without access control. | Add API-layer auth before storing protected data. | deferred |

## Security Gaps

| Gap | Severity | Revisit Trigger |
|---|---|---|
| No product-specific data classification | medium | Fill after PRD/domain map defines real data. |
| No auth model | conditional | Required before protected or multi-user data. |

## Cross-References

- [`../concepts/DATA.md`](../concepts/DATA.md) — data ownership and retention
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — external services and secrets
- [`ERROR-HANDLING.md`](ERROR-HANDLING.md) — error response behavior
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved security debt
