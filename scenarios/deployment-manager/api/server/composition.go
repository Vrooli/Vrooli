package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"

	"deployment-manager/bundles"
	"deployment-manager/codesigning"
	"deployment-manager/deployments"
	"deployment-manager/handlers/agent"
	"deployment-manager/handlers/builds"
	businesshandler "deployment-manager/handlers/business"
	evidencehandler "deployment-manager/handlers/evidence"
	listinghandler "deployment-manager/handlers/listing"
	officehandler "deployment-manager/handlers/office"
	profileshandler "deployment-manager/handlers/profiles"
	readinesshandler "deployment-manager/handlers/readiness"
	shopperhandler "deployment-manager/handlers/shopper"
	shophandler "deployment-manager/handlers/shops"
	storepackagehandler "deployment-manager/handlers/storepackage"
	"deployment-manager/health"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/business"
	internalEvidence "deployment-manager/internal/evidence"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/office"
	internalReadiness "deployment-manager/internal/readiness"
	internalReleaseDecision "deployment-manager/internal/releasedecision"
	"deployment-manager/internal/repairtask"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	transport "deployment-manager/internal/transport"
	"deployment-manager/migrationtasks"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	"deployment-manager/secrets"
	"deployment-manager/sourcebuild"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/operatordecision"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	evidenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence/evidencev1connect"
	profilesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/profiles/profilesv1connect"
	readinessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness/readinessv1connect"
	_ "modernc.org/sqlite"
)

