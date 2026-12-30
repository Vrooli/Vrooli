//go:build !windows

package engine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"

	platform "github.com/vrooli/platform-go"
)

func runningImage() (*os.File, error) {
	if runtime.GOOS == "linux" {
		return platform.OpenProcessExecutable(os.Getpid())
	}
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

func checkRunnerOwner(info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return errors.New("apply runner storage is not owned by the current account")
	}
	return nil
}

func openRunnerReadOnly(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err == nil {
		err = checkRunnerOwner(info)
	}
	if err == nil && info.Mode() != 0o700 {
		err = errors.New("apply runner must be an owner-only executable")
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func createRunnerFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
}

func bindRunnerCommand(cmd *exec.Cmd, file *os.File) {
	if runtime.GOOS == "linux" {
		// The server retains the verified handle until Start returns. Refer
		// to it directly, so a late rename cannot substitute another image.
		cmd.Path = fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), file.Fd())
	}
}

func isRunnerDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
