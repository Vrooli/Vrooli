package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"secrets-manager-api/internal/envx"

	"github.com/gorilla/handlers"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	apilifecycle "github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/receiptsigning"
	apiserver "github.com/vrooli/api-core/server"

	// Register the driver selected by database.DriverPostgres. Without this
	// import the process builds successfully but exits before serving /health.

	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
)

// Package-level logger
var logger *Logger

// Database connection
var (
	db *database.RoutedDB
)

func initDB(desktopMode bool) *database.RoutedDB {
	config := database.Config{Driver: database.DriverPostgres, TestDriver: database.DriverSQLite}
	if desktopMode {
		var err error
		db, err = openDesktopDatabase(context.Background())
		if err != nil {
			log.Fatal("Desktop database initialization failed:", err)
		}
		db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
			return initializeDesktopSchema(ctx, pool)
		})
		return db
	}
	db, err := database.Open(context.Background(), config)
	if err != nil {
		log.Fatal("Database connection failed:", err)
	}
	if err := ensurePostgresSchema(context.Background(), db); err != nil {
		_ = db.Close()
		log.Fatal("Database schema initialization failed:", err)
	}
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		return initializeDesktopSchema(ctx, pool)
	})
	return db
}

// The installed service and its offline utilities must never execute a
// checkout rebuild under the private account. Their installer owns upgrades.
func privateInvocation() bool {
	_, service := os.LookupEnv(accountEnv)
	return service || (len(os.Args) > 1 && (os.Args[1] == "vault-init" || os.Args[1] == "vault-hash" || os.Args[1] == "vault-serve"))
}

func main() {
	if preflight.Run(preflight.Config{
		ScenarioName:          "secrets-manager",
		DisableStaleness:      privateInvocation(),
		DisableLifecycleGuard: privateInvocation(),
	}) {
		return
	}
	logger = NewLogger("secrets-manager")
	if privateInvocation() {
		if err := vaultService(os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	runScenarioAPI()
}

func runScenarioAPI() {
	startup, err := loadStartupEnvironment(envx.OS{})
	if err != nil {
		log.Fatal("invalid Secrets Manager environment:", err)
	}

	if startup.skipDB {
		logger.Info("⚠️ Skipping database initialization (SECRETS_MANAGER_SKIP_DB=true)")
	} else {
		db = initDB(startup.desktopMode)
		defer db.Close()
	}
	logger.Info("🚀 Starting Secrets Manager API (database optional)")

	apiServer := newAPIServer(db, logger)
	// Backup and restore execution remain owned by Data Backup Manager. The
	// password-manager recovery surface receives only its metadata-only evidence
	// projection, including explicit degraded/unavailable states.
	apiServer.handlers.passwordManager.backupEvidence = productionRecoveryEvidence
	r := apiServer.routes()
	rootMux := http.NewServeMux()
	rootMux.Handle("/", r)
	devrouting.Register(rootMux, db)

	// CORS headers
	corsHeaders := handlers.AllowedHeaders([]string{"X-Requested-With", "Content-Type", "Authorization", "X-Agent-Identity-Token", "X-Machine-Principal-Token", "X-Workspace-ID", "X-Actor-ID", "X-Assurance-Token", "X-Broker-Session", "X-Download-Token", "X-Secrets-Manager-Native-Host-Token", "Idempotency-Key", "If-Match"})
	corsMethods := handlers.AllowedMethods([]string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"})
	corsOrigins := handlers.AllowedOrigins(configuredCORSOrigins())
	corsCredentials := handlers.AllowCredentials()
	authenticatorVerifier := newAuthenticatorVerifierFromEnv()
	agentIdentityVerifier := newAgentIdentityVerifierFromEnv()

	// Get port from environment - REQUIRED, no defaults
	port := os.Getenv("API_PORT")
	if port == "" {
		log.Fatal("❌ API_PORT environment variable is required")
	}

	logger.Info("🔐 Secrets Manager API starting on port %s", port)
	logger.Info("   📊 Health check: http://localhost:%s/health", port)
	logger.Info("   ✅ Validate endpoint: http://localhost:%s/api/v1/credentials/secrets/validate", port)

	// Production receipt-key rotation requires the API process itself to verify
	// the operator client certificate. A TLS-terminating proxy cannot provide the
	// verified TLS state required by the rotation handler.
	tlsConfig, err := receiptSigningServerTLSConfig()
	if err != nil {
		log.Fatal("receipt-signing TLS configuration failed:", err)
	}

	securityHeaders := http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "0")
		handlers.CORS(corsHeaders, corsMethods, corsOrigins, corsCredentials)(apihttp.TestModeMiddleware(testModeBoundary(ownerAuthBoundary(rootMux, authenticatorVerifier, agentIdentityVerifier, apiServer.handlers.passwordManager.manager), db))).ServeHTTP(w, request)
	})
	lifecycleProvider, err := apilifecycle.NewProviderFromEnv(nil, apilifecycle.Hooks{})
	if err != nil {
		log.Fatal("lifecycle provider setup failed:", err)
	}
	httpServer := &http.Server{
		Addr:      ":" + port,
		Handler:   lifecycleProvider.Mount(securityHeaders),
		TLSConfig: tlsConfig,
	}
	if err := apiserver.Run(apiserver.Config{
		Port: port,
		StartServer: func(addr string) error {
			httpServer.Addr = addr
			if tlsConfig != nil {
				return httpServer.ListenAndServeTLS("", "")
			}
			return httpServer.ListenAndServe()
		},
		ShutdownServer: func(ctx context.Context) error {
			return httpServer.Shutdown(ctx)
		},
		Logger:                        logger.Info,
		LifecycleConfiguredExternally: true,
	}); err != nil {
		log.Fatal("Secrets Manager API server failed:", err)
	}
}

