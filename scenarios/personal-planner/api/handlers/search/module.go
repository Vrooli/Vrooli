package search

import (
	"encoding/json"
	"io"
	"log"
	"mime"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	"personal-planner/internal/search"
	"personal-planner/internal/workspaceaccess"
)

const Path = "/api/v1/search"

var Endpoints = []module.EndpointDescriptor{{
	ID: "search_workspace_titles", Method: http.MethodPost, Path: Path,
	Summary: "Search the current private workspace's visible titles", Category: "search",
	// The {q} body and Results response are native encoding/json shapes;
	// non-2xx responses use httpx.WriteError's proto ErrorEnvelope.
	RESTException: module.NewRESTException(
		module.RESTReasonBrowserSurface,
		"Same-origin, read-only Planner navigation. Search text stays in the request body, out of URLs.",
		module.ManualJSONPayload(),
		module.ManualJSONPayload(),
		module.ErrorEnvelopePayload(),
	),
}}

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	return module.Module{Name: "search", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		router.HandleFunc(Path, func(w http.ResponseWriter, request *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			ctx := request.Context()
			principal, _ := identity.PrincipalFromContext(ctx)
			owner := principal.OwnerSubject()
			if _, err := workspaceaccess.RequestKey(ctx, request.Header); err != nil || owner == "" {
				httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "open your private workspace to search")
				return
			}
			media, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
			if err != nil || media != "application/json" {
				httpx.WriteError(w, http.StatusUnsupportedMediaType, httpx.CodeInvalidRequest, "use application/json")
				return
			}
			var body struct {
				Query *string `json:"q"`
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, request.Body, 4096))
			decoder.DisallowUnknownFields()
			if request.URL.RawQuery != "" || decoder.Decode(&body) != nil || body.Query == nil || decoder.Decode(new(any)) != io.EOF {
				httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "send a title search in the request body")
				return
			}
			query := *body.Query
			if !search.ValidQuery(query) {
				httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "enter a shorter title search")
				return
			}
			results, err := search.Titles(ctx, db, owner, query, clock.Now())
			if err != nil {
				logger.Printf("planner title search: %v", err)
				httpx.WriteError(w, http.StatusInternalServerError, "internal", "workspace search is unavailable")
				return
			}
			apihttp.WriteJSONResponse(w, http.StatusOK, results)
		}).Methods(http.MethodPost)
	}}
}
