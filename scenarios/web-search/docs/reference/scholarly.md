# Scholarly retrieval

Web Search queries public scholarly indexes for paper and theorem leads. Search
terms go to the selected public providers. For private work, derive a public
search phrase separately before calling a scholarly operation.

```bash
web-search scholarly papers "cycle double cover" --limit 10 --json
web-search scholarly papers "cycle double cover" --provider arxiv --arxiv-category math.CO --published-from 2026-01-01 --json
web-search scholarly paper arXiv:2607.04365v2 --json
web-search scholarly paper 10.3390/e18110410 --json
web-search scholarly lemmas "every projective module over a local ring is free" --json
web-search scholarly lemmas "every projective module over a local ring is free" --formality formal --json
web-search scholarly lemmas "every projective module over a local ring is free" --provider matlas --json
```

| Operation | Default | Other options |
| --- | --- | --- |
| `papers` | arXiv, OpenAlex, and Delphi in parallel | One provider, inclusive publication dates, arXiv category |
| `paper` | arXiv for arXiv IDs, OpenAlex for DOIs | Include an arXiv version to pin the returned metadata |
| `lemmas` | TheoremSearch statement index | TheoremSearch formal or mixed graph, explicit Matlas comparison |

Search returns up to 20 results. The three-provider paper search interleaves
ranked lists and attaches alternate provider records to exact duplicates.
Different explicit arXiv versions remain distinct. The paper `score` is the
reciprocal provider rank. Delphi candidates carry their upstream kind and
primary URL when supplied, including proof registries, submissions, and open
problems. A retrieved statement is a lead to verify against its cited source.

arXiv searches up to 12 distinct terms across its indexed fields and preserves
quoted phrases. Date filters are inclusive. arXiv applies them to submission dates, while
OpenAlex and Delphi use their publication dates. arXiv and Delphi accept the
arXiv category filter. OpenAlex reports unavailable for that scope. The
returned category labels come from the provider’s metadata.

Coverage records distinguish a healthy answer (`ok` or `empty`) from an
`unavailable`, `timeout`, or `quota` leg. `empty` means that bounded query
returned zero hits. It provides no basis for a novelty claim.
Provider failures appear alongside successful results. Paper search allows 3.4
seconds per leg, exact lookup and theorem retrieval allow 12 seconds. The
service observes arXiv’s single-connection, three-second minimum request
interval. The public adapters use fixed HTTPS endpoints without credentials
and do not follow redirects.

For Connect clients, the RPC namespace is
`/vrooli.web_search.v1.scholarly.ScholarlyService/`. Its methods are
`SearchPapers`, `LookupPaper`, and `SearchLemmas`. Both Connect JSON and the
CLI emit `coverage`, `degradations`, and the operation’s `papers` or `lemmas`
array, including empty arrays.

The provider API references are the [arXiv API manual](https://info.arxiv.org/help/api/user-manual.html),
[OpenAlex API](https://help.openalex.org/api/),
[Delphi API](https://delphi.science/api/v1),
[TheoremSearch API](https://www.theoremsearch.com/docs), and
[Matlas API](https://matlas.ai/docs).
