package platform

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MacService is one program that a Mac keeps running for one account.
//
// It lives in one of two places. As a system service it starts when the Mac
// does, before anybody signs in, and still runs as that account and never as
// root. Putting it there takes administrator rights once. As a launch agent it
// takes none, but starts only when that account signs in.
//
// With FileVault on, nothing starts after a cold start before somebody has
// unlocked the disk. No place changes that.
type MacService struct {
	// Definition is the program. Its scope and user name come from the place.
	Definition ServiceDefinition
	Account    MacAccount
	// HangsUp is for a program that ends in good order when it is told to
	// terminate, and that launchd starts again only after a failure. Restart
	// hangs it up instead: it must not catch that signal, so that launchd sees a
	// program that was cut off and starts it again.
	HangsUp bool
}

// MacAccount is the account the program runs as.
type MacAccount struct {
	Name string
	UID  int
	Home string
}

// MacPlace is where launchd keeps a service.
type MacPlace string

const (
	MacPlaceNone    MacPlace = ""
	MacPlaceSystem  MacPlace = "system"
	MacPlaceSession MacPlace = "session"
)

// Scope is the word every system uses for this in the record of what was
// installed: "system" or "user".
func (p MacPlace) Scope() string {
	if p == MacPlaceSystem {
		return string(ScopeSystem)
	}
	return string(ScopeUser)
}

// MacServiceState is what is on this Mac.
type MacServiceState struct {
	Place   MacPlace
	Path    string
	PID     int
	Running bool
	// Current means that the definition on this Mac is the one wanted now.
	Current bool
	// Missing says in one sentence what an administrator could still improve.
	Missing string
}

// ErrMacServiceNeedsAdmin means that nothing was changed, for want of
// administrator rights.
var ErrMacServiceNeedsAdmin = errors.New("this needs an administrator of this Mac")

const (
	macMissingBootStart = "After a restart Vrooli waits until you sign in on this Mac. To let it start by itself, run setup once as an administrator."
	macMissingRun       = "Vrooli's background service is not running. To repair it, run setup once as an administrator."
	macMissingRenewal   = "Vrooli's background service comes from an older version. To renew it, run setup once as an administrator."

	macSystemServiceDir = "/Library/LaunchDaemons"
)

// MacServiceHost is how a MacService reaches this Mac.
type MacServiceHost struct {
	// Run runs one command as the service's account.
	Run func(ctx context.Context, argv ...string) (string, error)
	// Admin runs one command with administrator rights. Nil means there are none.
	Admin func(ctx context.Context, argv ...string) (string, error)
	// SystemDir replaces the folder of system services in a test.
	SystemDir string
	// Settle is how long launchd gets to start or end a program.
	Settle time.Duration
}

// NewMacServiceHost runs launchctl itself. A program that is root already needs
// no admin.
func NewMacServiceHost(admin func(context.Context, ...string) (string, error)) MacServiceHost {
	run := func(ctx context.Context, argv ...string) (string, error) {
		out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput() // #nosec G204 -- fixed commands of this file.
		return string(out), err
	}
	if admin == nil && os.Geteuid() == 0 {
		admin = run
	}
	return MacServiceHost{Run: run, Admin: admin}
}

// CurrentMacAccount is the person this program works for, also under sudo.
func CurrentMacAccount(home string) (MacAccount, error) {
	name, id := os.Getenv("SUDO_USER"), os.Getenv("SUDO_UID")
	if os.Geteuid() != 0 || name == "" {
		current, err := user.Current()
		if err != nil {
			return MacAccount{}, err
		}
		name, id = current.Username, current.Uid
	}
	uid, err := strconv.Atoi(id)
	if err != nil {
		return MacAccount{}, fmt.Errorf("the account %s has no usable number: %w", name, err)
	}
	return MacAccount{Name: name, UID: uid, Home: home}, nil
}

