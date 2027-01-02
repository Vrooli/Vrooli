# API Endpoints — Secrets Manager

## System

### `GET /health`

Returns lifecycle and dependency posture. `GET /api/v1/health` is the API-prefixed form for UI consumers.

### `GET /api/v1/shared/items`

Anyone who can reach this endpoint can read the names, IDs and types of active items explicitly shared with **Every agent**, plus the host credential inventory. Keep private information out of those names. Discovery works while the vault is locked. In Open testing mode each configured credential row also carries its value; in Strict mode the response is metadata only.

```json
{"items":[{"id":"example-id","name":"Example service","type":"login","who":"every_agent"}],"credentials":[{"identity":"vrooli/compute-manager","field":"digitalocean-api-token","label":"DigitalOcean token","required":false,"configured":true,"state":"configured","provider":"encrypted-file (host-bound/tpm2)"}]}
```

The `items` list is limited to the local personal vault, even in Open mode. Workspace headers and query parameters cannot change its scope. Trashing an item or reducing sharing removes it from subsequent responses. An empty list returns `{"items":[]}`. The `credentials` list reports the declaration identity, field, label, required flag, configured state and provider. A declaration may also carry the informational status flag `attention` (`rotation-advised`, `review` or `deprecated`), which the display surfaces show to the operator; it never causes a rotation, purge or delete. In **Open testing mode** the list also carries the `value` of every configured credential, so the operator can see and manage the real project keys from the same surface with no reveal ceremony. In **Strict mode** the `value` field is omitted and the response is metadata only. The list is identical on every origin — direct or through the secure tunnel — because the same host authority backs it; there is no origin-specific logic. When the host authority is unavailable, `credentials` is empty and `items` is unaffected.

### `PUT /api/v1/project-credentials/value`

Write one host credential value back to the host authority.

```json
{"identity":"vrooli/compute-manager","field":"digitalocean-api-token","value":"…"}
```

Open testing mode lets any caller who reaches the surface change a value; in Strict mode the surrounding owner-auth boundary still applies. The response never echoes the value: `{"identity":"…","field":"…","status":"configured"}`.

### `POST /api/v1/shared/browser`

Anyone who can reach the service may use an active **Every agent** login on
its saved HTTPS origin while the personal vault is unlocked. No identity
header or owner session is required. Choosing this sharing scope lets an
anonymous caller submit a login. Use a named rule to limit access to specific
agents. Anonymous use cannot enforce individual agent exclusions.

Send JSON with `Content-Type: application/json` and omit browser credentials.

```json
{"action":"fill","item_id":"example-id","origin":"https://example.test"}
```

The service opens the saved URL in a separate protected browser, fills standard
username and password fields, and returns `status` and a short-lived `session`.
Keep this capability in memory. A second POST with `{"action":"clear","session":"…"}`
or `{"action":"submit","session":"…"}` consumes it and closes the session.
Submit requires the original permission and item revision. Dispatch does
not confirm authentication. The form expires after at most two minutes.
The caller receives no cookies, secrets, page content or signed-in tab.
Use the [job workflow](../operations/JOBS.md) for named grants, API keys,
custom selectors and authorized post-login operations.

## Domain Endpoints

