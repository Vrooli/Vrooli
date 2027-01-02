# Integration sources and trust

Built-in sources include first-party connector and MCP metadata, scholarly indexes, APIs.guru OpenAPI data, the attributed `RitOnchain/awesome-free-ai-apis` repository, and the pinned `public-apis/public-apis` directory. External entries retain source attribution and unreviewed trust; they are discovery metadata and never executable setup instructions. Trust is a statement about provenance/review, not a security guarantee. Check the license for each directory and the provider's terms for each listed API.

API Library also indexes the pinned `punkpeye/awesome-mcp-servers` Server Implementations list: more than 5,000 source repositories with category, project link, pinned README-row attribution, and the list repository's MIT license. Each project has independent licensing and security posture. These rows remain unreviewed and non-executable. The Official MCP Registry remains the live protocol-aware listing source.
## Compare access options

Use the same filters in the Integrations search box or the CLI.

```bash
api-library catalog integrations provider:firecrawl
api-library catalog integrations provider:firecrawl access:oauth tool:firecrawl_search
api-library catalog integrations access:public
integration-hub status --provider firecrawl --mcp-only
```

Select **All options for firecrawl** on a result to clear other filters and
compare the built-in connector, public tools, documentation and OAuth server.
`provider:` uses exact provider IDs. `access:` accepts `public`, `key`, `oauth`
and `host`. These filters only match built-in entries. Setup metadata describes
available methods. Check local status for evidence of successful calls.

Run `api-library catalog integrations source:hub firecrawl` to find the provider’s key page and the `integration-hub connect firecrawl` command. Built-in Hub connectors use the optional `key_page` from the shared key catalog. When a reviewed page is unavailable, the directory keeps the manual setup command. Keep credentials out of chat and API Library.


Firecrawl is indexed as a web research provider. Integration Hub manages its API key, provider health check, bound search, and one-page Markdown scraping. Search and scraping require separate explicit Web Search bindings; provider calls may consume Firecrawl credits. See the Hub's [Firecrawl workflow](../../../integration-hub/docs/START-HERE.md#use-firecrawl-for-one-page-scrape).

Jina AI is indexed as a managed research connector for web search, page reading, embeddings, and reranking. Integration Hub stores its API key, but does not advertise a health check because the documented model-list endpoint does not require authentication and therefore cannot verify the saved key. See [Jina's API reference](https://docs.jina.ai/) and [API key manager](https://jina.ai/api-dashboard/key-manager).

Portfolio connectors also include Linear for project tracking, Notion for workspace research, PostHog for product analytics, and Resend for transactional email. Their API credentials are managed by Integration Hub. Only Notion currently exposes a reviewed generic check; Linear's GraphQL access is POST-only, PostHog's API host is region-specific, and Resend sending-only keys cannot list account metadata. See the Hub's [connector and health contracts](../../../integration-hub/docs/concepts/INTEGRATIONS.md).

GitHub is available as an owner-managed connector for approved portfolio
repositories. Use a fine-grained personal access token scoped only to the
repositories and read permissions you need. Integration Hub's provider check
calls GitHub's authenticated-user endpoint to confirm that the token is
recognized; it does not verify repository selection or permission coverage.
Community and public MCP listings cannot register a GitHub connector or
receive a credential. See the [GitHub endpoint's token requirements](https://docs.github.com/en/rest/users/users?apiVersion=2026-03-10).
