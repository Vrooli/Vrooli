package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	internaladapters "image-tools/internal/adapters"
	internalai "image-tools/internal/ai"
	"image-tools/internal/aigateway"
	internalanalysis "image-tools/internal/analysis"
	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capacity"
	"image-tools/internal/catalogstate"
	internalcleanup "image-tools/internal/cleanup"
	localdb "image-tools/internal/database"
	"image-tools/internal/diskpolicy"
	"image-tools/internal/fetch"
	internalhosttool "image-tools/internal/hosttool"
	"image-tools/internal/jobactivity"
	"image-tools/internal/jobrunner"
	internaljobs "image-tools/internal/jobs"
	internalmeasures "image-tools/internal/measures"
	"image-tools/internal/modelenv"
	internalmodels "image-tools/internal/models"
	"image-tools/internal/modelstorage"
	"image-tools/internal/modules"
	"image-tools/internal/provision"
	"image-tools/internal/pydeps"
	internalquality "image-tools/internal/quality"
	internalquarantine "image-tools/internal/quarantine"
	"image-tools/internal/safety"
	"image-tools/internal/server"
	"image-tools/internal/sidecar"
	"image-tools/internal/verdicts"
	"image-tools/internal/video"

	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/pyenv-go"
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
	_ "modernc.org/sqlite"

	adaptersH "image-tools/handlers/adapters"
	aiH "image-tools/handlers/ai"
	analysisH "image-tools/handlers/analysis"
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
	internallibrary "image-tools/internal/library"

	internalstorage "image-tools/internal/storage"

	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
)

const (
	cpuWorkersEnv         = "IMAGE_TOOLS_CPU_WORKERS"
	networkWorkersEnv     = "IMAGE_TOOLS_NETWORK_WORKERS"
	installMBPerSecondEnv = "IMAGE_TOOLS_INSTALL_MB_PER_SECOND"
	defaultCPUWorkers     = 4
	minCPUWorkers         = 1
	maxCPUWorkers         = 32
	defaultNetworkWorkers = 4
	minNetworkWorkers     = 1
	maxNetworkWorkers     = 32
	minInstallMBPerSecond = 1
	maxInstallMBPerSecond = 10000
)

type runtimeConfig struct {
	CPUWorkers         int
	NetworkWorkers     int
	InstallMBPerSecond int
}

func loadRuntimeConfig() (runtimeConfig, error) {
	cpuWorkers, err := intFromEnv(cpuWorkersEnv, defaultCPUWorkers, minCPUWorkers, maxCPUWorkers)
	if err != nil {
		return runtimeConfig{}, err
	}
	networkWorkers, err := intFromEnv(networkWorkersEnv, defaultNetworkWorkers, minNetworkWorkers, maxNetworkWorkers)
	if err != nil {
		return runtimeConfig{}, err
	}
	installMBPerSecond, err := intFromEnv(installMBPerSecondEnv, internalmodels.DefaultInstallMBPerSecond, minInstallMBPerSecond, maxInstallMBPerSecond)
	if err != nil {
		return runtimeConfig{}, err
	}
	return runtimeConfig{CPUWorkers: cpuWorkers, NetworkWorkers: networkWorkers, InstallMBPerSecond: installMBPerSecond}, nil
}

func intFromEnv(name string, def, min, max int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	if v < min || v > max {
		return 0, fmt.Errorf("%s must be between %d and %d", name, min, max)
	}
	return v, nil
}

// jobDurationMS is a finalized job's run wall-clock (StartedAt → FinishedAt) in
// milliseconds, or 0 when timing is incomplete.
func jobDurationMS(j internaljobs.Job) int64 {
	if j.StartedAt == nil || j.FinishedAt == nil {
		return 0
	}
	return j.FinishedAt.Sub(*j.StartedAt).Milliseconds()
}

