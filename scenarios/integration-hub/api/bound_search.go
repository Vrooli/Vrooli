package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/hostedsearch"
	"github.com/vrooli/cli-core/keycatalog"
)

func searchBound(record ConnectionRecord) bool {
	spec, ok := keycatalog.Lookup(record.ConnectorID)
	// Catalog membership alone does not implement a hosted-search adapter.
	_, hasSearchAdapter := hostedsearch.KeyEnv(record.ConnectorID)
	if !ok || !hasSearchAdapter || !hasGrantedScope(record, spec.Scope) {
		return false
	}
	for _, b := range record.Bindings {
		if b.GetScenarioSlug() == "web-search" && b.GetContext() == "live-search" {
			return true
		}
	}
	return false
}

// This endpoint performs exactly one owner-requested search. It cannot list
// credentials, return a key, select an arbitrary URL, or enable background use.
func (v providerVerifier) boundSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	owner, err := v.hub.identity(r.Context())
	if err != nil {
		http.Error(w, "verified owner required", http.StatusUnauthorized)
		return
	}
	in, ok := decodeBoundSearchRequest(w, r)
	if !ok {
		http.Error(w, "invalid search request", http.StatusBadRequest)
		return
	}
	v.executeBoundSearch(w, r, owner, in)
}

func decodeBoundSearchRequest(w http.ResponseWriter, r *http.Request) (hostedsearch.BoundRequest, bool) {
	var in hostedsearch.BoundRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if !strings.EqualFold(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]), "application/json") || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !in.Valid() {
		return hostedsearch.BoundRequest{}, false
	}
	return in, true
}

func (v providerVerifier) executeBoundSearch(w http.ResponseWriter, r *http.Request, owner string, in hostedsearch.BoundRequest) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	_, _, key, ok := v.connectionKey(ctx, w, owner, in.ID, in.Connector, true)
	if !ok {
		return
	}
	client := &http.Client{Transport: v.transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	p, err := hostedsearch.Keyed(in.Connector, key, client)
	if err != nil {
		http.Error(w, "stored key unavailable", http.StatusServiceUnavailable)
		return
	}
	page, err := p.Search(ctx, in.Query, in.Limit)
	if err != nil {
		http.Error(w, "provider search failed", http.StatusBadGateway)
		return
	}
	// A provider must never be able to reflect the credential in a result.
	for _, hit := range page.Results {
		if strings.Contains(hit.URL, key) || strings.Contains(hit.Content, key) || strings.Contains(hit.Title, key) {
			http.Error(w, "provider returned invalid results", http.StatusBadGateway)
			return
		}
	}
	data, ok := marshalBoundSearchPage(page)
	if !ok {
		http.Error(w, "provider returned invalid results", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func marshalBoundSearchPage(page hostedsearch.SearchPage) ([]byte, bool) {
	data, err := json.Marshal(page)
	if err != nil || len(data) > 2<<20 {
		return nil, false
	}
	return data, true
}
