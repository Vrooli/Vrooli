package studio

import (
	"github.com/vrooli/api-core/authn"
	"net/http"
	"os"
	"prose-studio/internal/access"
	"prose-studio/internal/models"
)

func init() {
	for _, r := range append(models.Routes, models.ServingRoutes...) {
		Endpoints = append(Endpoints, endpoint("training_"+r.ID, r.Method, "models/"+r.Path, r.Summary))
	}
}

func trainingOwner(next http.Handler) http.Handler {
	config, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err == nil {
		config = config.WithOwnerSignIn("prose-studio")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope := "prose-studio:read"
		if r.Method != "GET" {
			scope = "prose-studio:write"
		}
		if err != nil || !access.Permitted(config, r, scope) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"error":"Open Training on this computer or sign in as the installation owner."}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
