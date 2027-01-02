package main

import (
	"time"

	"github.com/gorilla/mux"
	integrations "github.com/vrooli/scenarios/api-library/api/internal/discovery"
)

func registerRoutes(router *mux.Router, now func() time.Time, getenv func(string) string) {
	v1 := router.PathPrefix("/api/v1").Subrouter()
	v1.Use(rateLimitMiddleware)

	registerCatalogRoutes(v1, now, getenv)
	registerAPIRoutes(v1)
	registerIntegrationRoutes(v1)
}

func registerCatalogRoutes(v1 *mux.Router, now func() time.Time, getenv func(string) string) {
	sourceSetting, ratesSetting := getenv("API_LIBRARY_SOURCE_CHECKS"), getenv("API_LIBRARY_MODEL_RATES")
	ratesOff := ratesSetting == "off"
	checks := directoryChecks(now, sourceChecksDisabled(sourceSetting, ratesSetting))
	rates := modelRates(now, ratesOff)
	v1.HandleFunc("/search", searchAPIsHandler).Methods("GET", "POST")
	v1.HandleFunc("/search-status", checks.SearchStatus).Methods("GET")
	v1.HandleFunc("/integrations", integrations.Handler).Methods("GET")
	v1.HandleFunc("/integrations/registry", integrations.RegistryHandler).Methods("GET")
	v1.HandleFunc("/integrations/repositories", integrations.RepositorySearchHandler).Methods("GET")
	v1.Handle("/integration-sources", checks).Methods("GET")
	v1.Handle("/model-rates", rates).Methods("GET")
}

func registerAPIRoutes(v1 *mux.Router) {
	v1.HandleFunc("/apis", listAPIsHandler).Methods("GET")
	v1.HandleFunc("/apis", createAPIHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}", getAPIHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}", updateAPIHandler).Methods("PUT")
	v1.HandleFunc("/apis/{id}", deleteAPIHandler).Methods("DELETE")
	v1.HandleFunc("/apis/{id}/notes", getNotesHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/notes", addNoteHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}/endpoints", getAPIEndpointsHandler).Methods("GET")
	v1.HandleFunc("/configured", getConfiguredAPIsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/configure", markConfiguredHandler).Methods("POST")
	v1.HandleFunc("/request-research", requestResearchHandler).Methods("POST")
	v1.HandleFunc("/calculate-cost", calculateCostHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}/versions", getAPIVersionsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/versions", updateAPIVersionHandler).Methods("POST")
	v1.HandleFunc("/export", exportAPIsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/status", updateAPIStatusHandler).Methods("PUT")
	v1.HandleFunc("/categories", getCategoriesHandler).Methods("GET")
	v1.HandleFunc("/tags", getTagsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/tags", updateAPITagsHandler).Methods("PUT")
}

func registerIntegrationRoutes(v1 *mux.Router) {
	v1.HandleFunc("/apis/{id}/snippets", getSnippetsHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/snippets", createSnippetHandler).Methods("POST")
	v1.HandleFunc("/snippets/popular", getPopularSnippetsHandler).Methods("GET")
	v1.HandleFunc("/snippets/{snippet_id}", getSnippetByIDHandler).Methods("GET")
	v1.HandleFunc("/snippets/{snippet_id}/vote", voteSnippetHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}/recipes", getRecipesHandler).Methods("GET")
	v1.HandleFunc("/apis/{id}/recipes", createRecipeHandler).Methods("POST")
	v1.HandleFunc("/recipes/successful", getSuccessfulRecipesHandler).Methods("GET")
	v1.HandleFunc("/recipes/{id}", getRecipeHandler).Methods("GET")
	v1.HandleFunc("/recipes/{id}", updateRecipeHandler).Methods("PUT")
	v1.HandleFunc("/recipes/{id}", deleteRecipeHandler).Methods("DELETE")
	v1.HandleFunc("/compare", compareAPIsHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}/usage", trackUsageHandler).Methods("POST")
	v1.HandleFunc("/apis/{id}/analytics", getAnalyticsHandler).Methods("GET")
	v1.HandleFunc("/recommendations", recommendationsHandler(time.Now)).Methods("GET")
	v1.HandleFunc("/webhooks", createWebhookHandler).Methods("POST")
	v1.HandleFunc("/webhooks", listWebhooksHandler).Methods("GET")
	v1.HandleFunc("/webhooks/{id}", deleteWebhookHandler).Methods("DELETE")
	v1.HandleFunc("/webhooks/{id}/test", testWebhookHandler).Methods("POST")
	v1.HandleFunc("/codegen/apis/{id}", getCodeGenSpecHandler).Methods("GET")
	v1.HandleFunc("/codegen/search", searchCodeGenAPIsHandler).Methods("POST")
	v1.HandleFunc("/codegen/templates/{language}", getCodeGenTemplatesHandler).Methods("GET")
}
