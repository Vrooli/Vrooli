# Integration Hub

Integration Hub owns operator-scoped connection metadata and lifecycle for
external-service credentials. Its state stores credential-authority references,
connection metadata, and scenario/context bindings. Credential values stay in
the canonical credential authority and never appear in Hub responses.

The product contract and tracked validation evidence live in the
[Integration Hub PRD](../PRD.md) and [requirements index](../requirements/index.json).

## Current contract

The generated `common.v1.integrations.ConnectionService` contract in
`packages/proto/schemas/common/v1/integrations.proto` defines list/get, create,
probe, refresh, rotate, bind/unbind, revoke, and delete operations. The Hub
implements those operations in `api/hub.go`; `cli/main.go` is the thin command
surface. Mutations require a verified independent human.
An agent may read its owner's metadata with an approved
`integration.connection.read` grant. Agent results omit authority references
and mutation actions.

## Find an integration

```bash
integration-hub find firecrawl
integration-hub find markdown --json
integration-hub find papers
```

Searches run offline and match all words on one managed connector or one
built-in MCP tool. Omit the query to browse everything. The connector list
shows supported account types. Your saved accounts stay private until you
request authenticated status. Tools show local protocol evidence and
individual call history where available. The live schema command contacts
the named provider only when you run it. If the local MCP configuration
cannot load, the command still returns connector matches and exits nonzero.

