package main

// DOC: docs/concepts/ARCHITECTURE.md#api-runtime
// DOC: docs/reference/configuration.md#api-runtime-configuration
import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/owneridentity"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	pkg "github.com/vrooli/ai-go/search"
	apihttp "github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/maturity-go/assessment"
	searchregister "github.com/vrooli/searchregister-go"
	vroolicli "github.com/vrooli/vrooli-cli-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"

	knowledgeobservatoryv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/knowledge-observatory/v1/knowledgeobservatoryv1connect"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"

	dochealthhandler "knowledge-observatory/handlers/dochealth"
	"knowledge-observatory/internal/adapters/agentmanager"
	"knowledge-observatory/internal/adapters/embedder"
	"knowledge-observatory/internal/adapters/promptmanager"
	"knowledge-observatory/internal/adapters/vectorstore"
	"knowledge-observatory/internal/aisearch"
	deepsearchdomain "knowledge-observatory/internal/deepsearch"
	dochealingdomain "knowledge-observatory/internal/dochealing"
	"knowledge-observatory/internal/modules"
	"knowledge-observatory/internal/ports"
	"knowledge-observatory/internal/services/deepsearch"
	"knowledge-observatory/internal/services/dochealing"
	"knowledge-observatory/internal/services/dochealth"
	"knowledge-observatory/internal/services/docsearch"
	"knowledge-observatory/internal/services/explorer"
	"knowledge-observatory/internal/services/graph"
	"knowledge-observatory/internal/services/viewer"
)

// Config holds minimal runtime configuration
type Config struct {
	Port                   string
	QdrantURL              string
	QdrantAPIKey           string
	OllamaEmbeddingRole    string
	OllamaStructuredRole   string
	ResourceQdrantCLI      string
	ResourceCommandTimeout time.Duration
	ScenariosRoot          string
	AgentManagerTimeout    time.Duration
	PromptManagerTimeout   time.Duration
}

// Server wires the HTTP router and database connection
type Server struct {
	runCallerValidator owneridentity.Validator
	runContext         context.Context
	config             *Config
	db                 *database.RoutedDB
	stores             *modules.Stores
	router             *mux.Router

	// fileRoots routes file-store reads and writes per request, the file-side
	// counterpart of db's per-request SQL routing. Together they are what lets
	// test-genie run destructive playbooks against an installed test lease
	// instead of the operator's real data.
	fileRoots *filerouting.RoutedRoots

	vectorStore ports.VectorStore
	embedder    ports.Embedder

	graphService         *graph.Service
	docHealthService     *dochealth.Service
	docHealthMaturity    *assessment.Spec
	docHealthDescriber   assessment.Describer
	docHealthEnvironment *commonv1.CaptureEnvironment
	docSearchService     *docsearch.Service
	docExplorerService   *explorer.Service
	docViewerService     *viewer.Service
	docDeepSearchService deepsearch.API
	docHealingService    dochealing.API

	docAccessLogger ports.DocAccessLogger

	materializer *Materializer
	retention    *Retention

	// Documentation hybrid search (Phase 6 cutover): the indexer owns the
	// vrooli-docs collection + reconciler, docSearch is the read path (hybrid
	// dense+sparse RRF + rerank), and docSyncLoop drives periodic reconcile.
	docIndexer                *aisearch.Indexer
	docGenerationIndexer      documentGenerationIndexer
	docGenerationSyncInterval time.Duration
	docSearch                 docSearchEngine
	docSyncLoop               *pkg.SyncLoop

	// searchToken caches the control token search-hub mints for the
	// knowledge-observatory.docs provider at self-registration; the reindex
	// handler validates token-gated requests against it. See searchTokenHolder.
	searchToken *searchTokenHolder
}

type documentGenerationIndexer interface {
	Status() aisearch.GenerationRunStatus
	Plan(context.Context) (aisearch.GenerationPlan, error)
	Reindex(context.Context) (*pkg.StreamingResult, error)
	Cancel() bool
	SourceReceipt(context.Context, string) (aisearch.GenerationSourceReceipt, error)
}

