package hostreqkit

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/tuning"
)

// SysctlApplier centralizes inspection and application of managed sysctl
// files. Note strings are configurable so each safeguard retains its own
// operator-facing language.
type SysctlApplier struct {
	ConfigPath        string
	Parameters        []SysctlParameter
	UnsupportedNote   string
	NotApplicableNote string
	ManualNote        string
	PendingNote       string
	AppliedNote       string
	DryRunNote        string
}

func (a SysctlApplier) Inspect(host Host, requirement hostreqspec.ResolvedRequirement) ItemStatus {
	status := BaseStatus(requirement)
	status.SupportClass = SupportSupported
	if requirement.Manual {
		status.SupportClass = SupportManualOnly
		status.ExecutionState = ExecutionManualActionRequired
		if a.ManualNote != "" {
			status.Notes = append(status.Notes, a.ManualNote)
		}
		return status
	}
	if hostreqspec.PlatformFromGOOS(host.OS) != hostreqspec.PlatformLinux {
		status.SupportClass = SupportUnsupported
		status.ExecutionState = ExecutionUnsupported
		status.Notes = append(status.Notes, a.UnsupportedNote)
		return status
	}
	if !host.SupportsSysctl {
		status.SupportClass = SupportNotApplicable
		status.ExecutionState = ExecutionNotApplicable
		status.Notes = append(status.Notes, a.NotApplicableNote)
		return status
	}

	pending := a.pending()
	if !FileContentMatches(a.ConfigPath, a.ConfigContent()) && len(pending) == 0 {
		pending = append(pending, a.ConfigPath+" needs update")
	}
	if len(pending) == 0 {
		status.Applied = true
		status.ExecutionState = ExecutionAlreadyPresent
		status.Notes = append(status.Notes, a.AppliedNote)
		return status
	}
	status.Notes = append(status.Notes, a.PendingNote, "pending: "+strings.Join(pending, ", "))
	return status
}

func (a SysctlApplier) Apply(status ItemStatus, opts EnsureOptions) (ItemStatus, error) {
	switch status.SupportClass {
	case SupportUnsupported:
		status.ExecutionState = ExecutionUnsupported
		return status, nil
	case SupportNotApplicable:
		status.ExecutionState = ExecutionNotApplicable
		return status, nil
	case SupportManualOnly:
		status.ExecutionState = ExecutionManualActionRequired
		if a.ManualNote != "" {
			status.Notes = append(status.Notes, a.ManualNote)
		}
		return status, nil
	}
	if status.Applied {
		status.ExecutionState = ExecutionAlreadyPresent
		return status, nil
	}
	if opts.DryRun {
		status.ExecutionState = ExecutionWouldApply
		status.Notes = append(status.Notes, a.DryRunNote)
		return status, nil
	}
	if err := EnsureManagedDir(filepath.Dir(a.ConfigPath), opts); err != nil {
		return status, err
	}
	if err := InstallManagedContent(a.ConfigPath, a.ConfigContent(), opts); err != nil {
		return status, err
	}
	if err := RunPrivilegedCommand(opts.SudoMode, "sysctl", []string{"--system"}, opts); err != nil {
		return status, err
	}
	status.Applied = true
	status.ExecutionState = ExecutionApplied
	return status, nil
}

func (a SysctlApplier) pending() []string {
	pending := make([]string, 0, len(a.Parameters))
	for _, parameter := range a.Parameters {
		path := "/proc/sys/" + strings.ReplaceAll(parameter.Name, ".", "/")
		current := parameter.ReadFailure
		if data, err := ReadFileFn(path); err == nil {
			if _, scanErr := fmt.Sscan(strings.TrimSpace(string(data)), &current); scanErr != nil {
				current = parameter.ReadFailure
			}
		}
		matches := current == parameter.Value
		if parameter.Minimum {
			matches = current >= parameter.Value
		}
		if !matches {
			if parameter.Minimum {
				pending = append(pending, fmt.Sprintf("%s=%d (current: %d, minimum: %d)", parameter.Name, parameter.Value, current, parameter.Value))
			} else {
				pending = append(pending, fmt.Sprintf("%s=%d (current: %d)", parameter.Name, parameter.Value, current))
			}
		}
	}
	return pending
}

func (a SysctlApplier) ConfigContent() string {
	var b strings.Builder
	b.WriteString("# Managed by Vrooli -- do not edit manually\n")
	for _, parameter := range a.Parameters {
		fmt.Fprintf(&b, "%s = %d\n", parameter.Name, parameter.Value)
	}
	return b.String()
}

// InstallUserFile writes a user-owned managed file through the invoking-user
// command seam. It is shared by native watchdog schedulers.
func InstallUserFile(path, content string, opts EnsureOptions) error {
	if runtime.GOOS == "windows" {
		// UAC keeps the invoking user's identity, and the POSIX mkdir/install
		// helpers do not exist on Windows. Write atomically beside the target.
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, tuning.PermDir); err != nil {
			return fmt.Errorf("create directory: %w", err)
		}
		tmp, err := os.CreateTemp(dir, ".vrooli-managed-*")
		if err != nil {
			return fmt.Errorf("prepare file: %w", err)
		}
		tmpPath := tmp.Name()
		defer os.Remove(tmpPath)
		if _, err := tmp.WriteString(content); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write file: %w", err)
		}
		if err := tmp.Chmod(tuning.PermFile); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("make file readable: %w", err)
		}
		if err := tmp.Close(); err != nil {
			return fmt.Errorf("close file: %w", err)
		}
		if err := platformgo.AtomicReplace(tmpPath, path); err != nil {
			return fmt.Errorf("install file: %w", err)
		}
		return nil
	}
	if err := RunAsInvokingUser("mkdir", []string{"-p", filepath.Dir(path)}, opts); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	tmp, err := WriteTempFileFn(content)
	if err != nil {
		return fmt.Errorf("prepare file: %w", err)
	}
	defer os.Remove(tmp)
	if err := os.Chmod(tmp, tuning.PermFile); err != nil {
		return fmt.Errorf("make file readable: %w", err)
	}
	if err := RunAsInvokingUser("install", []string{"-m", "644", tmp, path}, opts); err != nil {
		return fmt.Errorf("install file: %w", err)
	}
	return nil
}
