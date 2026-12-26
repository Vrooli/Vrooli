package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func TestRecommendationEvidence(t *testing.T) {
	unknown := recommendation{}
	unknown.summarize()
	if unknown.Score != 0 || unknown.Reliability != "No data" {
		t.Fatal(unknown)
	}
	zero := 0.0
	reported := recommendation{Requests: 25, Errors: 5, Price: &zero}
	reported.summarize()
	if reported.Reliability != "80.0%" || reported.Score != 62 {
		t.Fatal(reported)
	}
	tiny := 0.000001
	if !strings.Contains(formatPricingSummary(&tiny), "$0.000001 per request") || strings.Contains(formatPricingSummary(&zero), "Free") || !strings.Contains(formatPricingSummary(nil), "unknown") {
		t.Fatal("misleading prices")
	}
	if validPrice(math.NaN()) || validPrice(math.Inf(1)) {
		t.Fatal("invalid price accepted")
	}
}

func TestInvalidDiscoveryFilters(t *testing.T) {
	for _, handler := range []http.HandlerFunc{recommendationsHandler(time.Now), searchAPIsHandler} {
		for _, v := range []string{"-1", "NaN", "Inf", "abc", "0&max_price=4"} {
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest("GET", "/?q=api&max_price="+v, nil))
			assertErrorResponse(t, w, 400, "max_price")
		}
	}
	for _, v := range []string{"configured=unknown", "configured=true&configured_only=false"} {
		w := httptest.NewRecorder()
		searchAPIsHandler(w, httptest.NewRequest("GET", "/?q=api&"+v, nil))
		assertErrorResponse(t, w, 400, "configured")
	}
	w := callHandler(t, searchAPIsHandler, testutil.Request{Method: "POST", Path: "/search", Body: `{"query":"api","filters":{"max_price":-1}}`})
	assertErrorResponse(t, w, 400, "max_price")
	for _, body := range []string{`{"requests":1,"errors":2}`, `{"requests":-1}`, `{"requests":1,"data_mb":-1}`} {
		w := callHandler(t, trackUsageHandler, testutil.Request{Method: "POST", Path: "/usage", Body: body})
		assertErrorResponse(t, w, 400, "usage")
	}
}

func TestCatalogPriceAndUsage(t *testing.T) {
	env := setupTestEnvironment(t)
	monthly := setupTestAPI(t, env.DB, "Monthly evidence")
	paid := setupTestAPI(t, env.DB, "Metered evidence")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := env.DB.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO pricing_tiers(api_id,name,price_per_request,monthly_cost) VALUES ($1,'monthly',NULL,0),($2,'small',0.000001,10),($2,'large',0.1,0)", monthly.API.ID, paid.API.ID)
	exec("INSERT INTO api_usage_logs(api_id,action,requests,errors) VALUES ($1,'use',2,1),($1,'use',8,0),($1,'view',10,5),($1,'use',1,3)", paid.API.ID)
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	handler := recommendationsHandler(func() time.Time { return stamp })
	fetch := func(filter string) []recommendation {
		t.Helper()
		w := callHandler(t, handler, testutil.Request{Method: "GET", Path: "/recommendations?capability=evidence" + filter})
		var result struct {
			Recommendations []recommendation
			Generated       time.Time `json:"generated_at"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Recommendations == nil || !result.Generated.Equal(stamp) {
			t.Fatal(w.Code, w.Body.String())
		}
		return result.Recommendations
	}
	rows := fetch("")
	if len(rows) != 2 || rows[0].Requests != 10 || rows[0].Reliability != "90.0%" || rows[0].Price == nil || *rows[0].Price != 0.000001 || rows[1].Price != nil || rows[1].Reliability != "No data" {
		t.Fatal(rows)
	}
	if len(fetch("&max_price=0")) != 0 || len(fetch("&max_price=0.000001")) != 1 {
		t.Fatal("recommendations bypassed price filter")
	}
	v := 0.0
	hits, err := executeFullTextSearch(t.Context(), SearchParams{Query: "evidence", Limit: 10, MaxPrice: &v})
	if err != nil || len(hits) != 0 {
		t.Fatal(hits, err)
	}
	v = 0.000001
	hits, err = executeFullTextSearch(t.Context(), SearchParams{Query: "evidence", Limit: 10, MaxPrice: &v})
	if err != nil || len(hits) != 1 || hits[0].ID != paid.API.ID {
		t.Fatal(hits, err)
	}
}

func TestIntegrationEvidenceRoutes(t *testing.T) {
	env := setupTestEnvironment(t)
	id := setupTestAPI(t, db, "Findable").API.ID
	get := func(path string) map[string]any {
		t.Helper()
		w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: "GET", Path: "/api/v1/" + path})
		return assertJSONResponse(t, w, 200, nil)
	}
	analytics := func() map[string]any { return get("apis/" + id + "/analytics")["summary"].(map[string]any) }
	if analytics()["error_rate"] != nil {
		t.Fatal("empty history reported a rate")
	}
	for _, q := range []string{
		`INSERT INTO api_usage_logs(api_id,action,requests,errors) VALUES ($1,'use',10,1),($1,'view',10,5),($1,'use',1,3)`,
		`INSERT INTO endpoints(api_id,path,method) VALUES ($1,'/find','GET')`,
		`INSERT INTO integration_snippets(api_id,title,language,code,snippet_type,official) VALUES ($1,'Official','go','example','basic_request',true),($1,'Other','python','other','basic_request',false)`,
		`INSERT INTO api_credentials(api_id,environment,is_configured) VALUES ($1,'production',true)`,
	} {
		if _, err := db.ExecContext(context.Background(), q, id); err != nil {
			t.Fatal(err)
		}
	}
	if summary := analytics(); summary["error_rate"] != 10.0 || summary["total_requests"] != 10.0 {
		t.Fatal(summary)
	}
	spec := get("codegen/apis/" + id)
	if len(spec["endpoints"].([]any)) != 1 || len(spec["code_snippets"].([]any)) != 1 {
		t.Fatal(spec)
	}
	search := func(price *float64) []codeMatch {
		w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: "POST", Path: "/api/v1/codegen/search", Body: map[string]any{"capability": "findable", "max_price": price, "languages": []string{"go", "python"}}})
		var resp struct{ Results []codeMatch }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Results == nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return resp.Results
	}
	if rows := search(nil); len(rows) != 1 || !rows[0].Configured || rows[0].Metadata.Count != 1 || len(rows[0].Metadata.Languages) != 1 || rows[0].Metadata.Languages[0] != "go" {
		t.Fatal(rows)
	}
	if len(search(new(float64))) != 0 {
		t.Fatal("missing price was treated as zero")
	}
}
