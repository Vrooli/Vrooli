package discovery

// Only Web Search's public, single-provider scholarly queries belong here.
// An index may also have a separately managed key (for example OpenAlex).
func scholarlyIndexes() []entry {
	index := func(id, name, operation, description, docs string) entry {
		return entry{ID: id, Kind: "scholarly", Name: name, Scholarly: operation, Description: description, URL: docs}
	}
	return []entry{
		index("arxiv", "arXiv", "papers", "Preprints, exact arXiv versions and subject categories", "https://info.arxiv.org/help/api/user-manual.html"),
		index("openalex", "OpenAlex", "papers", "Scholarly works, citations and DOI lookup", "https://help.openalex.org/api/"),
		index("delphi", "Delphi", "papers", "Mathematical literature, proof registries and open problems", "https://delphi.science/api/v1"),
		index("crossref", "Crossref", "papers", "Bibliographic search and DOI metadata", "https://www.crossref.org/documentation/retrieve-metadata/rest-api/"),
		index("datacite", "DataCite", "papers", "Research outputs and DOI metadata", "https://support.datacite.org/docs/api"),
		index("europepmc", "Europe PMC", "papers", "Biomedical publications, abstracts and DOI lookup", "https://dev.europepmc.org/RestfulWebService"),
		index("theoremsearch", "TheoremSearch", "lemmas", "Theorem statements and formal proofs", "https://www.theoremsearch.com/docs"),
		index("matlas", "Matlas", "lemmas", "Mathematical theorem and lemma statements", "https://matlas.ai/docs"),
	}
}
