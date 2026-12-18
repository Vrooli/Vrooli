//go:build windows

package emergencywatchdog

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/tuning"
)

// windowsTaskName is the Task Scheduler identity from the core unit table.
func windowsTaskName() string {
	unit, _ := platformgo.CoreUnitByID(platformgo.CoreUnitEmergencyWatchdog)
	return unit.Windows
}

func nativeSchedulerAvailable(goos string) bool {
	return goos == string(hostreqspec.PlatformWindows) && commandAvailable("schtasks.exe")
}

func guiLaunchdAvailable() bool { return false }

func nativePending(goos string, p paths) []string {
	if goos != string(hostreqspec.PlatformWindows) {
		return []string{"unsupported scheduler"}
	}
	artifact, err := renderedArtifact("windows", p)
	if err != nil {
		return []string{"render Windows watchdog task: " + err.Error()}
	}
	observation, err := platformgo.ObserveWindowsTask(windowsTaskName(), artifact.Primary().Content)
	if err != nil {
		return []string{"observe Windows Task Scheduler task: " + err.Error()}
	}
	var pending []string
	if !observation.Registered {
		pending = append(pending, "Task Scheduler task missing")
		return pending
	}
	if !observation.Enabled {
		pending = append(pending, "Task Scheduler task disabled")
	}
	if !observation.DefinitionMatches {
		pending = append(pending, "Task Scheduler task definition stale")
	}
	return pending
}

func applyNative(goos string, p paths, status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions) (hostreqkit.ItemStatus, error) {
	if goos != string(hostreqspec.PlatformWindows) {
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		return status, nil
	}
	if opts.DryRun {
		status.ExecutionState = hostreqkit.ExecutionWouldApply
		status.Notes = append(status.Notes, "dry-run: would register the Windows Task Scheduler watchdog task")
		return status, nil
	}
	artifact, err := renderedArtifact("windows", p)
	if err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		return status, err
	}
	verdict := platformgo.ValidateArtifact(artifact, platformgo.ScopeUser)
	recordVerdict(&status, verdict)
	if verdict.Rejected() {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "the task document was rejected; nothing was registered: "+verdict.Output)
		return status, nil
	}
	xmlPath := filepath.Join(os.TempDir(), artifact.Primary().Name)
	if err := os.WriteFile(xmlPath, []byte(artifact.Primary().Content), tuning.PermFile); err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		return status, err
	}
	defer os.Remove(xmlPath)
	if _, err := hostreqkit.CombinedOutputFn("schtasks.exe", "/Create", "/TN", windowsTaskName(), "/XML", xmlPath, "/F"); err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		return status, fmt.Errorf("schtasks create: %w", err)
	}
	observation, observeErr := platformgo.ObserveWindowsTask(windowsTaskName(), artifact.Primary().Content)
	if observeErr != nil || !observation.Registered || !observation.Enabled || !observation.DefinitionMatches {
		status.ExecutionState = hostreqkit.ExecutionFailed
		detail := "created Windows watchdog task did not verify as registered, enabled, and matching its rendered definition"
		if observeErr != nil {
			detail += ": " + observeErr.Error()
		}
		return status, fmt.Errorf("%s", detail)
	}
	status.Applied = true
	status.ExecutionState = hostreqkit.ExecutionApplied
	status.Notes = append(status.Notes, "emergency watchdog installed in Windows Task Scheduler")
	return status, nil
}

func commandAvailable(name string) bool { _, err := exec.LookPath(name); return err == nil }
