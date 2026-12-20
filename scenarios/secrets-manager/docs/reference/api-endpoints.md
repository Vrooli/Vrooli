# API Endpoints — Secrets Manager

## System

### `GET /health`

Returns lifecycle and dependency posture. `GET /api/v1/health` is the API-prefixed form for UI consumers.

## Domain Endpoints

| Area | Routes | Purpose |
|---|---|---|
| Credentials | `/api/v1/credentials/secrets/status`, `/validate`, `/provision` | Metadata-only coverage, validation, and stdin-guarded provisioning through the credential authority |
| Security | `/api/v1/security/scan`, `/compliance`, `/vulnerabilities` | Scan and posture reporting |
| Resources | `/api/v1/resources/{resource}` | Resource detail and strategy mutation |
| Deployment | `/api/v1/deployment/secrets`, `/readiness` | Bundle-safe strategy manifests |
| Scenarios | `/api/v1/scenarios`, overrides routes | Inventory and strategy overrides |
| Operations | orientation, campaigns, allowlist, watchlist, receipt signing | Operator workflows and supporting controls |
| Password manager | `/api/v1/vaults`, `/api/v1/grants`, `/api/v1/access-requests`, `/api/v1/assurance`, `/api/v1/audit`, `/api/v1/recovery/status`, `/api/v1/recovery/activate` | Encrypted vault metadata, bounded delegation, one-time assurance, safe activity, recovery evidence, and epoch-bound recovery activation |
| Workspace security | `/api/v1/enrollment/*`, `/api/v1/members`, `/api/v1/machine-principals` | One-time owner bootstrap plus workspace-scoped member roles and revocation; owner/admin manage membership and one-time hashed machine enrollment, viewers remain metadata-only, and security operators read audit metadata |
| Sources | `/api/v1/sources`, `/api/v1/sources/{id}/health`, `/api/v1/vaults/{vault}/items/{id}/source-binding` | Explicit provider registration, capability declarations, and item bindings; unadapted external providers report `unavailable` without fallback reads |
| Native host | `/api/v1/native-host/enroll`, `/api/v1/native-host/unlock`, `/api/v1/native-host/fill`, `/api/v1/native-host/revoke` | Installed-host transport plus owner authentication; exact origin, grant, field, and item-revision checks precede a one-field fill |
| Credential use | `/api/v1/credential-use/browser/*`, `/api/v1/credential-use/ssh/*` | Origin/document-bound browser login through a trusted executor and destination/principal-bound SSH signing; values and private keys stay inside the authority boundary |

Access requests are durable authority records. `POST /api/v1/access-requests` accepts an
optional `Idempotency-Key`; retries from the same workspace and requester return the
original request, while a changed scope returns `revision_conflict`. `GET
/api/v1/access-requests/{id}` resumes a request after a service restart, and `POST
/api/v1/access-requests/{id}/wait` provides a bounded server-side wait for the terminal
state. States are `pending`, `approved`, `denied`, and `expired`; a second concurrent
decision returns `decision_conflict`, and the request digest is required for approval
or denial.

Secret values and authority management credentials are not response fields.

Broker sessions are created only from grants with a pinned `target` origin. The
HTTP adapter resolves and pins destination addresses at session creation,
accepts read-only `GET` or `HEAD` operations with a small header allowlist,
rejects redirects, caps request and response bodies, and replaces the exact
credential plus common encoded forms in the projected response. Set
`one_use: true` for a capability that is consumed by its first operation;
otherwise the session remains bounded by its expiry and grant status.

Credential-use sessions require an `inject` grant for browser login and a
`sign` grant for SSH. Browser sessions bind the exact normalized origin,
selected account, and document identity. Navigation to another origin or a
changed document requires new authorization. The protected Device Control session rejects
arbitrary evaluation, extraction, cookie/storage access, and secret-field
reads. A trusted executor receives the fields only for fill and receives a
clear request after a failed submission. TOTP generation occurs inside that
trusted executor path. Secrets Manager sends each operation through the
private Device Control socket. If the owner is unavailable, browser sign-in
stops without revealing the credential. SSH signing returns only the
algorithm and encoded signature, with destination, principal, lifetime, grant,
vault-lock, and revocation checks applied before each signature.

Pages can observe fields they receive during their own login flow. This
boundary therefore does not claim model isolation or arbitrary account-action
restriction; it constrains the agent-facing executor surface and closes local
handles on expiry, vault lock, grant revoke, and run completion.

### Protected browser login

Open `/access?browserRun=<run-uuid>` on the trusted Secrets Manager site.
A link identifies a run and confers no authority. Verify the run ID independently,
sign in, unlock the personal vault, then choose a saved HTTPS login or add one.
Review the displayed site and select **Allow for 15 minutes**. The owner can
revoke this grant from Access. Never put credentials in links, CLI arguments
or messages.

The optional record count path permits one additional kind of read. Enter a
known read-only path on the selected site only if the run should be able to
count records there. It must begin with a slash and contain only lowercase
letters, digits, hyphens, underscores and single path separators, up to 160
characters. The driver performs a GET with the protected session and refuses
redirects. Only a top-level JSON array of at most 10,000 records is supported.
The returned count covers that response alone, including any pagination limit.
The agent cannot supply an alternate path or retrieve records.

The verified run uses `secrets-manager browser open --json` with `--origin`,
a same-origin `--target-url`, and `--selectors` such as
`'{"username":"#username","password":"#password"}'`. Supply
`--submit-selector` only when login submission is authorized, and
`--success-selector` for a unique ID on the destination page. Automatic lookup
requires one matching direct, unexpired grant for that run and origin. If there
is ambiguity or the workspace listing reached its 200-row cap, specify
`--grant-id`, `--item-id`, and `--account` together.

Use the returned session ID with `secrets-manager browser act --session-id
<ID> --action fill`, then `submit` once and `confirm` to check for the marker.
An uncertain submission must never trigger an automatic retry. A marker match
only confirms what the page displayed. After a match, `--action count-records`
uses the separate owner permission. Close with `secrets-manager browser
close --session-id <ID>`. The session provides no general browsing or cookie
export. Start Device Control on the same host for protected browser use.
The private owner routes under `/api/v1/browser/protected/session/` are
service operations. Clients should use Secrets Manager's credential-use
endpoints and never supply a browser driver URL or lease.

Recovery activation requires an owner/admin, fresh action-bound assurance for
`recovery:activate`, and the current recovery epoch. It advances that epoch,
invalidates old use capabilities, and quarantines restored grants for explicit
reauthorization. Recovery status reports the epoch and separate backup/restore
evidence; it does not claim replacement-host usability from a checksum alone.

## Adding A New Endpoint

Add the handler to its capability route group in `api/server.go`, add handler tests, update `.vrooli/endpoints.json` through `make endpoints`, and document the stable contract here.

## Cross-References

- [CLI Commands](cli-commands.md)
- [Error Handling](../internal/ERROR-HANDLING.md)
