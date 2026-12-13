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
	if !ok || !hasGrantedScope(record, spec.Scope) {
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
		http.Error(w, "POST required", 405)
		return
	}
	owner, err := v.hub.identity(r.Context())
	if err != nil {
		http.Error(w, "verified owner required", 401)
		return
	}
	var in hostedsearch.BoundRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if !strings.EqualFold(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]), "application/json") || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !in.Valid() {
		http.Error(w, "invalid search request", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	_, _, key, ok := v.connectionKey(ctx, w, owner, in.ID, in.Connector, true)
	if !ok {
		return
	}
	client := &http.Client{Transport: v.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	p, err := hostedsearch.Keyed(in.Connector, key, client)
	if err != nil {
		http.Error(w, "stored key unavailable", 503)
		return
	}
	page, err := p.Search(ctx, in.Query, in.Limit)
	if err != nil {
		http.Error(w, "provider search failed", 502)
		return
	}
	// A provider must never be able to reflect the credential in a result.
	for _, hit := range page.Results {
		if strings.Contains(hit.URL, key) || strings.Contains(hit.Content, key) || strings.Contains(hit.Title, key) {
			http.Error(w, "provider returned invalid results", 502)
			return
		}
	}
	data, err := json.Marshal(page)
	if err != nil || len(data) > 2<<20 {
		http.Error(w, "provider returned invalid results", 502)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(data); err != nil {
		return
	}
}