// New initializes configuration, database, and routes.
func New() (*Server, error) {
	cfg := &RuntimeConfig{
		Port: RequireEnv("API_PORT"),
	}
	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("configure authentication: %w", err)
	}
	authConfig = authConfig.WithScenarioAuthenticator("deployment-manager").WithManagedCloudflare("deployment-manager")
	fileRoots, err := newFileRoots()
	if err != nil {
		return nil, fmt.Errorf("failed to configure file roots: %w", err)
	}

	routedDB, err := openReleaseDatabase()
	if err != nil {
		return nil, err
	}
	// Create repositories through the RoutedDB seam.
	profilesRepo := profiles.NewSQLRepository(routedDB)

	// Signing is owned by scenario-to-desktop. deployment-manager retains only
	// the proxy repository seam and never persists signing material locally.
	signingRepo := codesigning.NewProxyRepository(profilesRepo)

	// Create domain handlers
	logFn := func(msg string, fields map[string]interface{}) {
		LogStructured(msg, fields)
	}

	// Create approvals repository and ensure schema
	approvalsRepo := deployments.NewSQLApprovalsRepository(routedDB)

	approvalsHandler := deployments.NewApprovalsHandler(approvalsRepo, logFn).WithActorResolver(approvalActor)

	// Create published versions repository and ensure schema
	publishedVersionsRepo := deployments.NewSQLPublishedVersionsRepository(routedDB)

	// LPBS release-config repository (1:1 child of profiles).
	lpbsConfigRepo := profiles.NewSQLLPBSReleaseConfigRepository(routedDB)

	// Releases repository (canonical release records + per-platform rows).
	releasesRepo := releases.NewSQLRepository(routedDB)

	// Evidence is a reference ledger owned by deployment-manager. Producers
	// retain their bytes; this service stores only target verdicts and references.
	evidenceRepo := internalEvidence.NewSQLRepository(routedDB, "sqlite")
	readinessRepo := internalReadiness.NewSQLRepository(routedDB, "sqlite")
	approvalsRepo.WithEvidenceRepository(evidenceRepo).WithCandidateLookup(func(ctx context.Context, profileID, commit string) (*releases.CandidateRecord, error) {
		review, err := readinessRepo.LatestForCommit(ctx, profileID, commit)
		if err != nil {
			return nil, err
		}
		if review.Identity.CandidateID == "" {
			return nil, nil
		}
		return reviewCandidate(ctx, releasesRepo, review.Identity)
	})
	evidenceDomainHandler := evidencehandler.NewConnectHandler(evidenceRepo).WithCoverage(approvalsRepo.ReviewCoverage).WithAuthorization(func(ctx context.Context) error {
		return authz.RequireReadinessEvidence(ctx)
	}).WithTargetAuthorization(func(ctx context.Context, target *commonv1.EvidenceTarget) error {
		return authz.RequireEvidenceForRamp(ctx, target.GetRamp())
	}).WithReadAuthorization(func(ctx context.Context) error {
		return authz.RequireRead(ctx)
	})
	evidencePath, evidenceHandler := evidenceconnect.NewEvidenceServiceHandler(evidenceDomainHandler)
	profilesConnectHandlerDomain := profileshandler.NewConnectHandler(profilesRepo).WithAuthorization(func(ctx context.Context) error {
		return authz.RequireWrite(ctx)
	}).WithReadAuthorization(func(ctx context.Context) error {
		return authz.RequireRead(ctx)
	})
	profilesConnectPath, profilesConnectHandler := profilesconnect.NewProfilesServiceHandler(profilesConnectHandlerDomain)

	cloudClient, cloudUpdatePreview, cloudCandidates, cloudInventory, cloudCandidateBuild := cloudHandlers(logFn)
	cloudInventory.StagingOrders = releasesRepo.StagingOrders
	cloudDeployments := deployments.NewCloudDeploymentsHandler(cloudInventory, func(r *http.Request) error { return authz.RequireRead(r.Context()) })
	// The LPBS destination may start after deployment-manager, so resolve the
	// owner lazily. A failed discovery is retried on the next release request
	// instead of disabling publication for the process lifetime.
	lpbsClient := deployments.NewLazyLPBSReleaseClient(deployments.LPBSClientConfig{Log: logFn})

	srv := &Server{
		Config:        cfg,
		DB:            routedDB.Primary(),
		RoutedDB:      routedDB,
		Router:        mux.NewRouter(),
		Logger:        NewProcessLogger(),
		ProfilesRepo:  profilesRepo,
		SigningRepo:   signingRepo,
		HealthHandler: health.NewHandler(routedDB),
		BundlesHandler: bundles.NewHandlerWithSigning(secrets.NewClient(), profilesRepo, signingRepo, logFn).WithProductionReleaseExportAuthorization(func(ctx context.Context) error {
			return authz.RequireProductionReleasePreparation(ctx)
		}),
		ApprovalsHandler:           approvalsHandler,
		PublishedVersionsHandler:   deployments.NewPublishedVersionsHandler(publishedVersionsRepo, logFn),
		CloudCandidatesHandler:     cloudCandidates,
		CloudDeploymentsHandler:    cloudDeployments,
		CloudCandidateBuildHandler: cloudCandidateBuild,
		LPBSConfigHandler:          profiles.NewLPBSConfigHandler(profilesRepo, lpbsConfigRepo, logFn),
		MigrationTasksHandler:      migrationtasks.NewHandler(logFn),
		EvidencePath:               evidencePath,
		EvidenceHandler:            evidenceHandler,
		ProfilesConnectPath:        profilesConnectPath,
		ProfilesConnectHandler:     profilesConnectHandler,
		LPBSConfigRepo:             lpbsConfigRepo,
		ReleasesRepo:               releasesRepo,
		ReadinessRepo:              readinessRepo,
		Orchestrator: deployments.NewOrchestratorFull(
			profilesRepo, approvalsRepo, publishedVersionsRepo,
			releasesRepo, lpbsConfigRepo, cloudClient, lpbsClient, logFn,
		),
	}
	srv.SourceBuildHandler = sourcebuild.NewHandler(
		sourcebuild.NewService(sourcebuild.Config{
			StateDir:        sourceBuildStateDir(),
			LocalRoots:      sourcebuild.LocalRootsFromEnv(),
			Isolation:           sourcebuild.NewWorkspaceSandboxIsolation(),
			PublisherAnchorPath: sourcebuild.PublisherAnchorFromEnv(),
			Authorize: func(ctx context.Context, _ sourcebuild.Request) error {
				return authz.RequireWrite(ctx)
			},
		}),
		func(ctx context.Context) error { return authz.RequireWrite(ctx) },
	)
	androidRamp := deployments.NewHTTPAndroidRamp()
	srv.AndroidValidationHandler = deployments.NewAndroidValidationHandler(profilesRepo, androidRamp, authz.RequireWrite, authz.RequireRead)
	goalClient := readiness.NewGoalClient()
	readinessPolicy := readiness.DefaultChecklist()
	policyDigest, err := readiness.PolicyDigest(readinessPolicy)
	if err != nil {
		return nil, fmt.Errorf("digest readiness policy: %w", err)
	}
	recoveryExecutor, _ := interface{}(srv.Orchestrator).(releases.RecoveryExecutor)
	candidatePolicy := candidatePreparationPolicy{profiles: profilesRepo, signing: signingRepo, targets: approvalsRepo, checklist: readinessPolicy}
	validateCandidate := candidatePolicy.Validate
	qualificationClient := deployments.NewTestGenieEvidenceClient()
	packageQualification := desktopQualificationProducer{reviews: readinessRepo, candidates: releasesRepo, intents: releasesRepo, validateIntent: validateCandidate, reader: qualificationClient}
	rampResolver := rampEvidenceResolver{repository: evidenceRepo, targets: approvalsRepo, candidates: releasesRepo, intents: releasesRepo}
	rampCoverage := readiness.RampEvidenceProducer{Resolver: rampResolver}
	desktopProof, err := deployments.NewDesktopPackagerClient(logFn)
	if err != nil {
		return nil, fmt.Errorf("configure desktop validation readback: %w", err)
	}
	delivery := desktopDeliveryProducer{resolver: rampResolver, reviews: readinessRepo, history: releasesRepo, reader: desktopProof}
	srv.ReadinessPreparer = &readiness.Preparer{
		Policy: readinessPolicy, Repository: readinessRepo,
		Scope: candidateScopeResolver{candidates: releasesRepo, intents: releasesRepo, validateIntent: validateCandidate},
		Producers: map[string]readiness.EvidenceProducer{
			"deployment-manager.policy.update":             readiness.PolicyProducer{Policy: readinessPolicy},
			"deployment-manager.artifacts.provenance":      readiness.CandidateProvenanceProducer{Resolver: candidateProvenanceResolver{repository: releasesRepo}, ExpectedPolicyDigest: policyDigest},
			deliveryramp.DesktopQualificationBinding:       packageQualification,
			"test-genie.lpbs.journey-qualification":        packageQualification,
			"test-genie.web-console.desktop-qualification": packageQualification,
			readiness.RampCoverageBinding:                  rampCoverage,
			readiness.DesktopDeliveryBinding:               delivery,
			"deployment-manager.assets.readiness":          readiness.PlatformAssetsProducer{Resolver: candidateProvenanceResolver{repository: releasesRepo}},
			"deployment-manager.recovery.preflight":        readiness.RecoveryProducer{Resolver: recoveryReadinessResolver{executor: recoveryExecutor, authorizationConfigured: true}},
			// These bindings are explicit owner seams. Keeping them in the producer
			// map prevents Prepare from reading a stale persisted observation and
			// presenting it as current Deployment Manager execution.
			"deployment-manager.compatibility.compare":   readiness.UnavailableProducer{Binding: "deployment-manager.compatibility.compare", Reason: "predecessor compatibility comparison owner is not configured"},
			"deployment-manager.observability.readiness": readiness.ObservabilityProducer{Resolver: cloudObservabilityResolver{repository: releasesRepo, client: cloudClient}},
			"deployment-manager.operations.readiness":    readiness.OperationsOwnershipProducer{Resolver: candidateProvenanceResolver{repository: releasesRepo}},
			existingCloudUpdatePreviewBinding:            existingCloudUpdatePreviewProducer{identities: releasesRepo, intents: releasesRepo, client: cloudUpdatePreview},
		},
		Goals: goalClient, Predecessor: readinessPredecessorResolver{releases: releasesRepo, reviews: readinessRepo},
	}
	lookupReview := readinessLookup(readinessRepo, releasesRepo, readinessPolicy, srv.ReadinessPreparer.Producers)
	approvalsRepo.WithCurrentReview(func(ctx context.Context, profileID, commit string) (*releases.ReadinessApproval, error) {
		review, err := readinessRepo.LatestForCommit(ctx, profileID, commit)
		if err != nil || review == nil {
			return nil, err
		}
		return lookupReview(ctx, review.Key)
	})
	compute := newCloudComputeLifecycle()

	srv.ReleasesHandler = releases.NewHandler(
		releasesRepo, lpbsConfigRepo, releasesVerifierAdapter{inner: lpbsClient}, srv.Orchestrator, logFn,
	).WithAuthorization(func(ctx context.Context) error {
		return authz.RequireReleaseDecision(ctx)
	}).WithExecutionAuthorization(func(ctx context.Context) error {
		return authz.RequireWrite(ctx)
	}).WithRecoveryAuthorization(func(ctx context.Context) error {
		return authz.RequireDestructive(ctx)

	}).WithActorResolver(writeActor).WithCloudComputeAdmissionVerifier(compute).WithCloudComputeAcquirer(compute).WithCloudComputeEnroller(compute).WithCloudComputeReleaser(compute).WithCloudLeaseRenewer(compute).WithReadAuthorization(func(ctx context.Context) error {
		return authz.RequireRead(ctx)
	}).WithAlertPublisher(eventbus.NewDiscoveredClient(context.Background())).WithSigningExpiryLookup(signingExpiryLookup{repo: signingRepo}).WithDurableOperations(true).WithRecoveryExecutor(srv.Orchestrator).WithReadinessLookup(lookupReview).WithReadinessPromoter(readinessRepo.MarkPromoted)
	srv.ReleasesHandler.WithIdentityRepository(releasesRepo).WithCloudQualification(qualificationClient).WithClosureEvidenceLookup(closureEvidenceLookup(readinessRepo))

	srv.ReleasesHandler.WithOperationProfileVisibility(profileVisibility(profilesRepo))
	candidateMaterializer, err := deployments.NewDesktopCandidateArtifactMaterializer()
	if err != nil {
		return nil, fmt.Errorf("configure scenario-to-desktop candidate materializer: %w", err)
	}
	connectTransport := transport.NewHandler(
		srv.Orchestrator,
		srv.MigrationTasksHandler.Report, srv.MigrationTasksHandler.Status,
		srv.ApprovalsHandler, srv.LPBSConfigHandler.Get, srv.LPBSConfigHandler.Upsert,
		srv.ReleasesHandler.ListByProfile, srv.ReleasesHandler.Get, srv.ReleasesHandler.Verify, srv.ReleasesHandler.Start,
	).WithReleaseDossierHandler(srv.ReleasesHandler.Dossier).WithReleaseOperationHandler(srv.ReleasesHandler.GetOperation).WithReleaseOperationIndexHandler(srv.ReleasesHandler.ListOperationsByProfile).WithReleaseOperationResumeHandler(srv.ReleasesHandler.ResumeCloudOperation).WithCheckStagingOrderHandler(srv.ReleasesHandler.CheckStagingOrder).WithStagingTargetResolver(srv.ReleasesHandler).WithReleaseOperationVerificationResumeHandler(srv.ReleasesHandler.ResumeCloudVerification).WithReleaseOperationClosureHandler(srv.ReleasesHandler.CloseUnapprovedCloudRelease).WithReleaseOperationTeardownHandler(srv.ReleasesHandler.RequestCloudTeardown).WithReleaseOperationLeaseRenewalHandler(srv.ReleasesHandler.RequestCloudLeaseRenewal).WithReleaseOperationRecoveryReconcileHandler(srv.ReleasesHandler.ReconcileCloudRecoveryOperation).WithReleaseReconcileHandler(srv.ReleasesHandler.Reconcile).WithReleaseRecoverHandler(srv.ReleasesHandler.Recover).WithAuthorization(func(ctx context.Context) error {
		return authz.RequireWrite(ctx)
	}).WithClientUpdateReceiptAuthorization(func(ctx context.Context) error {
		return authz.RequireClientUpdateReceipt(ctx)
	}).WithReleasePreparationAuthorization(func(ctx context.Context) error {
		return authz.RequireProductionReleasePreparation(ctx)
	}).WithReadAuthorization(func(ctx context.Context) error {
		return authz.RequireRead(ctx)
	}).WithReleaseIdentityRepository(releasesRepo).WithCloudInventory(cloudInventory).WithCandidateArtifactMaterializer(candidateMaterializer).WithCandidatePreparationContext(candidatePolicy.Resolve).WithCandidateIntentAuthorization(authorizeCandidateIntent).WithCandidateIntentValidator(validateCandidate).WithCandidateQualificationClient(qualificationClient)
	srv.ConnectRoutes = transport.Routes(connectTransport)
	readinessDomainHandler := readinesshandler.NewConnectHandler(srv.ReadinessPreparer, readinessRepo, goalClient).WithEvidenceBindingAuthorization(func(ctx context.Context, binding string) error {
		return authz.RequireReadinessEvidenceForBinding(ctx, binding)
	})
	readinessPath, readinessHandler := readinessconnect.NewReadinessServiceHandler(readinessDomainHandler)
	srv.ConnectRoutes = append(srv.ConnectRoutes, transport.Route{Path: readinessPath, Handler: readinessHandler})

	setup := srv.configureDecisions(readinessDomainHandler, approvalsRepo)
	if err := srv.registerStreet(setup, shophandler.Website{Auth: authConfig, Profiles: profilesRepo, DesktopTarget: candidatePolicy.DesktopCandidate, Config: lpbsConfigRepo, Reviews: readinessRepo, Releases: releasesRepo, Operations: srv.ReleasesHandler, Client: lpbsClient}); err != nil {
		return nil, err
	}
	srv.setupRoutes()
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, routedDB, fileRoots)
	rootMux.Handle("/", srv.Router)
	srv.Handler = authn.Middleware(authConfig)(deployments.WithCloudCaller(apihttp.TestModeMiddleware(SecurityHeadersMiddleware(rootMux))))
	if err := srv.ReleasesHandler.ResumeOperations(context.Background()); err != nil {
		_ = routedDB.Close()
		return nil, fmt.Errorf("resume release operations: %w", err)
	}
	return srv, nil
}

