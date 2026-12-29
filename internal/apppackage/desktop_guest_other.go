//go:build !windows

package apppackage

import (
	"context"
	"errors"
)

func (r StartRequest) tryWindowsDesktop(context.Context, string) error {
	return errors.New("an isolated Windows startup check needs a native Windows worker")
}

func WindowsGuest() (int, bool) { return 0, false }

func (w *workerIdentity) inspectNative(_ context.Context, cli string) error {
	if cli != "" || w.OS != "linux" {
		return errors.New("use the native Windows Sandbox worker for Windows packages")
	}
	return nil
}