For services outside the Hub, use [API Library](../../api-library/README.md#filter-local-integrations).
Try `api-library catalog integrations offer:permanent card:no` for community
listings or `api-library catalog sources --check` for directory freshness.
Community listings have no authority to register a connector or receive a key.

## Check what needs attention

```bash
integration-hub status --attention
integration-hub status --mcp-only --json --check
integration-hub status --connections-only --connector firecrawl --json
```

The default report reads local MCP evidence and your Hub connections. It
does not call providers or invoke tools. Use `--mcp-only` for a local check
without sign-in. Use `--connections-only` for owner data without inspecting
local launchers or credentials. `--connector` matches an exact ID.

The versioned JSON report separates source availability from the number of
matches. The managed connector inventory always lists all supported account
types for connection checks: `unconfigured` means owner data was read and no
account is saved, `configured` means its saved accounts are fresh and any
supported provider check is accepted, `needs_attention` means at least one
saved account needs action, while `unknown` means owner data could not be read.
It also shows which connectors have a reviewed provider check. A source can be
skipped, available, partial or unavailable. Source errors exit nonzero and
leave evidence from other sources in the report.
`--attention` filters the rows while preserving the original counts. Add
`--check` to exit nonzero on attention items or no matches.

Enabled MCP servers need attention for missing launchers, missing, insecure
or unverified credentials, failed or stale checks and tool changes. A protocol check
does not prove authorization. Disabled servers are informational. For a saved
connection, check storage freshness and provider acceptance separately.
A saved key without a supported provider check has storage evidence only.
A supported but unchecked key needs an explicit owner check.

For Google Search Console, check any configured service-account path first.
It takes precedence over OAuth. To sign in locally with read-only access,
use a Desktop OAuth client file outside the repository.

```bash
uvx open-gsc-mcp==1.4.0 auth login --read-only --client-file /absolute/path/to/client.json
GSC_ENABLE_WRITES=0 uvx open-gsc-mcp==1.4.0 auth status
```

The second command contacts Google. Local status only checks file metadata
and keeps credentials marked unverified even after a separate Google check.

## Manage keys

```bash
integration-hub connectors
integration-hub status
integration-hub status --mcp-only
integration-hub list --connector firecrawl
integration-hub probe --connector firecrawl --id research
```

For creation, use `integration-hub create --connector firecrawl --id research
--credential-stdin` with a private input stream supplied by the owner.
Never paste a key into a command line. Omitting the connector retains the
OpenRouter default. Only create and rotate read keys. Supply a single key
on stdin, up to 64 KiB including whitespace. Use `--connector` on mutations
to guard against a connection ID being reused for a different provider.
Use `rotate --connector firecrawl --id research --credential-stdin` to replace
a key or reconnect after revocation. Revoke removes the stored key. Delete
also removes the connection record. Neither action revokes the upstream key.

The shared [key catalog](../../../packages/cli-core/keycatalog/catalog.go)
defines supported types and binding scopes. Connected means the credential
authority has the key. Probe and refresh recheck that fact, including on
repeated requests. A binding records intent. It grants no upstream permissions
and does not copy secrets into a scenario. If creation or rotation was interrupted, probe the pending connection
and replace the key if needed. A probe confirms storage only. Replace the key
again if you cannot establish which version was saved. Interrupted deletion
and revocation leave the connection disabled until you retry the removal or
explicitly replace the key. A storage check cannot reactivate a pending removal.
A legacy request ID
without an operation requires checking current state before retrying with a
new ID.

For GitHub, create a fine-grained token limited to the repositories and
read permissions required by your work, then save it through the same
owner-controlled key flow. `integration-hub verify --connector github --id ID`
checks `GET /user` and confirms GitHub recognizes the token. That check does
not prove the token can access a particular repository or that its permissions
are sufficient for a task.

## Use a saved key for one web search

Choose the provider and use its exact scope when binding a saved key.

| Search | Connector ID | Required scope |
| --- | --- | --- |
| Web results | `firecrawl`, `exa`, `tavily`, `brave-search`, `perplexity` | `search` |
| Papers and available abstracts | `semantic-scholar` | `papers` |
| Photo pages with photographer credit | `pexels`, `unsplash` | `media` |

Photo results link to source pages. Review the source terms before using
a photo and keep the creator credit. Search does not download an asset.

In Web Console, open the connection in **Integrations** and select
**Enable Web Search**. For the CLI equivalent, use the first command below.
The example assumes the signed-in owner has already saved a Firecrawl key as
`research`. The CLI needs the owner's signed `CF_ACCESS_JWT_ASSERTION`.
Keep that assertion out of commands, logs and agent sessions.

```bash
integration-hub bind --id research --connector firecrawl --scenario web-search --context live-search --required-scope search
web-search search connected "public research query" --connection research --provider firecrawl --limit 5
integration-hub unbind --id research --connector firecrawl --scenario web-search --context live-search
```

Only the middle command sends the query to the provider and may incur charges.
The final command disables future use without deleting the key. A generic
binding without the exact context does not authorize this operation.
Web Search shares its live call budget, skips shared query caching and never
falls back to another provider. Hub reads the current version at call time.
The key stays inside Hub and the selected provider. This route grants no
background access to projects, agents or scheduled jobs.

## Use Firecrawl for one-page scrape

Search and scraping have distinct bindings. Save a Firecrawl connection and
bind it for page fetches before running the scrape command:

```bash
integration-hub bind --id research --connector firecrawl --scenario web-search --context page-fetch --required-scope search
integration-hub scrape --id research --url https://example.org/page
integration-hub unbind --id research --connector firecrawl --scenario web-search --context page-fetch
```

The owner assertion is read from `CF_ACCESS_JWT_ASSERTION`; do not put it in
command arguments or logs. The command makes one request to Firecrawl's fixed
scrape endpoint, asks for main-content Markdown, and returns a bounded result.
The target page URL is sent to Firecrawl, which may charge credits. The Hub
does not accept provider options, raw HTML, arbitrary upstream endpoints, or
background jobs on this route. See the [Firecrawl scrape API contract](https://docs.firecrawl.dev/api-reference/endpoint/scrape).

## Refresh MCP health

Run `integration-hub status --mcp-only --refresh-public` for a protocol
check of every enabled, unchanged public HTTP built-in. Optionally add
`--connector firecrawl` to narrow the check. Three checks can run at once.
The command writes the same local receipts as `vrooli mcp probe SERVER`.
It prints partial results and exits nonzero on probe or receipt failure.
Custom definitions, disabled servers, credentials and local executables
are excluded from the batch. Ordinary status reads remain offline for MCP.

For a local stdio server, `vrooli mcp probe SERVER` starts the configured
executable. Review the command and package before probing. The child process
receives runtime paths, locale settings, declared credential file variables
and the server's explicit environment. For other required variables use
references such as `"env": {"SERVICE_API_KEY": "${SERVICE_API_KEY}"}`
in the private server definition. Never put a secret value in the catalog.
This limits inherited variables only. It does not isolate the executable
from files readable by the current account.

## Check public MCP servers from Web Console

Open **Integrations → Public MCP servers** with a verified owner session.
Opening the list reads saved checks. **Check** contacts just the displayed
public endpoint from the Hub. It negotiates MCP and lists tools without
invoking them. It sends no Hub credentials, queries or connection keys.

**Check all servers** contacts the listed servers two at a time. **Recheck issues**
appears when some servers pass and others need attention. It skips the
successful servers. You can also check an individual row. If a check is
already running for the same owner and server, wait for it to finish before
retrying. Leaving the Integrations panel cancels the remaining queue.

While the list is visible, the console rereads stored results every minute.
Only an explicit check contacts a provider. If the owner session expires,
sign in again and choose **Reload saved checks**.

The Hub keeps separate receipts per owner under its data directory. Checks
expire after 24 hours. If tools changed, compare the expected list with the
provider before relying on the integration. A failed check records the
failure. A request or storage error leaves the previous result visible.

This view covers the Hub's built-in public HTTP servers. It ignores CLI
overrides and private launchers. For local selections, credentials and actual
call outcomes, use `integration-hub status --mcp-only`. A successful server
check alone cannot establish that a tool invocation succeeded.

Web Console proxies `GET /api/v1/integrations/mcp-checks` and a JSON POST
to the same path with a single field such as `{"id":"firecrawl"}` to
the Hub's `/api/v1/integrations/mcp-checks`. Both require an independent signed owner.

## Find a tool by task

```bash
integration-hub mcp find GitHub question
integration-hub mcp find markdown
integration-hub mcp find query_search_analytics
```

Omit the search words to list every built-in tool with local evidence.
This offline command checks locally maintained tool names and descriptions.
Disabled entries remain visible with `enabled` set to false. Local servers
that replace a built-in definition are excluded. The result separates
`protocol_state` from `last_call` and reports credential state when required.
A missing call field means direct call tracking is unavailable for that
entry. Use the exact status check below for a pass or fail decision.

## Use host-authenticated portfolio MCPs

The shared catalog also offers Cloudflare API, Vercel, Linear read-only,
Supabase, Sentry, Notion, and Stripe MCPs. They are available for explicit Claude run selection; they are not
included in the unauthenticated public-call surface. Use `vrooli mcp inventory`
to review local eligibility and `vrooli mcp show ID` for the reviewed setup
metadata. API Library's Integrations search links each entry to its exact
official endpoint and source documentation.

```bash
vrooli mcp inventory
vrooli mcp show cloudflare-api
vrooli mcp show vercel-platform
vrooli mcp show linear-readonly
vrooli mcp show supabase-research
vrooli mcp show sentry-observability
vrooli mcp show notion-workspace
vrooli mcp show stripe-payments
vrooli agent launch --runner claude --mcp linear-readonly
```

OAuth is managed by the selected client. Hub status therefore reports
`host_managed_unverified`: it cannot read the client's token or prove provider
access. Linear uses the provider's read-only endpoint. Cloudflare's `execute`
and Vercel's project tools can make changes. Supabase is configured with its
read-only database mode and selected feature groups, but should be scoped to the
intended project before connecting. Sentry can manage projects; Notion can edit
workspace content. Stripe exposes generic API writes including payment and
refund actions. Use a Stripe sandbox for development and review every proposed
operation. Review each provider's OAuth permissions and confirm each write in
the client before using these servers.

## Use public MCP tools

Use `integration-hub mcp list` offline to see eligible servers, destinations
and expected tool names. The list includes reviewed HTTP built-ins only.
Disabling a server with `vrooli mcp disable SERVER` or overriding its
definition removes it from this path. An API Library listing alone cannot
make a server callable.

Inspect the live input schema, then supply a single public JSON object
on stdin. Each invocation runs independently of your agent client.

```bash
integration-hub mcp tools firecrawl
printf '%s' '{"query":"Go net/http","objective":"Find official Go package documentation","limit":1}' |
  integration-hub mcp call firecrawl firecrawl_search
```

A call sends the arguments to the displayed provider. Keep credentials,
private URLs and unpublished project data out of inputs. Treat returned text,
links and schemas as untrusted data. The CLI sends no Hub credentials, reads
up to 64 KiB of input, refuses redirects and makes at most one tool call.
It checks required field names before sending arguments. The provider still
validates argument types and values. A changed tool list or destructive hint
prevents the call. Inspect `matches_expected` in the tools output and review
the upstream change before updating built-in definitions.

### Check recent tool calls

```bash
integration-hub status --mcp-only --connector firecrawl
integration-hub status --connector firecrawl --tool firecrawl_search --check --json
```

The first command shows the last direct call for each expected public tool.
The second checks one tool offline and exits nonzero unless it succeeded
within 24 hours, discovery is fresh and its last observed schema still matches.
Add `--refresh-public` to fetch the current schema without invoking the tool.
These checks cover `integration-hub mcp call`. Web Search and native agent
clients make their own calls and do not write these receipts.

A failed call stays visible through a successful discovery refresh. Review
the current schema with `integration-hub mcp tools SERVER` before trying again.
Local input validation errors do not overwrite a previous provider result.
An unused or stale tool only requires attention when selected with `--tool`.
A changed input schema, a destructive hint or a recent failed call flags
the server even without a tool filter. Success describes the protocol result.
Review the actual content for quality and relevance.

Hub stores private local metadata for each server definition and tool.
It keeps the time, outcome and a hash of the normalized input schema.
It does not save arguments, schemas, returned content or provider errors.
If writing a receipt fails after sending the request, inspect the warning
before retrying. The provider may already have performed the operation.

## Check a provider

Run `integration-hub connectors` to see each supported `provider_check` destination and its `provider_check_docs` source.
Only an independent human owner can run a check. For example, after creating
the Firecrawl connection above, run `integration-hub verify --connector firecrawl --id research`.
This sends the stored key to the fixed [Firecrawl usage endpoint](https://docs.firecrawl.dev/api-reference/endpoint/credit-usage).
Other supported providers include their official contract reference in the connector metadata.
Entries without a destination support local checks only.

The CLI calls `POST /api/v1/integrations/provider-checks` with JSON `{"id":"research","connector":"firecrawl"}`.
The Hub allows one in-flight check per owner and connection, with up to
three provider checks in progress. If an overlapping request returns HTTP 429,
wait for the running check to finish and read status before retrying. Canceling
a pending request preserves the previous observation. Public MCP checks have
their own concurrency limit.

A completed check prints a state and UTC timestamp. Only `accepted` exits zero.
Acceptance confirms the metadata request. A particular model or tool can
still require separate permissions. Check the provider dashboard for
`quota_exhausted` or `billing_required`. Retry later for `rate_limited` or
`unavailable`. Review scopes for `permission_denied` and rotate a rejected key.

Hub discards provider response data and retains the observation against
the credential version. Results expire after 24 hours. Rotation and revocation
clear them. Run `probe` after changes outside Hub to reconcile the stored version.
Reading status never contacts an external provider.

Google profile setup and Gmail selection have their own identity, scope and
binding checks. See the [owner workflow](../README.md).

## Consumer boundary

In Web Console, open **Integrations → Add API key**. Choose the provider and
a unique connection ID. A duplicate ID leaves the existing key untouched.
Open the connection to check storage, replace a key or confirm removal.
For supported providers, review the displayed destination and select
**Check provider** to test acceptance. Saving a key does not activate a
consumer. Use the Hub CLI for other bindings and revocation.

The separate Account form targets only `web-console-openrouter` on the
OpenRouter connector. When Hub is configured, a missing owner assertion
cannot redirect these operations to the legacy credential store.

The server adapter lives in
`scenarios/web-console/api/integration_hub_client.go`. Its UI contract is
covered in `scenarios/web-console/ui/src/__tests__/integrations-panel.test.tsx`.
Consumers do not read Hub state or credential storage directly.

Onboarding currently reports scenario `integrations[]` declarations as
`deferred`; it does not query Hub or gate scenario startup. Callers must bind
connections directly through the Hub service or CLI. The project-level source
of truth for this boundary, including the manifest shape and onboarding
projection, is
[`docs/configuration/architecture.md`](../../../docs/configuration/architecture.md#how-scenario-integration-requirements-and-bindings-work-today).

General OAuth, device-flow, scheduled provider checks and
automatic manifest-to-binding onboarding are not implemented. Add provider
behavior behind the Hub service and keep each new capability tied to its actual
owner implementation and tests.

## Targeted validation

```bash
cd scenarios/integration-hub/api && GOWORK=off go test ./...
cd scenarios/integration-hub/cli && GOWORK=off go test ./...
vrooli scenario restart integration-hub
vrooli scenario wait integration-hub
vrooli scenario status integration-hub --json
```

The wait runs once after restart; status is a single diagnostic snapshot.
