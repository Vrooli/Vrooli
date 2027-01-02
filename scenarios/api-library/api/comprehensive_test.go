package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func callHandler(t *testing.T, handler http.HandlerFunc, request testutil.Request) *httptest.ResponseRecorder {
	t.Helper()
	w, req, err := testutil.NewRequest(request)
	if err != nil {
		t.Fatalf("Failed to create request: %v", err)
	}
	handler(w, req)
	return w
}

// TestHealthHandler tests the health endpoint
func TestHealthHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	t.Run("Success", func(t *testing.T) {
		w := callHandler(t, healthHandler, testutil.Request{
			Method: "GET",
			Path:   "/health",
		})

		response := assertJSONResponse(t, w, http.StatusOK, map[string]interface{}{
			"status":  "healthy",
			"service": "api-library",
		})

		if response != nil {
			if _, ok := response["timestamp"]; !ok {
				t.Error("Expected timestamp in health response")
			}
		}
	})
}

// TestSearchAPIsHandlerComprehensive tests the search endpoint
func TestSearchAPIsHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	// Create test APIs
	testAPI1 := setupTestAPI(t, env.DB, "Payment Gateway")
	defer testAPI1.Cleanup()

	testAPI2 := setupTestAPI(t, env.DB, "Weather Service")
	defer testAPI2.Cleanup()

	t.Run("Success_POST_with_query", func(t *testing.T) {
		searchReq := SearchRequest{
			Query: "payment",
			Limit: 10,
		}

		w := callHandler(t, searchAPIsHandler, testutil.Request{
			Method: "POST",
			Path:   "/api/v1/search",
			Body:   searchReq,
		})

		response := assertJSONResponse(t, w, http.StatusOK, nil)
		if response != nil {
			if _, ok := response["results"]; !ok {
				t.Error("Expected results field in search response")
			}
		}
	})

	t.Run("Error_missing_query", func(t *testing.T) {
		searchReq := SearchRequest{
			Limit: 10,
		}

		w := callHandler(t, searchAPIsHandler, testutil.Request{
			Method: "POST",
			Path:   "/api/v1/search",
			Body:   searchReq,
		})

		assertErrorResponse(t, w, http.StatusBadRequest, "query")
	})

	t.Run("Error_invalid_JSON", func(t *testing.T) {
		w := callHandler(t, searchAPIsHandler, testutil.Request{
			Method: "POST",
			Path:   "/api/v1/search",
			Body:   `{"invalid": json}`,
		})

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected error status for invalid JSON, got %d", w.Code)
		}
	})

	t.Run("Edge_negative_limit", func(t *testing.T) {
		searchReq := SearchRequest{
			Query: "test",
			Limit: -1,
		}

		w := callHandler(t, searchAPIsHandler, testutil.Request{
			Method: "POST",
			Path:   "/api/v1/search",
			Body:   searchReq,
		})

		// Should either reject or normalize to valid limit
		if w.Code != http.StatusOK && w.Code != http.StatusBadRequest {
			t.Errorf("Expected OK or BadRequest for negative limit, got %d", w.Code)
		}
	})
}

// TestListAPIsHandler tests the list endpoint
func TestListAPIsHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	// Create test APIs
	testAPI := setupTestAPI(t, env.DB, "Test API")
	defer testAPI.Cleanup()

	t.Run("Success_list_all", func(t *testing.T) {
		w := callHandler(t, listAPIsHandler, testutil.Request{
			Method: "GET",
			Path:   "/api/v1/apis",
		})

		var list []API
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 1 || list[0].ID != testAPI.API.ID {
			t.Fatal("missing API in list", w.Code)
		}
	})

	t.Run("Success_with_category_filter", func(t *testing.T) {
		w := callHandler(t, listAPIsHandler, testutil.Request{
			Method:      "GET",
			Path:        "/api/v1/apis",
			QueryParams: map[string]string{"category": "testing"},
		})

		var list []API
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 1 || list[0].ID != testAPI.API.ID {
			t.Fatal("missing API in list", w.Code)
		}
	})
}

