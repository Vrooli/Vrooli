package main

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

// Only include snippets with recorded provenance. Popularity is not verification.
func getCodeGenSpecHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := catalogID(w, r)
	if !ok {
		return
	}
	api, endpoints, snippets, auth, err := repository.New(db).CodeGenSpec(r.Context(), id)
	if err == sql.ErrNoRows {
		catalogError(w, 404, "API not found")
		return
	}
	if err != nil {
		catalogError(w, 500, "failed to read API specification")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{
		"api": api, "endpoints": endpoints, "code_snippets": snippets,
		"generation_hints": map[string]any{"auth_pattern": getAuthPattern(auth), "sdk_available": nil},
	})
}

type codeMatch struct {
	SearchResult
	Metadata struct {
		Languages postgres.StringArray `json:"supported_languages"`
		Count     int                  `json:"snippet_count"`
		SDK       *bool                `json:"sdk_available"`
	} `json:"code_generation"`
}

func searchCodeGenAPIsHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Capability string   `json:"capability"`
		Languages  []string `json:"languages"`
		MaxPrice   *float64 `json:"max_price"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil || req.MaxPrice != nil && !validPrice(*req.MaxPrice) {
		catalogError(w, 400, "invalid code search")
		return
	}
	params := normalizeSearchParams(SearchRequest{Query: req.Capability, Limit: 10, MaxPrice: req.MaxPrice})
	matches, err := executeFullTextSearch(r.Context(), params)
	if err != nil {
		catalogError(w, 500, "search failed")
		return
	}
	results := make([]codeMatch, len(matches))
	byID := map[string]*codeMatch{}
	ids := make([]string, len(matches))
	for i, item := range matches {
		results[i].SearchResult = item
		results[i].Metadata.Languages = postgres.StringArray{}
		ids[i] = item.ID
		byID[item.ID] = &results[i]
	}
	coverage, err := repository.New(db).CodeGenCoverage(r.Context(), ids, req.Languages)
	if err != nil {
		catalogError(w, 500, "failed to load snippet coverage")
		return
	}
	for _, item := range coverage {
		if byID[item.APIID] == nil {
			catalogError(w, 500, "invalid snippet coverage")
			return
		}
		byID[item.APIID].Metadata.Count = item.Count
		byID[item.APIID].Metadata.Languages = postgres.StringArray(item.Languages)
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{"results": results, "total": len(results)})
}
