//go:build linux

package privilegebroker

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// scriptedExecutor answers each call by index so a test can express the exact
// success/failure shape of a multi-step adapter without a shell.
type scriptedExecutor struct {
	calls   [][]string
	results []error
}

func (e *scriptedExecutor) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	e.calls = append(e.calls, append([]string{name}, args...))
	if len(e.results) == 0 {
		return nil, nil
	}
	err := e.results[0]
	e.results = e.results[1:]
	return nil, err
}

type legacyRebootExecutor struct {
	calls [][]string
	state func(string) string
}

func (e *legacyRebootExecutor) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	e.calls = append(e.calls, append([]string{name}, args...))
	if args[0] == "stop" {
		return nil, nil
	}
	return []byte(e.state(args[len(args)-1])), nil
}

const unitMissing = "LoadState=not-found\nActiveState=inactive\nJob=\n"
const unitIdle = "LoadState=loaded\nActiveState=inactive\nJob=\n"

func TestLegacyRebootCancelStopsQueuedServiceWithInactiveTimer(t *testing.T) {
	serviceProbes := 0
	exec := &legacyRebootExecutor{state: func(unit string) string {
		switch unit {
		case legacyRebootService:
			serviceProbes++
			if serviceProbes == 1 {
				return "LoadState=loaded\nActiveState=inactive\nJob=42\n"
			}
		case "reboot.target":
			return unitIdle
		}
		return unitMissing
	}}
	changed, err := cancelLegacyReboot(context.Background(), exec)
	if !changed || err != nil {
		t.Fatalf("cancel = %v, %v", changed, err)
	}
	want := []string{systemctlBinary, "stop", legacyRebootTimer, legacyRebootService}
	if !reflect.DeepEqual(exec.calls[2], want) {
		t.Fatalf("stop call = %v, want %v", exec.calls[2], want)
	}
}

func TestLegacyRebootCancelFailsWhenRebootJobWonRace(t *testing.T) {
	serviceProbes := 0
	exec := &legacyRebootExecutor{state: func(unit string) string {
		switch unit {
		case legacyRebootService:
			serviceProbes++
			if serviceProbes == 1 {
				return unitIdle
			}
		case "reboot.target":
			return "LoadState=loaded\nActiveState=inactive\nJob=42\n"
		}
		return unitMissing
	}}
	if changed, err := cancelLegacyReboot(context.Background(), exec); changed || err == nil {
		t.Fatalf("cancel = %v, %v", changed, err)
	}
}

func TestRebootWithNoCoordinatorNeverCallsSystemd(t *testing.T) {
	exec := &scriptedExecutor{}
	broker := &Broker{config: Config{Executor: exec}}
	result := broker.executeSystemReboot(context.Background(), Request{Action: ActionSystemReboot, Reboot: &RebootSubject{}})
	if result.Code != "reboot_lifecycle_unavailable" || len(exec.calls) != 0 {
		t.Fatalf("reboot result = %+v, systemd calls = %v", result, exec.calls)
	}
}

func TestKernelMemorySortCountReachesTheSampler(t *testing.T) {
	exec := &scriptedExecutor{}
	report, err := runKernelMemoryStackSampler(context.Background(), exec, "/test/memleak-bpfcc", KernelMemorySortCount)
	if err != nil {
		t.Fatal(err)
	}
	if len(exec.calls) != 1 || !strings.Contains(strings.Join(exec.calls[0], " "), "--sort count") {
		t.Fatalf("sort selection did not reach argv: %v", exec.calls)
	}
	if report.SortBy != KernelMemorySortCount {
		t.Fatalf("report sort = %q", report.SortBy)
	}
}

func TestKernelMemorySortDefaultsToSize(t *testing.T) {
	exec := &scriptedExecutor{}
	report, err := runKernelMemoryStackSampler(context.Background(), exec, "/test/memleak-bpfcc", "")
	if err != nil {
		t.Fatal(err)
	}
	if report.SortBy != KernelMemorySortSize {
		t.Fatalf("report sort = %q", report.SortBy)
	}
	if !strings.Contains(strings.Join(exec.calls[0], " "), "--sort size") {
		t.Fatalf("argv = %v", exec.calls)
	}
}
