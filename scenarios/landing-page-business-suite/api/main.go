// DOC: docs/concepts/ARCHITECTURE.md - System design and component overview
// DOC: docs/QUICKSTART.md - Getting started guide
// DOC: PRD.md - Product requirements and operational targets
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/servicetoken"
	corestorage "github.com/vrooli/api-core/storage"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	maildns "github.com/vrooli/vrooli/packages/maildns-go"
	"github.com/vrooli/vrooli/packages/monetization-go"
	aihandler "landing-page-business-suite-api/handlers/intelligence"
	accountsecurity "landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/bridgeadmin"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/content"
	"landing-page-business-suite-api/internal/delivery"
	desktoplink "landing-page-business-suite-api/internal/desktoplink"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/envx"
	"landing-page-business-suite-api/internal/experimentation"
	"landing-page-business-suite-api/internal/intelligence"
	"landing-page-business-suite-api/internal/landing"
	"landing-page-business-suite-api/internal/logx"
	domainmetrics "landing-page-business-suite-api/internal/metrics"
	"landing-page-business-suite-api/internal/modules"
	nativegrants "landing-page-business-suite-api/internal/nativegrants"
	"landing-page-business-suite-api/internal/passkeys"
	"landing-page-business-suite-api/internal/presentationmedia"
	"landing-page-business-suite-api/internal/presentationseed"
	"landing-page-business-suite-api/internal/securevalue"
)

// RuntimeConfig holds minimal runtime configuration.
type RuntimeConfig struct {
	Port        string
	DatabaseURL string
}

// Server wires the HTTP router and database connection
type Server struct {
	config                   *RuntimeConfig
	db                       StartupStore
	routedDB                 *database.RoutedDB
	fileRoots                *filerouting.RoutedRoots
	router                   *mux.Router
	variantSpace             *experimentation.VariantSpace
	configStore              *experimentation.ConfigStore
	metricsService           *domainmetrics.Service
	stripeService            *StripeService
	cryptoReceiptGrant       *commerce.CryptoReceiptGrantService
	planService              *commerce.PlanService
	downloadService          *delivery.CatalogService
	downloadHosting          *delivery.Service
	downloadAuthorizer       *delivery.DownloadAuthorizer
	accountService           *commerce.Service
	receiptValidators        commerce.ReceiptValidators
	landingConfigService     *landing.LandingConfigService
	paymentSettings          *commerce.PaymentSettingsService
	paymentAnomaly           *commerce.PaymentAnomalyService
	assetsService            *content.AssetsService
	seoService               *content.SEOService
	feedbackService          *domainmetrics.FeedbackService
	backdropResolver         func(context.Context) (string, error)
	backdropHTTPClient       *http.Client
	serviceOrderHTTP         http.Handler
	sweepVerifications       func(context.Context) (commerce.VerificationCleanup, error)
	bridgeAdmin              *bridgeadmin.Service
	presentationAssetHandler http.Handler
	presentationMediaHandler *presentationmedia.Handler
	adminAuthService         *administration.AdminAuthService
	readerTokens             *administration.ReaderTokens
	emailService             *EmailService
	waitlistService          *domainmetrics.WaitlistService
	// Credit system services
	apiKeyService *administration.APIKeyService
	limitsService *commerce.LimitsService
	usageService  *commerce.UsageService
	// Remote profile service (admin-managed remote connections)
	remoteProfileService *administration.RemoteProfileService
	// User authentication services
	userAuthService            *administration.UserAuthService
	hostedWebConsoleRegistered bool
	nativeGrants               *nativegrants.Repository
	userManagementService      *administration.UserManagementService
	accountSecurityService     *accountsecurity.Service
	socialSignIn               *accountsecurity.SocialSignIn
	passkeyService             *passkeys.Service
	passkeyChallenges          *passkeys.Repository
	passkeyCredentials         *passkeys.Credentials
	mailDNSService             *maildns.Service
	providerVerification       *providerVerificationCache
	businessAccounts           businessaccount.Repository
	desktopLinkService         *desktoplink.Service
	desktopLinkVerifier        authn.TokenVerifier
	servicePrincipalVerifier   authn.TokenVerifier
	magicLinkLimiter           *RateLimiter
	authThrottle               *administration.AuthThrottle
	adminMFA                   *administration.AdminMFA
	stopAuthJanitor            func()
	stopAuthDeliveryAlerts     func()
	stopEmailDeliveryWorker    func()
	stopProviderChecks         func()
	stopCreditMaintenance      func()
	stopPaymentReconciliation  func()
	stopCheckoutConfirmation   func()
	stopBatchRecovery          func()
	stopVerificationCleanup    func()
	hostedSpeechBatches        []hostedSpeechBatch
	// AI MeteredInferenceProvider service
	meteredInferenceService *intelligence.MeteredInferenceService
	meteredInferenceHandler *aihandler.Handler
	meteredInferenceDeps    aihandler.Dependencies
	// Session management for admin auth
	sessionManager SessionManager
}

// meteredInferenceUsageAdapter exposes only LPBS's account-scoped billing
// authority to paid inference.
type meteredInferenceUsageAdapter struct{ *commerce.UsageService }

var (
	_ intelligence.BusinessAccountUsageServicer = meteredInferenceUsageAdapter{}
)

