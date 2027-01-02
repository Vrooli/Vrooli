//go:build !windows

package providers

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"storage-manager/hostpaths"
)

// openHandlePaths returns paths held by a live process on Linux. macOS has no
// stable procfs equivalent, so it reports unverifiable there and callers fail
// closed. The scan happens once per provider preview, never once per file.
//
// skipNonDumpable passes over same-user processes the kernel marked
// non-dumpable (ssh-agent, systemd's sd-pam, file-capability binaries): their
// /proc entries are root-owned, so this user can never inspect them, and one
// such process otherwise leaves every scan unverified for good. Only callers
// whose loss is a regenerable file, never live state, may opt in.
func openHandlePaths(root string, skipNonDumpable bool) (map[string]struct{}, bool) {
	if runtime.GOOS != "linux" {
		return nil, false
	}
	processes, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false
	}
	processIDs := make([]string, 0, len(processes))
	for _, process := range processes {
		if process.IsDir() && process.Name() != "self" && strings.Trim(process.Name(), "0123456789") == "" {
			processIDs = append(processIDs, process.Name())
		}
	}
	return scanOpenHandlePaths(root, skipNonDumpable, processIDs)
}

func scanOpenHandlePaths(root string, skipNonDumpable bool, processIDs []string) (map[string]struct{}, bool) {
	if runtime.GOOS != "linux" {
		return nil, false
	}
	root = filepath.Clean(root)
	handles := make(map[string]struct{})
	workRoot := hostpaths.GoWorkRoot()
processes:
	for _, processID := range processIDs {
		if processID == "" || strings.Trim(processID, "0123456789") != "" {
			continue
		}
		procRoot := filepath.Join("/proc", processID)
		owner, statErr := os.Stat(procRoot)
		if os.IsNotExist(statErr) {
			continue
		}
		if statErr != nil {
			if skipNonDumpable && os.IsPermission(statErr) && nonDumpable(procRoot) {
				continue
			}
			return nil, false
		}
		stat, ok := owner.Sys().(*syscall.Stat_t)
		if !ok {
			return nil, false
		}
		// Cleanup is restricted to this user's trees. Do not pretend to inspect
		// foreign private processes; unreadable processes of this user block cleanup.
		if stat.Uid != uint32(os.Geteuid()) {
			continue
		}
		fds, readErr := os.ReadDir(filepath.Join(procRoot, "fd"))
		if readErr != nil {
			if os.IsNotExist(readErr) {
				continue
			}
			if skipNonDumpable && os.IsPermission(readErr) {
				continue
			}
			return nil, false
		}
		for _, fd := range fds {
			fdPath := filepath.Join(procRoot, "fd", fd.Name())
			target, linkErr := os.Readlink(fdPath)
			if linkErr != nil {
				if os.IsNotExist(linkErr) {
					continue
				}
				if skipNonDumpable && os.IsPermission(linkErr) {
					continue processes
				}
				return nil, false
			}
			// The resumable observer itself holds directory streams. Those metadata
			// handles do not represent a writer; self-owned regular handles still do.
			if processID == strconv.Itoa(os.Getpid()) {
				if info, err := os.Stat(fdPath); err == nil && info.IsDir() {
					continue
				}
			}
			target = strings.TrimSuffix(target, " (deleted)")
			clean := filepath.Clean(target)
			if pathContains(root, clean) {
				handles[clean] = struct{}{}
			}
		}
		for _, reference := range []string{"cwd", "exe"} {
			target, err := os.Readlink(filepath.Join(procRoot, reference))
			if os.IsNotExist(err) {
				continue
			}
			if skipNonDumpable && os.IsPermission(err) {
				continue processes
			}
			environment, envErr := os.ReadFile(filepath.Join(procRoot, "environ"))
			if envErr != nil && !os.IsNotExist(envErr) {
				if skipNonDumpable && os.IsPermission(envErr) {
					continue processes
				}
				return nil, false
			}
			if len(environment) > 1<<20 {
				return nil, false
			}

			for _, variable := range strings.Split(string(environment), "\x00") {
				key, value, ok := strings.Cut(variable, "=")
				if !ok {
					continue
				}
				switch key {
				case "HOME", "VROOLI_HOME", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "TMPDIR", "TMP", "TEMP", "SCENARIO_DATA_DIR", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME":
					clean := filepath.Clean(value)
					if clean == "/tmp" || clean == workRoot {
						continue
					}
					if filepath.IsAbs(clean) && pathContains(root, clean) {
						handles[clean] = struct{}{}
					}
				}
			}
			if err != nil {
				if skipNonDumpable && os.IsPermission(err) {
					continue processes
				}
				return nil, false
			}
			clean := filepath.Clean(strings.TrimSuffix(target, " (deleted)"))
			if pathContains(root, clean) {
				handles[clean] = struct{}{}
			}
		}
		maps, err := os.ReadFile(filepath.Join(procRoot, "maps"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			if skipNonDumpable && os.IsPermission(err) {
				continue
			}
			return nil, false
		}
		for _, line := range strings.Split(string(maps), "\n") {
			path := line
			for i := 0; i < 5; i++ {
				path = strings.TrimLeft(path, " \t")
				end := strings.IndexAny(path, " \t")
				if end < 0 {
					path = ""
					break
				}
				path = path[end:]
			}
			clean := filepath.Clean(strings.TrimSuffix(strings.TrimLeft(path, " \t"), " (deleted)"))
			if filepath.IsAbs(clean) && pathContains(root, clean) {
				handles[clean] = struct{}{}
			}
		}
	}
	return handles, true
}

// nonDumpable reports a process whose own /proc entries the kernel hands to
// root although the process runs as this user.
func nonDumpable(procRoot string) bool {
	info, err := os.Stat(filepath.Join(procRoot, "fd"))
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == 0 && os.Geteuid() != 0
}

func hasLeaseFile(path, root string) bool {
	cleanRoot := filepath.Clean(root)
	current := filepath.Clean(path)
	if info, err := os.Stat(current); err == nil && !info.IsDir() {
		current = filepath.Dir(current)
	}
	for {
		for _, marker := range []string{".building", ".lease", ".active", ".running", ".in-progress"} {
			if _, err := os.Stat(filepath.Join(current, marker)); err == nil {
				return true
			}
		}
		if current == cleanRoot || !pathContains(cleanRoot, current) {
			return false
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}
