package scholarly

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

const (
	theoremSearchBase = "https://api.theoremsearch.com"
	matlasEndpoint    = "https://matlas.ai/api/search"
)

func (s *Service) theoremSearchLemmas(ctx context.Context, query string, limit int, formality string) ([]*pb.LemmaCandidate, error) {
	if formality == "formal" || formality == "both" {
		return s.theoremGraphLemmas(ctx, query, limit, formality)
	}
	request := struct {
		Query string `json:"query"`
		Limit int    `json:"n_results"`
	}{Query: query, Limit: limit}
	raw, err := s.request(ctx, theoremSearchBase+"/search", nil, request, false)
	if err != nil {
		return nil, err
	}
	var response struct {
		Theorems *[]struct {
			ID         int64    `json:"theorem_id"`
			Name       string   `json:"name"`
			Body       string   `json:"body"`
			Kind       string   `json:"theorem_type"`
			Link       string   `json:"link"`
			Similarity *float64 `json:"similarity"`
			Paper      struct {
				ID     string `json:"paper_id"`
				Source string `json:"source"`
				Title  string `json:"title"`
				Link   string `json:"link"`
			} `json:"paper"`
		} `json:"theorems"`
	}
	if err := decodeJSON(raw, &response); err != nil {
		return nil, err
	}
	if response.Theorems == nil {
		return nil, providerFailure{statusUnavailable, "TheoremSearch response omitted theorems"}
	}
	rows := newLemmaRows(limit)
	for i, item := range *response.Theorems {
		if item.ID <= 0 {
			continue
		}
		native := strconv.FormatInt(item.ID, 10)
		lemma := lemmaCandidate(theoremSearch, native, item.Name, item.Body, i+1, item.Similarity)
		lemma.Source = item.Paper.Source
		lemma.Library, lemma.SourceTitle = item.Paper.Source, item.Paper.Title
		lemma.Formality, lemma.Kind = "informal", strings.ToLower(item.Kind)
		lemma.CanonicalUrl = firstLink(item.Link, item.Paper.Link)
		if strings.EqualFold(item.Paper.Source, "arxiv") {
			id, version := arxivParts(item.Paper.ID)
			if id != "" {
				lemma.ArxivId = normalizeArxiv(item.Paper.ID)
				if lemma.CanonicalUrl == "" {
					lemma.CanonicalUrl = arxivURL(id, version)
				}
			}
		}
		rows.add(lemma)
		if rows.full() {
			break
		}
	}
	return validRows(rows.results, len(*response.Theorems), theoremSearch)
}

func (s *Service) theoremGraphLemmas(ctx context.Context, query string, limit int, formality string) ([]*pb.LemmaCandidate, error) {
	params := url.Values{"query": {query}, "n_results": {strconv.Itoa(limit)}, "formality": {formality}}
	raw, err := s.request(ctx, theoremSearchBase+"/graph/embedding", params, nil, false)
	if err != nil {
		return nil, err
	}
	var response struct {
		Results *[]struct {
			ID         string   `json:"statement_id"`
			Name       string   `json:"name"`
			Kind       string   `json:"kind"`
			Body       string   `json:"body"`
			Formality  string   `json:"formality"`
			Source     string   `json:"source"`
			Title      string   `json:"title"`
			URL        string   `json:"url"`
			ExternalID string   `json:"external_id"`
			Module     string   `json:"module"`
			Similarity *float64 `json:"similarity"`
		} `json:"results"`
	}
	if err := decodeJSON(raw, &response); err != nil {
		return nil, err
	}
	if response.Results == nil {
		return nil, providerFailure{statusUnavailable, "TheoremSearch graph response omitted results"}
	}
	rows := newLemmaRows(limit)
	for i, item := range *response.Results {
		if formality == "formal" && item.Formality != "formal" {
			continue
		}
		lemma := lemmaCandidate(theoremSearch, item.ID, item.Name, item.Body, i+1, item.Similarity)
		lemma.Source, lemma.SourceTitle, lemma.Formality = item.Source, item.Title, item.Formality
		lemma.Kind, lemma.Module = item.Kind, item.Module
		lemma.CanonicalUrl = publicLink(item.URL)
		switch {
		case item.Formality == "formal" && strings.HasPrefix(item.Source, "Lean"):
			lemma.Prover, lemma.Library = "lean4", item.Title
		case strings.EqualFold(item.Source, "arxiv"):
			if id, version := arxivParts(item.ExternalID); id != "" {
				lemma.ArxivId = normalizeArxiv(item.ExternalID)
				if lemma.CanonicalUrl == "" {
					lemma.CanonicalUrl = arxivURL(id, version)
				}
			}
		}
		if lemma.CanonicalUrl == "" && item.ID != "" {
			lemma.CanonicalUrl = theoremSearchBase + "/graph/statement/" + url.PathEscape(item.ID)
		}
		rows.add(lemma)
		if rows.full() {
			break
		}
	}
	return validRows(rows.results, len(*response.Results), theoremSearch)
}

