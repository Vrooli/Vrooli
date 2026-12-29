package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/process"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

// CapacitySyncRefresh reports process ownership. A successful poll is a
// separate observation, available through capacity-sync --once.
type CapacitySyncRefresh struct {
	Resource    string `json:"resource"`
	ParentPID   int    `json:"parent_pid"`
	PreviousPID int    `json:"previous_pid"`
	PID         int    `json:"pid"`
	Action      string `json:"action"`
}

// RefreshOllamaCapacitySync updates only the reporting companion after a CLI
// install. A daemon restart would evict loaded models and drain the edge.
func RefreshOllamaCapacitySync(ctx context.Context, probeURL string, check bool) (CapacitySyncRefresh, error) {
	const resource = "ollama"
	var result CapacitySyncRefresh
	if runtime.GOOS != "linux" || os.Getenv(activityNetworkJoinedEnv) == "1" {
		return result, fmt.Errorf("capacity-sync refresh requires the Linux host network")
	}
	err := withManagedServiceLifecycleLock(ctx, resource, func() error {
		root, err := buildinfo.ResolveSourceRoot()
		if err != nil {
			return err
		}
		m, err := manifestpkg.Load(defaultResourceManifestPath(root, resource))
		if err != nil {
			return err
		}
		c, err := ollamaCapacityCompanion(m, probeURL)
		if err != nil {
			return err
		}
		bin, err := exec.LookPath(c.Command)
		if err != nil {
			return err
		}
		self, err := processImageInfo(os.Getpid())
		if err != nil {
			return err
		}
		supervisor, _, err := managedServiceSupervisorFor(resource)
		if err != nil {
			return err
		}
		parent, running, err := supervisor.Status()
		if err != nil || !running || parent.PID <= 1 || parent.Incarnation == "" {
			return fmt.Errorf("no verified running Ollama owner (running=%t, err=%v)", running, err)
		}
		dir, err := resolveCompanionDir(resource)
		if err != nil {
			return err
		}
		owner := managedCapacitySync{
			resource: resource, companion: c, dir: dir, bin: bin, installed: self,
			supervisor: supervisor, parent: parent,
		}
		result, err = owner.refresh(ctx, check, func(retiredPID int) error {
			if err := verifyCompanionPIDAbsentFromScope(resource, c.Name, parent.PID, retiredPID); err != nil {
				return err
			}
			if other, err := findExistingCompanion(resource, c, bin, parent.PID); err != nil || other != 0 {
				return fmt.Errorf("capacity-sync scope is no longer empty (pid=%d, err=%v)", other, err)
			}
			// Reuse normal placement, detached environment and PID publication.
			c.Command = bin
			return startCompanion(resource, c, m.Orchestration.RecoveryAttempts, parent.PID)
		})
		return err
	})
	return result, err
}

func ollamaCapacityCompanion(m ResourceManifest, probeURL string) (ResourceCompanion, error) {
	if m.Name != "ollama" || m.Driver != manifestpkg.DriverManagedService || m.ManagedService == nil ||
		m.CLI == nil || m.CLI.Command != "resource-ollama" ||
		m.Acceleration == nil || m.Acceleration.Claim == nil || probeURL == "" || m.Acceleration.IdleProbe != probeURL {
		return ResourceCompanion{}, fmt.Errorf("capacity-sync requires the managed Ollama manifest and its declared host probe")
	}
	var found ResourceCompanion
	for _, c := range m.Companions {
		if c.Name != "capacity-sync" {
			continue
		}
		if found.Name != "" || c.Command != m.CLI.Command || !slices.Equal(c.Args, []string{c.Name}) {
			return ResourceCompanion{}, fmt.Errorf("unexpected or ambiguous Ollama capacity-sync declaration")
		}
		found = c
	}
	if found.Name == "" {
		return ResourceCompanion{}, fmt.Errorf("Ollama has no declared capacity-sync companion")
	}
	return found, nil
}

type managedCapacitySync struct {
	resource   string
	companion  ResourceCompanion
	dir, bin   string
	installed  os.FileInfo
	supervisor *ManagedServiceSupervisor
	parent     ManagedServiceState
}

func processImageInfo(pid int) (os.FileInfo, error) {
	image, err := platform.OpenProcessExecutable(pid)
	if err != nil {
		return nil, err
	}
	defer image.Close()
	return image.Stat()
}

func (o managedCapacitySync) verifyOwner() error {
	parent, running, err := o.supervisor.Status()
	if err != nil || !running || !sameManagedServiceOwner(o.parent, parent) {
		return fmt.Errorf("supervised %s owner changed during capacity-sync refresh (running=%t, err=%v)", o.resource, running, err)
	}
	info, err := os.Stat(o.bin)
	if err != nil || !filepath.IsAbs(o.bin) || !os.SameFile(o.installed, info) {
		return fmt.Errorf("run refresh from the installed %s CLI on PATH", o.resource)
	}
	return nil
}