type StartupStore interface {
	Close() error
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryRow(string, ...any) *sql.Row
	QueryRowContext(context.Context, string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func runtimeSchema() string {
	declarations := modules.AllSchemas()
	schemas := make([]string, 0, len(declarations))
	for _, declaration := range declarations {
		schemas = append(schemas, declaration.SQL)
	}
	return strings.Join(schemas, "\n")
}

// runtimeSchemaDeclarationDigest identifies LPBS's exact candidate DDL bytes.
// It is not evidence that an installed target matches or is compatible.
func runtimeSchemaDeclarationDigest() string {
	declarations := append(modules.AllSchemas(), modules.AllIndexes()...)
	return schemaDeclarationDigest(declarations)
}

func schemaDeclarationDigest(declarations []modules.SchemaDeclaration) string {
	h := sha256.New()
	for _, declaration := range declarations {
		_, _ = fmt.Fprintf(h, "%d:%s%d:", len(declaration.Name), declaration.Name, len(declaration.SQL))
		_, _ = h.Write([]byte(declaration.SQL))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func newBridgeAdminDispatcher() *nodereach.Client {
	tokens := servicetoken.New(servicetoken.Config{
		Name: "LPBS scoped Bridge dispatcher",
		Credential: func(context.Context) (string, error) {
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/landing-page-business-suite/landing-page-business-suite-bridge-dispatch/vrooli-bridge")
			if err != nil {
				return "", err
			}
			binding, err := administration.ResolveBoundCredential(identity, "credential", "vrooli-bridge:dispatch")
			return binding.Value, err
		},
		Expect:    servicetoken.ExpectIdentity("landing-page-business-suite-bridge-dispatch", "scenario-authenticator:vrooli-bridge-dispatch", "vrooli-bridge:dispatch"),
		IssueHint: "operator must configure and issue the LPBS Bridge dispatch principal before dispatch is available",
	})
	return nodereach.New(nodereach.Config{TokenProvider: tokens.Token})
}

func (s *Server) primaryDB() *sql.DB {
	if db, ok := s.db.(*sql.DB); ok {
		return db
	}
	return nil
}

// devRoutingMux adapts Gorilla's fluent Handle signature to the narrow
// development-routing registration contract. The adapter deliberately ignores
// the returned route because devrouting owns only a fixed Connect endpoint.
type devRoutingMux struct{ router *mux.Router }

func (m devRoutingMux) Handle(pattern string, handler http.Handler) {
	m.router.Handle(pattern, handler)
}

// Mount satisfies devrouting's optional subtree-mount contract. Connect
// services expose several RPC paths below one service prefix; registering that
// prefix as a Gorilla path prefix ensures every generated procedure reaches
// the handler rather than falling through to the application router as a 404.
func (m devRoutingMux) Mount(pattern string, handler http.Handler) {
	m.router.PathPrefix(pattern).Handler(handler)
}

// NewServer initializes configuration, database, and routes
func NewServer() (*Server, error) {
	return NewServerWithHostedSpeech(HostedSpeechBatchDependencies{})
}

// NewServerWithHostedSpeech composes optional, explicit prepared speech policies.
func NewServerWithHostedSpeech(dependencies HostedSpeechBatchDependencies) (*Server, error) {
	hostedSpeechBatches, err := dependencies.validate()
	if err != nil {
		return nil, err
	}
	logx.Info("server_initialization_started", nil)
	if err := validateRehearsalEnvironment(); err != nil {
		return nil, err
	}
	if err := validateProductionCredentials(); err != nil {
		return nil, err
	}
	logx.Info("server_credentials_validated", nil)

	// Connect to database with automatic retry and backoff.
	// Reads POSTGRES_* environment variables set by the lifecycle system.
	routedDB, err := database.Open(context.Background(), database.Config{
		Driver: "postgres",
		Logger: logx.Printf,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}
	logx.Info("server_database_connected", nil)
	db := routedDB.Primary()
	routedDB.SetTestPoolInitializer(func(ctx context.Context, testDB *sql.DB) error {
		if err := seedDefaultData(testDB); err != nil {
			return err
		}
		if !lpbsRehearsalBuild {
			return nil
		}
		payerIdentity, payerAddress := strings.TrimSpace(os.Getenv("LPBS_REHEARSAL_PAYER_IDENTITY")), strings.ToLower(strings.TrimSpace(os.Getenv("LPBS_REHEARSAL_PAYER_ADDRESS")))
		accountID, customerEmail := strings.TrimSpace(os.Getenv("LPBS_REHEARSAL_BUSINESS_ACCOUNT_ID")), strings.TrimSpace(os.Getenv("LPBS_REHEARSAL_CUSTOMER_EMAIL"))
		if payerIdentity == "" && payerAddress == "" && accountID == "" && customerEmail == "" {
			return nil
		}
		if payerIdentity == "" || payerAddress == "" || accountID == "" || customerEmail == "" {
			return errors.New("LPBS rehearsal payer-to-customer binding is incomplete")
		}
		if _, err := testDB.ExecContext(ctx, `INSERT INTO business_accounts(id,display_name,billing_email) VALUES($1,$2,$3) ON CONFLICT(id) DO UPDATE SET display_name=EXCLUDED.display_name,billing_email=EXCLUDED.billing_email`, accountID, "CF2 Local Rehearsal", customerEmail); err != nil {
			return fmt.Errorf("seed rehearsal business account: %w", err)
		}
		if _, err := testDB.ExecContext(ctx, `INSERT INTO crypto_payer_customer_bindings(payer_identity,payer_address,business_account_id,customer_email,enabled) VALUES($1,$2,$3,$4,TRUE) ON CONFLICT(payer_identity,payer_address) DO UPDATE SET business_account_id=EXCLUDED.business_account_id,customer_email=EXCLUDED.customer_email,enabled=TRUE`, payerIdentity, payerAddress, accountID, customerEmail); err != nil {
			return fmt.Errorf("seed rehearsal payer binding on test lease: %w", err)
		}
		return nil
	})

	if err := seedDefaultData(db); err != nil {
		return nil, fmt.Errorf("failed to seed default data: %w", err)
	}
	logx.Info("server_database_seeded", nil)
	administration.SetCredentialWitness(administration.NewCredentialWitness(routedDB))
	for _, generated := range []struct {
		key  string
		mint func() (string, error)
	}{
		{"SESSION_SECRET", func() (string, error) { return credentialauthority.RandomBase64(32) }},
		{"LPBS_" + "SERVICE_SECRET", func() (string, error) { return credentialauthority.RandomBase64(32) }},
		{"LPBS_API_KEY_ENCRYPTION_KEY", func() (string, error) {
			ring, err := securevalue.NewRing()
			if err != nil {
				return "", err
			}
			return ring.Marshal()
		}},
		{"LPBS_REMOTE_PROFILE_ENCRYPTION_KEY", func() (string, error) {
			ring, err := securevalue.NewRing()
			if err != nil {
				return "", err
			}
			return ring.Marshal()
		}},
		{"LPBS_ADMIN_MFA_ENCRYPTION_KEY", func() (string, error) {
			ring, err := securevalue.NewRing()
			if err != nil {
				return "", err
			}
			return ring.Marshal()
		}},
	} {
		if _, err := resolveGeneratedSecret(generated.key, generated.mint); err != nil {
			return nil, fmt.Errorf("resolve %s: %w", generated.key, err)
		}
	}
	metricsReaderToken, err := resolveGeneratedSecret("METRICS_READER_TOKEN", administration.MintReaderToken)
	if err != nil {
		return nil, fmt.Errorf("resolve metrics reader token: %w", err)
	}
	if err := administration.NewReaderTokens(db).UpsertAuthority(metricsReaderToken); err != nil {
		return nil, fmt.Errorf("persist metrics reader token: %w", err)
	}
	if err := emaildelivery.SeedDefaults(context.Background(), routedDB); err != nil {
		return nil, fmt.Errorf("seed email provider registry: %w", err)
	}

	// Initialize config store from tracked scenario config files.
	variantsDir := resolveVariantsDir()
	brandingPath := resolveBrandingPath()
	variantSpace := experimentation.DefaultVariantSpace()
	configStore := experimentation.NewConfigStoreWithOptions(experimentation.ConfigStoreOptions{
		VariantsDir:       variantsDir,
		BrandingPath:      brandingPath,
		Space:             variantSpace,
		MigrateCredential: administration.PutAuthorityCredential,
		SettingsDB:        routedDB,
	})
	if err := configStore.LoadAll(); err != nil {
		return nil, fmt.Errorf("failed to load config from JSON files: %w", err)
	}
	logx.Info("server_configuration_loaded", nil)

	planService := NewPlanService(db)
	downloadService := delivery.NewCatalogService(delivery.NewRoutedCatalogStore(routedDB))
	downloadHosting := delivery.NewServiceWithRequestStore(delivery.NewStrictRoutedStore(routedDB), delivery.S3StorageProvider{ResolveCredential: func(_ context.Context, field string) (string, error) {
		return administration.ResolveAuthorityCredential(field)
	}}).WithCredentialIO(delivery.CredentialIO{
		Read: func(_ context.Context, field string) (string, error) {
			return administration.ResolveAuthorityCredential(field)
		},
		Write: func(_ context.Context, field, value string) error {
			return administration.PutAuthorityCredential(field, value)
		},
		Delete: func(_ context.Context, field string) error {
			return administration.DeleteAuthorityCredential(field)
		},
	})
	limitsService := commerce.NewLimitsService(routedDB, "postgres", logx.Info)
	accountService := newAccountService(routedDB, planService, limitsService)
	downloadAuthorizer := delivery.NewDownloadAuthorizer(downloadService, accountService, planService.BundleKey())
	readStripeCredential := func(_ context.Context, field string) (string, error) {
		return administration.ResolveAuthorityCredential(field)
	}
	writeStripeCredential := func(_ context.Context, field, value string) error {
		return administration.PutAuthorityCredential(field, value)
	}
	paymentSettings := commerce.NewPaymentSettingsServiceWithCredentials(routedDB, readStripeCredential, writeStripeCredential)
	paymentAnomaly := commerce.NewPaymentAnomalyService(context.Background(), routedDB, context.Background(), commerce.PaymentAnomalyRuntime{
		ScenarioName:   "landing-page-business-suite",
		NormalizeEmail: NormalizeEmail,
		Log:            logx.Info,
		LogError:       logx.Error,
	})
	stripeStore := commerce.NewRequestRoutedStripeStore(db, routedDB)
	stripeService := NewStripeServiceWithSettings(stripeStore, planService, paymentSettings)
	stripeService.SetPaymentAnomaly(paymentAnomaly)
	assetsService := NewAssetsService(db)
	fileRoots := filerouting.New(runtimeStoragePaths(variantsDir, assetsService.GetUploadDir()))
	assetVerifier, assetCache, err := composePresentationAssetVerification(fileRoots, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("compose presentation asset verification: %w", err)
	}
	assetsService.SetFileRoots(fileRoots)
	planService.SetFileRoots(fileRoots)
	// Available product claims and released assets are separate owner checks.
	// With no admitted capability bindings, claims fail closed; draft bootstrap
	// remains usable and never performs an owner release or publication.
	publicationVerifier := composePresentationQualification(assetVerifier, nil)
	presentationMediaHandler := presentationmedia.New(fileRoots, configStore)
	configStore.SetPresentationStorage(fileRoots, combinePresentationPublicationVerifiers(publicationVerifier.VerifyPublication, presentationMediaHandler.VerifyPublication))
	for _, variant := range configStore.ListVariants() {
		if _, created, err := presentationseed.EnsureDraft(context.Background(), configStore, variant.Variant.Slug, planService.BundleKey()); err != nil {
			return nil, fmt.Errorf("initialize presentation draft for %s: %w", variant.Variant.Slug, err)
		} else if created {
			logx.Info("presentation_draft_initialized", map[string]interface{}{"variant": variant.Variant.Slug})
		}
	}
	seoService := NewSEOService(configStore)
	feedbackService := domainmetrics.NewFeedbackService(routedDB)
	emailService := NewEmailService()
	emailService.UseBrandingSource(configStore.GetBranding)
	if isProductionEnvironment() {
		emailService.UseMailer(&emaildelivery.Mailer{DB: routedDB})
	}
	// Waitlist is the first request-context-aware domain migrated to RoutedDB.
	// Test-mode requests reach the lease-owned pool while all other services
	// continue their explicit, staged migration from the primary pool.
	waitlistService := domainmetrics.NewWaitlistService(routedDB)

	// Initialize credit system services
	apiKeyService, err := NewAPIKeyService(routedDB)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize API key service: %w", err)
	}
	logx.Info("server_api_key_service_initialized", nil)
	remoteProfileService, err := administration.NewRemoteProfileServiceWithCredentialResolver(
		routedDB,
		nil,
		resolveSecret,
		resolveAuthorityCredential,
		isProductionEnvironment,
		logx.Info,
		logx.Error,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize remote profile service: %w", err)
	}
	logx.Info("server_remote_profile_service_initialized", nil)
	usageService := newRuntimeUsageService(routedDB, limitsService, "postgres", planService.BundleKey())

	// Initialize user authentication services
	consumerSigningKeyPEM, keyErr := resolveConsumerSigningKey()
	if keyErr != nil {
		return nil, fmt.Errorf("resolve consumer signing key: %w", keyErr)
	}
	signingAuthority, keyErr := administration.OpenCredentialAuthority()
	if keyErr != nil {
		return nil, fmt.Errorf("initialize consumer signing authority reload: %w", keyErr)
	}
	signingBinding, keyErr := administration.ResolveBoundCredentialFromAuthority(
		signingAuthority,
		credentialauthority.Identity("vrooli/landing-page-business-suite"),
		"consumer-auth-private-key",
		administration.ConsumerSigningAuthorityScope,
	)
	if keyErr != nil {
		return nil, fmt.Errorf("resolve version-bound consumer signing credential: %w", keyErr)
	}
	consumerSigningKeyPEM = signingBinding.Value
	consumerSigningCredential, keyErr := administration.ParseConsumerSigningCredential(
		consumerSigningKeyPEM,
		resolveConfig("CONSUMER_AUTH_KEY_ID"),
		resolveConfig("CONSUMER_AUTH_PREVIOUS_JWKS"),
	)
	if keyErr != nil {
		return nil, fmt.Errorf("parse consumer signing credential: %w", keyErr)
	}
	if isProductionEnvironment() && strings.TrimSpace(consumerSigningKeyPEM) == "" {
		return nil, fmt.Errorf("CONSUMER_AUTH_PRIVATE_KEY is required in production")
	}
	consumerKeyID := consumerSigningCredential.KeyID
	if isProductionEnvironment() && consumerKeyID == "" {
		return nil, fmt.Errorf("CONSUMER_AUTH_KEY_ID is required in production")
	}
	sessionConfig, sessionConfigErr := resolveUserSessionConfig()
	if sessionConfigErr != nil {
		return nil, sessionConfigErr
	}
	consumerIssuer := administration.ConsumerSigningIssuer(resolveConfig("JWT_ISSUER"))
	consumerSigningSource, keyErr := administration.NewAuthorityConsumerSigningSource(
		signingAuthority, signingBinding.Identity, signingBinding.Field, signingBinding.Scope,
		resolveConfig("CONSUMER_AUTH_KEY_ID"), resolveConfig("CONSUMER_AUTH_PREVIOUS_JWKS"), consumerIssuer, sessionConfig.AccessTTL,
	)
	if keyErr != nil {
		return nil, fmt.Errorf("configure consumer signing keyset reload: %w", keyErr)
	}
	previousJWKS := consumerSigningCredential.PreviousJWKS
	if !strings.HasPrefix(strings.TrimSpace(consumerSigningKeyPEM), "{") {
		previousJWKS = resolveConfig("CONSUMER_AUTH_PREVIOUS_JWKS")
	}
	previousConsumerKeys, keyErr := parsePreviousConsumerKeys(previousJWKS)
	if keyErr != nil {
		return nil, fmt.Errorf("resolve previous consumer signing keys: %w", keyErr)
	}
	previousKeyExpirations := make(map[string]time.Time, len(previousConsumerKeys))
	for id, expiresAt := range consumerSigningCredential.PreviousKeyExpirations {
		previousKeyExpirations[id] = expiresAt
	}
	maxConsumerTokenTTL := sessionConfig.AccessTTL
	if leaseTTL := entitlementLeaseTTL(); leaseTTL > maxConsumerTokenTTL {
		maxConsumerTokenTTL = leaseTTL
	}
	legacyOverlapExpiry := time.Now().UTC().Add(maxConsumerTokenTTL + 30*time.Second + administration.ConsumerSigningJWKSCacheMaxAge)
	for _, key := range previousConsumerKeys {
		if previousKeyExpirations[key.ID].IsZero() {
			previousKeyExpirations[key.ID] = legacyOverlapExpiry
		}
	}
	userAuthService := administration.NewUserAuthService(administration.UserAuthServiceOptions{
		Store:                          routedDB,
		EmailService:                   emailService,
		JWTIssuer:                      consumerIssuer,
		ConsumerSigningKeyPEM:          consumerSigningCredential.PrivateKeyPEM,
		ConsumerSigningKeyID:           consumerKeyID,
		ConsumerPreviousKeys:           previousConsumerKeys,
		ConsumerPreviousKeyExpirations: previousKeyExpirations,
		ConsumerSigningVersion:         signingBinding.Version,
		ConsumerSigningSource:          consumerSigningSource,
		ConsumerClockSkew:              30 * time.Second,
		AccessTTL:                      sessionConfig.AccessTTL,
		IdleTTL:                        sessionConfig.IdleTTL,
		AbsoluteTTL:                    sessionConfig.AbsoluteTTL,
		ReauthMaxAge:                   sessionConfig.ReauthMaxAge,
		RefreshGrace:                   sessionConfig.RefreshGrace,
		BaseURL:                        resolveMagicLinkBaseURL(),
		AppName:                        resolveConfig("EMAIL_FROM_NAME"),
		OutboxEnabled:                  isProductionEnvironment(),
		SenderIdentity:                 resolveConfig("EMAIL_FROM_ADDRESS"),
		Log:                            logx.Info,
		LogError:                       logx.Error,
	})
	if userAuthService == nil {
		return nil, fmt.Errorf("failed to initialize consumer signing key")
	}
	if _, err := userAuthService.PublicKeySet(); err != nil {
		return nil, fmt.Errorf("failed to publish consumer key set: %w", err)
	}
	userManagementService := administration.NewUserManagementService(routedDB)
	accountSecurityService := accountsecurity.NewService(accountsecurity.Options{LinkNotice: providerLinkNotice(emailService, resolvePublicBaseURL()), Store: routedDB, Auth: userAuthService, ReauthMaxAge: sessionConfig.ReauthMaxAge})
	socialSignIn := accountsecurity.NewSocialSignIn(accountsecurity.SocialOptions{
		Service:       accountSecurityService,
		Auth:          userAuthService,
		Store:         routedDB,
		HTTP:          &http.Client{Timeout: 10 * time.Second},
		Credentials:   socialCredentialResolver,
		PublicBaseURL: resolvePublicBaseURL(),
	})
	passkeyConfig, err := passkeys.LoadConfig(resolvePublicBaseURL(), resolveConfig("EMAIL_FROM_NAME"), runtimeEnvironment() == "production" || runtimeEnvironment() == "prod")
	if err != nil {
		return nil, fmt.Errorf("initialize WebAuthn configuration: %w", err)
	}
	passkeyService, err := passkeys.NewService(passkeyConfig)
	if err != nil {
		return nil, err
	}
	logx.Info("webauthn_rp_configured", map[string]interface{}{"rp_id": passkeyConfig.RPID, "origins": passkeyConfig.RPOrigins})
	mailDNSService := maildns.New(maildns.NetResolver{Resolver: net.DefaultResolver})
	nativeGrantsRepository := nativegrants.NewRepository(routedDB)
	nativeGrantsRepository.SetConnectSessionLifetime(sessionConfig.IdleTTL, sessionConfig.AbsoluteTTL)
	businessAccounts := businessaccount.NewSQLRepository(routedDB)
	desktopLinkService := desktoplink.NewService(desktoplink.NewSQLRepository(routedDB))
	desktopLinkIssuer := resolveConfig("LPBS_DESKTOP_LINK_AUTH_ISSUER")
	if desktopLinkIssuer == "" {
		desktopLinkIssuer = "scenario-authenticator"
	}
	desktopLinkAudience := resolveConfig("LPBS_DESKTOP_LINK_AUTH_AUDIENCE")
	if desktopLinkAudience == "" {
		// The declared local proof is the authenticator's Unix-socket machine
		// exchange token, which uses the default realm audience.
		desktopLinkAudience = "scenario-authenticator:default"
	}
	desktopLinkVerifier := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{
		Issuer:   desktopLinkIssuer,
		Audience: desktopLinkAudience,
		JWKSURL:  resolveConfig("LPBS_DESKTOP_LINK_AUTH_JWKS_URL"),
		Client:   &http.Client{Timeout: 5 * time.Second},
	})
	// Rate limiter: 5 requests per 15 minutes per email for magic link
	magicLinkLimiter := NewRateLimiter(5, 15*time.Minute)
	servicePrincipalVerifier := lpbsServicePrincipalVerifier()
	creditFeatureOwners, creditFeatureRegistryErr := monetization.EmbeddedCreditFeatureRegistry()
	if creditFeatureRegistryErr != nil {
		logx.Error("credit_feature_registry_unavailable", map[string]interface{}{"error": creditFeatureRegistryErr.Error()})
	}

	// Standard Gateway inference is admitted only with a verified caller
	// principal and canonical feature owner. Provider credentials remain resolved
	// through LPBS's existing owner-managed API-key service.
	meteredInferenceService := intelligence.NewMeteredInferenceService(intelligence.MeteredInferenceServiceOptions{
		APIKeyService: apiKeyService, UsageService: meteredInferenceUsageAdapter{UsageService: usageService}, AccountService: accountService, Logger: logx.Info,
		ClientFactory: func(apiKey string, logger func(string, map[string]interface{})) intelligence.OpenRouterClient {
			return intelligence.NewOpenRouterClient(intelligence.OpenRouterClientOptions{APIKey: apiKey, Logger: logger})
		},
		BrowserEvidenceAttester: intelligence.NewDiscoveredAgentManagerBrowserEvidenceAttester(),
		CreditFeatureOwners:     creditFeatureOwners,
	})

	// Create metered inference provider dependencies with rate limiters
	meteredInferenceDeps := newMeteredInferenceDependencies(meteredInferenceService, usageService, accountService, businessAccounts, servicePrincipalVerifier)
	meteredInferenceHandler := aihandler.New(meteredInferenceDeps)

	metricsService := domainmetrics.NewServiceWithContextStore(db, strictPresentationExposureStore{routed: routedDB})
	metricsService.SetVariantConfigReader(configStore)
	bridgeDispatcher := newBridgeAdminDispatcher()
	srv := &Server{
		config:                   &RuntimeConfig{},
		db:                       db,
		routedDB:                 routedDB,
		hostedSpeechBatches:      hostedSpeechBatches,
		fileRoots:                fileRoots,
		presentationAssetHandler: assetCache.Handler(),
		presentationMediaHandler: presentationMediaHandler,
		router:                   mux.NewRouter(),
		variantSpace:             variantSpace,
		configStore:              configStore,
		metricsService:           metricsService,
		stripeService:            stripeService,
		cryptoReceiptGrant:       &commerce.CryptoReceiptGrantService{DB: routedDB, Plans: planService, Wallet: commerce.NewCreditWalletService(routedDB), LiveMode: isProductionEnvironment()},
		planService:              planService,
		downloadService:          downloadService,
		downloadHosting:          downloadHosting,
		downloadAuthorizer:       downloadAuthorizer,
		accountService:           accountService,
		receiptValidators:        newReceiptValidators(userAuthService, planService),
		landingConfigService:     newLandingConfigService(configStore, planService, downloadService),
		paymentSettings:          paymentSettings,
		paymentAnomaly:           paymentAnomaly,
		assetsService:            assetsService,
		seoService:               seoService,
		feedbackService:          feedbackService,
		adminAuthService:         administration.NewAdminAuthService(routedDB),
		readerTokens:             administration.NewReaderTokens(db),
		emailService:             emailService,
		waitlistService:          waitlistService,
		// Credit system services
		apiKeyService: apiKeyService,
		limitsService: limitsService,
		usageService:  usageService,
		// Remote profile service
		remoteProfileService: remoteProfileService,
		// User authentication services
		userAuthService:          userAuthService,
		userManagementService:    userManagementService,
		accountSecurityService:   accountSecurityService,
		socialSignIn:             socialSignIn,
		passkeyService:           passkeyService,
		passkeyChallenges:        &passkeys.Repository{DB: routedDB},
		passkeyCredentials:       newPasskeyCredentials(routedDB, emailService, resolvePublicBaseURL()),
		mailDNSService:           mailDNSService,
		providerVerification:     newProviderVerificationCache(),
		nativeGrants:             nativeGrantsRepository,
		businessAccounts:         businessAccounts,
		desktopLinkService:       desktopLinkService,
		desktopLinkVerifier:      desktopLinkVerifier,
		servicePrincipalVerifier: servicePrincipalVerifier,
		magicLinkLimiter:         magicLinkLimiter,
		authThrottle:             administration.NewAuthThrottle(routedDB),
		adminMFA:                 administration.NewAdminMFA(routedDB, resolveAdminMFARing, adminMFAIssuer(configStore)),
		// AI MeteredInferenceProvider service
		meteredInferenceService: meteredInferenceService,
		meteredInferenceHandler: meteredInferenceHandler,
		meteredInferenceDeps:    meteredInferenceDeps,
		bridgeAdmin:             bridgeadmin.New(bridgeDispatcher, bridgeadmin.NewSQLStore(routedDB), nil),
		// Session management
		sessionManager: initSessionManager(),
	}
	srv.landingConfigService.UsePresentationExposureRecorder(srv.metricsService)
	userAuthService.UseCodeCallback(captureFixtureSignInCode)
	if err := configurePS2ServiceOrders(srv); err != nil {
		_ = routedDB.Close()
		return nil, fmt.Errorf("configure PS2 test service orders: %w", err)
	}

	srv.setupRoutes()
	if err := registerScenarioDevRouting(srv.router, routedDB, fileRoots); err != nil {
		_ = routedDB.Close()
		return nil, fmt.Errorf("register development routing: %w", err)
	}
	if isProductionEnvironment() {
		srv.stopEmailDeliveryWorker = startEmailDeliveryWorker(routedDB, emailService, mailDNSService, senderDomain)
	}
	logx.Info("server_initialization_completed", nil)
	return srv, nil
}

type userSessionConfig struct {
	AccessTTL, IdleTTL, AbsoluteTTL, ReauthMaxAge, RefreshGrace time.Duration
}

func resolveUserSessionConfig() (userSessionConfig, error) {
	config := userSessionConfig{AccessTTL: 15 * time.Minute, IdleTTL: 30 * 24 * time.Hour, AbsoluteTTL: 90 * 24 * time.Hour, ReauthMaxAge: 15 * time.Minute, RefreshGrace: 30 * time.Second}
	settings := []struct {
		name     string
		value    *time.Duration
		min, max time.Duration
	}{
		{"LPBS_USER_ACCESS_TTL", &config.AccessTTL, 5 * time.Minute, 30 * time.Minute},
		{"LPBS_USER_SESSION_IDLE_TTL", &config.IdleTTL, 24 * time.Hour, 2160 * time.Hour},
		{"LPBS_USER_SESSION_ABSOLUTE_TTL", &config.AbsoluteTTL, 0, 8760 * time.Hour},
		{"LPBS_USER_REAUTH_MAX_AGE", &config.ReauthMaxAge, 5 * time.Minute, time.Hour},
		{"LPBS_USER_REFRESH_GRACE", &config.RefreshGrace, 0, time.Minute},
	}
	for _, setting := range settings {
		raw := strings.TrimSpace(resolveConfig(setting.name))
		if raw == "" {
			continue
		}
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			if isProductionEnvironment() {
				return userSessionConfig{}, fmt.Errorf("%s is invalid: %w", setting.name, err)
			}
			logx.Info("user_session_config_invalid", map[string]interface{}{"setting": setting.name, "value": raw, "error": err.Error()})
			continue
		}
		invalid := parsed < setting.min || (setting.max > 0 && parsed > setting.max)
		if setting.name == "LPBS_USER_SESSION_ABSOLUTE_TTL" && parsed < config.IdleTTL {
			invalid = true
		}
		if invalid {
			if isProductionEnvironment() {
				return userSessionConfig{}, fmt.Errorf("%s is outside its allowed range", setting.name)
			}
			if parsed < setting.min {
				parsed = setting.min
			}
			if setting.max > 0 && parsed > setting.max {
				parsed = setting.max
			}
			if setting.name == "LPBS_USER_SESSION_ABSOLUTE_TTL" && parsed < config.IdleTTL {
				parsed = config.IdleTTL
			}
			logx.Info("user_session_config_clamped", map[string]interface{}{"setting": setting.name, "value": parsed.String()})
		}
		*setting.value = parsed
	}
	return config, nil
}

// parsePreviousConsumerKeys parses only public keys from a JWKS overlap set.
// Private material is never read here.
func parsePreviousConsumerKeys(raw string) ([]consumeridentity.PublicKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	set, err := consumeridentity.ParseJWKS([]byte(raw))
	if err != nil {
		return nil, err
	}
	keys := make([]consumeridentity.PublicKey, 0, len(set.Keys))
	for id, key := range set.Keys {
		keys = append(keys, consumeridentity.PublicKey{ID: id, Key: key})
	}
	return keys, nil
}

// resolveConsumerSigningKey keeps local development tokens valid across API
// restarts without ever making a generated private key part of the repository.
// The generated key is persisted through the credential authority and is
// witness-gated, so production deployments cannot silently replace it.
func resolveConsumerSigningKey() (string, error) {
	return resolveGeneratedSecret("CONSUMER_AUTH_PRIVATE_KEY", func() (string, error) {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return "", err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return "", err
		}
		return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), nil
	})
}

