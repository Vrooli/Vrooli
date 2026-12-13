package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	schema "github.com/vrooli/scenarios/api-library/api/internal/api"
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
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if raw == "" {
		t.Skip("set TEST_DATABASE_URL to run isolated PostgreSQL tests")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	name := "api_library_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	q := u.Query()
	q.Set("search_path", name)
	u.RawQuery = q.Encode()
	pool, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal("open test database")
	}
	pool.SetMaxOpenConns(8)
	t.Cleanup(func() { pool.Close() })
	quoted := pq.QuoteIdentifier(name)
	if _, err = pool.Exec("CREATE SCHEMA " + quoted); err != nil {
		t.Fatalf("create isolated test schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec("DROP SCHEMA " + quoted + " CASCADE"); err != nil {
			t.Errorf("remove isolated test schema: %v", err)
		}
	})
	var current string
	if err := pool.QueryRow("SELECT current_schema()").Scan(&current); err != nil || current != name {
		t.Fatal("test schema isolation failed")
	}
	// PostgreSQL's built-in v4 UUID function avoids installing extensions.
	ddl := strings.ReplaceAll(schema.Schema(), `CREATE EXTENSION IF NOT EXISTS "uuid-ossp";`, "")
	ddl = strings.ReplaceAll(ddl, "uuid_generate_v4()", "gen_random_uuid()")
	if _, err = pool.Exec(ddl); err != nil {
		t.Fatalf("initialize isolated test schema: %v", err)
	}
	return pool
}

func setupTestEnvironment(t testing.TB) *TestEnvironment {
	t.Helper()
	pool := setupTestDB(t)
	prevDB, prevLimiter := db, rateLimiter
	prevRedis, prevCache := redisClient, cacheEnabled
	db, rateLimiter = pool, &RateLimiter{clients: make(map[string]*ClientRateInfo)}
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
func setupTestAPI(t testing.TB, db *sql.DB, name string) *TestAPI {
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
		_, err := db.Exec(`
			INSERT INTO apis (id, name, provider, description, base_url, documentation_url,
				category, status, auth_type, tags, capabilities, version, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			api.ID, api.Name, api.Provider, api.Description, api.BaseURL, api.DocumentationURL,
			api.Category, api.Status, api.AuthType, pq.Array(api.Tags), pq.Array(api.Capabilities),
			api.Version, api.CreatedAt, api.UpdatedAt)
		if err != nil {
			t.Fatalf("Failed to insert test API: %v", err)
		}
	}

	return &TestAPI{
		API: api,
		Cleanup: func() {
			if db != nil {
				db.Exec("DELETE FROM apis WHERE id = $1", api.ID)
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
