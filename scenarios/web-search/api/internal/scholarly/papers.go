package scholarly

import (
	"context"
	"encoding/xml"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

const (
	arxivEndpoint    = "https://export.arxiv.org/api/query"
	openAlexEndpoint = "https://api.openalex.org/works"
	delphiEndpoint   = "https://delphi.science/api/v1/find"
	arxivInterval    = 3 * time.Second
)

func (s *Service) arxivPapers(ctx context.Context, query, exact string, limit int, dates dateRange, category string) ([]*pb.PaperCandidate, error) {
	// The legacy API requires a single active connection and at least
	// three seconds between request starts, shared across service callers.
	select {
	case s.arxivGate <- struct{}{}:
		defer func() { <-s.arxivGate }()
	case <-ctx.Done():
		return nil, transportFailure(ctx.Err())
	}
	if delay := time.Until(s.arxivNext); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, transportFailure(ctx.Err())
		}
	}

	params := url.Values{"max_results": {strconv.Itoa(limit)}}
	if exact == "" {
		terms := arxivSearchTerms(query)
		if len(terms) == 0 {
			return nil, providerFailure{statusUnavailable, "query has no searchable arXiv terms"}
		}
		search := strings.Join(terms, " AND ")
		if dates.from != "" || dates.to != "" {
			from, to := "19910101", "99991231"
			if dates.from != "" {
				from = strings.ReplaceAll(dates.from, "-", "")
			}
			if dates.to != "" {
				to = strings.ReplaceAll(dates.to, "-", "")
			}
			search += " AND submittedDate:[" + from + "0000 TO " + to + "2359]"
		}
		if category != "" {
			search += " AND cat:" + category
		}
		params.Set("search_query", search)
		params.Set("sortBy", "relevance")
	} else {
		params.Set("id_list", exact)
	}
	s.arxivNext = time.Now().Add(arxivInterval)
	raw, err := s.request(ctx, arxivEndpoint, params, nil, exact != "")
	if err != nil || raw == nil {
		return nil, err
	}
	var feed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Total   *int     `xml:"http://a9.com/-/spec/opensearch/1.1/ totalResults"`
		Entries []struct {
			ID         string `xml:"id"`
			Title      string `xml:"title"`
			Summary    string `xml:"summary"`
			Published  string `xml:"published"`
			Updated    string `xml:"updated"`
			DOI        string `xml:"http://arxiv.org/schemas/atom doi"`
			Comment    string `xml:"http://arxiv.org/schemas/atom comment"`
			Categories []struct {
				Term string `xml:"term,attr"`
			} `xml:"category"`
			Authors []struct {
				Name string `xml:"name"`
			} `xml:"author"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(raw, &feed); err != nil || feed.Total == nil {
		return nil, providerFailure{statusUnavailable, "arXiv returned an invalid Atom feed"}
	}
	rows := make([]*pb.PaperCandidate, 0, limit)
	exactBase, exactVersion := arxivParts(exact)
	for i, entry := range feed.Entries {
		id, version := arxivParts(entry.ID)
		if id == "" || (exact != "" && (id != exactBase || (exactVersion > 0 && version != exactVersion))) {
			continue
		}
		paper := paperCandidate(arxiv, normalizeArxiv(entry.ID), "paper", entry.Title, arxivURL(id, version), i+1)
		paper.ArxivId, paper.Version, paper.Doi = id, version, normalizeDOI(entry.DOI)
		paper.Abstract = textField(entry.Summary, 8000)
		paper.Comment = textField(entry.Comment, 2048)
		paper.Withdrawn = strings.HasPrefix(strings.ToLower(paper.Comment), "withdrawn") ||
			strings.Contains(strings.ToLower(paper.Abstract), "this paper has been withdrawn")
		paper.PublishedAt, paper.UpdatedAt = sourceTime(entry.Published), sourceTime(entry.Updated)
		for _, author := range entry.Authors {
			paper.Authors = append(paper.Authors, textField(author.Name, 256))
		}
		for _, item := range entry.Categories {
			if normalized := arxivCategories[strings.ToLower(item.Term)]; normalized != "" {
				paper.Categories = append(paper.Categories, normalized)
			}
		}
		pickPaperIdentity(paper)
		if (category == "" || slices.Contains(paper.Categories, category)) && dates.contains(paper.PublishedAt) {
			rows = addPaper(rows, paper)
		}
		if len(rows) == limit {
			break
		}
	}
	if len(rows) == 0 && *feed.Total > 0 {
		return nil, providerFailure{statusUnavailable, "arXiv returned records outside the requested identity or date range"}
	}
	return rows, nil
}

type openAlexLocation struct {
	LandingPage string `json:"landing_page_url"`
	PDF         string `json:"pdf_url"`
}

type openAlexWork struct {
	ID          string             `json:"id"`
	DOI         string             `json:"doi"`
	Title       string             `json:"title"`
	Published   string             `json:"publication_date"`
	Updated     string             `json:"updated_date"`
	Abstract    map[string][]int   `json:"abstract_inverted_index"`
	Primary     openAlexLocation   `json:"primary_location"`
	Locations   []openAlexLocation `json:"locations"`
	Authorships []struct {
		Author struct {
			Name string `json:"display_name"`
		} `json:"author"`
	} `json:"authorships"`
}

func (s *Service) openAlexPapers(ctx context.Context, query, doi string, limit int, dates dateRange) ([]*pb.PaperCandidate, error) {
	params := url.Values{"select": {"id,doi,title,publication_date,updated_date,authorships,abstract_inverted_index,primary_location,locations"}}
	endpoint := openAlexEndpoint
	if doi == "" {
		params.Set("search", query)
		params.Set("per_page", strconv.Itoa(limit))
		var filters []string
		if dates.from != "" {
			filters = append(filters, "from_publication_date:"+dates.from)
		}
		if dates.to != "" {
			filters = append(filters, "to_publication_date:"+dates.to)
		}
		if len(filters) > 0 {
			params.Set("filter", strings.Join(filters, ","))
		}
	} else {
		endpoint += "/https://doi.org/" + url.PathEscape(doi)
	}

	raw, err := s.request(ctx, endpoint, params, nil, doi != "")
	if err != nil || raw == nil {
		return nil, err
	}
	var works []openAlexWork
	if doi == "" {
		var response struct {
			Results *[]openAlexWork `json:"results"`
		}
		if err := decodeJSON(raw, &response); err != nil {
			return nil, err
		}
		if response.Results == nil {
			return nil, providerFailure{statusUnavailable, "OpenAlex response omitted results"}
		}
		works = *response.Results
	} else {
		var work openAlexWork
		if err := decodeJSON(raw, &work); err != nil {
			return nil, err
		}
		if normalizeDOI(work.DOI) != doi {
			return nil, providerFailure{statusUnavailable, "OpenAlex returned a different DOI"}
		}
		works = []openAlexWork{work}
	}
	rows := make([]*pb.PaperCandidate, 0, limit)
	for i, work := range works {
		native := strings.TrimPrefix(work.ID, "https://openalex.org/")
		if !openAlexPattern.MatchString(native) {
			continue
		}
		normalizedDOI := normalizeDOI(work.DOI)
		canonical := publicLink(work.Primary.LandingPage)
		if canonical == "" && normalizedDOI != "" {
			canonical = doiURL(normalizedDOI)
		}
		if canonical == "" {
			canonical = "https://openalex.org/" + native
		}
		paper := paperCandidate(openAlex, native, "paper", work.Title, canonical, i+1)
		paper.ArxivId, paper.Version = arxivFromLocations(work.Primary, work.Locations)
		paper.Doi, paper.Abstract = normalizedDOI, openAlexAbstract(work.Abstract)
		paper.PublishedAt, paper.UpdatedAt = sourceTime(work.Published), sourceTime(work.Updated)
		for _, author := range work.Authorships {
			paper.Authors = append(paper.Authors, textField(author.Author.Name, 256))
		}
		pickPaperIdentity(paper)
		if dates.contains(paper.PublishedAt) {
			rows = addPaper(rows, paper)
		}
		if len(rows) == limit {
			break
		}
	}
	return validRows(rows, len(works), openAlex)
}

func arxivFromLocations(primary openAlexLocation, locations []openAlexLocation) (string, int32) {
	for _, location := range append([]openAlexLocation{primary}, locations...) {
		for _, link := range []string{location.LandingPage, location.PDF} {
			if id, version := arxivParts(link); id != "" {
				return id, version
			}
		}
	}
	return "", 0
}

func openAlexAbstract(index map[string][]int) string {
	const maxPositions = 2048
	words := make([]string, maxPositions)
	// Sorting makes malformed duplicate offsets deterministic.
	tokens := make([]string, 0, len(index))
	for token := range index {
		tokens = append(tokens, token)
	}
	slices.Sort(tokens)
	for _, token := range tokens {
		for _, position := range index[token] {
			if position >= 0 && position < maxPositions && words[position] == "" {
				words[position] = textField(token, 64)
			}
		}
	}
	return textField(strings.Join(slices.DeleteFunc(words, func(word string) bool { return word == "" }), " "), 8000)
}

func (s *Service) delphiPapers(ctx context.Context, query string, limit int, dates dateRange, category string) ([]*pb.PaperCandidate, error) {
	if dates.from != "" || dates.to != "" {
		from, to := dates.from, dates.to
		if from == "" {
			from = "*"
		}
		if to == "" {
			to = "*"
		}
		query = "(" + query + ") AND published:[" + from + " TO " + to + "]"
	}
	if category != "" {
		query = "(" + query + ") AND cat:" + category
	}
	params := url.Values{"q": {query}, "limit": {strconv.Itoa(limit)}}
	raw, err := s.request(ctx, delphiEndpoint, params, nil, false)
	if err != nil {
		return nil, err
	}
	var response struct {
		Results *[]struct {
			ID        string    `json:"id"`
			Source    string    `json:"source"`
			Subject   string    `json:"subject"`
			Title     string    `json:"title"`
			Summary   string    `json:"summary"`
			Authors   []string  `json:"authors"`
			URL       string    `json:"url"`
			Page      string    `json:"page"`
			DOI       string    `json:"doi"`
			Published string    `json:"published"`
			Withdrawn bool      `json:"withdrawn"`
			Problem   *struct{} `json:"problem"`
		} `json:"results"`
	}
	if err := decodeJSON(raw, &response); err != nil {
		return nil, err
	}
	if response.Results == nil {
		return nil, providerFailure{statusUnavailable, "Delphi response omitted results"}
	}
	rows := make([]*pb.PaperCandidate, 0, limit)
	for i, item := range *response.Results {
		kind := delphiKind(item.Source, item.Problem != nil)
		canonical := publicLink(item.URL)
		if canonical == "" {
			canonical = publicLink(item.Page)
		}
		paper := paperCandidate(delphi, item.ID, kind, item.Title, canonical, i+1)
		paper.Source, paper.Abstract, paper.PublishedAt = item.Source, textField(item.Summary, 8000), sourceTime(item.Published)
		if subject := arxivCategories[strings.ToLower(item.Subject)]; subject != "" {
			paper.Categories = []string{subject}
		}
		paper.Withdrawn, paper.Doi = item.Withdrawn, normalizeDOI(item.DOI)
		if kind == "paper" {
			paper.ArxivId, paper.Version = arxivParts(item.URL)
			if paper.Doi == "" {
				paper.Doi = normalizeDOI(item.URL)
			}
			pickPaperIdentity(paper)
		}
		for _, author := range item.Authors {
			paper.Authors = append(paper.Authors, textField(author, 256))
		}
		if dates.contains(paper.PublishedAt) {
			rows = addPaper(rows, paper)
		}
		if len(rows) == limit {
			break
		}
	}
	return validRows(rows, len(*response.Results), delphi)
}

func delphiKind(source string, problem bool) string {
	if problem {
		return "problem"
	}
	switch source {
	case "arxiv", "doi":
		return "paper"
	case "palomar", "formal-conjectures", "lean-project":
		return "proof_registry"
	case "hexagon", "app", "agenticpapers", "openai-math", "anthropic-science", "cogentic":
		return "submission"
	default:
		return "webpage"
	}
}

func validRows[T any](rows []T, received int, provider string) ([]T, error) {
	if received > 0 && len(rows) == 0 {
		return nil, providerFailure{statusUnavailable, provider + " returned no usable records"}
	}
	return rows, nil
}
