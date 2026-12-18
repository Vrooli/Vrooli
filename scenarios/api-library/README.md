# API Library

See the [product contract](PRD.md), [domain ownership map](docs/concepts/DOMAINS.md),
and [tracked requirements](requirements/index.json) for current scope and evidence.

Find existing API records, supported key connectors, built-in MCP tools and
community leads. PostgreSQL serves keyword search. Indexing is opt-in.
Set `API_LIBRARY_INDEX_ON_START=true` only to rebuild the optional Qdrant
index on startup. This sends catalog descriptions to the configured
embedding model and vectors and metadata to Qdrant. Ordinary searches
continue to use PostgreSQL.

```bash
vrooli scenario start api-library
vrooli scenario wait api-library
api-library search firecrawl
integration-hub find firecrawl
api-library catalog integrations --json
vrooli mcp status
vrooli mcp probe firecrawl
integration-hub status
integration-hub status --mcp-only --refresh-public
integration-hub status --mcp-only --connector firecrawl
integration-hub status --connector firecrawl --tool firecrawl_search --check
integration-hub status --connections-only --connector firecrawl
```

Open the lifecycle-reported UI and choose **Integrations**. Local queries
stay in Vrooli. **Search public MCP Registry** sends the displayed term
to the registry only on request. Review the full publisher namespace.
Registry results are leads and cannot install code or register a connector.

### Find the right MCP tool

In **Integrations**, set **Show** to **MCP tools by task**. Try `Markdown`,
`GitHub question` or `list regions`. The search uses local descriptions
and requires every word to match the same tool or its server ID.

```bash
api-library search tool:markdown
api-library catalog integrations 'tool:* GitHub question'
integration-hub mcp find markdown
integration-hub status --connector firecrawl --tool firecrawl_scrape --check
```

Use `tool:*` to show every built-in tool. Quote the asterisk in a shell.
The API returns matching names and purposes in `tool_matches` and keeps
the full expected list in `tools`. The directory never reads local credentials
or probe history. Use the Hub CLI to see those local states. Public tool
commands require a matching enabled definition. Search Console requires
its own authenticated client.

### Search outside the built-in directory

