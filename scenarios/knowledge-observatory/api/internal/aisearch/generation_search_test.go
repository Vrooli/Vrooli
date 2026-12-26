package aisearch

import (
	"context"
	"errors"
	"testing"

	pkg "github.com/vrooli/ai-go/search"
)

type generationCatalogStub struct {
	records []pkg.GenerationRecord
	err     error
}

func (c generationCatalogStub) ListGenerationRecords(context.Context, string, string) ([]pkg.GenerationRecord, error) {
	return c.records, c.err
}

func (generationCatalogStub) SaveGenerationRecord(context.Context, pkg.GenerationRecord) error {
	return nil
}

type searchBackendStub struct {
	response pkg.SearchResponse
	status   pkg.StatusReport
	err      error
}

func (b searchBackendStub) Search(context.Context, pkg.SearchQuery, ...pkg.SearchOption) (pkg.SearchResponse, error) {
	return b.response, b.err
}

func (b searchBackendStub) Status(context.Context) pkg.StatusReport { return b.status }

func generationRecord(id, collection string) pkg.GenerationRecord {
	return pkg.GenerationRecord{
		Metadata:       pkg.GenerationMetadata{ID: id, Owner: "knowledge-observatory", Namespace: "knowledge-observatory_docs", Alias: "knowledge-observatory_docs", SourceDigest: "source-digest", SourceCount: 3, SourceExclusionDigest: "exclusion-digest", ExcludedSourceCount: 1},
		CollectionName: collection,
		State:          pkg.GenerationStateActive,
	}
}