// ownerAuthBoundary protects the legacy operator endpoints that predate the
// password-manager handler. Health and preflight remain public; test-mode
// requests pass only when testModeBoundary pinned them to an isolated test
// database, so they exercise the handler surface without production data.
type machinePrincipalAuthenticator interface {
	AuthenticateMachinePrincipal(context.Context, string, string) (ownerAuthContext, error)
}

func ownerAuthBoundary(next http.Handler, verifier *authenticatorVerifier, agentVerifier *agentIdentityVerifier, machineAuthenticators ...machinePrincipalAuthenticator) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Re-read an out-of-band settings edit so the operator can change the
		// authorization mode without restarting the service.
		authorizationPolicy.Refresh()
		if authorizationPolicy.Current().Open() {
			// Open mode: the policy has decided every caller is the owner, so
			// no token, agent identity, or machine principal is verified. This
			// is the deliberate testing and pre-maturity mode.
			workspace, actor := requestIdentityFromHeaders(r)
			setOwnerAuthContext(r, authorizationPolicy.Current().OpenPrincipal(workspace, actor))
			next.ServeHTTP(w, r)
			return
		}
		// The dev-routing service in publicRoute is mounted only in development
		// mode and is the control-plane seam used by Test Genie to install an
		// isolated database/file lease. Test-mode requests skip owner auth only
		// after testModeBoundary pinned them to that isolated database.
		if publicRoute(r) || hasPinnedTestLease(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		// A supplied bearer token takes precedence. Never fall through to
		// another identity when validation of the selected token fails.
		provided := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "))
		var allowed bool
		if provided != "" {
			allowed = authenticateOwnerBearer(w, r, verifier, provided, machineAuthenticators...)
		} else {
			allowed = authenticateWorker(w, r, agentVerifier, machineAuthenticators)
		}
		if allowed {
			next.ServeHTTP(w, r)
		}
	})
}

