# API Library Search Hub eval review packet

**State: candidate examples only. No independent review has been recorded.**

These queries were run against the local API Library integration directory on
2026-12-13. Each listed ID appeared in the returned results. This is collection
evidence, not approval that the query is a good acceptance label. An independent
reviewer should check intent, ranking expectations, and whether the result is a
meaningful positive before any case enters the frozen denominator.

| Candidate query | Candidate expected ID | Surface | Review notes |
|---|---|---|---|
| `firecrawl scraping` | `hub.firecrawl` | managed API key | Also returns `mcp.firecrawl`; decide whether the case should accept either or specifically the key connector. |
| `openalex scholarly` | `scholarly.openalex` | scholarly index | Also returns `hub.openalex`; review whether that ambiguity is useful. |
| `crossref doi` | `scholarly.crossref` | scholarly index | Narrow DOI lookup intent. |
| `context7 library documentation` | `mcp.context7` | MCP server | Documentation lookup intent. |
| `microsoft learn documentation` | `mcp.microsoft-learn` | MCP server | Documentation and code examples. |
| `aws documentation` | `mcp.aws-knowledge` | MCP server | AWS documentation search. |
| `google search console` | `mcp.gsc` | MCP server | Also returns two unreviewed APIs.guru listings; ensure they do not satisfy the positive expectation. |
| `replicate image video` | `hub.replicate` | managed API key | Image and video generation. |
| `fred economic series` | `hub.fred` | managed API key | Economic time-series research. |
| `openrouter models` | `hub.openrouter` | managed API key | Model access. |
| `exa semantic search` | `hub.exa` | managed API key | Web research and semantic search. |
| `tavily research search` | `hub.tavily` | managed API key | Web research. |

Reproduce an individual candidate with:

```bash
api-library catalog integrations '<query>' --json
```

The tracked suite remains `api-library.integrations.primary`. Its two existing
positive cases are below Search Hub's floor of twelve, so no evaluation run or
denominator freeze is eligible until an independent reviewer checks and accepts
the fixed set. Record reviewer identity and durable evidence URI using
`search-hub evals denominator-freeze`; do not mark these proposals reviewed in
the interim. The separate orphan suite `source-ledger.agent-memory.primary`
also remains untouched pending its owner review.
