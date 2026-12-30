# Security — Personal Planner

## Purpose Of This Document

This document records the scenario's security and privacy posture.
Update it before adding auth, user data, external APIs, payment flows,
secrets, or sensitive business data.

This is the security and privacy contract for Personal Planner. It exists
to answer, for reviewers and future agents:

- What sensitive data exists and how sensitive is it?
- How is access controlled, per record, on every path?
- Where do secrets come from and where are they forbidden?
- Which threats are known, and which of the mitigations are actually
  built versus only designed?

The Planner API verifies the existing Vrooli identity and selects a private
database before dispatching a product request. The CLI presents a credential
for the Planner resource audience. Deployment bindings can link verified
provider subjects to the same account. Offline adoption preserves the
original database.

## Data Sensitivity

Personal Planner stores an honest model of a person's time, and much of
that model is genuinely private. Two categories deserve special care:
**personal planning data** (goals, commitments, effort estimates, delays,
forecasts, actuals, review notes — a detailed picture of what someone is
behind on and why) and **private external-calendar text** (imported event
titles, attendees, and locations that the user never authored inside this
product). Neither may cross a workspace boundary, and neither may leak
through a share.

| Data | Sensitivity | Owner | Details |
|---|---|---|---|
| Native planning records (goals, work items, milestones, commitments, allocations, actuals) | High | owning domain (goals/work/calendar/commitments/focus) | A truthful record of what a person committed to, what slipped, and why. Workspace-scoped (INV-01). |
| Forecasts, change records, review/learning insights | High | forecasts / review | Derived interpretation of the user's history; reveals risk and cause. Never a second authority; still private. |
| Imported external-calendar events (titles, attendees, locations, times) | High | integrations | Untrusted, private text the user did not author here. Subtracted from capacity but never surfaced through a share. |
| Provider access/refresh tokens | Secret | credential owner | Read-only external-calendar credentials. Never in records, logs, bundles, or exports. |
| Tokenized share URLs / share secrets | Secret | credential owner | Recipient-bound viewer access. Redacted from logs; excluded from exports. |
| Share grants (which fields, to whom) | Medium | sharing | Grant metadata, not the shared content itself; still workspace-scoped and revocable. |
| Appearance / availability / notification preferences | Low–Medium | workspace / notifications | Reveal habits and protected time; scoped like all other workspace data. |

## Auth And Authorization

- **Verified owner context.** The API accepts the kernel-verified Desktop
  owner and human identities verified by scenario-authenticator or the
  configured Cloudflare Access application. Provider, issuer, and verified
  subject select a private SQLite database. Explicit host bindings can
  link those identities to one canonical workspace. A request-supplied
  owner has no access effect.
- **Workspace isolation (INV-01).** The server mounts all current domain
  repositories over the selected database, so lookups and cross-domain
  joins operate on the same owner's rows. Calendar and Goals retain their
  existing verified owner predicates. Future jobs, exports, and share
  routes need verified authority and the same workspace binding.
- **Browser sessions.** Vrooli Desktop opens a private loopback browser
  through its existing OS-bound bridge. Managed browsers reach Planner on
  its separate HTTPS origin with the existing Access proof. Browser status
  reports the current workspace and issues no credentials. A workspace pin
  prevents stale tabs from crossing owners. Browser requests from sibling
  Portal apps and anonymous LAN clients cannot open a private workspace.
- **Default-mode local owner fallback.** With no provider configured, a
  caller at this computer without credentials opens the installation owner's
  workspace through the UI availability fallback. Forwarded, tunnel, or
  non-loopback callers are never given that fallback; remote reads, writes,
  and live feeds require verified owner identity.
- **Development leases.** The host-local routing service installs isolated
  Test Genie leases. Synthetic requests must present the exact active
  lease and are pinned to it. A missing or ended lease cannot fall through
  to an owner's database.
- **Sharing requires a verified, bound recipient.** The viewer is the
  independently authenticated account whose opaque Planner code was
  entered during grant creation. The share locator sits in a browser
  fragment. The viewer RPC uses the same private workspace pin check
  as owner requests, then reads the selected owner's grant and records
  through a read-only SQLite connection.
- **Sharing emits dedicated viewer DTOs (INV-12).** The server projects
  explicitly listed commitments and selected fields. Text comes from
  public wording supplied for that grant. The forecast contributes only
  a coarse current date. Promise history contributes only revised
  boundaries and dates. Viewer fetches are non-cacheable and recheck
  expiry and revocation. Each held read rechecks the recipient and grant.
  The cursor covers the recipient, owner, grant and permitted fields only.
  An edit to an unshared field leaves the cursor unchanged. Invalid, expired,
  revoked and mismatched grants produce the same unavailable response.
  Hiding the tab cancels the read and clears the projection. Returning
  requires a fresh check. Older servers without cursors use a 15-second
  refresh while visible.
