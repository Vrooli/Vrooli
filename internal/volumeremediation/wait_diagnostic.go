package volumeremediation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	waitDiagnosticMaxFDs  = 256
	waitDiagnosticMaxText = 128
)

// WaitDiagnostic is bounded, unprivileged evidence for investigating a task
// that may be waiting on a volume. It deliberately does not claim causality:
// wchan is only a wait-channel hint and an open descriptor on the mount does
// not prove that the wait is blocked on that filesystem.
type WaitDiagnostic struct {
	PID                  int      `json:"pid"`
	TID                  int      `json:"tid"`
	TaskValidated        bool     `json:"task_validated"`
	TaskState            string   `json:"task_state,omitempty"`
	WaitChannel          string   `json:"wait_channel,omitempty"`
	MountDescriptors     []string `json:"mount_descriptors,omitempty"`
	DescriptorsTruncated bool     `json:"descriptors_truncated,omitempty"`
	ExactBlockerKnown    bool     `json:"exact_blocker_known"`
	Limitation           string   `json:"limitation"`
}

// DiagnoseWait provides read-only Linux procfs evidence for a specific PID/TID
// and device. The task's Tgid and Pid are checked against the requested identity
// before any evidence is returned. No kernel stack or syscall data is read.
func (s *Service) DiagnoseWait(ctx context.Context, pid, tid int, device Device) (WaitDiagnostic, error) {
	if ctx == nil {
		return WaitDiagnostic{}, ErrInvalid{Field: "context", Reason: "must be present"}
	}
	if pid <= 0 || tid <= 0 {
		return WaitDiagnostic{}, ErrInvalid{Field: "pid/tid", Reason: "both must be positive integers"}
	}
	if err := validateDevicePath(device.Path); err != nil {
		return WaitDiagnostic{}, err
	}
	if s.goos != "linux" {
		return WaitDiagnostic{}, ErrUnsupported{Reason: "task wait diagnostics require Linux procfs"}
	}
	state, err := s.observer.Observe(ctx, device.Path)
	if err != nil {
		return WaitDiagnostic{}, fmt.Errorf("observe target device: %w", err)
	}
	if !device.Matches(state.Device) {
		return WaitDiagnostic{}, fmt.Errorf("%w: expected %s, observed %s", ErrDeviceChanged, device.Describe(), state.Device.Describe())
	}
	if err := ctx.Err(); err != nil {
		return WaitDiagnostic{}, err
	}
	return diagnoseLinuxWait("/proc", pid, tid, state.Device.Mountpoint)
}

// diagnoseLinuxWait is kept separate so procfs identity and bounds are tested
// with fixtures. An empty mountpoint yields identity and wchan evidence only.
func diagnoseLinuxWait(procRoot string, pid, tid int, mountpoint string) (WaitDiagnostic, error) {
	if pid <= 0 || tid <= 0 {
		return WaitDiagnostic{}, ErrInvalid{Field: "pid/tid", Reason: "both must be positive integers"}
	}
	base := filepath.Join(procRoot, strconv.Itoa(pid), "task", strconv.Itoa(tid))
	status, err := os.ReadFile(filepath.Join(base, "status"))
	if err != nil {
		return WaitDiagnostic{}, fmt.Errorf("read task identity: %w", err)
	}
	fields := parseProcStatus(string(status))
	gotPID, pidErr := strconv.Atoi(fields["Pid"])
	gotTGID, tgidErr := strconv.Atoi(fields["Tgid"])
	if pidErr != nil || tgidErr != nil || gotPID != tid || gotTGID != pid {
		return WaitDiagnostic{}, ErrInvalid{Field: "pid/tid", Reason: "procfs task identity does not match requested PID/TID"}
	}
	d := WaitDiagnostic{PID: pid, TID: tid, TaskValidated: true, TaskState: boundedText(fields["State"], waitDiagnosticMaxText), ExactBlockerKnown: false,
		Limitation: "unprivileged procfs cannot establish the exact filesystem wait cause; kernel stack evidence is required and is outside this diagnostic"}
	if b, readErr := os.ReadFile(filepath.Join(base, "wchan")); readErr == nil {
		d.WaitChannel = boundedText(string(b), waitDiagnosticMaxText)
	}
	if mountpoint != "" {
		fdRoot := filepath.Join(procRoot, strconv.Itoa(pid), "fd")
		fdDir, openErr := os.Open(fdRoot)
		if openErr == nil {
			entries, readErr := fdDir.ReadDir(waitDiagnosticMaxFDs + 1)
			_ = fdDir.Close()
			if readErr == nil || len(entries) > 0 {
				if len(entries) > waitDiagnosticMaxFDs {
					entries = entries[:waitDiagnosticMaxFDs]
					d.DescriptorsTruncated = true
				}
				for _, entry := range entries {
					if len(d.MountDescriptors) >= waitDiagnosticMaxFDs {
						break
					}
					target, linkErr := os.Readlink(filepath.Join(fdRoot, entry.Name()))
					if linkErr != nil || !withinMount(target, mountpoint) {
						continue
					}
					d.MountDescriptors = append(d.MountDescriptors, boundedText(entry.Name()+" -> "+target, waitDiagnosticMaxText))
				}
			}
		}
	}
	return d, nil
}

func parseProcStatus(status string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(status, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok {
			out[key] = strings.TrimSpace(value)
		}
	}
	return out
}

func withinMount(path, mountpoint string) bool {
	path = filepath.Clean(path)
	mountpoint = filepath.Clean(mountpoint)
	return path == mountpoint || strings.HasPrefix(path, mountpoint+string(os.PathSeparator))
}

func boundedText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) > limit {
		return value[:limit]
	}
	return value
}
