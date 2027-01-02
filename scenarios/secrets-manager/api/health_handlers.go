package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/health"
)

// HealthHandlers serves /health through api-core/health so the response carries
// the lifecycle start identity the control plane verifies on every start.
type HealthHandlers struct {
	handler http.HandlerFunc
}

func NewHealthHandlers(db *database.RoutedDB) *HealthHandlers {
	return &HealthHandlers{handler: health.New("secrets-manager-api").Version("1.0.0").
		Check(health.Func("database", func(context.Context) error {
			if db == nil {
				return errors.New("database connection not initialized")
			}
			return db.Ping()
		}), health.Optional).Handler()}
}

// RegisterRoutes mounts the health endpoint.
func (h *HealthHandlers) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/health", h.Health).Methods("GET")
}

func (h *HealthHandlers) Health(w http.ResponseWriter, r *http.Request) { h.handler(w, r) }
