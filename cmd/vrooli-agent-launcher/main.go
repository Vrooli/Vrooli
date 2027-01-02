// Command vrooli-agent-launcher is the shared, best-effort attribution
// boundary for native coding-agent binaries. It never interprets agent
// arguments as shell text.
//
// It has two modes, chosen by argv[0]:
//
//   - Shim mode, when invoked under an agent's own name (a link named `codex`,
//     `claude`, …). This is how attribution reaches every shell, including
//     non-interactive ones, without editing a shell profile.
//   - Explicit mode, when invoked as itself with --agent.
//
// Both modes end the same way: the process attributes the run and then replaces
// its own image with the agent, so nothing of the launcher survives into the
// agent's lifetime. See cliutil.LaunchCodingAgent.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/envkit-go"
	"github.com/vrooli/platform-go/rlimitexec"
	"github.com/vrooli/vrooli/internal/cli/vroolicli/sessioncontain"
	"github.com/vrooli/vrooli/internal/cli/vroolicli/sessionlease"
	"github.com/vrooli/vrooli/internal/tuning"
	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
)

func main() {
	// The macOS session ceiling re-execs through this binary as an rlimit
	// shim before anything else runs (platform-go/rlimitexec).
	rlimitexec.MaybeRun(os.Args)
	sessioncontain.Register()
	sessionlease.Register()
	if runner, ok := cliutil.ShimAliasFromArgv0(os.Args[0]); ok {
		os.Exit(runShim(runner, os.Args[1:]))
	}
	if err := run(os.Args[1:]); err != nil {
		os.Exit(reportLaunchError(err))
	}
}

// reportLaunchError maps a launch outcome onto this process's exit status,
// preserving the agent's own exit code whenever the agent actually ran.
func reportLaunchError(err error) int {
	var launchErr *cliutil.AgentLaunchError
	if errors.As(err, &launchErr) {
		fmt.Fprintln(os.Stderr, "vrooli-agent-launcher:", err)
		return 1
	}
	if code := cliutil.ChildExitCode(err); code >= 0 {
		return code
	}
	fmt.Fprintln(os.Stderr, "vrooli-agent-launcher:", err)
	return 1
}

// runShim launches the agent this binary was invoked as.
//
// The contract is fail-open: attribution is observability, so no failure inside
// this process may stop the operator's agent from starting. The only outcome
// that legitimately fails is "the real agent is not installed", because then
// there is nothing to fall back to.
func runShim(runner string, args []string) int {
	self := shimSelfPath()

	if argv, ok := managedUpdateCommand(runner, args); ok {
		return runManagedUpdate(argv, self)
	}

	err := launchWithRecovery(runner, args, self)
	if err == nil {
		return 0
	}
	return reportLaunchError(err)
}

// launchWithRecovery runs the attributed launch and converts a panic in the
// attribution path into a direct, unattributed exec of the real agent. A bug in
// Vrooli's own code must cost the operator their attribution, never their
// session.
func launchWithRecovery(runner string, args []string, self string) (err error) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		fmt.Fprintf(os.Stderr, "vrooli-agent-launcher: attribution failed (%v); starting %s unattributed\n", recovered, runner)
		err = execUnattributed(runner, args, self)
	}()

	return cliutil.LaunchCodingAgent(context.Background(), cliutil.AgentLaunchRequest{
		Agent: runner,
		Args:  args,
		FinalizeLaunch: func(agent, path, dir string, args, environment []string) ([]string, []string, error) {
			args, environment = adaptOpenCodeInteractive(agent, path, dir, args, environment)
			return args, environment, nil
		},
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		LookPathInEnvironment: func(binary string, environment []string) (string, error) {
			return cliutil.ResolveAgentBinaryExcludingInEnvironment(binary, self, environment)
		},
	})
}

