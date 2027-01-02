package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestClassifyCollectionOwnership(t *testing.T) {
	t.Run("default collection is KO managed", func(t *testing.T) {
		key, label := classifyCollectionOwnership(defaultKnowledgeCollection, 0, 0)
		if key != "knowledge_observatory" {
			t.Fatalf("expected knowledge_observatory key, got %q", key)
		}
		if label == "" {
			t.Fatal("expected non-empty label")
		}
	})

	t.Run("provenance in both stores is KO managed", func(t *testing.T) {
		key, _ := classifyCollectionOwnership("custom", 5, 5)
		if key != "knowledge_observatory" {
			t.Fatalf("expected knowledge_observatory key, got %q", key)
		}
	})

	t.Run("partial provenance is mixed", func(t *testing.T) {
		key, _ := classifyCollectionOwnership("custom", 5, 0)
		if key != "mixed" {
			t.Fatalf("expected mixed key, got %q", key)
		}
	})

	t.Run("no provenance is unknown", func(t *testing.T) {
		key, _ := classifyCollectionOwnership("external", 0, 0)
		if key != "external_or_unknown" {
			t.Fatalf("expected external_or_unknown key, got %q", key)
		}
	})
}

func TestMapCollectionRecordPreview(t *testing.T) {
	point := qdrantPoint{
		ID: "point-1",
		Payload: map[string]interface{}{
			"namespace":    "docs",
			"document_id":  "doc-1",
			"chunk_index":  2.0,
			"content_hash": "abc",
			"content":      "hello world",
			"tags":         []interface{}{"a", "b"},
		},
	}

	record := mapCollectionRecordPreview(point)
	if record.ID != "point-1" {
		t.Fatalf("record id mismatch: %q", record.ID)
	}
	if record.Namespace != "docs" {
		t.Fatalf("namespace mismatch: %q", record.Namespace)
	}
	if record.DocumentID != "doc-1" {
		t.Fatalf("document mismatch: %q", record.DocumentID)
	}
	if record.ChunkIndex == nil || *record.ChunkIndex != 2 {
		t.Fatalf("chunk index mismatch: %+v", record.ChunkIndex)
	}
	if len(record.Tags) != 2 {
		t.Fatalf("expected 2 tags, got %d", len(record.Tags))
	}
	if record.ContentPreview == "" {
		t.Fatal("expected content preview")
	}
}

func TestScrollCollectionPointsReportsTruncation(t *testing.T) {
	t.Run("next page after the bound means truncated", func(t *testing.T) {
		qdrant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"result":{"points":[{"id":"p1","payload":{}}],"next_page_offset":2}}`))
		}))
		defer qdrant.Close()

		srv := newTestServer()
		srv.config.QdrantURL = qdrant.URL
		points, truncated, err := srv.scrollCollectionPoints(context.Background(), "alpha", 1, false, nil)
		if err != nil {
			t.Fatalf("scrollCollectionPoints: %v", err)
		}
		if len(points) != 1 || !truncated {
			t.Fatalf("points=%d truncated=%t, want one point and truncated", len(points), truncated)
		}
	})

	t.Run("no next page at the bound is complete", func(t *testing.T) {
		qdrant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"result":{"points":[{"id":"p1","payload":{}}],"next_page_offset":null}}`))
		}))
		defer qdrant.Close()

		srv := newTestServer()
		srv.config.QdrantURL = qdrant.URL
		points, truncated, err := srv.scrollCollectionPoints(context.Background(), "alpha", 1, false, nil)
		if err != nil {
			t.Fatalf("scrollCollectionPoints: %v", err)
		}
		if len(points) != 1 || truncated {
			t.Fatalf("points=%d truncated=%t, want one point and complete", len(points), truncated)
		}
	})
}