func TestGenerationSearchPinsHybridQueryToOneActiveCollection(t *testing.T) {
	var collections []string
	search, err := NewGenerationSearch(generationCatalogStub{records: []pkg.GenerationRecord{generationRecord("gen-7", "knowledge-observatory_docs--generation--gen-7")}}, "knowledge-observatory_docs", "knowledge-observatory_docs", "vrooli-docs", func(collection string) SearchBackend {
		collections = append(collections, collection)
		return searchBackendStub{response: pkg.SearchResponse{Method: "hybrid", Results: []pkg.SearchResult{{ID: "doc"}}}}
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := search.Search(context.Background(), pkg.SearchQuery{Query: "q", Mode: pkg.ModeHybrid})
	if err != nil {
		t.Fatal(err)
	}
	if len(collections) != 1 || collections[0] != "knowledge-observatory_docs--generation--gen-7" {
		t.Fatalf("query collections = %v", collections)
	}
	if response.GenerationID != "gen-7" || response.GenerationCollection != collections[0] || response.GenerationState != "active" || response.SemanticState != "available" || response.SourceDigest != "source-digest" || response.SourceCount != 3 || response.SourceExclusionDigest != "exclusion-digest" || response.ExcludedSourceCount != 1 || response.SourceCoverageState != "metadata_sealed" {
		t.Fatalf("generation evidence = %+v", response)
	}
}

func TestGenerationSearchMarksLegacyAndTextFallbackUnknown(t *testing.T) {
	var collection string
	search, err := NewGenerationSearch(generationCatalogStub{}, "ko", "alias", "vrooli-docs", func(value string) SearchBackend {
		collection = value
		return searchBackendStub{response: pkg.SearchResponse{Method: "text", Results: []pkg.SearchResult{{ID: "lexical"}}}}
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := search.Search(context.Background(), pkg.SearchQuery{Query: "q", Mode: pkg.ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if collection != "vrooli-docs" || response.GenerationID != "" || response.GenerationState != "unknown" || response.SemanticState != "unknown" || response.DegradationCode != "generation_unavailable" || response.SourceDigest != "" || response.SourceCount != 0 || response.SourceExclusionDigest != "" || response.ExcludedSourceCount != 0 || response.SourceCoverageState != "unknown" {
		t.Fatalf("unknown legacy response = collection %q, %+v", collection, response)
	}
}

func TestGenerationSearchRejectsAmbiguousActiveRecordsButUsesUnknownLegacyFallback(t *testing.T) {
	var collection string
	search, err := NewGenerationSearch(generationCatalogStub{records: []pkg.GenerationRecord{generationRecord("a", "col-a"), generationRecord("b", "col-b")}}, "ko", "alias", "vrooli-docs", func(value string) SearchBackend {
		collection = value
		return searchBackendStub{response: pkg.SearchResponse{Method: "hybrid"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := search.Search(context.Background(), pkg.SearchQuery{Query: "q", Mode: pkg.ModeHybrid})
	if err != nil {
		t.Fatal(err)
	}
	if collection != "vrooli-docs" || response.GenerationState != "unknown" || response.GenerationID != "" || response.SemanticState != "unknown" {
		t.Fatalf("ambiguous catalog was not marked unknown: collection %q, %+v", collection, response)
	}
}

func TestGenerationSearchCatalogFailureDoesNotClaimActiveGeneration(t *testing.T) {
	search, err := NewGenerationSearch(generationCatalogStub{err: errors.New("catalog offline")}, "ko", "alias", "vrooli-docs", func(string) SearchBackend {
		return searchBackendStub{response: pkg.SearchResponse{Method: "hybrid"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := search.Search(context.Background(), pkg.SearchQuery{Query: "q", Mode: pkg.ModeHybrid})
	if err != nil {
		t.Fatal(err)
	}
	if response.GenerationState != "unknown" || response.GenerationID != "" || response.SourceDigest != "" || response.SourceCount != 0 || response.SourceExclusionDigest != "" || response.ExcludedSourceCount != 0 || response.SourceCoverageState != "unknown" {
		t.Fatalf("catalog failure response = %+v", response)
	}
}

func TestGenerationSearchStatusUsesCatalogGeneration(t *testing.T) {
	record := generationRecord("gen-7", "physical-7")
	record.Metadata.SourceCount = 3
	record.Metadata.SourceExclusionDigest = "exclusion-sha"
	record.Metadata.ExcludedSourceCount = 2
	search, err := NewGenerationSearch(generationCatalogStub{records: []pkg.GenerationRecord{record}}, "ko", "alias", "legacy", func(collection string) SearchBackend {
		if collection != "physical-7" {
			t.Fatalf("status collection = %q", collection)
		}
		return searchBackendStub{status: pkg.StatusReport{Available: true, Qdrant: true, IndexedCount: 12}}
	})
	if err != nil {
		t.Fatal(err)
	}
	status := search.Status(context.Background())
	if !status.Available || status.GenerationID != "gen-7" || status.GenerationCollection != "physical-7" || status.GenerationState != "active" || status.SourceDigest != "source-digest" || status.IndexedCount != 12 || status.SourceCount != 3 || status.SourceExclusionDigest != "exclusion-sha" || status.ExcludedSourceCount != 2 || status.SourceCoverageState != "metadata_sealed" {
		t.Fatalf("status = %+v", status)
	}
}

func TestGenerationSearchStatusWithoutActiveGenerationReportsUnknownCoverage(t *testing.T) {
	search, err := NewGenerationSearch(generationCatalogStub{}, "ko", "alias", "legacy", func(string) SearchBackend {
		return searchBackendStub{status: pkg.StatusReport{Available: true, SourceCoverageState: "complete", SourceCount: 99}}
	})
	if err != nil {
		t.Fatal(err)
	}
	status := search.Status(context.Background())
	if status.GenerationState != "unknown" || status.SourceCoverageState != "unknown" || status.SourceCount != 0 || status.SourceDigest != "" {
		t.Fatalf("legacy status inferred active coverage: %+v", status)
	}
}

func TestGenerationSearchWithoutLegacyFailsUnavailable(t *testing.T) {
	search, err := NewGenerationSearch(generationCatalogStub{}, "ko", "alias", "", func(string) SearchBackend { return searchBackendStub{} })
	if err != nil {
		t.Fatal(err)
	}
	response, err := search.Search(context.Background(), pkg.SearchQuery{Query: "q", Mode: pkg.ModeHybrid})
	if err == nil || response.GenerationState != "unavailable" || response.SemanticState != "unknown" {
		t.Fatalf("response=%+v err=%v", response, err)
	}
}