func authenticateOwnerBearer(w http.ResponseWriter, r *http.Request, verifier *authenticatorVerifier, provided string, managers ...machinePrincipalAuthenticator) bool {
	expected, _ := configuredSecretsManagerOwnerToken()
	if expected != "" && subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1 {
		return true
	}
	workspace, _ := requestIdentityFromHeaders(r)
	if strings.HasPrefix(provided, "pv-") && len(provided) == 46 && workspace == "local" && len(managers) > 0 {
		p, ok := managers[0].(*PasswordManager)
		if !ok || !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			writeAuthBoundaryError(w, http.StatusForbidden, `{"error":"access_denied"}`)
			return false
		}
		session := p.personal.lookup(provided)
		if !time.Now().Before(session.expires) {
			writeAuthBoundaryError(w, http.StatusUnauthorized, `{"error":"expired_session"}`)
			return false
		}
		for _, prefix := range []string{"/api/v1/credentials", "/api/v1/resources", "/api/v1/scenarios", "/api/v1/native-host", "/api/v1/broker", "/api/v1/credential-use/"} {
			if strings.HasPrefix(r.URL.Path, prefix) && !time.Now().Before(session.verifiedUntil) {
				writeAuthBoundaryError(w, http.StatusForbidden, `{"error":"access_denied"}`)
				return false
			}
		}
		setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: workspace, PrincipalID: "local-owner", Role: "owner", browserSession: true, browserDigest: ownerTokenDigest(provided), passwordUntil: session.verifiedUntil})
		return true
	}
	// Enrollment issues opaque bearer tokens. Verify them before JWT dispatch,
	// and never promote a workspace member token to a legacy operator.
	if expected == "" && len(provided) == 43 && len(managers) > 0 && workspaceAllowed(workspace) {
		if manager, ok := managers[0].(*PasswordManager); ok && manager.db != nil {
			h := passwordManagerHandlers{manager: manager}
			if h.authorizeOwnerToken(r) == nil {
				auth, _ := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
				if auth.Role == "owner" {
					return true
				}
				writeAuthBoundaryError(w, http.StatusForbidden, `{"error":"access_denied"}`)
				return false
			}
		}
	}
	if verifier != nil {
		identity, err := verifier.Verify(r.Context(), provided)
		if err != nil {
			writeAuthBoundaryError(w, http.StatusUnauthorized, `{"error":"authenticator_token_invalid","message":"owner authentication was rejected"}`)
			return false
		}
		workspace, _ := requestIdentityFromHeaders(r)
		setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: workspace, PrincipalID: identity.Subject, AuthenticatedAt: identity.IssuedAt})
		return true
	}
	if expected == "" {
		writeAuthBoundaryError(w, http.StatusServiceUnavailable, `{"error":"owner_auth_unconfigured","message":"owner authentication is required"}`)
		return false
	}
	writeAuthBoundaryError(w, http.StatusUnauthorized, `{"error":"owner_token_invalid","message":"owner authentication was rejected"}`)
	return false
}

func authenticateWorker(w http.ResponseWriter, r *http.Request, verifier *agentIdentityVerifier, machines []machinePrincipalAuthenticator) bool {
	if token := strings.TrimSpace(r.Header.Get("X-Agent-Identity-Token")); token != "" {
		return authenticateAgentRun(w, r, verifier, token)
	}
	if token := strings.TrimSpace(r.Header.Get("X-Machine-Principal-Token")); token != "" {
		if !agentRouteAllowed(r) || len(machines) == 0 {
			http.Error(w, "machine principal is not authorized for this route", http.StatusForbidden)
			return false
		}
		workspace, _ := requestIdentityFromHeaders(r)
		auth, err := machines[0].AuthenticateMachinePrincipal(r.Context(), workspace, token)
		if err != nil {
			writeAuthBoundaryError(w, http.StatusUnauthorized, `{"error":"machine_principal_invalid","message":"machine principal verification was rejected"}`)
			return false
		}
		setOwnerAuthContext(r, auth)
		return true
	}
	// Do not disclose the available authenticators to anonymous callers.
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeAuthBoundaryError(w, http.StatusUnauthorized, `{"error":"authentication_required","message":"sign in to continue"}`)
	return false
}

func authenticateAgentRun(w http.ResponseWriter, r *http.Request, verifier *agentIdentityVerifier, token string) bool {
	if !agentRouteAllowed(r) || verifier == nil {
		http.Error(w, "agent identity is not authorized for this route", http.StatusForbidden)
		return false
	}
	workspace, _ := requestIdentityFromHeaders(r)
	identity, err := verifier.VerifyForWorkspace(r.Context(), token, workspace)
	if err != nil {
		writeAuthBoundaryError(w, http.StatusUnauthorized, `{"error":"agent_identity_invalid","message":"agent identity verification was rejected"}`)
		return false
	}
	// A verified run names its planet: the tool and the project its
	// signed token carries. The planet principal is a stable
	// function of those, so later runs of the same tool on the same
	// project meet the same planet and the grants it holds. A token
	// missing either fact keeps the run's own principal.
	principal, tool, project := identity.PrincipalID, identity.Tool, identity.Project
	if strings.TrimSpace(tool) != "" && strings.TrimSpace(project) != "" {
		principal = newPlanetPrincipal(workspace, tool, project)
	}
	setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: workspace, PrincipalID: principal, Role: "agent", RunID: identity.RunID, PlanetTool: tool, PlanetProject: project})
	return true
}

func writeAuthBoundaryError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func agentRouteAllowed(r *http.Request) bool {
	path := r.URL.Path
	if rest, ok := strings.CutPrefix(path, "/api/v1/access-requests/"); ok {
		return agentRequestRoute(r.Method, rest)
	}
	if r.Method == http.MethodPost && agentPostRoute(path) {
		return true
	}
	return path == "/api/v1/broker/sessions" ||
		strings.HasPrefix(path, "/api/v1/broker/sessions/") ||
		strings.HasPrefix(path, "/api/v1/credential-use/browser/") ||
		strings.HasPrefix(path, "/api/v1/credential-use/ssh/") ||
		strings.HasPrefix(path, "/vrooli.secrets_manager.v1.credentials.CredentialBrokerService/")
}