func openReleaseDatabase() (*database.RoutedDB, error) {
	// Connect to this scenario's own database. The path derives from the
	// scenario slug rather than from the environment, and the seam creates the
	// parent directory, so no pre-flight mkdir is needed here.
	routedDB, err := database.Open(context.Background(), database.Config{
		Driver:   database.DriverSQLite,
		Scenario: "deployment-manager",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	if err := modules.Initialize(context.Background(), routedDB.Primary()); err != nil {
		_ = routedDB.Close()
		return nil, err
	}
	return routedDB, nil
}

func approvalActor(ctx context.Context) (string, error) {
	if err := authz.RequireReleaseDecision(ctx); err != nil {
		return "", err
	}

	return writeActor(ctx)
}

func writeActor(ctx context.Context) (string, error) {
	principal, err := authn.RequireCapability(ctx, authz.WriteCapability)
	if err != nil {
		return "", err
	}
	return principal.Subject, nil
}

func cloudHandlers(logFn func(string, map[string]any)) (deployments.CloudHealthClient, cloudUpdatePreviewClient, *deployments.CloudCandidatesHandler, deployments.CloudInventory, *deployments.CloudCandidateBuildHandler) {
	// Best-effort inter-scenario clients; the orchestrator skips the matching
	// step if a client is nil, and logs a warning on construction failure.
	var cloudClient deployments.CloudHealthClient
	if c, err := deployments.NewHTTPCloudHealthClient(logFn); err == nil {
		cloudClient = c
	} else {
		LogStructured("cloud health client unavailable", map[string]interface{}{"error": err.Error()})
	}
	var cloudUpdatePreview cloudUpdatePreviewClient
	if previewClient, ok := cloudClient.(cloudUpdatePreviewClient); ok {
		cloudUpdatePreview = previewClient
	}
	var cloudCandidates *deployments.CloudCandidatesHandler
	if reader, ok := cloudClient.(deployments.CloudImmutableCandidateReader); ok {
		cloudCandidates = deployments.NewCloudCandidatesHandler(reader, func(r *http.Request) error { return authz.RequireRead(r.Context()) })
	}
	reader, _ := cloudClient.(deployments.CloudDeploymentReader)
	var cloudCandidateBuild *deployments.CloudCandidateBuildHandler
	if builder, ok := cloudClient.(deployments.CloudImmutableCandidateBuilder); ok {
		cloudCandidateBuild = deployments.NewCloudCandidateBuildHandler(builder, func(r *http.Request) error { return authz.RequireWrite(r.Context()) })
	}

	return cloudClient, cloudUpdatePreview, cloudCandidates, deployments.CloudInventory{Reader: reader}, cloudCandidateBuild
}

func readinessLookup(readinessRepo *internalReadiness.SQLRepository, releasesRepo *releases.SQLRepository, readinessPolicy readiness.Checklist, coverage map[string]readiness.EvidenceProducer) func(context.Context, string) (*releases.ReadinessApproval, error) {
	return func(ctx context.Context, key string) (*releases.ReadinessApproval, error) {
		review, err := readinessRepo.Get(ctx, key)
		if err != nil {
			return nil, err
		}
		evidence, findings, err := readinessRepo.ListEvaluation(ctx, key)
		if err != nil {
			return nil, err
		}
		var resolver readiness.PredecessorResolver
		if releasesRepo != nil {
			resolver = readinessPredecessorResolver{releases: releasesRepo, reviews: readinessRepo}
		}
		checks, err := readiness.LoadApprovalChecks(ctx, readinessRepo, *review, evidence, resolver, time.Now().UTC(), readinessPolicy, coverage)
		if err != nil {
			return nil, err
		}
		if err := checks.Validate(readinessPolicy, *review, evidence); err != nil {
			return nil, err
		}
		evidenceDigest, err := readiness.EvidenceSetDigest(evidence, findings)
		if err != nil {
			return nil, err
		}
		policyDigest, err := readiness.PolicyDigest(readinessPolicy)
		if err != nil {
			return nil, err
		}
		cloudUpdatePreview, err := cloudUpdatePreviewFromEvidence(ctx, releasesRepo, review.Identity, evidence)
		if err != nil {
			return nil, err
		}
		approval := reviewEvidenceRecord(review, evidenceDigest)
		approval.PolicyDigest, approval.CloudUpdatePreview = policyDigest, cloudUpdatePreview
		return approval, nil

	}
}

// A human may decline publication when updated evidence invalidates a
// review. The digest can still be compared when the promotion gate rejects
// the new evaluation, including a changed predecessor in the latest preview.
func closureEvidenceLookup(repo *internalReadiness.SQLRepository) func(context.Context, string) (*releases.ReadinessApproval, error) {
	return func(ctx context.Context, key string) (*releases.ReadinessApproval, error) {
		review, err := repo.Get(ctx, key)
		if err != nil {
			return nil, err
		}
		evidence, findings, err := repo.ListEvaluation(ctx, key)
		if err != nil {
			return nil, err
		}
		if len(evidence) == 0 {
			return nil, errors.New("review has no retained evaluation")
		}
		digest, err := readiness.EvidenceSetDigest(evidence, findings)
		if err != nil {
			return nil, err
		}
		return reviewEvidenceRecord(review, digest), nil
	}
}

func reviewEvidenceRecord(review *readiness.Review, evidenceDigest string) *releases.ReadinessApproval {
	return &releases.ReadinessApproval{Key: review.Key, Scenario: review.Identity.Scenario, ProfileID: review.Identity.ProfileID, CandidateCommit: review.Identity.CandidateCommit, ArtifactDigest: review.Identity.ArtifactDigest, CandidateID: review.Identity.CandidateID, DestinationRevisionID: review.Identity.DestinationRevisionID, AuthorizationEpoch: review.Identity.AuthorizationEpoch, EvidenceSetDigest: evidenceDigest, Targets: review.Identity.Targets, Channel: review.Identity.Channel, PolicyVersion: review.Identity.PolicyVersion, Status: string(review.Status), ApprovedAt: review.ApprovedAt}
}

func profileVisibility(profilesRepo profiles.Repository) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, profileID string) (bool, error) {
		profile, err := profilesRepo.Get(ctx, profileID)
		if err != nil {
			return false, err
		}
		return profile != nil && profile.ID == profileID, nil

	}
}

