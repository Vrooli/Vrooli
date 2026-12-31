# Decisions — Vrooli Mail

This document records durable decisions and tradeoffs future agents
should not accidentally relitigate.


Use this document when a choice:

- affects multiple files or future agents,
- rejects a plausible alternative,
- changes architecture, deployment, data, security, monetization, or
  testing direction,
- needs a revisit trigger.

Routine implementation log entries belong in [`PROGRESS.md`](PROGRESS.md).
Known unresolved issues belong in [`PROBLEMS.md`](PROBLEMS.md).

## Decision Log

| Date | Decision | Context | Consequences | Revisit Trigger |
|---|---|---|---|---|
| 2026-12-31 | **Keep the scenario name `vrooli-mail`; do not rename to `communications`.** The scenario now owns two channels (email and phone), so the name is narrower than the domain. | Renaming would touch the Go module path (`vrooli-mail`), the proto package (`vrooli.vrooli_mail.v1`), every import, the CLI/UI manifests, storage namespaces, service principals, and a concurrently-active UI workstream. The rename is not clean and would not keep every reference and test green in one change. | The scenario name stays; the domain widening is expressed in code (a `channels` package naming email and phone) and in these docs. A future rename is a separate, coordinated change. | A quiet window with no active UI/CLI workstream, or an operator decision to rename. |
| 2026-12-31 | **The phone channel is the second communications channel, added as a strangler seam beside email.** `api/internal/channels` names email (channel #1) and phone (channel #2); email is described, never re-implemented, so every existing email behavior and test is preserved. | The recommendation (`WS-43`) is to generalize `vrooli-mail` into a multi-channel capability without a big-bang rewrite. The provider-agnostic `Account{provider, address, binding}` shape already fits a phone account. | Phone storage (`phone_accounts`, `phone_messages`, `phone_reader_status`), a `PhoneService` proto, REST webhook + setup-status endpoints, a macOS reader CLI verb, and a persona adapter are additive. Email code paths are untouched. | A channel that does not fit the account/ingest/code shape. |
| 2026-12-31 | **Verification codes are ephemeral and never stored as credentials.** | A code is a single-use, short-lived secret, not a rotating credential. Storing, logging, indexing, or rotating one widens an account-takeover window and creates false "logged in" states. | The phone code service extracts on demand under a narrow principal and returns only bounded metadata; it is never persisted, logged, or a rotation target. No credential rotation or purge is part of this work. | Never for codes; revisit only if a code must be audited, which it must not. |
| 2026-12-31 | **The macOS `chat.db` reader opens read-only and immutable and decodes `attributedBody`.** | On macOS Ventura+ (and especially macOS 26) the plain `message.text` column is NULL for most rows; a reader gating on `text IS NOT NULL` returns almost nothing. macOS 26 also blocks SQLite WAL locking on `chat.db` for non-Apple processes even with Full Disk Access. | The reader uses `?mode=ro&immutable=1` and a typedstream decoder. It is a best-effort adapter, never a gate: it needs Full Disk Access, an unlocked session, a signed-in Messages account, and (for SMS) iPhone forwarding. | A supported Apple API replaces `chat.db` reading. |

## Superseded Decisions

| Date | Superseded Decision | Replacement | Details |
|---|---|---|---|
| None yet. | n/a | n/a | Add when a durable decision is replaced. |

## Cross-References

- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system decisions
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved drift and debt
- [`PROGRESS.md`](PROGRESS.md) — completed work history
