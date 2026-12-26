package setup

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/envkit-go"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
)

func RunDevelopWithOptions(root, home string, opts Options, stdout, stderr io.Writer) error {
	return newSetupService(defaultSetupDeps(root)).RunDevelopWithOptions(root, home, opts, stdout, stderr)
}

func (s *setupService) RunDevelopWithOptions(root, home string, opts Options, stdout, stderr io.Writer) error {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if err := s.deps.currentHost().ValidateDevelop(); err != nil {
		return err
	}

	projectScenario, err := s.deps.loadProject(root)
	if err != nil {
		return err
	}

	if setupNeeded(home, root, projectScenario.Slug) {
		_, _ = fmt.Fprintln(stdout, "[INFO]    Running setup before develop")
		if err := s.RunSetupWithOptions(root, home, opts, stdout, stderr); err != nil {
			return err
		}
	}

	manager, err := s.deps.newPortsManager(root, home)
	if err != nil {
		return err
	}
	projectEnv, err := manager.BuildProjectEnvironment(projectScenario)
	if err != nil {
		return err
	}
	if err := s.applyDotEnv(root); err != nil {
		return err
	}
	overlay := make(envkit.Env, 0, len(projectEnv.EnvVars))
	for key, value := range projectEnv.EnvVars {
		overlay = append(overlay, key+"="+value)
	}
	env := envkit.WithOverlay(envkit.Env(os.Environ()), envkit.ForeignScenario, overlay)
	apiPort := resolveAPIPort(projectEnv.EnvVars)
	if apiPort <= 0 {
		apiPort = defaultAPIPort
	}
	if opts.RestartAPI && opts.DryRun {
		_, _ = fmt.Fprintf(stdout, "[dry-run] Would restart only the managed vrooli-api on port %d; scenarios and resources would remain running.\n", apiPort)
		return nil
	}
	// The project manifest supplies the default port, but an explicit
	// VROOLI_API_PORT override controls both the health probe and the child
	// process. Keep the launch environment aligned with the resolved port.
	env = envkit.WithOverlay(env, envkit.SameScenario, envkit.Env{"VROOLI_API_PORT=" + strconv.Itoa(apiPort)})

	healthy, err := s.deps.apiAlreadyHealthy(apiPort)
	if err != nil {
		return err
	}
	if opts.RestartAPI {
		stopped := s.deps.stopProjectAPI(apiPort)
		if len(stopped) == 0 && healthy {
			return fmt.Errorf("restart requested but no managed vrooli-api process owns port %d", apiPort)
		}
		if len(stopped) > 0 {
			_, _ = fmt.Fprintf(stdout, "[INFO]    Stopped managed vrooli-api (pid %d) for requested restart\n", stopped[0])
		}
		healthy = false
	}
	healthTimeout := tuning.SetupOperationTimeout()
	if !healthy {
		// An unhealthy project API that still holds the port would make the
		// fresh one fail to bind. minimouse kept one for 37 days, running from
		// a deleted checkout and answering 503 to every CLI call.
		if !opts.RestartAPI {
			for _, pid := range s.deps.stopProjectAPI(apiPort) {
				_, _ = fmt.Fprintf(stdout, "[INFO]    Stopped unhealthy vrooli-api (pid %d) holding port %d\n", pid, apiPort)
			}
		}
		spec, err := buildAPILaunchSpec(root, home, env, apiPort)
		if err != nil {
			return err
		}
		healthTimeout = developHealthTimeout(spec)
		if err := s.deps.startProjectAPI(root, spec, stdout, stderr); err != nil {
			return err
		}
	}

	if err := s.deps.healthCheck(apiPort, healthTimeout); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "🚀 Vrooli API healthy on port %d with native scenario management\n", apiPort)
	if !configurationAlreadyComplete(home, root) {
		developOpts := opts
		if developOpts.Onboarding == "" {
			developOpts.Onboarding = onboardinghandoff.ModeURL
		}
		if _, handoffErr := s.runOnboardingHandoff(root, home, developOpts, stdout, stderr); handoffErr != nil {
			_, _ = fmt.Fprintf(stderr, "[WARN]    Onboarding handoff unavailable: %v\n", handoffErr)
		}
	}
	if strings.EqualFold(strings.TrimSpace(opts.Scenarios), setupNone) {
		_, _ = fmt.Fprintln(stdout, "Vrooli orchestrator skipped (--scenarios none)")
		return nil
	}
	return s.deps.startOrchestrator(root, home, stdout, stderr)
}

