package runtimesupervisorsafeguard

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/launchdtest"

	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/hostreqkit"
)

const supervisorLabel = "com.vrooli.runtime-supervisor"

var macHost = hostreqkit.Host{OS: "macos"}

func TestMacSupervisorUsesOnlyAuthorizedElevation(t *testing.T) {
	previous := hostreqkit.ElevationFactsFn
	t.Cleanup(func() { hostreqkit.ElevationFactsFn = previous })
	for _, tc := range []struct {
		mode                      string
		elevated, available, want bool
	}{
		{"", false, true, false},
		{"skip", false, true, false},
		{"error", false, true, false},
		{"ask", false, false, false},
		{"ask", false, true, true},
		{"skip", true, false, true},
	} {
		hostreqkit.ElevationFactsFn = func() hostreqkit.ElevationFacts {
			return hostreqkit.ElevationFacts{Platform: "darwin", Elevated: tc.elevated, CanElevate: tc.available}
		}
		if got := macAdmin(hostreqkit.EnsureOptions{SudoMode: tc.mode}) != nil; got != tc.want {
			t.Errorf("admin action available = %v for %+v", got, tc)
		}
	}
}

// onMac puts the safeguard on a made-up Mac. Setup has administrator rights
// there only when it was told to ask.
func onMac(t *testing.T) (*launchdtest.Mac, hostreqkit.Handler) {
	t.Helper()
	mac := launchdtest.New(t)
	seams(t, mac.Home, &fakeHost{})
	previous := macFn
	t.Cleanup(func() { macFn = previous })
	macFn = func(home string, opts hostreqkit.EnsureOptions) (platformgo.MacServiceHost, platformgo.MacAccount, error) {
		host := platformgo.MacServiceHost{Run: mac.Run, SystemDir: mac.SystemDir, Settle: 400 * time.Millisecond}
		if opts.SudoMode == "ask" {
			host.Admin = mac.Admin
		}
		return host, platformgo.MacAccount{Name: mac.Account, UID: mac.UID, Home: home}, nil
	}
	return mac, NewHandler(hostreqkit.SafeguardManifest{Name: manifestName})
}

// setup is what a run of setup does with this safeguard.
func setup(t *testing.T, h hostreqkit.Handler, sudoMode string) hostreqkit.ItemStatus {
	t.Helper()
	opts := hostreqkit.EnsureOptions{SudoMode: sudoMode}
	status := h.Inspect(macHost, requirement())
	var err error
	if status.ExecutionState == hostreqkit.ExecutionAlreadyPresent {
		status, err = h.(handler).ReconcilePresent(macHost, status, opts)
	} else {
		status, err = h.Apply(macHost, status, opts)
	}
	if err != nil || !status.Applied {
		t.Fatalf("setup did not go on: %+v, %v", status, err)
	}
	return status
}

func says(status hostreqkit.ItemStatus, words string) bool {
	return strings.Contains(strings.Join(status.Notes, "\n"), words)
}

func TestSetupOnAMacNobodyIsSignedInTo(t *testing.T) {
	mac, h := onMac(t)
	mac.FileVault = true
	status := setup(t, h, "ask")
	if says(status, "administrator") || !says(status, "unlocked the disk") {
		t.Errorf("notes = %q", status.Notes)
	}
	mac.Restart()
	if got := mac.Running(supervisorLabel); !slices.Equal(got, []string{"system as ada"}) {
		t.Fatalf("after a restart: %q", got)
	}
	if status := h.Inspect(macHost, requirement()); !status.Applied {
		t.Errorf("after a restart: %+v", status)
	}
	mac.AskedAdmin()
	setup(t, h, "ask")
	if asked := mac.AskedAdmin(); len(asked) > 0 {
		t.Errorf("a second setup asked again: %q", asked)
	}
}

func TestSetupOnAMacWithoutRightsGoesOnAndIsCompletedLater(t *testing.T) {
	mac, h := onMac(t)
	mac.SignIn()
	for range 2 {
		if status := setup(t, h, "skip"); !says(status, "run setup once as an administrator") {
			t.Fatalf("nothing said about what is missing: %q", status.Notes)
		}
	}
	if got := mac.Running(supervisorLabel); !slices.Equal(got, []string{"gui/501 as ada"}) {
		t.Fatalf("without rights: %q", got)
	}
	if status := setup(t, h, "ask"); says(status, "until you sign in") && h.Inspect(macHost, requirement()).Evidence["mac_place"] != "system" {
		t.Errorf("with rights: %+v", status)
	}
	mac.SignOut()
	mac.SignIn()
	if got := mac.Running(supervisorLabel); !slices.Equal(got, []string{"system as ada"}) {
		t.Errorf("after the next sign-in: %q", got)
	}
}

func TestAnOldDefinitionOnAMac(t *testing.T) {
	for _, rights := range []string{"skip", "ask"} {
		t.Run(rights, func(t *testing.T) {
			mac, h := onMac(t)
			mac.SignIn()
			setup(t, h, rights)
			resolveRootFn = func() (string, error) { return filepath.Join(mac.Home, "Moved"), nil }
			status := h.Inspect(macHost, requirement())
			// A launch agent can be renewed by anybody, a system service can't.
			if status.Applied != (rights == "ask") || status.Applied != says(status, "older version") {
				t.Fatalf("before: %+v", status)
			}
			setup(t, h, rights)
			if status = h.Inspect(macHost, requirement()); !status.Applied || says(status, "older version") {
				t.Errorf("after: %+v", status)
			}
		})
	}
}

func TestANewProgramTakesOverOnAMacWithoutRights(t *testing.T) {
	mac, h := onMac(t)
	setup(t, h, "ask")
	mac.AskedAdmin()
	result, err := Converge(context.Background(), ConvergeOptions{OS: "macos", Home: mac.Home, Root: filepath.Join(mac.Home, "Vrooli"), Restart: true})
	if err != nil || !result.Restarted || !result.Active || result.Changed || result.Place != platformgo.MacPlaceSystem {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if asked := mac.AskedAdmin(); len(asked) > 0 {
		t.Errorf("asked for rights: %q", asked)
	}
}

func TestSetupRecordsWhatUninstallHasToRemove(t *testing.T) {
	mac, h := onMac(t)
	setup(t, h, "ask")
	path, err := cliinstall.InstallRecordPath(mac.Home)
	if err != nil {
		t.Fatal(err)
	}
	record, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{filepath.Join(mac.SystemDir, supervisorLabel+".plist"), `"service_domain": "system"`, `"launchd"`} {
		if !strings.Contains(string(record), want) {
			t.Errorf("the record lacks %s:\n%s", want, record)
		}
	}
}