func TestScrollCollectionPointsRejectsMalformedAndContradictoryEmptyPages(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "missing result envelope", body: `{}`},
		{name: "missing points field", body: `{"result":{}}`},
		{name: "null points field", body: `{"result":{"points":null,"next_page_offset":null}}`},
		{name: "empty page with continuation", body: `{"result":{"points":[],"next_page_offset":2}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			qdrant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))
			defer qdrant.Close()

			srv := newTestServer()
			srv.config.QdrantURL = qdrant.URL
			points, truncated, err := srv.scrollCollectionPoints(context.Background(), "alpha", 10, false, nil)
			if err == nil {
				t.Fatalf("expected malformed scroll response error, got points=%d truncated=%t", len(points), truncated)
			}
			if len(points) != 0 || truncated {
				t.Fatalf("malformed response must not yield a collection projection: points=%d truncated=%t", len(points), truncated)
			}
		})
	}
}

func TestScrollCollectionPointsAcceptsExplicitEmptyCollection(t *testing.T) {
	qdrant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":{"points":[],"next_page_offset":null}}`))
	}))
	defer qdrant.Close()

	srv := newTestServer()
	srv.config.QdrantURL = qdrant.URL
	points, truncated, err := srv.scrollCollectionPoints(context.Background(), "alpha", 10, false, nil)
	if err != nil {
		t.Fatalf("explicit empty collection should be complete: %v", err)
	}
	if len(points) != 0 || truncated {
		t.Fatalf("points=%d truncated=%t, want explicit complete empty collection", len(points), truncated)
	}
}

func TestHandleDedupeContentRejectsTruncatedCollectionBeforeDeleting(t *testing.T) {
	scrollCalls := 0
	deleteCalls := 0
	qdrant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/points/delete") {
			deleteCalls++
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}

		var request qdrantScrollRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode scroll request: %v", err)
		}
		scrollCalls++
		points := make([]map[string]interface{}, request.Limit)
		for i := range points {
			points[i] = map[string]interface{}{
				"id":      fmt.Sprintf("%d-%d", scrollCalls, i),
				"payload": map[string]interface{}{"namespace": "docs", "content_hash": "duplicate"},
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"result": map[string]interface{}{
				"points":           points,
				"next_page_offset": scrollCalls * request.Limit,
			},
		})
	}))
	defer qdrant.Close()

	srv := newTestServer()
	srv.config.QdrantURL = qdrant.URL
	srv.router.HandleFunc("/api/v1/knowledge/collections/{collection}/maintenance/dedupe-content", srv.handleDedupeContent).Methods(http.MethodPost)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/knowledge/collections/alpha/maintenance/dedupe-content", strings.NewReader(`{"dry_run":false}`))
	rec := httptest.NewRecorder()
	srv.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if scrollCalls < 2 {
		t.Fatalf("scroll calls=%d, want a multi-page read", scrollCalls)
	}
	if deleteCalls != 0 {
		t.Fatalf("delete calls=%d, want no deletes for an incomplete scan", deleteCalls)
	}
}

func TestHandleDeleteCollection(t *testing.T) {
	t.Run("deletes qdrant collection and returns deleted response", func(t *testing.T) {
		qdrant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodDelete {
				t.Fatalf("method=%s", r.Method)
			}
			if r.URL.Path != "/collections/alpha" {
				t.Fatalf("path=%s", r.URL.Path)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}))
		defer qdrant.Close()

		srv := newTestServer()
		srv.config.QdrantURL = qdrant.URL
		srv.router = mux.NewRouter()
		srv.router.HandleFunc("/api/v1/knowledge/collections/{collection}", srv.handleDeleteCollection).Methods(http.MethodDelete)

		req := httptest.NewRequest(http.MethodDelete, "/api/v1/knowledge/collections/alpha", nil)
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp deleteCollectionResponse
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if !resp.Deleted {
			t.Fatal("expected deleted=true")
		}
		if resp.Collection != "alpha" {
			t.Fatalf("collection=%q", resp.Collection)
		}
	})

	t.Run("returns not found when qdrant collection is missing", func(t *testing.T) {
		qdrant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"not_found"}`))
		}))
		defer qdrant.Close()

		srv := newTestServer()
		srv.config.QdrantURL = qdrant.URL
		srv.router = mux.NewRouter()
		srv.router.HandleFunc("/api/v1/knowledge/collections/{collection}", srv.handleDeleteCollection).Methods(http.MethodDelete)

		req := httptest.NewRequest(http.MethodDelete, "/api/v1/knowledge/collections/missing", nil)
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})
}
