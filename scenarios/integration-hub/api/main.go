package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
	_ "modernc.org/sqlite"
)

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "integration-hub"}) {
		return
	}
	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		slog.Error("authentication configuration failed", "error", err)
		os.Exit(1)
	}
	authConfig = authConfig.WithScenarioAuthenticator("integration-hub").WithManagedCloudflare("web-console")
	store, fileRoots, err := initializeHubStore()
	if err != nil {
		slog.Error("connection store initialization failed", "error", err)
		os.Exit(1)
	}
	credentials := authorityCredentialStore{}
	hub := NewHub(store, credentials)
	var oauth googleOAuthOperations
	var readBroker gmailReadOperation
	var sendBroker gmailSendOperation
	var modifyBroker gmailModifyOperation
	dbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	db, dbErr := database.Open(dbCtx, database.Config{Driver: database.DriverSQLite, Scenario: "integration-hub", MaxOpenConns: 1, MaxIdleConns: 1})
	if dbErr == nil {
		dbErr = database.EnsureSchemas(dbCtx, db.Primary(), database.SchemaProviderFunc(googleauth.Schema))
	}
	cancel()
	if dbErr != nil {
		if db != nil {
			_ = db.Close()
		}
		slog.Warn("Google authorization unavailable: attempt storage initialization failed")
	} else {
		google := &googleOAuth{db: db, store: store, credentials: credentials, authority: credentialauthority.Default, transport: http.DefaultTransport, now: time.Now, verifiers: &googleauth.GoogleVerifierFactory{Transport: http.DefaultTransport, Now: time.Now}}
		oauth = google
		readBroker = googleMailReadBroker{hub: hub, oauth: google}
		sendBroker = googleMailSendBroker{googleMailReadBroker{hub: hub, oauth: google}}
		modifyBroker = googleMailModifyBroker{googleMailReadBroker{hub: hub, oauth: google}}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthHandler(dbErr == nil))
	connectPath, connectHandler := commonv1connect.NewConnectionServiceHandler(hub)
	mux.Handle(connectPath, connectHandler)
	providers := providerVerifier{hub: hub, reader: credentials, transport: http.DefaultTransport}
	mux.Handle("/api/v1/integrations/provider-checks", providers)
	mux.Handle("/api/v1/integrations/mcp-checks", newMCPChecks(hub))
	mux.Handle("/api/v1/integrations/bound-search", http.HandlerFunc(providers.boundSearch))
	mux.Handle("/api/v1/integrations/bound-scrape", http.HandlerFunc(providers.boundScrape))
	mux.Handle("/api/v1/integrations/google/client-profile", googleProfileHandler(googleProfiles{store: store, credentials: credentials}))
	mux.Handle("/api/v1/integrations/google/client-secret", googleClientSecretHandler(googleProfiles{store: store, credentials: credentials}))
	mux.Handle("/api/v1/integrations/google/oauth/start", googleStartHandler(oauth))
	mux.Handle("/api/v1/integrations/google/oauth/candidate", googleCandidateHandler(googleCandidateStager{store: store, credentials: credentials}))
	mux.Handle("/api/v1/integrations/google/oauth/candidates", googleCandidateListHandler(googleCandidateStager{store: store, credentials: credentials}))
	mux.Handle("/api/v1/integrations/google/oauth/callback", googleCallbackHandler(oauth))
	mux.Handle("/api/v1/internal/mail/read", gmailReadHandler(readBroker))
	mux.Handle("/api/v1/internal/mail/send", gmailSendHandler(sendBroker))
	mux.Handle("/api/v1/internal/mail/modify", gmailModifyHandler(modifyBroker))
	mux.Handle("/api/v1/internal/mail-binding/resolve", mailBindingResolutionHandler(hub))
	mux.HandleFunc("/api/v1/internal/device-control/browserbase", hub.resolveBrowserGrant)
	mux.Handle("/api/v1/internal/provider-account/resolve", providerAccountResolutionHandler(hub))
	rootMux := http.NewServeMux()
	routing := devrouting.NewService(db, fileRoots)
	devrouting.RegisterWithFileRootsService(rootMux, db, fileRoots, routing)
	rootMux.Handle("/", mux)
	var handler http.Handler = routing.PinnedTestModeMiddleware(rootMux)
	handler = authn.Middleware(authConfig)(handler)
	handler = apihttp.SecurityHeaders(handler)
	handler = provenance.Middleware(provenance.CLIUtilVerifier{})(handler)
	port := os.Getenv("API_PORT")
	if port == "" {
		port = "15000"
	}
	slog.Info("integration-hub listening", "port", port)
	if err := server.Run(server.Config{
		Port:             port,
		LocalOwnerSocket: localhttp.ScenarioNamespace("integration-hub"),
		Handler:          handler,
		ReadTimeout:      30 * time.Second,
		Cleanup: func(context.Context) error {
			if db != nil {
				return db.Close()
			}
			return nil
		},
	}); err != nil {
		slog.Error("Integration Hub server failed", "error", err)
		os.Exit(1)
	}
}

func initializeHubStore() (*Store, *filerouting.RoutedRoots, error) {
	storageResolver, err := storage.NewResolver(storage.ResolverConfig{})
	if err != nil {
		return nil, nil, err
	}
	storageOptions := storage.Options{ScenarioID: "integration-hub"}
	storagePaths, err := storageResolver.Resolve(storageOptions)
	if err != nil {
		return nil, nil, err
	}
	stateDir, err := storage.EnsureClassDir(storageResolver, storageOptions, storage.ClassData, 0)
	if err != nil {
		return nil, nil, err
	}
	storagePaths.DataDir = stateDir
	fileRoots := filerouting.New(storagePaths)
	store, err := NewStore(filepath.Join(stateDir, "connections.json"), fileRoots)
	if err != nil {
		return nil, nil, err
	}
	return store, fileRoots, nil
}

// healthHandler serves /health through api-core/health so the response carries
// the lifecycle build and start identity the control plane verifies on start.
func healthHandler(oauthStorageReady bool) http.HandlerFunc {
	return health.New("integration-hub").Functional(func(context.Context) health.FunctionalStatus {
		if !oauthStorageReady {
			return health.FunctionalStatus{Healthy: false, Reason: "Google OAuth attempt storage is unavailable"}
		}
		return health.FunctionalStatus{Healthy: true}
	}).Handler()
}
