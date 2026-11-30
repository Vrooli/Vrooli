package process

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"workspace-sandbox/internal/types"
)

type ChildGroupState int

const (
	ChildGroupUnknown ChildGroupState = iota
	ChildGroupPresent
	ChildGroupAbsent
)

// CaptureDisposableChild records a Linux process-group incarnation suitable
// for durable restart checks. It refuses processes outside their own group;
// other platforms remain unsupported until they provide an equivalent owner.
func CaptureDisposableChild(pid int) (types.DisposableScenarioChild, error) {
	if runtime.GOOS != "linux" {
		return types.DisposableScenarioChild{}, errors.New("durable child identity is supported only on Linux")
	}
	if pid <= 1 {
		return types.DisposableScenarioChild{}, fmt.Errorf("child PID %d is invalid", pid)
	}
	group, err := sysGetpgid(pid)
	if err != nil {
		return types.DisposableScenarioChild{}, fmt.Errorf("read child process group: %w", err)
	}
	if group != pid {
		return types.DisposableScenarioChild{}, fmt.Errorf("child PID %d is not the leader of its own process group", pid)
	}
	ticks, err := linuxProcessStartTicks(pid)
	if err != nil {
		return types.DisposableScenarioChild{}, fmt.Errorf("read child process incarnation: %w", err)
	}
	bootID, err := currentLinuxBootID()
	if err != nil {
		return types.DisposableScenarioChild{}, fmt.Errorf("read host boot identity: %w", err)
	}
	child := types.DisposableScenarioChild{PID: pid, ProcessGroup: group, StartTicks: ticks, BootID: bootID}
	if !child.Valid() {
		return types.DisposableScenarioChild{}, errors.New("host did not provide a complete child process incarnation")
	}
	return child, nil
}

// InspectDisposableChild distinguishes an absent process group from a live or
// ambiguous one. It never signals a PID. A live group remains indeterminate
// because this API process does not own the original Wait handle.
func InspectDisposableChild(child types.DisposableScenarioChild) ChildGroupState {
	if runtime.GOOS != "linux" || !child.Valid() {
		return ChildGroupUnknown
	}
	bootID, err := currentLinuxBootID()
	if err != nil || bootID == "" {
		return ChildGroupUnknown
	}
	if bootID != child.BootID {
		return ChildGroupAbsent
	}
	ticks, err := linuxProcessStartTicks(child.PID)
	if err != nil && !os.IsNotExist(err) {
		return ChildGroupUnknown
	}
	groupExists := sysProcessGroupExists(child.ProcessGroup)
	if err == nil && ticks == child.StartTicks {
		return ChildGroupPresent
	}
	if !groupExists {
		return ChildGroupAbsent
	}
	return ChildGroupUnknown
}

func currentLinuxBootID() (string, error) {
	data, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}
