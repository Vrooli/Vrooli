// Package components resolves the declared host components against this host:
// what is bundled or on PATH, which platform artifact applies, which transports
// require it, and the exact guided next action when it is missing. It reads
// declarations and host tool resolution only; it never installs or mutates a
// host tool.
package components

import (
	"context"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Consumer is one adapter that declares a component requirement.
type Consumer struct {
	StrategyID string `json:"strategy_id"`
	Required   bool   `json:"required"`
	Reason     string `json:"reason,omitempty"`
}

// Health is the bounded result of running a component's declared health probe.
type Health struct {
	Status     string    `json:"status"`
	ObservedAt time.Time `json:"observed_at"`
	ExitCode   int       `json:"exit_code,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	DurationMS int64     `json:"duration_ms,omitempty"`
}

const (
	HealthReady       = "ready"
	HealthFailed      = "failed"
	HealthUnavailable = "unavailable"
)

// Readiness is one component's declared contract resolved against this host.
type Readiness struct {
	Name           string                        `json:"name"`
	Title          string                        `json:"title"`
	Kind           string                        `json:"kind"`
	Reason         string                        `json:"reason"`
	License        string                        `json:"license"`
	Notice         string                        `json:"notice,omitempty"`
	Notes          string                        `json:"notes,omitempty"`
	Available      bool                          `json:"available"`
	Path           string                        `json:"path,omitempty"`
	Source         hosttools.Source              `json:"source"`
	NextAction     string                        `json:"next_action,omitempty"`
	ActionID       string                        `json:"action_id,omitempty"`
	ActionIDs      strategy.ComponentActions     `json:"action_ids"`
	Artifacts      []strategy.ComponentArtifact  `json:"artifacts"`
	HostArtifact   *strategy.ComponentArtifact   `json:"host_artifact,omitempty"`
	ArtifactPinned bool                          `json:"artifact_pinned"`
	Installable    bool                          `json:"installable"`
	InstallReason  string                        `json:"install_reason,omitempty"`
	Staged         *StagedProvenance             `json:"staged,omitempty"`
	RequiredBy     []Consumer                    `json:"required_by,omitempty"`
	HealthCheck    strategy.ComponentHealthCheck `json:"health_check"`
	Health         *Health                       `json:"health,omitempty"`
}

// StagedProvenance is what the bundle actually shipped for one component: the
// target platform, whether it was a reviewed release staging, and the resolved
// tool's recorded digest, source and license from the release manifest the
// stager writes beside the binaries. It is absent when the tool resolves from
// PATH or from a bundle older than the manifest.
type StagedProvenance struct {
	Platform   string `json:"platform"`
	Release    bool   `json:"release"`
	Executable string `json:"executable,omitempty"`
	Digest     string `json:"digest,omitempty"`
	Source     string `json:"source,omitempty"`
	License    string `json:"license,omitempty"`
}

// ReadinessFor resolves every declared component for one host, attaching the
// adapters that require it. Profiles are keyed by strategy id. resolve may be
// nil to use hosttools.Resolve.
func ReadinessFor(profiles map[string]strategy.Profile, hostOS substrate.HostOS, arch string, resolve func(string) hosttools.Resolution) []Readiness {
	if resolve == nil {
		resolve = hosttools.Resolve
	}
	declared := strategy.Components()
	out := make([]Readiness, 0, len(declared))
	for _, component := range declared {
		resolution := resolve(component.Name)
		readiness := Readiness{
			Name: component.Name, Title: component.Title, Kind: component.Kind,
			Reason: component.Reason, License: component.License, Notice: component.Notice, Notes: component.Notes,
			Available: resolution.Available, Path: resolution.Path, Source: resolution.Source,
			ActionIDs: component.Actions, Artifacts: append([]strategy.ComponentArtifact(nil), component.Artifacts...),
			HostArtifact: component.ComponentForHost(string(hostOS), arch),
			HealthCheck:  component.HealthCheck,
		}
		readiness.ArtifactPinned = readiness.HostArtifact != nil && readiness.HostArtifact.Pinned()
		installSupport := ManagedInstallSupport(component, string(hostOS), arch)
		readiness.Installable = installSupport.Installable
		readiness.InstallReason = installSupport.Reason
		if resolution.Source == hosttools.SourceBundled && strings.TrimSpace(resolution.Path) != "" {
			readiness.Staged = stagedProvenance(component.Name, resolution.Path)
		}
		if !readiness.Available {
			readiness.ActionID = component.Actions.Install
			if spec, ok := strategy.Action(component.Actions.Install); ok {
				readiness.NextAction = spec.Instructions
			}
		}
		for _, strategyID := range sortedProfileIDs(profiles) {
			profile := profiles[strategyID]
			for _, requirement := range profile.Components {
				if requirement.Name != component.Name {
					continue
				}
				readiness.RequiredBy = append(readiness.RequiredBy, Consumer{StrategyID: strategyID, Required: requirement.Required, Reason: requirement.Reason})
			}
		}
		out = append(out, readiness)
	}
	return out
}

// stagedProvenance reads the release manifest beside a bundled tool and returns
// what the bundle shipped for one component, or nil when the tree carries no
// manifest.
func stagedProvenance(name, resolvedPath string) *StagedProvenance {
	bundle, ok := hosttools.ReadStaged(filepath.Dir(resolvedPath))
	if !ok {
		return nil
	}
	tool, ok := bundle.Tools[name]
	if !ok {
		return nil
	}
	return &StagedProvenance{
		Platform:   bundle.Platform.OS + "-" + bundle.Platform.Arch,
		Release:    bundle.Release,
		Executable: tool.Executable,
		Digest:     tool.Digest(),
		Source:     tool.Source,
		License:    tool.License,
	}
}

func sortedProfileIDs(profiles map[string]strategy.Profile) []string {
	ids := make([]string, 0, len(profiles))
	for id := range profiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Verify runs one component's declared health probe against its resolved path.
// It uses a bounded timeout and returns a typed status; a missing tool is
// unavailable rather than failed.
func Verify(ctx context.Context, name string) (Health, bool) {
	component, ok := strategy.ComponentByName(name)
	if !ok {
		return Health{}, false
	}
	resolution := hosttools.Resolve(component.Name)
	return Check(ctx, component, resolution), true
}

// Check executes one health probe with an explicit resolution. It is exported
// for tests and for a caller that manages its own tool directory.
func Check(ctx context.Context, component strategy.Component, resolution hosttools.Resolution) Health {
	now := time.Now().UTC()
	health := Health{Status: HealthUnavailable, ObservedAt: now}
	if !resolution.Available || strings.TrimSpace(resolution.Path) == "" {
		health.Detail = "component is not resolved"
		return health
	}
	timeout := time.Duration(component.HealthCheck.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	command := exec.CommandContext(checkCtx, resolution.Path, component.HealthCheck.Command...)
	hosttools.HideWindow(command)
	output, err := command.CombinedOutput()
	health.DurationMS = time.Since(start).Milliseconds()
	health.Detail = firstOutputLine(string(output))
	if err != nil {
		health.Status = HealthFailed
		if exitErr, ok := err.(*exec.ExitError); ok {
			health.ExitCode = exitErr.ExitCode()
		}
		if health.Detail == "" {
			health.Detail = err.Error()
		}
		return health
	}
	health.Status = HealthReady
	return health
}

func firstOutputLine(output string) string {
	line := strings.TrimSpace(output)
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = line[:idx]
	}
	runes := []rune(line)
	if len(runes) > 200 {
		runes = runes[:200]
	}
	return strings.TrimSpace(string(runes))
}