func developHealthTimeout(spec apiLaunchSpec) time.Duration {
	// A release install intentionally carries the bootstrap CLI, not a second
	// project API binary. The first develop therefore falls back to `go run`,
	// which may need to download the pinned toolchain and module graph on a
	// genuinely fresh host. Keep the normal fast-start budget for prebuilt
	// launchers while giving that one cold path enough deterministic runway.
	if filepath.Base(spec.Command) == "go" && len(spec.Args) > 0 && spec.Args[0] == "run" {
		return tuning.SetupExtendedOperationTimeout()
	}
	if filepath.Base(spec.Command) == "vrooli-api" {
		return tuning.ProjectAPIStartupTimeout()
	}
	return tuning.SetupOperationTimeout()
}

func (s *setupService) applyDotEnv(root string) error {
	values, err := s.deps.loadDotEnv(filepath.Join(root, ".env"))
	if err != nil {
		return err
	}
	for key, value := range values {
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return nil
}

func loadDotEnv(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	defer file.Close()

	values := map[string]string{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if key != "" {
			values[key] = value
		}
	}
	return values, scanner.Err()
}

func resolveAPIPort(values map[string]string) int {
	if raw := strings.TrimSpace(os.Getenv("VROOLI_API_PORT")); raw != "" {
		if port, err := strconv.Atoi(raw); err == nil && port > 0 {
			return port
		}
	}
	if raw := strings.TrimSpace(values["VROOLI_API_PORT"]); raw != "" {
		if port, err := strconv.Atoi(raw); err == nil && port > 0 {
			return port
		}
	}
	return defaultAPIPort
}

// apiProcessOps are the host operations stopManagedProjectAPI needs.
type apiProcessOps struct {
	listeners func(port int) []int
	exePath   func(pid int) (string, error)
	kill      func(pid int, force bool) error
	alive     func(pid int) bool
	grace     time.Duration
}

func defaultAPIProcessOps() apiProcessOps {
	return apiProcessOps{
		listeners: func(port int) []int {
			var pids []int
			for _, listener := range network.CaptureTCPListenerSnapshot().Listening(port).Listeners {
				if listener.PID > 0 {
					pids = append(pids, listener.PID)
				}
			}
			return pids
		},
		exePath: platform.ProcessExecutablePath,
		kill:    platform.KillProcess,
		alive:   platform.IsPIDRunning,
		grace:   5 * time.Second,
	}
}

// stopManagedProjectAPI stops every vrooli-api process listening on port and
// returns their pids. Only the project API's own executable is touched: a port
// held by any other program is left for the launch to report.
func stopManagedProjectAPI(port int, ops apiProcessOps) []int {
	var stopped []int
	for _, pid := range ops.listeners(port) {
		exe, err := ops.exePath(pid)
		if err != nil {
			continue
		}
		name := filepath.Base(exe)
		base := strings.TrimSuffix(strings.TrimSuffix(name, " (deleted)"), ".exe")
		// Atomic replacement renames the old executable before unlinking it.
		// Linux then reports this exact basename for a still-running old API.
		// Keep the exception narrow so similarly named scenario binaries are
		// never treated as the project API.
		managed := base == "vrooli-api" || (name == ".vrooli-displaced-vrooli-api (deleted)" && base == ".vrooli-displaced-vrooli-api")
		if !managed {
			continue
		}
		if ops.kill(pid, false) != nil {
			continue
		}
		deadline := time.Now().Add(ops.grace)
		for ops.alive(pid) && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		if ops.alive(pid) {
			_ = ops.kill(pid, true)
		}
		stopped = append(stopped, pid)
	}
	return stopped
}

func apiAlreadyHealthy(port int) (bool, error) {
	client := &http.Client{Timeout: tuning.SetupHTTPProbeTimeout()}
	response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
	if err != nil {
		return false, nil
	}
	defer response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300, nil
}
