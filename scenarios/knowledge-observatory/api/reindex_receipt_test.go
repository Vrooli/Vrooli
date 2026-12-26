package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	pkg "github.com/vrooli/ai-go/search"
	"knowledge-observatory/internal/aisearch"
)

type generationReceiptIndexerStub struct {
	receipt aisearch.GenerationSourceReceipt
	err     error
}

func (s generationReceiptIndexerStub) Status() aisearch.GenerationRunStatus {
	return aisearch.GenerationRunStatus{}
}
func (s generationReceiptIndexerStub) Plan(context.Context) (aisearch.GenerationPlan, error) {
	return aisearch.GenerationPlan{}, nil
}
func (s generationReceiptIndexerStub) Reindex(context.Context) (*pkg.StreamingResult, error) {
	return nil, nil
}
func (s generationReceiptIndexerStub) Cancel() bool { return false }
func (s generationReceiptIndexerStub) SourceReceipt(context.Context, string) (aisearch.GenerationSourceReceipt, error) {
	return s.receipt, s.err
}

func TestGenerationSourceReceiptRouteReturnsVerifiedCoverage(t *testing.T) {
	srv := newTestServer()
	srv.docGenerationIndexer = generationReceiptIndexerStub{receipt: aisearch.GenerationSourceReceipt{
		GenerationID: "gen-7", GenerationState: "active", CoverageState: "complete",
		SourceDigest: "source-sha", SourceCount: 17, ExcludedSourceCount: 1,
		ExclusionDigest: "excluded-sha", Exclusions: []aisearch.SourceExclusion{{
			Scenario: "example", Path: "docs/old.md", Maturity: "retired", Reason: "declared_maturity",
		}},
	}}
	srv.setupRoutes()
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/reindex/generations/gen-7/receipt", nil)
	srv.router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("receipt status = %d: %s", response.Code, response.Body.String())
	}
	var got aisearch.GenerationSourceReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.GenerationID != "gen-7" || got.CoverageState != "complete" || got.SourceCount != 17 || len(got.Exclusions) != 1 || got.Exclusions[0].Path != "docs/old.md" {
		t.Fatalf("receipt payload = %+v", got)
	}
}

func TestGenerationSourceReceiptRouteReturnsNotFound(t *testing.T) {
	srv := newTestServer()
	srv.docGenerationIndexer = generationReceiptIndexerStub{err: aisearch.ErrGenerationNotFound}
	srv.setupRoutes()
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/reindex/generations/missing/receipt", nil)
	srv.router.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing receipt status = %d: %s", response.Code, response.Body.String())
	}
}
