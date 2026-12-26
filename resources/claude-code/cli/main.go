package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/vrooli/vrooli/resources/claude-code/cli/internal/configcli"
	"github.com/vrooli/vrooli/resources/claude-code/cli/internal/effort"
	"github.com/vrooli/vrooli/resources/claude-code/cli/internal/permissions"
	"github.com/vrooli/vrooli/resources/claude-code/cli/internal/permissionscli"
	"github.com/vrooli/vrooli/resources/claude-code/cli/internal/statusline"
	"github.com/vrooli/vrooli/resources/internal/agentapp"

	"github.com/vrooli/agentharness"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/mcpcatalog"
	agentinstall "github.com/vrooli/vrooli/packages/resource-agent-install"
)

const (
	appName = "claude-code"
	// upstreamPinnedVersion mirrors resource.json upstream_cli.version_pinned.
	// `permissions doctor` warns when the installed claude CLI version
	// diverges from this string.
	upstreamPinnedVersion = "2.1.185"
)

func runClaude(args []string) error {
	var selected []string
	for len(args) > 0 && args[0] != "--" {
		arg := args[0]
		args = args[1:]
		if arg == "--mcp" {
			if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
				return fmt.Errorf("--mcp requires a catalog server ID")
			}
			selected = append(selected, args[0])
			args = args[1:]
			continue
		}
		return fmt.Errorf("unknown resource-claude-code run option %q (runner arguments go after --)", arg)
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	} else if len(selected) > 0 {
		return fmt.Errorf("runner arguments must follow --")
	}
	if len(args) == 0 {
		return fmt.Errorf("claude arguments are required")
	}
	var cleanup func() error
	catalogPath, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		return err
	}
	catalog, err := mcpcatalog.Load(catalogPath)
	if err != nil {
		return err
	}
	plan, err := catalog.PrepareLaunch("claude", selected)
	if err != nil {
		return err
	}
	args = append(args, plan.Args...)
	cleanup = plan.Cleanup
	if cleanup != nil {
		defer func() { _ = cleanup() }()
	}
	path := os.Getenv("CLAUDE_CODE_PATH")
	if path == "" {
		path = "claude"
	}
	cmd := exec.Command(path, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

func main() { agentapp.Main(newApp) }

func newApp() (*cliapp.ResourceApp, error) {
	settings := &permissions.Adapter{}
	if adapter, adapterErr := permissions.DefaultAdapter(); adapterErr == nil {
		settings = adapter
	}
	statusLine := statusline.DefaultHandlers(settings.SettingsPath, settings.HookStateDir)
	return agentapp.New(agentapp.Spec{
		Name:        appName,
		Description: "Claude Code resource CLI",
		Build:       agentapp.Build{Fingerprint: buildFingerprint, Timestamp: buildTimestamp, SourceRoot: buildSourceRoot},
		DataDir:     []string{".claude"},
		Posture:     agentharness.EnforcementPosture{Permissions: "hook_verified", Caveats: []string{"Claude native permission denials remain active; the source-controlled PreToolUse matcher is verified by data-only replay and a non-mutating live probe."}},
		WrapInstall: func(install cliapp.Command) cliapp.Command { return installWithStatusLine(install, statusLine) },
		EnsureSteps: []agentapp.EnsureStep{
			{Name: "statusline-feed", Run: func(io.Writer, io.Writer) error { return statusLine.Install() }},
			effort.EnsureStep(func() string { return settings.SettingsPath }, effort.Executable),
		},
		CommandGroups: []cliapp.CommandGroup{{Title: "Execution", Commands: []cliapp.Command{{
			Name:        "run",
			Description: "Run the resource-owned Claude Code executable",
			Usage:       "resource-claude-code run [--mcp <id>]... -- <claude arguments> (omitting --mcp selects none)",
			Run:         runClaude,
		}}}},
		Groups: func(install agentinstall.Spec) ([]cliapp.SubcommandGroup, error) {
			return []cliapp.SubcommandGroup{
				configcli.Commands(configcli.Default()),
				statusline.Commands(statusLine),
				effort.Commands(nil),
				permissionscli.HookCommands(permissionscli.Default(agentapp.Version, upstreamPinnedVersion)),
				permissionscli.Commands(permissionscli.Default(agentapp.Version, upstreamPinnedVersion)),
				agentapp.NPMUpstream(install, upstreamPinnedVersion, "@anthropic-ai/claude-code"),
			}, nil
		},
	})
}

// installWithStatusLine makes the resource install (`vrooli resource install
// claude-code` runs install-direct) also reconcile the statusline quota feed,
// so every host that installs the resource gets the feed reproducibly.
func installWithStatusLine(install cliapp.Command, feed *statusline.Handlers) cliapp.Command {
	direct := install.Run
	install.Description += "; reconcile the statusline quota feed"
	install.Run = func(args []string) error {
		if err := direct(args); err != nil {
			return err
		}
		return feed.Install()
	}
	return install
}