// execUnattributed is the last-resort path: resolve the real agent and replace
// this process with it, carrying no identity at all.
func execUnattributed(runner string, args []string, self string) error {
	binary, err := cliutil.CodingAgentBinary(runner)
	if err != nil {
		return err
	}
	environment := envkit.Toolchain(envkit.WithOverlay(envkit.Env(os.Environ()), envkit.DelegatedAgent, nil), envkit.ToolchainOptions{Width: tuning.BuildWidth()})
	childEnvironment := []string(environment)
	workingDir := ""
	if launchContext, contextErr := cliutil.ResolveLaunchContext(cliutil.LaunchContextRequest{Environment: childEnvironment}); contextErr == nil {
		workingDir = launchContext.WorkingDir
		childEnvironment = cliutil.PrepareLaunchEnvironment(childEnvironment, launchContext)
	}
	path, err := cliutil.ResolveAgentBinaryExcludingInEnvironment(binary, self, childEnvironment)
	if err != nil {
		return &cliutil.AgentLaunchError{Agent: runner, Err: err}
	}
	args, childEnvironment = cliutil.ApplyUsageMode(runner, args, childEnvironment)
	args, childEnvironment = adaptOpenCodeInteractive(runner, path, workingDir, args, childEnvironment)
	return cliutil.ExecAgentInDir(path, binary, args, childEnvironment, workingDir)
}

// shimSelfPath resolves this executable so the PATH search can refuse to
// resolve back to it. An unresolvable path yields "", which the resolver treats
// as "cannot be self" — the safe direction, since a failed comparison must
// never hide the real agent.
func shimSelfPath() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	return path
}

func run(args []string) error {
	fs := flag.NewFlagSet("vrooli-agent-launcher", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agent := fs.String("agent", "", "coding-agent runner")
	sourcePath := fs.String("model-source", "", "per-session model source JSON file; credential supplied through its secret_env")
	command := fs.Bool("command", false, "protected command session; no coding model")
	task := fs.String("task", "", "optional task UUID to associate")
	stepLimit := fs.Int("step-limit", 0, "OpenCode per-launch agent step limit")
	requireIdentity := fs.Bool("require-native-identity", false, "protected startup; broker refusal is terminal")
	if err := fs.Parse(args); err != nil {
		return err
	}
	remaining := fs.Args()
	var source *cliutil.ModelSource
	if *sourcePath != "" {
		data, err := os.ReadFile(*sourcePath)
		if err != nil {
			return fmt.Errorf("read model source: %w", err)
		}
		source = &cliutil.ModelSource{}
		if err := json.Unmarshal(data, source); err != nil {
			return errors.New("invalid model source selection")
		}
	}
	if *command {
		if *agent != "" || source != nil {
			return errors.New("--command cannot select an agent or model source")
		}
		_, err := cliutil.LaunchCommandSessionResult(context.Background(), cliutil.AgentLaunchRequest{
			TaskID: *task, Args: remaining, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		})
		return err
	}
	if strings.TrimSpace(*agent) == "" {
		if len(remaining) == 0 {
			return errors.New("usage: vrooli-agent-launcher --agent <runner> [--task <uuid>] -- [agent args]")
		}
		*agent = remaining[0]
		remaining = remaining[1:]
	}

	if *stepLimit < 0 || int64(*stepLimit) > 2147483647 || (*stepLimit > 0 && *agent != "opencode") {
		return errors.New("--step-limit requires OpenCode and a positive 32-bit integer")
	}

	// Resolve past our own shims here too. Without this, an explicit
	// `vrooli-agent-launcher --agent codex` resolves `codex` to the shim we
	// installed on PATH and execs through it, adding a pointless hop.
	self := shimSelfPath()
	return cliutil.LaunchCodingAgent(context.Background(), cliutil.AgentLaunchRequest{
		Agent:                 *agent,
		ModelSource:           source,
		TaskID:                *task,
		RequireNativeIdentity: *requireIdentity,
		Args:                  remaining,
		FinalizeLaunch: func(agent, path, dir string, args, env []string) ([]string, []string, error) {
			args, env = adaptOpenCodeInteractive(agent, path, dir, args, env)
			if *stepLimit == 0 {
				return args, env, nil
			}
			return opencodeversion.ApplyStepLimit(path, dir, args, env, *stepLimit)
		},
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		LookPathInEnvironment: func(binary string, environment []string) (string, error) {
			return cliutil.ResolveAgentBinaryExcludingInEnvironment(binary, self, environment)
		},
	})
}
