package channel

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/vrooli/platform-go/desktopowner"
	"golang.org/x/sys/windows"
)

func newCompanionWindow(pairing string) *companionWindow {
	return &companionWindow{
		start: func(exe string) (io.Closer, <-chan int, error) {
			return startCompanionWindow(exe, pairing)
		},
		remembered: func() bool { return desktopowner.SharingAllowed(pairing) },
		forget: func() error {
			if !desktopowner.ValidPairing(pairing) {
				return errors.New("missing controller pin")
			}
			return desktopowner.ForgetSharing(pairing)
		},
	}
}

func startCompanionWindow(exe, pairing string) (io.Closer, <-chan int, error) {
	var session uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &session) != nil || session == 0 || windows.GetCurrentProcessToken().IsElevated() {
		return nil, nil, errors.New("interactive Windows login required")
	}
	cmd := exec.Command(exe, "--bridge-pipe")
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	for _, key := range []string{"SystemRoot", "WINDIR", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP", "PATH", "PATHEXT"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, desktopowner.PairingEnvironment+"="+pairing)
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	if err = cmd.Start(); err != nil {
		pipe.Close()
		return nil, nil, err
	}
	// A buffered result allows the waiter to finish even if nobody inspects
	// the window again. Only the exit code crosses the process boundary.
	done := make(chan int, 1)
	go func() {
		_ = cmd.Wait()
		done <- cmd.ProcessState.ExitCode()
		close(done)
	}()
	return pipe, done, nil
}