// jobQueueMS is a job's queue wait (CreatedAt → StartedAt) in milliseconds.
func jobQueueMS(j internaljobs.Job) int64 {
	if j.StartedAt == nil {
		return 0
	}
	return j.StartedAt.Sub(j.CreatedAt).Milliseconds()
}

func jobSampleAndTrace(j internaljobs.Job) (internalmeasures.Sample, internalmeasures.JobTrace) {
	durationMS := jobDurationMS(j)
	queueMS := jobQueueMS(j)
	sample := internalmeasures.Sample{
		Operation:   j.Operation,
		State:       string(j.State),
		DurationMS:  durationMS,
		QueueWaitMS: queueMS,
	}
	trace := internalmeasures.JobTrace{
		JobID:       j.ID,
		Operation:   j.Operation,
		Lane:        string(j.Lane),
		State:       string(j.State),
		DurationMS:  durationMS,
		QueueWaitMS: queueMS,
		ResultRef:   j.ResultRef,
		Error:       j.Error,
		FailureKind: j.Meta[internaljobs.MetaFailureKind],
	}

	var payload internalai.Payload
	if err := json.Unmarshal(j.Payload, &payload); err == nil {
		if payload.Operation != "" {
			sample.Operation = payload.Operation
			trace.Operation = payload.Operation
		}
		sample.ModelID = payload.ModelID
		sample.Tier = payload.Tier
		sample.FallbackUsed = payload.GPU && payload.Tier != "" && payload.Tier != backends.TierLocalGPU.String()
		trace.ModelID = payload.ModelID
		trace.Backend = payload.Backend
		trace.Tier = payload.Tier
	}

	return sample, trace
}