func authorizeCandidateIntent(ctx context.Context) error {
	if err := authz.RequireProductionReleasePreparation(ctx); err == nil {
		return nil
	}
	return authz.RequireWrite(ctx)
}

func (srv *Server) configureDecisions(readinessDomainHandler *readinesshandler.ConnectHandler, approvalsRepo *deployments.SQLApprovalsRepository) *agent.Setup {
	routedDB, readinessRepo, logFn := srv.RoutedDB, srv.ReadinessRepo, LogStructured
	// Ask, don't block: an agent asking to ship a release with no approved
	// readiness review raises an operator decision through the shared
	// operatordecision rail instead of a hard-refuse. The pending-ask store makes
	// the raise idempotent and flood-capped; the resolution webhook re-validates
	// the durable review and records the approval under the verified human.
	decisionStore := internalReleaseDecision.NewSQLStore(routedDB)
	decisionRaiser := operatordecision.Raiser{
		Source:         readinesshandler.ReleaseDecisionSource,
		Kind:           readinesshandler.ReleaseDecisionKind,
		Store:          decisionStore,
		Publisher:      eventbus.NewDiscoveredClient(context.Background()),
		Clock:          systemDecisionClock{},
		MaxOutstanding: 3,
		Window:         24 * time.Hour,
	}
	srv.ReleasesHandler.WithReleaseDecisionRaiser(internalReleaseDecision.KeyedRaiser{Inner: decisionRaiser, Store: decisionStore}).WithReleaseGateLookup(releaseGateLookup(approvalsRepo))
	srv.releaseDecisionReconciler = &internalReleaseDecision.Reconciler{
		Store:     decisionStore,
		Withdrawn: decisionRaiser,
		Review: func(ctx context.Context, key string) (internalReleaseDecision.ReviewVerdict, error) {
			review, err := readinessRepo.Get(ctx, key)
			if err != nil {
				return internalReleaseDecision.ReviewUnknown, err
			}
			switch {
			case review == nil:
				return internalReleaseDecision.ReviewUnknown, nil
			case review.Status == readiness.ReviewApproved || review.Status == readiness.ReviewPromoted:
				return internalReleaseDecision.ReviewApproved, nil
			case review.Status == readiness.ReviewSuperseded:
				return internalReleaseDecision.ReviewSuperseded, nil
			}
			return internalReleaseDecision.ReviewOpen, nil
		},
	}
	releaseDecisionResolver := readinesshandler.NewReleaseDecisionResolver(readinessDomainHandler, decisionStore, approvalsRepo, logFn)
	// The resolution webhook verifies an HMAC signature before any effect runs, so
	// it is only safe to mount with a non-empty shared secret. Prefer the explicit
	// env override; otherwise resolve (or mint) the shared vrooli-events secret
	// through the credential authority — the SAME value the sender signs with.
	webhookSecret, secretErr := resolveEventsWebhookSecret()
	if !shouldMountDecisionWebhook(webhookSecret, secretErr) {
		fields := map[string]interface{}{}
		if secretErr != nil {
			fields["error"] = secretErr.Error()
		}
		logFn("release decision webhook secret unavailable; webhook not mounted and answered releases will not be delivered", fields)
	} else {
		setup := agent.NewSetup(decisionStore, decisionRaiser.Publisher)
		srv.DecisionWebhookHandler = readinesshandler.DecisionResolvedWebhook(webhookSecret, releaseDecisionResolver, setup)
		// Deliveries only reach the webhook when a vrooli-events subscription routes
		// notification-hub ask resolutions to it. Start owns its bounded periodic
		// reconciler so an Events restart can recover without restarting this server.
		if port := strings.TrimSpace(os.Getenv("API_PORT")); port != "" {
			srv.decisionSubscriptionTarget = "http://127.0.0.1:" + port + readinesshandler.DecisionEventWebhookPath
		}
		return setup
	}
	return agent.NewSetup(decisionStore, nil)
}

