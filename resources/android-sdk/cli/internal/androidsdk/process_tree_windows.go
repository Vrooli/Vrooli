//go:build windows

package androidsdk

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// attachProcessTree assigns the guest to a job object configured with
// KILL_ON_JOB_CLOSE. Closing the returned cleanup handle terminates the
// emulator and every helper it spawned, so a canceled session cannot leave
// qemu or adb children running.
func attachProcessTree(process *os.Process) (func(), error) {
	if process == nil {
		return nil, errors.New("guest process is missing")
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create guest job object: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("configure guest job object: %w", err)
	}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("open guest process for job assignment: %w", err)
	}
	assignErr := windows.AssignProcessToJobObject(job, handle)
	_ = windows.CloseHandle(handle)
	if assignErr != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("assign guest process to job object: %w", assignErr)
	}
	var once sync.Once
	return func() {
		once.Do(func() { _ = windows.CloseHandle(job) })
	}, nil
}
