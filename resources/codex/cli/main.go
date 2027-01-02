package main

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/vrooli/vrooli/resources/codex/cli/internal/configcli"
	"github.com/vrooli/vrooli/resources/codex/cli/internal/permissionscli"
	"github.com/vrooli/vrooli/resources/internal/agentapp"

	"github.com/vrooli/agentharness"
	"github.com/vrooli/cli-core/cliapp"
	agentinstall "github.com/vrooli/vrooli/packages/resource-agent-install"
)

const (
	appName    = "codex"
	npmPackage = "@openai/codex"
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

func main() { agentapp.Main(newApp) }

func newApp() (*cliapp.ResourceApp, error) {
	return agentapp.New(agentapp.Spec{
		Name:               appName,
		Description:        "Codex resource CLI",
		Build:              agentapp.Build{Fingerprint: buildFingerprint, Timestamp: buildTimestamp, SourceRoot: buildSourceRoot},
		DataDir:            []string{".codex"},
		UpstreamSourceKind: "npm",
		UpstreamSourceID:   npmPackage,
		WrapUpdate:         managedUpdateCommand,
		NativeSettings:     configcli.NativeSettings(),
		EnsureSteps:        []agentapp.EnsureStep{permissionscli.IntentMigrationStep(), permissionscli.ManagedHooksStep(permissionscli.Default(agentapp.Version, ""))},
		Posture:            agentharness.EnforcementPosture{Permissions: "hook_unverified", Caveats: []string{"Codex has no native seam for Vrooli's command-pattern rules; Vrooli records them beside the config and projects a PreToolUse hook, but hook firing requires a live canary on the installed Codex version."}},
		Groups: func(install agentinstall.Spec) ([]cliapp.SubcommandGroup, error) {
			pinnedVersion, err := install.PinnedVersion()
			if err != nil {
				return nil, fmt.Errorf("read Codex acquisition pin: %w", err)
			}
			return []cliapp.SubcommandGroup{
				configcli.Commands(configcli.Default()),
				permissionscli.HookCommands(permissionscli.Default(agentapp.Version, pinnedVersion)),
				permissionscli.Commands(permissionscli.Default(agentapp.Version, pinnedVersion)),
				agentapp.NPMUpstream(install, pinnedVersion, npmPackage),
			}, nil
		},
	})
}

// managedUpdateCommand keeps the resource-local convenience command on the
// same versioned, rollback-capable lifecycle path as `vrooli resource update`.
func managedUpdateCommand(command cliapp.Command) cliapp.Command {
	command.Description = "Update Codex through Vrooli's managed harness lifecycle"
	command.Run = func(args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("resource-codex update accepts no arguments; use `vrooli resource update codex`")
		}
		vrooli, err := exec.LookPath("vrooli")
		if err != nil {
			return fmt.Errorf("managed Codex updates require the Vrooli control plane on PATH: %w", err)
		}
		cmd := exec.Command(vrooli, "resource", "update", "codex")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
	return command
}
