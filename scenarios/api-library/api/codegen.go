package main

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/lib/pq"
)

// Only include snippets with recorded provenance. Popularity is not verification.
func getCodeGenSpecHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := catalogID(w, r)
	if !ok {
		return
	}
	const query = `SELECT json_build_object('id',id,'name',name,'provider',provider,'description',description,
 'base_url',base_url,'documentation',documentation_url,'auth_type',auth_type,'version',version),COALESCE(auth_type,''),
 COALESCE((SELECT json_agg(json_build_object('path',path,'method',method,'description',description,
 'parameters',request_schema,'response_schema',response_schema,'requires_auth',requires_auth,
 'rate_limit',json_build_object('requests',rate_limit_requests,'period',rate_limit_period))
 ORDER BY method,path) FROM endpoints WHERE api_id=a.id),'[]'),
 COALESCE((SELECT json_agg(s) FROM (
 SELECT id,language,code,description,dependencies,official,tested,community_verified,
 COALESCE(helpful_count,0)-COALESCE(not_helpful_count,0) AS vote_count
 FROM verified_snippets WHERE api_id=a.id ORDER BY official DESC NULLS LAST,vote_count DESC,id LIMIT 5
 ) s),'[]') FROM apis a WHERE id=$1`
	var api, endpoints, snippets json.RawMessage
	var auth string
	err := db.QueryRowContext(r.Context(), query, id).Scan(&api, &auth, &endpoints, &snippets)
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
		Languages pq.StringArray `json:"supported_languages"`
		Count     int            `json:"snippet_count"`
		SDK       *bool          `json:"sdk_available"`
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
		results[i].Metadata.Languages = pq.StringArray{}
		ids[i] = item.ID
		byID[item.ID] = &results[i]
	}
	if len(ids) > 0 {
		rows, err := db.QueryContext(r.Context(), `SELECT api_id,COUNT(*),array_agg(DISTINCT language ORDER BY language)
 FROM verified_snippets WHERE api_id=ANY($1) AND (COALESCE(cardinality($2::text[]),0)=0 OR language=ANY($2)) GROUP BY api_id`, pq.Array(ids), pq.Array(req.Languages))
		if err != nil {
			catalogError(w, 500, "failed to load snippet coverage")
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var count int
			var langs pq.StringArray
			if rows.Scan(&id, &count, &langs) != nil || byID[id] == nil {
				catalogError(w, 500, "invalid snippet coverage")
				return
			}
			byID[id].Metadata.Count = count
			byID[id].Metadata.Languages = langs
		}
		if rows.Err() != nil {
			catalogError(w, 500, "incomplete snippet coverage")
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{"results": results, "total": len(results)})
}