// Install keeps exactly one copy of the program running. With administrator
// rights that is the system service; without them it is the launch agent, unless
// the system service is there already.
func (h MacServiceHost) Install(ctx context.Context, s MacService) (MacServiceState, error) {
	if err := s.check(); err != nil {
		return MacServiceState{}, err
	}
	unit, err := h.systemUnit(s)
	if err != nil {
		return MacServiceState{}, err
	}
	want, err := s.render(MacPlaceSystem)
	if err != nil {
		return MacServiceState{}, err
	}
	switch {
	case unit.sealed(), unit.content == want && h.pid(ctx, h.systemTarget(s)) > 0:
		if err := h.leaveSession(ctx, s); err != nil {
			return MacServiceState{}, err
		}
		return h.Status(ctx, s)
	case h.Admin != nil:
		state, err := h.installSystem(ctx, s, unit.content, want)
		if !errors.Is(err, ErrMacServiceNeedsAdmin) {
			return state, err
		}
	}
	if unit.content != "" {
		return h.Status(ctx, s)
	}
	return h.installSession(ctx, s)
}

// installSystem reports ErrMacServiceNeedsAdmin only while nothing has changed.
func (h MacServiceHost) installSystem(ctx context.Context, s MacService, before, want string) (MacServiceState, error) {
	put := func(content string) error {
		staged, err := os.CreateTemp("", "vrooli-service-*.plist")
		if err != nil {
			return err
		}
		defer os.Remove(staged.Name())
		_, err = staged.WriteString(content)
		if err = errors.Join(err, staged.Close()); err != nil {
			return err
		}
		out, err := h.Admin(ctx, "/usr/bin/install", "-o", "root", "-g", "wheel", "-m", "0644", staged.Name(), h.systemPath(s))
		return withOutput("write "+h.systemPath(s), out, err)
	}
	if err := put(want); err != nil {
		return MacServiceState{}, errors.Join(ErrMacServiceNeedsAdmin, err)
	}
	agent, err := os.ReadFile(s.sessionPath())
	if err != nil && !os.IsNotExist(err) {
		return MacServiceState{}, errors.Join(err, h.restoreSystem(ctx, s, before, put))
	}
	target := h.systemTarget(s)
	start := func() error {
		if err := h.leaveSession(ctx, s); err != nil {
			return err
		}
		if err := h.unload(ctx, target, h.Admin); err != nil {
			return err
		}
		for _, argv := range [][]string{{"bootstrap", "system", h.systemPath(s)}, {"enable", target}, {"kickstart", target}} {
			if out, err := h.Admin(ctx, append([]string{"/bin/launchctl"}, argv...)...); err != nil {
				return withOutput("launchctl "+argv[0]+" "+target, out, err)
			}
		}
		return h.awaitRunning(ctx, target, 0)
	}
	if err := start(); err != nil {
		// What ran before comes back, so a failure never leaves this Mac without it.
		back := h.restoreSystem(ctx, s, before, put)
		if before == "" && len(agent) > 0 {
			_, again := h.installSession(ctx, s)
			back = errors.Join(back, again)
		}
		return MacServiceState{}, errors.Join(fmt.Errorf("start %s without anybody signed in: %w", s.Definition.Label, err), back)
	}
	return h.Status(ctx, s)
}

func (h MacServiceHost) restoreSystem(ctx context.Context, s MacService, before string, put func(string) error) error {
	target := h.systemTarget(s)
	err := h.unload(ctx, target, h.Admin)
	if before == "" {
		return errors.Join(err, h.removeSystemFile(ctx, s))
	}
	if err = errors.Join(err, put(before)); err != nil {
		return err
	}
	out, err := h.Admin(ctx, "/bin/launchctl", "bootstrap", "system", h.systemPath(s))
	return withOutput("launchctl bootstrap "+target, out, err)
}

func (h MacServiceHost) installSession(ctx context.Context, s MacService) (MacServiceState, error) {
	content, err := s.render(MacPlaceSession)
	if err != nil {
		return MacServiceState{}, err
	}
	domain := h.sessionDomain(ctx, s.Account.UID)
	target := domain + "/" + s.Definition.Label
	if on, err := os.ReadFile(s.sessionPath()); err != nil || string(on) != content || h.pid(ctx, target) == 0 {
		if err := h.leaveSession(ctx, s); err != nil {
			return MacServiceState{}, err
		}
		if err := WriteFileAtomic(s.sessionPath(), []byte(content), 0o644); err != nil {
			return MacServiceState{}, err
		}
		if os.Geteuid() == 0 {
			if err := os.Lchown(s.sessionPath(), s.Account.UID, -1); err != nil {
				return MacServiceState{}, err
			}
		}
		if out, err := h.Run(ctx, "/bin/launchctl", "bootstrap", domain, s.sessionPath()); err != nil {
			return MacServiceState{}, withOutput("launchctl bootstrap "+target, out, err)
		}
		if out, err := h.Run(ctx, "/bin/launchctl", "enable", target); err != nil {
			return MacServiceState{}, withOutput("launchctl enable "+target, out, err)
		}
		if err := h.awaitRunning(ctx, target, 0); err != nil {
			return MacServiceState{}, err
		}
	}
	return h.Status(ctx, s)
}

