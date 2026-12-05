# Integration Hub

Integration Hub owns provider-neutral connection metadata, credential-authority
references, connection lifecycle, and scenario bindings. It deliberately does
not store or return credential values. The first connector is the smallest
useful API-key connector: OpenRouter can be created, probed, refreshed, bound,
revoked, and deleted while its value remains in the canonical credential
authority.

The API is the generated `common.v1.integrations.ConnectionService` Connect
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
`GET /google/client-profile?id=<id>` and `PUT /google/client-profile`. The PUT
body accepts `id`, `kind` (`web` or `desktop`), `client_id`, and `redirect_uri`;
it rejects secret fields. A web profile response identifies the owner-scoped
credential-authority address and field where the client secret must be
provisioned separately. `POST /google/oauth/start` starts an owner-verified
attempt with read-only Gmail access by default. A verified human may explicitly
set `request_send_access: true` in the start request to ask Google for the
separate Gmail send scope. The owner must still select the candidate, bind the
account, and separately authorize sending in Mail. `GET /google/oauth/callback`
verifies the attempt's state, identity, nonce and requested scopes before
staging a pending candidate. Both require the same verified owner;
the callback response requires account selection. An owner may inspect a pending
candidate with `GET /google/oauth/candidate?id=<id>` and explicitly select it
with `POST /google/oauth/candidate` and a `candidate_id`. Selection creates an
unbound Gmail connection record with the scopes approved for that attempt; it
does not start mailbox capture.
An independent verified owner can bind or unbind it to `vrooli-mail` using
context `mailbox` and a unique request ID. Binding requires the current
credential version and Gmail read-only scope; it does not grant send authority.
Expired verifiers are cleaned opportunistically when another attempt starts.
Profile configuration alone does not initiate OAuth or connect an account.
Gmail synchronization and other lifecycle operations are not yet available.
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
