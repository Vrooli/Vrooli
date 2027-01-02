package search

import (
	"log"

	"ui-health/internal/module"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search"
	searchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search/search_v1connect"
)

var ProtoFile = searchv1.File_ui_health_v1_search_search_proto

func Module(logger *log.Logger, searcher Searcher, repoRoots ...string) module.Module {
	connectPath, connectHandler := searchconnect.NewSearchServiceHandler(NewConnectHandler(Deps{
		Logger:   logger,
		Searcher: searcher,
	}))
	return module.Module{
		Name: "search",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
			substratePath, substrateHandler := searchconnect.NewUISubstrateServiceHandler(NewUISubstrateConnectHandler(firstRoot(repoRoots)))
			connectx.RegisterServices(r, connectx.ServiceMount{Path: substratePath, Handler: substrateHandler})
		},
		Endpoints: Endpoints,
	}
}

func firstRoot(roots []string) string {
	if len(roots) == 0 {
		return ""
	}
	return roots[0]
}

func Schema() string { return "" }

var Endpoints = []module.EndpointDescriptor{
	{
		ID: "search_ui_substrate", Path: searchconnect.UISubstrateServiceSearchUISubstrateProcedure, Method: "POST",
		Summary:     "Search bounded shared UI substrate anatomy",
		Description: "Returns bounded source-derived shared components, hooks, contexts/providers, API clients and composition roots for one scenario's ui/src. Evidence includes exported source and matched importer path/line/full-file SHA-256; capped scans are PARTIAL with degradation. Static imports do not prove runtime reachability or exhaustive dependency coverage.", Category: "search",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"query": "string (required)", "scenario": "string (required; one scenario slug)", "limit": "int32 (default 10; max 10)",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"results": "array<UISubstrateResult {path,category,attestation,evidence:[{path,line,sha256,role}]}>; invalid scenario slugs return no results and an explicit degradation", "degradations": "array<UISubstrateDegradation>", "scope": "scenario:<slug> ui/src; static source relationships only",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Query or scenario scope is missing"},
			{Status: 503, Code: "unavailable", Description: "Repository source root could not be resolved"},
		},
		Examples: []module.Example{
			{Name: "Search shared UI substrate", Curl: "curl http://localhost:${API_PORT}/vrooli.ui_health.v1.search.UISubstrateService/SearchUISubstrate -H 'Content-Type: application/json' -H 'Connect-Protocol-Version: 1' -d '{\"query\":\"escape key keyboard dismissal hook\",\"scenario\":\"ui-health\",\"limit\":5}'"},
		},
	},
	{
		ID:          "search_query",
		Path:        searchconnect.SearchServiceSearchProcedure,
		Method:      "POST",
		Summary:     "Search UI surface across scenarios",
		Description: "Semantic (AI) and text-fallback search across every scenario's UI surface (components, pages, features, hooks).",
		Category:    "search",
		Request: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"query": "string",
				"limit": "int32",
				"mode":  "Mode",
			},
		},
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"results":   "array<SearchResult>",
				"mode_used": "Mode",
			},
		},
		Examples: []module.Example{
			{Name: "Search", Curl: "curl http://localhost:${API_PORT}/vrooli.ui_health.v1.search.SearchService/Search -H 'Content-Type: application/json' -d '{\"query\":\"date picker\",\"limit\":10}'"},
		},
	},
	{
		ID:          "search_status",
		Path:        searchconnect.SearchServiceStatusProcedure,
		Method:      "POST",
		Summary:     "Report search backend availability",
		Description: "Reports whether ollama and qdrant are reachable, indexed doc count, and the most recent reconcile outcome.",
		Category:    "search",
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"available":              "boolean",
				"ollama":                 "boolean",
				"qdrant":                 "boolean",
				"indexed_count":          "int32",
				"last_reconcile_at":      "string",
				"last_reconcile_outcome": "string",
			},
		},
		Examples: []module.Example{
			{Name: "Status", Curl: "curl http://localhost:${API_PORT}/vrooli.ui_health.v1.search.SearchService/Status -H 'Content-Type: application/json' -d '{}'"},
		},
	},
}
