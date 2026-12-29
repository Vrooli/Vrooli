# Approving an agent job

Use invented logins and keys while isolation is being validated. In strict mode, create two items with their exact service addresses and choose Some agents for each. Supply the item IDs to the agent. An agent cannot discover an item kept at Only you through this flow.

## Choose the access scope

For **Every agent** logins on standard HTTPS forms, use [shared browser actions](../reference/api-endpoints.md#post-apiv1sharedbrowser) without signing in. The saved origin must match. The service closes the protected browser after submission or clearing. This scope also makes the item name, type and ID public. Individual denials cannot distinguish anonymous callers.

For **Some agents**, use the managed run below. The existing run identity selects the agent rule. The agent does not sign in as the owner. API keys use the broker workflow.

## Ask and wait

Run the CLI inside a managed run. It sends the run identity supplied by Agent Manager. The workspace must match. Signed tool and conversation identifiers together identify a returning worker. When either is missing, the run has its own identity.

```sh
secrets-manager access ask --workspace local \
  --reason "Read the release status and sign in to check the preview" \
  --places '[{"item_id":"KEY_ID","operation":"use"},{"item_id":"LOGIN_ID","operation":"inject"}]' \
  --duration-seconds 7200 --idempotency-key preview-1 --json

secrets-manager access wait --workspace local --id REQUEST_ID --timeout-seconds 20 --json
```

Replace the placeholders with the item IDs and the returned request ID. The deadline runs from submission and defaults to an hour. The maximum is 24 hours. If `timed_out` is true and the request remains pending, wait again on that ID. A retry with the same idempotency key must describe the same job.

For a change, ask with the full new list, a fresh idempotency key and `--replaces-id REQUEST_ID`. The old request becomes superseded and its job grants end when the replacement is saved. Unrelated requests remain independent.

## Review and stop

In strict mode an owner or admin answers the card. Approval requires fresh proof for that request and duration. The dedicated service accepts either the owner’s passphrase or a registered platform passkey after the owner chooses **Confirm with passkey**. One visit allows one protected use per place. This job ends at the specified deadline. Always renews on use and lapses after 30 quiet days. Always is unavailable for items marked as acting for you and for operations other than use and inject. A changed item revision requires a fresh request.

A successful wait returns `request.grant_ids` in place order. Use the first grant for the broker and the second for the protected browser in this example. Each operation checks the corresponding grant. The app's Send everyone out action or `secrets-manager access exit-all --yes` ends active grants and sessions even while locked. Pending requests remain available for review.

## Which kind to ask for

The CLI, HTTP and typed broker share the same job rules. The table names the HTTP fields. The CLI uses hyphenated flags such as `--sensitive-action`.

| `kind` | Request | What an affirmative answer does |
|---|---|---|
| `job` | Existing `places` | Issues bounded access for each place |
| `tonight` | Existing `places` and a positive `duration_seconds` | Ends by the deadline, with no Always option |
| `scope_change` | `replaces_id` and a complete list of `places` | Issues fresh permissions. The previous ones end as soon as the replacement is filed |
| `missing_login` | HTTPS `origin`, `username`, `reason` | The owner enters the existing password and saves it before access starts |
| `new_account` | HTTPS `origin`, `username`, `reason` | Generates and saves a password before the worker can fill a signup form |
| `hands` | `reason`, optional `session_id` with matching HTTPS `origin` | Take over pauses the named protected session. Give back releases that same session after checks |
| `odd` | `refused_id` for a denied request by this worker and a `reason` | Records a review and leaves the refusal in effect |
| `money` | `reason`, exact `proposal` and optional HTTPS `origin` | Records a one-use owner decision for that proposal, without transferring funds |

Only `odd` returns `acknowledged`. These three kinds cannot include places or issue grants. A denial returns `denied`. Mark a sensitive job with `sensitive_action` of `send`, `delete` or `change_password`. These descriptions prevent Always. They do not restrict what a site allows after sign-in. Only `money` requests can carry the `money` action.

### Save a login before continuing

```sh
secrets-manager access ask --workspace local --kind new_account \
  --origin https://preview.example.invalid --username test@example.invalid \
  --reason "Prepare an invented preview account" --idempotency-key signup-1 --json
```

For either login kind, the approval names the unlocked destination with `vault_id` in the approval. Only `missing_login` also takes `login_password` from the owner. Keep passwords out of agent input, reasons and reports. The answer saves a new login shared with Some agents and issues one origin-bound `inject` grant to the requester. A duplicate account or failed save leaves the job pending. Wait for `approved`, then use the returned `item_id` and `grant_id` with the protected browser. Approval confirms the local save. The site may still reject signup.

### Finish the job

```sh
secrets-manager access finish --workspace local --id REQUEST_ID \
  --report "Checked the preview" --json
```

The worker may post the same `report` to `/api/v1/access-requests/{id}/finish`. A finished job closes its live sessions and temporary access. Standing permissions survive. The report is the worker's account of the outcome.

## Optional phone reminders

1. Configure Notification Hub for the intended operator and phone. Set `SECRETS_MANAGER_NOTIFICATION_RECIPIENT` on the API to that exact recipient, for example `operator`. Leaving it empty disables reminders.
2. Set `SECRETS_MANAGER_NOTIFICATION_URL` to the trusted HTTPS URL of the request queue, ending in `/access`. Leave it unset to send a reminder without a link. User information, query strings and existing fragments are rejected.
3. A verified operator previews the sender with `scenario-authenticator service-principals sync --only secrets-manager-notification-hub`. Review the scope and restart impact. Use the scoped issuance command printed by that preview when ready. The API reads the credential for `secrets-manager-notification-hub` through the credential authority. An explicit `SECRETS_MANAGER_NOTIFICATION_CREDENTIAL` overrides that credential.
4. Restart the scenario after environment changes and wait for readiness. Submit an invented job. Check the `access.notification` audit event for Hub acceptance or failure. Acceptance confirms the Hub received the reminder. Confirm phone delivery on the device.

The Hub gets a generic private reminder with a request ID for deduplication and the job deadline. The optional link carries the same ID in its fragment. After sign-in and unlock the selected job appears first, even when another deadline is earlier. If it has expired, the queue distinguishes the remaining requests. Opening a reminder never grants access. It receives no login name, reason, or approval action. If the Hub is unavailable, the job remains in the queue. Retry with the same idempotency key to retry delivery. In-memory tests skip external delivery.

## HTTP contract

Use `POST /api/v1/access-requests` with `places`, `reason`, `duration_seconds`, and optional `replaces_id`. Send the retry key as `Idempotency-Key`. Read the result at `GET /api/v1/access-requests/{id}` or post `timeout_seconds` to its `/wait` endpoint.

For passphrase approval, post `passphrase`, `request_digest` and `operation` to `/api/v1/assurance`. The operation is `approve-access-request:{id}` for this job. Append `:once` or `:always` for the other choices. Post the returned `assurance_token`, the same digest and `duration` of `job`, `once` or `always` to the request's `/approve` endpoint. The `/deny` endpoint accepts the digest and an optional reason. Open mode skips identity and proof checks and grants owner capabilities to every caller.

For private passkey approval, post `operation` and `request_digest` to `/api/v1/passkeys/approval/start`. Ask the browser for a new assertion using the returned options. Complete `/api/v1/passkeys/approval/finish` with the same fields plus `ceremony_id` and the browser’s `credential`. Submit the returned proof to the same job approval endpoint. Both requests must use the original private owner session and origin. A cancelled prompt leaves the request pending.

## Approving part of a job

Select the places to keep. The owner sends `POST /api/v1/access-requests/{id}/narrow` with the original `request_digest` and `positions` such as `[0,2]` for the first and third places. The positions must form a nonempty, ordered subset smaller than the original list. The job must be pending and cannot name an existing grant.

This creates a replacement with the same requester, purpose, sensitive action and deadline. The old request becomes `superseded`. Check the new places and approve the replacement using its own digest and proof. The agent waiting on the old ID follows the replacement automatically. A direct read of the old request still shows the original decision history.

## Choosing who can come back

In Agents, select a shared login or key. These controls apply to the verified agent identity across its runs. An unidentified run cannot save a rule for future runs.

| Choice | Effect |
| --- | --- |
| Asks first | Require a decision even if the item is shared with every agent |
| Walks in | Approve ordinary jobs automatically for this place until 30 days after the last protected use |
| Kept out | Refuse new jobs that include this place and block access through prior grants |
| Use the login’s setting | Remove the exception and follow the item’s sharing control |

Only an ordinary job whose entire scope qualifies can proceed automatically. The login or key must be shared, have a web origin and be marked as unable to act for you. Logins allow `inject` or `use`. API keys allow `use` through the broker. A metered key cannot be copied from the extension or injected into an agent session. Sensitive actions, scope changes, overnight access and requests for ongoing access still need a decision.

The owner can list exceptions at `GET /api/v1/agent-rules`. Send `PUT /api/v1/agents/{id}/rules/{item}` with `mode` set to `ask_first`, `always`, `never` or `inherit`. Include `passphrase` for `always` and `inherit` in strict mode. Each change revokes the previous direct grants and sessions for that agent and item.

With 13 or more agents, open a crew and check the names before stopping it. `POST /api/v1/agents/stop-crew` takes the displayed `agent_ids`. A missing or repeated ID rejects the whole change. Restart one agent with `POST /api/v1/agents/{id}/resume` and a fresh passphrase in strict mode. Restarting leaves old grants revoked. Items still shared with every agent remain available through a fresh job.

Everyone out works while locked. It revokes grants, closes sessions, switches Walks in rules to Asks first and moves every-agent items to Some agents. The response includes `disabled_rules` and `restricted_items`. Pending requests remain visible for review, and a changed item revision requires a new request.

## One proposal, one decision

Use invented data for this example. The receipt records permission inside Pherkad. Pherkad never contacts a payment provider or moves money.

```sh
secrets-manager access ask --kind money --reason "Check the example refund" \
  --amount 12.50 --currency USD --purpose Refund \
  --counterparty "Example customer" --reference txn-example-42 \
  --duration-seconds 300 --json
```

The HTTP request puts the five fields in `proposal`. Each is a string. Amounts are positive decimal text with up to six fractional digits. Use an uppercase three-letter currency code and a reference unique to the workspace. The deadline runs from submission and cannot exceed one hour. The owner checks every field before approving. Approval changes the status to `authorized` and issues no vault grant.

Only the requester can consume that decision. Use the ID and digest from the response. Repeat the exact proposal, including the trailing zero.

```sh
secrets-manager broker consume-access-request \
  --request-id REQUEST_ID --request-digest REQUEST_DIGEST \
  --amount 12.50 --currency USD --purpose Refund \
  --counterparty "Example customer" --reference txn-example-42 \
  --result simulated --json
```

The equivalent HTTP call is `POST /api/v1/access-requests/{id}/consume` with `request_digest`, `proposal` and `result`. The first accepted report changes the status to `consumed`. The result is a worker report of `simulated`, `succeeded`, `failed` or `cancelled`. It provides no independent evidence of an external action. Replays and changed proposals are rejected. Stopping the agent or sending everyone out revokes unused decisions.

## Take over and give back

For a manual task, ask with `--kind hands --reason "Check the example"`. To pause a protected browser session, add `--session-id SESSION_ID --origin https://example.invalid` using its exact origin. The owner’s **Take over** answer changes the request to `owner_turn`. A linked session pauses and clears any filled fields. The owner handles the task separately. This action never shares a tab, driver handle, cookies or credentials.

The worker waits until the owner selects **Give back to agent**. The owner endpoint is `POST /api/v1/access-requests/{id}/give-back` with `request_digest` and, in strict mode, `passphrase`. A linked session must still match the requester, request ID, origin and protected document binding. It needs current access, the original item revision, a live session and an unlocked vault. If the session has disappeared or expired, start over. A successful return sets `returned`. Manual tasks without a session simply record the return. No handoff verifies that a website accepted a human check.
