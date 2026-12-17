package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/capabilityprobe"
	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessions"
)

// Only adapt plain interactive commands produced by Web Console. Custom
// scripts, subcommands and attributed launcher invocations own their argv.
func prepareDesktopOpenCode(ctx context.Context, command string, expectedMajor int) (sessionsH.OpenCodeLaunch, error) {
	plan := sessionsH.OpenCodeLaunch{Command: command}
	args := strings.Fields(command)
	if os.Getenv("VROOLI_DESKTOP_MODE") != "true" || len(args) == 0 || args[0] != "opencode" {
		return plan, nil
	}
	args = args[1:]
	var id string
	if len(args) >= 2 && args[0] == "--session" && opencodeversion.ValidSessionID(args[1]) {
		id = args[1]
		args = args[2:]
	}
	model, consumed := sessions.NativeModelOption(args)
	args = args[consumed:]
	if len(args) != 0 {
		return plan, nil
	}
	env := capabilityprobe.ManagedEnviron()
	path, err := capabilityprobe.ManagedLookPath("opencode")
	var version string
	if err == nil {
		version, err = probeOpenCodeVersion(ctx, path, "", env)
	}
	// A desktop update may have moved PATH to a different database.
	// Resolve from installed resources only, never a path from the saved row.
	if old := expectedMajor; old != 0 && (err != nil || providerMajor(version) != old) {
		if ctx.Err() != nil {
			return plan, ctx.Err()
		}
		target := managedOpenCodeTargets()[old]
		if !filepath.IsAbs(target.Path) {
			return plan, fmt.Errorf("%w: install or select OpenCode %d to resume this conversation", sessionsH.ErrFailedPrecondition, old)
		}
		path = target.Path
		version, err = probeOpenCodeVersion(ctx, path, "", env)
		if err != nil || providerMajor(version) != old {
			return plan, fmt.Errorf("%w: could not verify the installed OpenCode %d executable", sessionsH.ErrFailedPrecondition, old)
		}
	}
	if err != nil {
		return plan, fmt.Errorf("%w: %v", sessionsH.ErrFailedPrecondition, err)
	}
	plan.Executable = path
	plan.Version = version
	major := providerMajor(version)
	caps := opencodeversion.FromMajor(major)
	if !caps.IsV2() {
		return plan, nil
	}
	if id == "" {
		id, err = opencodeversion.NewSessionID(time.Now(), nil)
		if err != nil {
			return plan, fmt.Errorf("%w: could not allocate OpenCode session identity", sessionsH.ErrInternal)
		}
	}
	plan.SessionID = id
	plan.Command = "opencode --session " + id + " --standalone"
	if model != "" {
		agentName := ""
		if resolved, err := opencodeversion.ResolveDefaultAgent(path, "", nil, nil, true); err == nil {
			agentName = resolved
		}
		content, err := opencodeversion.MergeInteractiveModelForAgent(os.Getenv("OPENCODE_CONFIG_CONTENT"), model, agentName)
		if err != nil {
			return plan, fmt.Errorf("%w: %v", sessionsH.ErrFailedPrecondition, err)
		}
		plan.Environment = func(string) map[string]string { return map[string]string{"OPENCODE_CONFIG_CONTENT": content} }
	}
	return plan, nil
}

func (s *Server) prepareDesktopOpenCode(ctx context.Context, command string, expectedMajor int) (sessionsH.OpenCodeLaunch, error) {
	plan, err := prepareDesktopOpenCode(ctx, command, expectedMajor)
	if plan.Version != "" {
		s.opencodeWatcher.requestRefresh()
	}
	return plan, err
}