// NewServer initializes configuration, database, and routes
func NewServer() (*Server, error) {
	cfg := &Config{
		Port:                   requireEnv("API_PORT"),
		QdrantURL:              strings.TrimSpace(os.Getenv("QDRANT_URL")),
		QdrantAPIKey:           strings.TrimSpace(os.Getenv("QDRANT_API_KEY")),
		OllamaEmbeddingRole:    strings.TrimSpace(os.Getenv("OLLAMA_EMBEDDING_ROLE")),
		OllamaStructuredRole:   strings.TrimSpace(os.Getenv("OLLAMA_STRUCTURED_OUTPUT_ROLE")),
		ResourceQdrantCLI:      strings.TrimSpace(os.Getenv("RESOURCE_QDRANT_CLI")),
		ResourceCommandTimeout: 5 * time.Second,
		ScenariosRoot:          resolveScenariosRoot(),
		AgentManagerTimeout:    30 * time.Second,
		PromptManagerTimeout:   15 * time.Second,
	}

	// Open the scenario's SQLite database. The path comes from the storage
	// resolver, so a shadow instance gets its own file rather than aliasing
	// live's; never hardcode a per-scenario path here.
	var (
		db        *database.RoutedDB
		stores    *modules.Stores
		fileRoots *filerouting.RoutedRoots
	)
	if !shouldSkipDBConnect() {
		layout, err := resolveStorageLayout()
		if err != nil {
			return nil, err
		}
		fileRoots = filerouting.New(layout.Paths)

		db, err = openScenarioDatabase(context.Background(), layout)
		if err != nil {
			return nil, err
		}

		// Apply every domain's schema at boot. Each domain owns its own DDL
		// under internal/<domain>/schema.sql, so there is no central schema
		// file and a domain can be deleted by removing its folder.
		if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("failed to apply schemas: %w", err)
		}
		stores = modules.NewSQLiteStores(db)
	}

	srv := &Server{
		runCallerValidator: owneridentity.NewClient(owneridentity.Config{Resolver: discovery.NewResolver(discovery.ResolverConfig{})}),
		config:             cfg,
		db:                 db,
		stores:             stores,
		fileRoots:          fileRoots,
		router:             mux.NewRouter(),
		searchToken:        &searchTokenHolder{},
	}

	srv.setupServices()
	srv.setupRoutes()
	return srv, nil
}

func shouldSkipDBConnect() bool {
	return isTruthy(os.Getenv("SKIP_DB_TESTS")) || isTruthy(os.Getenv("SKIP_DB_CONNECT"))
}

func isTruthy(value string) bool {
	switch strings.TrimSpace(strings.ToLower(value)) {
	case "1", "true", "yes", "y":
		return true
	default:
		return false
	}
}