// newRuntimeUsageService supplies process configuration at the composition
// boundary. Commerce owns usage rules; this function owns only environment and
// logging policy needed to start the process.
func newRuntimeUsageService(db commerce.UsageStore, limitsSvc commerce.LimitsServicer, dialect, bundleKey string) *commerce.UsageService {
	liveMode := isProductionEnvironment()
	var storeContexts func(context.Context) ([]context.Context, error)
	if routed, ok := db.(*database.RoutedDB); ok {
		storeContexts = runtimeCommerceStoreContexts(routed)
	}
	fundingSink := runtimeFundingLedgerSinkConfig()
	return commerce.NewUsageServiceWithOptions(commerce.UsageServiceOptions{
		DB:                         db,
		LimitsService:              limitsSvc,
		QuotaBundleKey:             bundleKey,
		Dialect:                    dialect,
		Log:                        logx.Info,
		InsufficientCredits:        intelligence.ErrInsufficientCredits,
		LiveMode:                   &liveMode,
		FundingLedger:              runtimeFundingLedgerConnection,
		FundingLedgerSink:          fundingSink,
		FundingLedgerStoreContexts: storeContexts,
		// The status endpoint must report what the request gate actually
		// checks: whether the shared service secret resolves from the
		// authority. A missing secret is the only real "disabled" state.
		ServiceAuthConfigured: func() bool {
			binding, err := administration.ResolveCredentialBinding("LPBS_" + "SERVICE_SECRET")
			return err == nil && binding.Scope == "service:lpbs-bootstrap" && strings.TrimSpace(binding.Value) != ""
		},
	})
}