func main() {
	// Domain events (machine activity) present image-tools' operator-issued
	// event-publisher identity once it exists; until then they publish as before.
	eventpublishing.Register()
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "image-tools"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "image-tools",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}
	configureTestPoolSchemas(db)

	bootCtx := context.Background()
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
	// execution handlers on the dispatcher; in Phase 1 none are registered yet,
	// so a submitted job for an unknown op fails cleanly (and nothing submits).
	jobCtx, cancelJobs := context.WithCancel(context.Background())
	dispatcher := jobrunner.New(capacity.AdmitCPUWork)

	// Runtime measures (IMG-P0-012): the recorder captures op latency + queue-wait
	// + outcome for every finalized job via the Manager's OnComplete hook. Recorded
	// under the server-lifetime context so it is independent of any caller.
	measureRec := internalmeasures.NewRecorder(db)
	// The cloud routing policy is read once at boot; a malformed spending limit
	// stops the service rather than silently becoming a different limit. The AI
	// engine is built after the job manager (it needs the model store), so the
	// scheduler's re-route hook binds to it late.
	routeCfg, err := internalai.RouteConfigFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("cloud routing configuration failed: %v", err)
	}
	var rerouteEngine atomic.Pointer[internalai.Engine]
	// Long jobs appear as machine activity (Planner's FYI lane). Publishing is
	// best effort and never blocks or fails a job.
	jobActivity := jobactivity.NewReporter(machineactivity.NewPublisher(jobCtx, jobactivity.Source))
	jobManager := internaljobs.New(db, internaljobs.Config{
		Runner: dispatcher.Run,
		Admit:  dispatcher.Admit,
		// Work that computed nothing is returned to the queue when the process
		// drains for a restart, and resumes from its stored payload afterwards.
		Resumable: dispatcher.Handles,
		// Operation handlers register after Start, so jobs a previous process
		// left behind are settled by Recover once every handler is known.
		DeferRecovery: true,
		// A download resumes from its staging directory, so a drain stops it
		// instead of waiting for it, and the next process continues it.
		Restartable: func(operation string) bool {
			return operation == internalmodels.InstallJobOperation || operation == internaladapters.InstallJobOperation || operation == internallibrary.PhotoThumbnailOperation
		},
		Reroute: func(ctx context.Context, job internaljobs.Job) (*internaljobs.Reroute, error) {
			engine := rerouteEngine.Load()
			if engine == nil {
				return nil, nil
			}
			return engine.RerouteToCloud(ctx, job)
		},
		Clock:          schedule.System(),
		CPUWorkers:     runtimeCfg.CPUWorkers,
		NetworkWorkers: runtimeCfg.NetworkWorkers,
		OnChange:       jobActivity.Observe,
		OnComplete: func(job internaljobs.Job) {
			sample, trace := jobSampleAndTrace(job)
			if err := measureRec.Record(jobCtx, sample); err != nil {
				log.Printf("measures: observe job %s: %v", job.ID, err)
			}
			if err := measureRec.RecordJobTrace(jobCtx, trace); err != nil {
				log.Printf("measures: trace job %s: %v", job.ID, err)
			}
			if err := measureRec.RecordModelJobProfiles(jobCtx, sample, job.ID, job.Meta); err != nil {
				log.Printf("measures: model profiles for job %s: %v", job.ID, err)
			}
		},
	})
	if err := jobManager.Start(jobCtx); err != nil {
		cancelJobs()
		log.Fatalf("job manager start failed: %v", err)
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
	fileRoots := filerouting.New(primaryFileRoots)
	blobStore, err := internalstorage.NewWithRoutedRoots(primaryFileRoots, fileRoots)
	if err != nil {
		log.Fatalf("blob storage init failed: %v", err)
	}
	// Owner retention for managed job outputs (storage entry job_outputs,
	// pruner "custom"): storage-manager defers this entry to the owner and
	// reads the enforcement receipt the loop writes. The budget comes from
	// .vrooli/service.json, discovered from the working directory.
	if err := internalcleanup.StartOutputRetention(jobCtx, internalcleanup.RetentionConfig{
		Jobs:         jobManager,
		Store:        blobStore,
		CacheRoot:    primaryFileRoots.CacheDir,
		StartupDelay: 2 * time.Minute,
	}); err != nil {
		log.Printf("WARNING: output retention disabled: %v", err)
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
	log.Printf("model containment: %d cache variables pinned under %s; inference runs with %s; governed acquisition runs with %s", len(containment.Pins), containment.CacheRoot, strings.Join(containment.Inference, " "), strings.Join(containment.Acquisition, " "))

	// Materialize the embedded Python sidecar (image_tools_sidecar) under the
	// cache dir and put it on PYTHONPATH, so the onnxruntime backend's
	// `python3 -m image_tools_sidecar.<op>` invocations resolve regardless of the
	// process working directory. The runtime packages it imports (onnxruntime,
	// Pillow, numpy) are host provisioning — see docs/reference/backends.md.
	runtimeRoot := primaryFileRoots.CacheDir
	var sidecarPath string
	if p, scErr := sidecar.EnsureOnPath(filepath.Join(runtimeRoot, "sidecar")); scErr != nil {
		log.Printf("WARNING: sidecar materialize failed (%v); onnxruntime AI ops will be unavailable", scErr)
	} else {
		sidecarPath = p
		log.Printf("sidecar ready on PYTHONPATH: %s", sidecarPath)
	}

	// Runtime paths are stable before installation, so providers become usable
	// immediately when provisioning finishes without an API restart.
	backendEnsurer := internalhosttool.NewEnsurer()
	venvDir := filepath.Join(runtimeRoot, "pyenv")
	pythonInterpreter := pyenv.InterpreterPath(venvDir)
	runtimeSerial := make(chan struct{}, 1)
	ensureRuntime := func(ctx context.Context, emit func(int, string)) error {
		select {
		case runtimeSerial <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		defer func() { <-runtimeSerial }()
		if _, err := exec.LookPath("uv"); err != nil {
			status, err := backendEnsurer.Ensure(ctx, "uv")
			if err != nil {
				return err
			}
			if !status.GetOk() {
				return fmt.Errorf("provision uv: %s", strings.Join(status.GetNotes(), "; "))
			}
		}
		lockPath, err := pydeps.Materialize(runtimeRoot)
		if err != nil {
			return err
		}
		emit(0, "preparing locked Python runtime")
		_, err = pyenv.Ensure(ctx, pyenv.Spec{VenvDir: venvDir, LockFile: lockPath}, nil)
		return err
	}
	if _, err := exec.LookPath("uv"); err == nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			if err := ensureRuntime(ctx, func(int, string) {}); err != nil {
				log.Printf("Python runtime needs preparation: %v; run image-tools provision --wait", err)
			}
		}()
	}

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
			log.Printf("capacity: orphaned resident reconciliation: %v", err)
		}
		if released > 0 {
			log.Printf("capacity: released %d orphaned resident claim(s) of a previous process", released)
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
	modelInstalled := func(id string) bool {
		return installer.Installed(context.Background(), id)
	}
	modelRuntimeReady := hostModelRuntimeReadiness(installer)

	// The model-download runner: a durable CPU-lane job that fetches + verifies a
	// model's weights, emitting progress. ModelsService.InstallModel submits it.
	dispatcher.Register(internalmodels.InstallJobOperation, func(jobCtx context.Context, job internaljobs.Job, emit func(progress int, message string)) (internaljobs.Result, error) {
		var p internalmodels.InstallPayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return internaljobs.Result{}, fmt.Errorf("decode install payload: %w", err)
		}
		rec, err := installer.InstallForJob(jobCtx, p.ModelID, job.ID, emit)
		if err != nil {
			return internaljobs.Result{}, err
		}
		return internaljobs.Result{Ref: rec.Path}, nil
	})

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
		Installer: installer, EnsureRuntime: ensureRuntime,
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

	// Model-weight storage lifecycle: jobs acquire missing governed weights on
	// demand, and an adaptive policy offloads idle weights as free-disk
	// headroom above the shared floor shrinks (see docs/internal/DECISIONS.md).
	modelStorage, err := newModelStorage(modelStorageDeps{
		root: modelsRoot, installer: installer, registry: registry, overlay: modelStore,
		usage: measureRec, jobs: jobManager, useGate: modelUseGate, rights: rightsEvaluator,
		db: db, installMBPerSecond: runtimeCfg.InstallMBPerSecond, floors: imageCapacity,
	})
	if err != nil {
		log.Fatalf("model storage init failed: %v", err)
	}
	modelStorage.Start(jobCtx)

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
		log.Printf("safety: public deployment has no %s; refused outputs will be deleted instead of quarantined for review", safety.ReviewQuarantineTokenEnv)
	}
	quarantineStore := internalquarantine.New(db.Primary(), blobStore, quarantineRetention)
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

	for _, op := range internalanalysis.List() {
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
	// The minor-safety boundary is enforced on every tier by the reviewer the scenario
	// bundles (the configured classifier ensemble + face detector + age model, all
	// local and CPU-only).
	// IMAGE_TOOLS_MINOR_SAFETY_CMD replaces it with an operator-supplied program that
	// speaks the same contract. Either way every generated image is reviewed, the
	// refused bytes are deleted, and the profile decides whether the job fails
	// (fail_job) or returns the remaining variations (drop_variation); a reviewer
	// that cannot run fails closed.
	minorReviewer, err := safety.MinorReviewerFromEnvWithProfile(reviewProfile)
	if err != nil {
		log.Fatalf("%s: %v", safety.MinorSafetyEnv, err)
	}
	var reviewModels, reviewEscalationModels []string
	if minorReviewer == nil {
		bundled, bundledErr := safety.NewBundledReviewerWithProfile(safety.BundledReviewerConfig{
			Python:      pythonInterpreter,
			SidecarPath: sidecarPath,
			ModelsRoot:  modelsRoot,
			Libraries:   sidecar.RuntimeLibraries(pythonInterpreter),
		}, reviewProfile)
		if bundledErr != nil {
			// Never run without the boundary: an unbuildable reviewer refuses every
			// image instead of silently disabling the review.
			log.Printf("WARNING: bundled minor-safety reviewer unavailable (%v); generated images will be refused", bundledErr)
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
	// Responsible-Use deployment gate (IMG-P1-015): the tier is chosen at deploy
	// time (IMAGE_TOOLS_DEPLOYMENT_TIER), defaulting to local/unrestricted, and
	// each harm-protection control can be overridden individually
	// (IMAGE_TOOLS_REQUIRE_CONSENT / _NSFW_SCAN / _REQUIRE_PROVENANCE /
	// _RATE_LIMIT_PER_MIN). The same resolved policy drives enforcement (the gate
	// on the AI submit edge) and discovery (SafetyService.GetPolicy), so the two
	// cannot disagree.
	safetyGate := safety.NewGateFromPolicy(safetyPolicy, safety.NewConsentLog(db.Primary()))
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
		log.Printf("WARNING: face counter unavailable (%v); cloud routes will ask for consent on every image", faceErr)
	} else {
		safetyGate.SetFaceCounter(faceCounter)
	}
	// Discovery reads the gate's resolved policy so it reports the detector that
	// enforcement actually has, rather than the one the environment implied.
	safetyPolicy = safetyGate.Policy()

	aiEngine, err := internalai.NewEngineWithRightsEvaluator(internalai.Deps{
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
		ReviewOutput:           minorOutputReviewer(minorReviewer, reviewProfile),
		Quarantine:             quarantineSink,
		ReviewModels:           reviewModels,
		ReviewEscalationModels: reviewEscalationModels,
		Capacity:               imageCapacity,
		Disk:                   imageCapacity,
		Memory:                 capacity.AcquireLocalRAM,
		CPU:                    capacity.AcquireLocalCPU,
		Route:                  routeCfg,
		RouteConsent:           routeConsent(safetyGate),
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
	opsH.RegisterVideoRunner(dispatcher, blobStore, imageCapacity, safetyGate, clipModels, analysisService)
	rerouteEngine.Store(aiEngine)
	// Register the AI op runners on the dispatcher (the jobs Manager fans its
	// single Runner out to these per-operation handlers).
	photoLibraryRepository := internallibrary.NewSQLRepository(db)
	thumbnailIndexer := internallibrary.NewThumbnailIndexer(photoLibraryRepository, blobStore, internalstorage.DefaultGuard())
	dispatcher.Register(internallibrary.PhotoThumbnailOperation, func(jobCtx context.Context, job internaljobs.Job, emit func(progress int, message string)) (internaljobs.Result, error) {
		var payload struct {
			RunID string `json:"run_id"`
		}
		if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.RunID == "" {
			return internaljobs.Result{}, fmt.Errorf("invalid thumbnail index payload")
		}
		err := thumbnailIndexer.Run(jobCtx, payload.RunID, emit)
		if err != nil && jobCtx.Err() == nil {
			_ = photoLibraryRepository.FailThumbnailIndexRun(context.Background(), payload.RunID, "worker_failed")
		}
		return internaljobs.Result{}, err
	})
	for op, run := range aiEngine.BuildRunners() {
		dispatcher.Register(op, run)
		dispatcher.RegisterAdmission(op, aiEngine.Admit)
	}
	dispatcher.WrapAdmission("object_detection", libraryH.NewPetDetectionAdmission(photoLibraryRepository))
	// Every operation handler is registered: settle the jobs the previous
	// process left queued, admitting or running (see jobs.Manager.Recover).
	if err := jobManager.Recover(); err != nil {
		cancelJobs()
		log.Fatalf("job recovery failed: %v", err)
	}
	// Recipes reconcile only after every native child runner has recovered. The
	// coordinator submits AI and deterministic ops children through their owning
	// admission paths, while the parent workflow keeps its own durable lineage.
	aiREST := aiH.NewRESTDeps(aiEngine, blobStore, jobManager, safetyGate, log.Default())
	submitPrintPrep := func(ctx context.Context, operationID, inputRef string, params *opsv1.OpParams) (internaljobs.Job, error) {
		return opsH.SubmitStoredPrintPrep(ctx, jobManager, blobStore, internalstorage.DefaultGuard(), operationID, inputRef, params)
	}
	recipeCoordinator := recipesH.NewCoordinator(db, jobManager, aiREST.SubmitStoredAI, submitPrintPrep)
	recipeCoordinator.Reconcile(jobCtx)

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
			log.Printf("model adoption recovery incomplete: %v", err)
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
		catalogH.Module(),
		internalcleanup.Module(internalcleanup.Deps{Jobs: jobManager, Store: blobStore}),
		diffH.Module(blobStore, jobManager, log.Default()),
		jobsH.Module(jobManager, verdictSvc.Ratings, log.Default()),
		libraryH.Module(photoLibraryRepository, blobStore, jobManager, libraryH.NewYuNetFaceDetector(analysisService), libraryH.NewStoredAIJobSubmitter(aiREST.SubmitStoredAI)),
		looksH.Module(db, blobStore, log.Default()),
		measuresH.Module(measureRec),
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
		recipesH.ModuleWithCoordinator(recipeCoordinator),
		safetyH.ModuleWithDeps(safetyH.Deps{
			Policy:       safetyPolicy,
			Feedback:     safety.NewFeedbackStore(db.Primary()),
			Quarantine:   quarantineStore,
			Jobs:         jobManager,
			RequireAdmin: safetyPolicy.Tier == safety.TierPublic,
			AdminToken:   quarantineToken,
			Health:       safetyGate.ReviewerHealth,
			Logger:       log.Default(),
		}),
		selectionH.Module(blobStore, jobManager, log.Default()),
		straysH.Module(strayScanner, imageCapacity, log.Default()),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool and file roots without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, db, fileRoots)
	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(rootMux)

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
				log.Printf("backend cleanup: %v", err)
			}
			return db.Close()
		},
	}
	sharedAuth, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	serverConfig.Authentication = &sharedAuth
	if localhttp.Supported {
		serverConfig.LocalOwnerSocket = localhttp.ScenarioNamespace("image-tools")
	}
	if err := apiserver.Run(serverConfig); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

