package server

import (
	"testing"

	"deployment-manager/bundles"
	"deployment-manager/health"
	"deployment-manager/internal/transport"
	"deployment-manager/profiles"
	"deployment-manager/secrets"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gorilla/mux"
)

// setupTestServer creates a minimal Server for testing
func setupTestServer(t *testing.T) (*Server, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("failed to create mock db: %v", err)
	}

	logFn := func(msg string, fields map[string]interface{}) {}
	profilesRepo := profiles.NewSQLRepository(db)

	srv := &Server{
		Config:         &RuntimeConfig{Port: "8080"},
		DB:             db,
		Router:         mux.NewRouter(),
		ProfilesRepo:   profilesRepo,
		HealthHandler:  health.NewHandler(db),
		BundlesHandler: bundles.NewHandler(secrets.NewClient(), profilesRepo, logFn),
	}
	srv.ConnectRoutes = transport.Routes(&transport.Handler{})
	srv.setupRoutes()

	return srv, mock
}
