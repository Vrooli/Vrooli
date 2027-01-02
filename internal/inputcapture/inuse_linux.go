//go:build linux

package inputcapture

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// inUse reports whether a process runs in dir or holds a file in it, such as a
// compiler that outlived the build that started it. Processes of other users
// cannot be read and are not the producers of this user's copies.
func inUse(dir string) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return true
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return true
	}
	processes, err := os.ReadDir("/proc")
	if err != nil {
		return true
	}
	inside := func(link string) bool {
		target, err := os.Readlink(link)
		return err == nil && (target == dir || strings.HasPrefix(target, dir+string(filepath.Separator)))
	}
	self := strconv.Itoa(os.Getpid())
	for _, process := range processes {
		// Only the numbered entries are processes; "self" is this one again.
		if _, err := strconv.Atoi(process.Name()); err != nil {
			continue
		}
		root := filepath.Join("/proc", process.Name())
		if inside(filepath.Join(root, "cwd")) || inside(filepath.Join(root, "exe")) {
			return true
		}
		if process.Name() == self {
			continue // the collector's own hold on the marker
		}
		descriptors, err := os.ReadDir(filepath.Join(root, "fd"))
		if err != nil {
			continue
		}
		for _, descriptor := range descriptors {
			if inside(filepath.Join(root, "fd", descriptor.Name())) {
				return true
			}
		}
	}
	return false
}
