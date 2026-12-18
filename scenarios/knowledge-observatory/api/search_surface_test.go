package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	pkg "github.com/vrooli/ai-go/search"

	"knowledge-observatory/internal/services/docsearch"
)

type thresholdDocSearch struct{}

func (thresholdDocSearch) Search(_ context.Context, q pkg.SearchQuery, _ ...pkg.SearchOption) (pkg.SearchResponse, error) {
	return pkg.SearchResponse{
		Query:  q.Query,
		Method: "hybrid",
		Results: []pkg.SearchResult{
			{ID: "above", Score: 0.61, Snippet: "above threshold"},
			{ID: "at", Score: 0.60, Snippet: "at threshold"},
			{ID: "below", Score: 0.59, Snippet: "below threshold"},
		},
	}, nil
}

func (thresholdDocSearch) Status(context.Context) pkg.StatusReport { return pkg.StatusReport{} }

type responseDocSearch struct {
	response pkg.SearchResponse
	status   pkg.StatusReport
	err      error
}

func (e responseDocSearch) Search(context.Context, pkg.SearchQuery, ...pkg.SearchOption) (pkg.SearchResponse, error) {
	return e.response, e.err
}

func (e responseDocSearch) Status(context.Context) pkg.StatusReport { return e.status }

func TestDocSemanticAdapterEnforcesInclusiveThreshold(t *testing.T) {
	adapter := docSemanticAdapter{engine: thresholdDocSearch{}}
	resp, err := adapter.Search(context.Background(), docsearch.SemanticRequest{
		Query:     "known positive",
		Limit:     5,
		Threshold: 0.6,
	})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("Search() returned %d results, want 2 above or at threshold", len(resp.Results))
	}
	if resp.Results[0].ID != "above" || resp.Results[1].ID != "at" {
		t.Fatalf("Search() IDs = [%s, %s], want [above at]", resp.Results[0].ID, resp.Results[1].ID)
	}
}

func TestSearchResponseMakesUnversionedAndFallbackStateExplicit(t *testing.T) {
	server := &Server{docSearch: responseDocSearch{response: pkg.SearchResponse{Method: "text", Reranker: "none"}}}
	request := httptest.NewRequest("POST", "/api/v1/search/query", bytes.NewBufferString(`{"query":"known positive","mode":"auto"}`))
	response := httptest.NewRecorder()
	server.handleSearchQuery(response, request)
	if response.Code != 200 {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	var decoded docSearchQueryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.GenerationState != "unknown" || decoded.SemanticState != "unknown" || decoded.SourceCoverageState != "unknown" {
		t.Fatalf("fallback response claims state: %+v", decoded)
	}
}

func TestSearchResponseReportsActiveGenerationAndSemanticState(t *testing.T) {
	server := &Server{docSearch: responseDocSearch{response: pkg.SearchResponse{
		Method: "hybrid", GenerationID: "gen-1", GenerationCollection: "ko_docs--generation--gen-1",
		GenerationState: "active", SemanticState: "available",
		SourceDigest: "sha256:sources", SourceCount: 8, SourceExclusionDigest: "sha256:exclusions",
		ExcludedSourceCount: 1, SourceCoverageState: "metadata_sealed",
	}}}
	request := httptest.NewRequest("POST", "/api/v1/search/query", bytes.NewBufferString(`{"query":"known positive","mode":"hybrid"}`))
	response := httptest.NewRecorder()
	server.handleSearchQuery(response, request)
	var decoded docSearchQueryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.GenerationID != "gen-1" || decoded.GenerationCollection != "ko_docs--generation--gen-1" || decoded.GenerationState != "active" || decoded.SemanticState != "available" {
		t.Fatalf("generation response = %+v", decoded)
	}
	if decoded.SourceDigest != "sha256:sources" || decoded.SourceCount != 8 || decoded.SourceExclusionDigest != "sha256:exclusions" || decoded.ExcludedSourceCount != 1 || decoded.SourceCoverageState != "metadata_sealed" {
		t.Fatalf("same-query source inventory = %+v", decoded)
	}
}

func TestSearchStatusDoesNotInventGeneration(t *testing.T) {
	server := &Server{docSearch: responseDocSearch{status: pkg.StatusReport{Available: true, Qdrant: true}}}
	request := httptest.NewRequest("GET", "/api/v1/search/status", nil)
	response := httptest.NewRecorder()
	server.handleSearchStatus(response, request)
	var decoded docSearchStatusResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.GenerationState != "unknown" || decoded.GenerationID != "" {
		t.Fatalf("status claims generation: %+v", decoded)
	}
}

func TestSearchFailureReturnsExplicitUnknownWithoutFalseNoHit(t *testing.T) {
	server := &Server{docSearch: responseDocSearch{err: errors.New("backend unavailable")}}
	request := httptest.NewRequest("POST", "/api/v1/search/query", bytes.NewBufferString(`{"query":"known positive","mode":"hybrid"}`))
	response := httptest.NewRecorder()
	server.handleSearchQuery(response, request)
	if response.Code != 200 {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	var decoded docSearchQueryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Method != "unavailable" || decoded.Total != 0 || decoded.GenerationState != "unknown" || decoded.SemanticState != "unknown" || decoded.DegradationCode != "search_unavailable" {
		t.Fatalf("failure response implies a healthy no-hit: %+v", decoded)
	}
}
