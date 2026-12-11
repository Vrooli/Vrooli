//go:build linux || darwin

package localhttp

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"

	"github.com/vrooli/api-core/localprincipal"
	"golang.org/x/sys/unix"
)

// Listen binds the private owner HTTP socket for namespace. A kernel lock
// prevents a new process from removing an active listener's socket pathname.
func Listen(namespace string) (net.Listener, error) {
	path, _, err := openSocketDirectory(namespace, true)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Open(path+".lock", unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	lock := os.NewFile(uintptr(fd), path+".lock")
	bound := false
	defer func() {
		if !bound {
			_ = lock.Close()
		}
	}()
	if info, err := lock.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("invalid private owner HTTP lock at %s", lock.Name())
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, fmt.Errorf("acquire private owner HTTP lock: %w", err)
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("private owner HTTP path is occupied: %s", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	socket, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = socket.Close()
		return nil, err
	}
	bound = true
	return &listener{UnixListener: socket, owner: localprincipal.UnixUID(uint32(os.Geteuid())), release: lock.Close}, nil
}

func currentOwner() (localprincipal.Principal, error) {
	return localprincipal.UnixUID(uint32(os.Geteuid())), nil
}

func openSocketDirectory(namespace string, create bool) (string, func() error, error) {
	if namespace == "" {
		return "", nil, errors.New("private owner HTTP namespace is empty")
	}
	// Keep the path short and independent of process-specific TMPDIR and XDG
	// overrides, which can differ between managed services and their clients.
	dir := fmt.Sprintf("/tmp/vrooli-owner-%d", os.Geteuid())
	if create {
		if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", nil, err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm() != 0700 || stat.Uid != uint32(os.Geteuid()) {
		return "", nil, fmt.Errorf("private owner HTTP directory must be owned by the current user with mode 0700: %s", dir)
	}
	sum := sha256.Sum256([]byte(namespace))
	return filepath.Join(dir, fmt.Sprintf("%x.sock", sum[:16])), func() error { return nil }, nil
}