// TestCreateAPIHandler tests API creation
func TestCreateAPIHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	setupTestEnvironment(t)

	t.Run("Success_create_API", func(t *testing.T) {
		apiData := TestData.CreateAPIRequest("New Test API")

		w := callHandler(t, createAPIHandler, testutil.Request{
			Method: "POST",
			Path:   "/api/v1/apis",
			Body:   apiData,
		})

		response := assertJSONResponse(t, w, 201, nil)
		id, _ := response["id"].(string)
		if uuid.Validate(id) != nil {
			t.Fatal("invalid created id")
		}
	})

	t.Run("Error_missing_required_fields", func(t *testing.T) {
		apiData := map[string]interface{}{
			"name": "Incomplete API",
			// Missing required fields like provider, base_url, etc.
		}

		w := callHandler(t, createAPIHandler, testutil.Request{
			Method: "POST",
			Path:   "/api/v1/apis",
			Body:   apiData,
		})

		assertErrorResponse(t, w, 400, "required")
	})

	t.Run("Error_invalid_JSON", func(t *testing.T) {
		w := callHandler(t, createAPIHandler, testutil.Request{
			Method: "POST",
			Path:   "/api/v1/apis",
			Body:   `{"invalid": json}`,
		})

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected error status for invalid JSON, got %d", w.Code)
		}
	})
}

// TestGetAPIHandler tests single API retrieval
func TestGetAPIHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	testAPI := setupTestAPI(t, env.DB, "Get Test API")
	defer testAPI.Cleanup()

	t.Run("Success_get_existing_API", func(t *testing.T) {
		w := callHandler(t, getAPIHandler, testutil.Request{
			Method:  "GET",
			Path:    "/api/v1/apis/" + testAPI.API.ID,
			URLVars: map[string]string{"id": testAPI.API.ID},
		})

		var result struct{ API API }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.API.ID != testAPI.API.ID || result.API.Provider != testAPI.API.Provider || result.API.Name != testAPI.API.Name {
			t.Fatal("incorrect API detail", w.Code)
		}
	})

	// Test error patterns using builder
	suite := &HandlerTestSuite{
		HandlerName: "getAPIHandler",
		Handler:     getAPIHandler,
		BaseURL:     "/api/v1/apis/{id}",
	}

	patterns := NewTestScenarioBuilder().
		AddInvalidUUID("GET", "/api/v1/apis/invalid-uuid").
		AddNonExistentAPI("GET", "/api/v1/apis/{id}").
		Build()

	suite.RunErrorTests(t, patterns)
}

// TestUpdateAPIHandler tests API updates
func TestUpdateAPIHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	testAPI := setupTestAPI(t, env.DB, "Update Test API")
	defer testAPI.Cleanup()

	t.Run("Success_update_API", func(t *testing.T) {
		updateData := map[string]interface{}{
			"name":        "Updated API Name",
			"description": "Updated description",
		}

		w := callHandler(t, updateAPIHandler, testutil.Request{
			Method:  "PUT",
			Path:    "/api/v1/apis/" + testAPI.API.ID,
			URLVars: map[string]string{"id": testAPI.API.ID},
			Body:    updateData,
		})

		if w.Code != 204 {
			t.Fatalf("update returned %d: %s", w.Code, w.Body.String())
		}
		var name, provider string
		if err := env.DB.QueryRow("SELECT name,provider FROM apis WHERE id=$1", testAPI.API.ID).Scan(&name, &provider); err != nil || name != "Updated API Name" || provider != testAPI.API.Provider {
			t.Fatal("partial update lost data", err, name, provider)
		}
	})

	// Test error patterns
	suite := &HandlerTestSuite{
		HandlerName: "updateAPIHandler",
		Handler:     updateAPIHandler,
		BaseURL:     "/api/v1/apis/{id}",
	}

	patterns := NewTestScenarioBuilder().
		AddInvalidUUID("PUT", "/api/v1/apis/invalid-uuid").
		AddNonExistentAPI("PUT", "/api/v1/apis/{id}").
		AddInvalidJSON("PUT", "/api/v1/apis/"+testAPI.API.ID).
		Build()

	suite.RunErrorTests(t, patterns)
}

// TestDeleteAPIHandler tests API deletion
func TestDeleteAPIHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	t.Run("Success_delete_API", func(t *testing.T) {
		// Create API specifically for deletion
		testAPI := setupTestAPI(t, env.DB, "Delete Test API")

		w := callHandler(t, deleteAPIHandler, testutil.Request{
			Method:  "DELETE",
			Path:    "/api/v1/apis/" + testAPI.API.ID,
			URLVars: map[string]string{"id": testAPI.API.ID},
		})

		if w.Code != http.StatusOK && w.Code != http.StatusNoContent {
			t.Errorf("Expected 200 or 204 for successful deletion, got %d", w.Code)
		}

		// Verify deletion
		var count int
		if err := env.DB.QueryRow("SELECT COUNT(*) FROM apis WHERE id = $1", testAPI.API.ID).Scan(&count); err == nil && count > 0 {
			t.Error("API was not deleted from database")
		}
	})

	// Test error patterns
	suite := &HandlerTestSuite{
		HandlerName: "deleteAPIHandler",
		Handler:     deleteAPIHandler,
		BaseURL:     "/api/v1/apis/{id}",
	}

	patterns := NewTestScenarioBuilder().
		AddInvalidUUID("DELETE", "/api/v1/apis/invalid-uuid").
		AddNonExistentAPI("DELETE", "/api/v1/apis/{id}").
		Build()

	suite.RunErrorTests(t, patterns)
}

