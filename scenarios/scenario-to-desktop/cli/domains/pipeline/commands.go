// Package pipeline provides CLI commands for pipeline management.
package pipeline

import (
	"context"
	"net/url"
	"scenario-to-desktop/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// Commands provides pipeline CLI commands.
type Commands struct {
	rpc       pipelineRPC
	apiPrefix string
	http      interface {
		DoWithContext(context.Context, string, string, url.Values, interface{}) ([]byte, error)
	}
}

// New creates a new pipeline Commands instance.
func New(deps support.Dependencies) *Commands {
	app := deps.ScenarioApp()
	return &Commands{
		rpc:       newPipelineRPC(app),
		apiPrefix: app.APIPrefix(),
		http: cliutil.NewHTTPClient(cliutil.HTTPClientOptions{
			BaseOptions: app.APIBaseOptions(),
			Timeout:     app.HTTPClient.Timeout(),
		}),
	}
}

func Register(deps support.Dependencies) cliapp.SubcommandGroup {
	cmds := New(deps)
	return cliapp.SubcommandGroup{
		Name:        "pipeline",
		Description: "Build pipeline operations (run 'pipeline help' for details)",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			(cliapp.Command{Name: "run", Description: "Start a new pipeline: run <scenario> [--stages ...] [--platforms ...]", Args: pipelineRunArgs()}).WithPrimitive(cmds.runPrimitive()),
			(cliapp.Command{Name: "status", Description: "Get pipeline status: status <id>", Args: pipelineIDArgs()}).WithPrimitive(cmds.statusPrimitive()),
			(cliapp.Command{Name: "logs", Description: "Show retained, bounded pipeline and stage error diagnostics: logs <id> [--stage <name>]", Args: pipelineIDArgs(cliapp.Flag{Name: "stage", Values: []string{"bundle", "preflight", "generate", "build", "smoketest", "deploy"}, Description: "Restrict diagnostics to one pipeline stage"})}).WithPrimitive(cmds.logsPrimitive()),
			(cliapp.Command{Name: "wait", Description: "Wait for pipeline completion: wait <id>", Args: pipelineIDArgs(cliapp.Flag{Name: "timeout", Default: "3600", Description: "Maximum wait in seconds"})}).WithPrimitive(cmds.waitPrimitive()),
			(cliapp.Command{Name: "resume", Description: "Resume a stopped pipeline: resume <id>", Args: pipelineIDArgs()}).WithPrimitive(cmds.resumePrimitive()),
			(cliapp.Command{Name: "cancel", Description: "Cancel a running pipeline: cancel <id>", Args: pipelineIDArgs()}).WithPrimitive(cmds.cancelPrimitive()),
			(cliapp.Command{Name: "list", Description: "List pipelines [--scenario <name>]", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "scenario", Description: "Filter by scenario name"}, {Name: "status", Description: "Filter by status"}, {Name: "since", Description: "Only pipelines started at or after RFC3339 time"}, {Name: "limit", Default: "100", Description: "Maximum rows"}}}}).WithPrimitive(cmds.listPrimitive()),
			(cliapp.Command{Name: "active", Description: "Get active pipeline for scenario: active <scenario>", Args: pipelineScenarioArgs()}).WithPrimitive(cmds.activePrimitive()),
			(cliapp.Command{Name: "create", Description: "Create new pipeline for scenario: create <scenario>", Args: pipelineScenarioArgs()}).WithPrimitive(cmds.createPrimitive()),
			(cliapp.Command{Name: "reset", Description: "Reset active pipeline for scenario: reset <scenario>", Args: pipelineScenarioArgs()}).WithPrimitive(cmds.resetPrimitive()),
			(cliapp.Command{Name: "history", Description: "Get pipeline history: history <scenario> [--limit N]", Args: pipelineScenarioArgs(cliapp.Flag{Name: "limit", Default: "10", Description: "Maximum history entries"})}).WithPrimitive(cmds.historyPrimitive()),
			(cliapp.Command{Name: "start", Description: "Start active pipeline: start <scenario> [--stages ...] [--platforms ...]", Args: pipelineRunArgs()}).WithPrimitive(cmds.startPrimitive()),
			(cliapp.Command{Name: "gate", Description: "Show evidence manifest gates: gate <id>", Args: pipelineIDArgs()}).WithPrimitive(cmds.gatePrimitive()),
		},
	}
}

