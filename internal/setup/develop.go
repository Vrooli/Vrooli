package setup

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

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

	apiPort, env, err := s.apiSettings(root, home, projectScenario)
	if err != nil {
		return err
	}
	if opts.DryRun {
		plan := "start the vrooli-api on port %d if it does not answer, then the apps that stay on"
		if opts.RestartAPI {
			plan = "restart only the managed vrooli-api on port %d; scenarios and resources would remain running"
		}
		_, _ = fmt.Fprintf(stdout, "[dry-run] Would "+plan+". Nothing was changed.\n", apiPort)
		return nil
	}
	if err := s.applyDotEnv(root); err != nil { // the apps started below read it too
		return err
	}
	if err := s.ensureAPI(opts.Context, root, home, apiPort, env, opts.RestartAPI, stdout, stderr); err != nil {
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
