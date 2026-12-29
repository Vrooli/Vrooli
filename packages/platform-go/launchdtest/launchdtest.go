// Package launchdtest is a stand-in for a Mac's launchd, for tests on any
// system. It keeps jobs in the domains launchd has, starts them again as
// KeepAlive says, and starts what a restart or a sign-in would start.
package launchdtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Mac is one made-up Mac with one person on it.
type Mac struct {
	Account   string
	UID       int
	Home      string
	SystemDir string

	// NoRights makes every command with administrator rights fail, like a
	// password nobody typed.
	NoRights bool
	// DiesIn makes a program end at once in one domain ("system", "gui" or
	// "user").
	DiesIn string
	// SlowUnload is how many questions about a job launchd still answers after
	// it was told to let it go.
	SlowUnload int
	// FileVault is what the Mac says about its disk.
	FileVault bool

	mu       sync.Mutex
	signedIn bool
	jobs     map[string]*job
	nextPID  int
	log      []string
}

type job struct {
	path, account string
	keepAlive     bool // started again however it ended
	afterFailure  bool // started again unless it ended in good order
	pid, leaving  int
}

// New returns a Mac that nobody is signed in to.
func New(t testing.TB) *Mac {
	t.Helper()
	root := t.TempDir()
	mac := &Mac{Account: "ada", UID: 501, Home: filepath.Join(root, "Users", "ada"), SystemDir: filepath.Join(root, "LaunchDaemons"), jobs: map[string]*job{}, nextPID: 1000}
	for _, dir := range []string{mac.Home, mac.SystemDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return mac
}

// Run is a command as the person.
func (m *Mac) Run(_ context.Context, argv ...string) (string, error) { return m.do(false, argv) }

// Admin is a command with administrator rights.
func (m *Mac) Admin(_ context.Context, argv ...string) (string, error) {
	if m.NoRights {
		return "sudo: a password is required", errors.New("exit status 1")
	}
	return m.do(true, argv)
}

func (m *Mac) do(admin bool, argv []string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	line := strings.Join(argv, " ")
	if admin {
		line = "admin " + line
	}
	m.log = append(m.log, line)
	switch filepath.Base(argv[0]) {
	case "launchctl":
		return m.launchctl(admin, argv[1:])
	case "fdesetup":
		if m.FileVault {
			return "FileVault is On.\n", nil
		}
		return "FileVault is Off.\n", nil
	case "kill":
		pid, _ := strconv.Atoi(argv[len(argv)-1])
		for target, j := range m.jobs {
			if j.pid == pid && pid > 0 {
				// Every program here ends in good order when told to terminate,
				// and is cut off by any other signal.
				m.ended(target, j, argv[1] == "-TERM")
				return "", nil
			}
		}
		return "No such process", errors.New("exit status 1")
	case "install", "rm":
		if !admin {
			return "Permission denied", errors.New("exit status 1")
		}
		path := argv[len(argv)-1]
		if filepath.Dir(path) != m.SystemDir {
			return "", fmt.Errorf("an administrator's command outside the system services: %s", path)
		}
		if filepath.Base(argv[0]) == "rm" {
			return "", os.RemoveAll(path)
		}
		content, err := os.ReadFile(argv[len(argv)-2])
		if err != nil {
			return "", err
		}
		return "", os.WriteFile(path, content, 0o644) // #nosec G306 -- system services are readable by everybody.
	}
	return "", fmt.Errorf("this Mac doesn't know %q", argv[0])
}

func (m *Mac) launchctl(admin bool, argv []string) (string, error) {
	missing := func() (string, error) { return "Could not find service", errors.New("exit status 113") }
	if argv[0] == "bootstrap" {
		return m.bootstrap(admin, argv[1], argv[2])
	}
	target := argv[len(argv)-1]
	if target == "gui/"+strconv.Itoa(m.UID) {
		if m.signedIn {
			return "", nil
		}
		return missing()
	}
	j := m.jobs[target]
	if j == nil {
		return missing()
	}
	if argv[0] == "print" {
		if j.leaving > 0 {
			if j.leaving--; j.leaving == 0 {
				delete(m.jobs, target)
			}
			return "state = not running\n", nil
		}
		if j.pid == 0 {
			return "state = spawn scheduled\n", nil
		}
		return fmt.Sprintf("state = running\n\tpid = %d\n", j.pid), nil
	}
	if strings.HasPrefix(target, "system/") && !admin {
		return "Operation not permitted", errors.New("exit status 1")
	}
	if argv[0] == "kickstart" && j.pid == 0 {
		m.start(target, j)
	}
	if argv[0] == "bootout" {
		if j.pid = 0; m.SlowUnload == 0 {
			delete(m.jobs, target)
		}
		j.leaving = m.SlowUnload
	}
	return "", nil
}

func (m *Mac) bootstrap(admin bool, domain, path string) (string, error) {
	kind, _, _ := strings.Cut(domain, "/")
	switch {
	case kind == "system" && !admin:
		return "Operation not permitted", errors.New("exit status 1")
	case kind == "gui" && !m.signedIn:
		return "Domain does not support specified action", errors.New("exit status 125")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err.Error(), errors.New("exit status 5")
	}
	target := domain + "/" + value(content, "Label")
	if m.jobs[target] != nil {
		return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
	}
	account := m.Account
	if kind == "system" {
		if account = value(content, "UserName"); account == "" {
			account = "root"
		}
	}
	j := &job{path: path, account: account,
		keepAlive:    strings.Contains(string(content), "<key>KeepAlive</key>\n  <true/>"),
		afterFailure: strings.Contains(string(content), "<key>SuccessfulExit</key>\n    <false/>")}
	m.jobs[target] = j
	m.start(target, j)
	return "", nil
}

func (m *Mac) start(target string, j *job) {
	if kind, _, _ := strings.Cut(target, "/"); kind == m.DiesIn {
		return
	}
	m.nextPID++
	j.pid = m.nextPID
}

func (m *Mac) ended(target string, j *job, inGoodOrder bool) {
	if j.pid = 0; j.keepAlive || j.afterFailure && !inGoodOrder {
		m.start(target, j)
	}
}

// SignIn starts every launch agent of the person that isn't loaded yet.
func (m *Mac) SignIn() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signedIn = true
	m.load("gui/"+strconv.Itoa(m.UID), filepath.Join(m.Home, "Library", "LaunchAgents"))
}

