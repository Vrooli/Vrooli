# API Endpoints — Scenario Authenticator

> **Current reference with explicit planned sections.** The live surface is
> generated from proto + `cli/manifest.json`; account/auth, MFA, sessions,
> JWKS, and health handlers are shipped. Sections or fields explicitly labelled
> planned describe deferred recovery, management, federation, API-key, or
> multi-realm capabilities. The exact as-built surface is generated from
> `packages/proto/schemas/scenario-authenticator/v1/<domain>/` and bound
> in [`cli/manifest.json`](../../cli/manifest.json); RPC method names,
> request/response field names, and error codes here should be kept aligned
> with the generated handlers and proto schemas.

Human-readable reference for the API. Once implemented, the
machine-readable source of truth is
[`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) — doc
generators, Postman collection builders, and SDK stubs read it directly,
and the CI gate fails if the JSON drifts from the registered handlers or
from the CLI commands it claims to mirror.

Wire shapes for every endpoint will live in
`packages/proto/schemas/scenario-authenticator/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients. Tests,
handlers, UI clients, and CLI handlers all consume generated types — no
hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
The thin REST edge (below) uses the template error envelope
(`packages/proto/schemas/scenario-authenticator/v1/errors/errors.proto`):

```json
{ "code": "<canonical_code>", "message": "<human readable>", "details": [...] }
```

Canonical REST codes: `invalid_request` (400), `unauthorized` (401),
`not_found` (404), `internal` (500). Add to the proto enum when a new
REST-exception failure mode appears.

## Architecture invariants (read before adding an endpoint)

scenario-authenticator is an **Identity Provider (IdP)**; adopting
scenarios are **Relying Parties (RPs)**. The contract these endpoints
realize is bound by hard invariants (PRD Appendix A–C):

- **Consumed API-to-API only.** There are no cross-origin browser calls
  anywhere in the model. A browser talks only to its own scenario's API;
  that API forwards same-origin if it must reach the authenticator (the
  pattern device-sync-hub uses today). RPs resolve scenario-authenticator
  by slug through `api-core/discovery`.
- **RPs verify tokens locally.** RPs fetch the JWKS once and verify
  RS256-signed tokens offline — they never call back per request. Token
  *validation* RPCs exist for diagnostics and opaque-token edge cases,
  not for the hot path.
- **Realm = tenant boundary.** Tokens are `aud`-scoped to a realm; a
  token minted for realm A is rejected by realm B's verifier. The default
  realm exists from day one (OT-P0-008).
- **Claims contract (carried over, do not break):** `user_id`/`sub`,
  `email`, `roles`, `iss: scenario-authenticator`, `aud` (realm).
  Algorithm locked to exactly **RS256** (reject `none`/HS confusion).
  Passwords hashed with **Argon2id**; only hashes and signed material at
  rest, never plaintext.

### Transport split — Connect everywhere except the REST edge

Everything is a Connect RPC **except** the narrow set of non-RPC web
standards that cannot be Connect calls. The complete REST edge is:

| REST endpoint | Why it must be REST | Tier |
|---|---|---|
| `GET /.well-known/jwks.json` | Public key set that RPs and standard JWT libraries fetch with a plain `GET`; a web standard, not an RPC. | P0 |
| `GET /api/v1/auth/oauth/{provider}/callback` | OAuth2/OIDC redirect target the upstream provider calls with a browser redirect; the shape is dictated by the provider. | P1 |
| `DELETE /api/v1/sessions/{id}` | Historical compatibility shape; the current implementation exposes `SessionsService/RevokeSession` instead and does not mount this REST route. | planned compatibility edge |
| `POST /api/v1/saml/{realm}/acs` | SAML Assertion Consumer Service the IdP POSTs to; a SAML web standard. | P2 |
| `GET /health`, `GET /api/v1/health` | Operational probe lifecycle systems and load balancers read without a Connect client. | shipped |

Every other endpoint in this document is a Connect RPC at
`POST /vrooli.scenario_authenticator.v1.<domain>.<Service>/<Method>`.

---

## System

### `GET /health` (shipped)

Service health check. Returns API readiness plus dependency status.
Also mounted at `/api/v1/health` for client callers. This is an
operational REST exception by design: lifecycle systems, load balancers,
and curl probes must be able to read it without a Connect client.

| | |
|---|---|
| **Auth** | None |
| **Response** | `Response { status: string, readiness: bool, service: string, timestamp: string, version: string, uptime_seconds: int64, dependencies: map<string, DependencyStatus> }` |
| **Errors** | None — always returns 200 with `status: "unhealthy"` if a dependency fails |
| **CLI** | `scenario-authenticator status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at
`packages/proto/schemas/scenario-authenticator/v1/health/health.proto`
and mirrors `api-core/health.Response` field-for-field. Dependency
status includes SQLite (storage seam) and the selected hot-state implementation.

---

## owner

`GET /api/v1/owner` and `POST /api/v1/owner/password`, plain JSON for an app's
sign-in. Rules: [the installation's owner](../internal/SECURITY.md#the-installations-owner).

## accounts (P0)

Accounts and credentials. Realm-scoped principals, Argon2id password
hashes, email-verification state, and password reset/recovery. Owns no
token minting (that is `tokens`) and no plaintext — only hashes at rest.
Proto: `…/v1/accounts/accounts.proto`.

> Error relay is faithful but **must not leak account existence** where
> that aids enumeration: registration of an existing email and a login
> with a bad password both surface a generic message; password-reset
> always returns success regardless of whether the email exists.

### `AccountsService/Register` — P0

Create a realm-scoped account and return the initial token pair.

| | |
|---|---|
| **Auth** | None (public; rate-limited + lockout-guarded) |
| **Request** | `RegisterRequest { realm: string (default realm if empty), email: string, password: string, username: string (optional) }` |
| **Response** | `RegisterResponse { account: Account, tokens: TokenPair }` |
| **Errors** | `invalid_argument` — bad email/weak password (faithful validation reason)<br>`already_exists` — email taken in realm (relayed without confirming existence where enumeration matters)<br>`internal` |
| **CLI** | `scenario-authenticator auth register --email <e> [--realm <r>] [--username <u>] [--password-stdin]` |

### `AccountsService/Login` — P0

Verify credentials and issue a token pair plus a tracked session.

| | |
|---|---|
| **Auth** | None (public; rate-limited + lockout-guarded) |
| **Request** | `LoginRequest { realm: string, email: string, password: string }` |
| **Response** | `LoginResponse { account: Account, tokens: TokenPair, mfa_required: bool, mfa_challenge: string }` |
| **Errors** | `unauthenticated` — invalid credentials (generic; no account-existence leak)<br>`failed_precondition` — account locked out<br>`internal` |
| **CLI** | `scenario-authenticator auth login --email <e> [--realm <r>] [--password-stdin]` |

When `mfa_required` is true the response carries no tokens; the client
completes `MfaService/VerifyChallenge` (see [mfa](#mfa-p1)) to obtain them.

### `AccountsService/GetCurrentUser` (planned)

Resolve the principal behind the presented access token.

| | |
|---|---|
| **Auth** | Bearer access token |
| **Request** | `GetCurrentUserRequest {}` |
| **Response** | `GetCurrentUserResponse { user: User }` |
| **Errors** | `unauthenticated` — missing/expired/invalid token |
| **CLI** | Not currently exposed. |

### `AccountsService/RequestPasswordReset` (planned)

Begin password recovery. Always returns success (no enumeration); a
single-use, expiring reset token is minted only if the email exists.

| | |
|---|---|
| **Auth** | None |
| **Request** | `RequestPasswordResetRequest { realm: string, email: string }` |
| **Response** | `RequestPasswordResetResponse { accepted: bool (always true) }` |
| **Errors** | `internal` |
| **CLI** | Not currently exposed. |

### `AccountsService/CompletePasswordReset` (planned)

Complete recovery with a valid, unexpired, single-use reset token; all
sessions for the principal are revoked on success.

| | |
|---|---|
| **Auth** | Reset token (in request body) |
| **Request** | `CompletePasswordResetRequest { token: string, new_password: string }` |
| **Response** | `CompletePasswordResetResponse { success: bool }` |
| **Errors** | `invalid_argument` — weak password<br>`failed_precondition` — invalid/expired/used token<br>`internal` |
| **CLI** | Not currently exposed. |

### `AccountsService/VerifyEmail` (planned)

Confirm an email address with a single-use verification token.

| | |
|---|---|
| **Auth** | Verification token (in request body) |
| **Request** | `VerifyEmailRequest { token: string }` |
| **Response** | `VerifyEmailResponse { success: bool }` |
| **Errors** | `failed_precondition` — invalid/expired token |
| **CLI** | Not currently exposed. |

#### `User` shape (planned)

| Field | Type | Notes |
|---|---|---|
| `id` | string (UUID) | `sub`/`user_id` in claims |
| `realm` | string | Owning realm (tenant boundary) |
| `email` | string | Realm-scoped; same email in another realm is a distinct principal |
| `username` | string | Optional |
| `roles` | `string[]` | Emitted as a token claim |
| `email_verified` | bool | |
| `created_at` | `google.protobuf.Timestamp` | |
| `last_login` | `google.protobuf.Timestamp` | |

## Management API (target contract; not fully shipped)

The authenticator must eventually expose a first-class management surface so
Relying Parties such as LPBS do not write identity tables or implement
parallel account administration. This section is a target contract. It is
not evidence that every method is present in the current proto or handler
set.

| Operation | Owner | Status | Required behavior |
|---|---|---|---|
| Search/list users | `identity` | planned | Realm-scoped filtering, pagination, and enumeration-safe authorization |
| Lock/unlock user | `identity` | planned | Immediate login rejection, reason/audit metadata, and explicit admin capability |
| Initiate credential reset | `identity` | planned | One-time reset flow; management caller never receives or stores a password |
| Reset/revoke MFA | `mfa` | planned | Revoke enrolled factors or recovery material, with step-up policy where configured |
| Revoke one/all sessions | `sessions` | partial/target | Preserve owner self-service and add explicit target-user admin scope |
| Assign/revoke role or capability | `authorization` | partial/target | Validate realm and catalog constraints; emit audit events |
| Query identity audit events | `audit` | partial/target | Filter by realm, actor, target, operation, and time range |

### Management call rules

- A product API authenticates to this surface server-to-server through the
  generated Connect client and `api-core/discovery`.
- The product first authorizes its own administrator and passes explicit actor
  and target context. A product-admin role is not automatically an
  identity-admin role.
- The authenticator performs the final identity-management authorization,
  writes its own audit event, and returns a typed result.
- Browser clients never receive a management credential and never call this
  surface cross-origin.
- If a method is unavailable, the product reports the operation as
  unsupported instead of reaching into authenticator storage.

This contract supports both an installation-local LPBS dependency and a
hosted LPBS provider. The realm and deployment topology remain explicit; a
local realm is not silently promoted to a global hosted account database.

---

## tokens (P0)

Token issuance + RS256 signing + JWKS publication + rotating
refresh-token families with reuse detection. Owns the load-or-generate
signing keypair persisted to the storage root. Proto: `…/v1/tokens/tokens.proto`.

### `GET /.well-known/jwks.json` (REST edge) — P0

The published JSON Web Key Set. RPs and standard JWT libraries fetch this
once and verify RS256 tokens **locally and offline** — this is the
keystone of the local-verify contract. Exposes only the public key(s).
Also mounted at `/api/v1/auth/jwks` for the carried-over consumer path.

| | |
|---|---|
| **Auth** | None (public by design) |
| **Response** | Standard JWKS document: `{ keys: [ { kty, kid, alg: "RS256", use: "sig", n, e } ] }` |
| **Errors** | `500 internal` — key load failure |
| **CLI** | Not currently exposed; fetch the REST endpoint directly. |

```bash
curl "http://localhost:${API_PORT}/.well-known/jwks.json"
```

### `AccountsService/Refresh` — P0

Exchange a refresh token for a new access/refresh pair (rotation).
Presenting an already-rotated (reused) refresh token revokes the **entire
token family** and writes an audit event (reuse detection, OT-P0-003).

| | |
|---|---|
| **Auth** | Refresh token (in request body) |
| **Request** | `RefreshRequest { refresh_token: string }` |
| **Response** | `RefreshResponse { tokens: TokenPair }`; `TokenPair.audience` identifies the preserved resource audience. |
| **Errors** | `unauthenticated` — invalid/unknown refresh token<br>`failed_precondition` — reused token (family revoked)<br>`internal` |
| **CLI** | `scenario-authenticator auth refresh --refresh-token <t>` |

### `AccountsService/Validate` — P0

Server-side validation of an access token (diagnostics / opaque-token
edge cases). **Not the RP hot path** — RPs verify locally via JWKS. Honors
the token blacklist and realm `aud` scoping; rejects `none`/HS confusion.

| | |
|---|---|
| **Auth** | None (token supplied in request) |
| **Request** | `ValidateRequest { token: string, expected_aud: string (optional realm check) }` |
| **Response** | `ValidateResponse { valid: bool, claims: Claims }` |
| **Errors** | Never errors on an invalid token — returns `valid: false`; `internal` only on infra failure |
| **CLI** | `scenario-authenticator auth validate --access-token <t>` |

### `AccountsService/SetRoles` — local administration

Replaces an account's coarse realm roles. The caller must carry the `admin`
role; targeting another account is never inferred from matching email or
subject text. The service prevents the last realm administrator from removing
the administrator role.

| | |
|---|---|
| **Auth** | Administrator access token |
| **Request** | `SetRolesRequest { access_token: string, principal_id: string (optional), roles: string[] }` |
| **Response** | `Account` |
| **Errors** | `unauthenticated`, `failed_precondition` for last-admin protection |
| **CLI** | `scenario-authenticator auth set-roles --access-token <t> --principal-id <id> --roles user,admin` |

#### `Claims` shape (carried over — do not break)

| Claim | Type | Notes |
|---|---|---|
| `sub` / `user_id` | string | Principal id |
| `email` | string | |
| `roles` | `string[]` | RP trusts these for coarse realm roles |
| `scopes` | `string[]` | P1 — per-realm scope claims |
| `iss` | string | Always `scenario-authenticator` |
| `aud` | string | Realm audience; verifier rejects a mismatched `aud` |
| `exp` / `iat` | int64 | Standard JWT timestamps |

---

## sessions (P0)

Server-tracked sessions backed by the configured hot-state store; list, per-session
revoke, and "log out everywhere". Proto: `…/v1/sessions/sessions.proto`.

### `SessionsService/ListSessions` — P0

List active sessions for the caller (or, for an admin, a target user /
all sessions in scope).

| | |
|---|---|
| **Auth** | Bearer access token |
| **Request** | `ListSessionsRequest { access_token: string }` |
| **Response** | `ListSessionsResponse { sessions: Session[] }` |
| **Errors** | `unauthenticated`, `internal` |
| **CLI** | `scenario-authenticator sessions list --access-token <t>` |

### `SessionsService/RevokeAuthorizedSession` — local administration

Revoke one session after verifying that the token owns it or carries the
realm administrator role. Missing sessions are idempotent.

| | |
|---|---|
| **Auth** | Bearer access token (owner or admin) |
| **Request** | `RevokeAuthorizedSessionRequest { access_token: string, session_id: string }` |
| **Response** | `RevokeSessionResponse` |
| **Errors** | `unauthenticated` — invalid token or unauthorized target<br>`internal` |
| **CLI** | `scenario-authenticator sessions revoke-authorized --access-token <t> <session-id>` |

### `SessionsService/RevokeSession` — internal compatibility

This idempotent session-id-only RPC remains solely for the device-sync-hub
un-pair path during migration. User-facing administration must use
`RevokeAuthorizedSession`, which performs server-side authorization.

### `AccountsService/RevokeMachineAccount` — local administration

Removes a machine/principal binding for the caller, or for another account
when the caller is an administrator. It is idempotent and emits a durable audit
record.

| | |
|---|---|
| **Auth** | Owner or administrator access token |
| **Request** | `RevokeMachineAccountRequest { access_token: string, machine_id: string, local_principal: string, principal_id: string (optional) }` |
| **Response** | `RevokeMachineAccountResponse { revoked_count: int64 }` |
| **Errors** | `unauthenticated` — invalid token or unauthorized target<br>`internal` |
| **CLI** | `scenario-authenticator auth revoke-machine-account --access-token <t>` |

### `DELETE /api/v1/sessions/{id}` (planned compatibility edge)

This historical REST shape is not mounted by the current implementation.
The current cross-scenario contract is the Connect `SessionsService/RevokeSession`
procedure above; consumers must migrate to that generated client.

| | |
|---|---|
| **Auth** | Bearer access token (owner or admin) |
| **Path params** | `id` — session identifier |
| **Response** | `{ success: true, message: string }` |
| **Errors** | `404 not_found`, `403` (insufficient permissions), `500 internal` |
| **CLI** | `scenario-authenticator sessions revoke <session-id>` |

### `SessionsService/RevokeAllSessions` (log out everywhere) — P0

Revoke every session for the principal (e.g. after a password change).

| | |
|---|---|
| **Auth** | Bearer access token |
| **Request** | `RevokeAllSessionsRequest { access_token: string }` |
| **Response** | `RevokeAllSessionsResponse { revoked_count: int64 }` |
| **Errors** | `unauthenticated`, `internal` |
| **CLI** | `scenario-authenticator sessions revoke-all --access-token <t>` |

### `AccountsService/Logout` — P0

End the current session and blacklist its access token.

| | |
|---|---|
| **Auth** | Bearer access token |
| **Request** | `LogoutRequest { access_token: string }` |
| **Response** | `LogoutResponse {}` |
| **Errors** | `unauthenticated`, `internal` |
| **CLI** | `scenario-authenticator auth logout --access-token <t>` |

#### `Session` shape

| Field | Type | Notes |
|---|---|---|
| `id` | string | |
| `user_id` | string | |
| `ip_address` | string | |
| `user_agent` | string | |
| `created_at` | `google.protobuf.Timestamp` | |
| `expires_at` | `google.protobuf.Timestamp` | |
| `expires_at` | `google.protobuf.Timestamp` | |

---

## realms (default bootstrapping; management API planned)

The tenant boundary. A realm is an isolated identity namespace with its
own user pool, branding, password policy, token TTLs, enabled methods,
and allowed redirect URIs. At P0 a single default realm exists and issues
`aud`-scoped tokens; full CRUD lands at P1. Proto: `…/v1/realms/realms.proto`.

### `RealmsService/GetRealm` — P0

Fetch a realm's public configuration (default realm at P0).

| | |
|---|---|
| **Auth** | Bearer access token (admin for full config; public subset for hosted login branding) |
| **Request** | `GetRealmRequest { id: string }` |
| **Response** | `GetRealmResponse { realm: Realm }` |
| **Errors** | `not_found`, `internal` |
| **CLI** | Not currently exposed. |

### `RealmsService/ListRealms` — P1

List realms (system admin).

| | |
|---|---|
| **Auth** | Bearer access token (system admin) |
| **Response** | `ListRealmsResponse { realms: Realm[] }` |
| **Errors** | `permission_denied`, `internal` |
| **CLI** | Not currently exposed. |

### `RealmsService/CreateRealm` — P1

Provision a new tenant realm (B2B per-customer or B2C per-product).

| | |
|---|---|
| **Auth** | Bearer access token (system admin) |
| **Request** | `CreateRealmRequest { slug, display_name, policy: RealmPolicy, branding: RealmBranding }` |
| **Response** | `CreateRealmResponse { realm: Realm }` |
| **Errors** | `invalid_argument`, `already_exists`, `internal` |
| **CLI** | Not currently exposed. |

### `RealmsService/UpdateRealm` — P1

Update per-realm policy, branding, token TTLs, enabled methods, redirect
URIs.

| | |
|---|---|
| **Auth** | Bearer access token (realm or system admin) |
| **Request** | `UpdateRealmRequest { id, policy?, branding?, token_ttls?, enabled_methods?, redirect_uris? }` |
| **Response** | `UpdateRealmResponse { realm: Realm }` |
| **Errors** | `not_found`, `invalid_argument`, `internal` |
| **CLI** | Not currently exposed. |

### `RealmsService/DeleteRealm` — P1

Delete a realm and its user pool (destructive; confirmation-gated in UI).

| | |
|---|---|
| **Auth** | Bearer access token (system admin) |
| **Request** | `DeleteRealmRequest { id: string }` |
| **Response** | `DeleteRealmResponse { success: bool }` |
| **Errors** | `not_found`, `failed_precondition` (default realm cannot be deleted), `internal` |
| **CLI** | Not currently exposed. |

#### `Realm` shape (planned)

| Field | Type | Notes |
|---|---|---|
| `id` | string | |
| `slug` | string | `aud` audience value |
| `display_name` | string | |
| `is_default` | bool | The single default realm |
| `policy` | `RealmPolicy` | Password rules, lockout thresholds, enabled methods |
| `branding` | `RealmBranding` | Logo, colors (rendered on hosted login at P1) |
| `token_ttls` | `TokenTtls` | Access + refresh TTLs |
| `redirect_uris` | `string[]` | Allowed OAuth/OIDC redirect targets |

---

## authorization (scope foundation shipped; role-definition API planned)

Role and scope *definitions* per realm and their assignment; emitted as
token claims. Fine-grained "can-they" enforcement is delegated to RPs
(a hosted policy engine is P2, OT-P2-004). Proto: `…/v1/authorization/authorization.proto`.

| RPC | Tier | Purpose | CLI |
|---|---|---|---|
| `ListRoles` | P0 | List realm roles (admin/user baseline). | Not currently exposed. |
| `CreateRole` | P1 | Define a realm role beyond admin/user. | Not currently exposed. |
| `DeleteRole` | P1 | Remove a realm role. | Not currently exposed. |
| `AssignRole` | P0 | Assign a role to a user. | Not currently exposed. |
| `RevokeRole` | P0 | Remove a role assignment. | Not currently exposed. |
| `ListScopes` | P1 | List realm scope definitions. | Not currently exposed. |
| `CreateScope` | P1 | Define a realm scope. | Not currently exposed. |
| `AssignScope` | P1 | Attach a scope to a role/user. | Not currently exposed. |

Common errors: `permission_denied` (non-admin), `not_found`,
`invalid_argument`, `internal`. Roles/scopes are surfaced as the `roles`
/ `scopes` token claims for RP consumption.

---

## audit (storage shipped; query API planned)

Append-only, queryable log of security-relevant events (sign-in,
sign-out, token-family revoke, MFA changes, admin actions). Proto: `…/v1/audit/audit.proto`.

### `AuditService/QueryEvents` — P0

Query audit events with filters, newest-first, per realm.

| | |
|---|---|
| **Auth** | Bearer access token (admin) |
| **Request** | `QueryEventsRequest { realm: string, user_id: string (optional), action: string (optional), since: Timestamp (optional), limit: int32 }` |
| **Response** | `QueryEventsResponse { events: AuditEvent[], total: int32 }` |
| **Errors** | `permission_denied`, `internal` |
| **CLI** | Not currently exposed. |

#### `AuditEvent` shape (planned)

| Field | Type | Notes |
|---|---|---|
| `id` | string | |
| `user_id` | string | May be empty for pre-auth events |
| `action` | string | e.g. `user.logged_in`, `token.family.revoked` |
| `ip_address` | string | |
| `user_agent` | string | |
| `success` | bool | |
| `metadata` | `map<string,string>` | Event-specific detail |
| `created_at` | `google.protobuf.Timestamp` | |

---

## mfa (P1)

Second factors: TOTP enrollment/challenge/recovery codes. Proto:
`…/v1/mfa/mfa.proto`.

| RPC | Tier | Purpose | CLI |
|---|---|---|---|
| `BeginEnrollment` | shipped | Begin TOTP enrollment; returns a short-lived QR-compatible provisioning URI. | `mfa begin-enrollment --access-token <t>` |
| `ConfirmEnrollment` | shipped | Confirm enrollment with a code; returns recovery codes once. | `mfa confirm-enrollment --access-token <t> --enrollment-id <id> --totp-code <c>` |
| `RemoveEnrollment` | shipped | Remove TOTP and invalidate its recovery codes. | `mfa remove-enrollment --access-token <t>` |

Per-realm enforcement policy lives on `realms.mfa_required`. Login returns a
short-lived challenge without tokens when an account is enrolled; a valid TOTP
or single-use recovery code is required before token issuance. Common errors:
`unauthenticated`, `failed_precondition`, and `internal`.

---

## federation (P1 social → P2 SAML/OIDC-provider)

Inbound external identity. OAuth2/OIDC social providers (Google, GitHub,
Microsoft) with account linking at P1; SAML and OIDC-provider mode at P2.
OAuth CSRF state lives in the configured hot-state store. Proto: `…/v1/federation/federation.proto`.

### `FederationService/ListProviders` — P1

List the realm's configured/enabled social providers.

| | |
|---|---|
| **Auth** | None (public; drives hosted-login provider buttons) |
| **Request** | `ListProvidersRequest { realm: string }` |
| **Response** | `ListProvidersResponse { providers: Provider[] }` |
| **CLI** | Not currently exposed. |

### `FederationService/StartOAuth` — P1

Begin a social sign-in: mints CSRF state (stored in the configured hot-state store with a short
TTL) and returns the upstream authorization URL the caller redirects to.

| | |
|---|---|
| **Auth** | None |
| **Request** | `StartOAuthRequest { realm: string, provider: string, redirect_uri: string (must be allow-listed on the realm) }` |
| **Response** | `StartOAuthResponse { authorization_url: string, state: string }` |
| **Errors** | `invalid_argument` — unknown/disabled provider or non-allow-listed redirect<br>`internal` |
| **CLI** | Not currently exposed. |

### `GET /api/v1/auth/oauth/{provider}/callback` (REST edge) — P1

The redirect target the upstream provider calls (browser redirect). The
shape — `?code=…&state=…` query params — is dictated by the provider, so
this is a REST web-standard exception, not an RPC. Validates CSRF
`state`, exchanges the code, finds-or-links the account, and completes
the sign-in.

| | |
|---|---|
| **Auth** | None (CSRF-protected by `state`) |
| **Path params** | `provider` — `google` / `github` / `microsoft` |
| **Query** | `code`, `state` |
| **Errors** | `400 invalid_request` — invalid/expired `state` or missing `code`<br>`500 internal` — token exchange / userinfo failure |

### `POST /api/v1/saml/{realm}/acs` (REST edge) — P2

SAML 2.0 Assertion Consumer Service. The IdP POSTs the SAML response
here; a SAML web standard, so REST. (P2; deferred.)

---

## apikeys (P1)

Non-human principals: hashed API keys and the client-credentials grant
so machine/service callers authenticate without a human session. Proto:
`…/v1/apikeys/apikeys.proto`.

### `ApiKeysService/CreateApiKey` — P1

Create an API key. The plaintext key is returned **once** on creation;
only its hash is stored.

| | |
|---|---|
| **Auth** | Bearer access token |
| **Request** | `CreateApiKeyRequest { name: string, scopes: string[], expires_in_days: int32 (0 = no expiry) }` |
| **Response** | `CreateApiKeyResponse { id: string, name: string, key: string (shown once), scopes: string[], expires_at: Timestamp }` |
| **Errors** | `invalid_argument` — missing name<br>`internal` |
| **CLI** | Not currently exposed. |

### `ApiKeysService/ListApiKeys` — P1

List the caller's non-revoked API keys (never returns the secret).

| | |
|---|---|
| **Auth** | Bearer access token |
| **Response** | `ListApiKeysResponse { keys: ApiKey[] }` |
| **CLI** | Not currently exposed. |

### `ApiKeysService/RevokeApiKey` — P1

Revoke an API key by id (ownership-checked).

| | |
|---|---|
| **Auth** | Bearer access token (owner) |
| **Request** | `RevokeApiKeyRequest { id: string }` |
| **Response** | `RevokeApiKeyResponse { success: bool }` |
| **Errors** | `not_found` — unknown/already-revoked key<br>`internal` |
| **CLI** | Not currently exposed. |

### `ApiKeysService/IssueClientToken` (client-credentials grant) — P1

Exchange an API key (client credentials) for a short-lived access token
carrying the key's scopes — no human session involved.

| | |
|---|---|
| **Auth** | API key (in request) |
| **Request** | `IssueClientTokenRequest { api_key: string, realm: string }` |
| **Response** | `IssueClientTokenResponse { access_token: string, expires_at: Timestamp }` |
| **Errors** | `unauthenticated` — invalid/expired/revoked key<br>`internal` |
| **CLI** | Not currently exposed. |

---

---

## Adding a new endpoint

Once the first real domain is green, adding an endpoint follows the
standard proto-first flow:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/scenario-authenticator/v1/<domain>/`. Prefer a
   Connect RPC; only use a REST path when it is one of the documented web
   standards (JWKS, OAuth/OIDC callback, or SAML ACS). Run `make generate`.
2. Implement the generated handler method in
   `api/handlers/<domain>/connect_handler.go`; keep it thin (business
   logic lives in the service, not the handler — see the carried-over
   crypto invariants in [`../internal/SECURITY.md`](../internal/SECURITY.md)).
3. Update endpoint metadata in `api/handlers/<domain>/module.go`.
4. Bind the CLI mirror (or list it in `omitted[]` with a reason) in
   [`cli/manifest.json`](../../cli/manifest.json) — the single source of
   truth for the CLI surface.
5. Run `make endpoints`; do not edit
   [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) by hand.
6. Update this document and add tests for the touched layers.
7. Add a row to [`../internal/SEAMS.md`](../internal/SEAMS.md) if you
   introduced a new test-substitutable interface.

The CI gate enforces endpoint-manifest freshness and the API↔CLI mapping
contract (every Connect endpoint is bound or omitted in `cli/manifest.json`).

## Cross-references

- [`cli-commands.md`](cli-commands.md) — CLI commands that mirror these endpoints
- [`configuration.md`](configuration.md) — env vars, signing-key path, realm/policy knobs
- [`ui-manifest.md`](ui-manifest.md) — the UI surface that composes these domains
- [`../concepts/DOMAINS.md`](../concepts/DOMAINS.md) — domain ownership map
- [`../../PRD.md`](../../PRD.md) — operational targets + Appendix (IdP/RP, realms, invariants)
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — handler/service/repository seams
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — RS256/JWKS/Argon2id posture
