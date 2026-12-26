package server

import (
	"encoding/json"
	"net/http"

	"deployment-manager/internal/authz"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

// Authenticate the whole workspace, including app discovery and capture
// references. Each mutation also enforces its own operation or human decision.
func streetRoutes(root *mux.Router) *mux.Router {
	street := root.NewRoute().Subrouter()
	street.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authz.RequireRead(r.Context()) == nil {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			if _, ok := identity.PrincipalFromContext(r.Context()); ok {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "Your account cannot read this deployment workspace."})
				return
			}
			status, _ := identity.StatusFromContext(r.Context())
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Sign in to see your street.", "recovery_url": status.RecoveryURL})
		})
	})
	return street
}
