package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// Test-only helpers moved from production files by the private-function debt lens.
// setupTestServer creates a test server with mock configuration
func setupTestServer(t *testing.T) *TestEnvironment {
	config := &Config{
		Port:        "8080",
		DatabaseURL: "", // Use mock database or in-memory
		RedisURL:    "redis://localhost:6379",
	}

	server := NewServer(config)

	// Initialize without actual external dependencies for unit tests
	// Skip database/resource initialization for pure unit tests

	return &TestEnvironment{
		Server: server,
		Config: config,
		Cleanup: func() {
			// Cleanup resources if needed
		},
	}
}

// assertJSONResponse validates JSON response structure and content
func assertJSONResponse(t *testing.T, w *httptest.ResponseRecorder, expectedStatus int, expectedFields map[string]interface{}) map[string]interface{} {
	if w.Code != expectedStatus {
		t.Errorf("Expected status %d, got %d. Response: %s", expectedStatus, w.Code, w.Body.String())
		return nil
	}

	contentType := w.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Expected Content-Type application/json, got %s", contentType)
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
