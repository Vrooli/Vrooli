package nodebootstrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"
	contracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

func TestManagedDisconnectPinsTheAgentBeforeRendering(t *testing.T) {
	e, receipt := managedPlanFixture(t)
	if err := e.selectRuntime(receipt); err != nil {
		t.Fatal(err)
	}
	e.nodeID = "fixture"
	args := e.agentServiceArgs(t.Context())
	fake := &fakeExec{fn: func(ExecSpec) (ExecResult, error) { return ExecResult{Stdout: "task"}, nil }}
	e.rt.Exec = fake
	task, err := e.describeManagedTask(t.Context(), cliinstall.InstallEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if err := task.uninstall(t.Context()); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].Name != e.agentBin || calls[1].Name != e.agentBin ||
		args[0] != nodestate.ManagedConnectionPrefix+receipt.AgentSHA256 ||
		!slices.Equal(calls[0].Args, append(args, "--print-service-unit")) ||
		!slices.Equal(calls[1].Args, append(append([]string{"service", "uninstall"}, args...), "--json")) {
		t.Fatal("render and retirement did not describe the same managed service")
	}
}

func TestManagedDisconnectBindsPreviewRetainsPairingAndResumes(t *testing.T) {
	fixture := contracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	home := fixture.Home
	dir := filepath.Join(home, "My tasks", "接続")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	entry := cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryService,
		Path: filepath.Join(dir, "agent.xml"), Prefix: dir, ServiceName: nodestate.AgentServiceName, ServiceManager: "windows-task"}
	other := entry
	other.Path, other.ServiceName = filepath.Join(dir, "other.xml"), "other"
	const desired = "<Task>expected</Task>"
	for _, path := range []string{other.Path, entry.Path, filepath.Join(dir, "pairing")} {
		if err := os.WriteFile(path, []byte(desired), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := cliinstall.RecordInstallEntries(home, entry, other); err != nil {
		t.Fatal(err)
	}
	base := DisconnectPlan{Task: entry.ServiceName, Manifest: strings.Repeat("a", 64), Agent: strings.Repeat("d", 64), Account: "owner", NodeID: "node", Controller: "https://fixture.invalid", Recorded: true}
	live := platform.WindowsTaskObservation{Registered: true, Running: true, Enabled: true, DefinitionMatches: true}
	calls := 0
	lost := errors.New("lost the native reply")
	task := managedTask{
		entry: entry, xml: desired,
		observe: func(name, def string) (platform.WindowsTaskObservation, error) {
			if name != entry.ServiceName || def != desired {
				t.Fatal("reviewed a different registration")
			}
			return live, nil
		},
		uninstall: func(context.Context) error {
			calls++
			live = platform.WindowsTaskObservation{}
			if err := os.Remove(entry.Path); err != nil {
				return err
			}
			return lost
		},
	}
	run := func(binding, approval string) (DisconnectResult, error) {
		return task.disconnect(t.Context(), home, binding, base, approval)
	}
	preview, err := run("account A", "")
	if err != nil || preview.Applied || !preview.Plan.Registered || !preview.Plan.LocalFile || calls != 0 || len(preview.Plan.Review) != 64 {
		t.Fatalf("preview wrote state: %+v, %v", preview, err)
	}
	approval := preview.Plan.Review
	if _, err := run("account B", approval); err == nil {
		t.Fatal("different owner accepted")
	}
	base.Manifest = strings.Repeat("b", 64)
	if _, err := run("account A", approval); err == nil {
		t.Fatal("different release accepted")
	}
	base.Manifest = preview.Plan.Manifest
	live.DefinitionMatches = false
	if _, err := run("account A", approval); err == nil {
		t.Fatal("foreign scheduled task accepted")
	}
	live.DefinitionMatches = true
	if err := os.WriteFile(entry.Path, []byte("foreign"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run("account A", approval); err == nil || calls != 0 {
		t.Fatal("altered local definition accepted")
	}
	if err := os.WriteFile(entry.Path, []byte(desired), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run("account A", approval); !errors.Is(err, lost) || calls != 1 {
		t.Fatalf("missing failure: %v", err)
	}
	if _, err := run("account A", approval); err == nil {
		t.Fatal("replayed stale review")
	}
	retry, err := run("account A", "")
	if err != nil || !retry.Disconnected || retry.Applied || retry.Plan.LocalFile {
		t.Fatalf("bad interrupted review: %+v %v", retry, err)
	}
	done, err := run("account A", retry.Plan.Review)
	if err != nil || !done.Applied || !done.Disconnected || calls != 1 {
		t.Fatalf("retry repeated removal: %+v %v", done, err)
	}
	ledger, err := cliinstall.LoadInstallRecord(home)
	if err != nil || !slices.Equal(ledger.Entries, []cliinstall.InstallEntry{other}) {
		t.Fatal("changed another registration", err)
	}
	for _, path := range []string{other.Path, filepath.Join(dir, "pairing")} {
		if data, err := os.ReadFile(path); err != nil || string(data) != desired {
			t.Fatal("changed unrelated files", err)
		}
	}
}

func TestManagedDisconnectReservesOnlyFreshOrPreviouslyOwnedTask(t *testing.T) {
	fixture := contracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	e, receipt := managedPlanFixture(t)
	if err := e.selectRuntime(receipt); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(e.home, "settings"))
	t.Setenv("APPDATA", filepath.Join(e.home, "settings"))
	entry, err := e.managedServiceEntry()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(entry.Prefix, 0o700); err != nil {
		t.Fatal(err)
	}
	live := platform.WindowsTaskObservation{Registered: true, Enabled: true, DefinitionMatches: true}
	task := managedTask{
		entry: entry, xml: "<Task>owned</Task>",
		observe: func(string, string) (platform.WindowsTaskObservation, error) { return live, nil },
	}
	reserve := func(current agentServiceResult) error { return task.reserve(t.Context(), e.home, current) }
	if err := reserve(agentServiceResult{}); err == nil {
		t.Fatal("adopted a task without its local record")
	}
	if err := os.WriteFile(entry.Path, []byte(task.xml), 0o600); err != nil {
		t.Fatal(err)
	}
	current := agentServiceResult{Installed: true, Enabled: true, Configured: true}
	if err := reserve(current); err == nil {
		t.Fatal("adopted an unrecorded task with matching arguments")
	}
	if err := e.checkManagedReservation(); err == nil {
		t.Fatal("joining would contact a controller before resolving the unowned definition")
	}
	if err := os.Remove(entry.Path); err != nil {
		t.Fatal(err)
	}
	if err := e.checkManagedReservation(); err != nil {
		t.Fatalf("failed checks retained a reservation: %v", err)
	}
	live = platform.WindowsTaskObservation{}
	for i := 0; i < 2; i++ {
		if err := reserve(agentServiceResult{}); err != nil {
			t.Fatalf("reservation retry %d: %v", i, err)
		}
	}
	if err := e.checkManagedReservation(); err == nil {
		t.Fatal("allowed a reservation with missing recovery information")
	}
	e.nodeID = "this-computer"
	e.persistJoinConfig()
	if err := os.WriteFile(nodestate.NodeIDPath(e.stateDir), []byte(e.nodeID), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.checkManagedReservation(); err != nil {
		t.Fatal(err)
	}
	e.opts.ControlPlaneURL = "https://other.invalid"
	if err := e.checkManagedReservation(); err == nil {
		t.Fatal("allowed joining a new controller before removing the existing task")
	}
	if err := os.WriteFile(entry.Path, []byte(task.xml), 0o600); err != nil {
		t.Fatal(err)
	}
	live = platform.WindowsTaskObservation{Registered: true, Enabled: true, DefinitionMatches: true}
	if err := reserve(current); err != nil {
		t.Fatalf("did not recover an exact registered task: %v", err)
	}
	live.Enabled = false
	current.Enabled = false
	if err := reserve(current); err == nil {
		t.Fatal("enabled a task stopped during disconnect")
	}
}