func (s *Server) setupServices() {
	vs := &vectorstore.Qdrant{
		BaseURL: s.qdrantURL(),
		APIKey:  s.qdrantAPIKey(),
	}
	emb := &embedder.Ollama{
		Role: s.ollamaEmbeddingRole(),
	}

	var meta ports.MetadataStore
	if s.stores != nil {
		meta = modules.NewMetadataStore(s.stores)
	}

	s.vectorStore = vs
	s.embedder = emb

	s.graphService = &graph.Service{
		VectorStore: vs,
		Embedder:    emb,
	}

	if s.config != nil && s.config.ScenariosRoot != "" {
		service, err := dochealth.NewService(s.config.ScenariosRoot)
		if err != nil {
			s.log("doc health service disabled", map[string]interface{}{"error": err.Error()})
		} else {
			s.docHealthService = service
		}
		repoRoot := filepath.Dir(s.config.ScenariosRoot)
		// DescribeProvider answers readiness from this provider's own descriptor,
		// so a readiness probe no longer costs a full target analysis. A load
		// failure yields the zero Describer, which reports Unimplemented and makes
		// consumers fall back to the legacy probe.
		s.docHealthDescriber, _ = assessment.LoadDescriber(filepath.Join(repoRoot, "scenarios", "knowledge-observatory"))
		spec, err := assessment.LoadSpecFromScenario(filepath.Join(repoRoot, "scenarios", "knowledge-observatory"))
		if err != nil {
			s.log("doc health maturity assessment unavailable", map[string]interface{}{"error": err.Error()})
		} else {
			s.docHealthMaturity = spec
		}
		// Capture host facts once; they do not change during the process lifetime.
		// A failure (CLI unavailable) is non-fatal — the metrics collector backfills
		// os/arch/num_cpu from the stdlib, leaving richer facts unset.
		environment, envErr := vroolicli.New().HostCaptureEnvironment(context.Background())
		if envErr != nil {
			s.log("doc health: host inventory unavailable, metrics environment limited to stdlib baseline", map[string]interface{}{"error": envErr.Error()})
			environment = nil
		}
		s.docHealthEnvironment = environment
	}
	if s.config != nil && s.config.ScenariosRoot != "" {
		service, err := explorer.NewService(s.config.ScenariosRoot, s.docHealthService)
		if err != nil {
			s.log("doc explorer service disabled", map[string]interface{}{"error": err.Error()})
		} else {
			s.docExplorerService = service
		}
	}
	if s.config != nil && s.config.ScenariosRoot != "" {
		service, err := docsearch.NewService(s.config.ScenariosRoot)
		if err != nil {
			s.log("doc search service disabled", map[string]interface{}{"error": err.Error()})
		} else {
			s.docSearchService = service
		}
	}

	// Documentation hybrid search (Phase 6 cutover). The shared engine
	// (packages/ai-go/search) supplies the embedder, vector store, reconciler,
	// env config, and sync loop; the KO-local internal/aisearch package supplies
	// the manifest-driven doc source, markdown chunker, hybrid read path, and
	// reranker chain. The grep fallback reuses docSearchService; the unified
	// endpoint's semantic leg is re-pointed here (replacing the deleted
	// internal/services/search read path).
	if s.config != nil && s.config.ScenariosRoot != "" {
		docCfg := pkg.LoadConfig("KO_DOCS")
		maxEmbeds := docCfg.MaxEmbedsPerTick
		if maxEmbeds <= 0 {
			// The documentation corpus is large (~6k chunks); cap embeds per
			// reconcile tick so the first full index never starves Ollama
			// (plan §4.2). A one-shot `reindex run` uses this cap too.
			maxEmbeds = defaultDocEmbedsPerTick
		}
		// The scenario-owned `.vrooli/search.json` is the SSOT for the docs search
		// tuning (engine shape, embed recipe, rerank policy). LoadConfig above
		// supplies only operational wiring (sync cadence, parallelism). The
		// KO_DOCS_{RERANK_*,EMBED_TASK_PREFIX} tuning env vars are no longer
		// consulted. KO's docs corpus is hybrid by construction; the SSOT records
		// that plus the symmetric-embedder / rerank-off baseline that preserves the
		// guarded recall@5=0.818.
		docsTuning := s.loadDocsTuning()
		policyCtx, cancelPolicy := context.WithTimeout(context.Background(), s.config.ResourceCommandTimeout)
		docSearchCfg, err := pkg.ResolveEmbeddingConfig(policyCtx, pkg.Config{
			EmbedRole:       docCfg.EmbedRole,
			EmbedTaskPrefix: docsTuning.EmbedTaskPrefix,
		})
		cancelPolicy()
		if err != nil {
			s.log("documentation search disabled; embedding policy resolution failed", map[string]interface{}{"error": err.Error()})
		}
		if err == nil {
			embeddingPolicy := pkg.EmbeddingPolicy{
				Role:       docSearchCfg.EmbedRole,
				Model:      docSearchCfg.EmbedModel,
				Dimensions: docSearchCfg.EmbedDimensions,
			}
			if embeddingPolicy.Model == "" || embeddingPolicy.Dimensions <= 0 {
				s.log("documentation search disabled; embedding policy was invalid", map[string]interface{}{"model": embeddingPolicy.Model, "dimensions": embeddingPolicy.Dimensions})
			} else {
				docEmbedder := pkg.NewEmbedderForConfig(docSearchCfg)
				docStore := pkg.NewVectorStore(s.qdrantURL(), s.qdrantAPIKey(), aisearch.DefaultCollection)
				indexer, err := aisearch.NewIndexer(aisearch.Options{
					Embedder:         docEmbedder,
					VectorStore:      docStore,
					ScenariosRoot:    s.config.ScenariosRoot,
					Embedding:        embeddingPolicy,
					Parallelism:      docCfg.ReconcileParallelism,
					MaxEmbedsPerTick: maxEmbeds,
				})
				if err != nil {
					s.log("documentation indexer disabled", map[string]interface{}{"error": err.Error()})
				} else {
					s.docIndexer = indexer
					// EnsureCollection is best-effort: if qdrant is down at boot the
					// scenario still serves grep-fallback search and a degraded status.
					if cerr := indexer.EnsureCollection(context.Background()); cerr != nil {
						s.log("vrooli-docs collection ensure failed (degraded search)", map[string]interface{}{"error": cerr.Error()})
					}
					var fallback aisearch.TextFallback
					if s.docSearchService != nil {
						fallback = aisearch.NewDocsearchFallback(s.docSearchService)
					}
					// Rerank on docs is a tuning decision, now owned by search.json (plan §5).
					// Default OFF: the validated finding is that hybrid RRF + authority boost
					// ties the cross-encoder and beats the LLM reranker on recall for this
					// corpus — reranking buys ordering parity, not recall. Set
					// tuning.rerank_enabled=true in search.json (and re-run the search-hub
					// eval A/B) to enable. The flag is passed explicitly (shared convention);
					// the chain is only built when enabled.
					var docReranker *pkg.RerankerChain
					if docsTuning.RerankEnabled {
						docReranker = aisearch.NewDefaultReranker()
					}
					newSearchBackend := func(collection string) aisearch.SearchBackend {
						store := pkg.NewVectorStore(s.qdrantURL(), s.qdrantAPIKey(), collection)
						return aisearch.NewSearchService(aisearch.ServiceOptions{
							Embedder:        docEmbedder,
							VectorStore:     store,
							RerankEnabled:   docsTuning.RerankEnabled,
							RerankBlend:     docsTuning.RerankBlend,
							RerankShortlist: docsTuning.RerankShortlist,
							Floor:           docsTuning.Floor.Config(),
							Reranker:        docReranker,
							TextFallback:    fallback,
							Reconciler:      indexer.Reconciler(),
						})
					}
					searchSvc := newSearchBackend(aisearch.DefaultCollection)
					s.docSearch = searchSvc
					var generationCatalog *aisearch.SQLiteGenerationCatalog
					var generationStore pkg.GenerationStore
					if s.db != nil {
						generationCatalog, err = aisearch.NewSQLiteGenerationCatalog(s.db)
						if err != nil {
							s.log("documentation generation catalog disabled", map[string]interface{}{"error": err.Error()})
						}
						if generationCatalog != nil {
							boundary, boundaryErr := pkg.NewSQLiteFleetAliasMutationBoundary(s.db)
							if boundaryErr != nil {
								s.log("documentation generation alias boundary disabled", map[string]interface{}{"error": boundaryErr.Error()})
							} else {
								spec := indexer.CollectionSpec()
								spec.Name = aisearch.GenerationAlias
								generationStore, err = pkg.NewQdrantGenerationStore(pkg.QdrantGenerationOptions{
									BaseURL:       s.qdrantURL(),
									APIKey:        s.qdrantAPIKey(),
									Alias:         aisearch.GenerationAlias,
									Spec:          spec,
									Owner:         "knowledge-observatory",
									Namespace:     aisearch.GenerationAlias,
									Catalog:       generationCatalog,
									AliasBoundary: boundary,
								})
								if err != nil {
									s.log("documentation generation store disabled", map[string]interface{}{"error": err.Error()})
									generationStore = nil
								}
							}
						}
					}
					if generationCatalog != nil {
						generationSearch, searchErr := aisearch.NewGenerationSearch(generationCatalog, aisearch.GenerationAlias, aisearch.GenerationAlias, aisearch.DefaultCollection, newSearchBackend)
						if searchErr != nil {
							s.log("documentation generation-pinned search disabled", map[string]interface{}{"error": searchErr.Error()})
						} else {
							s.docSearch = generationSearch
						}
					}
					if generationStore != nil && generationCatalog != nil {
						inventory, inventoryErr := aisearch.NewSQLiteGenerationSourceInventory(s.db)
						if inventoryErr == nil {
							s.docGenerationIndexer, inventoryErr = aisearch.NewGenerationIndexer(aisearch.GenerationIndexerOptions{
								Embedder:      docEmbedder,
								Store:         generationStore,
								Catalog:       generationCatalog,
								Inventory:     inventory,
								ScenariosRoot: s.config.ScenariosRoot,
								Embedding:     embeddingPolicy,
								Parallelism:   docCfg.ReconcileParallelism,
								Metadata: pkg.GenerationMetadata{
									Owner:     "knowledge-observatory",
									Namespace: aisearch.GenerationAlias,
									Alias:     aisearch.GenerationAlias,
								},
							})
						}
						if inventoryErr != nil {
							s.log("documentation generation indexer disabled", map[string]interface{}{"error": inventoryErr.Error()})
							s.docGenerationIndexer = nil
						}
					}
					if s.docSearchService != nil {
						s.docSearchService.Semantic = docSemanticAdapter{engine: s.docSearch}
					}
					if s.docGenerationIndexer == nil {
						s.docSyncLoop = pkg.NewSyncLoop("knowledge-observatory", indexer.Reconciler(), docCfg)
					} else {
						s.docGenerationSyncInterval = docCfg.SyncInterval
						if s.docGenerationSyncInterval <= 0 {
							s.docGenerationSyncInterval = pkg.DefaultSyncInterval
						}
					}
					// Self-register the docs provider with search-hub from the same
					// `.vrooli/search.json` SSOT (descriptor mapped to the registry
					// contract). search-hub is an OPTIONAL dependency: this runs in the
					// background with bounded retry and degrades gracefully, so KO serves
					// docs search whether or not the hub is up. The upsert is idempotent.
					go s.selfRegisterSearch()
				}
			}
		}
	}
	if s.config != nil && s.config.ScenariosRoot != "" {
		service, err := viewer.NewService(s.config.ScenariosRoot)
		if err != nil {
			s.log("doc viewer service disabled", map[string]interface{}{"error": err.Error()})
		} else {
			s.docViewerService = service
		}
	}
	if s.config != nil && s.config.ScenariosRoot != "" && s.db != nil {
		jobStore := deepsearchdomain.NewSQLite(s.db)
		agentCfg := agentmanager.DefaultDeepSearchProfileConfig()
		agentClient := agentmanager.NewDeepSearchClient(s.config.AgentManagerTimeout, agentCfg)
		promptClient := promptmanager.NewClient(s.config.PromptManagerTimeout)
		skillPath := filepath.Join(s.config.ScenariosRoot, "prompt-manager", "skills", "core", "documentation-search.md")
		skillProvider := deepsearch.CompositeSkillProvider{
			Primary:  promptClient,
			Fallback: deepsearch.FileSkillProvider{Path: skillPath},
		}
		var parser deepsearch.ResultParser = &deepsearch.JSONParser{}
		if s.config.OllamaStructuredRole != "" {
			parser = &deepsearch.JSONParser{
				Fallback: &deepsearch.OllamaParser{
					Role: s.config.OllamaStructuredRole,
				},
			}
		}
		service, err := deepsearch.NewService(s.config.ScenariosRoot, agentClient, jobStore, skillProvider, parser)
		if err != nil {
			s.log("deep search service disabled", map[string]interface{}{"error": err.Error()})
		} else {
			s.docDeepSearchService = service
		}
	}
	if s.config != nil && s.config.ScenariosRoot != "" && s.db != nil {
		jobStore := dochealingdomain.NewSQLite(s.db)
		agentCfg := agentmanager.DefaultDocHealingProfileConfig()
		agentClient := agentmanager.NewDocHealingClient(s.config.AgentManagerTimeout, agentCfg)
		promptClient := promptmanager.NewClient(s.config.PromptManagerTimeout)
		skillPath := filepath.Join(s.config.ScenariosRoot, "prompt-manager", "skills", "core", "documentation-health.md")
		skillProvider := dochealing.CompositeSkillProvider{
			Primary:  promptClient,
			Fallback: dochealing.FileSkillProvider{Path: skillPath},
		}
		service, err := dochealing.NewService(s.config.ScenariosRoot, s.docHealthService, agentClient, jobStore, skillProvider)
		if err != nil {
			s.log("doc healing service disabled", map[string]interface{}{"error": err.Error()})
		} else {
			s.docHealingService = service
		}
	}

	if s.stores != nil {
		s.docAccessLogger = modules.NewDocAccessLogger(s.stores.DocAccess)
	}

	if meta != nil {
		s.materializer = &Materializer{
			VectorStore:           vs,
			Metadata:              meta,
			Now:                   time.Now,
			Sleep:                 time.Sleep,
			Interval:              5 * time.Minute,
			SampleLimit:           200,
			RelationshipThreshold: 0.85,
			MaxEdges:              500,
			MaxPairsPerVector:     25,
		}
	}

	// Bound quality_metrics growth. Without this the materializer above appends
	// roughly 10,000 rows a day forever; see docs/internal/STORAGE_AUDIT.md §2.
	if s.stores != nil {
		s.retention = &Retention{
			Repo: s.stores.Quality,
			Log:  s.log,
			Reclaim: func(ctx context.Context) error {
				result, err := sqlitemaintenance.Maintain(ctx, s.db, sqlitemaintenance.Options{})
				switch {
				case err != nil:
					s.log("SQLite retention reclamation failed", map[string]interface{}{"error": err.Error()})
				case result.Deferred != "":
					s.log("SQLite retention reclamation deferred", map[string]interface{}{"reason": result.Deferred})
				case result.ReclaimedBytes > 0:
					s.log("SQLite retention reclaimed space", map[string]interface{}{"bytes": result.ReclaimedBytes})
				}
				return err
			},
		}
	}
}