// TestNotesHandlers tests note-related endpoints
func TestNotesHandlersComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	testAPI := setupTestAPI(t, env.DB, "Notes Test API")
	defer testAPI.Cleanup()

	t.Run("Success_add_note", func(t *testing.T) {
		noteData := map[string]interface{}{
			"content":    "This is a test note",
			"type":       "tip",
			"created_by": "test_user",
		}

		w := callHandler(t, addNoteHandler, testutil.Request{
			Method:  "POST",
			Path:    "/api/v1/apis/" + testAPI.API.ID + "/notes",
			URLVars: map[string]string{"id": testAPI.API.ID},
			Body:    noteData,
		})

		response := assertJSONResponse(t, w, 201, nil)
		id, _ := response["id"].(string)
		if uuid.Validate(id) != nil {
			t.Fatal("invalid created id")
		}
	})

	t.Run("Success_get_notes", func(t *testing.T) {
		w := callHandler(t, getNotesHandler, testutil.Request{
			Method:  "GET",
			Path:    "/api/v1/apis/" + testAPI.API.ID + "/notes",
			URLVars: map[string]string{"id": testAPI.API.ID},
		})

		var notes []Note
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &notes) != nil || len(notes) != 1 || notes[0].Content != "This is a test note" {
			t.Fatalf("notes: %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("Error_invalid_note_type", func(t *testing.T) {
		noteData := map[string]interface{}{
			"content":    "Test note",
			"type":       "invalid_type",
			"created_by": "test_user",
		}

		w := callHandler(t, addNoteHandler, testutil.Request{
			Method:  "POST",
			Path:    "/api/v1/apis/" + testAPI.API.ID + "/notes",
			URLVars: map[string]string{"id": testAPI.API.ID},
			Body:    noteData,
		})

		assertErrorResponse(t, w, 400, "")
	})
}

// TestMarkConfiguredHandler tests configuration marking
func TestMarkConfiguredHandlerComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	testAPI := setupTestAPI(t, env.DB, "Configure Test API")
	defer testAPI.Cleanup()

	t.Run("Success_mark_configured", func(t *testing.T) {
		configData := map[string]interface{}{
			"configured": true,
		}

		w := callHandler(t, markConfiguredHandler, testutil.Request{
			Method:  "POST",
			Path:    "/api/v1/apis/" + testAPI.API.ID + "/configure",
			URLVars: map[string]string{"id": testAPI.API.ID},
			Body:    configData,
		})

		if w.Code != 204 {
			t.Fatalf("configuration returned %d", w.Code)
		}
		w = callHandler(t, getConfiguredAPIsHandler, testutil.Request{Method: "GET", Path: "/api/v1/configured"})
		var configured []API
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &configured) != nil || len(configured) != 1 || configured[0].ID != testAPI.API.ID {
			t.Fatalf("configured: %d %s", w.Code, w.Body.String())
		}
	})
}

// TestCategoriesAndTagsHandlers tests category and tag endpoints
func TestCategoriesAndTagsHandlersComprehensive(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)
	testAPI := setupTestAPI(t, env.DB, "Categories and tags fixture")
	defer testAPI.Cleanup()

	t.Run("Success_get_categories", func(t *testing.T) {
		w := callHandler(t, getCategoriesHandler, testutil.Request{
			Method: "GET",
			Path:   "/api/v1/categories",
		})

		var categories []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &categories) != nil || len(categories) != 1 || categories[0].Name != "testing" || categories[0].Count != 1 {
			t.Fatalf("categories response = %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("Success_get_tags", func(t *testing.T) {
		w := callHandler(t, getTagsHandler, testutil.Request{
			Method: "GET",
			Path:   "/api/v1/tags",
		})

		var tags []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &tags) != nil {
			t.Fatalf("tags response = %d %s", w.Code, w.Body.String())
		}
		seen := map[string]int{}
		for _, tag := range tags {
			seen[tag.Name] = tag.Count
		}
		if seen["test"] != 1 || seen["example"] != 1 {
			t.Fatalf("tag counts = %#v", seen)
		}
	})
}
