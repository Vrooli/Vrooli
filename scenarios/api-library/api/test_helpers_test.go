package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/redis/go-redis/v9"
	"github.com/vrooli/api-core/database"
	schema "github.com/vrooli/scenarios/api-library/api/internal/api"
	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
	dbtestutil "github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

// setupTestLogger initializes the global logger for testing
func setupTestLogger() func() {
	prefix := log.Prefix()
	log.SetPrefix("[test] ")
	return func() {
		log.SetPrefix(prefix)
	}
}

// TestEnvironment manages isolated test environment
type TestEnvironment struct {
	DB     *sql.DB
	Router *mux.Router
}

// Each test pool uses a new schema on every connection. Do not inherit
// the scenario's live POSTGRES_* settings or include public on search_path.
func setupTestDB(t testing.TB) *sql.DB {
	return dbtestutil.OpenPostgresTestDB(t, schema.Schema())
}

func setupTestEnvironment(t testing.TB) *TestEnvironment {
	t.Helper()
	pool := setupTestDB(t)
	prevDB, prevLimiter := db, rateLimiter
	prevRedis, prevCache := redisClient, cacheEnabled
	db, rateLimiter = database.NewFromPrimary(pool), &RateLimiter{clients: make(map[string]*ClientRateInfo)}
	redisClient, cacheEnabled = nil, false
	t.Cleanup(func() {
		db, rateLimiter = prevDB, prevLimiter
		if redisClient != nil {
			redisClient.Close()
		}
		redisClient, cacheEnabled = prevRedis, prevCache
	})
	return &TestEnvironment{DB: pool, Router: setupRouter()}
}

// TestAPI provides a pre-configured API for testing
type TestAPI struct {
	API     *API
	Cleanup func()
}

// setupTestAPI creates a test API with sample data
func setupTestAPI(t testing.TB, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, name string,
) *TestAPI {
	api := &API{
		ID:               uuid.New().String(),
		Name:             name,
		Provider:         "Test Provider",
		Description:      fmt.Sprintf("Test API: %s", name),
		BaseURL:          fmt.Sprintf("https://api.%s.test", strings.ToLower(name)),
		DocumentationURL: fmt.Sprintf("https://docs.%s.test", strings.ToLower(name)),
		Category:         "testing",
		Status:           "active",
		AuthType:         "api_key",
		Tags:             []string{"test", "example"},
		Capabilities:     []string{"testing", "mocking"},
		Version:          "1.0.0",
		CreatedAt:        time.Now(),
		UpdatedAt:        time.Now(),
	}

	// Insert into database if provided
	if db != nil {
		_, err := db.ExecContext(context.Background(), `
			INSERT INTO apis (id, name, provider, description, base_url, documentation_url,
				category, status, auth_type, tags, capabilities, version, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			api.ID, api.Name, api.Provider, api.Description, api.BaseURL, api.DocumentationURL,
			api.Category, api.Status, api.AuthType, postgres.Array(api.Tags), postgres.Array(api.Capabilities),
			api.Version, api.CreatedAt, api.UpdatedAt)
		if err != nil {
			t.Fatalf("Failed to insert test API: %v", err)
		}
	}

	return &TestAPI{
		API: api,
		Cleanup: func() {
			if db != nil {
				_, _ = db.ExecContext(context.Background(), "DELETE FROM apis WHERE id = $1", api.ID)
			}
		},
	}
}

// assertJSONResponse validates JSON response structure and content
func assertJSONResponse(t *testing.T, w *httptest.ResponseRecorder, expectedStatus int, expectedFields map[string]interface{}) map[string]interface{} {
	if w.Code != expectedStatus {
		t.Errorf("Expected status %d, got %d. Response: %s", expectedStatus, w.Code, w.Body.String())
		return nil
	}

	var response map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("Failed to parse JSON response: %v. Response: %s", err, w.Body.String())
		return nil
	}

	// Validate expected fields
	for key, expectedValue := range expectedFields {
		actualValue, exists := response[key]
		if !exists {
			t.Errorf("Expected field '%s' not found in response", key)
			continue
		}

		if expectedValue != nil && actualValue != expectedValue {
			t.Errorf("Expected field '%s' to be %v, got %v", key, expectedValue, actualValue)
		}
	}

	return response
}

// assertErrorResponse validates error responses
func assertErrorResponse(t *testing.T, w *httptest.ResponseRecorder, expectedStatus int, expectedErrorMessage string) {
	if w.Code != expectedStatus {
		t.Errorf("Expected status %d, got %d. Response: %s", expectedStatus, w.Code, w.Body.String())
		return
	}

	var response map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("Failed to parse JSON error response: %v. Response: %s", err, w.Body.String())
		return
	}

	errorMsg, exists := response["error"]
	if !exists {
		t.Error("Expected error field in response")
		return
	}

	if expectedErrorMessage != "" && !strings.Contains(fmt.Sprintf("%v", errorMsg), expectedErrorMessage) {
		t.Errorf("Expected error message to contain '%s', got '%v'", expectedErrorMessage, errorMsg)
	}
}

// TestDataGenerator provides utilities for generating test data
type TestDataGenerator struct{}

// SearchRequest creates a test search request
func (g *TestDataGenerator) SearchRequest(query string, limit int) SearchRequest {
	return SearchRequest{
		Query: query,
		Limit: limit,
	}
}

// CreateAPIRequest creates a test API creation request
func (g *TestDataGenerator) CreateAPIRequest(name string) API {
	return API{
		Name:             name,
		Provider:         "Test Provider",
		Description:      fmt.Sprintf("Test API: %s", name),
		BaseURL:          fmt.Sprintf("https://api.%s.test", strings.ToLower(name)),
		DocumentationURL: fmt.Sprintf("https://docs.%s.test", strings.ToLower(name)),
		Category:         "testing",
		Status:           "active",
		AuthType:         "api_key",
		Tags:             []string{"test"},
		Capabilities:     []string{"testing"},
	}
}

// Global test data generator instance
var TestData = &TestDataGenerator{}

func setupTestRedis(t testing.TB) {
	t.Helper()
	raw := os.Getenv("TEST_REDIS_URL")
	if raw == "" {
		t.Skip("set TEST_REDIS_URL for isolated cache tests")
	}
	opts, err := redis.ParseURL(raw)
	if err != nil {
		t.Fatal("invalid TEST_REDIS_URL")
	}
	redisClient = redis.NewClient(opts)
	if err := redisClient.Ping(t.Context()).Err(); err != nil {
		t.Fatal("test cache unavailable")
	}
	cacheEnabled = true
	invalidateSearchCache()
}