func (s *Server) setupRoutes() {
	s.router.Use(loggingMiddleware)
	// Health endpoint using api-core/health for standardized response format
	s.router.HandleFunc("/health", s.handleHealth).Methods("GET")

	// Semantic search endpoint [REQ:KO-SS-001] (re-pointed to the hybrid engine)
	s.router.HandleFunc("/api/v1/knowledge/search", s.handleSearch).Methods("POST")

	// Documentation hybrid search surface (Phase 6 cutover): converged
	// search query/status + reindex run/status/cancel verbs over the
	// vrooli-docs collection. Mirrors cli-health's verb semantics.
	s.router.HandleFunc("/api/v1/search/query", s.handleSearchQuery).Methods("POST")
	s.router.HandleFunc("/api/v1/search/status", s.handleSearchStatus).Methods("GET")
	s.router.HandleFunc("/api/v1/reindex/run", s.handleReindexRun).Methods("POST")
	s.router.HandleFunc("/api/v1/reindex/status", s.handleReindexStatus).Methods("GET")
	s.router.HandleFunc("/api/v1/reindex/generations/{id}/receipt", s.handleGenerationSourceReceipt).Methods("GET")
	s.router.HandleFunc("/api/v1/reindex/cancel", s.handleReindexCancel).Methods("POST")

	// Knowledge health metrics endpoint [REQ:KO-QM-004]
	s.router.HandleFunc("/api/v1/knowledge/health", s.handleHealthEndpoint).Methods("GET")
	s.router.HandleFunc("/api/v1/knowledge/maintenance/inventory", s.handleCandidateInventory).Methods("POST")
	s.router.HandleFunc("/api/v1/knowledge/maintenance/proposals", s.handleCandidateProposals).Methods("POST")
	s.router.HandleFunc("/api/v1/knowledge/maintenance/route", s.handleCandidateRoute).Methods("POST")

	// Knowledge graph endpoint
	s.router.HandleFunc("/api/v1/knowledge/graph", s.handleGraph).Methods("GET", "POST")

	// Documentation health endpoints
	s.router.HandleFunc("/api/v1/scenarios", s.handleListScenarios).Methods("GET")
	s.router.HandleFunc("/api/v1/scenarios/{name}/docs", s.handleDocsTree).Methods("GET")
	s.router.HandleFunc("/api/v1/scenarios/{name}/docs/reset", s.handleDocsReset).Methods("POST")
	s.router.HandleFunc("/api/v1/scenarios/{name}/docs/heal", s.handleDocsHeal).Methods("POST")
	s.router.HandleFunc("/api/v1/scenarios/{name}/docs/audit", s.handleDocsAudit).Methods("GET")
	s.router.HandleFunc("/api/v1/scenarios/{name}/docs/autofix", s.handleDocsAutoFix).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/search/files", s.handleDocsSearchFiles).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/search/text", s.handleDocsSearchText).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/search/unified", s.handleDocsSearchUnified).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/search/deep", s.handleDocsSearchDeep).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/search/deep/{job_id}", s.handleDocsSearchDeepStatus).Methods("GET")
	s.router.HandleFunc("/api/v1/scenarios/{name}/docs/{doc_type}/content", s.handleDocsReadByType).Methods("GET")
	s.router.HandleFunc("/api/v1/scenarios/{name}/docs/{doc_type}/entries", s.handleDocsAppendEntry).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/stats", s.handleDocsAccessStats).Methods("GET")
	s.router.HandleFunc("/api/v1/docs/content", s.handleDocsContent).Methods("GET")
	s.router.HandleFunc("/api/v1/docs/reset", s.handleDocsViewerReset).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/heal/{job_id}", s.handleDocsHealStatus).Methods("GET")
	s.router.HandleFunc("/api/v1/docs/heal/{job_id}/approve", s.handleDocsHealApprove).Methods("POST")
	s.router.HandleFunc("/api/v1/docs/heal/{job_id}/reject", s.handleDocsHealReject).Methods("POST")

	// Documentation templates
	s.router.HandleFunc("/api/v1/docs/templates", s.handleDocsTemplateList).Methods("GET")
	s.router.HandleFunc("/api/v1/docs/templates/{doc_type}", s.handleDocsTemplateGet).Methods("GET")

	s.registerKnowledgeBase()

	// Connect-RPC: KnowledgeObservatoryService (DocHealth + future RPCs).
	if s.docHealthService != nil {
		handler := dochealthhandler.NewWithDeps(dochealthhandler.Deps{
			Service:      s.docHealthService,
			Fixer:        s.docHealingService,
			MaturitySpec: s.docHealthMaturity,
			Environment:  s.docHealthEnvironment,
		})
		path, h := knowledgeobservatoryv1connect.NewKnowledgeObservatoryServiceHandler(handler)
		connectx.RegisterServices(s.router, connectx.ServiceMount{Path: path, Handler: h})
		validationPath, validationHandler := scenariovalidationconnect.NewScenarioValidationServiceHandler(assessment.Serve(handler, s.docHealthDescriber))
		connectx.RegisterServices(s.router, connectx.ServiceMount{Path: validationPath, Handler: validationHandler})
	}

	// Knowledge collection inventory + maintenance (qdrant-direct utilities).
	s.router.HandleFunc("/api/v1/knowledge/collections", s.handleCollectionInventory).Methods("GET")
	s.router.HandleFunc("/api/v1/knowledge/collections/{collection}", s.handleDeleteCollection).Methods("DELETE")
	s.router.HandleFunc("/api/v1/knowledge/collections/{collection}/diagnostics", s.handleCollectionDiagnostics).Methods("GET")
	s.router.HandleFunc("/api/v1/knowledge/collections/{collection}/records", s.handleCollectionRecords).Methods("GET")
	s.router.HandleFunc("/api/v1/knowledge/collections/{collection}/maintenance/prune-stale-chunks", s.handlePruneStaleChunks).Methods("POST")
	s.router.HandleFunc("/api/v1/knowledge/collections/{collection}/maintenance/dedupe-content", s.handleDedupeContent).Methods("POST")
}

