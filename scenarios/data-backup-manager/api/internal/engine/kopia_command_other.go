//go:build !unix

package engine

import "os/exec"

func configureKopiaConnectProcess(_ *exec.Cmd) {}
