package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func assertCatalogSearch(t *testing.T, env *TestEnvironment, query, id string, configured bool) {
	t.Helper()
	w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: "POST", Path: "/api/v1/search", Body: SearchRequest{Query: query}})
	var result struct {
		Method  string
		Results []SearchResult
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Method != "keyword" || len(result.Results) != 1 || result.Results[0].ID != id || result.Results[0].Configured != configured {
		t.Fatalf("unexpected search %d %s", w.Code, w.Body.String())
	}
}

func TestCatalogSearchRelevance(t *testing.T) {
	env := setupTestEnvironment(t)
	payment := setupTestAPI(t, db, "Payment Gateway API")
	setupTestAPI(t, db, "Weather Forecast API")
	assertCatalogSearch(t, env, "payment gateway", payment.API.ID, false)
}

func TestRateLimitingIntegration(t *testing.T) {
	env := setupTestEnvironment(t)
	for i := 0; i <= 30; i++ {
		w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: "POST", Path: "/api/v1/webhooks", Body: map[string]any{"url": "https://127.0.0.1/hook", "events": []string{"api.created"}}})
		want := 400
		if i == 30 {
			want = 429
		}
		if w.Code != want || w.Header().Get("X-RateLimit-Limit") != "30" {
			t.Fatalf("webhook %d: got %d, want %d", i, w.Code, want)
		}
	}
	for _, path := range []string{"/health", "/api/v1/search?q=test"} {
		if w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: "GET", Path: path}); w.Code != 200 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
}

func TestCacheIntegration(t *testing.T) {
	setupTestEnvironment(t)
	setupTestRedis(t)
	api := setupTestAPI(t, db, "SearchCacheFixture")
	search := func(want string) {
		t.Helper()
		w := callHandler(t, searchAPIsHandler, testutil.Request{Method: "POST", Path: "/api/v1/search", Body: SearchRequest{Query: api.API.Name}})
		if w.Code != 200 || w.Header().Get("X-Cache") != want {
			t.Fatalf("expected %s, got %d %s", want, w.Code, w.Header().Get("X-Cache"))
		}
	}
	search("MISS")
	search("HIT")
	w := callHandler(t, markConfiguredHandler, testutil.Request{Method: "POST", Path: "/configure", URLVars: map[string]string{"id": api.API.ID}, Body: map[string]string{"environment": "development"}})
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	search("MISS")
}

// TestDatabaseTransactions tests database transaction handling
func TestDatabaseTransactions(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	t.Run("Transaction_rollback_on_error", func(t *testing.T) {
		tx, err := env.DB.Begin()
		if err != nil {
			t.Fatalf("Failed to begin transaction: %v", err)
		}

		// Insert test data
		_, err = tx.Exec(`
			INSERT INTO apis (id, name, provider, description, base_url, documentation_url,
				category, status, auth_type, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			"be52af4a-2610-4ae6-b431-583125bc53c8", "TX Test API", "Provider", "Description", "https://api.test",
			"https://docs.test", "testing", "active", "api_key", time.Now(), time.Now())
		if err != nil {
			t.Fatalf("Failed to insert: %v", err)
		}

		// Rollback
		tx.Rollback()

		// Verify data was not committed
		var count int
		err = env.DB.QueryRow("SELECT COUNT(*) FROM apis WHERE id = $1", "be52af4a-2610-4ae6-b431-583125bc53c8").Scan(&count)
		if err != nil {
			t.Fatalf("Failed to query: %v", err)
		}

		if count > 0 {
			t.Error("Transaction was not rolled back properly")
		}
	})

	t.Run("Transaction_commit_on_success", func(t *testing.T) {
		tx, err := env.DB.Begin()
		if err != nil {
			t.Fatalf("Failed to begin transaction: %v", err)
		}

		testID := uuid.NewString()
		defer env.DB.Exec("DELETE FROM apis WHERE id = $1", testID)

		// Insert test data
		_, err = tx.Exec(`
			INSERT INTO apis (id, name, provider, description, base_url, documentation_url,
				category, status, auth_type, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			testID, "TX Test API", "Provider", "Description", "https://api.test",
			"https://docs.test", "testing", "active", "api_key", time.Now(), time.Now())
		if err != nil {
			tx.Rollback()
			t.Fatalf("Failed to insert: %v", err)
		}

		// Commit
		if err := tx.Commit(); err != nil {
			t.Fatalf("Failed to commit: %v", err)
		}

		// Verify data was committed
		var count int
		err = env.DB.QueryRow("SELECT COUNT(*) FROM apis WHERE id = $1", testID).Scan(&count)
		if err != nil {
			t.Fatalf("Failed to query: %v", err)
		}

		if count == 0 {
			t.Error("Transaction was not committed properly")
		}
	})
}

func TestEndToEndWorkflow(t *testing.T) {
	env := setupTestEnvironment(t)
	call := func(method, path string, body any, want int) string {
		t.Helper()
		w := callHandler(t, env.Router.ServeHTTP, testutil.Request{Method: method, Path: "/api/v1/apis" + path, Body: body})
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	var api API
	if json.Unmarshal([]byte(call("POST", "", TestData.CreateAPIRequest("E2E Test API"), 201)), &api) != nil || uuid.Validate(api.ID) != nil {
		t.Fatal("missing created id")
	}
	path := "/" + api.ID
	call("POST", path+"/notes", map[string]string{"content": "E2E test note", "type": "tip"}, 201)
	call("POST", path+"/configure", map[string]string{"environment": "development"}, 204)
	assertCatalogSearch(t, env, "E2E", api.ID, true)
	call("DELETE", path, nil, 204)
	call("GET", path, nil, 404)
}
