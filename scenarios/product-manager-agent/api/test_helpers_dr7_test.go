package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

// Test-only helpers moved from production files by the private-function debt lens.
// setOllamaJSONGenerateFixture replaces the process boundary with a deterministic
// response for one test. It restores the production runner when the test ends.
func setOllamaJSONGenerateFixture(t *testing.T, response string, responseErr error) {
	t.Helper()
	original := ollamaJSONGenerateRunner
	ollamaJSONGenerateRunner = func(string) (map[string]interface{}, error) {
		if responseErr != nil {
			return nil, responseErr
		}
		return map[string]interface{}{"response": response}, nil
	}
	t.Cleanup(func() { ollamaJSONGenerateRunner = original })
}

// setupTestApp creates a test application with mock dependencies
func setupTestApp(t *testing.T) *TestApp {
	t.Helper()

	// Create mock database connection
	db := setupMockDB(t)

	// Create mock Redis client
	redisClient := setupMockRedis(t)

	app := &App{
		DB:          db,
		RedisClient: redisClient,
		QdrantURL:   "http://localhost:6333",
	}

	cleanup := func() {
		if db != nil {
			db.Close()
		}
		if redisClient != nil {
			redisClient.Close()
		}
	}

	return &TestApp{
		App:     app,
		Cleanup: cleanup,
	}
}

// assertJSONResponse validates a JSON response
func assertJSONResponse(t *testing.T, w *httptest.ResponseRecorder, expectedStatus int, target interface{}) {
	t.Helper()

	if w.Code != expectedStatus {
		t.Errorf("Expected status %d, got %d. Body: %s", expectedStatus, w.Code, w.Body.String())
		return
	}

	if target != nil {
		if err := json.NewDecoder(w.Body).Decode(target); err != nil {
			t.Errorf("Failed to decode JSON response: %v. Body: %s", err, w.Body.String())
		}
	}
}

// assertErrorResponse validates an error response
func assertErrorResponse(t *testing.T, w *httptest.ResponseRecorder, expectedStatus int) {
	t.Helper()

	if w.Code != expectedStatus {
		t.Errorf("Expected error status %d, got %d. Body: %s", expectedStatus, w.Code, w.Body.String())
	}

	// Ensure response has content
	if w.Body.Len() == 0 {
		t.Error("Expected error message in response body, got empty body")
	}
}

// createTestFeatures creates multiple test features
func createTestFeatures(count int) []Feature {
	features := make([]Feature, count)
	for i := 0; i < count; i++ {
		features[i] = createTestFeature(fmt.Sprintf("feature-%d", i+1))
		// Vary the values to make tests more realistic
		features[i].Reach = 1000 * (i + 1)
		features[i].Impact = (i % 5) + 1
		features[i].Effort = (i % 10) + 1
	}
	return features
}

// createTestDecision creates a test decision with options
func createTestDecision(title string) Decision {
	return Decision{
		ID:          fmt.Sprintf("decision-%d", time.Now().UnixNano()),
		Title:       title,
		Description: fmt.Sprintf("Test decision: %s", title),
		Options: []DecisionOption{
			{
				Name:        "Option A",
				Description: "First option",
			},
			{
				Name:        "Option B",
				Description: "Second option",
			},
		},
		Status:    "pending",
		CreatedAt: time.Now(),
	}
}

// createTestFeedback creates test feedback items
func createTestFeedback(count int) []FeedbackItem {
	items := make([]FeedbackItem, count)
	feedbackTypes := []string{"bug", "feature_request", "improvement", "praise"}

	for i := 0; i < count; i++ {
		items[i] = FeedbackItem{
			ID:         fmt.Sprintf("feedback-%d", i+1),
			UserID:     fmt.Sprintf("user-%d", i+1),
			Content:    fmt.Sprintf("Test feedback content %d", i+1),
			Type:       feedbackTypes[i%len(feedbackTypes)],
			Sentiment:  "neutral",
			Priority:   i % 5,
			ReceivedAt: time.Now(),
		}
	}
	return items
}
