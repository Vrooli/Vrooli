# Scholarly retrieval

Web Search queries public scholarly indexes for paper and theorem leads. Search
terms go to the selected public providers. For private work, derive a public
search phrase separately before calling a scholarly operation.

```bash
web-search scholarly papers "cycle double cover" --limit 10 --json
web-search scholarly papers "cycle double cover" --provider arxiv --arxiv-category math.CO --published-from 2026-01-01 --json
web-search scholarly papers "climate change adaptation" --provider crossref --published-from 2020-01-01 --json
web-search scholarly papers "climate change adaptation" --provider datacite --json
web-search scholarly papers "BRCA1 variant" --provider europepmc --published-from 2020-01-01 --json
web-search scholarly paper arXiv:2607.04365v2 --json
web-search scholarly paper 10.3390/e18110410 --json
web-search scholarly paper 10.5281/zenodo.25146862 --provider datacite --json
web-search scholarly paper 10.1038/s41586-020-2649-2 --provider europepmc --json
web-search scholarly lemmas "every projective module over a local ring is free" --json
web-search scholarly lemmas "every projective module over a local ring is free" --formality formal --json
web-search scholarly lemmas "every projective module over a local ring is free" --provider matlas --json
```

| Operation | Default | Other options |
| --- | --- | --- |
| `papers` | arXiv, OpenAlex, and Delphi in parallel | One provider (`arxiv`, `openalex`, `delphi`, `crossref`, `datacite`, or `europepmc`), inclusive publication dates, arXiv category |
| `paper` | arXiv for arXiv IDs, OpenAlex for DOIs | Select OpenAlex, Crossref, DataCite, or Europe PMC for a DOI; include an arXiv version to pin the returned metadata |
| `lemmas` | TheoremSearch statement index | TheoremSearch formal or mixed graph, explicit Matlas comparison |

Search returns up to 20 results. The default three-provider paper search interleaves
ranked lists and attaches alternate provider records to exact duplicates.
Different explicit arXiv versions remain distinct. The paper `score` is the
reciprocal provider rank. Delphi candidates carry their upstream kind and
primary URL when supplied, including proof registries, submissions, and open
problems. A retrieved statement is a lead to verify against its cited source.
Crossref and DataCite are available by explicit provider selection and exact DOI
lookup. They receive the submitted query and return public bibliographic
metadata. Europe PMC adds biomedical publications, abstracts and exact DOI lookup;
it uses its public REST search endpoint and is paced to one request per second.
Search terms are sent to the selected index. Only bibliographic metadata and
abstracts are returned; article full text keeps its original publisher or author
license, and results link to Europe PMC records for source verification.
Crossref, DataCite, and Europe PMC are opt-in and do not increase the default
three-provider search's latency or external requests. Publication-date filters
are checked against returned records before results are admitted. DataCite narrows bounded ranges of up to ten
years at the provider and applies exact day bounds to returned publication
dates. Its dataset and software records retain those resource kinds.

arXiv searches up to 12 distinct terms across its indexed fields and preserves
quoted phrases. Date filters are inclusive. arXiv applies them to submission dates, while
OpenAlex and Delphi use their publication dates. arXiv and Delphi accept the
arXiv category filter. OpenAlex reports unavailable for that scope. The
returned category labels come from the provider’s metadata.

Coverage records distinguish a healthy answer (`ok` or `empty`) from an
`unavailable`, `timeout`, or `quota` leg. `empty` means that bounded query
returned zero hits. It provides no basis for a novelty claim.
Provider failures appear alongside successful results. Parallel paper search
allows 3.4 seconds per leg. Retry a timed-out index with `--provider` to give
it up to 12 seconds, including any pacing delay. Exact lookup and theorem
retrieval also allow 12 seconds. Shorter caller deadlines take precedence. The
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
[Crossref REST API](https://www.crossref.org/documentation/retrieve-metadata/rest-api/),
[DataCite REST API](https://support.datacite.org/docs/api),
[Delphi API](https://delphi.science/api/v1),
[TheoremSearch API](https://www.theoremsearch.com/docs), and
[Matlas API](https://matlas.ai/docs).
Europe PMC's [REST API documentation](https://dev.europepmc.org/RestfulWebService)
describes search and metadata formats; its [copyright guidance](https://dev.europepmc.org/Copyright)
states that article reuse follows the individual rightsholder's terms.
