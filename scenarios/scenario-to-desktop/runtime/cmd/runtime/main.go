package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/platform-go/chromesandbox"

	bundleruntime "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/diagnostics"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/internal/desktopcli"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "cli" {
		desktopcli.Run(os.Args[2:])
		return
	}
	// The AppImage has to select a trusted host sandbox before Electron
	// starts. No supervisor, manifest, data directory or API is opened.
	if len(os.Args) == 2 && os.Args[1] == "--browser-sandbox-helper" {
		fmt.Println(chromesandbox.Helper())
		return
	}
	if preflight.Run(preflight.Config{ScenarioName: "scenario-to-desktop"}) {
		return
	}

	var manifestPath string
	var appData string
	var bundleRoot string
	var dryRun bool

	flag.StringVar(&manifestPath, "manifest", "bundle.json", "Path to bundle.json")
	flag.StringVar(&appData, "app-data", "", "Override app data directory (defaults to OS config dir + app name)")
	flag.StringVar(&bundleRoot, "bundle-root", "", "Root directory containing bundle assets; defaults to manifest directory")
	flag.BoolVar(&dryRun, "dry-run", false, "Skip launching service binaries (control API + validation only)")
	flag.Parse()

	absManifest, err := filepath.Abs(manifestPath)
	if err != nil {
		failStartup(appData, "resolve manifest", err)
	}

	m, err := manifest.LoadManifest(absManifest)
	if err != nil {
		failStartup(appData, "load manifest", err)
	}

	if err := m.Validate(runtime.GOOS, runtime.GOARCH); err != nil {
		failStartup(appData, "validate manifest", err)
	}

	if bundleRoot == "" {
		bundleRoot = filepath.Dir(absManifest)
	}
	options := bundleruntime.Options{
		AppDataDir: appData,
		Manifest:   m,
		BundlePath: bundleRoot,
		DryRun:     dryRun,
	}
	supervisor, err := bundleruntime.NewSupervisor(options)
	if err != nil {
		failStartup(appData, "init supervisor", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := supervisor.Start(ctx); err != nil {
		// Supervisor.Start has already persisted durable evidence and a local
		// runtime log line; avoid writing the same failure twice.
		failStartup("", "start runtime", err)
	}

	fmt.Printf("runtime ready — IPC listening on %s:%d (dry-run=%v)\n", m.IPC.Host, m.IPC.Port, dryRun)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-sigCh:
		fmt.Println("shutdown requested")
		_ = supervisor.Shutdown(context.Background())
	case <-supervisor.Done():
		fmt.Println("shutdown requested by control API")
	}
}

func failStartup(appData, stage string, err error) {
	failure := diagnostics.Classify("", diagnostics.StageRuntimeStart, strings.ReplaceAll(stage, " ", "_"), err, nil)
	failure.ObservedAt = time.Now().UTC()
	if appData != "" {
		_ = diagnostics.Record(bundleruntime.RealFileSystem{}, appData, failure)
	}
	// stderr may not survive after the shell closes its pipe. The local
	// runtime.log line above is durable, and neither output includes raw paths.
	log.Printf("%s: %s", stage, failure.Description())
	os.Exit(preflight.StartupExitCode(err))
}
