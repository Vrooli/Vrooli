package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQdrantFallbackHTTPClientDoesNotForwardKeyAcrossRedirect(t *testing.T) {
	redirectCalls := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirectCalls++
	}))
	defer target.Close()
	var sourceCalls int
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceCalls++
		if r.Header.Get("api-key") != "fixture-secret" {
			t.Error("Qdrant key missing from configured destination")
		}
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
	}))
	defer source.Close()

	client := &SemanticSearchClient{QdrantURL: source.URL, QdrantCollection: "test", QdrantAPIKey: "fixture-secret"}
	_, _, err := client.searchQdrant(context.Background(), []float32{0.25}, SearchParams{Limit: 1})
	if err == nil || sourceCalls != 1 || redirectCalls != 0 {
		t.Fatalf("redirect result err=%v source_calls=%d target_calls=%d", err, sourceCalls, redirectCalls)
	}
}

func TestQdrantResponseIsBoundedAndErrorBodyIsNotReflected(t *testing.T) {
	if _, _, err := decodeQdrantResults(strings.NewReader(strings.Repeat("x", maxQdrantResponseBytes+1))); err == nil {
		t.Fatal("oversized Qdrant response was accepted")
	}
	if _, _, err := decodeQdrantResults(strings.NewReader(`{"result":[]} trailing`)); err == nil {
		t.Fatal("trailing Qdrant data was accepted")
	}
	const secretBody = "provider-internal diagnostic secret"
	err := qdrantStatusError(&http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(secretBody))})
	if err == nil || strings.Contains(err.Error(), secretBody) || !strings.Contains(err.Error(), "401") {
		t.Fatalf("unsafe Qdrant status error: %v", err)
	}
}

func TestTitleWordsPreservesUnicodeAndPunctuationBoundaries(t *testing.T) {
	if got := titleWords("über-api docs"); got != "Über-Api Docs" {
		t.Fatalf("titleWords = %q", got)
	}
}
