# Security — Secrets Manager

## Assets

The protected assets are vault keys, encrypted item payloads, usernames and
origins, provider bootstrap credentials, grants, assurance tokens, and audit
integrity. Metadata-only responses may identify an item but never contain its
secret fields.

## Boundaries

- Strict mode enforces identity and role checks. Open mode deliberately grants owner access to anyone who can reach the service, including the ability to unlock and reveal without a passphrase. Use disposable data and isolate the listener. Returning to Strict cannot recover disclosed values. See [configuration](../reference/configuration.md). Database-less in-memory mode exists only for unit tests.
- The development test-mode header grants nothing by itself. A marked request
  must be pinned to a live isolated test database, and it can never write host
  credentials, read repository files, use native messaging or start an agent
  (`api/test_mode_boundary.go`). New write routes are refused until classified.
- Vault payloads use AES-GCM with nonce and item-bound associated data.
- Lock blocks reveal and writes. Missing key material fails closed and does not
  remint a key.
- On the dedicated service, a platform registration can authorize unlock or a fresh decision for one job. Its encrypted record is bound to the origin and linked device. Both WebAuthn assertions require user verification. Unlock, enroll and approve challenges are single use and cannot be exchanged for one another. Closing the session invalidates pending approval challenges.
- Strict reveal requires fresh, operation-bound assurance and consumes it once.
- Grants separate use, reveal, export, injection, and signing. Current-snapshot
  membership is the default; dynamic membership must be explicit.
- Request digests prevent an approval for one scope from authorizing another.
- Activity records are metadata-safe and bounded.

## Threat responses

In Strict mode, prompt injection or arbitrary metadata cannot broaden a grant because the
authority evaluates typed operations, item scope, target, selector, and expiry.
Replay fails through one-time assurance and terminal request state. A stale
client revision receives a conflict. A locked or unavailable authority does
not return an empty success. A copied runtime-injected value remains the
consumer's responsibility and cannot be recalled by local revoke.

## Claims deliberately withheld

This product does not claim zero knowledge against the self-hosted authority
administrator, independent security audit completion, Safari support, mobile
native support, passkey-provider behavior, or payment-card autofill. Browser,
native-host, provider, backup-recovery, and commercial claims remain pending
until their owning validation produces evidence.

## Test evidence

Synthetic tests cover envelope authentication, exact-byte preservation,
field-scoped reveal, lock failure, revision conflicts, current-snapshot grants,
approval digest binding, terminal decisions, and SQLite persistence. Tests must
never use real account values or copy secrets into logs, screenshots, or generic
diagnostics.

A focused SQLite-backed recovery test also verifies that advancing the recovery
epoch denies use of existing in-process browser and SSH capabilities. The HTTP
activation boundary rejects unauthenticated, non-owner, missing-assurance, and
wrong-request-scope attempts without changing recovery state; the successful
owner path returns metadata only. This evidence uses fabricated fixtures and
does not qualify off-host credential-value recovery, production browser/SSH
integrations, or independent key custody.
