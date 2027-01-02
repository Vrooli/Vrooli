package main

// DOC: docs/QUICKSTART.md
// DOC: docs/concepts/ARCHITECTURE.md

import (
	"github.com/vrooli/vrooli/internal/buildinfo"
	"log/slog"
	"os"

	"github.com/vrooli/vrooli/packages/credential-authority-go/eventpublishing"

	"github.com/vrooli/api-core/preflight"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/server"
)

func main() {
	if buildinfo.RuntimeHomeSnapshotBase64 != "" {
		if err := buildinfo.PinCompiledRuntimeHome(); err != nil {
			slog.Error("Invalid compiled runtime home", "error", err)
			os.Exit(1)
		}
	}
	eventpublishing.Register()
	// preflight.Run performs the staleness/rebuild check and the lifecycle
	// guard (direct execution outside `vrooli scenario start` is rejected).
	if preflight.Run(preflight.Config{
		ScenarioName: "system-monitor",
		// The lifecycle performs freshness checks before launching this binary.
		// Repeating the repository walk here can starve the health listener and
		// create a second compiler workload during managed startup.
		DisableStaleness: true,
	}) {
		return
	}

	cfg, err := config.Load()
	if err != nil {
		slog.Error("System Monitor API configuration failed", "error", err)
		os.Exit(1)
	}
	if err := server.Run(cfg); err != nil {
		slog.Error("System Monitor API failed", "error", err)
		os.Exit(1)
	}
}
