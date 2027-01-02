package types

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

const (
	DisposableScenarioPending  = "start-pending"
	DisposableScenarioBlocked  = "blocked-containment"
	DisposableScenarioStarting = "starting"
	DisposableScenarioRunning  = "running"
	DisposableScenarioStopping = "stopping"
	// DisposableScenarioIndeterminate means this API process cannot prove
	// whether a child from an earlier process incarnation is still alive.
	// It must never be treated as stopped or admitted for a fresh start.
	DisposableScenarioIndeterminate = "indeterminate"
	DisposableScenarioStopped       = "stopped"
)

var disposableScenarioSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// DisposableScenarioInstance is the workspace-sandbox-owned identity record
// for one scenario inside one sandbox. The lifecycle variant is derived from
// SandboxID, never supplied by the caller. SourceRoot remains the sandbox's
// mutable view; it must only be executed by a containment-wrapped backend.
type DisposableScenarioInstance struct {
	SandboxID       uuid.UUID                `json:"sandboxId"`
	Scenario        string                   `json:"scenario"`
	Variant         string                   `json:"variant"`
	LockKey         string                   `json:"lockKey"`
	PortNamespace   string                   `json:"portNamespace"`
	SourceRoot      string                   `json:"sourceRoot"`
	BuildOutputRoot string                   `json:"buildOutputRoot"`
	StateRoot       string                   `json:"stateRoot"`
	Child           *DisposableScenarioChild `json:"-"`
	Status          string                   `json:"status"`
}

// DisposableScenarioChild identifies the exact process-group incarnation that
// owns a disposable scenario. It is evidence for restart reconciliation, not
// permission to signal a numeric PID by itself. Unsupported platforms leave
// this absent and remain fail-closed.
type DisposableScenarioChild struct {
	PID          int    `json:"pid"`
	ProcessGroup int    `json:"processGroup"`
	StartTicks   uint64 `json:"startTicks"`
	BootID       string `json:"bootId"`
}

func (c *DisposableScenarioChild) Valid() bool {
	if c == nil || c.PID <= 1 || c.ProcessGroup != c.PID || int64(c.StartTicks) <= 0 || strings.TrimSpace(c.BootID) != c.BootID {
		return false
	}
	bootID, err := uuid.Parse(c.BootID)
	return err == nil && bootID.String() == c.BootID
}

// DeriveDisposableScenarioInstance binds runtime identity, path roots, locks,
// and the lifecycle port namespace to persisted server-side sandbox metadata.
// Callers cannot choose any of these values. The sandbox must be active so
// the merged source path is mounted and the derived physical source root is
// unambiguous.
func DeriveDisposableScenarioInstance(sb *Sandbox, scenario, stateBase string) (DisposableScenarioInstance, error) {
	if sb == nil || sb.ID == uuid.Nil {
		return DisposableScenarioInstance{}, NewValidationError("sandbox", "sandbox identity is required")
	}
	if sb.Status != StatusActive {
		return DisposableScenarioInstance{}, NewStateError(&InvalidTransitionError{Current: sb.Status, Reason: "disposable scenario identity requires an active sandbox"})
	}
	scenario = strings.TrimSpace(scenario)
	if !disposableScenarioSlug.MatchString(scenario) {
		return DisposableScenarioInstance{}, NewValidationError("scenario", "scenario must be a lowercase slug")
	}
	if !filepath.IsAbs(sb.ScopePath) || !filepath.IsAbs(sb.ProjectRoot) || !filepath.IsAbs(sb.MergedDir) || !filepath.IsAbs(stateBase) {
		return DisposableScenarioInstance{}, NewValidationError("sandbox", "sandbox scope, project, merged, and state roots must be absolute")
	}
	scope := filepath.Clean(sb.ScopePath)
	project := filepath.Clean(sb.ProjectRoot)
	merged := filepath.Clean(sb.MergedDir)
	stateBase = filepath.Clean(stateBase)
	scenarioPath := filepath.Join(project, "scenarios", scenario)
	rel, err := filepath.Rel(scope, scenarioPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return DisposableScenarioInstance{}, NewValidationError("scenario", "scenario source must be inside the sandbox scope")
	}
	sourceRoot := filepath.Join(merged, rel)
	if _, err := filepath.Rel(merged, sourceRoot); err != nil {
		return DisposableScenarioInstance{}, NewValidationError("sandbox", "source root escapes the mounted sandbox")
	}
	if info, err := os.Stat(filepath.Join(sourceRoot, ".vrooli", "service.json")); err != nil || !info.Mode().IsRegular() {
		return DisposableScenarioInstance{}, NewValidationError("scenario", "scenario source does not contain a regular .vrooli/service.json manifest")
	}
	variant := "wsb-" + strings.ReplaceAll(sb.ID.String(), "-", "")
	stateRoot := filepath.Join(stateBase, "disposable-scenarios", sb.ID.String(), scenario)
	buildOutputRoot := filepath.Join(stateRoot, "build-output")
	return DisposableScenarioInstance{
		SandboxID:       sb.ID,
		Scenario:        scenario,
		Variant:         variant,
		LockKey:         scenario + "@" + variant,
		PortNamespace:   variant,
		SourceRoot:      sourceRoot,
		BuildOutputRoot: buildOutputRoot,
		StateRoot:       stateRoot,
		Status:          DisposableScenarioPending,
	}, nil
}
