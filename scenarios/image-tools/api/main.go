package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"image-tools/internal/access"
	internaladapters "image-tools/internal/adapters"
	internalai "image-tools/internal/ai"
	"image-tools/internal/aigateway"
	internalanalysis "image-tools/internal/analysis"
	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capacity"
	internalcleanup "image-tools/internal/cleanup"
	localdb "image-tools/internal/database"
	"image-tools/internal/entitlement"
	"image-tools/internal/evidence"
	"image-tools/internal/fetch"
	internalhosttool "image-tools/internal/hosttool"
	"image-tools/internal/jobactivity"
	"image-tools/internal/jobrunner"
	internaljobs "image-tools/internal/jobs"
	internalmeasures "image-tools/internal/measures"
	"image-tools/internal/modelenv"
	internalmodels "image-tools/internal/models"
	"image-tools/internal/modules"
	"image-tools/internal/opid"
	"image-tools/internal/provision"
	"image-tools/internal/pydeps"
	internalquality "image-tools/internal/quality"
	internalquarantine "image-tools/internal/quarantine"
	"image-tools/internal/safety"
	"image-tools/internal/server"
	"image-tools/internal/sidecar"
	"image-tools/internal/steps"
	"image-tools/internal/verdicts"
	"image-tools/internal/video"

	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/credential-authority-go/eventpublishing"

	sharedpolicy "github.com/vrooli/ai-provider-go/policy"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	adaptersH "image-tools/handlers/adapters"
	aiH "image-tools/handlers/ai"
	analysisH "image-tools/handlers/analysis"
	evidenceH "image-tools/handlers/api/evidence"
	libraryH "image-tools/handlers/api/library"
	measuresH "image-tools/handlers/api/measures"
	recipesH "image-tools/handlers/api/recipes"
	straysH "image-tools/handlers/api/strays"
	catalogH "image-tools/handlers/catalog"
	diffH "image-tools/handlers/diff"
	healthH "image-tools/handlers/health"
	jobsH "image-tools/handlers/jobs"
	looksH "image-tools/handlers/looks"
	modelsH "image-tools/handlers/models"
	opsH "image-tools/handlers/ops"
	preparationH "image-tools/handlers/preparation"
	qualityH "image-tools/handlers/quality"
	safetyH "image-tools/handlers/safety"
	selectionH "image-tools/handlers/selection"
	stepsH "image-tools/handlers/steps"
	internallibrary "image-tools/internal/library"

	internalstorage "image-tools/internal/storage"
)

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "image-tools"}) {
		return
	}
	// Register the installation's machine-activity identity after preflight
	// has decided which binary owns this process.
	eventpublishing.Register()
	mode, err := access.Mode(os.Getenv("VROOLI_AUTH_MODE"))
	if err != nil {
		log.Fatal(err)
	}

	// Image blobs persist under the api-core storage substrate (outside the
	// repo, shadow/variant aware), addressed by opaque keys — pixels never go
	// in SQLite. The ops domain stores op inputs/outputs here.
	blobNamespace, err := storage.ScenarioNamespace("image-tools")
	if err != nil {
		log.Fatalf("resolve image-tools storage namespace: %v", err)
	}
	primaryFileRoots, err := internalstorage.ResolvePaths(blobNamespace)
	if err != nil {
		log.Fatalf("file storage roots init failed: %v", err)
	}
	license, err := entitlement.Packaged(primaryFileRoots.StateDir)
	if err != nil {
		log.Fatalf("read desktop release settings: %v", err)
	}
	catalog, err := localdb.CatalogConfig(context.Background(), primaryFileRoots)
	if err != nil {
		log.Fatalf("catalog placement failed: %v", err)
	}
	db, err := database.Open(context.Background(), catalog)
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}
	configureTestPoolSchemas(db)

	bootCtx := context.Background()
	if err := internallibrary.Upgrade(bootCtx, db); err != nil {
		log.Fatalf("library upgrade: %v", err)
	}
	if err := database.ApplySchemas(bootCtx, db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	// Forward-only migrations run BETWEEN schema application and the drift check:
	// the declarative schema is the target shape, CREATE TABLE IF NOT EXISTS is a
	// no-op on an existing DB, and the migration performs what declarative DDL
	// cannot (drops, alters, backfills). See internal/database/migrations/.
	if err := localdb.Migrate(bootCtx, db); err != nil {
		log.Fatalf("schema migration failed: %v", err)
	}
	// Reconcile (not just verify): a column added to a declared table is replayed
	// as an additive ALTER TABLE ... ADD COLUMN, so a new column never needs a
	// hand-written migration. Anything not safely addable still fails boot loudly.
	if err := database.ReconcileDeclaredColumns(bootCtx, db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema drift check failed: %v", err)
	}

	// Load the validated model registry once (its seed-integrity invariants are
	// asserted here, so a bad seed fails loud at boot) and share it with the
	// models domain. Host hardware facts come through the root vrooli CLI.
	registry, err := internalmodels.Load()
	if err != nil {
		log.Fatalf("model registry load failed: %v", err)
	}
	// The conditioning-adapter catalog (LoRA / ControlNet / IP-Adapter) is the
	// sibling of the model registry; its seed-integrity invariants are likewise
	// asserted at boot so a bad seed fails loud here.
	adapterRegistry, err := internaladapters.Load()
	if err != nil {
		log.Fatalf("adapter registry load failed: %v", err)
	}
	runtimeCfg, err := loadRuntimeConfig()
	if err != nil {
		log.Fatalf("runtime configuration failed: %v", err)
	}
	probe := capabilities.NewCLIProbe()

	// The durable job Manager runs under a server-lifetime context so a client
	// disconnect never destroys in-flight work. Operation domains register their
	// execution handlers before the first admission or restart recovery.
	jobCtx, cancelJobs := context.WithCancel(context.Background())
	dispatcher := jobrunner.New(capacity.AdmitCPUWork)

	// Runtime measures (IMG-P0-012): the recorder captures op latency + queue-wait
	// + outcome for every finalized job via the Manager's OnComplete hook. Recorded
	// under the server-lifetime context so it is independent of any caller.
	registry.Evidence = evidence.New(db)
	measureRec := internalmeasures.NewRecorder(db)
	// The cloud routing policy is read once at boot; a malformed spending limit
	// stops the service rather than silently becoming a different limit. The AI
	// engine is built after the job manager (it needs the model store), so the
	// scheduler's re-route hook binds to it late.
	routeCfg, err := internalai.RouteConfigFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("cloud routing configuration failed: %v", err)
	}
	var aiEngine *internalai.Engine
	// Long jobs appear as machine activity (Planner's FYI lane). Publishing is
	// best effort and never blocks or fails a job.
	jobActivity := jobactivity.NewReporter(machineactivity.NewPublisher(jobCtx, jobactivity.Source))
	jobManager := internaljobs.New(db, internaljobs.Config{
		Runner: dispatcher.Run,
		Admit:  dispatcher.Admit,
		// Work that computed nothing is returned to the queue when the process
		// drains for a restart, and resumes from its stored payload afterwards.
		Resumable: dispatcher.Handles,
		// A download resumes from its staging directory, so a drain stops it
		// instead of waiting for it, and the next process continues it.
		Restartable: func(operation string) bool {
			return operation == internalmodels.InstallJobOperation || operation == internaladapters.InstallJobOperation
		},
		Reroute: func(ctx context.Context, job internaljobs.Job) (*internaljobs.Reroute, error) {
			return aiEngine.RerouteToCloud(ctx, job)
		},
		Clock:          schedule.System(),
		CPUWorkers:     runtimeCfg.CPUWorkers,
		NetworkWorkers: runtimeCfg.NetworkWorkers,
		OnChange:       jobActivity.Observe,
		OnComplete: func(job internaljobs.Job) {
			sample, trace := jobSampleAndTrace(job)
			ownerCtx := access.WithOwner(jobCtx, job.Owner)
			if job.TestMode {
				ownerCtx = database.WithTestMode(ownerCtx)
			}
			if err := registry.Evidence.ObserveQuality(ownerCtx, job.ID, job.ResultRef, job.Meta); err != nil {
				slog.Warn("quality evidence for job", "job", job.ID, "error", err)
			}
			if err := measureRec.RecordJobTrace(ownerCtx, trace); err != nil {
				slog.Warn("measures: trace job", "job", job.ID, "error", err)
			}
			if err := measureRec.RecordModelJobProfiles(ownerCtx, sample, job.ID, job.Meta); err != nil {
				slog.Warn("measures: model profiles for job", "job", job.ID, "error", err)
			}
		},
	})
	fileRoots := filerouting.New(primaryFileRoots)
	blobStore, err := internalstorage.NewWithRoutedRoots(primaryFileRoots, fileRoots)
	if err != nil {
		log.Fatalf("blob storage init failed: %v", err)
	}

	// Model weights live alongside the blob root (outside the repo): the blob
	// store roots at <dataDir>/blobs, so the models root is <dataDir>/models.
	// Explicit installs and job-time auto-acquisition (internal/modelstorage)
	// populate it; a missing model that cannot be acquired automatically is
	// refused at submit with an actionable hint rather than a doomed job.
	modelsRoot := filepath.Dir(blobStore.Root())
	// Containment: every cache and home variable of every model-loading process
	// is pinned under <modelsRoot>/cache, hubs run offline during jobs, and only
	// the governed acquisition step may fetch (internal/modelenv).
	if err := modelenv.SetRoot(modelsRoot); err != nil {
		log.Fatalf("model containment: %v", err)
	}
	modelenv.EnsureDirs()
	containment := modelenv.Describe()
	slog.Info("model environment initialized", "cache", containment.CacheRoot, "pins", len(containment.Pins), "inference", containment.Inference, "acquisition", containment.Acquisition)

	backendEnsurer := internalhosttool.NewEnsurer()
	pythonInterpreter, sidecarPath, ensureRuntime := pythonRuntime(primaryFileRoots.CacheDir, backendEnsurer)

	// Model management (IMG-P0-007): the Installer owns checksummed downloads,
	// disk-space checks, removal, and custom/local entries. Install state is
	// DB-backed (model_install) so modelInstalled reflects a completed download,
	// not just a stray directory. The Smoke gate runs an install-time load-smoke
	// (fetch → env → smoke) through the venv interpreter so an installed-but-broken
	// model fails the install instead of surfacing as a late job crash.
	modelUseGate := internalmodels.NewModelUseGate(modelsRoot)
	imageCapacity := capacity.NewLedgerBroker(&sharedcapacity.HostBroker{})
	defer imageCapacity.Close()
	// A previous process's warm residents (RAM and VRAM claims) outlive it when
	// its shutdown release timed out or it was killed; the ledger would keep that
	// memory refused until the claims' heartbeats lapse. Give back every resident
	// whose holder is gone, off the boot path so a slow ledger cannot delay it.
	go func() {
		ctx, cancel := context.WithTimeout(jobCtx, 2*time.Minute)
		defer cancel()
		released, err := imageCapacity.ReleaseOrphanedResidents(ctx)
		if err != nil {
			slog.Warn("capacity: orphaned resident reconciliation", "error", err)
		}
		if released > 0 {
			slog.Info("released orphaned capacity claims", "count", released)
		}
	}()
	// The shared policy evaluator reads the canonical operator-owned business
	// context on every evaluation, including execution-time rechecks and the
	// install/enable/pin lifecycle gate.
	rightsEvaluator := internalmodels.AdaptRightsEvaluator(sharedpolicy.NewDefaultRightsEvaluator(os.Getenv))
	installer := &internalmodels.Installer{
		Rights:        rightsEvaluator,
		Root:          modelsRoot,
		Reg:           registry,
		Custom:        internalmodels.NewCustomStore(db),
		State:         internalmodels.NewInstallStore(db),
		UseGate:       modelUseGate,
		Download:      fetch.HTTPDownloader{},
		RepoFetch:     &fetch.HFSnapshotFetcher{Python: pythonInterpreter},
		DiskAvail:     fetch.DefaultDiskAvail,
		DiskAdmission: imageCapacity,
		Smoke: &internalmodels.SmokeConfig{
			Python:     pythonInterpreter,
			PythonPath: sidecarPath,
			LockHash:   pydeps.LockHash(),
			Acquire:    sharedcapacity.AcquireScoped,
		},
		Build: &internalmodels.BuildConfig{
			Python:        pythonInterpreter,
			PythonPath:    sidecarPath,
			ReferenceONNX: filepath.Join(modelsRoot, "models", "big-lama", "lama_fp32.onnx"),
			Operations:    internalmodels.NewPlatformBuildOperationOwner(),
			Capacity: func(ctx context.Context) (internalmodels.BuildCapacityBroker, error) {
				return sharedcapacity.NewBroker(ctx, "")
			},
		},
	}
	registry.Installed = installer.Installed
	modelInstalled := func(id string) bool {
		return installer.Installed(context.Background(), id)
	}
	modelRuntimeReady := hostModelRuntimeReadiness(installer)

	// Adapter management mirrors model management: the Installer owns checksummed
	// downloads, disk-space checks, removal, and custom/imported entries, sharing
	// the same fetch spine and data root (<dataDir>/adapters/<id>). Install state
	// is DB-backed (adapter_install).
	adapterUseGate := &sharedcapacity.UseGate{Root: filepath.Join(modelsRoot, "adapters")}
	adapterInstaller := &internaladapters.Installer{
		UseGate:       adapterUseGate,
		Root:          modelsRoot,
		Reg:           adapterRegistry,
		Custom:        internaladapters.NewCustomStore(db),
		State:         internaladapters.NewInstallStore(db),
		Download:      fetch.HTTPDownloader{},
		RepoFetch:     &fetch.HFSnapshotFetcher{Python: pythonInterpreter},
		DiskAvail:     fetch.DefaultDiskAvail,
		DiskAdmission: imageCapacity,
	}

	// Conditioning seams the AI engine resolver uses to validate an adapter stack
	// against the chosen model (decision C2/C5): a merged (seed + custom) catalog
	// lookup, the enabled-state overlay, and the install check. The same adapter
	// root the installer uses (<dataDir>/adapters/<id>) is threaded so resolved
	// adapters carry their on-disk dir.
	adapterStore := internaladapters.NewStore(db)
	{
		customs, cErr := adapterInstaller.Custom.List(bootCtx)
		if cErr != nil {
			log.Fatalf("adapter override reconcile: list custom adapters: %v", cErr)
		}
		reconcileOverrides(bootCtx, "adapter", adapterStore, adapterRegistry.SeedState(customs))
	}
	adapterByID := func(id string) (internaladapters.Adapter, bool) {
		a, err := adapterInstaller.Resolve(context.Background(), id)
		return a, err == nil
	}
	adapterEnabled := func(ctx context.Context) (func(id string) bool, error) {
		overlay, lErr := adapterStore.LoadOverlay(ctx)
		if lErr != nil {
			return nil, lErr
		}
		return func(id string) bool {
			if a, ok := adapterByID(id); ok {
				return internaladapters.EffectiveEnabled(a, overlay)
			}
			return false
		}, nil
	}
	adapterInstalled := func(id string) bool {
		return adapterInstaller.Installed(context.Background(), id)
	}

	// The adapter-download runner: a durable CPU-lane job that fetches + verifies
	// an adapter's weights, emitting progress. AdaptersService.InstallAdapter
	// submits it.
	dispatcher.Register(internaladapters.InstallJobOperation, func(jobCtx context.Context, job internaljobs.Job, emit func(progress int, message string)) (internaljobs.Result, error) {
		var p internaladapters.InstallPayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return internaljobs.Result{}, fmt.Errorf("decode adapter install payload: %w", err)
		}
		rec, err := adapterInstaller.InstallForJob(jobCtx, p.AdapterID, job.ID, emit)
		if err != nil {
			return internaljobs.Result{}, err
		}
		return internaljobs.Result{Ref: rec.Path}, nil
	})

	opsH.RegisterParallaxRunner(dispatcher, blobStore)
	opsH.RegisterPrintPrepRunner(dispatcher, blobStore, internalstorage.DefaultGuard())

	// On-demand host-tool backend provisioning. The durable job shells
	// `vrooli host install <tool> --json` (the same compose-don't-reinvent path
	// capabilities uses for host inventory) so a missing generative backend can
	// be installed from the product with live progress and client-cancel safety.
	dispatcher.Register(internalhosttool.EnsureJobOperation, func(jobCtx context.Context, job internaljobs.Job, emit func(progress int, message string)) (internaljobs.Result, error) {
		var p internalhosttool.EnsurePayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return internaljobs.Result{}, fmt.Errorf("decode ensure payload: %w", err)
		}
		emit(5, "downloading "+p.Tool)
		st, err := backendEnsurer.Ensure(jobCtx, p.Tool)
		if err != nil {
			return internaljobs.Result{}, fmt.Errorf("ensure backend %q: %w", p.Tool, err)
		}
		if !st.GetOk() {
			return internaljobs.Result{}, fmt.Errorf("ensure backend %q: %s", p.Tool, strings.Join(st.GetNotes(), "; "))
		}
		emit(100, st.GetExecutionState())
		return internaljobs.Result{Ref: st.GetCommand()}, nil
	})

	// Backend provider registry: register the standalone AI backends and enforce
	// the headless tenet at boot (every AI op must have a non-ComfyUI provider).
	backendReg := backends.New()
	if err := internalai.RegisterProviders(backendReg, nil, nil, pythonInterpreter); err != nil {
		log.Fatalf("ai provider registration failed: %v", err)
	}
	if err := internalanalysis.RegisterBackendProviders(backendReg); err != nil {
		log.Fatalf("analysis provider registration failed: %v", err)
	}
	if err := backendReg.Validate(); err != nil {
		log.Fatalf("backend invariant failed: %v", err)
	}

	installer.BackendReadiness = func(ctx context.Context, model internalmodels.Model) error {
		if model.ServesOperation(video.GenerateOperation) {
			return internalai.NativeVideoRuntimeReady(ctx, model, probe)
		}
		for _, op := range model.Operations {
			available := false
			for _, provider := range backendReg.Providers(op) {
				if provider.Name() == model.Backend && provider.Available(ctx) {
					available = true
					break
				}
			}
			if !available {
				return fmt.Errorf("backend %s cannot currently serve %s", model.Backend, op)
			}
		}
		return nil
	}
	provisioner := &provision.Service{
		Installer: installer, EnsureRuntime: ensureRuntime, PythonInterpreter: pythonInterpreter,
		RuntimeNeeded: func(model internalmodels.Model) bool {
			tool, _ := internalai.HostToolForProvider(model.Backend)
			return model.Source.HasRepo() || tool == "uv" || model.Backend == "python-sidecar" || internalmodels.IsTransformersBackend(model.Backend)
		},
		EnsureBackend: func(ctx context.Context, model internalmodels.Model) error {
			tool, ok := internalai.HostToolForProvider(model.Backend)
			if model.ServesOperation(video.GenerateOperation) && model.Hardware.GPURequired {
				tool, ok = "sd-gpu", true
			}
			if !ok || tool == "uv" {
				return nil
			}
			status, err := backendEnsurer.Ensure(ctx, tool)
			if err != nil {
				return err
			}
			if !status.GetOk() {
				return fmt.Errorf("provision %s: %s", tool, strings.Join(status.GetNotes(), "; "))
			}
			return nil
		},
	}
	dispatcher.Register(provision.Operation, provisioner.Run)
	dispatcher.Register(internalmodels.InstallJobOperation, provisioner.InstallModel)

	// Model enabled-state overlay (SQLite over the seed defaults), re-read per
	// selection so runtime enable/disable changes take effect immediately.
	modelStore := internalmodels.NewStore(db)
	enabled := modelStore.LoadOverlay
	// A seed that moved on since an override was written wins over it (see
	// internal/catalogstate/overlay.go). The seed only changes with this binary,
	// so boot is when to apply the rule.
	{
		customs, cErr := installer.Custom.List(bootCtx)
		if cErr != nil {
			log.Fatalf("model override reconcile: list custom models: %v", cErr)
		}
		reconcileOverrides(bootCtx, "model", modelStore, registry.SeedState(customs))
	}
	verdictSvc, err := verdicts.NewService(db)
	if err != nil {
		log.Fatalf("verdict service init failed: %v", err)
	}

	// Per-operation default-model pins (settings surface): selection applies a
	// pin when a request gives no explicit override.
	opDefaults := internalmodels.NewOpDefaultStore(db)

	// Report idle weights as choices. Only confirmed removals may free them.
	modelStorage, err := newModelStorage(modelStorageDeps{
		root: modelsRoot, installer: installer, registry: registry, overlay: modelStore,
		usage: measureRec, jobs: jobManager, useGate: modelUseGate, rights: rightsEvaluator,
		db: db, installMBPerSecond: runtimeCfg.InstallMBPerSecond, floors: imageCapacity,
	})
	if err != nil {
		log.Fatalf("model storage init failed: %v", err)
	}

	// Responsible-Use policy and the declarative reviewer profile are resolved
	// before any reviewer or classifier is constructed, so enforcement, discovery
	// and the sidecar request all use the same object.
	safetyPolicy, err := safety.ResolvePolicyChecked()
	if err != nil {
		log.Fatalf("safety policy: %v", err)
	}
	reviewProfile := safetyPolicy.ReviewProfile
	quarantineToken := strings.TrimSpace(os.Getenv(safety.ReviewQuarantineTokenEnv))
	quarantineRetention := time.Duration(reviewProfile.QuarantineHours) * time.Hour
	if safetyPolicy.Tier == safety.TierPublic && quarantineToken == "" {
		quarantineRetention = 0
		slog.Warn("public deployment discards refused outputs because review access is unconfigured", "setting", safety.ReviewQuarantineTokenEnv)
	}
	quarantineStore := internalquarantine.New(db, blobStore, quarantineRetention)
	go internalquarantine.RunJanitor(jobCtx, quarantineStore, time.Hour, log.Default())
	var quarantineSink internalai.QuarantineFunc
	if quarantineStore.Enabled() {
		quarantineSink = func(ctx context.Context, item internalai.QuarantineItem, data []byte) (string, error) {
			return quarantineStore.Quarantine(ctx, internalquarantine.Item{
				JobID: item.JobID, OriginalRef: item.OriginalRef, ReasonCode: item.ReasonCode,
				SafetyReview: item.SafetyReview, Score: item.Score, Evidence: item.Evidence,
				Finding: item.Finding, MIME: item.MIME,
			}, data)
		}
	}

	// Analysis service (OCR / NSFW / probe). Its NSFW path also backs the AI
	// generation auto-scan hook.
	// The catalog selector is built further down (it needs the AI engine's GPU
	// rule); analysis asks it lazily, on each admitted run.
	var previewer *internalmodels.Previewer
	computeMaintenanceFile, err := schedule.MaintenancePath(nil)
	if err != nil {
		log.Fatalf("resolve shared compute maintenance file: %v", err)
	}
	analysisService, err := internalanalysis.NewService(internalanalysis.Config{
		MaintenanceFile: computeMaintenanceFile,
		SelectModel: func(ctx context.Context, operation string) (internalmodels.Model, error) {
			selection, _, err := previewer.Select(ctx, internalmodels.PreviewRequest{Operation: operation, AllowBYOK: false})
			if err != nil {
				return internalmodels.Model{}, err
			}
			return selection.Model, nil
		},
		AcquireCapacity: sharedcapacity.AcquireScoped,
		ModelReady:      installer.RuntimeReadiness,
		ModelRAMBytes: func(id string) (int64, error) {
			model, ok := registry.ByID(id)
			if !ok || model.Hardware.MinRAMGB <= 0 {
				return 0, fmt.Errorf("analysis model %s has no RAM budget", id)
			}
			return int64(model.Hardware.MinRAMGB) << 30, nil
		},
		ModelInstalled:  modelInstalled,
		AcquireModel:    modelStorage.EnsureInstalled,
		AcquireModelUse: modelUseGate.Acquire,
		ModelsRoot:      modelsRoot,
		PythonProgram:   pythonInterpreter,
		ReviewProfile:   reviewProfile,
		Logger:          log.Default(),
	})
	if err != nil {
		log.Fatalf("analysis service init failed: %v", err)
	}

	reporter := &analysisH.Reporter{Service: analysisService, Store: blobStore}
	for _, op := range internalanalysis.List() {
		dispatcher.Register(op.Name, reporter.Run)
		dispatcher.RegisterAdmission(op.Name, analysisService.Admit)
	}
	qualityRunner := &internalquality.Runner{Evaluator: &internalquality.Evaluator{
		Judge:      internalquality.NewGatewayJudge(),
		Perceptual: &internalquality.SidecarLPIPS{Python: pythonInterpreter, Backbone: filepath.Join(modelsRoot, "models", "lpips-alexnet", "alexnet-owt-7be5be79.pth")},
	}, Store: blobStore}
	dispatcher.Register(internalquality.Operation, qualityRunner.Run)
	dispatcher.RegisterAdmission(internalquality.Operation, internalquality.Admit)

	// AI engine: probe → hardware-fit model select → backend select → execute →
	// persist, with the optional NSFW auto-scan on generated output.
	// The bundled local reviewer is mandatory. An optional program can add refusals.
	additionalReviewer, err := safety.MinorReviewerFromEnvWithProfile(reviewProfile)
	if err != nil {
		log.Fatalf("%s: %v", safety.MinorSafetyEnv, err)
	}
	var reviewModels, reviewEscalationModels []string
	var minorReviewer safety.MinorReviewer
	{
		bundled, bundledErr := safety.NewBundledReviewerWithProfile(safety.BundledReviewerConfig{
			Python:      pythonInterpreter,
			SidecarPath: sidecarPath,
			ModelsRoot:  modelsRoot,
			Libraries:   sidecar.RuntimeLibraries(pythonInterpreter),
		}, reviewProfile)
		if bundledErr != nil {
			// Never run without the boundary: an unbuildable reviewer refuses every
			// image instead of silently disabling the review.
			slog.Warn("bundled minor-safety reviewer unavailable; generated images will be refused", "error", bundledErr)
			minorReviewer = safety.UnavailableReviewer(bundledErr)
		} else {
			// A sexual image with no readable face cannot be age-checked by the face
			// stages. A local vision model reads the whole body as a second opinion and
			// may clear it only as a confident adult; anything else stays refused.
			if reviewProfile.OnUnassessable == safety.UnassessableSecondOpinion {
				minorReviewer = safety.NewSecondOpinionReviewerWithProfile(bundled, aigateway.NewAgeJudgeWithProfile(aigateway.NewVisionClient(), reviewProfile.SecondOpinion), reviewProfile.SecondOpinion)
			} else {
				minorReviewer = bundled
			}
			reviewModels = reviewProfile.ClassifierIDs()
			reviewEscalationModels = reviewProfile.EscalationIDs()
		}
	}
	// The bundled review is mandatory. A site may add vetoes only.
	safetyGate := safety.NewGateFromPolicy(safetyPolicy)
	minorReviewer = safety.WithAdditionalReviewer(minorReviewer, additionalReviewer)
	safetyGate.SetMinorReviewer(minorReviewer)
	// The people check behind low-weight consent: a caption, tags, boxes or a
	// colourisation sent to a provider asks for consent only when the image shows
	// someone. Without a counter the requirement stands (fail closed).
	if faceCounter, faceErr := safety.NewBundledFaceCounterWithProfile(safety.BundledReviewerConfig{
		Python:      pythonInterpreter,
		SidecarPath: sidecarPath,
		ModelsRoot:  modelsRoot,
		Libraries:   sidecar.RuntimeLibraries(pythonInterpreter),
	}, reviewProfile); faceErr != nil {
		slog.Warn("face counter unavailable; cloud routes will ask for consent on every image", "error", faceErr)
	} else {
		safetyGate.SetFaceCounter(faceCounter)
	}
	// Discovery reads the gate's resolved policy so it reports the detector that
	// enforcement actually has, rather than the one the environment implied.
	safetyPolicy = safetyGate.Policy()

	decisions := &safety.Decisions{DB: db, Blobs: blobStore, Gate: safetyGate, ModelFacts: modelFacts(installer, rightsEvaluator), AdapterFacts: adapterFacts(adapterInstaller)}
	dispatcher.Decisions = decisions
	blobStore.BeforeWrite, blobStore.BeforeRead = decisions.BeginBlob, decisions.ReadBlob
	aiEngine, err = internalai.NewEngineWithRightsEvaluator(internalai.Deps{
		MaintenanceFile: computeMaintenanceFile,
		Registry:        registry,
		Backends:        backendReg,
		Probe:           probe,
		Store:           blobStore,
		Enabled:         enabled,
		DefaultOverride: opDefaults.Get,
		ModelInstalled:  modelInstalled,
		AutoAcquirable:  modelStorage.AutoAcquirable,
		Revalidatable:   modelStorage.Revalidatable,
		AcquireModel:    modelStorage.EnsureInstalled,
		InstallEstimateSeconds: func(sizeMBApprox int) int {
			return internalmodels.EstimateInstallSecondsAt(sizeMBApprox, runtimeCfg.InstallMBPerSecond)
		},
		ModelRuntimeReadiness: modelRuntimeReady,
		AcquireModelUse:       modelUseGate.Acquire,
		CustomModels:          installer.Custom.List,
		ModelsRoot:            modelsRoot,
		AdapterByID:           adapterByID,
		AdapterEnabled:        adapterEnabled,
		AdapterInstalled:      adapterInstalled,
		AcquireAdapterUse:     adapterUseGate.Acquire,
		PosePreprocessor:      analysisService.PoseMap,
		AdaptersRoot:          modelsRoot,
		AutoScan: func(ctx context.Context, img []byte) (internalai.ScanVerdict, error) {
			nsfw, score, err := analysisService.ScanNSFW(ctx, img)
			return internalai.ScanVerdict{NSFW: nsfw, Score: score}, err
		},
		ReviewOutput:           internalai.BatchReviewer(decisions),
		Quarantine:             quarantineSink,
		ReviewModels:           reviewModels,
		ReviewEscalationModels: reviewEscalationModels,
		Capacity:               imageCapacity,
		Disk:                   imageCapacity,
		Memory:                 capacity.AcquireLocalRAM,
		CPU:                    capacity.AcquireLocalCPU,
		Route:                  routeCfg,
		Gate:                   safetyGate,
		Jobs:                   jobManager,
		Logger:                 log.Default(),
	}, rightsEvaluator)
	if err != nil {
		log.Fatalf("ai engine init failed: %v", err)
	}
	videoReviewRAM, err := opsH.VideoReviewRAMBytes(os.Getenv("IMAGE_TOOLS_VIDEO_REVIEW_RAM_MIB"))
	if err != nil {
		log.Fatalf("IMAGE_TOOLS_VIDEO_REVIEW_RAM_MIB: %v", err)
	}
	clipModels := &opsH.ModeledClips{Engine: aiEngine, Profiles: make(map[string]internalai.ClipModelProfile), Python: pythonInterpreter, Gate: safetyGate,
		MaintenanceFile: computeMaintenanceFile, AdmitOCRGPU: aiEngine.AdmitClipOCRGPU, ReviewRAMBytes: videoReviewRAM}
	for operation, setting := range map[string]string{
		video.FaceSwapOperation:   "IMAGE_TOOLS_VIDEO_FACE_PROFILE",
		video.AppearanceOperation: "IMAGE_TOOLS_VIDEO_APPEARANCE_PROFILE",
		video.GenerateOperation:   "IMAGE_TOOLS_VIDEO_GENERATION_PROFILE",
		video.ContinueOperation:   "IMAGE_TOOLS_VIDEO_CONTINUATION_PROFILE",
		video.AnimateOperation:    "IMAGE_TOOLS_IMAGE_TO_VIDEO_PROFILE",
		video.SegmentOperation:    "IMAGE_TOOLS_VIDEO_SEGMENT_PROFILE",
		video.DeblurOperation:     "IMAGE_TOOLS_VIDEO_DEBLUR_PROFILE",
	} {
		raw := strings.TrimSpace(os.Getenv(setting))
		if raw == "" {
			continue
		}
		var profile internalai.ClipModelProfile
		if err := json.Unmarshal([]byte(raw), &profile); err != nil {
			log.Fatalf("%s: %v", setting, err)
		}
		if err := profile.Validate(operation); err != nil {
			log.Fatalf("%s: %v", setting, err)
		}
		clipModels.Profiles[operation] = profile
	}
	decisions.HoldReview = aiEngine.HoldReview
	decisions.AcquireReview = sharedcapacity.AcquireScoped
	decisions.ModelFor = func(op string) string { return clipModels.Profiles[op].ModelID }
	opsH.RegisterVideoRunner(dispatcher, blobStore, imageCapacity, safetyGate, clipModels, analysisService)
	// Register the AI op runners on the dispatcher (the jobs Manager fans its
	// single Runner out to these per-operation handlers).
	photoLibraryRepository := internallibrary.NewSQLRepository(db, db.Reader())
	decisions.SubjectLinked = photoLibraryRepository.SubjectLinked
	decisions.PeopleByHash = photoLibraryRepository.PeopleByHash
	decisions.PhotoFacts = photoLibraryRepository.PhotoFacts
	decisions.PhotoFactsByHash = photoLibraryRepository.PhotoFactsByHash
	for op, run := range aiEngine.BuildRunners() {
		dispatcher.Register(op, run)
		dispatcher.RegisterAdmission(op, aiEngine.Admit)
	}
	dispatcher.WrapAdmission(opid.ObjectDetection, libraryH.NewPetDetectionAdmission(photoLibraryRepository))
	// No work can enter the queue until every runner, admission check and
	// owner lookup is installed. Start recovers interrupted work synchronously.
	if err := jobManager.Start(jobCtx); err != nil {
		cancelJobs()
		log.Fatalf("job manager start failed: %v", err)
	}
	modelStorage.Start(jobCtx)
	// Owner retention for managed job outputs (storage entry job_outputs,
	// pruner "custom"): storage-manager defers this entry to the owner and
	// reads the enforcement receipt the loop writes. Desktop packages carry
	// the same owner manifest in the runtime's read-only catalog.
	var ownerManifest string
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		ownerManifest = filepath.Join(os.Getenv("VROOLI_RESOURCE_ROOT"), "scenarios", "image-tools", ".vrooli", "service.json")
	}
	if err := internalcleanup.StartOutputRetention(jobCtx, internalcleanup.RetentionConfig{
		ManifestPath: ownerManifest,
		Jobs:         jobManager,
		Store:        blobStore,
		CacheRoot:    primaryFileRoots.CacheDir,
		StartupDelay: 2 * time.Minute,
	}); err != nil {
		slog.Warn("output retention disabled", "error", err)
	}

	// Resume committed revisions only after their native jobs recover.
	photoLibrary := libraryH.NewHandler(photoLibraryRepository, blobStore, jobManager, analysisService)
	aiREST := aiH.NewRESTDeps(aiEngine, blobStore, jobManager, safetyGate, log.Default())
	photoLibrary.SetJobSubmitter(libraryH.NewStoredAIJobSubmitter(aiREST.SubmitStoredAI))
	photoLibrary.Local.Installed = modelInstalled
	photoLibrary.SetAnalysis(decisions.Lookup, decisions.Check)
	blobStore.OpenLinked = photoLibrary.OpenLinked
	go photoLibrary.RunSources(jobCtx)
	go photoLibrary.Work(safety.WithDecisions(jobCtx, decisions))
	stepEngine := &steps.Engine{
		BatchAllowed: license.AllowsBatch,
		DB:           db, Blobs: blobStore, Guard: internalstorage.DefaultGuard(), Jobs: jobManager, Photos: photoLibraryRepository,
		Lifetime: jobCtx, AI: aiREST.SubmitStep, SelectAI: aiREST.SelectStep, Video: opsH.ClipSteps(jobManager, blobStore, clipModels),
		VideoModel: func(op string) string { return clipModels.Profiles[op].ModelID },
		KeepMade:   photoLibrary.KeepMade, ProtectMade: photoLibrary.ProtectMade,
		ResumeContext: func(ctx context.Context) context.Context { return safety.WithDecisions(ctx, decisions) },
		AdapterDigest: func(id string) string {
			adapter, ok := adapterByID(id)
			if !ok {
				return ""
			}
			raw, _ := json.Marshal(adapter.Source)
			return string(raw)
		},
		ModelDigest: func(id string) string {
			model, ok := aiEngine.ModelByID(id)
			if !ok {
				return ""
			}
			raw, _ := json.Marshal(model.Source)
			return string(raw)
		},
	}
	lookStore := looksH.ToolStore(stepEngine)
	if err := lookStore.Import(jobCtx); err != nil {
		cancelJobs()
		log.Fatalf("open saved tools: %v", err)
	}
	if err := stepEngine.Recover(jobCtx); err != nil {
		cancelJobs()
		log.Fatalf("resume edits: %v", err)
	}

	// Non-critical health summary: an enabled model whose install-time load-smoke
	// FAILED (installed but not runnable) degrades /health so the standard probe
	// surfaces it; the transient env-not-provisioned state (venv still building)
	// is intentionally not a degrade.
	healthModelRuntime := func(ctx context.Context) error {
		catalog := registry.Models()
		enabled := make([]internalmodels.Model, 0, len(catalog))
		for _, model := range catalog {
			if internalmodels.EffectiveEnabled(model, nil) {
				enabled = append(enabled, model)
			}
		}
		runtime, err := installer.DoctorRuntimeReport(ctx, enabled, nil)
		if err != nil {
			return fmt.Errorf("enabled model lifecycle unavailable: %w", err)
		}
		var failed []string
		for _, f := range runtime.Findings {
			if f.Code == "enabled_model_smoke_failed" {
				failed = append(failed, f.ModelID)
			}
		}
		if len(failed) > 0 {
			return fmt.Errorf("%d enabled model(s) failed load-smoke (installed but not runnable): %s",
				len(failed), strings.Join(failed, ", "))
		}
		return nil
	}

	// One selection preview for every read surface: `models select`, the model
	// picker's selected marker and `ai list` all ask it, so none can show a
	// default a submit would not run.
	previewer = &internalmodels.Previewer{
		Registry:           registry,
		Probe:              probe,
		Overlay:            modelStore.LoadOverlay,
		Customs:            installer.Custom.List,
		Pin:                opDefaults.Get,
		RightsEvaluator:    rightsEvaluator,
		CapacityManagedGPU: aiEngine.CapacityManagedGPU(),
	}

	strayScanner, err := newStrayScanner(modelsRoot, installer, adapterInstaller, imageCapacity)
	if err != nil {
		log.Fatalf("model containment scan init failed: %v", err)
	}
	go func() {
		if err := strayScanner.RecoverPreviousBootAdoptions(jobCtx); err != nil {
			slog.Warn("model adoption recovery incomplete", "error", err)
		}
	}()
	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "image-tools-api", "1.0.0", healthModelRuntime),
		adaptersH.Module(db, adapterRegistry, registry, adapterInstaller, jobManager, func(sizeMBApprox int) int {
			return internaladapters.EstimateInstallSeconds(sizeMBApprox)
		}, log.Default()),
		aiH.ModuleWithDeps(previewer, verdictSvc, aiREST),
		analysisH.Module(analysisService, blobStore, jobManager, log.Default()),
		catalogH.Module(blobStore, stepEngine),
		internalcleanup.Module(internalcleanup.Deps{Jobs: jobManager, Store: blobStore}),
		diffH.Module(blobStore, jobManager, log.Default()),
		jobsH.Module(jobManager, verdictSvc.Ratings, log.Default()),
		libraryH.Module(photoLibrary),
		looksH.Module(lookStore, blobStore, log.Default()),
		measuresH.Module(measureRec),
		evidenceH.Module(previewer, jobManager, provisioner.SetupBytes),
		preparationH.Module(db, blobStore),
		qualityH.Module(blobStore, jobManager),
		modelsH.Module(db, registry, previewer, verdictSvc, probe, installer, backendReg, jobManager, func(sizeMBApprox int) int {
			return internalmodels.EstimateInstallSecondsAt(sizeMBApprox, runtimeCfg.InstallMBPerSecond)
		}, backendEnsurer, modelsH.AdapterSeams{
			ByID:      adapterByID,
			Enabled:   adapterEnabled,
			Installed: adapterInstalled,
		}, rightsEvaluator, modelStorage, aiEngine.CapacityManagedGPU(), explainConsent(safetyGate), log.Default()),
		opsH.Module(blobStore, jobManager, imageCapacity, log.Default(), clipModels),
		recipesH.Module(stepEngine),
		stepsH.Module(stepEngine),
		entitlement.Module(license),
		safetyH.ModuleWithDeps(safetyH.Deps{
			Decisions:    decisions,
			Policy:       safetyPolicy,
			Feedback:     safety.NewFeedbackStore(db),
			Quarantine:   quarantineStore,
			Jobs:         jobManager,
			RequireAdmin: safetyPolicy.Tier == safety.TierPublic,
			AdminToken:   quarantineToken,
			Health:       safetyGate.ReviewerHealth,
			Logger:       log.Default(),
		}),
		selectionH.Module(blobStore, jobManager, stepEngine.ReadImage, log.Default()),
		straysH.Module(strayScanner, imageCapacity, log.Default()),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool and file roots without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, db, fileRoots)
	rootMux.Handle("/", decisionContext(srv.Handler(), decisions))

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	// Guest state protects the installation across tabs and routing changes.
	// A request cannot escape it by selecting a development test pool.
	handler := apihttp.TestModeMiddleware(access.New(db.Primary(), mode).Handler(rootMux))

	serverConfig := apiserver.Config{
		Handler: handler,
		// A restart drain waits only for jobs that are computing (reported with
		// their progress); waiting jobs go back on the queue.
		LifecycleHooks: jobDrainHooks(jobManager),
		Cleanup: func(ctx context.Context) error {
			// Stop the job manager (waits for in-flight jobs to observe
			// cancellation) and release its server-lifetime context before
			// closing the database.
			jobManager.Close()
			cancelJobs()
			if err := backendReg.Close(); err != nil {
				slog.Warn("backend cleanup", "error", err)
			}
			return db.Close()
		},
	}
	sharedAuth, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	serverConfig.Authentication = &sharedAuth
	if mode == access.Home {
		// Never expose the home fallback, even when a fleet-wide bind
		// address was inherited. The UI relay follows the same rule.
		serverConfig.BindAddress = "127.0.0.1"
		// The desktop supervisor owns private discovery. A packaged app
		// must never claim the local stack's CLI socket or serve its data.
		if localhttp.Supported && os.Getenv("VROOLI_DESKTOP_MODE") != "true" {
			serverConfig.LocalOwnerSocket = localhttp.ScenarioNamespace("image-tools")
		}
	}
	if err := apiserver.Run(serverConfig); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

// configureTestPoolSchemas applies the same domain-owned schema providers to
// each leased database before routed requests can reach it.
func configureTestPoolSchemas(db *database.RoutedDB) {
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		if err := internallibrary.Upgrade(ctx, pool); err != nil {
			return err
		}
		if err := database.EnsureSchemas(ctx, pool, modules.AllSchemas()...); err != nil {
			return err
		}
		return internaljobs.EnsureOwnerIndexes(ctx, pool)
	})
}