func (s *Server) handler() http.Handler {
	handler := handlers.RecoveryHandler()(s.router)
	handler = handlers.CORS(s.corsOptions()...)(handler)

	// Top-level mux mounts the API plus, in development mode only, the
	// RoutingService test-genie calls to install a test database and test file
	// roots without restarting this process.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, s.db, s.fileRoots)
	rootMux.Handle("/", handler)

	// TestModeMiddleware reads X-Vrooli-Test-Mode and marks the request context
	// so RoutedDB and RoutedRoots resolve to the installed lease. It
	// self-disables outside development mode.
	return apihttp.TestModeMiddleware(rootMux)
}

// dataRoot returns the directory this request should read and write files
// under: the installed test root when the request is test-routed, the real
// data directory otherwise. Any file-store path must resolve through here
// rather than capturing a root once at startup, which is what makes a
// destructive E2E playbook redirectable.
//
// Note that this scenario's *document* writes deliberately do not go through
// this seam: they target the repository tree being edited, which is the
// subject of the work rather than this scenario's own persistence. Sending
// them to a lease directory would silently discard real edits.
func (s *Server) dataRoot(ctx context.Context) (string, error) {
	if s == nil || s.fileRoots == nil {
		return "", fmt.Errorf("file roots not configured")
	}
	return s.fileRoots.Pick(ctx, storage.ClassData)
}

