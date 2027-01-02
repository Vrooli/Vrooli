package engine

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/vrooli/api-core/storage/privatepath"
)

func runningImage() (*os.File, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

// storage.VerifyPrivateDirectory already verifies both owner SID and ACL.
func checkRunnerOwner(os.FileInfo) error { return nil }

func createRunnerFile(path string) (*os.File, error) {
	return (privatepath.Policy{}).CreateWindowsFile(path)
}

func openRunnerReadOnly(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Windows starts by pathname. Deny writes and replacement until the
	// verified file has been mapped by CreateProcess.
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), path)
	if err := (privatepath.Policy{}).VerifyWindowsPath(path); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func bindRunnerCommand(*exec.Cmd, *os.File) {}

func isRunnerDiskFull(err error) bool {
	const (
		handleDiskFull = syscall.Errno(39)
		diskFull       = syscall.Errno(112)
	)
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, handleDiskFull) || errors.Is(err, diskFull)
}