| Area | Routes | Purpose |
|---|---|---|
| Credentials | `/api/v1/credentials/secrets/status`, `/validate`, `/provision` | Metadata-only coverage, validation, and declared-key provisioning through the credential authority |
| Project credentials | `GET /api/v1/project-credentials` | Check the declared host credential inventory the CLI prints with `credentials list`: every project, scenario and resource declaration under the current host account. Returns identity, field, label, requirement, configured flag, declared consumers, state and the informational `attention` flag. Declarations do not establish that an app has read the current value. A failed check is distinct from a missing key. |
| Lock | `GET /api/v1/vaults/{vault}/status`, `POST /api/v1/vaults/{vault}/lock`, `POST /api/v1/vaults/{vault}/unlock` | Strict unlock requires a passphrase. Counts and Everyone out remain available while locked. |
| Password manager | `/api/v1/vaults`, `/api/v1/grants`, `/api/v1/access-requests`, `/api/v1/assurance`, `/api/v1/audit`, `/api/v1/recovery/status`, `/api/v1/recovery/activate` | Encrypted vault metadata, bounded delegation, one-time assurance, safe activity, recovery evidence, and epoch-bound recovery activation. Item types are `login`, `password`, `api_credential`, `secure_note`, `totp`, `ssh`, `card`, `bank`, `main_email` and `passkey`. The last four are owner-only. A passkey record references an authenticator by credential ID. The authenticator retains the signing key. |
| Versions | `GET /api/v1/vaults/{vault}/items/{id}/history`, `POST /api/v1/vaults/{vault}/items/{id}/history/{version}/restore` | Send the current `revision` to restore encrypted fields as a new revision of the same account and address. |
| Account maintenance | `GET/POST /api/v1/vaults/{vault}/items/{id}/rotation`, `POST /api/v1/credential-use/account-chore` | [Site adapters and invented fixture workflow](../operations/ACCOUNT-MAINTENANCE.md) for rotation, two-step sign-in and closure |
| Environment import | `POST /api/v1/vaults/{vault}/imports/env` | Preview names with `source`. Send `commit: true` and a passphrase to save each assignment as an owner-only API key. |
| Workspace security | `/api/v1/enrollment/*`, `/api/v1/members`, `/api/v1/machine-principals` | One-time owner bootstrap plus workspace-scoped member roles and revocation; owner/admin manage membership and one-time hashed machine enrollment, viewers remain metadata-only, and security operators read audit metadata |
| Sources | `/api/v1/sources`, `/api/v1/sources/{id}/health`, `/api/v1/vaults/{vault}/items/{id}/source-binding` | Explicit provider registration, capability declarations, and item bindings; unadapted external providers report `unavailable` without fallback reads |
| Mail code listener | `/api/v1/credential-use/mail/verification-code` | Built-in bounded wait for recent sign-in/confirmation codes through Mail; requires the owner code permission and the declared reader service principal |
| Private passkeys | `GET /api/v1/passkeys` and `POST` to its `enroll/start`, `enroll/finish`, `unlock/start`, `unlock/finish`, `approval/start`, `approval/finish` and `remove` paths | Strict dedicated service only. [Enrollment and removal](../operations/VAULT-ACCOUNT.md#unlock-with-a-passkey) require a private owner session and fresh passphrase. Unlock returns the same session shape as passphrase sign-in. The two approval calls require the same owner session, operation and request digest. Successful verification issues a one-use proof for the normal approval endpoint. |
| Native host | `/api/v1/native-host/enroll`, `/unlock`, `/fill`, `/revoke` under that prefix | Installed host and authorization policy. A one-field fill checks the origin, grant, field and item revision. |
| Extension window | `/api/v1/native-host/window`, `/metadata`, `/owner-use`, `/drive` under that prefix | Read paired state, find matching accounts, authorize the current document or pause and resume protected use. |
| Browser saving | `/api/v1/native-host/save`, `/update`, `/after-save` under that prefix | Save or update a login. Undo and sharing choices require a recent save receipt matching the tab, document, item, revision and actor. |
| Credential use | `/api/v1/credential-use/browser/*`, `/api/v1/credential-use/ssh/*` | Origin/document-bound browser login through a trusted executor and destination/principal-bound SSH signing; values and private keys stay inside the authority boundary |
| Settings | `GET/PUT /api/v1/settings/authorization` | Read or change the authorization mode. `strict` verifies identities and enforces least-privilege roles; `open` verifies no identity and grants every capability, for testing and until the product matures. A change is gated by the approver role, recorded in the audit log, and persisted to the settings file |
| Access control | `GET /api/v1/access/summary`, `POST /api/v1/access/exit-all` | A names-free count of what is waiting and open (safe while locked), and "Everyone out": one action that ends every grant and live session and works while the vault is locked |
| Agents | `GET /api/v1/agents`, `PUT /api/v1/agents/{id}/name`, `POST /api/v1/agents/{id}/stop` | An agent is a planet: a stable worker keyed by the signed tool and project its identity token carries, so grants outlive a run. List the agents the owner has met, confirm the one name each keeps, or stop one to end every grant it holds |
| Checkup | `GET /api/v1/vaults/{vault}/checkup` | What to put right, from the vault's own data: duplicate accounts, reused passwords and passwords older than 365 days and [optional local breach matches](../operations/ACCOUNT-MAINTENANCE.md#check-passwords-against-a-local-list). Requires the vault unlocked and the reveal capability |

Access requests are durable authority records. `POST /api/v1/access-requests`
accepts an optional `Idempotency-Key`; retries from the same workspace and
requester return the original request, while a changed scope returns
`revision_conflict`. A request may name **one or several places** (`places`, each
`{item_id, operation}`; the single `item_id`/`operation` pair is the one-place
shorthand) and may name an item the agent cannot open yet (no `grant_id`):
asking comes before any grant, and an approval creates **one grant per place**,
each scoped to exactly that place for that agent with the approved duration. The
request digest covers the whole ordered list, so changing any place voids the
yes. It may also carry the agent's `reason`, stored as text only. `GET
/api/v1/access-requests/{id}` resumes a request after a service restart, and `POST
/api/v1/access-requests/{id}/wait` provides a bounded server-side wait for the
terminal state. States are `pending`, `approved`, `denied`, `expired`, `acknowledged`, `finished` and `superseded`.
Use [`replaces_id`](../operations/JOBS.md) for changes to the same job. Replacing a job retires the grants it created.
A second concurrent decision returns `decision_conflict`. Strict mode requires the request digest for approval and denial. In strict mode an approval also needs a fresh
assurance token bound to that exact request
(`operation: approve-access-request:<id>`), which is consumed once; open mode
skips the proof. For a duration other than `job`, append `:<duration>` to the operation before requesting assurance. Agent principals can read and wait only on requests they made.

Job responses contain identifiers and decisions. Treat reveal, export redemption, enrollment and native fill responses as sensitive and keep them out of logs.

Broker sessions are created only from grants with a pinned `target` origin. The
HTTP adapter resolves and pins destination addresses at session creation,
accepts read-only `GET` or `HEAD` operations with a small header allowlist,
rejects redirects, caps request and response bodies, and replaces the exact
credential plus common encoded forms in the projected response. Set
`one_use: true` for a capability that is consumed by its first operation;
otherwise the session remains bounded by its expiry and grant status.

A grant can also be open-ended. Set `rolling: true` (the app's "Always") for a
grant with no fixed end: it lapses after 30 quiet days, and each protected use
rolls that window forward, so only a quiet grant reaches its end. The retired
`permanent` flag is still accepted and now means the same as `rolling`, so an
old caller can no longer create a grant that lasts a hundred years.

Every login carries a dial, `GET` on the item and set with `PUT
/vaults/{vault}/items/{id}/who` (`{"who":"only_me"|"some_agents"|"every_agent"}`).
A new login starts agent-permissive at `every_agent`: the default posture is that
an agent may use the vault in general, and the owner protects a *specific* login
by choosing `only_me`. A protected (`only_me`) login is refused to an agent the
same way a missing login is, so it cannot even tell it exists. `some_agents`
allows a grant to a named agent; `every_agent` allows any agent but is refused for
a login marked `acts_for_you` (one that can send, publish, delete or buy for you,
or is a main email, bank or card), and such a login plus owner-only record types
start at `only_me`. Turning a login back to `only_me` revokes every agent grant on
it. Open mode bypasses the dial for credential access. Public discovery always honors the dial.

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

## Daily key limits

Use `GET` or `PUT` on `/api/v1/vaults/{vault}/items/{id}/limit` with an unlocked API key and an owner or administrator session. Amounts are integer millionths of a US dollar. Send both `cost_micros` and `limit_micros`. A positive cost with a zero limit stops all broker requests for the key. Set both to zero to turn metering off.

The broker reserves the configured maximum before a network call. The reservation counts even if the provider times out. A call exceeding the remaining budget returns HTTP 429 before dispatch. All workers share this limit. Editing the limit keeps existing reservations. Recovery reserves the entire current cap for the rest of the UTC day because a snapshot may omit recent activity.

Use an upper bound from the provider for each call. This cap applies to calls through this broker. It cannot control separate applications using copies of the key or enforce prices the provider changes independently.

## Finishing a job

The worker sends `POST /api/v1/access-requests/{id}/finish` with an optional short `report`. A retry returns the completed job. The Timeline records the worker's words and the API retires job-specific permissions. An Always grant survives a completed job.

## Decisions that need a person

All paths below are relative to `/api/v1/access-requests/{id}`. See [jobs](../operations/JOBS.md) for the worker commands.

| Situation | Operation | Observable result |
|---|---|---|
| Fewer places | POST `/narrow` with the digest and increasing zero-based `positions` | The replacement has its own digest and the original deadline. Decide on that replacement. |
| No saved login | POST `/approve` with `vault_id` and either `login_password` or `login_new_account: true` | Signup requires the additional `:new_account` suffix on the proof operation. The decision records `new_account` and the original kind stays `missing_login`. The worker still has to complete the site form. |
| Human handoff | POST `/approve`, then POST `/give-back` | While the owner has the task, a worker waiting for a decision can time out with status `owner_turn`. |
| Money | POST `/approve`, then the requester sends POST `/consume` | One exact proposal can be acknowledged once. The result is a requester report. The service never makes a payment. |

The typed broker exposes `RequestAccess`, `GetAccessRequest`, `WaitAccessRequest`, `FinishAccessRequest` and `ConsumeAccessRequest`. Use decimal text for amounts so the reviewed proposal survives transport without rounding.

## Provider keys and agent rules

Use GET or POST `/api/v1/vaults/{vault}/items/{id}/provider` for read-only issuance or replacement with a configured [provider adapter](../operations/ACCOUNT-MAINTENANCE.md). Check dependent applications before retiring the old provider key.

Use GET `/api/v1/agent-rules` and PUT `/api/v1/agents/{id}/rules/{item}` for individual exceptions. POST `/api/v1/agents/stop-crew` acts on selected workers. POST `/api/v1/agents/{id}/resume` allows new requests without reinstating revoked permissions.
