// Package projectapi knows which running program is Vrooli's own API, and
// whether it is the installed one.
package projectapi

import (
	"path/filepath"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/process"
)

const (
	// DefaultPort is where the API listens when nothing else is chosen.
	DefaultPort = 8092
	// Program is its name, installed and in the build folder.
	Program = "vrooli-api"

	deletedProgram = " (deleted)" // how Linux names a program whose file is gone
	stopGrace      = 5 * time.Second
)

// Installed is the API that belongs to the installed vrooli.
func Installed(home string) (string, error) {
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	return filepath.Join(bin, Program), err
}

// Built is the API somebody built last from this source.
func Built(root string) string { return filepath.Join(config.RepoConfigDir(root), "build", Program) }

// Host is what this package asks of the computer.
type Host struct {
	Listeners func(port int) []int
	Program   func(pid int) (string, error)
	Stop      func(pid int, force bool) error
	Alive     func(pid int) bool
	Grace     time.Duration
}

// ThisComputer asks the real one.
func ThisComputer() Host {
	return Host{
		Listeners: func(port int) []int {
			var pids []int
			for _, listener := range network.CaptureTCPListenerSnapshot().Listening(port).Listeners {
				if listener.PID > 0 {
					pids = append(pids, listener.PID)
				}
			}
			return pids
		},
		Program: platform.ProcessExecutablePath,
		Stop:    process.Stop,
		Alive:   platform.IsPIDRunning,
		Grace:   stopGrace,
	}
}

// isProjectAPI says whether a running program is Vrooli's own API. Atomic
// replacement renames the old executable before unlinking it, and Linux then
// reports exactly that name for one that still runs. The exception is narrow so
// that a similarly named app is never taken for the API.
func isProjectAPI(exe string) bool {
	name := filepath.Base(exe)
	return strings.TrimSuffix(strings.TrimSuffix(name, deletedProgram), ".exe") == Program || name == ".vrooli-displaced-"+Program+deletedProgram
}

// Outdated names the program that serves on port when it is this Vrooli's own
// API but not the installed one: from the build folder, or from before an
// install. An API of another Vrooli on this computer is nobody's business here.
func (h Host) Outdated(port int, root, home string) string {
	installed, err := Installed(home)
	if err != nil {
		return ""
	}
	installed, err = filepath.EvalSymlinks(installed)
	if err != nil {
		return "" // nothing is installed that could replace it
	}
	build := filepath.Dir(Built(root))
	if resolved, err := filepath.EvalSymlinks(build); err == nil {
		build = resolved
	}
	for _, pid := range h.Listeners(port) {
		exe, err := h.Program(pid)
		if err != nil || !isProjectAPI(exe) || exe == installed {
			continue
		}
		if folder := filepath.Dir(exe); folder == filepath.Dir(installed) || folder == build {
			return exe
		}
	}
	return ""
}

// StopAll stops every project API that listens on port and returns their pids.
// A port held by any other program is left for the launch to report.
func (h Host) StopAll(port int) []int {
	var stopped []int
	for _, pid := range h.Listeners(port) {
		exe, err := h.Program(pid)
		if err != nil || !isProjectAPI(exe) || h.Stop(pid, false) != nil {
			continue
		}
		deadline := time.Now().Add(h.Grace)
		for h.Alive(pid) && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		if h.Alive(pid) {
			_ = h.Stop(pid, true)
		}
		stopped = append(stopped, pid)
	}
	return stopped
}