// configureTestPoolSchemas applies the same domain-owned schema providers to
// each leased database before routed requests can reach it.
func configureTestPoolSchemas(db *database.RoutedDB) {
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		return database.EnsureSchemas(ctx, pool, modules.AllSchemas()...)
	})
}

type modelStorageDeps struct {
	root      string
	installer *internalmodels.Installer
	registry  *internalmodels.Registry
	overlay   *internalmodels.Store
	usage     *internalmeasures.Recorder
	jobs      *internaljobs.Manager
	useGate   *internalmodels.ModelUseGate
	rights    internalmodels.RightsEvaluator
	db        *database.RoutedDB
	// installMBPerSecond is the operator's measured install throughput.
	installMBPerSecond int
	// floors reads the host disk floor from the shared ledger.
	floors diskpolicy.FloorReader
}

// newModelStorage wires the model-storage owner to the facts it reads: install
// receipts, durable successful use, active jobs, the shared use lease, the
// enabled overlay, rights and the install disk plan.
func newModelStorage(d modelStorageDeps) (*modelstorage.Service, error) {
	cfg, err := modelstorage.ConfigFromEnv(os.Getenv)
	if err != nil {
		return nil, err
	}
	if d.installMBPerSecond > 0 {
		cfg.Policy.ThroughputBytesPerSecond = int64(d.installMBPerSecond) << 20
	}
	return modelstorage.New(modelstorage.Deps{
		Root:      d.root,
		Floors:    d.floors,
		Installer: d.installer,
		Seed:      d.registry.ByID,
		Custom:    d.installer.Custom.List,
		RuntimeReady: func(ctx context.Context, id string) (bool, string) {
			return d.installer.RuntimeReadiness(ctx, id)
		},
		BackendReady: func(ctx context.Context, m internalmodels.Model) error {
			if d.installer.BackendReadiness == nil {
				return nil
			}
			return d.installer.BackendReadiness(ctx, m)
		},
		InstallRecords: d.installer.State.List,
		LastSuccessfulUse: func(ctx context.Context) (map[string]time.Time, error) {
			usage, err := d.usage.ModelUsageSummary(ctx, "")
			if err != nil {
				return nil, err
			}
			out := make(map[string]time.Time, len(usage))
			for _, u := range usage {
				if at, err := time.Parse(time.RFC3339Nano, u.LastSuccessfulAt); err == nil {
					out[u.ModelID] = at
				}
			}
			return out, nil
		},
		ActiveModelIDs: func(ctx context.Context) (map[string]bool, error) {
			active, err := d.jobs.ListActive(ctx)
			if err != nil {
				return nil, err
			}
			out := map[string]bool{}
			for _, job := range active {
				var ref struct {
					ModelID string `json:"model_id"`
				}
				if json.Unmarshal(job.Payload, &ref) == nil && ref.ModelID != "" {
					out[ref.ModelID] = true
				}
			}
			return out, nil
		},
		InUse: func(id string) bool {
			release, err := d.useGate.AcquireExclusive(id)
			if err != nil {
				return errors.Is(err, internalmodels.ErrModelInUse)
			}
			release()
			return false
		},
		Enabled: func(ctx context.Context, m internalmodels.Model) (bool, error) {
			overlay, err := d.overlay.LoadOverlay(ctx)
			if err != nil {
				return false, err
			}
			return internalmodels.EffectiveEnabled(m, overlay), nil
		},
		Rights:    d.rights,
		DiskAvail: fetch.DefaultDiskAvail,
		Store:     modelstorage.NewStore(d.db),
		AcquireNeedBytes: func(ctx context.Context, m internalmodels.Model) (int64, error) {
			expansion := 1
			if m.BuildProfile != nil {
				expansion = 2
			}
			request, err := fetch.PlanInstallDiskJob(ctx, "image-tools:model-install", "auto-acquire-plan-"+m.ID, d.root, m.SizeMBApprox, m.Source, expansion)
			if err != nil {
				return 0, err
			}
			total := int64(0)
			for _, path := range request.Paths {
				total += path.PeakBytes
			}
			return total, nil
		},
		Logger: log.Default(),
	}, cfg)
}