// SignInWithoutAgents is a sign-in after which launchd has not loaded the
// launch agents, as after somebody unloaded them by hand.
func (m *Mac) SignInWithoutAgents() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signedIn = true
}

// SignOut ends the desktop and everything in it.
func (m *Mac) SignOut() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signedIn = false
	m.drop("gui/")
}

// Restart turns the Mac off and on. Nobody is signed in afterwards.
func (m *Mac) Restart() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signedIn = false
	m.drop("")
	m.load("system", m.SystemDir)
}

// Quiet ends a launch agent without launchd starting it again, like a job that
// gave up.
func (m *Mac) Quiet(label string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for target, j := range m.jobs {
		if strings.HasSuffix(target, "/"+label) {
			j.pid = 0
		}
	}
}

// Crash ends every running copy of the program.
func (m *Mac) Crash(label string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for target, j := range m.jobs {
		if strings.HasSuffix(target, "/"+label) && j.pid > 0 {
			m.ended(target, j, false)
		}
	}
}

func (m *Mac) load(domain, dir string) {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.plist"))
	for _, path := range paths {
		_, _ = m.bootstrap(true, domain, path)
	}
}

func (m *Mac) drop(prefix string) {
	for target := range m.jobs {
		if strings.HasPrefix(target, prefix) {
			delete(m.jobs, target)
		}
	}
}

// Running lists the running copies of a program as "domain as account".
func (m *Mac) Running(label string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []string
	for target, j := range m.jobs {
		if strings.HasSuffix(target, "/"+label) && j.pid > 0 {
			found = append(found, strings.TrimSuffix(target, "/"+label)+" as "+j.account)
		}
	}
	return found
}

// Leftovers lists every file and job of a program.
func (m *Mac) Leftovers(label string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []string
	for _, dir := range []string{m.SystemDir, filepath.Join(m.Home, "Library", "LaunchAgents")} {
		if _, err := os.Lstat(filepath.Join(dir, label+".plist")); err == nil {
			found = append(found, filepath.Join(dir, label+".plist"))
		}
	}
	for target := range m.jobs {
		if strings.HasSuffix(target, "/"+label) {
			found = append(found, target)
		}
	}
	return found
}

// AskedAdmin lists the commands that used administrator rights since the last
// call.
func (m *Mac) AskedAdmin() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var asked []string
	for _, line := range m.log {
		if rest, ok := strings.CutPrefix(line, "admin "); ok {
			asked = append(asked, rest)
		}
	}
	m.log = nil
	return asked
}

func value(plist []byte, key string) string {
	found := regexp.MustCompile(`<key>` + key + `</key>\s*<string>([^<]*)</string>`).FindSubmatch(plist)
	if found == nil {
		return ""
	}
	return string(found[1])
}
