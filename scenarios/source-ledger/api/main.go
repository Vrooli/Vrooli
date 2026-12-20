package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"source-ledger/internal/access"
	"source-ledger/internal/capabilities"
	"source-ledger/internal/classification"
	"source-ledger/internal/facets"
	"source-ledger/internal/files"
	"source-ledger/internal/inference"
	"source-ledger/internal/journal"
	"source-ledger/internal/ledgerdb"
	"source-ledger/internal/policy"
	internalrecall "source-ledger/internal/recall"
	"source-ledger/internal/server"
	"source-ledger/internal/sourcepolicy"
	vectorstore "source-ledger/internal/vector"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/researchhome"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	searchregister "github.com/vrooli/searchregister-go"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing/routing_v1connect"

	capsH "source-ledger/handlers/capabilities"
	facetsH "source-ledger/handlers/facets"
	filesH "source-ledger/handlers/files"
	forestH "source-ledger/handlers/forest"
	healthH "source-ledger/handlers/health"
	journalH "source-ledger/handlers/journal"
	publicationsH "source-ledger/handlers/publications"
	recallH "source-ledger/handlers/recall"
	rulesH "source-ledger/handlers/rules"
	scopesH "source-ledger/handlers/scopes"
	vectorH "source-ledger/handlers/vectorgenerations"
)