// hostModelRuntimeReadiness reads lifecycle evidence from the host catalog.
// The model weights, their smoke verdicts and runtime readiness are shared
// host artifacts; a routed test database must isolate user/job rows without
// making installed host models appear absent during a test-mode request.
func hostModelRuntimeReadiness(installer *internalmodels.Installer) func(context.Context, string) (bool, string) {
	return func(_ context.Context, id string) (bool, string) {
		return installer.RuntimeReadiness(context.Background(), id)
	}
}

// explainConsent hands the same rule to the explain surface, in the shape the
// models handler reports it.
func explainConsent(gate *safety.Gate) modelsH.ConsentRule {
	return func(op, weight, tier string) (bool, string, string) {
		need := gate.ConsentFor(safety.Weight(weight), op, tier)
		return need.Required, need.Basis, need.Reason
	}
}

// routeConsent hands the gate's consent rule to the engine so automatic cloud
// routing and execution admission obey the rule the submit edge enforces.
func routeConsent(gate *safety.Gate) internalai.RouteConsentFunc {
	return func(ctx context.Context, op, weight, tier string, faces func(context.Context) (int, error)) (bool, string) {
		need := gate.ConsentForInput(ctx, safety.Weight(weight), op, tier, faces)
		return need.Required, need.Reason
	}
}