// Status changes nothing and needs no rights.
func (h MacServiceHost) Status(ctx context.Context, s MacService) (MacServiceState, error) {
	state, err := h.find(ctx, s)
	if err != nil || state.Place == MacPlaceNone {
		return state, err
	}
	want, err := s.render(state.Place)
	if err != nil {
		return MacServiceState{}, err
	}
	content, err := os.ReadFile(state.Path)
	if err != nil {
		return MacServiceState{}, err
	}
	unit, err := h.systemUnit(s)
	if err != nil {
		return MacServiceState{}, err
	}
	state.Current = unit.sealed() || string(content) == want
	switch {
	case state.Place != MacPlaceSystem:
	case !state.Current:
		state.Missing = macMissingRenewal
	case !state.Running:
		state.Missing = macMissingRun
	}
	return state, nil
}

// Start wakes the installed copy and says whether there is one. It needs no
// rights: launchd starts a system service by itself, so that one is waited for.
func (h MacServiceHost) Start(ctx context.Context, s MacService) (bool, error) {
	state, err := h.find(ctx, s)
	if err != nil || state.Place == MacPlaceNone {
		return false, err
	}
	target := h.systemTarget(s)
	if state.Place == MacPlaceSession && !state.Running {
		domain := h.sessionDomain(ctx, s.Account.UID)
		target = domain + "/" + s.Definition.Label
		argv := []string{"/bin/launchctl", "bootstrap", domain, state.Path}
		if h.loaded(ctx, target) {
			argv = []string{"/bin/launchctl", "kickstart", target}
		}
		if out, err := h.Run(ctx, argv...); err != nil {
			return false, withOutput("start "+target, out, err)
		}
	}
	if state.Running {
		return true, nil
	}
	return true, h.awaitRunning(ctx, target, 0)
}

// WaitsForDisk says whether FileVault is on. Then nothing at all starts after a
// cold start before somebody has unlocked the disk.
func (h MacServiceHost) WaitsForDisk(ctx context.Context) bool {
	out, err := h.Run(ctx, "/usr/bin/fdesetup", "status")
	return err == nil && strings.Contains(out, "FileVault is On")
}

// find is where the service is and whether it runs.
func (h MacServiceHost) find(ctx context.Context, s MacService) (MacServiceState, error) {
	unit, err := h.systemUnit(s)
	if err != nil {
		return MacServiceState{}, err
	}
	if unit.content != "" {
		pid := h.pid(ctx, h.systemTarget(s))
		return MacServiceState{Place: MacPlaceSystem, Path: h.systemPath(s), PID: pid, Running: pid > 0}, nil
	}
	if _, err := os.Stat(s.sessionPath()); err != nil {
		if os.IsNotExist(err) {
			err = nil
		}
		return MacServiceState{}, err
	}
	state := MacServiceState{Place: MacPlaceSession, Path: s.sessionPath(), Missing: macMissingBootStart}
	for _, target := range s.sessionTargets() {
		if pid := h.pid(ctx, target); pid > 0 {
			state.PID, state.Running = pid, true
			break
		}
	}
	return state, nil
}

// Uninstall leaves nothing in either place. Without the rights it needs it
// changes nothing and says so.
func (h MacServiceHost) Uninstall(ctx context.Context, s MacService) error {
	unit, err := h.systemUnit(s)
	if err != nil {
		return err
	}
	if unit.sealed() {
		// It has its own way out, with the same rights it came with.
		return h.leaveSession(ctx, s)
	}
	if unit.content != "" && h.Admin == nil {
		return fmt.Errorf("remove %s: %w", h.systemPath(s), ErrMacServiceNeedsAdmin)
	}
	if err := h.leaveSession(ctx, s); err != nil || unit.content == "" {
		return err
	}
	return errors.Join(h.unload(ctx, h.systemTarget(s), h.Admin), h.removeSystemFile(ctx, s))
}

