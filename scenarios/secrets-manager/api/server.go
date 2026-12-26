package main

import (
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials/credentials_v1connect"
)

// APIServer serves vault operations and host credential plumbing.
type APIServer struct {
	db       *database.RoutedDB
	handlers handlerSet
}

type handlerSet struct {
	health           *HealthHandlers
	credentials      *CredentialHandlers
	resources        *ResourceHandlers
	scenarios        *ScenarioHandlers
	receiptSigning   *ReceiptSigningHandlers
	passwordManager  *passwordManagerHandlers
	credentialBroker *credentialBrokerConnectHandler
	authProxy        *authProxyHandlers
}

func newAPIServer(db *database.RoutedDB, logger *Logger) *APIServer {
	var validator *SecretValidator
	if db != nil {
		validator = NewSecretValidator(db)
	}

	passwordManager := newPasswordManagerHandlers(db)

	return &APIServer{
		db: db,
		handlers: handlerSet{
			health:           NewHealthHandlers(db),
			credentials:      NewCredentialHandlers(db, logger, validator),
			resources:        NewResourceHandlers(db),
			scenarios:        NewScenarioHandlers(),
			receiptSigning:   NewReceiptSigningHandlers(),
			passwordManager:  passwordManager,
			credentialBroker: newCredentialBrokerConnectHandler(passwordManager),
			authProxy:        newAuthProxyHandlers(),
		},
	}
}

// routes wires HTTP endpoints by capability to make the surface area obvious.
func (s *APIServer) routes() *mux.Router {
	r := mux.NewRouter()

	// Health
	s.handlers.health.RegisterRoutes(r)

	api := r.PathPrefix("/api/v1").Subrouter()

	// Health (API-prefixed for UI/iframe clients)
	s.handlers.health.RegisterRoutes(api)

	// Credential coverage and provisioning. Receipt signing is an authority-backed
	// operational endpoint, separate from ordinary credential provisioning.
	credentials := api.PathPrefix("/credentials").Subrouter()
	s.handlers.credentials.RegisterRoutes(credentials)
	s.handlers.receiptSigning.RegisterRoutes(credentials)

	// Resource intelligence
	resources := api.PathPrefix("/resources").Subrouter()
	s.handlers.resources.RegisterRoutes(resources)

	// Scenario intelligence (fast list for UI selection)
	scenarios := api.PathPrefix("/scenarios").Subrouter()
	s.handlers.scenarios.RegisterRoutes(scenarios)

	// Password-manager operations are a separate product boundary. Ordinary
	// list/detail calls return metadata only; secret-bearing reveal is guarded
	// by the manager's action-bound assurance contract.
	s.handlers.passwordManager.RegisterRoutes(api)
	s.handlers.authProxy.RegisterRoutes(api)
	connectPath, connectHandler := credentialsconnect.NewCredentialBrokerServiceHandler(s.handlers.credentialBroker)
	r.PathPrefix(connectPath).Handler(connectHandler)

	return r
}
