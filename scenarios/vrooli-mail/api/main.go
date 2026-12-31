package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/capabilities"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/drafts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
	"vrooli-mail/internal/middleware"
	"vrooli-mail/internal/modules"
	"vrooli-mail/internal/replyawait"
	"vrooli-mail/internal/replycapture"
	"vrooli-mail/internal/server"
	"vrooli-mail/internal/settings"

	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/serviceprincipal"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	accountsH "vrooli-mail/handlers/accounts"
	capsH "vrooli-mail/handlers/capabilities"
	draftsH "vrooli-mail/handlers/drafts"
	healthH "vrooli-mail/handlers/health"
	messagesH "vrooli-mail/handlers/messages"
	notesH "vrooli-mail/handlers/notes" // EXAMPLE-DOMAIN:notes
	phoneH "vrooli-mail/handlers/phone"
	proposalsH "vrooli-mail/handlers/proposals"
	internalphone "vrooli-mail/internal/phone"
)

// runtimeDeps names the external startup effects so the complete application
// bootstrap can be tested without opening a listener or relying on host state.
type runtimeDeps struct {
	preflightRun    func(preflight.Config) bool
	openDatabase    func(context.Context, database.Config) (*database.RoutedDB, error)
	ensureSchemas   func(context.Context, *database.RoutedDB) error
	storageRoots    func() (storage.Paths, error)
	measuresHandler func(*database.RoutedDB) (http.Handler, error)
	authConfig      func(func(string) string) (authn.Config, error)
	runServer       func(apiserver.Config) error
}

func productionRuntimeDeps() runtimeDeps {
	return runtimeDeps{
		preflightRun:    preflight.Run,
		openDatabase:    database.Open,
		ensureSchemas:   ensureScenarioSchemas,
		storageRoots:    scenarioStorageRoots,
		measuresHandler: notesMeasuresHandler,
		authConfig: func(getenv func(string) string) (authn.Config, error) {
			cfg, err := authn.FromEnvironment(getenv)
			if err != nil {
				return authn.Config{}, err
			}
			return cfg.WithScenarioAuthenticator("vrooli-mail").WithManagedCloudflare("web-console"), nil
		},
		runServer: apiserver.Run,
	}
}

// scenarioStorageRoots resolves all filesystem storage classes once at
// startup. Domain file stores receive the routed roots and select the
// request-appropriate class at their own storage seam.
func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("vrooli-mail")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve vrooli-mail storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func ensureScenarioSchemas(ctx context.Context, db *database.RoutedDB) error {
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		return database.EnsureSchemas(ctx, pool, modules.AllSchemas()...)
	})
	return database.EnsureSchemas(ctx, db.Primary(), modules.AllSchemas()...)
}

func notesMeasuresHandler(db *database.RoutedDB) (http.Handler, error) {
	return notesH.MeasuresHandler(db, schedule.System())
}

// phoneReaderSyncLoop builds the optional background reader sync. It is off
// unless VROOLI_MAIL_PHONE_SYNC_INTERVAL names a positive duration, so the
// control plane never dispatches to the phone's node unless the operator asks.
// The interval is clamped up by ReaderSyncLoop, so it can never spin.
func phoneReaderSyncLoop(sync internalphone.SyncService, allowed func(context.Context) (bool, error)) (internalphone.ReaderSyncLoop, bool) {
	raw := strings.TrimSpace(os.Getenv("VROOLI_MAIL_PHONE_SYNC_INTERVAL"))
	if raw == "" {
		return internalphone.ReaderSyncLoop{}, false
	}
	interval, err := time.ParseDuration(raw)
	if err != nil || interval <= 0 {
		log.Printf("phone reader sync disabled: VROOLI_MAIL_PHONE_SYNC_INTERVAL is not a positive duration: %q", raw)
		return internalphone.ReaderSyncLoop{}, false
	}
	return internalphone.ReaderSyncLoop{Sync: sync, Interval: interval, Allowed: allowed, Log: log.Printf}, true
}

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "vrooli-mail"}) {
		return
	}

	deps := productionRuntimeDeps()
	// The calls remain visible in main for API lifecycle validation; tests
	// replace the runner dependency before exercising the startup branches.
	deps.preflightRun = func(preflight.Config) bool { return false }
	deps.runServer = func(config apiserver.Config) error {
		return apiserver.Run(config)
	}
	if err := run(deps); err != nil {
		log.Fatal(err)
	}
}