// Restart makes a new version of the program take over. It needs no rights: the
// program belongs to the account, so the account may end it, and launchd starts
// it again.
func (h MacServiceHost) Restart(ctx context.Context, s MacService) error {
	state, err := h.find(ctx, s)
	if err != nil {
		return err
	}
	if state.Place == MacPlaceNone {
		return fmt.Errorf("%s is not installed", s.Definition.Label)
	}
	target := h.systemTarget(s)
	if state.Place == MacPlaceSession {
		target = h.sessionDomain(ctx, s.Account.UID) + "/" + s.Definition.Label
	}
	if state.Running {
		signal := "-TERM"
		if s.HangsUp {
			signal = "-HUP"
		}
		if out, err := h.Run(ctx, "/bin/kill", signal, strconv.Itoa(state.PID)); err != nil {
			return withOutput("end "+s.Definition.Label, out, err)
		}
	}
	return h.awaitRunning(ctx, target, state.PID)
}

// SignedIn says whether the account has a desktop now. Only there can a program
// reach the screen, some graphics work and the unlocked keychain.
func (h MacServiceHost) SignedIn(ctx context.Context, uid int) bool {
	_, err := h.Run(ctx, "/bin/launchctl", "print", "gui/"+strconv.Itoa(uid))
	return err == nil
}

func (s MacService) check() error {
	switch {
	case s.Account.UID <= 0 || s.Account.Name == "" || s.Account.Name == "root":
		return errors.New("a background service of Vrooli runs as a person's account, never as root")
	case !filepath.IsAbs(s.Account.Home):
		return errors.New("the account of a background service needs a home folder")
	case s.Definition.Label == "":
		return errors.New("a Mac service needs a label")
	case s.Definition.Kind != KindDaemon || !s.comesBack():
		// A restart without rights relies on launchd starting it again.
		return fmt.Errorf("%s has to be a program that is started again when Restart ends it", s.Definition.Label)
	}
	return nil
}

func (s MacService) comesBack() bool {
	mode := s.Definition.Restart.Mode
	return mode == RestartAlways || mode == RestartOnFailure && s.HangsUp
}

func (s MacService) render(place MacPlace) (string, error) {
	d := s.Definition
	d.Scope, d.Username = ScopeUser, ""
	if place == MacPlaceSystem {
		d.Scope, d.Username = ScopeSystem, s.Account.Name
	}
	artifact, err := RenderLaunchd(d)
	if err != nil {
		return "", err
	}
	if verdict := ValidateLaunchd(artifact); verdict.Rejected() {
		return "", fmt.Errorf("macOS rejects the definition of %s: %s", d.Label, verdict.Output)
	}
	return artifact.Primary().Content, nil
}

func (s MacService) sessionPath() string {
	return LaunchAgentPath(s.Account.Home, s.Definition.Label)
}

// sessionTargets are both places a launch agent can be loaded: the desktop, and
// the session a login over the network has.
func (s MacService) sessionTargets() []string {
	uid := strconv.Itoa(s.Account.UID)
	return []string{"gui/" + uid + "/" + s.Definition.Label, "user/" + uid + "/" + s.Definition.Label}
}

func (h MacServiceHost) systemPath(s MacService) string {
	dir := h.SystemDir
	if dir == "" {
		dir = macSystemServiceDir
	}
	return filepath.Join(dir, s.Definition.Label+".plist")
}

func (MacServiceHost) systemTarget(s MacService) string { return "system/" + s.Definition.Label }

func (h MacServiceHost) sessionDomain(ctx context.Context, uid int) string {
	if h.SignedIn(ctx, uid) {
		return "gui/" + strconv.Itoa(uid)
	}
	return "user/" + strconv.Itoa(uid)
}