// runtimeFundingLedgerSinkConfig reads non-secret chart/routing identifiers.
// Empty configuration leaves operator-provisioned durable sinks in control;
// partial configuration is retained so the worker fails closed on use.
func runtimeFundingLedgerSinkConfig() *commerce.FundingLedgerSinkConfig {
	config := &commerce.FundingLedgerSinkConfig{
		AdapterID:       envx.Get("LPBS_FUNDING_LEDGER_ADAPTER_ID"),
		BookID:          envx.Get("LPBS_FUNDING_LEDGER_BOOK_ID"),
		LossAccountID:   envx.Get("LPBS_FUNDING_LEDGER_LOSS_ACCOUNT_ID"),
		RefundAccountID: envx.Get("LPBS_FUNDING_LEDGER_REFUND_ACCOUNT_ID"),
		FeeAccountID:    envx.Get("LPBS_FUNDING_LEDGER_FEE_ACCOUNT_ID"),
	}
	if strings.TrimSpace(config.AdapterID+config.BookID+config.LossAccountID+config.RefundAccountID+config.FeeAccountID) == "" {
		return nil
	}
	return config
}

// runtimeCommerceStoreContexts keeps seller cleanup and ledger dispatch
// on the same supported routes as their stores. A normal worker tick always checks
// primary and, when present, pins the active test lease. A worker already
// carrying test-mode context stays on that one request store.
func runtimeCommerceStoreContexts(routed *database.RoutedDB) func(context.Context) ([]context.Context, error) {
	return func(ctx context.Context) ([]context.Context, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		contexts := []context.Context{ctx}
		if routed == nil || database.IsTestMode(ctx) || !routed.HasTestPool() {
			return contexts, nil
		}
		pinned, err := routed.PinTestPool(ctx, routed.ActiveLeaseID())
		if err != nil {
			return nil, err
		}
		return append(contexts, pinned), nil
	}
}

