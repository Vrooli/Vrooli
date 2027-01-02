package main

import (
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

func TestSuccessfulRecipesIsNotARecipeID(t *testing.T) {
	router := setupRouter()
	request := httptest.NewRequest("GET", "/api/v1/recipes/successful", nil)
	var match mux.RouteMatch
	if !router.Match(request, &match) || match.Vars["id"] != "" {
		t.Fatalf("successful recipes routed to item handler: %v", match.Vars)
	}
}