// dataRootChecker reports whether this request can resolve its data root.
//
// It is a real readiness signal, not decoration: an unresolvable root means
// every subsequent write would fail, and during a test-routed request it also
// confirms the installed lease is the one being served.
type dataRootChecker struct{ srv *Server }

func (c dataRootChecker) Check(ctx context.Context) health.CheckResult {
	start := time.Now()
	result := health.CheckResult{Name: "data_root"}
	root, err := c.srv.dataRoot(ctx)
	result.Latency = time.Since(start)
	if err != nil {
		result.Error = err
		return result
	}
	if _, statErr := os.Stat(root); statErr != nil {
		result.Error = fmt.Errorf("data root %s is unusable: %w", root, statErr)
		return result
	}
	result.Connected = true
	return result
}

func (s *Server) corsOptions() []handlers.CORSOption {
	allowed := parseAllowedOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if len(allowed) > 0 {
		allowedSet := map[string]struct{}{}
		for _, origin := range allowed {
			allowedSet[origin] = struct{}{}
		}
		return []handlers.CORSOption{
			handlers.AllowedOriginValidator(func(origin string) bool {
				_, ok := allowedSet[origin]
				return ok
			}),
			handlers.AllowedMethods([]string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}),
			handlers.AllowedHeaders([]string{"Content-Type", "Authorization"}),
		}
	}

	return []handlers.CORSOption{
		handlers.AllowedOriginValidator(isLocalOrigin),
		handlers.AllowedMethods([]string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}),
		handlers.AllowedHeaders([]string{"Content-Type", "Authorization"}),
	}
}