func runtimeFundingLedgerConnection(ctx context.Context) (string, commerce.MoneyLedgerServiceOrderTokenSource, error) {
	endpoint, err := discovery.ResolveScenarioURLDefault(ctx, "money-ledger")
	if err != nil {
		return "", nil, fmt.Errorf("resolve funding Money Ledger: %w", err)
	}
	authenticator, err := discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	if err != nil {
		return "", nil, fmt.Errorf("resolve funding Money Ledger authenticator: %w", err)
	}
	tokens := commerce.NewMoneyLedgerServiceOrderTokens(func(context.Context) (string, error) {
		return resolveMoneyLedgerServiceCredential()
	}, authenticator, nil)
	return endpoint, tokens, nil
}

// resolveVariantsDir finds the variants directory
func resolveVariantsDir() string {
	dir := strings.TrimSpace(envx.Get("VARIANT_SNAPSHOT_DIR"))
	if dir != "" {
		return dir
	}
	candidates := []string{
		filepath.Join("..", "config", "variants"),
		filepath.Join(".", "config", "variants"),
		filepath.Join("..", "..", "config", "variants"),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return filepath.Join("..", "config", "variants")
}

// resolveBrandingPath finds the branding.json file
func resolveBrandingPath() string {
	candidates := []string{
		filepath.Join("..", "config", "branding.json"),
		filepath.Join(".", "config", "branding.json"),
		filepath.Join("..", "..", "config", "branding.json"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return filepath.Join("..", "config", "branding.json")
}

// runtimeStoragePaths classifies scenario-owned mutable roots for lease-based
// file isolation. Assets are data; tracked landing configuration is config;
// the remaining roots support runtime artifacts without sharing a test run's
// writes with the developer's working tree.
func runtimeStoragePaths(variantsDir, uploadDir string) corestorage.Paths {
	abs := func(path string) string {
		resolved, err := filepath.Abs(path)
		if err != nil {
			return path
		}
		return resolved
	}
	stateRoot := filepath.Join("..", ".vrooli")
	return corestorage.Paths{
		ConfigDir: abs(filepath.Dir(variantsDir)),
		DataDir:   abs(uploadDir),
		CacheDir:  abs(filepath.Join(stateRoot, "cache")),
		LogsDir:   abs(filepath.Join(stateRoot, "logs")),
		StateDir:  abs(filepath.Join(stateRoot, "state")),
	}
}

// Router returns the HTTP handler for use with server.Run
func (s *Server) Router() http.Handler {
	return handlers.RecoveryHandler()(apihttp.TestModeMiddleware(sameOriginGuard(s.router)))
}

// Cleanup releases resources when the server shuts down
func (s *Server) Cleanup() error {
	if s.stopVerificationCleanup != nil {
		s.stopVerificationCleanup()
	}
	if s.stopBatchRecovery != nil {
		s.stopBatchRecovery()
	}
	if s.stopPaymentReconciliation != nil {
		s.stopPaymentReconciliation()
	}
	if s.stopCheckoutConfirmation != nil {
		s.stopCheckoutConfirmation()
	}
	if s.stopCreditMaintenance != nil {
		s.stopCreditMaintenance()
	}
	if s.stopAuthJanitor != nil {
		s.stopAuthJanitor()
	}
	if s.stopProviderChecks != nil {
		s.stopProviderChecks()
	}
	if s.stopAuthDeliveryAlerts != nil {
		s.stopAuthDeliveryAlerts()
	}
	if s.stopEmailDeliveryWorker != nil {
		s.stopEmailDeliveryWorker()
	}
	if s.routedDB != nil {
		return s.routedDB.Close()
	}
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// startPaymentReconciliation runs the durable Stripe event reconciler only
// when the active provider credential explicitly identifies test mode. Live
// mode requires the operator's prepared approval and is never started here.
func (s *Server) startPaymentReconciliation() func() {
	if s == nil || s.stripeService == nil || s.db == nil || s.routedDB == nil || !strings.HasPrefix(strings.TrimSpace(s.stripeService.getConfig().secretKey), "sk_test_") {
		return nil
	}
	state, err := commerce.NewSQLPaymentReconciliationStateStore(s.db)
	if err != nil {
		logx.Error("payment_reconciliation_store_unavailable", map[string]interface{}{"error": err.Error()})
		return nil
	}
	source, err := commerce.NewDurableStripeEventReconciliationSource(stripeCouponRequester{service: s.stripeService}, s.routedDB.Primary(), false)
	if err != nil {
		logx.Error("payment_reconciliation_source_unavailable", map[string]interface{}{"error": err.Error()})
		return nil
	}
	incidents, err := s.paymentAnomaly.NewReconciliationIncidentService()
	if err != nil {
		logx.Error("payment_reconciliation_incidents_unavailable", map[string]interface{}{"error": err.Error()})
		return nil
	}
	runner := commerce.PaymentReconciliationRunner{
		State: state, Source: source,
		Processor: commerce.StripeWebhookReconciliationProcessor{Webhook: s.stripeService.webhookService()},
		OnError: func(err error) {
			logx.Error("payment_reconciliation_run_failed", map[string]interface{}{"error": err.Error()})
			incidentCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if _, openErr := incidents.Open(incidentCtx, "stripe-event-reconciliation", "error", map[string]interface{}{"code": "stripe_event_reconciliation_failed"}); openErr != nil {
				logx.Error("payment_reconciliation_incident_open_failed", map[string]interface{}{"error": openErr.Error()})
			}
		},
		OnSuccess: func(commerce.PaymentReconciliationReport) {
			incidentCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if _, resolveErr := incidents.Resolve(incidentCtx, "stripe-event-reconciliation", map[string]interface{}{"code": "stripe_event_reconciliation_recovered"}); resolveErr != nil {
				logx.Error("payment_reconciliation_incident_resolve_failed", map[string]interface{}{"error": resolveErr.Error()})
			}
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	runnerDone, alertsDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(runnerDone)
		if err := runner.Run(ctx, time.Minute); err != nil && !errors.Is(err, context.Canceled) {
			logx.Error("payment_reconciliation_stopped", map[string]interface{}{"error": err.Error()})
		}
	}()
	go func() {
		defer close(alertsDone)
		if err := incidents.Run(ctx, 30*time.Second); err != nil && !errors.Is(err, context.Canceled) {
			logx.Error("payment_reconciliation_alert_worker_stopped", map[string]interface{}{"error": err.Error()})
		}
	}()
	return func() {
		cancel()
		<-runnerDone
		<-alertsDone
	}
}

func (s *Server) resetDemoData(ctx context.Context) error {
	// Only reset database tables for runtime data (not config, which is in JSON files)
	// NOTE: bundle_prices and bundle_products removed - pricing now stored in .vrooli/plans.json
	tables := []string{
		"download_assets",
		"download_apps",
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, table := range tables {
		stmt := fmt.Sprintf("TRUNCATE TABLE %s CASCADE", table)
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("truncate %s: %w", table, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	if err := seedDefaultData(s.db); err != nil {
		return err
	}

	// Reload config from JSON files
	if err := s.configStore.LoadAll(); err != nil {
		return fmt.Errorf("reload config: %w", err)
	}

	return nil
}

// NOTE: syncVariantSnapshots function has been removed.
// Variant configuration is now loaded directly from JSON files via ConfigStore.LoadAll()
// which is called in NewServer(). No database sync is needed.

// loggingMiddleware prints structured request logs
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		fields := map[string]interface{}{
			"method":   r.Method,
			"path":     r.RequestURI,
			"duration": time.Since(start).String(),
		}
		logx.Info("request_completed", fields)
	})
}

func resolveDatabaseURL() (string, error) {
	return database.ResolvePostgresDSN(func(key string) string {
		value := strings.TrimSpace(envx.Get(key))
		// This scenario uses its own database (as defined in service.json).
		// Preserve lifecycle-provided variant names; only replace the legacy
		// global default used by older development environments.
		if key == "POSTGRES_DB" && (value == "" || value == "vrooli") {
			return "landing-page-business-suite"
		}
		return value
	})
}

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "landing-page-business-suite",
	}) {
		return // Process was re-exec'd after rebuild
	}

	srv, err := newServerFromRuntimePolicy()
	if err != nil {
		logx.Fatalf("failed to initialize server: %v", err)
	}
	srv.stopAuthJanitor = srv.startAuthJanitor()
	srv.stopAuthDeliveryAlerts = srv.startAuthDeliveryAlerts()
	srv.stopProviderChecks = srv.startProviderVerification()
	srv.stopCreditMaintenance = srv.usageService.StartReservationCleanup(time.Minute)
	srv.stopPaymentReconciliation = srv.startPaymentReconciliation()
	srv.stopCheckoutConfirmation = srv.startCheckoutConfirmation()
	srv.stopBatchRecovery = srv.startBatchRecovery(time.Minute)
	srv.stopVerificationCleanup = srv.startVerificationCleanup()

	if err := server.Run(server.Config{
		Handler: apihttp.TestModeMiddleware(srv.Router()),
		Cleanup: func(ctx context.Context) error {
			return srv.Cleanup()
		},
	}); err != nil {
		logx.Fatalf("server error: %v", err)
	}
}