func (srv *Server) registerStreet(setup *agent.Setup, website shophandler.Website) error {
	routedDB, profilesRepo := srv.RoutedDB, website.Profiles
	catalog, err := ramp.Shops()
	if err != nil {
		return fmt.Errorf("shop catalog: %w", err)
	}
	ledger := shops.Ledger{DB: routedDB}
	listings := listing.New(routedDB)
	officeService := office.New(routedDB, catalog)
	street := streetRoutes(srv.Router)
	runs := builds.NewHandler(website.Auth).WithPermission(func(ctx context.Context, action string) error { return officeService.Permit(ctx, action) })
	registerDeploymentRoutes(street, routedDB, website.Auth, runs, setup)
	officehandler.Register(street, officeService)
	walks := shopper.New(routedDB, nil).WithListingRefresh(func(ctx context.Context, result *ramp.JourneyResult, frames []ramp.ListingFrame) (int, error) {
		if err := officeService.Permit(ctx, "pictures"); err != nil {
			return 0, err
		}
		return listings.Refresh(ctx, result, frames)
	})

	website.Office, website.Listings, website.Shopper, website.Ledger = officeService, listings, walks, ledger
	srv.Orchestrator.WithWebsiteGate(website.Gate)
	srv.Orchestrator.WithTrialLedger(ledger)
	srv.Orchestrator.WithBuildPermission(func(ctx context.Context) error {
		if authz.RequireReleaseDecision(ctx) == nil {
			return nil
		}
		return officeService.Permit(ctx, "pack")
	})
	listinghandler.New(listings).WithWalks(walks).WithPermissions(officeService.Permit).RegisterRoutes(street)
	shopperhandler.New(walks, listings).WithRepairs(repairtask.Create).RegisterRoutes(street)
	storepackagehandler.New(routedDB).WithOffice(officeService).WithLinuxSigning(srv.SigningRepo).RegisterRoutes(street)
	businesshandler.Handler{Inbox: business.NewInbox(routedDB, catalog, walks.SupportWalks)}.RegisterRoutes(street)
	destination := shophandler.Destination{Profiles: profilesRepo, Ledger: ledger}
	(&shophandler.Handler{Office: officeService, Ledger: ledger, Listings: listings, Catalog: catalog, Adapters: map[string]ramp.ShopAdapter{"website": website, "linux": website, "chrome": destination, "vrooli": destination, "dir": destination}}).RegisterRoutes(street)

	return nil
}