- **Bounded requests.** Import, recurrence expansion, and request sizes
  are bounded so a single caller cannot exhaust the process (see
  "Threat Model").

## Secrets

Browser sessions are owned by the Vrooli runtime or upstream provider.
The following credential rules also apply to provider and sharing work:

| Secret | Source | Required? | Details |
|---|---|---|---|
| External-calendar provider tokens (access/refresh) | Credential storage owner | Conditional (only if a user connects a calendar) | Read-only scopes only. Stored in the credential owner, never in domain records, UI state, logs, analytics, frontend bundles, or exports. Refreshed through the owner. |
| Tokenized share URLs / recipient viewer secrets | Credential storage owner | Conditional (only if a user creates a share) | Never persisted into records or logs; excluded from all exports and native backups. |

Governing rules for all secrets:

- Secrets live in the credential owner and **nowhere else** — never in
  records, logs, analytics, frontend bundles, or exports (INV, plan §17,
  §23.3).
- **Redact query parameters** wherever a token could appear in a URL
  (provider callbacks, share links) before anything is logged.
- Native exports and backups explicitly **exclude** credentials, access/
  session tokens, and reusable share secrets. A restored connection
  requires reconnection; a restored share is inactive until re-granted.

## Threat Model

Status describes current enforcement and remaining design work.

| Risk | Impact | Intended mitigation | Status |
|---|---|---|---|
| Cross-workspace read (second identity reads another's plan) | High — full disclosure of private planning data | Verified owner database selected before every current product route. Future jobs and recipients must bind the same authority (INV-01). | HTTP isolation covered by the two-subject runtime test |
| Private cause leaks through a share (INV-12) | High — a viewer infers private events/attendees from a delayed commitment | Server-side DTOs from a recipient-bound allowlist; nested data and explanations masked; "Available time changed" copy; never CSS-hidden fields | designed |
| Secret exposure (provider tokens / share secrets in logs, bundles, exports) | High — account or share takeover | Secrets only in credential owner; query-param redaction; exports exclude secrets | designed |
| Prompt/markup injection via imported calendar text or task titles | Medium — untrusted text treated as instructions or rendered as active markup | Treat imported descriptions and titles as untrusted; sanitize or render as plain text; never interpret as instructions | designed |
| CSRF / cross-origin state change | Medium — a mutation triggered from another origin | Server checks browser fetch origin, and the private API verifies owner context before dispatch. | implemented |
| Malicious or forged provider callback | Medium — token bound to the wrong account, or an unsolicited callback | Provider callback bound to the initiating connection/state; only the initiating flow can complete a connection | designed |
| Over-broad provider scope (write/delete granted) | High — a bug or compromise could mutate a user's real calendar | Request read-only scopes; enforce read-only in the adapter as well; no provider mutation path exists in R1 | designed |
| Resource exhaustion via unbounded import/recurrence/request | Medium — denial of service or memory blowup | Bounded import size, bounded recurrence expansion, paginated history, bounded request sizes | designed |
| Stale share/credential reactivation on restore | Medium — a revoked share or expired token silently resumes | Restore never reactivates shares, credentials, or a running timer; connections require reconnection; shares require re-grant | designed |
| Unsafe file upload handling (notes example) | Low — malicious/oversized upload affects storage | Multipart handler validates metadata; BlobStore seam isolates bytes | template-reference (notes example only) |

## Security Gaps

Remaining privacy work includes real provider and cross-scenario account
bindings and recovery qualification.

| Gap | Severity | Revisit Trigger |
|---|---|---|
| Secret handling (credential owner, redaction) not implemented | High | With external-calendar integration and sharing (P08–P09). |
| Untrusted-text sanitization for imported events not implemented | Medium | With provider/ICS import (P08). |
| Provider callback and account binding remain unqualified on live infrastructure | Medium | With the provider connect flow (P08). |
| Read-only provider scope enforcement not implemented | High | With the first real provider adapter (P08). |
| Bounded import/recurrence/request limits not implemented | Medium | With import, recurrence expansion, and history endpoints (P08, P10). |
| Live recipient sharing, notification and restore authorization remain unqualified | High | When exercising the protected recipient and restore journeys. |

## Cross-References

- [`../concepts/DATA.md`](../concepts/DATA.md) — data ownership, retention, and privacy notes
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — external services, secrets, and credential owner
- [`../concepts/FLOWS.md`](../concepts/FLOWS.md) — sharing, provider, and notification flows
- [`ERROR-HANDLING.md`](ERROR-HANDLING.md) — error response behavior
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved security debt
