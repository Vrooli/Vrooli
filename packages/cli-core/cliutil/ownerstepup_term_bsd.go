//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package cliutil

import "syscall"

// termios ioctls for the BSD family, including macOS.
const (
	ioctlReadTermios  = syscall.TIOCGETA
	ioctlWriteTermios = syscall.TIOCSETA
)
