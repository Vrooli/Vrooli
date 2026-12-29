package shell

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ErrTestMayNotChangeServices refuses a test that would start, stop or set up a
// service of the computer it runs on. The services here can be what a person is
// using, and a test that forgot one stand-in would end them.
var ErrTestMayNotChangeServices = errors.New("a test may not change the services of this computer: give it a stand-in for this step")

// serviceManagers name, for each service manager, the commands that only look.
// What is not named here counts as a change.
var serviceManagers = map[string][]string{
	"systemctl": {"cat", "get-default", "is-active", "is-enabled", "is-failed", "is-system-running", "list-dependencies", "list-jobs", "list-sockets", "list-timers", "list-unit-files", "list-units", "show", "show-environment", "status", "--version"},
	"loginctl":  {"list-seats", "list-sessions", "list-users", "seat-status", "session-status", "show-seat", "show-session", "show-user", "user-status", "--version"},
	"launchctl": {"blame", "dumpstate", "error", "help", "hostinfo", "list", "managername", "managerpid", "manageruid", "print", "print-cache", "print-disabled", "procinfo", "version"},
	"schtasks":  {"/query", "/?"},
	"sc":        {"query", "queryex", "qc"},
}

// guardServices keeps a test program away from the service manager. A stand-in
// in a temporary folder is the test's own, and may do anything.
func guardServices(cmd *exec.Cmd) {
	if !testing.Testing() || cmd.Err != nil || !changesServices(cmd) {
		return
	}
	cmd.Err = ErrTestMayNotChangeServices
}

func changesServices(cmd *exec.Cmd) bool {
	argv := append([]string{cmd.Path}, cmd.Args[1:]...)
	// The manager can stand behind the programs that run it as somebody else.
	for i := 0; i < len(argv) && (i == 0 || runsAnother[programName(argv[0])]); i++ {
		looks, known := serviceManagers[programName(argv[i])]
		if !known || isStandIn(argv[i]) || i+1 == len(argv) || argv[i+1] == "asuser" {
			continue
		}
		return !namesOneOf(argv[i+1:], looks)
	}
	return false
}

var runsAnother = map[string]bool{"sudo": true, "env": true, "runuser": true, "setpriv": true, "su": true, "launchctl": true}

// namesOneOf reports whether the manager's command, its first argument that is
// no option, is one of looks. A bare question like --version counts too.
func namesOneOf(args, looks []string) bool {
	for _, arg := range args {
		if slices.Contains(looks, strings.ToLower(arg)) {
			return true
		}
		if !strings.HasPrefix(arg, "-") {
			return false
		}
	}
	return false
}

func programName(path string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
}

// isStandIn reports whether the program lies in a folder a test made for
// itself. t.TempDir uses GOTMPDIR where that is set.
func isStandIn(program string) bool {
	for _, folder := range []string{os.TempDir(), os.Getenv("GOTMPDIR")} {
		inside, err := filepath.Rel(folder, program)
		if err == nil && filepath.IsAbs(folder) && filepath.IsLocal(inside) {
			return true
		}
	}
	return false
}