// leaveSession makes sure no launch agent runs now or starts at the next
// sign-in.
func (h MacServiceHost) leaveSession(ctx context.Context, s MacService) error {
	for _, target := range s.sessionTargets() {
		if err := h.unload(ctx, target, h.Run); err != nil {
			return err
		}
	}
	if err := os.Remove(s.sessionPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// unload waits for launchd, because it lets go of a program some time after it
// was told to, and refuses to load it again until then.
func (h MacServiceHost) unload(ctx context.Context, target string, run func(context.Context, ...string) (string, error)) error {
	if !h.loaded(ctx, target) {
		return nil
	}
	out, bootout := run(ctx, "/bin/launchctl", "bootout", target)
	if h.await(ctx, func() bool { return !h.loaded(ctx, target) }) {
		return nil
	}
	if bootout == nil {
		bootout = errors.New("it is still loaded")
	}
	return withOutput("launchctl bootout "+target, out, bootout)
}

func (h MacServiceHost) removeSystemFile(ctx context.Context, s MacService) error {
	out, err := h.Admin(ctx, "/bin/rm", "-f", h.systemPath(s))
	return withOutput("remove "+h.systemPath(s), out, err)
}

func (h MacServiceHost) loaded(ctx context.Context, target string) bool {
	_, err := h.Run(ctx, "/bin/launchctl", "print", target)
	return err == nil
}

func (h MacServiceHost) pid(ctx context.Context, target string) int {
	out, err := h.Run(ctx, "/bin/launchctl", "print", target)
	if err != nil {
		return 0
	}
	return launchdPID(out)
}

// launchdPID is the running program in what `launchctl print` says, or 0.
func launchdPID(out string) int {
	for line := range strings.Lines(out) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "pid = "); ok {
			pid, _ := strconv.Atoi(value)
			return pid
		}
	}
	return 0
}

// awaitRunning wants the same new program several times in a row, so one that
// starts and dies at once doesn't count.
func (h MacServiceHost) awaitRunning(ctx context.Context, target string, before int) error {
	last, seen := 0, 0
	if h.await(ctx, func() bool {
		pid := h.pid(ctx, target)
		if pid == 0 || pid == before || pid != last {
			seen = 0
		}
		last = pid
		seen++
		return pid > 0 && pid != before && seen >= 5
	}) {
		return nil
	}
	return fmt.Errorf("%s did not stay running", target)
}

func (h MacServiceHost) await(ctx context.Context, done func() bool) bool {
	settle := h.Settle
	if settle == 0 {
		settle = 15 * time.Second
	}
	deadline := time.Now().Add(settle)
	for {
		if done() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(settle / 40):
		}
	}
}

// macUnit is the system service that is on this Mac under our label.
type macUnit struct {
	content, account string
	args             []string
}

// sealed is the other form of the supervisor's service, which an administrator
// set up on purpose. It runs a sealed copy as the same account, so it does this
// job already.
func (u macUnit) sealed() bool { return slices.Contains(u.args, NativeSystemSupervisorVerb) }

// systemUnit refuses a service of our label that isn't this account's.
func (h MacServiceHost) systemUnit(s MacService) (macUnit, error) {
	content, err := os.ReadFile(h.systemPath(s))
	if os.IsNotExist(err) {
		return macUnit{}, nil
	}
	if err != nil {
		return macUnit{}, err
	}
	unit := macUnit{content: string(content)}
	unit.account, unit.args, err = launchdAccountAndArgs(content)
	if err != nil {
		return macUnit{}, fmt.Errorf("read %s: %w", h.systemPath(s), err)
	}
	if unit.account != s.Account.Name {
		return macUnit{}, fmt.Errorf("%s belongs to another account of this Mac, so it was left alone", h.systemPath(s))
	}
	return unit, nil
}

// launchdAccountAndArgs reads UserName and ProgramArguments at the top of a
// property list.
func launchdAccountAndArgs(content []byte) (account string, args []string, err error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	var path []string
	key := ""
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return account, args, nil
		}
		if err != nil {
			return "", nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			path = append(path, t.Name.Local)
		case xml.EndElement:
			path = path[:len(path)-1]
		case xml.CharData:
			switch strings.Join(path, "/") {
			case "plist/dict/key":
				key = string(t)
			case "plist/dict/string":
				if key == "UserName" {
					account += string(t)
				}
			case "plist/dict/array/string":
				if key == "ProgramArguments" {
					args = append(args, string(t))
				}
			}
		}
	}
}

func withOutput(what, out string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w: %s", what, err, strings.TrimSpace(out))
}
