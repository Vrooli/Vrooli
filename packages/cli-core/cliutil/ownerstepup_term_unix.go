//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package cliutil

import (
	"syscall"
	"unsafe"
)

// isTerminalFD reports whether fd is a terminal by probing its termios state.
func isTerminalFD(fd int) bool {
	var state syscall.Termios
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), ioctlReadTermios, uintptr(unsafe.Pointer(&state)), 0, 0, 0)
	return errno == 0
}

// readSecretFromTerminal reads one line from fd with local echo disabled, so the
// password is never displayed. It restores the previous terminal state on every
// return path.
func readSecretFromTerminal(fd int) ([]byte, error) {
	var previous syscall.Termios
	if _, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), ioctlReadTermios, uintptr(unsafe.Pointer(&previous)), 0, 0, 0); errno != 0 {
		return nil, errno
	}
	next := previous
	next.Lflag &^= syscall.ECHO
	next.Lflag |= syscall.ICANON | syscall.ISIG
	next.Iflag |= syscall.ICRNL
	if _, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), ioctlWriteTermios, uintptr(unsafe.Pointer(&next)), 0, 0, 0); errno != 0 {
		return nil, errno
	}
	defer syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), ioctlWriteTermios, uintptr(unsafe.Pointer(&previous)), 0, 0, 0)

	var secret []byte
	var buffer [1]byte
	for {
		count, err := syscall.Read(fd, buffer[:])
		if count == 0 {
			if err == syscall.EINTR {
				continue
			}
			break
		}
		switch buffer[0] {
		case '\b', 127:
			if len(secret) > 0 {
				secret = secret[:len(secret)-1]
			}
		case '\n', '\r':
			return secret, nil
		default:
			secret = append(secret, buffer[0])
		}
	}
	return secret, nil
}
