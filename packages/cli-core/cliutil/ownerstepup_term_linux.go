//go:build linux

package cliutil

import "syscall"

// termios ioctls for the platform. split out so the shared reader below compiles
// unchanged on every Unix.
const (
	ioctlReadTermios  = syscall.TCGETS
	ioctlWriteTermios = syscall.TCSETS
)
