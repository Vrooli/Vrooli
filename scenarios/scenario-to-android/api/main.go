package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"scenario-to-android/internal/builds"
	"scenario-to-android/internal/capabilities"
	"scenario-to-android/internal/journeys"
	"scenario-to-android/internal/modules"
	"scenario-to-android/internal/releases"
	"scenario-to-android/internal/server"
	"scenario-to-android/internal/targets"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	validationmatrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	_ "modernc.org/sqlite"

	buildsh "scenario-to-android/handlers/builds"
	capsH "scenario-to-android/handlers/capabilities"
	healthH "scenario-to-android/handlers/health"
	rampH "scenario-to-android/handlers/releases"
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
	scenarioID, err := storage.ScenarioNamespace("scenario-to-android")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve scenario-to-android storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func repoRoot() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		if st, err := os.Stat(filepath.Join(dir, "VISION.md")); err == nil && !st.IsDir() {
			return dir
		}
		next := filepath.Dir(dir)
		if next == dir {
			return ""
		}
	}
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "scenario-to-android"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "scenario-to-android",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	fileRoots := filerouting.New(primaryFileRoots)
	matrixStore, err := validationmatrix.NewFileStore(filepath.Join(primaryFileRoots.DataDir, "validation-matrices"))
	if err != nil {
		log.Fatalf("validation matrix storage configuration failed: %v", err)
	}
	androidPlan := journeys.AndroidPlan()
	journeySelection := validationmatrix.JourneySelection{JourneyID: androidPlan.ID, DisplayName: "Android generated-app conformance", SourcePath: "internal/journeys/plan.go", ExecutionMode: "platform", Required: true, Category: "android", Requirements: []string{"hello-mobile APK", "device-control lease", "redacted recording", "BAS WebView flow"}, Safety: validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true, RequiresConfirmation: true}}
	temporaryAppPlan, err := journeys.ScenarioAppPlan("temporary")
	if err != nil {
		log.Fatalf("temporary Android app plan failed: %v", err)
	}
	durableAppPlan, err := journeys.ScenarioAppPlan("durable")
	if err != nil {
		log.Fatalf("durable Android app plan failed: %v", err)
	}
	updateAppPlan, err := journeys.ScenarioAppPlan("update")
	if err != nil {
		log.Fatalf("Android app update plan failed: %v", err)
	}
	verifyAppPlan, err := journeys.ScenarioAppPlan("verify")
	if err != nil {
		log.Fatalf("Android app verification plan failed: %v", err)
	}
	offlineTransitionPlan := journeys.InstalledAppOfflineTransitionPlan()
	journeySelections := []validationmatrix.JourneySelection{
		journeySelection,
		{JourneyID: journeys.TemporaryAppTestPlanID, DisplayName: "Temporary scenario app BAS test", SourcePath: "internal/journeys/plan.go", ExecutionMode: "platform", Required: true, Category: "android", Requirements: []string{"immutable Android artifact", "absent package precondition", "cold and warm BAS assertions", "verified cleanup"}, Safety: validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true, RequiresConfirmation: true}},
		{JourneyID: journeys.DurableAppPlanID, DisplayName: "Durable scenario app installation and BAS test", SourcePath: "internal/journeys/plan.go", ExecutionMode: "platform", Required: true, Category: "android", Requirements: []string{"immutable Android artifact", "absent package precondition", "cold and warm BAS assertions", "installed package readback"}, Safety: validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true, RequiresConfirmation: true}},
		{JourneyID: journeys.UpdateAppPlanID, DisplayName: "Durable scenario app version update and data-preservation test", SourcePath: "internal/journeys/plan.go", ExecutionMode: "platform", Required: true, Category: "android", Requirements: []string{"immutable Android artifact", "existing package with lower installed version code", "matching signer", "pre-input BAS data-preservation assertion", "cold and warm BAS assertions", "updated package remains installed"}, Safety: validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true, RequiresConfirmation: true}},
		{JourneyID: journeys.VerifyAppPlanID, DisplayName: "Verify an installed scenario app with BAS without reinstalling", SourcePath: "internal/journeys/plan.go", ExecutionMode: "platform", Required: true, Category: "android", Requirements: []string{"expected package and version-name readback", "saved-state assertion before BAS input", "cold and warm BAS assertions", "installed package remains present", "original screen and lock state restored"}, Safety: validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true, RequiresConfirmation: true}},
		{JourneyID: journeys.OfflineTransitionPlanID, DisplayName: "Offline and online BAS on an installed hello-mobile fixture", SourcePath: "internal/journeys/plan.go", ExecutionMode: "platform", Required: false, Category: "android", Requirements: []string{"exact Android target on USB", "installed hello-mobile test fixture with matching package and version name/code", "registered mutating hello-mobile smoke flow", "offline and online BAS assertions", "online recovery after interruption", "terminal package identity readback", "original screen and lock state restored"}, Safety: validationmatrix.JourneySafety{Mutating: true, RequiresIsolation: true, RequiresConfirmation: true}},
	}
	journeyRunner := func(ctx context.Context, request deliveryramp.DriverRequest, deviceURL, basURL, deviceTransport string, client *http.Client) (deliveryramp.JourneyResult, error) {
		if client == nil {
			client = http.DefaultClient
		}
		if request.Plan.ID == journeys.PlanID {
			inventory, err := (targets.DeviceControlInventory{Resolve: func(context.Context) (string, error) { return deviceURL, nil }, Client: client}).List(ctx)
			if err != nil {
				return deliveryramp.JourneyResult{}, fmt.Errorf("resolve Android version for conformance plan: %w", err)
			}
			version := ""
			for _, device := range inventory {
				if device.ID == request.Cell.Target.ID {
					version = device.OSVersion
					break
				}
			}
			if strings.TrimSpace(version) == "" {
				return deliveryramp.JourneyResult{}, fmt.Errorf("Device Control did not report an Android OS version for target %q", request.Cell.Target.ID)
			}
			plan, err := journeys.AndroidPlanForOSVersion(version)
			if err != nil {
				return deliveryramp.JourneyResult{}, err
			}
			request.Plan = plan.JourneyPlan()
		}
		driver := journeys.Driver{
			Devices:         &journeys.HTTPDeviceClient{BaseURL: deviceURL, Actor: "scenario-to-android", DeviceTransport: deviceTransport, Client: client},
			BAS:             journeys.HTTPBASClient{BaseURL: basURL, FlowRoot: repoRoot(), HTTP: client},
			Actor:           "scenario-to-android",
			DeviceTransport: deviceTransport,
		}
		return driver.Execute(ctx, request)
	}
	resolveTransport := func(ctx context.Context, deviceURL, targetID string, client *http.Client) string {
		observed, err := (targets.DeviceControlInventory{Resolve: func(context.Context) (string, error) { return deviceURL, nil }, Client: client}).List(ctx)
		if err == nil {
			for _, item := range observed {
				if item.ID == targetID && strings.TrimSpace(item.ADBTransport) != "" {
					return item.ADBTransport
				}
			}
		}
		return "usb"
	}
	executors := validationmatrix.Executors{Local: releases.Executor{JourneyPlan: androidPlan.JourneyPlan(), JourneyPlans: map[string]deliveryramp.JourneyPlan{journeys.TemporaryAppTestPlanID: temporaryAppPlan, journeys.DurableAppPlanID: durableAppPlan, journeys.UpdateAppPlanID: updateAppPlan, journeys.VerifyAppPlanID: verifyAppPlan, journeys.OfflineTransitionPlanID: offlineTransitionPlan}, ResolveTransport: resolveTransport, RunJourney: journeyRunner}}
	if bridgeExecutor := validationmatrix.NewClientFromEnv(validationmatrix.WithPlatform("android")); bridgeExecutor != nil {
		executors.Bridge = bridgeExecutor
	}
	matrixOptions := []validationmatrix.ServiceOption{
		validationmatrix.WithCatalogResolver(releases.Catalog{Probe: targets.Prober{Devices: targets.NewDeviceControlInventory()}, Journeys: journeySelections}),
	}
	if deploymentURL := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_URL")); deploymentURL != "" {
		profileID := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_PROFILE_ID"))
		gitCommit := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_GIT_COMMIT"))
		if (profileID == "") != (gitCommit == "") {
			log.Fatal("DEPLOYMENT_MANAGER_PROFILE_ID and DEPLOYMENT_MANAGER_GIT_COMMIT must be configured together")
		}
		matrixOptions = append(matrixOptions, validationmatrix.WithReleaseReporter(
			validationmatrix.NewDeploymentReporterFromURL(
				deploymentURL,
				profileID,
				gitCommit,
				nil,
				validationmatrix.WithDeploymentIdentity("scenario-to-android", "scenario-to-android", "android", "android"),
			),
		))
	}
	matrixService := validationmatrix.NewService(matrixStore, executors, matrixOptions...)
	matrixService.RecoverStale()
	matrixHandler := validationmatrix.NewHandler(matrixService)
	var signingClient credentialclient.Client
	if authority, authorityErr := credentialauthority.Default(); authorityErr != nil {
		log.Printf("Android signing unavailable: credential authority unavailable: %v", authorityErr)
	} else if client, clientErr := credentialclient.NewClient(credentialclient.ClientOptions{
		Authority: authority,
		Descriptors: func() ([]credentialclient.CredentialRef, error) {
			return credentialclient.DiscoverDescriptors(repoRoot())
		},
	}); clientErr != nil {
		log.Printf("Android signing unavailable: credential client unavailable: %v", clientErr)
	} else {
		signingClient = client
	}
	builder := builds.Builder{Signing: signingClient}
	buildSurface := buildsh.Surface{
		Builder:         builder,
		SigningIdentity: builds.DefaultSigningIdentity,
		Generate:        builder.Generate,
		Retain: func(ctx context.Context, artifact deliveryramp.Artifact) (deliveryramp.Artifact, error) {
			root, err := fileRoots.PickRequired(ctx, storage.ClassData)
			if err != nil {
				return deliveryramp.Artifact{}, err
			}
			fileRoots.RecordWrite(ctx)
			return builds.RetainArtifact(ctx, root, artifact)
		},
		ArtifactRoot: func(ctx context.Context) (string, error) {
			return fileRoots.PickRequired(ctx, storage.ClassData)
		},
		ProvisionSigning: func(ctx context.Context, identity string) error {
			if builder.Signing == nil {
				return fmt.Errorf("secrets-manager credential client is not configured")
			}
			provisioner, ok := builder.Signing.(builds.SigningProvisioner)
			if !ok {
				return fmt.Errorf("configured credential client cannot provision")
			}
			return builds.ProvisionSigningKey(ctx, provisioner, identity, "", builder.Run)
		},
	}

	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		healthH.Module(db, "scenario-to-android-api", "1.0.0"),
		capsH.Module(capabilities.NewRegistry()),
		rampH.Module([]*validationmatrix.Handler{matrixHandler}, buildSurface),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, db, fileRoots)
	apiHandler := srv.Handler()
	registerAndroidArtifactRoutes(rootMux, apiHandler)
	rootMux.Handle("/api/v1/android/matrices", requireAndroidCapability("scenario-to-android:write", apiHandler))
	rootMux.Handle("/api/v1/validation/catalog", requireAndroidCapability("scenario-to-android:read", apiHandler))
	rootMux.Handle("/api/v1/validation/matrices", requireAndroidCapabilityByMethod(apiHandler))
	rootMux.Handle("/api/v1/validation/matrices/", requireAndroidCapabilityByMethod(apiHandler))
	rootMux.Handle("/", apiHandler)

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	handler := apihttp.TestModeMiddleware(authn.Middleware(authConfig)(rootMux))

	if err := apiserver.Run(apiserver.Config{
		Handler:     handler,
		BindAddress: "127.0.0.1",
		Cleanup:     func(ctx context.Context) error { return db.Close() },
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func registerAndroidArtifactRoutes(mux *http.ServeMux, apiHandler http.Handler) {
	artifactReadHandler := requireAndroidArtifactRead(apiHandler)
	mux.Handle("/api/v1/android/artifacts/metadata", artifactReadHandler)
	mux.Handle("/api/v1/android/artifacts/apk", artifactReadHandler)
}

// requireAndroidArtifactRead permits the local Device Control producer client
// to read immutable artifacts without provisioning another operator-owned
// credential. The API binds to loopback; the network-facing UI proxy is
// explicitly rejected. Any non-loopback caller must present the normal read
// capability.
func requireAndroidArtifactRead(next http.Handler) http.Handler {
	remote := requireAndroidCapability("scenario-to-android:read", next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vrooli-Scenario-UI-Proxy") == "scenario-to-android" {
			http.Error(w, "Android artifact downloads are available only on the local producer API", http.StatusForbidden)
			return
		}
		host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
		ip := net.ParseIP(strings.Trim(host, "[]"))
		if err == nil && ip != nil && ip.IsLoopback() {
			next.ServeHTTP(w, r)
			return
		}
		remote.ServeHTTP(w, r)
	})
}

func requireAndroidCapability(capability string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := authn.RequireCapability(r.Context(), capability); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireAndroidCapabilityByMethod(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capability := "scenario-to-android:read"
		if r.Method == http.MethodPost {
			capability = "scenario-to-android:write"
		}
		if _, err := authn.RequireCapability(r.Context(), capability); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