func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("source-ledger")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve source-ledger storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "source-ledger"}) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := ledgerdb.Open(ctx, ledgerdb.LedgerConfig())
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}

	if err := initializeLedgerSchema(ctx, db.Primary()); err != nil {
		log.Fatalf("ledger schema initialization failed: %v", err)
	}
	generationServing, err := vectorstore.NewSQLiteGenerationServing(db.Reader())
	if err != nil {
		log.Fatalf("Source Ledger generation serving configuration failed: %v", err)
	}
	generationRuntime, err := vectorstore.NewDefaultTrustedSourceLedgerOllamaRuntime(db.Primary())
	if err != nil {
		log.Fatalf("Source Ledger exact-recipe embedding configuration failed: %v", err)
	}
	diskAdmission := vectorstore.UnavailableGenerationDiskAdmission{Reason: "approved packages/capacity dependency is not installed while host disk admission is below the 120 GiB floor"}
	generationBackend, err := vectorstore.NewSQLiteGenerationBackend(db.Primary(), generationRuntime, generationRuntime, diskAdmission, vectorstore.SQLiteGenerationPeakEstimate{}, vectorstore.SQLiteGenerationOptions{})
	if err != nil {
		log.Fatalf("Source Ledger generation lifecycle configuration failed: %v", err)
	}
	log.Printf("Source Ledger vector-generation mutations are fail-closed until the governed shared-capacity disk-job adapter is available")
	facetService := facets.NewService(facets.NewSQLiteRepository(db))
	if err := facetService.Seed(ctx); err != nil {
		log.Fatalf("seed facet definitions: %v", err)
	}
	if err := facetService.SeedExamples(ctx); err != nil {
		log.Fatalf("seed facet examples: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)

	policyConfig, err := policy.LoadDefaults(policy.DefaultPolicyPath())
	if err != nil {
		log.Fatalf("source-ledger policy configuration failed: %v", err)
	}
	configureLeasedLedger(db, policyConfig)
	registry := policy.NewRegistry(db, policyConfig)
	if err := registry.Ensure(ctx, policyConfig); err != nil {
		log.Fatalf("scope registry initialization failed: %v", err)
	}
	repoRoot, err := repocontract.FindRepoRootFromEnvOrCWD()
	if err != nil {
		log.Fatalf("resolve repository root for search federation: %v", err)
	}
	categories, err := classification.LoadCatalog(filepath.Join(repoRoot, "scenarios", "source-ledger", ".vrooli", "memory-categories.json"))
	if err != nil {
		log.Fatalf("memory categories configuration failed: %v", err)
	}
	searchJSONPath := filepath.Join(repoRoot, "scenarios", "source-ledger", ".vrooli", "search.json")
	go searchregister.Register(ctx, searchregister.Config{
		ScenarioID:     "source-ledger",
		SearchFilePath: searchJSONPath,
		Logger:         log.Default(),
	})
	resolver := policy.NewRequestResolver(registry, func(ctx context.Context) ([]policy.Facet, error) {
		definitions, err := facetService.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]policy.Facet, 0, len(definitions))
		for _, definition := range definitions {
			out = append(out, policy.Facet{ID: definition.ID, Label: definition.Label, Guidance: definition.ClassificationGuidance, Examples: definition.ClassificationExamples})
		}
		return out, nil
	})
	definitions, err := facetService.List(ctx)
	if err != nil {
		log.Fatalf("list facet policies: %v", err)
	}
	facetBudgets := make(map[string]int, len(definitions))
	for _, definition := range definitions {
		facetBudgets[definition.ID] = definition.ResidentBudget
	}
	recallConfig := internalrecall.Config{FrontierTarget: policyConfig.FrontierTarget, WakeBudget: policyConfig.WakeBudget, WakeBudgetChars: policyConfig.WakeBudgetChars, MaxEntryLines: policyConfig.MaxEntryLines, MaxEntryChars: policyConfig.MaxEntryChars, FacetBudgets: facetBudgets}
	gatewayHTTP := inference.DiscoveredHTTP{
		Client: http.DefaultClient,
		Resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway")
		},
	}
	gatewayClient := inference.NewGatewayClient(routingconnect.NewRoutingServiceClient(gatewayHTTP, inference.GatewayPlaceholder), func(ctx context.Context) ([]inference.VocabularyEntry, error) {
		definitions, err := resolver.Vocabulary(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]inference.VocabularyEntry, 0, len(definitions))
		for _, definition := range definitions {
			out = append(out, inference.VocabularyEntry{ID: definition.ID, Label: definition.Label, Guidance: definition.Guidance, Examples: definition.Examples})
		}
		return out, nil
	})
	gatewayClient.WithSummaryMaxOutputTokens(policyConfig.SummaryMaxOutputTokens)
	forestService := forestH.NewService(db, gatewayClient, recallConfig.FrontierTarget, registry, generationServing)
	gatewayInference := inferenceconnect.NewInferenceServiceClient(gatewayHTTP, inference.GatewayPlaceholder)
	gatewayClient.WithBatchEmbedding(gatewayInference)
	classifier := classification.NewService(classification.NewSQLiteRepository(db), gatewayInference, categories)
	fileEncoder, err := inference.NewFileEmbedder(gatewayClient)
	if err != nil {
		log.Fatalf("file corpus embedding recipe: %v", err)
	}
	fileService, indexDB, err := openFileCorpus(ctx, fileEncoder)
	if err != nil {
		log.Fatalf("file corpus index: %v", err)
	}
	journalService := journal.NewService(journal.NewSQLiteRepository(db, db.Reader()), gatewayClient, facetService)
	recallSource := internalrecall.NewSQLiteSource(db.Reader(), generationServing).WithTextSnapshot()
	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "source-ledger-api", "1.0.0"),
		capsH.Module(capabilities.NewRegistry()),
		journalH.Module(journalService, log.Default(), classifier, sourcepolicy.NewRepository(db, db.Reader())),
		facetsH.Module(db, log.Default(), registry),
		filesH.Module(fileService),
		publicationsH.Module(db, log.Default()),
		forestH.Module(forestService, log.Default()),
		recallH.Module(db, gatewayClient, recallConfig, registry, log.Default(), recallSource, generationRuntime, classifier, journalService),
		rulesH.ModuleWithRegistry(db, log.Default(), registry, gatewayClient),
		scopesH.Module(db, registry, log.Default(), internalrecall.NewSQLiteSource(db.Reader(), generationServing)),
		vectorH.Module(generationBackend, log.Default()),
	)

	authConfig, authConfigErr := authn.FromEnvironment(os.Getenv)
	if authConfigErr != nil {
		log.Printf("source-ledger shared ingress authentication unavailable: %v", authConfigErr)
	} else {
		authConfig = authConfig.WithScenarioAuthenticator("source-ledger")
	}
	accessRepository := access.NewSQLiteRepository(db, db.Reader())
	accessGate := &access.Gate{
		OpenLocal:         os.Getenv("VROOLI_MEMORY_TEAM_ACCESS") != "true",
		Service:           access.NewService(accessRepository, time.Now),
		IsPrivate:         localhttp.IsOwner,
		IsPersonalBrowser: localhttp.IsPersonalBrowser,
		RecallRevision:    recallSource.RecallRevision,
		TrustRevision: func(ctx context.Context, scope string) (int64, error) {
			return sourcepolicy.Revision(ctx, db.Reader(), scope)
		},
		SharedUnavailable: authConfigErr != nil && os.Getenv("VROOLI_MEMORY_TEAM_ACCESS") == "true",
	}
	handler := ledgerIngress(srv.Handler(), db, fileRoots, accessGate)
	// Compaction and rebuild are server-owned passes that hold one unary RPC
	// open for minutes (each cluster summary is a bounded model call). The
	// shared server's 30 s WriteTimeout closed that connection mid-pass and
	// every consumer saw "unexpected EOF" while the pass kept running; the
	// write bound must cover vrooli-memory's 30 min CompactTimeout.
	censusDone := make(chan struct{})
	go func() {
		defer close(censusDone)
		censusCtx, stop := context.WithTimeout(ctx, 2*time.Minute)
		defer stop()
		census, err := vectorstore.CensusExistingVectorsWithReader(censusCtx, db, db.Reader(), time.Now().UTC())
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("Source Ledger vector census unavailable; historical recipe identity remains unresolved: %v", err)
			}
			return
		}
		for _, dataset := range census {
			log.Printf("Source Ledger vector census: dataset=%s identity=%s dimensions=%d vectors=%d missing=%d invalid=%d", dataset.DatasetID, dataset.IdentityState, dataset.Dimensions, dataset.VectorCount, dataset.MissingCount, dataset.InvalidCount)
		}
	}()
	fileWorkerDone := make(chan struct{})
	go func() {
		defer close(fileWorkerDone)
		fileService.Run(ctx, 5*time.Minute)
	}()
	maintenanceDone := make(chan struct{})
	go func() {
		defer close(maintenanceDone)
		ledgerdb.RunMaintenance(ctx, schedule.System(), slog.Default(), db, indexDB)
	}()
	classificationDone := make(chan struct{})
	go func() {
		defer close(classificationDone)
		classifier.Run(ctx, schedule.System(), slog.Default())
	}()
	enrichmentDone := make(chan struct{})
	go func() {
		defer close(enrichmentDone)
		journalService.RunEnrichment(ctx, schedule.System(), slog.Default())
	}()
	compactionDone := make(chan struct{})
	go func() {
		defer close(compactionDone)
		forestService.RunScheduled(ctx, schedule.System(), slog.Default(), accessRepository.NextTeamCompactionScope)
	}()
	cleanup := func(cleanupCtx context.Context) error {
		cancel()
		for _, done := range []chan struct{}{fileWorkerDone, maintenanceDone, classificationDone, enrichmentDone, compactionDone, censusDone} {
			select {
			case <-done:
			case <-cleanupCtx.Done():
				return cleanupCtx.Err()
			}
		}
		return errors.Join(indexDB.Close(), db.Close())
	}
	serverConfig := apiserver.Config{Handler: handler, Authentication: &authConfig, WriteTimeout: 35 * time.Minute, Cleanup: cleanup}
	if localhttp.Supported {
		serverConfig.LocalOwnerSocket = localhttp.ScenarioNamespace("source-ledger")
	}
	if err := apiserver.Run(serverConfig); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

// openFileCorpus opens the research-home file corpus. Its index is a cache in
// the scenario cache directory, separate from the journal authority; deleting
// it costs one rebuild. A failure here is fatal at boot rather than a silently
// missing corpus.
func openFileCorpus(ctx context.Context, embedder files.Embedder) (*files.Service, *database.RoutedDB, error) {
	home, err := researchhome.Dir(os.Getenv)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve research home: %w", err)
	}
	indexDB, err := ledgerdb.Open(ctx, ledgerdb.FilesIndexConfig())
	if err != nil {
		return nil, nil, fmt.Errorf("open file corpus index: %w", err)
	}
	service, err := files.NewService(ctx, indexDB, map[string]string{files.DefaultCorpus: home}, embedder, log.Default())
	if err != nil {
		_ = indexDB.Close()
		return nil, nil, err
	}
	return service, indexDB, nil
}
