package seeds

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/envkit-go"
)

const (
	// SeedsFolder is the name of the seeds folder within playbooks.
	SeedsFolder = "seeds"
	// GoEntrypoint is the preferred seed entrypoint (executed via go run).
	GoEntrypoint = "seed.go"
	// ShellEntrypoint is the legacy-compatible seed entrypoint (bash).
	ShellEntrypoint = "seed.sh"
)

// FileManager manages seed scripts from the filesystem.
type FileManager struct {
	scenarioDir      string
	appRoot          string
	targetAPIBase    string
	isolationEnv     envkit.Env
	operationChanged func(*OperationRecord) error
	operationRoot    string
}

func (m *FileManager) WithOperationRoot(dir string) *FileManager { m.operationRoot = dir; return m }

// WithOperationRecorder transfers the pre-dispatch native identity to the
// durable seed owner. Failure to record refuses launch.
func (m *FileManager) WithOperationRecorder(record func(*OperationRecord) error) *FileManager {
	m.operationChanged = record
	return m
}

// WithIsolationEnv binds the owner's per-run storage environment to the child
// process. It never changes the serving Workflow Health process's environment.
func (m *FileManager) WithIsolationEnv(values map[string]string) *FileManager {
	m.isolationEnv = make(envkit.Env, 0, len(values))
	for key, value := range values {
		m.isolationEnv = append(m.isolationEnv, key+"="+value)
	}
	return m
}

// WithTargetAPIBase binds the seed to the API of the instance under test.
// Seeds must never discover a control-plane port implicitly.
func (m *FileManager) WithTargetAPIBase(baseURL string) *FileManager {
	m.targetAPIBase = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return m
}

// NewManager creates a new seed manager.
func NewManager(scenarioDir, appRoot string) *FileManager {
	return &FileManager{scenarioDir: scenarioDir, appRoot: appRoot}
}

// SeedsDir returns the path to the seeds directory.
func (m *FileManager) SeedsDir() string {
	return filepath.Join(m.scenarioDir, "bas", "seeds")
}

// HasSeeds returns true if the seeds directory exists with a supported entrypoint.
func (m *FileManager) HasSeeds() bool {
	args, _ := m.entrypoint()
	return len(args) > 0
}

// Apply runs the selected entrypoint. Cleanup belongs to the same lease
// that allocated the private backing and owns the worker.
func (m *FileManager) Apply(ctx context.Context) error {
	args, _ := m.entrypoint()
	if len(args) == 0 {
		return fmt.Errorf("declared seed entrypoint is unavailable")
	}
	if err := m.runScript(ctx, args[0], args[1:]...); err != nil {
		return fmt.Errorf("seed execution failed: %w", err)
	}
	return nil
}

// runScript executes a seed script with the appropriate environment.
func (m *FileManager) runScript(ctx context.Context, command string, args ...string) error {
	// This executes source from a different scenario. Never inherit the serving
	// process's authentication, hook tokens, model keys, shell startup hooks,
	// database routing, or scenario-relative environment.
	var tools envkit.Env
	for _, key := range []string{"PATH", "HOME", "USERPROFILE", "TEMP", "TMPDIR", "SystemRoot", "COMSPEC", "PATHEXT", "GOCACHE", "GOMODCACHE", "GOPATH", "GOROOT", "GOMAXPROCS", "LANG", "LC_ALL", "TZ"} {
		if value, ok := os.LookupEnv(key); ok {
			tools = append(tools, key+"="+value)
		}
	}
	base := envkit.WithOverlay(tools, envkit.ForeignScenario, m.isolationEnv)
	env := envkit.WithOverlay(base, envkit.SameScenario, envkit.Env{
		fmt.Sprintf("TEST_GENIE_SCENARIO_DIR=%s", m.scenarioDir),
		fmt.Sprintf("TEST_GENIE_REPO_ROOT=%s", m.appRoot),
		fmt.Sprintf("VROOLI_ROOT=%s", m.appRoot),
		fmt.Sprintf("TEST_GENIE_TARGET_API_BASE=%s", m.targetAPIBase),
		"TEST_GENIE_SEEDS=1",
	})
	if err := m.runOwnedScript(ctx, command, args, env); err != nil {
		return fmt.Errorf("seed command %s %s failed: %w", command, strings.Join(args, " "), err)
	}
	return nil
}

// entrypoint returns the command and path for the best-available seed runner.
func (m *FileManager) entrypoint() ([]string, string) {
	seedsDir := m.SeedsDir()
	goPath := filepath.Join(seedsDir, GoEntrypoint)
	if info, err := os.Lstat(goPath); err == nil && info.Mode().IsRegular() {
		// The scenario root is not the Go module. Resolve the seed against
		// the API owner's existing dependencies without rewriting manifests.
		module := filepath.Join(m.scenarioDir, "api")
		if mod, err := os.Stat(filepath.Join(module, "go.mod")); err == nil && mod.Mode().IsRegular() {
			return []string{"go", "-C", "api", "run", "-mod=readonly", filepath.Join("..", "bas", SeedsFolder, GoEntrypoint)}, goPath
		}
		return []string{"go", "run", goPath}, goPath
	}

	shellPath := filepath.Join(seedsDir, ShellEntrypoint)
	if info, err := os.Lstat(shellPath); err == nil && info.Mode().IsRegular() {
		return []string{"bash", shellPath}, shellPath
	}
	return nil, ""
}
