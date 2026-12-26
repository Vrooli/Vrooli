//go:build !unix && !windows

package cliutil

import (
	"errors"
	"os"
	"os/exec"
)

func lockRefreshFile(*os.File) (func(), error) {
	return nil, errors.New("background CLI refresh lock is unsupported on this platform")
}

func detachProcess(*exec.Cmd) {}
