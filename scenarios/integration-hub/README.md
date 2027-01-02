# Integration Hub

Integration Hub owns provider-neutral connection metadata, credential-authority
references, connection lifecycle, and scenario bindings. It deliberately does
not store or return credential values. See the [key lifecycle guide](docs/START-HERE.md)
for supported connectors, permissions, status and recovery.

## Connect by name

Use `integration-hub connect firecrawl --routes` to see the reviewed options offline.
A provider name with a key page keeps its API-key setup. Use an exact MCP
server name such as `integration-hub connect firecrawl-docs` for public discovery
or `integration-hub connect firecrawl-oauth` for shared OAuth. When the API
and MCP names coincide, use `integration-hub connect firecrawl --mcp firecrawl`
for public discovery. Host-managed servers return their host setup instructions.

## Quick checks

In **Web Console → Integrations → Public MCP servers**, sign in as the owner
to view saved Hub checks. Expand a server's expected tools or choose **Check**
to compare its current tool list. **Check all servers** checks the full list.
**Recheck issues** skips servers that passed. [How browser checks work](docs/START-HERE.md#check-public-mcp-servers-from-web-console).

```bash
integration-hub mcp find markdown
# Sends the public URL and objective to Firecrawl. No account key required.
echo '{"url":"https://example.com","objective":"Return the page title"}' | integration-hub mcp call firecrawl firecrawl_scrape
integration-hub status --mcp-only
# From your own terminal on swarminator, include saved connections via Web Console
integration-hub status --login
integration-hub status --mcp-only --refresh-public
integration-hub status --connector firecrawl --tool firecrawl_search --check --json
integration-hub connectors
integration-hub status
integration-hub status --attention --json
```

`mcp find` searches reviewed local tool metadata offline. `status --mcp-only`
reads saved protocol and tool receipts without contacting servers. Add
`--refresh-public` to check eligible public servers without invoking tools.
The Firecrawl command [checks the last direct tool call](docs/START-HERE.md#check-recent-tool-calls)
and fails if it has never run. The final two status commands include
owner-scoped connections and require access; `--attention` filters them to
actionable rows.
Add `--check` for a nonzero exit on attention items or no matches. Only a verified human can use
`integration-hub verify --connector firecrawl --id ID` to contact Firecrawl
with a saved key. Check the [lifecycle guide](docs/START-HERE.md) for
other destinations and the meaning of each state.

For direct [public MCP calls](docs/START-HERE.md#use-public-mcp-tools),
start with `integration-hub mcp list` and `integration-hub mcp tools firecrawl`.
The first is offline. The second requests the current schemas from Firecrawl.

For [shared Firecrawl OAuth](docs/START-HERE.md#connect-a-shared-mcp-account),
run `integration-hub mcp login firecrawl-oauth` on swarminator. Check the
callable subset with `integration-hub mcp tools firecrawl-oauth`.

## Authority and connections

The primary API is the generated `common.v1.integrations.ConnectionService` Connect
surface. The API is configured to verify the Web Console Cloudflare Access
assertion and derives the record owner from its verified human subject. It ignores
`X-Vrooli-Identity` and does not derive ownership from arbitrary bearer tokens.
Web Console forwards the signed assertion to Hub; callers that cannot present
a valid assertion are unauthenticated. This source contract has not yet been
qualified against a live Cloudflare Access deployment.

New connection IDs and Credential Authority references are scoped by verified
owner. Existing pilot records used caller-controlled owners and unscoped
credential references, so Hub quarantines them from user access at load time;
the old secret remains in Credential Authority until an administrator removes
it or the owner reconnects under verified sign-in. Hub exposes a private
provider-account resolution endpoint that requires the declared AI Gateway
service identity and returns only the owner-scoped Credential Authority
reference, never the key. The service-principal declaration has not been
applied or exercised, and this account lookup is not yet qualified against
live services.

Durable state is `data/connections.json` under the scenario-owned data root.

Google client profile metadata is available to a verified human owner through
`GET /api/v1/integrations/google/client-profile?id=<id>` and `PUT /api/v1/integrations/google/client-profile`. The PUT
body accepts `id`, `kind` (`web` or `desktop`), `client_id`, and `redirect_uri`;
it rejects secret fields. For a web profile, `POST /api/v1/integrations/google/client-secret`
accepts `{id, client_secret}` from the same verified owner, writes the secret to
Credential Authority, and returns only `secret_configured`. The profile response
also reports `secret_configured` so a browser setup flow knows whether the
write-only secret is already stored. Web Console's Google setup UI uses these
endpoints directly, so the owner does not need a terminal command to provision
the client secret. `POST /api/v1/integrations/google/oauth/start` starts an owner-verified
attempt with read-only Gmail access by default. A verified human may explicitly
set `request_send_access: true` in the start request to ask Google for the
separate Gmail send scope. The owner must still select the candidate, bind the
account, and separately authorize sending in Mail. `GET /api/v1/integrations/google/oauth/callback`
verifies the attempt's state, identity, nonce and requested scopes before
staging a pending candidate. Both require the same verified owner;
the callback response requires account selection. An owner may inspect a pending
candidate with `GET /api/v1/integrations/google/oauth/candidate?id=<id>` and explicitly select it
with `POST /api/v1/integrations/google/oauth/candidate` and a `candidate_id`. Selection creates an
unbound Gmail connection record with the scopes approved for that attempt; it
does not start mailbox capture.

The CLI exposes these owner-authorized steps (set `CF_ACCESS_JWT_ASSERTION` to
the verified owner's assertion in deployments using Cloudflare Access):

```sh
integration-hub google profile-put --id PROFILE --kind web --client-id CLIENT_ID --redirect-uri CALLBACK_URI
integration-hub google profile-get --id PROFILE
integration-hub google start --id PROFILE
integration-hub google candidate-list
integration-hub google candidate-get --id CANDIDATE_ID
integration-hub google candidate-select --id CANDIDATE_ID
integration-hub bind --id CONNECTION_ID --scenario vrooli-mail --context mailbox --request-id UNIQUE_REQUEST_ID
```

For a web client, provision its secret separately at the credential-authority
reference returned by `profile-put` (`POST /client-secret` from an owner client,
or the credential authority CLI). Open the authorization URL returned by
`start` in the verified owner's browser; the callback returns the candidate ID
for inspection and explicit selection. Web Console proxies the callback at its
own same-origin callback path so browser sign-in returns to the Integrations
settings tab instead of exposing the Hub API directly. Add `--request-send-access` to `start`
only when the owner chooses to request the additional Google send scope. Keep
the binding request ID and reuse it only for the same binding operation and
terms if its response is lost. Selection and binding do not grant Mail send
access or send an email. Register the binding in Mail from an independent owner terminal with `vrooli-mail accounts register --local-owner --connection CONNECTION_ID --expires-at TIMESTAMP` (grant `vrooli-mail:write` to the local owner account first), then separately grant any needed access.
If the callback response is lost, `candidate-list` shows the verified owner's
staged candidates and a `next_after` cursor when more pages are available; use
`candidate-list --after ID` for the next page. A provisioning status needs
attention and does not itself prove that credential staging succeeded.

To replace consent for the same Gmail account, start a new attempt with
`integration-hub google start --id PROFILE --reauthorize` and open its URL.
This requests Google's consent screen again; add `--request-send-access` only
if the owner is also requesting send access. Then stage the new candidate,
unbind the existing connection, then select and bind the new candidate with a
new request ID. The callback requires a fresh refresh token and refuses a
response without one. Hub permits multiple unbound connection records for the
same verified provider account but only one active Mail binding at a time.
Finally, use `vrooli-mail accounts rebind` with the old Mail binding ID; this
preserves the local mailbox and removes its old draft and send grants. Rebinding
the Hub connection alone does not restore Mail access.

After unbinding a retired Gmail connection, its verified owner may remove the
local record and its recorded credential version with `integration-hub delete
--id CONNECTION_ID --request-id UNIQUE_REQUEST_ID`. Reuse that same request ID
for a retry. Cleanup refuses an active binding or a changed credential version;
it does not revoke the Google authorization at Google.
An independent verified owner can bind or unbind it to `vrooli-mail` using
context `mailbox` and a unique request ID. Binding requires the current
credential version and Gmail read-only scope; it does not grant send authority.
Expired verifiers are cleaned opportunistically when another attempt starts.
Profile configuration alone does not initiate OAuth or connect an account.
Mail controls synchronization through its own account operations; generic
Gmail connection rotation and provider revocation remain unavailable here.
The internal Mail binding resolver requires the declared Mail service
principal and rechecks the owner, binding identity, read scope, and credential
version on each request. Unbind and rebind produce different binding IDs.

Mail's internal Gmail sender uses the separately declared
`vrooli-mail-gmail-sender` service identity and `integration-hub:mail.send`
scope. Hub checks the current owner, connection, binding, credential version,
client profile, and granted Gmail send scope before a single provider request.
It keeps Google credentials inside Hub and reports ambiguous outcomes without
retrying. Declaring the service identity does not issue its credential, grant
Mail's account-level send permission, or approve an email; the Mail send API
requires those separate steps. Its operator-facing workflow is still incomplete.

### Gmail organization consent

The owner can request Gmail's separate modify permission with `integration-hub google start --id PROFILE --request-modify-access` (combine `--request-send-access` only when both are intended; add `--reauthorize` when replacing an existing credential). The start API accepts `request_modify_access: true` independently of send access. This creates a pending account candidate; selection and binding remain separate. Mail's organization interface is still under development, so granting this permission alone does not enable mailbox actions.

An agent can request read-only access to its owner's connection metadata with
`vrooli agent authorize "$VROOLI_AGENT_SESSION" --policy integration-connections-reading --target integration-hub:connections/self --reason "<why>"`.
After approval, listing or inspecting connections is scoped to that owner and
omits credential references and mutation actions. Connecting accounts, changing
bindings, and credential management remain independent owner operations.

### Verify the Google OAuth attempt lifecycle

Run `flow-verifier verify check --root scenarios/integration-hub --flow integration_hub.google_oauth_attempt.lifecycle`
from the repository root to check the model and generated artifacts. From
`scenarios/integration-hub/api`, run `go test ./internal/googleauth/...` to
exercise the workflow against SQLite, including rejection of duplicate
callbacks and isolation between concurrent pending attempts. The Go tests
use the checked-in artifacts and can run while the Flow Verifier API is
unavailable. They use synthetic attempts with an in-memory database.
