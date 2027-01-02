package nodebootstrap

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"
	contracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

func TestWindowsManagedStatusDoesNotAcceptAServiceNameAsProof(t *testing.T) {
	fixture := contracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	dir := t.TempDir()
	name := nodestate.AgentServiceName
	entry := cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryService,
		Path: filepath.Join(dir, name+".xml"), Prefix: dir, ServiceName: name, ServiceManager: "windows-task"}
	if err := os.WriteFile(entry.Path, []byte("<Task>foreign</Task>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cliinstall.RecordInstallEntries(fixture.Home, entry); err != nil {
		t.Fatal(err)
	}
	status := NodeStatus{Fresh: true, PairingComplete: true, Release: &NodeRelease{RuntimeSHA256: strings.Repeat("a", 64)}}
	for _, probeErr := range []error{nil, errors.New("scheduler unavailable")} {
		checks := checkService(status, NodeInspectOptions{Home: fixture.Home, GOOS: "windows",
			ServiceProbe: func(ServiceQuery) (ServiceObservation, error) {
				return ServiceObservation{Running: true, Enabled: true}, probeErr
			}})
		if len(checks) == 0 || checks[0].Status != NodeCheckFail {
			t.Errorf("unverified registration could satisfy node status --check: %+v", checks)
		}
	}
}

func TestWindowsManagedTaskHealthRequiresLiveVerifiedRegistration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.xml")
	const desired = "<Task>approved</Task>"
	if err := os.WriteFile(path, []byte(desired), 0o600); err != nil {
		t.Fatal(err)
	}
	good := platform.WindowsTaskObservation{Registered: true, Enabled: true, Running: true, DefinitionMatches: true}
	live, failure := good, error(nil)
	task := managedTask{
		entry: cliinstall.InstallEntry{Path: path, ServiceName: nodestate.AgentServiceName}, xml: desired,
		observe: func(name, expected string) (platform.WindowsTaskObservation, error) {
			if name != nodestate.AgentServiceName || expected != desired {
				t.Fatal("inspected unexpected task definition")
			}
			return live, failure
		},
	}
	if err := task.verifyRunning(); err != nil {
		t.Fatal(err)
	}
	for _, vary := range []func(*platform.WindowsTaskObservation){
		func(q *platform.WindowsTaskObservation) { q.Enabled = false },
		func(q *platform.WindowsTaskObservation) { q.Registered = false },
		func(q *platform.WindowsTaskObservation) { q.Running = false },
		func(q *platform.WindowsTaskObservation) { q.DefinitionMatches = false },
	} {
		live = good
		vary(&live)
		if err := task.verifyRunning(); err == nil {
			t.Fatalf("unverified service was healthy: %+v", live)
		}
	}
	live, failure = good, errors.New("scheduler observation failed")
	if err := task.verifyRunning(); !errors.Is(err, failure) {
		t.Fatalf("failed observation considered healthy: %v", err)
	}
	failure = nil
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := task.verifyRunning(); err == nil {
		t.Fatal("changed local definition considered healthy")
	}
}
