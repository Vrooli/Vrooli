//go:build windows

package platform

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func installNativeService(options NativeServiceOptions) (NativeServiceResult, error) {
	if options.Name == "" || options.Path == "" {
		return NativeServiceResult{}, fmt.Errorf("platform: task name and path are required")
	}
	expected, err := parseWindowsTaskDefinition(options.Content)
	if err != nil {
		return NativeServiceResult{}, err
	}
	snapshot, err := WindowsTaskStatus(options.Name)
	switch {
	case err == nil:
		if err := verifyWindowsServiceTask(snapshot, expected); err != nil {
			return NativeServiceResult{}, err
		}
		if !snapshot.Enabled {
			return NativeServiceResult{}, fmt.Errorf("task disabled: %w", ErrOperationIdentity)
		}
		if err := keepWindowsServiceDefinition(options, expected); err != nil {
			return NativeServiceResult{}, err
		}
		if snapshot.State == windowsTaskRunning {
			return nativeServiceStatus(options)
		}
		if quiet, e := windowsTaskQuiescent(snapshot); e != nil || !quiet {
			return NativeServiceResult{}, fmt.Errorf("task activity unconfirmed: %w", ErrOperationIdentity)
		}
	case taskNativeErrorMissing(err):
		if err := keepWindowsServiceDefinition(options, expected); err != nil {
			return NativeServiceResult{}, err
		}
		if err := writeWindowsTask(options.Name, options.Content, false); err != nil {
			return NativeServiceResult{}, err
		}
	default:
		return NativeServiceResult{}, err
	}
	if err := windowsTaskControl(options.Name, "start"); err != nil {
		return NativeServiceResult{}, err
	}
	return nativeServiceStatus(options)
}

// Retain the definition for exact recovery and removal, including when
// resuming a registration that succeeded before the command was interrupted.
func keepWindowsServiceDefinition(options NativeServiceOptions, expected windowsTaskDefinition) error {
	actual, err := readWindowsServiceTask(options.Path)
	if os.IsNotExist(err) {
		return WriteFileAtomic(options.Path, []byte(options.Content), 0600)
	}
	if err != nil {
		return err
	}
	if !windowsTaskDefinitionsMatch(actual, expected) || !strings.EqualFold(actual.Principals[0].UserID, expected.Principals[0].UserID) {
		return fmt.Errorf("a different task definition is already present: %w", ErrOperationIdentity)
	}
	return nil
}