The browser and CLI can search the [public MCP Registry](https://registry.modelcontextprotocol.io/docs)
directly. Use public terms only. The following command sends the search term,
limit and optional pagination cursor to the Registry. Ordinary directory
searches stay local.

```bash
api-library catalog registry firecrawl --limit 5 --json
```

Repeat the command with `--cursor '<next_cursor>'` for another page.
Each page requests the latest versions of up to 20 records. The clients
display active records with valid namespace and version labels, deduplicated
by name within the page. Hosted and package labels reflect what the publisher
listed. They give no assurance about uptime, permissions or affiliation.
Inspect the versioned Registry record and publisher before using any server.
For reviewed public tools already available locally, use `integration-hub mcp list`.

### Filter local integrations

Use **Show** to narrow the directory by source or trust. Return to **All
integrations** for external Registry searches. The same filters work in
the CLI and the directory API. Combine terms such as `trust:built-in firecrawl`
or `trust:unreviewed source:community`. Source values are `hub`, `oauth`,
`mcp`, `scholarly`, `community` and `openapi`. Built-in identifies support in Vrooli.
Check local status separately for credentials and recent calls.

Select **Awesome Free AI APIs** under **Show** to filter publisher claims.
The local search box, CLI and API accept the same filters.

```sh
api-library catalog integrations offer:permanent compatible:openai card:no phone:no --json
api-library search warning:logs-prompts
```

Use `offer:trial`, `offer:renewable` or `offer:permanent` for the reported
tier and `card:yes` or `phone:yes` for required signup steps.
`warning:any` finds all flagged listings. Use the exact flag to narrow it,
such as `warning:models-unconfirmed`. Missing flags give no assurance about
privacy, availability or cost. The publisher's check date (`source_checked`)
is separate from the last directory file comparison and Hub health checks.
These filters only match structured community data. An unknown signup
requirement never counts as a reported “no”.

Search `source:scholarly papers` or `source:scholarly lemmas` for
[Web Search's public indexes](../web-search/docs/reference/scholarly.md).
These commands send the public query to one provider. Paper indexes include
arXiv, OpenAlex, Delphi, Crossref, and DataCite; Crossref and DataCite can also
resolve exact DOIs. Read the provider's `coverage`
status before interpreting an empty result. OpenAlex's public search and
managed credential appear separately.

`GET /api/v1/integrations?q=firecrawl` returns the public directory.
Unfiltered `/api/v1/search` requests include a separate `integrations` object
alongside local records. Price, category and configuration filters apply
only to the local database. Search previews return up to the requested
limit per group of local and integration results. `integrations.total`
counts all matching integrations. Use **View all integration matches** or
`api-library catalog integrations <query>` for the entire set.
The directory omits private MCP overlays and
connection status. Check [Hub](../integration-hub/docs/START-HERE.md)
for stored keys. Use a [saved search connection](../integration-hub/docs/START-HERE.md#use-a-saved-key-for-one-web-search)
for a single query or configure [service-wide providers](../web-search/docs/reference/configuration.md).
Search for `keyless mcp call` and expand **Expected tools** to see the
[public tool commands](../integration-hub/docs/START-HERE.md#use-public-mcp-tools).
Check local availability with `integration-hub mcp list`. The directory shows
built-in capabilities even when a local override disables them.

### Attribution and updates

Open **Integrations → Directory sources** or run
`api-library catalog sources --check --json` for saved evidence from
`GET /api/v1/integration-sources`. The check exits unsuccessfully if any
directory is missing, disabled, stale, pending, refreshing, failed or
different from its bundled source. Omit `--check` to inspect the report
without testing readiness. The comparison describes the last successful
observation, even if a later attempt failed. Matching files say nothing
about an individual provider's availability, safety or pricing.

When due, API Library reads the two public JSON files over HTTPS at startup
and once per day. It rejects redirects and oversized files, retries failures
after an hour and retains only counts and SHA-256 fingerprints alongside
timestamps and status. Even whitespace changes can trigger review. There
is no automatic import. Searches and report reads stay local. Set
`API_LIBRARY_SOURCE_CHECKS=off` before startup to disable both directory
requests. If unset, this setting follows the existing offline switch
`API_LIBRARY_MODEL_RATES=off`.

[APIs.guru](https://api.apis.guru/v2/list.json) supplies directory identifiers,
titles, categories and preferred specification links. Each specification
retains its own [source terms](https://github.com/APIs-guru/openapi-directory#licenses).
To refresh the index, download the linked list, then run
`python3 api/internal/discovery/openapi_snapshot.py FILE` and review the diff.
The snapshot includes the SHA-256 of the original list. Search never imports
or runs a specification.

[Awesome Free AI APIs by @RitOnchain](https://github.com/RitOnchain/awesome-free-ai-apis)
provides the community data under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
The [snapshot](api/internal/discovery/community.json) records the commit and
SHA-256 of `data/providers.json`. We selected provider names, identifiers,
reported offers, signup requirements, check dates, compatibility and flags.
Links are reduced to HTTPS origins.
These claims can expire. Verify pricing, retention and terms with the provider.

To refresh, review the source license and data at a specific commit, download
that revision's `data/providers.json`, then run
`python3 api/internal/discovery/snapshot.py COMMIT FILE` from this scenario.
Review changes to hosts, warnings and provider identities before shipping.
The snapshot contains no installation instructions or credential targets.

## Local records

Treat submitted snippets as unreviewed code. New submissions cannot assign
themselves official or tested status. Review existing snippets and their
sources before use. Historical labels remain as stored.


```bash
api-library apis list
api-library apis get API_ID
api-library apis add-note --type gotcha API_ID "Rate limits reset at midnight UTC"
api-library catalog configured
api-library research "video transcription"
```

A configured flag is manually recorded metadata. Use the Hub or the provider's
own checker to verify a credential. Keep secrets out of API Library notes,
snippets and research queries.

## Reading search results

- Configured means at least one environment has a configuration record marked active. A price, configuration or category filter requires local catalog evidence. External listings are omitted from those searches.
- `api-library search translation --max-price 0` requires an explicit zero per-request rate. Other charges can still apply. Monthly-only plans have no comparable per-request rate.
- Recommendation reliability uses all valid reported requests and errors. Analytics uses the selected time window. Both exclude views and invalid counts. Missing usage appears as **No data** or a null error rate. Check Integration Hub for current connection health.
- Code generation lists languages from snippets marked official, tested or community verified. Inspect the individual flags and review the code. Unknown SDK availability is null.
- Rate limits use the immediate network peer. Clients behind the same proxy share a budget. Search, other reads and writes have separate budgets.

## API examples

### Search
`POST /api/v1/search`
```json
{
  "query": "send notifications",
  "limit": 10,
  "filters": {
    "configured": true,
    "max_price": 0.01
  }
}
```

### Get API Details
`GET /api/v1/apis/:id`

### Add Note
`POST /api/v1/apis/:id/notes`
```json
{
  "content": "Webhook implementation is flaky, use polling instead",
  "type": "gotcha"
}
```

### Request Research
`POST /api/v1/request-research`
```json
{
  "capability": "OCR for handwritten documents",
  "requirements": {
    "accuracy": "high",
    "languages": ["en", "es", "fr"]
  }
}
```

### Calculate Cost
`POST /api/v1/calculate-cost`
```json
{
  "api_id": "api-uuid-here",
  "requests_per_month": 10000,
  "data_per_request_mb": 0.5
}
```

Returns the lowest estimated monthly total and up to three cheaper active APIs
in the same category for that workload. Check provider terms and capabilities
before switching. Only recorded fees, allowances and monthly request caps
are modeled. Missing components on an otherwise priced tier contribute
zero. Annual-only, time-metered and unpriced tiers are excluded. A workload
with no comparable tier returns HTTP 422. Pricing URLs are references.
The library never fetches operator-entered pricing URLs. Token rates have
a separate source and cadence.

### Track model price changes

Choose **Model rates** or **Integrations → OpenRouter → Browse model rates**.
The library stores the two latest successful [OpenRouter model
catalog](https://openrouter.ai/docs/guides/overview/models) snapshots in
PostgreSQL. Only model IDs, default input and output rates and a conditional
pricing flag are retained. These prices are independent of Agent Manager
usage accounting and per-request catalog plans.

```bash
api-library catalog rates
api-library catalog rates openai/ --json
api-library catalog rates --changes
```

`GET /api/v1/model-rates` reads saved data. Optional `q` matches part of a
model ID and `changes=true` selects additions, removals and changes in
default rates or the conditional flag since the previous successful fetch.
The first snapshot has no comparison. Removed models have a null current
rate. Rates are decimal strings in USD per million tokens. Missing values
are unknown, including provider markers of -1. A zero is an explicit price
for that component. Conditional schedules, cache pricing and other charges
are outside the comparison. Check the provider before budgeting.

The worker checks the database each minute while API Library is running.
On first use and every 24 hours after a successful fetch, one worker reads
[the public feed](https://openrouter.ai/api/v1/models) without credentials.
Redirects, oversized responses, duplicate IDs and malformed rates are
rejected. The previous snapshot stays available on failure with a retry
scheduled in one hour. The browser reload action only rereads stored rates.
Set `API_LIBRARY_MODEL_RATES=off` for offline operation before starting the
scenario. No other provider URLs are fetched by this worker.

`POST /api/v1/compare` accepts an array of distinct UUIDs in `api_ids`.
The pricing and rate limit fields now contain lists of recorded tiers and
endpoint limits, or null when missing. Missing APIs return HTTP 404.

### Track API Version
`POST /api/v1/apis/:id/versions`
```json
{
  "version": "2.0.0",
  "change_summary": "Breaking changes in authentication",
  "breaking_changes": true
}
```

### Get Version History
`GET /api/v1/apis/:id/versions`

Returns all version changes with timestamps and breaking change flags.

### Webhook Management

Callbacks must use public HTTPS. Private network targets and redirects are
refused. Success requires a 2xx response. List and create responses show
the origin only. Keep the callback path and query private. Existing HTTP
or private callbacks need a public HTTPS replacement. Four workers share
the in-memory delivery queue. Pending retries do not survive a restart.
Only `api.created` currently has an automatic trigger.

`POST /api/v1/webhooks`
```json
{
  "url": "https://your-endpoint.com/webhook",
  "events": ["api.created"]
}
```

### Code Generation Support

#### Get API Specification for Code Generation
`GET /api/v1/codegen/apis/:id`

Returns structured API specification with endpoints, snippets, and generation hints.

#### Search APIs for Code Generation
`POST /api/v1/codegen/search`
```json
{
  "capability": "payment processing",
  "languages": ["python", "javascript"],
  "max_price": 0.10
}
```

#### Get Language Templates
`GET /api/v1/codegen/templates/:language`

Available languages: `python`, `javascript`, `go`

Returns client class templates and authentication patterns for the specified language.

`GET /api/v1/webhooks` - List all webhook subscriptions
`DELETE /api/v1/webhooks/:id` - Remove a webhook subscription

## Operations

`GET /health` checks the API and its database. The service does not run
external provider probes. For missing local results check PostgreSQL's
`search_vector` and use simpler terms. Built-in and external listings
use a separate index embedded in the API binary.

Run `vrooli scenario test api-library --phases unit` for unit validation.
Use [the route manifest](.vrooli/endpoints.json) and `api-library --help`
for command discovery.

### Research requests not processing
- If a compatible local research-assistant service is provided, verify its lifecycle peer is published and it is running
- For an external/deployed research service, set `RESEARCH_ASSISTANT_API_BASE_URL` to its API base URL
- Check research_requests table for status

## Database integration tests

Run `go test -race -count=1 ./...` from `scenarios/api-library/api`.
Set `TEST_DATABASE_URL` to an explicit PostgreSQL test URL with permission
to create schemas. Each database test creates and removes its own schema.
Set `TEST_REDIS_URL` to a test Redis URL for the cache test. Without these
variables the corresponding integration tests skip. No production connection
variables are used as fallbacks.