func agentPostRoute(path string) bool {
	switch path {
	case "/api/v1/credential-use/account-chore", "/api/v1/access-requests", "/api/v1/credential-use/mail/verification-code":
		return true
	}
	return strings.HasPrefix(path, "/api/v1/credential-use/runs/") && strings.HasSuffix(path, "/revoke")
}

func agentRequestRoute(method, rest string) bool {
	id, action, nested := strings.Cut(rest, "/")
	if id == "" || id == "." || id == ".." {
		return false
	}
	if !nested {
		return method == http.MethodGet
	}
	return method == http.MethodPost && (action == "wait" || action == "finish" || action == "consume")
}

// configuredCORSOrigins returns explicit browser origins only. A wildcard is
// unsafe for a credential authority because it permits arbitrary pages to
// issue credential-management requests. The lifecycle port is used for the
// bundled UI and operators may add a trusted reverse-proxy origin explicitly.
func configuredCORSOrigins() []string {
	origins := make([]string, 0, 8)
	uiPort := strings.TrimSpace(os.Getenv("UI_PORT"))
	if uiPort != "" {
		origins = append(origins, "http://localhost:"+uiPort, "http://127.0.0.1:"+uiPort)
	}
	for _, value := range strings.Split(os.Getenv("SECRETS_MANAGER_ALLOWED_ORIGINS"), ",") {
		value = strings.TrimRight(strings.TrimSpace(value), "/")
		if value != "" {
			origins = append(origins, value)
		}
	}
	if len(origins) == 0 {
		// A non-browser API remains usable in development without silently
		// widening the policy to every origin.
		return []string{"http://localhost", "http://127.0.0.1"}
	}
	seen := make(map[string]bool, len(origins))
	result := make([]string, 0, len(origins))
	for _, origin := range origins {
		if !seen[origin] {
			seen[origin] = true
			result = append(result, origin)
		}
	}
	return result
}

type operatorTLSDeclaration struct {
	Provider                string `json:"provider"`
	OperatorTLSCertFile     string `json:"operator_tls_cert_file"`
	OperatorTLSKeyFile      string `json:"operator_tls_key_file"`
	OperatorTLSClientCAFile string `json:"operator_tls_client_ca_file"`
}

// receiptSigningServerTLSConfig loads only lifecycle-declared file locations.
// It never reads a certificate or private key from an environment variable.
func receiptSigningServerTLSConfig() (*tls.Config, error) {
	type manifest struct {
		TrustSigning *operatorTLSDeclaration `json:"trust_signing"`
	}
	scenarioDir, err := optionalScenarioDirectory(envx.OS{})
	if err != nil {
		return nil, err
	}
	if scenarioDir == "" {
		return nil, nil // Development lifecycle has no rotation authority.
	}
	contents, err := os.ReadFile(filepath.Join(scenarioDir, ".vrooli", "service.json"))
	if err != nil {
		return nil, fmt.Errorf("read receipt-signing lifecycle declaration: %w", err)
	}
	var service manifest
	if err := json.Unmarshal(contents, &service); err != nil {
		return nil, fmt.Errorf("parse receipt-signing lifecycle declaration: %w", err)
	}
	return service.TrustSigning.serverTLSConfig()
}

func (config *operatorTLSDeclaration) serverTLSConfig() (*tls.Config, error) {
	if config == nil || config.Provider == "development" {
		return nil, nil
	}
	if config.Provider != receiptsigning.ModeCredentialAuthorityEd25519 || config.OperatorTLSCertFile == "" || config.OperatorTLSKeyFile == "" || config.OperatorTLSClientCAFile == "" {
		return nil, fmt.Errorf("credential authority operator rotation requires lifecycle-declared server certificate, server key, and client CA files")
	}
	return operatorMutualTLS(config.OperatorTLSCertFile, config.OperatorTLSKeyFile, config.OperatorTLSClientCAFile)
}

func operatorMutualTLS(certFile, keyFile, caFile string) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load receipt-signing server certificate: %w", err)
	}
	caBytes, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read receipt-signing client CA: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(caBytes) {
		return nil, fmt.Errorf("parse receipt-signing client CA")
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{certificate}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clientCAs}, nil
}