func uninstallNativeService(options NativeServiceOptions) (NativeServiceResult, error) {
	// The ledger records the definition path. A task name alone never
	// authorizes stopping another principal or another executable.
	_, err := WindowsTaskStatus(options.Name)
	if err != nil {
		if taskNativeErrorMissing(err) {
			return NativeServiceResult{Name: options.Name, Path: options.Path, Scope: "machine", State: ServiceStateStopped}, nil
		}
		return NativeServiceResult{}, err
	}
	previous, err := readWindowsServiceTask(options.Path)
	if err != nil {
		return NativeServiceResult{}, err
	}
	if options.Content != "" {
		expected, err := parseWindowsTaskDefinition(options.Content)
		if err != nil || !windowsTaskDefinitionsMatch(previous, expected) ||
			!strings.EqualFold(previous.Principals[0].UserID, expected.Principals[0].UserID) {
			return NativeServiceResult{}, ErrOperationIdentity
		}
	}
	retire := windowsServiceRetirement{
		query: func() (WindowsTaskSnapshot, error) {
			current, err := WindowsTaskStatus(options.Name)
			if err == nil {
				err = verifyWindowsServiceTask(current, previous)
			}
			return current, err
		},
		disable: func() error { return windowsSetTaskEnabled(options.Name, false) },
		stop:    func() error { return stopNativeService(options) },
		remove:  windowsDeleteTask,
		missing: taskNativeErrorMissing,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := retire.retire(ctx); err != nil {
		return NativeServiceResult{}, err
	}
	return NativeServiceResult{Name: options.Name, Path: options.Path, Scope: "machine", State: ServiceStateStopped}, nil
}

func startNativeService(options NativeServiceOptions) error {
	if options.Name == runtimeSupervisorService {
		return windowsOperatorTaskLifecycle("start")
	}
	return windowsTaskControl(options.Name, "start")
}
func stopNativeService(options NativeServiceOptions) error {
	if options.Name == runtimeSupervisorService {
		return windowsOperatorTaskLifecycle("stop")
	}
	return windowsTaskControl(options.Name, "stop")
}
func restartNativeService(options NativeServiceOptions) error {
	if options.Name == runtimeSupervisorService {
		return windowsOperatorTaskLifecycle("restart")
	}
	if err := stopNativeService(options); err != nil {
		return err
	}
	return startNativeService(options)
}
func windowsOperatorTaskLifecycle(verb string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return controlWindowsInstalledOperatorTask(ctx, verb)
}

func nativeServiceStatus(options NativeServiceOptions) (NativeServiceResult, error) {
	result := NativeServiceResult{Name: options.Name, Path: options.Path, Scope: "machine", State: ServiceStateUnknown, Evidence: ServiceEvidence{Source: "TaskScheduler.COM"}}
	var snapshot WindowsTaskSnapshot
	var err error
	if options.Name == runtimeSupervisorService {
		_, _, snapshot, err = windowsInstalledTaskPlan()
	} else {
		snapshot, err = WindowsTaskStatus(options.Name)
	}
	if err != nil {
		if taskNativeErrorMissing(err) {
			result.State = ServiceStateStopped
			return result, nil
		}
		result.Evidence.Detail = err.Error()
		return result, err
	}
	if options.Content != "" && options.Name != runtimeSupervisorService {
		expected, err := parseWindowsTaskDefinition(options.Content)
		if err != nil {
			return result, err
		}
		if err := verifyWindowsServiceTask(snapshot, expected); err != nil {
			return result, err
		}
	}
	result.Enabled = snapshot.Enabled
	result.Evidence.RawState = strconv.Itoa(int(snapshot.State))
	switch snapshot.State {
	case 4:
		if options.Name == runtimeSupervisorService {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			_, err = nativeSystemSupervisorPID(ctx)
			cancel()
			if err != nil {
				result.Evidence.Detail = err.Error()
				return result, err
			}
		}
		result.State = ServiceStateRunning
	case windowsTaskDisabled, windowsTaskReady:
		quiet, e := windowsTaskQuiescent(snapshot)
		if e != nil {
			result.Evidence.Detail = e.Error()
			return result, e
		}
		if quiet {
			result.State = ServiceStateStopped
		}
	}
	result.Running = result.State == ServiceStateRunning
	return result, nil
}

func nativeServiceLogs(NativeServiceOptions, int) ([]byte, error) {
	return nil, fmt.Errorf("platform: Windows scheduled tasks do not expose service logs")
}

func readHostLogs(options HostLogOptions) (HostLogResult, error) {
	command := "Get-WinEvent -FilterHashtable @{LogName='System'} | Select-Object TimeCreated,ProviderName,Id,Message,MachineName,Level,ProcessId | ConvertTo-Json -Depth 4 -Compress"
	if options.Tail > 0 {
		command = fmt.Sprintf("Get-WinEvent -FilterHashtable @{LogName='System'} | Select-Object -First %d TimeCreated,ProviderName,Id,Message,MachineName,Level,ProcessId | ConvertTo-Json -Depth 4 -Compress", options.Tail)
	}
	args := []string{"-NoProfile", "-NonInteractive", "-Command", command}
	out, err := exec.Command("powershell.exe", args...).CombinedOutput()
	return HostLogResult{Source: "Get-WinEvent", Raw: out, Entries: ParseWindowsEventJSON(out), Evidence: ServiceEvidence{Source: "Get-WinEvent", Detail: strings.TrimSpace(string(out))}}, err
}

const runtimeSupervisorService = "VrooliRuntimeSupervisor"

func installService(options ServiceInstallOptions) (ServiceInstallResult, error) {
	if options.User {
		return ServiceInstallResult{}, fmt.Errorf("platform: per-user Windows RuntimeSupervisor is unsupported; explicit sealed boot-task setup is required: %w", ErrUnsupported)
	}
	if options.SystemBroker == nil {
		return ServiceInstallResult{}, fmt.Errorf("platform: explicit checksum-bound SystemBroker options required")
	}
	return installWindowsSystemBroker(options)
}

func uninstallService(options ServiceInstallOptions) (ServiceInstallResult, error) {
	if options.User {
		return ServiceInstallResult{}, fmt.Errorf("platform: interactive-user request cannot remove a machine boot task: %w", ErrUnsupported)
	}
	return uninstallWindowsSystemBroker(options)
}
func startInstalledService(options ServiceInstallOptions) (bool, error) {
	if options.User {
		return false, fmt.Errorf("platform: interactive-user request cannot start a machine boot task: %w", ErrUnsupported)
	}
	return startWindowsSystemBroker(options)
}

func supportsService(user bool) bool {
	if user {
		return false
	}
	return withTaskScheduler(func(*taskDispatch) error { return nil }) == nil
}

func serviceStartHint() string { return "vrooli runtime service start" }