func parseAllowedOrigins(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func isLocalOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	health.New().
		Version("1.0.0").
		Check(health.DB(s.dbHandle()), health.Critical).
		Check(dataRootChecker{srv: s}, health.Critical).
		Handler()(w, r)
}

// Start launches the HTTP server with graceful shutdown
func (s *Server) Start() error {
	s.log("starting server", map[string]interface{}{
		"service": "knowledge-observatory-api",
		"port":    s.config.Port,
	})

	runnerCtx, runnerCancel := context.WithCancel(context.Background())
	s.runContext = runnerCtx
	if s.materializer != nil && s.db != nil {
		go s.materializer.Run(runnerCtx)
	}
	if s.retention != nil {
		go s.retention.Run(runnerCtx)
	}
	if s.docGenerationIndexer != nil {
		go s.runDocumentGenerationSync(runnerCtx)
	} else if s.docSyncLoop != nil {
		go s.docSyncLoop.Start(runnerCtx)
	}

	httpServer := &http.Server{
		Addr:        fmt.Sprintf(":%s", s.config.Port),
		Handler:     s.handler(),
		ReadTimeout: 30 * time.Second,
		// Documentation validation is intentionally comprehensive: Mermaid
		// validation and the full manifest walk can exceed the ordinary API
		// response budget on a large repository. The old 30s write deadline
		// closed the connection after the handler completed, producing an
		// empty reply to Test Genie even though direct docs audit was clean.
		WriteTimeout: 2 * time.Minute,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			s.log("server startup failed", map[string]interface{}{"error": err.Error()})
			log.Fatal(err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	runnerCancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		return fmt.Errorf("server shutdown failed: %w", err)
	}

	s.log("server stopped", nil)
	return nil
}

func (s *Server) runDocumentGenerationSync(ctx context.Context) {
	if s == nil || s.docGenerationIndexer == nil {
		return
	}
	interval := s.docGenerationSyncInterval
	if interval <= 0 {
		interval = pkg.DefaultSyncInterval
	}
	runDocumentGenerationSyncLoop(ctx, interval, func(runCtx context.Context) error {
		_, err := s.docGenerationIndexer.Reindex(runCtx)
		if err != nil && ctx.Err() == nil {
			s.log("documentation generation reconcile failed", map[string]interface{}{"error": err.Error()})
		}
		return err
	})
}

// runDocumentGenerationSyncLoop waits after each completed attempt instead of
// using a ticker that can retain a pending tick while a long reconcile is
// blocked. Failed attempts back off so a slow or unavailable dependency does
// not cause repeated candidate creation as soon as each request times out.
func runDocumentGenerationSyncLoop(ctx context.Context, interval time.Duration, reconcile func(context.Context) error) {
	if interval <= 0 {
		interval = pkg.DefaultSyncInterval
	}
	if reconcile == nil {
		return
	}
	failures := 0
	for {
		if ctx.Err() != nil {
			return
		}
		err := reconcile(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			failures = 0
		} else {
			failures++
		}
		delay := interval
		if err != nil {
			delay = documentGenerationRetryDelay(interval, failures)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-timer.C:
		}
	}
}

func documentGenerationRetryDelay(interval time.Duration, consecutiveFailures int) time.Duration {
	if interval <= 0 {
		interval = pkg.DefaultSyncInterval
	}
	const maxDelay = time.Hour
	if interval > maxDelay {
		interval = maxDelay
	}
	if consecutiveFailures <= 1 {
		return interval
	}
	delay := interval
	for n := 1; n < consecutiveFailures && delay < maxDelay; n++ {
		if delay > maxDelay/2 {
			return maxDelay
		}
		delay *= 2
	}
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}

func (s *Server) respondError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// loggingMiddleware prints simple request logs
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("[%s] %s %s", r.Method, r.RequestURI, time.Since(start))
	})
}

func (s *Server) log(msg string, fields map[string]interface{}) {
	if len(fields) == 0 {
		log.Println(msg)
		return
	}
	log.Printf("%s | %v", msg, fields)
}

func requireEnv(key string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		log.Fatalf("environment variable %s is required. Run the scenario via 'vrooli scenario start <name>' so lifecycle exports it.", key)
	}
	return value
}

