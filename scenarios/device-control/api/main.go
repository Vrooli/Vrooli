package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	internalbenchmarks "github.com/vrooli/vrooli/scenarios/device-control/api/internal/benchmarks"
	hostbluetooth "github.com/vrooli/vrooli/scenarios/device-control/api/internal/bluetooth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/capabilities"
	internalclock "github.com/vrooli/vrooli/scenarios/device-control/api/internal/clock"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/modules"
	packstore "github.com/vrooli/vrooli/scenarios/device-control/api/internal/packs"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/server"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/setups"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/surfaces"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench"

	"github.com/gorilla/handlers"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/provenance"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/workspaceipc"
	"github.com/vrooli/vrooli/internal/buildinfo"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser"
	browserdb "github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	_ "modernc.org/sqlite"

	benchmarksH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/benchmarks"
	bluetoothH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/bluetooth"
	capsH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/capabilities"
	controlH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/control"
	desktopH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/desktop"
	deviceTypesH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceTypes"
	deviceworkspaceH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceworkspace"
	flowsH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/flows"
	healthH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/health"
	lifecycleH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/lifecycle"
	liveH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/live"
	packsH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/packs"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopcompanion"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devicehistory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	internalskills "github.com/vrooli/vrooli/scenarios/device-control/api/internal/skills"
	packstrategy "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/pack"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// scenarioStorageRoots resolves all filesystem storage classes once at
