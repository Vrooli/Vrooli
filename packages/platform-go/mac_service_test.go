package platform_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/launchdtest"
)

const (
	asService = "system as ada"
	asAgent   = "gui/501 as ada"
)

// supervisorOn is the real definition of the supervisor for a made-up Mac.
func supervisorOn(t *testing.T, mac *launchdtest.Mac) platform.MacService {
	t.Helper()
	d, err := platform.RuntimeSupervisorDefinition("darwin", platform.RuntimeSupervisorOptions{Home: mac.Home, Executable: filepath.Join(mac.Home, ".vrooli", "bin", "vrooli")})
	if err != nil {
		t.Fatal(err)
	}
	return platform.MacService{Definition: d, Account: platform.MacAccount{Name: mac.Account, UID: mac.UID, Home: mac.Home}}
}

func hostOf(mac *launchdtest.Mac, admin bool) platform.MacServiceHost {
	host := platform.MacServiceHost{Run: mac.Run, SystemDir: mac.SystemDir, Settle: 400 * time.Millisecond}
	if admin {
		host.Admin = mac.Admin
	}
	return host
}

func mustInstall(t *testing.T, host platform.MacServiceHost, s platform.MacService) platform.MacServiceState {
	t.Helper()
	state, err := host.Install(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func wantRunning(t *testing.T, mac *launchdtest.Mac, s platform.MacService, when string, want ...string) {
	t.Helper()
	if got := mac.Running(s.Definition.Label); !slices.Equal(got, want) {
		t.Errorf("%s: running %q, want %q", when, got, want)
	}
}

func TestMacServiceComesBackWithoutAnybodySignedIn(t *testing.T) {
	for _, signedIn := range []bool{false, true} {
		mac := launchdtest.New(t)
		mac.SlowUnload = 3
		if signedIn {
			mac.SignIn()
		}
		s := supervisorOn(t, mac)
		mustInstall(t, hostOf(mac, false), s)
		state := mustInstall(t, hostOf(mac, true), s)
		if state.Place != platform.MacPlaceSystem || !state.Running || state.Missing != "" {
			t.Fatalf("installed with rights: %+v", state)
		}
		wantRunning(t, mac, s, "after setup", asService)
		mac.Crash(s.Definition.Label)
		wantRunning(t, mac, s, "after a crash", asService)
		mac.Restart()
		wantRunning(t, mac, s, "after a restart", asService)
		mac.SignIn()
		wantRunning(t, mac, s, "after somebody signs in", asService)
		mac.SignOut()
		wantRunning(t, mac, s, "after they sign out", asService)
	}
}

func TestMacServiceAsksForRightsOnce(t *testing.T) {
	mac := launchdtest.New(t)
	s := supervisorOn(t, mac)
	mustInstall(t, hostOf(mac, true), s)
	if len(mac.AskedAdmin()) == 0 {
		t.Fatal("the first installation needs rights")
	}
	before := mustInstall(t, hostOf(mac, true), s)
	if err := hostOf(mac, true).Restart(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	after, err := hostOf(mac, false).Status(context.Background(), s)
	if err != nil || !after.Running || after.PID == before.PID {
		t.Errorf("a restart starts the program anew: %+v, %v", after, err)
	}
	if asked := mac.AskedAdmin(); len(asked) != 0 {
		t.Errorf("a second setup and a restart asked for rights: %q", asked)
	}
}

func TestMacServiceWithoutRightsIsALaunchAgentAndSaysWhatIsMissing(t *testing.T) {
	for _, refused := range []bool{false, true} {
		mac := launchdtest.New(t)
		mac.SignIn()
		mac.NoRights = refused
		s := supervisorOn(t, mac)
		state := mustInstall(t, hostOf(mac, refused), s)
		if state.Place != platform.MacPlaceSession || !state.Running || !strings.Contains(state.Missing, "administrator") {
			t.Errorf("without rights: %+v", state)
		}
		mac.Crash(s.Definition.Label)
		wantRunning(t, mac, s, "after a crash", asAgent)
		mac.Restart()
		wantRunning(t, mac, s, "after a restart")
		mac.SignIn()
		wantRunning(t, mac, s, "after signing in", asAgent)
	}
}

func TestMacServiceKeepsAServiceItMayNotRenew(t *testing.T) {
	mac := launchdtest.New(t)
	mac.SignIn()
	s := supervisorOn(t, mac)
	mustInstall(t, hostOf(mac, true), s)
	s.Definition.Env["VROOLI_SOURCE_ROOT"] = "/somewhere/new"
	state := mustInstall(t, hostOf(mac, false), s)
	if state.Place != platform.MacPlaceSystem || !state.Running || !strings.Contains(state.Missing, "older version") {
		t.Errorf("an older service without rights: %+v", state)
	}
	wantRunning(t, mac, s, "with an older service", asService)
	if state = mustInstall(t, hostOf(mac, true), s); state.Missing != "" || !state.Running {
		t.Errorf("renewed with rights: %+v", state)
	}
}

func TestMacServiceMovesThereAndBackAndLeavesNothing(t *testing.T) {
	ctx := context.Background()
	mac := launchdtest.New(t)
	mac.SlowUnload = 2
	mac.SignIn()
	s := supervisorOn(t, mac)
	mustInstall(t, hostOf(mac, false), s)
	mustInstall(t, hostOf(mac, true), s)
	if err := hostOf(mac, false).Uninstall(ctx, s); !errors.Is(err, platform.ErrMacServiceNeedsAdmin) {
		t.Errorf("removing a system service without rights: %v", err)
	}
	wantRunning(t, mac, s, "after a refused removal", asService)
	for range 2 { // the second time there is nothing to do
		if err := hostOf(mac, true).Uninstall(ctx, s); err != nil {
			t.Fatal(err)
		}
		if left := mac.Leftovers(s.Definition.Label); len(left) != 0 {
			t.Fatalf("left behind: %q", left)
		}
	}
	mustInstall(t, hostOf(mac, false), s)
	wantRunning(t, mac, s, "back to the launch agent", asAgent)
	if err := hostOf(mac, false).Uninstall(ctx, s); err != nil {
		t.Fatal(err)
	}
	if left := mac.Leftovers(s.Definition.Label); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}

func TestMacServiceThatDoesNotRunBringsBackWhatRan(t *testing.T) {
	mac := launchdtest.New(t)
	mac.SignIn()
	s := supervisorOn(t, mac)
	mustInstall(t, hostOf(mac, false), s)
	mac.DiesIn = "system"
	if _, err := hostOf(mac, true).Install(context.Background(), s); err == nil || errors.Is(err, platform.ErrMacServiceNeedsAdmin) {
		t.Errorf("a service that dies at once: %v", err)
	}
	wantRunning(t, mac, s, "after a service that dies at once", asAgent)
	if _, err := os.Stat(filepath.Join(mac.SystemDir, s.Definition.Label+".plist")); !os.IsNotExist(err) {
		t.Errorf("the service that doesn't run stayed: %v", err)
	}
}

func TestMacServiceLeavesOthersAlone(t *testing.T) {
	ctx := context.Background()
	mac := launchdtest.New(t)
	s := supervisorOn(t, mac)
	mustInstall(t, hostOf(mac, true), s)
	other := s
	other.Account.Name = "grace"
	if _, err := hostOf(mac, true).Install(ctx, other); err == nil {
		t.Error("took over the service of another account")
	}
	if err := hostOf(mac, true).Uninstall(ctx, other); err == nil {
		t.Error("removed the service of another account")
	}
	wantRunning(t, mac, s, "after another account tried", asService)

	sealed := s
	sealed.Definition.Args = []string{platform.NativeSystemSupervisorVerb, "/descriptor"}
	mustInstall(t, hostOf(mac, true), sealed)
	mac.AskedAdmin()
	if state := mustInstall(t, hostOf(mac, true), s); !state.Running || len(mac.AskedAdmin()) != 0 {
		t.Errorf("replaced the sealed service: %+v", state)
	}
}

// Bridge's agent ends in good order on purpose, and must then stay down. A new
// version still has to take over without anybody's rights.
func TestMacServiceThatStaysDownAfterAGoodEndStillRestarts(t *testing.T) {
	for _, admin := range []bool{true, false} {
		mac := launchdtest.New(t)
		mac.SignIn()
		s := supervisorOn(t, mac)
		s.Definition.Restart.Mode = platform.RestartOnFailure
		host := hostOf(mac, admin)
		if _, err := host.Install(context.Background(), s); err == nil {
			t.Fatal("a program that Restart would end for good was installed")
		}
		s.HangsUp = true
		before := mustInstall(t, host, s)
		mac.AskedAdmin()
		if err := host.Restart(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		after, err := host.Status(context.Background(), s)
		if err != nil || !after.Running || after.PID == before.PID {
			t.Errorf("after a restart: %+v, %v", after, err)
		}
		if asked := mac.AskedAdmin(); len(asked) > 0 {
			t.Errorf("a restart asked for rights: %q", asked)
		}
		if _, err := mac.Run(context.Background(), "/bin/kill", "-TERM", strconv.Itoa(after.PID)); err != nil {
			t.Fatal(err)
		}
		wantRunning(t, mac, s, "after it ended on purpose")
	}
}

func TestMacServiceIsNeverRoot(t *testing.T) {
	mac := launchdtest.New(t)
	for _, account := range []platform.MacAccount{{Name: "root", UID: 0, Home: "/var/root"}, {Name: "root", UID: 501, Home: "/x"}, {UID: 501, Home: "/x"}, {Name: "ada", UID: 501}} {
		s := supervisorOn(t, mac)
		s.Account = account
		if _, err := hostOf(mac, true).Install(context.Background(), s); err == nil {
			t.Errorf("installed for %+v", account)
		}
	}
	if asked := mac.AskedAdmin(); len(asked) != 0 {
		t.Errorf("asked for rights: %q", asked)
	}
}

func TestMacServiceIsStartedWhereItIs(t *testing.T) {
	for name, tc := range map[string]struct{ rights, signedIn, unloaded, none bool }{
		"launch agent that gave up":       {signedIn: true},
		"launch agent that is not loaded": {signedIn: true, unloaded: true},
		"system service":                  {rights: true},
		"nothing installed":               {none: true},
	} {
		t.Run(name, func(t *testing.T) {
			mac := launchdtest.New(t)
			if tc.signedIn {
				mac.SignIn()
			}
			s, h := supervisorOn(t, mac), hostOf(mac, false)
			if !tc.none {
				mustInstall(t, hostOf(mac, tc.rights), s)
			}
			switch {
			case tc.unloaded:
				mac.SignOut()
				mac.SignInWithoutAgents()
			case !tc.rights:
				mac.Quiet(s.Definition.Label)
			}
			mac.AskedAdmin()
			// A start knows the label and the account, and nothing else.
			started, err := h.Start(context.Background(), platform.MacService{Definition: platform.ServiceDefinition{Label: s.Definition.Label}, Account: s.Account})
			if err != nil || started == tc.none {
				t.Fatalf("started = %v, %v", started, err)
			}
			if running := mac.Running(s.Definition.Label); (len(running) == 1) == tc.none {
				t.Errorf("running = %v", running)
			}
			if asked := mac.AskedAdmin(); len(asked) > 0 {
				t.Errorf("a start asked for rights: %v", asked)
			}
		})
	}
}

func TestMacServiceKnowsAnOldDefinitionAndALockedDisk(t *testing.T) {
	mac := launchdtest.New(t)
	mac.SignIn()
	s, h := supervisorOn(t, mac), hostOf(mac, false)
	if state := mustInstall(t, h, s); !state.Current {
		t.Fatalf("a new launch agent isn't current: %+v", state)
	}
	s.Definition.Args = append(s.Definition.Args, "--new")
	if state, err := h.Status(context.Background(), s); err != nil || state.Current || !state.Running {
		t.Fatalf("an old launch agent: %+v, %v", state, err)
	}
	if h.WaitsForDisk(context.Background()) {
		t.Error("a Mac without FileVault waits for its disk")
	}
	mac.FileVault = true
	if !h.WaitsForDisk(context.Background()) {
		t.Error("FileVault wasn't noticed")
	}
}