func (o managedCapacitySync) trackedPID() (int, error) {
	pid, ok := readCompanionPID(filepath.Join(o.dir, o.companion.Name+".pid"))
	state, recorded := readCompanionPID(filepath.Join(o.dir, o.companion.Name+".state"))
	if !ok || !recorded || pid <= 1 || pid != state || pid == o.parent.PID || pid == os.Getpid() {
		return 0, fmt.Errorf("capacity-sync requires matching companion PID and state records")
	}
	return pid, nil
}

var errReporterScopePending = errors.New("reporter not visible in its service scope")

func (o managedCapacitySync) current(pid int) (bool, error) {
	if err := o.verifyOwner(); err != nil {
		return false, err
	}
	// The normal recovery owner checks uniqueness in the canonical scope
	// and the exact executable path, including an atomically replaced CLI.
	scoped, err := findExistingCompanion(o.resource, o.companion, o.bin, o.parent.PID)
	if err != nil {
		return false, err
	}
	if scoped == 0 {
		return false, fmt.Errorf("capacity-sync PID %d lacks unique host scope and exact argv proof: %w", pid, errReporterScopePending)
	}
	args, err := platform.ProcessArguments(pid)
	want := append([]string{o.bin}, companionLaunchArgs(o.resource, o.companion, o.dir, o.parent.PID)...)
	if scoped != pid || !sameNetworkNamespace(pid, os.Getpid()) || err != nil || !slices.Equal(args, want) {
		return false, fmt.Errorf("capacity-sync PID %d lacks unique host scope and exact argv proof", pid)
	}
	image, err := processImageInfo(pid)
	if err != nil {
		return false, err
	}
	return os.SameFile(o.installed, image), nil
}

func (o managedCapacitySync) refresh(ctx context.Context, check bool, replace func(int) error) (CapacitySyncRefresh, error) {
	var result CapacitySyncRefresh
	pid, err := o.trackedPID()
	if err != nil {
		return result, err
	}
	// Pin before inspecting. Even if the PID is reused after the last check,
	// the signal and exit observation can only reach this incarnation.
	handle, err := process.OpenHandle(pid)
	if err != nil {
		return result, err
	}
	defer handle.Close()
	current, err := o.current(pid)
	if err != nil {
		return result, err
	}
	if alive, err := handle.Alive(); err != nil || !alive {
		return result, fmt.Errorf("capacity-sync PID %d is no longer verifiably alive", pid)
	}
	result = CapacitySyncRefresh{Resource: o.resource, ParentPID: o.parent.PID, PreviousPID: pid, PID: pid, Action: "current"}
	if current {
		return result, nil
	}
	result.Action = "would_refresh"
	if check {
		return result, nil
	}
	if tracked, err := o.trackedPID(); err != nil || tracked != pid {
		return result, fmt.Errorf("capacity-sync tracking changed before refresh")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := handle.Signal(false); err != nil {
		return result, fmt.Errorf("signal capacity-sync PID %d: %w", pid, err)
	}
	// Once signalled, finish the bounded handoff even if the caller leaves.
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), companionStopTimeout)
	defer cancel()
	if err := process.AwaitExit(wait, handle); err != nil {
		return result, fmt.Errorf("capacity-sync PID %d exit unverified, retaining ownership: %w", pid, err)
	}
	if err := o.verifyOwner(); err != nil {
		return result, err
	}
	// Status can reap a dead .pid. The durable .state must still name the
	// retired process, and a different PID must never be silently adopted.
	if state, ok := readCompanionPID(filepath.Join(o.dir, o.companion.Name+".state")); !ok || state != pid {
		return result, fmt.Errorf("capacity-sync owner record changed after exit")
	}
	if tracked, ok := readCompanionPID(filepath.Join(o.dir, o.companion.Name+".pid")); ok && tracked != pid {
		return result, fmt.Errorf("capacity-sync PID changed after exit")
	}
	if err := replace(pid); err != nil {
		return result, fmt.Errorf("old capacity-sync exited but replacement failed: %w", err)
	}
	next, err := o.trackedPID()
	if err != nil {
		return result, err
	}
	// PID publication can precede visibility in the system service scope.
	// Retry only a missing entry for this replacement. A conflicting identity
	// or changed tracking record must fail immediately.
	deadline := time.Now().Add(2 * time.Second)
	for {
		current, err = o.current(next)
		if next == pid || !errors.Is(err, errReporterScopePending) || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
		if tracked, trackingErr := o.trackedPID(); trackingErr != nil || tracked != next {
			return result, fmt.Errorf("capacity-sync tracking changed during replacement")
		}
	}
	if err != nil || !current || next == pid {
		return result, fmt.Errorf("replacement capacity-sync PID %d could not be verified (current=%t, err=%v)", next, current, err)
	}
	result.Action, result.PID = "refreshed", next
	return result, nil
}