// minorOutputReviewer adapts the deployment's batch reviewer to the engine's
// output hook. The profile is the same object the bundled reviewer receives, so
// strictness, shadow mode and the refusal blast radius are data, not code.
func minorOutputReviewer(reviewer safety.MinorReviewer, profile safety.ReviewProfile) internalai.OutputScanner {
	if reviewer == nil {
		return nil
	}
	return func(ctx context.Context, images [][]byte) (internalai.ReviewBatch, error) {
		strict := internalai.ReviewSourceFromContext(ctx).NSFWCapable
		if strict {
			ctx = safety.WithStrictReview(ctx)
		}
		verdict, err := reviewer.Review(ctx, images)
		var missing *safety.MissingWeightsError
		if errors.As(err, &missing) {
			return internalai.ReviewBatch{}, &internalai.ReviewWeightsMissing{IDs: missing.IDs}
		}
		if err != nil {
			return internalai.ReviewBatch{}, err
		}
		verdict.Normalize()
		evidence, _ := json.Marshal(verdict)

		// A reviewer that reports only aggregate flags applies to every image.
		aggregateOnly := len(verdict.Images) != len(images)
		out := make([]internalai.ScanVerdict, 0, len(images))
		for i := range images {
			finding := safety.MinorImageFinding{}
			if !aggregateOnly {
				finding = verdict.Images[i]
			}
			action := string(finding.Action)
			reason := string(finding.ReasonCode)
			if action == "" {
				switch {
				case aggregateOnly:
					action = string(verdict.Action)
					if reason == "" {
						reason = string(verdict.ReasonCode)
					}
				case finding.Refuse || (finding.MinorFace && finding.Sexual):
					action = string(safety.ActionRefuse)
				case finding.Sexual:
					action = string(safety.ActionFlag)
				default:
					action = string(safety.ActionAllow)
				}
			}
			detail := strings.TrimSpace(finding.Detail)
			if detail == "" {
				detail = strings.TrimSpace(verdict.Detail)
			}
			findingJSON := ""
			if !aggregateOnly {
				if encoded, marshalErr := json.Marshal(finding); marshalErr == nil {
					findingJSON = string(encoded)
				}
			}
			scan := internalai.ScanVerdict{
				Action:        action,
				ReasonCode:    reason,
				NSFW:          finding.Sexual,
				Score:         finding.NSFWScore,
				Detail:        detail,
				Evidence:      string(evidence),
				Finding:       findingJSON,
				Shadow:        profile.Mode == safety.ReviewModeShadow,
				DropVariation: profile.OnRefusal == safety.RefusalDropVariation,
			}
			if aggregateOnly {
				scan.NSFW = verdict.Sexual
				_, score := verdict.Sensitive()
				scan.Score = score
			}
			if action == string(safety.ActionRefuse) {
				if reason == "" {
					if finding.Unassessable {
						reason = string(safety.ReasonSexualUnassessable)
					} else {
						reason = string(safety.ReasonSexualMinorFace)
					}
				}
				scan.HardRefusal = detail
				if scan.HardRefusal == "" {
					scan.HardRefusal = "sexual content involving a minor"
				}
			}
			out = append(out, scan)
		}
		return internalai.ReviewBatch{Verdicts: out, Evidence: string(evidence)}, nil
	}
}

// reconcileOverrides applies the override supersession rule at boot and logs
// every change it makes, so an override that stops applying is never silent.
func reconcileOverrides(ctx context.Context, kind string, store *catalogstate.Overlay, seed catalogstate.SeedState) {
	changes, err := store.Reconcile(ctx, seed, time.Now())
	if err != nil {
		log.Fatalf("%s override reconcile failed: %v", kind, err)
	}
	for _, c := range changes {
		log.Printf("%s override %s %s: %s", kind, c.ID, c.Action, c.Detail)
	}
}
