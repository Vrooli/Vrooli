package main

import (
	"os"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/cli-core/cliutil"
	"web-console/internal/sessions"
	"web-console/session"
)

// A portable desktop may run a native CLI directly, without the host's
// attribution shim. Prepare the same home the launcher would have selected
// before the shell starts, so its very first message reaches the pane reader.
func desktopAgentHome(agent, command string) session.LocalLaunchEnvironment {
	if os.Getenv("VROOLI_DESKTOP_MODE") != "true" {
		return nil
	}
	descriptor, ok := harness.Active().ByID(agent)
	if !ok || descriptor.HomeIsolation.Kind != harness.HomeIsolationEnv || !directAgentStart(descriptor, command) {
		return nil
	}
	return func(id string) map[string]string {
		if !validAgentHomeID(id) {
			return nil
		}
		env := cliutil.PrepareWebConsoleAgentHome(descriptor.ID, []string{
			"WC_WEB_CONSOLE_SESSION_ID=" + id,
			"WC_SESSION_STATE_ROOT=" + resolveSessionStateRoot(),
		})
		settings := make(map[string]string)
		for _, key := range []string{descriptor.HomeIsolation.Env, descriptor.HomeIsolation.SessionsEnv} {
			if key == "" {
				continue
			}
			if value := sessionEnvironmentValue(env, key); value != "" {
				settings[key] = value
			}
		}
		return settings
	}
}

// Only recognize interactive starts emitted by the launcher. In particular,
// a native resume, sign-in, or custom command may need the shared user home.
func directAgentStart(d harness.Descriptor, command string) bool {
	fields := strings.Fields(command)
	if len(fields) == 0 || fields[0] != d.Binary || shellSyntax.MatchString(command) {
		return false
	}
	// A native Grok launch can name a model even without a billing
	// catalog. Transcript isolation is independent of catalog availability.
	for args := fields[1:]; len(args) > 0; {
		if d.ID == "codex" {
			if _, n, _ := sessions.CodexModelOption(args); n > 0 {
				args = args[n:]
				continue
			}
		} else if d.ID == "grok" || d.Features.ModelSelection != nil {
			if _, n := sessions.NativeModelOption(args); n > 0 {
				args = args[n:]
				continue
			}
		}
		flag := args[0]
		args = args[1:]
		if d.ID == "codex" && (flag == "--yolo" || flag == "--no-alt-screen") {
			continue
		}
		if len(args) == 0 {
			return false
		}
		value := args[0]
		args = args[1:]
		if limit := d.Features.ContextLimit; limit != nil && limit.Kind == harness.ContextLimitArg && flag == "-c" {
			raw, ok := strings.CutPrefix(value, limit.Key+"=")
			tokens, err := strconv.ParseInt(raw, 10, 64)
			if ok && err == nil && tokens > 0 {
				continue
			}
		}
		return false
	}
	return true
}