func (s *Service) matlasLemmas(ctx context.Context, query string, limit int) ([]*pb.LemmaCandidate, error) {
	request := struct {
		Query string `json:"query"`
		Limit int    `json:"num_results"`
	}{Query: query, Limit: max(10, limit)}
	raw, err := s.request(ctx, matlasEndpoint, nil, request, false)
	if err != nil {
		return nil, err
	}
	var entries *[]struct {
		ID        string `json:"candidate_id"`
		Kind      string `json:"type"`
		Name      string `json:"entity_name"`
		Statement string `json:"statement"`
		DOI       string `json:"doi"`
		Title     string `json:"title"`
		Journal   string `json:"journal"`
	}
	if err := decodeJSON(raw, &entries); err != nil {
		return nil, err
	}
	if entries == nil {
		return nil, providerFailure{statusUnavailable, "Matlas returned no results array"}
	}
	rows := newLemmaRows(limit)
	for i, item := range *entries {
		lemma := lemmaCandidate(matlas, item.ID, item.Name, item.Statement, i+1, nil)
		lemma.Source, lemma.SourceTitle, lemma.Formality = item.Kind, item.Title, "informal"
		lemma.Library, lemma.Doi = item.Journal, normalizeDOI(item.DOI)
		if lemma.Doi != "" {
			lemma.CanonicalUrl = doiURL(lemma.Doi)
		}
		rows.add(lemma)
		if rows.full() {
			break
		}
	}
	return validRows(rows.results, len(*entries), matlas)
}

func firstLink(raw ...string) string {
	for _, candidate := range raw {
		if canonical := publicLink(candidate); canonical != "" {
			return canonical
		}
	}
	return ""
}

func lemmaCandidate(provider, native, name, statement string, rank int, similarity *float64) *pb.LemmaCandidate {
	score := 1 / float64(rank)
	if similarity != nil {
		score = *similarity
	}
	return &pb.LemmaCandidate{
		Id: provider + ":" + native, Provider: provider, ProviderId: native,
		Name: textField(name, 512), Statement: textField(statement, 8000), Rank: int32(rank), Score: score,
	}
}

type lemmaRows struct {
	results []*pb.LemmaCandidate
	seen    map[string]struct{}
	limit   int
}

func newLemmaRows(limit int) lemmaRows {
	return lemmaRows{
		results: make([]*pb.LemmaCandidate, 0, limit),
		seen:    make(map[string]struct{}, limit), limit: limit,
	}
}

func (l *lemmaRows) add(result *pb.LemmaCandidate) {
	if result.ProviderId == "" || result.Statement == "" {
		return
	}
	if _, ok := l.seen[result.Id]; ok {
		return
	}
	l.seen[result.Id] = struct{}{}
	l.results = append(l.results, result)
}

func (l lemmaRows) full() bool { return len(l.results) >= l.limit }