func run(deps runtimeDeps) error {
	const scenarioName = "vrooli-mail"
	ctx := context.Background()

	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if deps.preflightRun(preflight.Config{ScenarioName: scenarioName}) {
		return nil
	}
	settingsRoot, err := settings.ScenarioRoot()
	if err != nil {
		return err
	}
	policy, err := settings.Load(settingsRoot)
	if err != nil {
		return err
	}

	db, err := deps.openDatabase(ctx, database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     scenarioName,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		return fmt.Errorf("database connection failed: %w", err)
	}
	serverCleanupCalled := false
	defer func() {
		if !serverCleanupCalled {
			_ = db.Close()
		}
	}()

	if err := deps.ensureSchemas(ctx, db); err != nil {
		return fmt.Errorf("schema initialization failed: %w", err)
	}
	primaryFileRoots, err := deps.storageRoots()
	if err != nil {
		return fmt.Errorf("file storage configuration failed: %w", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)

	// Credential lookup is lazy: an absent or unissued service principal keeps
	// account-scoped operations unavailable without preventing Mail startup.
	credential := credentialauthority.ServiceCredential(serviceprincipal.CredentialIdentity("vrooli-mail-binding-resolver", "integration-hub"), serviceprincipal.CredentialField)
	bindingResolver, err := accounts.NewBindingClient(credential, accounts.BindingClientConfig{})
	if err != nil {
		return fmt.Errorf("mail binding resolver configuration failed: %w", err)
	}

	readCredential := credentialauthority.ServiceCredential(serviceprincipal.CredentialIdentity("vrooli-mail-gmail-reader", "integration-hub"), serviceprincipal.CredentialField)
	readGateway, err := gmail.NewHubGateway(db, readCredential, gmail.HubGatewayConfig{})
	if err != nil {
		return fmt.Errorf("mail read gateway configuration failed: %w", err)
	}
	syncStore := mailbox.Store{DB: db, Now: time.Now, Observer: replycapture.ReplyCapture{}}
	syncEngine := mailbox.FullSync{DB: db, Store: syncStore, Bindings: bindingResolver, Provider: gmail.Reader{Gateway: readGateway}}
	policyStore := settings.Store{DB: db, Defaults: policy}
	accountGrants := accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: bindingResolver, Settings: policyStore}
	backfill := replycapture.Backfill{DB: db}
	var runNotices func(context.Context, communication.ProposalScope)
	runBackfill := func(ctx context.Context, scope communication.ProposalScope) {
		if err := backfill.Callback(ctx, scope); err != nil {
			log.Printf("reply evidence backfill deferred: %v", err)
		}
		if runNotices != nil {
			runNotices(ctx, scope)
		}
	}
	syncService := &mailbox.Service{Accounts: accounts.NewSQLRepository(db), Grants: accountGrants, Engine: syncEngine, States: syncStore, Now: time.Now, AfterAdvance: func(ctx context.Context, account string) {
		p, ok := identity.PrincipalFromContext(ctx)
		if !ok || !p.IsVerified() || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
			return
		}
		allowed, err := accountGrants.CanRead(ctx, p, account)
		if err == nil && allowed {
			runBackfill(ctx, communication.ProposalScope{OwnerSubject: p.OwnerSubject(), AccountID: account})
		}
	}}

	decisionCredential := credentialauthority.ServiceCredential(hubsender.CredentialIdentity("vrooli-mail"), hubsender.CredentialField)
	attachments := drafts.NewRoutedAttachmentStore(drafts.NewSQLRepository(db), fileRoots)
	draftService := drafts.Service{Repository: drafts.NewSQLRepository(db), Grants: accountGrants, Attachments: attachments, AttachmentStorage: attachments}
	hubSubmitter := communication.LazyHubSubmitter{DB: db, Credential: decisionCredential}
	sendCredential := credentialauthority.ServiceCredential(serviceprincipal.CredentialIdentity("vrooli-mail-gmail-sender", "integration-hub"), serviceprincipal.CredentialField)
	sendGateway, err := gmail.NewHubSender(db, sendCredential, gmail.HubGatewayConfig{})
	if err != nil {
		return fmt.Errorf("mail send gateway configuration failed: %w", err)
	}
	modifyCredential := credentialauthority.ServiceCredential(serviceprincipal.CredentialIdentity("vrooli-mail-gmail-modifier", "integration-hub"), serviceprincipal.CredentialField)
	modifyGateway, err := gmail.NewHubModifier(db, modifyCredential, gmail.HubGatewayConfig{})
	if err != nil {
		return fmt.Errorf("mail modify gateway configuration failed: %w", err)
	}
	sendExecutor := communication.ReviewedSender{Drafts: drafts.NewSQLRepository(db), Attachments: attachments, Accounts: accounts.NewSQLRepository(db), Grants: accountGrants, Links: communication.NewSQLDraftLinks(db), Commands: communication.NewSQLSendLedger(db), Approvals: hubSubmitter, Provider: sendGateway, Now: time.Now, AfterSent: runBackfill}
	sendRecovery := communication.SendReconciler{Commands: communication.NewSQLSendLedger(db), Finder: gmail.SentFinder{Reader: gmail.Reader{Gateway: readGateway}}, Grants: accountGrants, Accounts: accounts.NewSQLRepository(db), AfterSent: runBackfill}
	followUps := communication.FollowUpReader{Recovery: sendRecovery, Proposals: communication.NewSQLProposalLedger(db), Candidates: communication.SQLReplyCandidateCounter{DB: db}}
	waits := replyawait.Service{DB: db, FollowUps: followUps, Accounts: accounts.NewSQLRepository(db), Bindings: bindingResolver, Now: time.Now, Settings: policyStore, Authorizations: replyawait.NewManagerAuthorizationStatus()}
	notifier := replycapture.Notifier{DB: db, FollowUps: followUps, Sender: replycapture.NewHubNoticeSender(decisionCredential), Now: time.Now}
	runNotices = func(ctx context.Context, scope communication.ProposalScope) {
		if err := notifier.Process(ctx, scope, 4); err != nil {
			log.Printf("reply notice deferred: %v", err)
		}
	}
	proposalService := &communication.ProposalService{Drafts: draftService, Attachments: attachments, Accounts: accounts.NewSQLRepository(db), Grants: accountGrants, Submitter: hubSubmitter, Links: communication.NewSQLDraftLinks(db), Packets: communication.AuthorizedPacketResolver{Source: communication.DocumentSource{}, Uploader: hubSubmitter, DraftAttachments: attachments}, Now: time.Now}

	// The phone channel is the second communications channel alongside email.
	// Its policy reuses the installation agent-access settings: reading phone
	// codes requires both phone read and the separate code permission, and the
	// inbound webhook fails closed unless a token is configured.
	phonePolicy := func(ctx context.Context, code bool) (bool, error) {
		p, err := policyStore.Read(ctx)
		if err != nil {
			return false, err
		}
		now := time.Now()
		if !p.ReadAllowed(now) {
			return false, nil
		}
		if code {
			return p.ReadCodesAllowed(now), nil
		}
		return true, nil
	}
	phoneAuthorizer := phoneH.VerifiedAuthorizer{
		ReadAllowed:     func(ctx context.Context) (bool, error) { return phonePolicy(ctx, false) },
		RegisterAllowed: func(ctx context.Context) (bool, error) { return phonePolicy(ctx, false) },
		Now:             time.Now,
	}
	phoneMessages := internalphone.MessageStore{DB: db, Now: time.Now}
	phoneCodes := internalphone.PhoneCodeService{
		Messages: phoneMessages,
		Accounts: internalphone.NewSQLRepository(db),
		Allow:    internalphone.PhoneCodePolicyFunc(func(ctx context.Context) (bool, error) { return phonePolicy(ctx, true) }),
		Now:      time.Now,
	}
	phoneIngestToken := strings.TrimSpace(os.Getenv("VROOLI_MAIL_PHONE_INGEST_TOKEN"))
	phoneWebhookURL := strings.TrimSpace(os.Getenv("VROOLI_MAIL_PHONE_WEBHOOK_URL"))
	// The reader runs on the phone's bridge node (the macOS machine whose
	// Messages database holds the phone's messages). Its node id is the phone
	// channel's one piece of bridge configuration; unset means the reader sync
	// fails closed with a clear message rather than guessing a node.
	phoneSync := internalphone.SyncService{
		Relay:    internalphone.NewBridgeRelay(),
		Accounts: internalphone.NewSQLRepository(db),
		Messages: phoneMessages,
		Statuses: internalphone.ReaderStatusStore{DB: db, Now: time.Now},
		NodeID:   strings.TrimSpace(os.Getenv("VROOLI_MAIL_PHONE_NODE_ID")),
		Now:      time.Now,
	}
	phoneModule := phoneH.Module(db, phoneAuthorizer, internalphone.BearerAuthorizer{Token: phoneIngestToken}, phoneCodes, phoneSync, phoneIngestToken != "", phoneWebhookURL)

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, scenarioName+"-api", "1.0.0"),
		capsH.Module(capabilities.NewRegistry()),
		accountsH.ModuleWithPolicy(db, bindingResolver, syncService, accountGrants, accounts.PrimarySenderVerifierFunc(func(ctx context.Context, bindingID string) (string, error) {
			profile, err := (gmail.Reader{Gateway: readGateway}).GetProfile(ctx, bindingID)
			return profile.EmailAddress, err
		})),
		draftsH.ModuleWithPolicy(db, bindingResolver, attachments, accountGrants, gmail.Reader{Gateway: readGateway}),
		messagesH.ModuleWithPolicy(db, bindingResolver, gmail.Reader{Gateway: readGateway}, modifyGateway, accountGrants),
		phoneModule,
		proposalsH.ModuleWithReplyWaits(proposalService, sendRecovery, sendExecutor, followUps, waits),
		notesH.Module(db, schedule.System(), log.Default()), // EXAMPLE-DOMAIN:notes
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	testRouting := devrouting.NewService(db, fileRoots)
	devrouting.RegisterWithFileRootsService(rootMux, db, fileRoots, testRouting)

	// EXAMPLE-DOMAIN:notes START
	// /measures is the measures-go serve substrate: the central measures
	// index (measures-health) harvests <prefix>/declarations and the
	// auto-execution path POSTs <prefix>/execute. The notes domain owns the
	// one reference measure (notes.count); a real multi-domain scenario
	// registers each domain's measures on one shared registry here.
	notesMeasures, err := deps.measuresHandler(db)
	if err != nil {
		return fmt.Errorf("measures registry: %w", err)
	}
	rootMux.Handle("/measures/", http.StripPrefix("/measures", notesMeasures))
	// EXAMPLE-DOMAIN:notes END

	rootMux.Handle("/", srv.Handler())
	authConfig, err := deps.authConfig(os.Getenv)
	if err != nil {
		return fmt.Errorf("authentication configuration failed: %w", err)
	}
	var sharedAuth *authn.Config
	if authConfig.Enabled() {
		sharedAuth = &authConfig
	}

	// Refuse test-mode requests unless the paired database and file lease is live.
	handler := testRouting.PinnedTestModeMiddleware(rootMux)
	handler = middleware.OwnerAgentPolicy(handler, policyStore, func(ctx context.Context) (string, error) {
		rows, err := db.QueryContext(ctx, `SELECT DISTINCT owner_subject FROM mail_account_bindings WHERE TRIM(owner_subject) <> '' ORDER BY owner_subject LIMIT 2`)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		var owners []string
		for rows.Next() {
			var owner string
			if err := rows.Scan(&owner); err != nil {
				return "", err
			}
			owners = append(owners, owner)
		}
		if err := rows.Err(); err != nil || len(owners) != 1 {
			return "", err
		}
		return strings.TrimSpace(owners[0]), nil
	}, time.Now)

	// This worker processes only the primary database's local evidence. A
	// test-mode request processes its own lease through its request context;
	// no captured test data is handed to this background context.
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		var workers sync.WaitGroup
		workers.Add(4)
		credential := credentialauthority.ServiceCredential(serviceprincipal.CredentialIdentity(accounts.BackgroundPrincipal, scenarioName), serviceprincipal.CredentialField)
		tokens := servicetoken.New(servicetoken.Config{Name: "Mail background", Credential: credential, Expect: servicetoken.ExpectIdentity(accounts.BackgroundPrincipal, "scenario-authenticator:vrooli-mail", "vrooli-mail:write")})
		verifier := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: "scenario-authenticator:vrooli-mail"})
		authority := accounts.BackgroundGrantManager{DB: db, Bindings: bindingResolver, Now: time.Now}
		principal := func(ctx context.Context) (identity.Principal, error) {
			token, err := tokens.Token(ctx)
			if err != nil {
				return identity.Principal{}, err
			}
			return verifier.Verify(ctx, token)
		}
		go func() {
			defer workers.Done()
			(replycapture.Worker{DB: db, Backfill: backfill, OnError: func(err error) { log.Printf("reply evidence worker deferred: %v", err) }}).Run(workerCtx)
		}()
		go func() {
			defer workers.Done()
			worker := mailbox.BackgroundWorker{DB: db.Primary(), Service: *syncService, Authority: authority, Now: time.Now, Interval: 15 * time.Second, Principal: principal, OnError: func(err error) { log.Printf("background sync deferred: %v", err) }}
			worker.Run(workerCtx)
		}()
		go func() {
			defer workers.Done()
			worker := replycapture.NoticeWorker{DB: db.Primary(), Processor: notifier, Authority: authority, Now: time.Now, Principal: principal, OnError: func(err error) { log.Printf("background reply notice deferred: %v", err) }}
			worker.Run(workerCtx)
		}()
		go func() {
			defer workers.Done()
			// The optional phone reader sync keeps the phone channel current so a
			// texted verification code arrives without a caller. It is off unless
			// the operator sets VROOLI_MAIL_PHONE_SYNC_INTERVAL.
			loop, enabled := phoneReaderSyncLoop(phoneSync, func(ctx context.Context) (bool, error) { return phonePolicy(ctx, false) })
			if !enabled {
				return
			}
			loop.Run(workerCtx)
		}()
		workers.Wait()
	}()
	var stopOnce sync.Once
	stopWorker := func() { stopOnce.Do(func() { cancelWorker(); <-workerDone }) }
	defer stopWorker()

	if err := deps.runServer(apiserver.Config{
		Handler:        handler,
		Authentication: sharedAuth,
		Cleanup: func(ctx context.Context) error {
			serverCleanupCalled = true
			stopWorker()
			return db.Close()
		},
	}); err != nil {
		return fmt.Errorf("server error: %w", err)
	}
	return nil
}