// startup. File writers must select their class through fileRootPath so a
// test-mode request uses the lease-owned root instead of the live tree.
func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("device-control")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve device-control storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "device-control"}) {
		return
	}
	if os.Getenv(internalbenchmarks.LocalVLMSupervisorEnv) == "1" {
		if err := internalbenchmarks.RunLocalVLMSupervisorFromEnv(); err != nil {
			log.Fatalf("local vlm supervisor: %v", err)
		}
		return
	}
	// All local installations must serialize WebView ownership in the
	// same host namespace, even when there is no source checkout.
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" || os.Getenv("VROOLI_RUNTIME_RELEASE_ID") != "" || buildinfo.RuntimeHomeSnapshotBase64 != "" {
		if err := buildinfo.PinCompiledRuntimeHome(); err != nil {
			log.Fatalf("resolve compiled runtime home: %v", err)
		}
	}
	processEnv := desktophelper.WithRuntimeOwner(environment.OSReader{})
	// Agents are trusted operators of Device Control by default. An owner may
	// name specific request targets that stay refused to agents through this
	// opt-in list; the list is empty by default and never gates a resource on
	// its own. See operator.Protect.
	operator.Protect(strings.Split(environment.Value(processEnv, "DEVICE_CONTROL_AGENT_PROTECTED_RESOURCES"), ",")...)
	configPath := flag.String("config", "", "user-scoped companion configuration path")
	flag.Parse()
	if *configPath != "" {
		if err := validateCompanionConfig(*configPath); err != nil {
			log.Fatalf("desktop companion configuration failed: %v", err)
		}
	}

	registry, err := capabilities.NewRegistry()
	if err != nil {
		log.Fatalf("resolve device capabilities: %v", err)
	}

	dsn, err := storage.SQLiteDSN(storage.SQLiteConfig{Scenario: "device-control", Tuning: storage.SQLiteTuning{TimeFormat: "sqlite", PageSizeBytes: 4096, MMapSizeBytes: 268435456}})
	if err != nil {
		log.Fatalf("resolve device storage: %v", err)
	}
	db, err := database.Open(context.Background(), database.Config{
		Driver: database.DriverSQLite, DSN: dsn,
		Scenario:     "device-control",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	initialize := func(ctx context.Context, pool *sql.DB) error {
		if err := database.EnsureSchemas(ctx, pool, modules.AllSchemas()...); err != nil {
			return err
		}
		if err := browserdb.Initialize(pool); err != nil {
			return err
		}
		return database.EnsureSchemas(ctx, pool, database.SchemaProviderFunc(workbench.BrowserRetentionSchema))
	}
	if err := initialize(context.Background(), db.Primary()); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		if err := initialize(ctx, pool); err != nil {
			return err
		}
		return control.PrepareDatabase(ctx, pool)
	})
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)
	gateway := internalflows.NewGateway(http.DefaultClient, discovery.ResolveScenarioURLDefault)
	bridgeCredentials := control.BridgeCredentialConfig{
		OwnerTokenFile: environment.Value(processEnv, "VROOLI_BRIDGE_TOKEN_FILE"),
		AuthTokenFile:  environment.Value(processEnv, "VROOLI_AUTH_TOKEN_FILE"),
		AuthSocket:     environment.Value(processEnv, "VROOLI_AUTH_SOCKET"),
	}
	hostNodeID := strings.TrimSpace(environment.Value(processEnv, "VROOLI_NODE_ID"))
	if hostNodeID == "" {
		hostNodeID, _ = os.Hostname()
	}
	packRoot := strings.TrimSpace(environment.Value(processEnv, "DEVICE_CONTROL_PACKS_DIR"))
	if packRoot == "" {
		packRoot = filepath.Join(primaryFileRoots.DataDir, "packs")
	}
	packsService := packstore.New(packRoot)
	strategyRegistry := strategyregistry.DefaultWithEnvironment(processEnv).Register(packstrategy.New(packsService))
	controlService, err := control.NewWithDBAndAttachedAndFleet(strategyRegistry, db, control.NewBridgeAttachedReader(http.DefaultClient, nil, bridgeCredentials), control.NewBridgeNodeReader(http.DefaultClient, nil, bridgeCredentials), fileRoots)
	if err != nil {
		log.Fatalf("device-control state initialization failed: %v", err)
	}
	controlService.LogPlacementSummary()
	controlService.SetFleetDispatch(control.NewBridgeFleetDispatch(http.DefaultClient, nil, bridgeCredentials))
	liveChangeWatcher := control.NewBridgeChangeWatcher(http.DefaultClient, nil, bridgeCredentials)
	controlService.SetBridgeDeviceLeases(control.NewBridgeDeviceLeases(http.DefaultClient, nil, bridgeCredentials))
	controlService.SetBridgeArtifacts(control.NewBridgeArtifacts(http.DefaultClient, nil, bridgeCredentials))
	controlService.SetRemoteMediaStream(control.NewBridgeMediaStream(http.DefaultClient, nil, bridgeCredentials))
	if hookBase := strings.TrimSpace(environment.Value(processEnv, "DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL")); hookBase != "" {
		controlService.SetRemoteStepHookBaseURL(func(context.Context) (string, error) { return hookBase, nil })
	}
	maxVolumePercent, err := control.ParseMaxVolumePercent(environment.Value(processEnv, "DEVICE_CONTROL_MAX_VOLUME_PERCENT"))
	if err != nil {
		log.Fatalf("volume safety configuration failed: %v", err)
	}
	if err := controlService.SetMaxVolumePercent(maxVolumePercent); err != nil {
		log.Fatalf("volume safety configuration failed: %v", err)
	}
	webViewBrokerDir, err := control.DefaultWebViewBrokerDirectory()
	if err != nil {
		log.Fatalf("WebView owner broker path resolution failed: %v", err)
	}
	if err := controlService.SetWebViewBrokerDirectory(webViewBrokerDir); err != nil {
		log.Fatalf("WebView owner broker initialization failed: %v", err)
	}
	controlService.SetHostNodeID(hostNodeID)
	if err := controlService.ConfigureWorkspacePrepareOwners(environment.Value(processEnv, "DEVICE_CONTROL_WORKSPACE_PREPARE_OWNERS")); err != nil {
		log.Printf("Android workspace Prepare is disabled: %v", err)
	}
	lifecycleProvider, err := lifecycleH.New(context.Background(), db.Primary())
	if err != nil {
		log.Fatalf("lifecycle provider initialization failed: %v", err)
	}
	controlService.SetAndroidArtifactResolver(androidartifact.Client{
		HTTP: &http.Client{
			Timeout: 5 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		BaseURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "scenario-to-android")
		},
		Inspector:        androidartifact.AAPTInspector{ADBPath: "adb"},
		SigningInspector: androidartifact.AndroidSDKSigningInspector{ADBPath: "adb"},
	})
	observationPolicy, err := internalflows.NewAgentObservationPolicyFromFile(environment.Value(processEnv, "DEVICE_CONTROL_AGENT_OBSERVATION_POLICY_FILE"))
	if err != nil {
		log.Fatalf("agent observation policy initialization failed: %v", err)
	}
	controlService.SetAgentPlanner(internalflows.NewGatewayPlannerWithObservationPolicy(gateway, observationPolicy))
	controlService.SetAgentObservationPolicy(observationPolicy)
	controlService.SetVisualInferenceRunner(gateway)
	semanticOptionController, err := internalflows.NewSemanticOptionControllerFromFile(gateway, environment.Value(processEnv, "DEVICE_CONTROL_SEMANTIC_OPTION_POLICY_FILE"))
	if err != nil {
		log.Fatalf("semantic decision policy initialization failed: %v", err)
	}
	controlService.SetSemanticOptionController(semanticOptionController)
	startup := lifecycleProvider.StartupAdmission()
	if (os.Getenv(desktophelper.OwnerEnv) != "" || os.Getenv(desktophelper.HelperEnv) != "") && environment.Value(processEnv, desktophelper.HelperEnv) == "" {
		log.Print("desktop owner configuration unavailable or inconsistent, leaving the local desktop disabled")
	}
	login := &desktopRuntime{
		helperPath: environment.Value(processEnv, desktophelper.HelperEnv), instance: environment.Value(processEnv, "VROOLI_RUNTIME_INSTANCE_ID"), admission: startup,
		run: func(ctx context.Context, path string) error {
			return controlService.RunDesktopOwner(ctx, path, startup, func(err error) { log.Printf("desktop admission owner unavailable: %v", err) })
		}}
	if path := environment.Value(processEnv, desktophelper.OwnerEnv); path != "" {
		if err := login.activate(path); err != nil {
			log.Fatalf("desktop owner initialization: %v", err)
		}
	}
	defer login.stop()

	desktopProvider := desktopwebrtc.Provider(desktopwebrtc.UnavailableProvider{})
	if runtime.GOOS == "darwin" {
		if backend, backendErr := desktopcompanion.NewHostBackend(""); backendErr == nil {
			desktopProvider = desktopcompanion.HostProvider{Backend: backend}
		} else {
			log.Printf("desktop companion unavailable: %v", backendErr)
		}
	}
	desktopManager := desktopwebrtc.NewManager(desktopProvider)
	lifecycleProvider.SetOwnerInventory(func(ctx context.Context) ([]*commonv1.LifecycleWorkItem, []*commonv1.LifecycleBlocker, bool) {
		controlWork, controlBlockers, controlComplete := controlService.LifecycleInventory(ctx)
		desktopWork, desktopBlockers, desktopComplete := desktopManager.LifecycleInventory(ctx)
		work := append(controlWork, desktopWork...)
		blockers := append(controlBlockers, desktopBlockers...)
		if blocker := login.ownerBlocker(); blocker != nil {
			blockers = append(blockers, blocker)
		}
		return work, blockers, controlComplete && desktopComplete
	})
	presence, err := control.ParsePresence(environment.Value(processEnv, "DEVICE_CONTROL_KEEP_CONNECTED"))
	if err != nil {
		log.Fatalf("device presence configuration failed: %v", err)
	}
	relock, err := control.ParseRelock(environment.Value(processEnv, "DEVICE_CONTROL_RELOCK_ON_LEAVE"))
	if err != nil {
		log.Fatalf("device relock configuration failed: %v", err)
	}
	background, stopBackground := context.WithCancel(context.Background())
	defer stopBackground()
	backgroundDone := afterAdmission(background, startup, func(ctx context.Context) {
		controlService.KeepConnected(ctx, presence)
	}, func(ctx context.Context) {
		controlService.RestoreLocks(ctx, relock)
	}, func(historyCtx context.Context) {
		store := devicehistory.New(db)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			pruneCtx, cancel := context.WithTimeout(historyCtx, 10*time.Second)
			if err := store.Prune(pruneCtx, time.Now()); err != nil && historyCtx.Err() == nil {
				log.Print("device control could not expire Android workspace checkpoints")
			}
			if err := verification.Prune(pruneCtx, db.Primary(), time.Now()); err != nil && historyCtx.Err() == nil {
				log.Printf("verification evidence cleanup failed: %v", err)
			}
			cancel()
			select {
			case <-historyCtx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	// Stopping these workers commits this generation to replacement. An
	// ordinary admission pause leaves them running. A replacement inherits
	// the fence and waits for the exact resume receipt before probing.
	stopObservers := func(ctx context.Context) error {
		stopBackground()
		if err := controlService.QuiesceObservers(ctx); err != nil {
			return err
		}
		select {
		case <-backgroundDone:
			return login.wait(ctx)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	lifecycleProvider.SetComponentMaintenance(login.components, stopObservers)

	resolveAgentManager := func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
	}
	agentAuthority := deviceworkspaceH.AgentManagerAuthority(resolveAgentManager)
	agentAuthority.UseControlService(controlService)
	controlService.SetDesktopAgentAuthorizer(func(ctx context.Context, binding control.DeviceTargetRunBinding) error {
		token := provenance.ForwardedIdentityToken(ctx)
		if token == "" {
			return fmt.Errorf("host desktop graphs require a verified Agent Manager run identity")
		}
		return agentAuthority.VerifyDeviceTargetGrant(ctx, token, binding)
	})
	if err := agentAuthority.Guests().RestoreRoutedGuests(context.Background()); err != nil {
		log.Printf("restore routed Android guests: %v", err)
	}
	defer agentAuthority.Close()
	runAuthority := deviceworkspaceH.RunAuthorizer{
		Current: controlService.DeviceTargetAgentSession,
		Verify:  agentAuthority.VerifyDeviceTargetGrant,
	}
	viewers := deviceworkspaceH.NewViewers(controlService)
	nativeTargets := surfaces.NativeTargets{Primary: controlService, Viewers: viewers, Guests: agentAuthority.Guests()}
	nativeTargets.DesktopSetup = desktophelper.NewLocalEnrollment(environment.OSReader{}, hostNodeID, login.activate)
	workspace := deviceworkspaceH.ModuleWithRunStatus(controlService, deviceworkspaceH.GatewayRole.NewVerifier(), agentAuthority.DeviceTargetGrantActive, viewers)
	localWorkspace := handlers.RecoveryHandler()(lifecycleProvider.Middleware(deviceworkspaceH.LocalGatewayHandler(workspace)))
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, db, fileRoots)
	creditAuthorization := gatewayCreditCallerAuthorization()
	browsers, err := browser.Mount(rootMux, db, fileRoots, creditAuthorization)
	if err != nil {
		log.Fatalf("initialize browser control: %v", err)
	}
	if browsers.Targets != nil {
		controlService.SetBrowserTargets(browsers.Targets)
	}
	skillCatalog, err := internalskills.LoadCatalog(environment.Value(processEnv, "DEVICE_CONTROL_SKILL_CATALOG_FILE"))
	if err != nil {
		log.Fatalf("skill catalog initialization failed: %v", err)
	}
	controlService.SetSkillCatalog(skillCatalog)
	benchmarkCatalog, err := internalbenchmarks.LoadCatalog(environment.Value(processEnv, "DEVICE_CONTROL_BENCHMARK_CATALOG_FILE"))
	if err != nil {
		log.Fatalf("benchmark catalog initialization failed: %v", err)
	}
	benchmarkOracle := internalbenchmarks.NewPlaygroundOracle()
	benchmarkService := internalbenchmarks.NewService(benchmarkCatalog, benchmarkOracle, &internalbenchmarks.ManagedBrowserFactory{Targets: browsers.Targets}, db.Primary())
	benchmarkService.AgentSessions = &internalbenchmarks.ControlDeviceAgentBackend{Service: controlService}
	benchmarkService.LiveSessions = &internalbenchmarks.ControlLiveSessionBackend{Service: controlService}
	controlService.SetRouteOutcomeSink(benchmarkService)
	if browsers.WebViews != nil {
		browsers.WebViews.SetOwner(controlService.ClaimWebView)
		controlService.SetWebViewEngine(browsers.WebViews)
		agentAuthority.Guests().WebViews = browsers.WebViews
	}
	// Only the local Web Console peer can connect to this listener.
	private := http.NewServeMux()
	desktop := desktopH.Module(desktopManager)
	private.Handle(desktopH.ServicePrefix, handlers.RecoveryHandler()(lifecycleProvider.Middleware(desktopH.WorkspaceHandler(desktop))))
	private.Handle("/api/v1/browser/targets", lifecycleProvider.Middleware(browsers.Workspace))
	private.Handle("/api/v1/browser/targets/", lifecycleProvider.Middleware(browsers.Workspace))
	private.Handle("/", localWorkspace)
	stopWorkspace, err := workspaceipc.Serve(context.Background(), "device-control", "web-console", private)
	if err != nil {
		log.Printf("Local Android workspace transport unavailable: %v", err)
	}
	authentication, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("configure request authentication: %v", err)
	}
	setupService := setups.New(db.Primary(), setups.NewManagerClient(authentication, discovery.ResolveScenarioURLDefaultNoCLI))
	srv := server.New(
		server.Deps{Clock: internalclock.System(), Logger: log.Default(), Admission: lifecycleProvider},
		healthH.Module(db, "device-control-api", "1.0.0"),
		lifecycleH.Module(lifecycleProvider),
		capsH.Module(registry),
		operator.Native(controlH.ModuleWithAgentAuthority(controlService, creditAuthorization, runAuthority.Bind)),
		controlH.SessionHookModule(controlService),
		operator.Native(benchmarksH.Module(benchmarkService)),
		internalbenchmarks.PlaygroundModule(benchmarkCatalog, benchmarkOracle),
		workspace,
		deviceworkspaceH.AgentModule(controlService, agentAuthority),
		operator.Private(desktop),
		surfaces.Module(nativeTargets, browsers.Targets, browsers.Chrome, browsers.Broker, db, agentAuthority.DeviceTargetGrantActive),
		liveH.Module(liveChangeWatcher),
		workbench.Module(db, nativeTargets, browsers.StudioPrograms, authentication),
		verification.Module(db),
		operator.Native(flowsH.Module(internalflows.NewResolverWithAnchors(gateway, controlService.Anchors()))),
		packsH.Module(packsService),
		bluetoothH.Module(hostbluetooth.NewBlueZ()),
		deviceTypesH.Module(setupService),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.

	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	// The interface works by itself: opening Device Control on this machine
	// needs no sign-in and no terminal launcher. See operator.Open.
	handler := productionHandler(rootMux, lifecycleProvider.Middleware)

	if err := apiserver.Run(apiserver.Config{
		Authentication:   &authentication,
		Handler:          handler,
		BindAddress:      "127.0.0.1",
		LocalOwnerSocket: localhttp.ScenarioNamespace("device-control"),
		CleanupTimeout:   30 * time.Second,
		// Device Control has a domain provider that also accounts for Android,
		// Cast and desktop helper generations; its own middleware closes ingress.
		LifecycleConfiguredExternally: true,
		ReadTimeout:                   30 * time.Second,
		// Flow execution allows up to five minutes, then still has to encode its
		// result and audit evidence. Keep the server write deadline above that
		// contract so bounded Android operations return their actual outcome.
		WriteTimeout: control.FlowHTTPWriteTimeout(),
		Cleanup: func(ctx context.Context) error {
			if benchmarkService.LocalVLM != nil {
				if _, err := benchmarkService.LocalVLM.Shutdown(ctx); err != nil {
					log.Printf("stop local vlm server: %v", err)
				}
			}
			if stopWorkspace != nil {
				stopWorkspace()
			}
			login.stop()
			stopBackground()
			browserErr := browsers.Close(ctx)
			if err := stopObservers(ctx); err != nil {
				return err
			}
			if err := controlService.CloseSemanticChannels(ctx); err != nil {
				return err
			}
			if err := controlService.QuiesceDeviceTargetHistory(ctx); err != nil {
				return err
			}
			if err := controlService.ClosePrivateADBServer(ctx); err != nil {
				log.Printf("close private ADB server: %v", err)
			}
			if browserErr != nil {
				return browserErr
			}
			return db.Close()
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

// productionHandler wraps the assembled scenario handler with the shared API
// security policy once, outermost, so early responses from test-mode,
// operator, lifecycle, external mounts, and router paths all carry it.
func productionHandler(rootMux http.Handler, lifecycle func(http.Handler) http.Handler) http.Handler {
	return apihttp.SecurityHeaders(lifecycle(apihttp.TestModeMiddleware(operator.Open(rootMux))))
}

// A replacement may start behind a durable admission fence. Do not contact
// devices or expire history until this generation is admitted.
func afterAdmission(ctx context.Context, ready <-chan struct{}, jobs ...func(context.Context)) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}
		if ctx.Err() != nil {
			return
		}
		var running sync.WaitGroup
		for _, job := range jobs {
			running.Go(func() { job(ctx) })
		}
		running.Wait()
	}()
	return done
}

func validateCompanionConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %q: %w", path, err)
	}
	var config struct {
		DisplayID string `json:"display_id"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("decode %q: %w", path, err)
	}
	if len(config.DisplayID) > 256 {
		return fmt.Errorf("display_id exceeds 256 bytes")
	}
	return nil
}
