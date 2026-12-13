package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/provenance"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
	_ "modernc.org/sqlite"
)

func main() {
	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	authConfig = authConfig.WithScenarioAuthenticator("integration-hub").WithManagedCloudflare("web-console")
	stateDir := os.Getenv("INTEGRATION_HUB_DATA_DIR")
	if stateDir == "" {
		stateDir = os.Getenv("SCENARIO_DATA_DIR")
	}
	if stateDir == "" {
		stateDir = filepath.Join("data")
	}
	store, err := NewStore(filepath.Join(stateDir, "connections.json"))
	if err != nil {
		log.Fatal(err)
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
		log.Printf("Google authorization unavailable: attempt storage initialization failed")
	} else {
		defer db.Close()
		google := &googleOAuth{db: db, store: store, credentials: credentials, authority: credentialauthority.Default, transport: http.DefaultTransport, now: time.Now, verifiers: &googleauth.GoogleVerifierFactory{Transport: http.DefaultTransport, Now: time.Now}}
		oauth = google
		readBroker = googleMailReadBroker{hub: hub, oauth: google}
		sendBroker = googleMailSendBroker{googleMailReadBroker{hub: hub, oauth: google}}
		modifyBroker = googleMailModifyBroker{googleMailReadBroker{hub: hub, oauth: google}}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthHandler())
	path, handler := commonv1connect.NewConnectionServiceHandler(hub)
	mux.Handle(path, authn.Middleware(authConfig)(handler))
	providers := providerVerifier{hub: hub, reader: credentials, transport: http.DefaultTransport}
	mux.Handle("/provider-checks", authn.Middleware(authConfig)(providers))
	mux.Handle("/mcp-checks", authn.Middleware(authConfig)(newMCPChecks(hub)))
	mux.Handle("/bound-search", authn.Middleware(authConfig)(http.HandlerFunc(providers.boundSearch)))
	mux.Handle("/google/client-profile", authn.Middleware(authConfig)(googleProfileHandler(googleProfiles{store: store, credentials: credentials})))
	mux.Handle("/google/oauth/start", authn.Middleware(authConfig)(googleStartHandler(oauth)))
	mux.Handle("/google/oauth/candidate", authn.Middleware(authConfig)(googleCandidateHandler(googleCandidateStager{store: store, credentials: credentials})))
	mux.Handle("/google/oauth/candidates", authn.Middleware(authConfig)(googleCandidateListHandler(googleCandidateStager{store: store, credentials: credentials})))
	mux.Handle("/google/oauth/callback", authn.Middleware(authConfig)(googleCallbackHandler(oauth)))
	mux.Handle("/internal/mail/read", authn.Middleware(authConfig)(gmailReadHandler(readBroker)))
	mux.Handle("/internal/mail/send", authn.Middleware(authConfig)(gmailSendHandler(sendBroker)))
	mux.Handle("/internal/mail/modify", authn.Middleware(authConfig)(gmailModifyHandler(modifyBroker)))
	mux.Handle("/internal/mail-binding/resolve", authn.Middleware(authConfig)(mailBindingResolutionHandler(hub)))
	mux.Handle("/internal/provider-account/resolve", authn.Middleware(authConfig)(providerAccountResolutionHandler(hub)))
	port := os.Getenv("API_PORT")
	if port == "" {
		port = "15000"
	}
	server := &http.Server{Addr: ":" + port, Handler: provenance.Middleware(provenance.CLIUtilVerifier{})(mux)}
	log.Printf("integration-hub listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// healthHandler serves /health through api-core/health so the response carries
// the lifecycle build and start identity the control plane verifies on start.
func healthHandler() http.HandlerFunc { return health.New("integration-hub").Handler() }