func (s *Server) qdrantURL() string {
	if s != nil && s.config != nil {
		if value := strings.TrimSpace(s.config.QdrantURL); value != "" {
			return value
		}
	}
	if value := strings.TrimSpace(os.Getenv("QDRANT_URL")); value != "" {
		return value
	}
	return "http://localhost:6333"
}

func (s *Server) qdrantAPIKey() string {
	if s != nil && s.config != nil {
		if value := strings.TrimSpace(s.config.QdrantAPIKey); value != "" {
			return value
		}
	}
	return strings.TrimSpace(os.Getenv("QDRANT_API_KEY"))
}

// loadDocsTuning reads the docs search tuning from the scenario-owned
// `.vrooli/search.json` SSOT (provider knowledge-observatory.docs). On a
// missing/malformed file it logs and falls back to the typed DocCorpusTuning
// preset — whose values are exactly what the committed file holds — so docs
// search degrades to its measured-best baseline rather than failing to boot.
func (s *Server) loadDocsTuning() pkg.TuningConfig {
	path := filepath.Join(s.config.ScenariosRoot, "knowledge-observatory", ".vrooli", "search.json")
	file, err := pkg.LoadSearchFile(path)
	if err != nil {
		s.log("docs search tuning: falling back to DocCorpus preset", map[string]interface{}{"error": err.Error(), "path": path})
		return pkg.DocCorpusTuning()
	}
	provider, ok := file.Provider("knowledge-observatory.docs")
	if !ok {
		s.log("docs search tuning: provider missing, falling back to DocCorpus preset", map[string]interface{}{"path": path})
		return pkg.DocCorpusTuning()
	}
	tuning := provider.ResolvedTuning()
	// KO's docs read+index path (internal/aisearch) is HYBRID BY CONSTRUCTION: the
	// indexer always builds a NewHybridBinding (dense + BM25 sparse) and the read
	// service always carries a sparse leg — there is no dense code path. So
	// tuning.engine is a fixed invariant for this provider, not a tunable axis
	// (KO also exposes no config_endpoint, so search-hub cannot sweep it). Enforce
	// the invariant loudly rather than silently honoring a value the engine can't
	// satisfy: an SSOT that says anything but "hybrid" (including the WithDefaults
	// "dense" fallback when the field is omitted) is corrected to hybrid with a
	// warning, so the running config can never diverge from what is actually built.
	if tuning.Engine != pkg.EngineHybrid {
		s.log("docs search tuning: engine pinned to hybrid (KO is hybrid by construction; SSOT value ignored)",
			map[string]interface{}{"ssot_engine": tuning.Engine, "path": path})
		tuning.Engine = pkg.EngineHybrid
	}
	return tuning
}

// selfRegisterSearch pushes KO's `knowledge-observatory.docs` provider to
// search-hub from the `.vrooli/search.json` SSOT. It is best-effort and blocks
// only its own goroutine; failures are logged inside searchregister.Register and
// returned as error-bearing Results (search-hub is optional).
func (s *Server) selfRegisterSearch() {
	path := filepath.Join(s.config.ScenariosRoot, "knowledge-observatory", ".vrooli", "search.json")
	searchregister.Register(context.Background(), searchregister.Config{
		ScenarioID:     "knowledge-observatory",
		SearchFilePath: path,
		Logger:         log.Default(),
		// Cache the control token search-hub mints so the reindex handler can
		// validate token-gated requests, and echo it on re-registration so a
		// different actor can't hijack the provider_id (mirrors cli-health).
		OnControlToken: func(_ string, token string) { s.searchToken.Set(token) },
		ControlToken:   func(string) string { return s.searchToken.Get() },
	})
}

func (s *Server) ollamaEmbeddingRole() string {
	if s != nil && s.config != nil {
		if value := strings.TrimSpace(s.config.OllamaEmbeddingRole); value != "" {
			return value
		}
	}
	if value := strings.TrimSpace(os.Getenv("OLLAMA_EMBEDDING_ROLE")); value != "" {
		return value
	}
	return "embedding.default"
}

func (s *Server) resourceQdrantCLI() string {
	if s != nil && s.config != nil {
		if value := strings.TrimSpace(s.config.ResourceQdrantCLI); value != "" {
			return value
		}
	}
	if value := strings.TrimSpace(os.Getenv("RESOURCE_QDRANT_CLI")); value != "" {
		return value
	}
	return "resource-qdrant"
}

func (s *Server) resourceCommandTimeout() time.Duration {
	if s == nil || s.config == nil || s.config.ResourceCommandTimeout <= 0 {
		return 5 * time.Second
	}
	return s.config.ResourceCommandTimeout
}

func (s *Server) execResourceQdrant(ctx context.Context, args ...string) ([]byte, error) {
	timeout := s.resourceCommandTimeout()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, s.resourceQdrantCLI(), args...)
	return cmd.Output()
}

// dbHandle exposes the underlying pool for consumers that need a *sql.DB, such
// as the health check. Routing decisions stay inside RoutedDB; this is only for
// liveness probing, which must always target the primary.
func (s *Server) dbHandle() *sql.DB {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Primary()
}
