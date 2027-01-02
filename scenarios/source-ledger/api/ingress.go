package main

import (
	"net/http"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"

	"source-ledger/internal/access"
)

func ledgerIngress(api http.Handler, db *database.RoutedDB, files *filerouting.RoutedRoots, gate *access.Gate) http.Handler {
	mux := http.NewServeMux()
	routing := devrouting.NewService(db, files)
	registered := devrouting.RegisterWithFileRootsService(mux, db, files, routing)
	mux.Handle("/", api)
	handler := gate.Middleware(mux)
	if registered {
		return routing.PinnedTestModeMiddleware(handler)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(apihttp.TestModeHeader) == apihttp.TestModeValue {
			http.Error(w, "test routing is disabled", http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	})
}
