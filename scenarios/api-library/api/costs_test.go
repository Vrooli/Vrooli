package main

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func TestMonthlyEstimate(t *testing.T) {
	env := setupTestEnvironment(t)
	id := setupTestAPI(t, db, "Target").API.ID
	alt := setupTestAPI(t, db, "Alternative").API.ID
	unknown := setupTestAPI(t, db, "Unknown").API.ID
	_, err := db.ExecContext(context.Background(), `INSERT INTO pricing_tiers (api_id,name,monthly_cost,price_per_request,price_per_mb,free_tier_requests,free_tier_mb,max_requests_per_month)
 VALUES ($1,'Mixed',2,0.5,1,2,4,NULL),($1,'Limited',0,NULL,NULL,NULL,NULL,9),($2,'Monthly',6,NULL,NULL,NULL,NULL,NULL),($3,'Ask',NULL,NULL,NULL,NULL,NULL,NULL)`, id, alt, unknown)
	if err != nil {
		t.Fatal(err)
	}
	w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: "POST", Path: "/api/v1/compare", Body: map[string]any{"api_ids": []string{id, alt}}})
	matrix := assertJSONResponse(t, w, 200, nil)["comparison_matrix"].(map[string]any)
	plans := matrix[alt].(map[string]any)["pricing"].([]any)
	if len(plans) != 1 || plans[0].(map[string]any)["price_per_request"] != nil || plans[0].(map[string]any)["monthly_cost"] != 6.0 {
		t.Fatal(matrix)
	}
	check := func(id string, count, want int) map[string]any {
		t.Helper()
		w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: "POST", Path: "/api/v1/calculate-cost", Body: map[string]any{"api_id": id, "requests_per_month": count, "data_per_request_mb": 1}})
		if w.Code != want {
			t.Fatalf("got %d want %d %s", w.Code, want, w.Body.String())
		}
		if want != 200 {
			return nil
		}
		return assertJSONResponse(t, w, 200, nil)
	}
	check(id, -1, 400)
	check(uuid.NewString(), 1, 404)
	check(unknown, 1, 422)
	result := check(id, 10, 200)
	alts := result["alternatives"].([]any)
	if result["recommended_tier"].(map[string]any)["estimated_cost"] != 12.0 || len(alts) != 1 || alts[0].(map[string]any)["estimated_savings"] != "50.00%" {
		t.Fatal(result)
	}
	result = check(id, 9, 200)
	if result["recommended_tier"].(map[string]any)["estimated_cost"] != 0.0 || len(result["alternatives"].([]any)) != 0 {
		t.Fatal(result)
	}
}
