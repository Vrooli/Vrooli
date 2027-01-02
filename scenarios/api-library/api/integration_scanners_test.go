package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func TestRecipeHandlersScanPostgresArrays(t *testing.T) {
	env := setupTestEnvironment(t)
	api := setupTestAPI(t, env.DB, "Recipe scanner fixture")
	defer api.Cleanup()

	request := IntegrationRecipe{
		Name: "Array round trip", Description: "Verify recipe arrays", UseCase: "Integration testing",
		Steps: []map[string]interface{}{{"title": "Call API"}}, RelatedAPIIDs: []string{api.API.ID}, Tags: []string{"research", "mcp"},
	}
	created := callHandler(t, createRecipeHandler, testutil.Request{Method: http.MethodPost, Path: "/api/v1/apis/" + api.API.ID + "/recipes", URLVars: map[string]string{"id": api.API.ID}, Body: request})
	var result IntegrationRecipe
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &result) != nil {
		t.Fatalf("create recipe = %d %s", created.Code, created.Body.String())
	}
	if len(result.Tags) != 2 || result.Tags[0] != "research" || result.RelatedAPIIDs[0] != api.API.ID {
		t.Fatalf("created recipe arrays = tags=%v related=%v", result.Tags, result.RelatedAPIIDs)
	}

	listed := callHandler(t, getRecipesHandler, testutil.Request{Method: http.MethodGet, Path: "/api/v1/apis/" + api.API.ID + "/recipes", URLVars: map[string]string{"id": api.API.ID}})
	var collection struct {
		Recipes []IntegrationRecipe `json:"recipes"`
	}
	if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &collection) != nil || len(collection.Recipes) != 1 || len(collection.Recipes[0].Tags) != 2 || collection.Recipes[0].RelatedAPIIDs[0] != api.API.ID {
		t.Fatalf("list recipes = %d %s", listed.Code, listed.Body.String())
	}
}

func TestSnippetHandlerScansPostgresArrays(t *testing.T) {
	env := setupTestEnvironment(t)
	api := setupTestAPI(t, env.DB, "Snippet scanner fixture")
	defer api.Cleanup()

	request := CreateSnippetRequest{
		Title: "Array round trip", Description: "Verify snippet arrays", Language: "go", Code: "fmt.Println(1)",
		EnvironmentVariables: []string{"API_TOKEN", "API_URL"}, SnippetType: "basic_request", Tags: []string{"research", "mcp"},
	}
	created := callHandler(t, createSnippetHandler, testutil.Request{Method: http.MethodPost, Path: "/api/v1/apis/" + api.API.ID + "/snippets", URLVars: map[string]string{"id": api.API.ID}, Body: request})
	if created.Code != http.StatusCreated {
		t.Fatalf("create snippet = %d %s", created.Code, created.Body.String())
	}

	listed := callHandler(t, getSnippetsHandler, testutil.Request{Method: http.MethodGet, Path: "/api/v1/apis/" + api.API.ID + "/snippets", URLVars: map[string]string{"id": api.API.ID}})
	var collection struct {
		Snippets []IntegrationSnippet `json:"snippets"`
	}
	if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &collection) != nil || len(collection.Snippets) != 1 {
		t.Fatalf("list snippets = %d %s", listed.Code, listed.Body.String())
	}
	snippet := collection.Snippets[0]
	if len(snippet.Tags) != 2 || snippet.Tags[0] != "research" || len(snippet.EnvironmentVariables) != 2 || snippet.EnvironmentVariables[0] != "API_TOKEN" {
		t.Fatalf("snippet arrays = tags=%v environment=%v", snippet.Tags, snippet.EnvironmentVariables)
	}
}
