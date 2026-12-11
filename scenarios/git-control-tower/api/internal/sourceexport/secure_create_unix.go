//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package sourceexport

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/sys/unix"
)

// secureCreateFileNoReplace walks from an already-open repository descriptor,
// refuses symlinks at every component, and links a fully written temporary
// inode into place atomically. linkat fails if a destination appeared meanwhile.
func secureCreateFileNoReplace(root, relative string, contents []byte, mode uint32) error {
	if err := validateTargetPath(relative, false); err != nil {
		return err
	}
	parts := strings.Split(relative, "/")
	rootFD, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open destination root: %w", err)
	}
	defer unix.Close(rootFD)
	parentFD := rootFD
	ownedFD := -1
	defer func() {
		if ownedFD >= 0 {
			_ = unix.Close(ownedFD)
		}
	}()
	for _, part := range parts[:len(parts)-1] {
		child, openErr := unix.Openat(parentFD, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if openErr == unix.ENOENT {
			if mkdirErr := unix.Mkdirat(parentFD, part, 0o755); mkdirErr != nil && mkdirErr != unix.EEXIST {
				return fmt.Errorf("create destination directory %q: %w", part, mkdirErr)
			}
			child, openErr = unix.Openat(parentFD, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		}
		if openErr != nil {
			return fmt.Errorf("open destination directory %q: %w", part, openErr)
		}
		if ownedFD >= 0 {
			_ = unix.Close(ownedFD)
		}
		ownedFD = child
		parentFD = child
	}
	name := parts[len(parts)-1]
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Errorf("generate private temporary name: %w", err)
	}
	tempName := ".gct-export-" + hex.EncodeToString(random[:])
	tempFD, err := unix.Openat(parentFD, tempName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("create private destination file: %w", err)
	}
	defer unix.Unlinkat(parentFD, tempName, 0)
	defer unix.Close(tempFD)
	for written := 0; written < len(contents); {
		n, writeErr := unix.Write(tempFD, contents[written:])
		if writeErr != nil {
			return fmt.Errorf("write destination file: %w", writeErr)
		}
		if n == 0 {
			return fmt.Errorf("write destination file: no progress")
		}
		written += n
	}
	if err := unix.Fchmod(tempFD, mode&0o777); err != nil {
		return fmt.Errorf("set destination file mode: %w", err)
	}
	if err := unix.Fsync(tempFD); err != nil {
		return fmt.Errorf("sync destination file: %w", err)
	}
	if err := unix.Linkat(parentFD, tempName, parentFD, name, 0); err != nil {
		return fmt.Errorf("publish destination file without replacement: %w", err)
	}
	if err := unix.Fsync(parentFD); err != nil {
		return fmt.Errorf("sync destination directory: %w", err)
	}
	return nil
}