func pipelineIDArgs(flags ...cliapp.Flag) cliapp.ArgSchema {
	return cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "pipeline-id", Required: true, Description: "Pipeline identifier"}}, Flags: flags}
}

func pipelineScenarioArgs(flags ...cliapp.Flag) cliapp.ArgSchema {
	return cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario", Required: true, Description: "Scenario to package"}}, Flags: flags}
}

func pipelineRunArgs() cliapp.ArgSchema {
	return pipelineScenarioArgs(
		cliapp.Flag{Name: "native-extension-file", Description: "Versioned native extension JSON declaration (maximum 16 KiB)"},
		cliapp.Flag{Name: "stages", Description: "Comma-separated stages: bundle,preflight,generate,build,smoketest,deploy"},
		cliapp.Flag{Name: "platforms", Description: "Comma-separated platforms: win,mac,linux"},
		cliapp.Flag{Name: "deployment-mode", Default: "bundled", Values: []string{"bundled", "proxy"}, Description: "Deployment mode"},
		cliapp.Flag{Name: "strategy", Description: "Registered packaging strategy override (default: ramp policy)"},
		cliapp.Flag{Name: "shared-runtime-readiness", Bool: true, Description: "Enable dependency-aware parallel runtime startup"},
		cliapp.Flag{Name: "secure-custom-scheme-ui", Bool: true, Description: "Enable secure custom-scheme UI loading"},
		cliapp.Flag{Name: "v8-snapshot-code-cache", Bool: true, Description: "Enable V8 snapshot and code-cache startup optimization"},
		cliapp.Flag{Name: "electron-fuses", Bool: true, Description: "Enable Electron fuse hardening"},
		cliapp.Flag{Name: "skip-smoke-test", Bool: true, Description: "Skip pipeline smoke testing"},
		cliapp.Flag{Name: "proxy-url", Description: "Explicit renderer URL for external-server desktop builds"},
		cliapp.Flag{Name: "journey", Description: "Provider/platform journey capability or catalog journey id"},
		cliapp.Flag{Name: "location-mode", Values: []string{"proper", "staging", "temp"}, Description: "Output location"},
		cliapp.Flag{Name: "resource-artifact-root", Description: "Verified signed resource-artifact directory"},
		cliapp.Flag{Name: "tool-artifact-root", Description: "Verified signed vendored tool-artifact directory"},
		cliapp.Flag{Name: "renderer-tool-profiles", Description: "Comma-separated optional managed renderer packs: blender,ffmpeg-video"},
		cliapp.Flag{Name: "artifact-trust-mode", Values: []string{"development-local", "production"}, Description: "Required with resource-artifact-root; development-local is non-promotable, production requires release-manifest signature"},
		cliapp.Flag{Name: "update-provider", Values: []string{"generic", "none"}, Description: "Auto-update provider embedded in the generated app"},
		cliapp.Flag{Name: "update-url", Description: "Generic update-feed base URL; HTTP is limited to development-local evidence"},
		cliapp.Flag{Name: "update-channel", Description: "Auto-update channel (default: stable)"},
		cliapp.Flag{Name: "update-auto-check", Bool: true, Description: "Check the configured update feed when the packaged app starts"},
		cliapp.Flag{Name: "sign", Bool: true, Description: "Use the approved desktop signing configuration"},
		cliapp.Flag{Name: "clean", Bool: true, Description: "Clean existing desktop output first"},
		cliapp.Flag{Name: "version", Description: "Run-only version override"},
	)
}
