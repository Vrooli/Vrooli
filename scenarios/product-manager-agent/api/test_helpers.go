package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/vrooli/api-core/health"
)

// TestLogger provides controlled logging during tests
type TestLogger struct {
	originalOutput io.Writer
}

// setupTestLogger initializes controlled logging for tests
func setupTestLogger() func() {
	// Redirect log output to discard to reduce test noise
	log.SetOutput(io.Discard)
	return func() {
		log.SetOutput(os.Stderr)
	}
}

// TestApp manages isolated test application instance
type TestApp struct {
	App     *App
	Cleanup func()
}

// setupMockDB creates a mock database for testing
func setupMockDB(t *testing.T) *sql.DB {
	t.Helper()

	// Return nil - handlers should handle nil gracefully
	// In a real production test, you'd connect to a test PostgreSQL instance
	return nil
}

// setupMockRedis creates a mock Redis client for testing
func setupMockRedis(t *testing.T) *redis.Client {
	t.Helper()

	// Create a Redis client that won't actually connect
	// Tests will handle connection errors gracefully
	client := redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
	})

	return client
}

// HTTPTestRequest represents a test HTTP request
type HTTPTestRequest struct {
	Method      string
	Path        string
	Body        interface{}
	Headers     map[string]string
	QueryParams map[string]string
}

// makeHTTPRequest creates and executes a test HTTP request
func makeHTTPRequest(t *testing.T, app *App, req HTTPTestRequest) *httptest.ResponseRecorder {
	t.Helper()

	var body io.Reader
	if req.Body != nil {
		switch v := req.Body.(type) {
		case string:
			body = bytes.NewBufferString(v)
		case []byte:
			body = bytes.NewBuffer(v)
		default:
			jsonData, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("Failed to marshal request body: %v", err)
			}
			body = bytes.NewBuffer(jsonData)
		}
	}

	httpReq := httptest.NewRequest(req.Method, req.Path, body)

	// Set default headers
	httpReq.Header.Set("Content-Type", "application/json")

	// Set custom headers
	for key, value := range req.Headers {
		httpReq.Header.Set(key, value)
	}

	// Add query parameters
	if len(req.QueryParams) > 0 {
		q := httpReq.URL.Query()
		for key, value := range req.QueryParams {
			q.Add(key, value)
		}
		httpReq.URL.RawQuery = q.Encode()
	}

	w := httptest.NewRecorder()

	// Route the request to the appropriate handler
	switch {
	case req.Path == "/health":
		health.New("product-manager-agent-api").Version("1.0.0").Check(health.DB(app.DB), health.Critical).Handler()(w, httpReq)
	case req.Path == "/api/features":
		app.featuresHandler(w, httpReq)
	case req.Path == "/api/features/prioritize":
		app.prioritizeHandler(w, httpReq)
	case req.Path == "/api/features/rice":
		app.riceScoreHandler(w, httpReq)
	case req.Path == "/api/roadmap":
		app.roadmapHandler(w, httpReq)
	case req.Path == "/api/roadmap/generate":
		app.generateRoadmapHandler(w, httpReq)
	case req.Path == "/api/sprint/plan":
		app.sprintPlanHandler(w, httpReq)
	case req.Path == "/api/sprint/current":
		app.currentSprintHandler(w, httpReq)
	case req.Path == "/api/market/analyze":
		app.marketAnalysisHandler(w, httpReq)
	case req.Path == "/api/competitor/analyze":
		app.competitorAnalysisHandler(w, httpReq)
	case req.Path == "/api/feedback/analyze":
		app.feedbackAnalysisHandler(w, httpReq)
	case req.Path == "/api/roi/calculate":
		app.roiCalculationHandler(w, httpReq)
	case req.Path == "/api/decision/analyze":
		app.decisionAnalysisHandler(w, httpReq)
	case req.Path == "/api/dashboard":
		app.dashboardHandler(w, httpReq)
	default:
		http.NotFound(w, httpReq)
	}

	return w
}

// createTestFeature creates a test feature with default values
func createTestFeature(name string) Feature {
	return Feature{
		ID:          fmt.Sprintf("test-%s-%d", name, time.Now().UnixNano()),
		Name:        name,
		Description: fmt.Sprintf("Test feature: %s", name),
		Reach:       1000,
		Impact:      4,
		Confidence:  0.8,
		Effort:      5,
		Priority:    "MEDIUM",
		Score:       0,
		Status:      "proposed",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
}
