package nodebootstrap

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go/desktopowner"
	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
)

func managedPlanFixture(t *testing.T) (*Engine, releaseinstall.RuntimeIdentity) {
	t.Helper()
	home := t.TempDir()
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, platformWindows, "amd64", -1)
	root := filepath.Join(home, "Managed connection", "managed", strings.Repeat("a", 64))
	rt.ExePath = filepath.Join(root, "vrooli.exe")
	rt.Environ = []string{"LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local"), "USERNAME=operator"}
	opts, err := ParseOptions([]string{"--control-plane-url", "https://fixture.invalid", "--node-name", "sample"}, parseEnvFor(rt))
	if err != nil {
		t.Fatal(err)
	}
	receipt := releaseinstall.Receipt{Version: "v1.0.0", Revision: strings.Repeat("f", 40), Channel: "release", InstallDir: root, BinaryPath: rt.ExePath, SetupProfile: "minimal", Runtime: &repocontract.InstalledRuntime{OS: platformWindows, Arch: "amd64", ManifestSHA256: filepath.Base(root)}}
	return New(opts, rt), releaseinstall.RuntimeIdentity{Receipt: receipt, AgentSHA256: strings.Repeat("c", 64)}
}

func TestWindowsManagedConnectionOwnsOnlySelectedSteps(t *testing.T) {
	e, r := managedPlanFixture(t)
	if err := e.selectRuntime(r); err != nil {
		t.Fatal(err)
	}
	if e.planSourceMode() != "managed-runtime" || !e.prebuilt || e.opts.CheckoutDir != "" || e.opts.SourceDir != "" || e.opts.WorkDir != r.InstallDir || e.opts.Limit != nodestate.LevelLook {
		t.Fatal("managed selection promoted source, control or a different directory")
	}
	for _, path := range []string{e.agentBin, e.bridgeCLI, e.effectiveVrooliBin()} {
		if filepath.Dir(path) != r.InstallDir {
			t.Fatalf("wrong release for %s", path)
		}
	}
	var ids []string
	for _, step := range e.bootstrapSteps() {
		ids = append(ids, step.ID)
	}
	for _, required := range []string{"detect-os", "control-plane", "prebuilt-artifacts", "connection", "pair-redeem", "pin-verify", "service-install", "verify-online"} {
		if !slices.Contains(ids, required) {
			t.Fatalf("missing %s from %v", required, ids)
		}
	}
	for _, unwanted := range []string{"prereqs", "clone", "setup", "project-binaries", "toolchain", "prune-artifacts", "restart-stale"} {
		if slices.Contains(ids, unwanted) {
			t.Fatalf("%s would run", unwanted)
		}
	}
	if err := e.installPrebuiltRuntimeCLI(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(e.home, ".vrooli", "bin")); !os.IsNotExist(err) {
		t.Fatal("copied managed binaries to another location", err)
	}
	args := e.agentServiceArgs(t.Context())
	if args[0] != nodestate.ManagedConnectionPrefix+r.AgentSHA256 || !slices.Contains(args, r.BinaryPath) || !slices.Contains(args, r.InstallDir) || slices.Contains(args, "--desktop-companion") {
		t.Fatal("service did not use the selected release and contracts")
	}
}

func TestWindowsManagedConnectionRequiresAnExplicitControllerEvenOnRetry(t *testing.T) {
	e, _ := managedPlanFixture(t)
	e.persistJoinConfig()
	e.rt.RequireControllerFlag = true
	e.rt.Environ = append(e.rt.Environ, "BRIDGE_CONTROL_PLANE_URL=https://ambient.invalid")
	env := parseEnvFor(e.rt)
	env.Discover = func() string {
		t.Fatal("an installed command started network discovery")
		return ""
	}
	for _, args := range [][]string{
		nil, {"--control-plane-url="}, {"--node-name", "--control-plane-url"},
		{"--control-plane-url=https://one.invalid", "--control-plane-url", "https://two.invalid"},
	} {
		if _, err := ParseOptions(args, env); err == nil || !strings.Contains(err.Error(), "trusted Bridge address") {
			t.Fatalf("missing or ambiguous controller %q: %v", args, err)
		}
	}
	for _, args := range [][]string{{"--control-plane-url=https://explicit.invalid"}, {"--control-plane-url", "https://explicit.invalid/"}} {
		opts, err := ParseOptions(args, env)
		if err != nil || opts.ControlPlaneURL != "https://explicit.invalid" {
			t.Fatalf("chose a different controller: %q, %v", opts.ControlPlaneURL, err)
		}
	}
}

func TestWindowsManagedConnectionRefusesUnreviewedChanges(t *testing.T) {
	tests := map[string]func(*Engine){
		"checkout":                func(e *Engine) { e.opts.CheckoutExplicit = true },
		"revision":                func(e *Engine) { e.opts.Revision = "different" },
		"source":                  func(e *Engine) { e.opts.SourceDir = e.home },
		"repository":              func(e *Engine) { e.opts.RepoURL = "https://example.invalid/repo" },
		"skip setup":              func(e *Engine) { e.opts.SkipSetup = true },
		"workload":                func(e *Engine) { e.opts.SetupResources = "database" },
		"profile":                 func(e *Engine) { e.opts.SetupProfile = "development" },
		"control":                 func(e *Engine) { e.opts.Limit = nodestate.LevelFull },
		"passphrase":              func(e *Engine) { e.opts.CredentialPassphraseStdin = true },
		"pairing code":            func(e *Engine) { e.rt.Environ = append(e.rt.Environ, "BRIDGE_PAIRING_CODE=test") },
		"ambient desktop control": func(e *Engine) { e.rt.Environ = append(e.rt.Environ, desktopowner.OptInEnvironment+"=1") },
		"companion":               func(e *Engine) { e.opts.DesktopCompanion = true },
		"service owner":           func(e *Engine) { e.opts.ServiceUser = "other" },
		"provisioning":            func(e *Engine) { e.opts.ProvisionServiceUser = "other" },
		"capability":              func(e *Engine) { e.opts.Capabilities = "anything" },
		"state location":          func(e *Engine) { e.stateDir = e.home },
		"work location":           func(e *Engine) { e.opts.WorkDir = e.home },
		"alternative agent":       func(e *Engine) { e.opts.AgentBin = filepath.Join(e.home, "agent.exe") },
		"alternative client":      func(e *Engine) { e.opts.BridgeCLI = filepath.Join(e.home, "bridge.exe") },
		"alternative CLI":         func(e *Engine) { e.opts.VrooliBin = filepath.Join(e.home, "vrooli.exe") },
		"stale generation":        func(e *Engine) { e.rt.ExePath = filepath.Join(e.home, "vrooli.exe") },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			e, receipt := managedPlanFixture(t)
			change(e)
			if err := e.selectRuntime(receipt); err == nil || e.managed != nil {
				t.Fatal("accepted an unreviewed change")
			}
			if _, err := os.Lstat(e.opts.StateDir); !os.IsNotExist(err) {
				t.Fatal("refusal created state", err)
			}
		})
	}
}

func TestWindowsManagedConnectionRequiresActiveAgentIdentity(t *testing.T) {
	e, _ := managedPlanFixture(t)
	e.nodeID = "selected"
	digest := strings.Repeat("a", 64)
	status := NodeStatus{Fresh: true, UpdatedUnix: 42, AgentSHA256: digest, reportedNodeID: e.nodeID, ControlPlaneURL: e.opts.ControlPlaneURL + "/"}
	if !e.matchManagedAgent(status, digest, 42) {
		t.Fatal("matching current agent not recognized")
	}
	for _, change := range []func(*NodeStatus){
		func(s *NodeStatus) { s.UpdatedUnix = 41 },
		func(s *NodeStatus) { s.Fresh = false },
		func(s *NodeStatus) { s.AgentSHA256 = strings.Repeat("b", 64) },
		func(s *NodeStatus) { s.ControlPlaneURL = "https://other.invalid" },
		func(s *NodeStatus) { s.reportedNodeID = "" },
		func(s *NodeStatus) { s.reportedNodeID = "other" },
	} {
		stale := status
		change(&stale)
		if e.matchManagedAgent(stale, digest, 42) {
			t.Fatal("accepted stale or mismatched service")
		}
	}
}

func TestWindowsManagedConnectionLeavesEarlierApprovalUntouched(t *testing.T) {
	e, r := managedPlanFixture(t)
	if err := storage.EnsurePrivateDirectory(e.stateDir); err != nil {
		t.Fatal(err)
	}
	if err := nodestate.LimitAccess(e.stateDir, nodestate.LevelOperate, "prior", e.rt.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.selectRuntime(r); err == nil {
		t.Fatal("silently changed an existing access limit")
	}
	e.opts.Limit = nodestate.LevelLook
	if err := e.selectRuntime(r); err != nil {
		t.Fatal(err)
	}
	if got, err := nodestate.AllowedLevel(e.stateDir); err != nil || got != nodestate.LevelOperate {
		t.Fatal("planning changed an existing access limit", got, err)
	}
}

func TestWindowsManagedHealthRequiresReportedNodeAndSignedAgent(t *testing.T) {
	e, r := managedPlanFixture(t)
	if err := storage.EnsurePrivateDirectory(e.stateDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodestate.NodeIDPath(e.stateDir), []byte("target"), 0600); err != nil {
		t.Fatal(err)
	}
	opts := NodeInspectOptions{Home: e.home}
	current := NodeStatus{Release: &NodeRelease{RuntimeSHA256: r.Runtime.ManifestSHA256, runtimeIdentity: r}, StateDir: e.stateDir, Fresh: true, AgentSHA256: r.AgentSHA256, NodeID: "target", reportedNodeID: "target"}
	if got := checkAgentBinary(current, opts); got.Status != NodeCheckOK {
		t.Fatal(got)
	}
	for _, change := range []func(*NodeStatus){
		func(s *NodeStatus) { s.reportedNodeID = "" },
		func(s *NodeStatus) { s.reportedNodeID = "other" },
		func(s *NodeStatus) { s.AgentSHA256 = "" },
		func(s *NodeStatus) { s.AgentSHA256 = strings.Repeat("d", 64) },
	} {
		stale := current
		change(&stale)
		if got := checkAgentBinary(stale, opts); got.Status != NodeCheckFail {
			t.Fatal("identified a different agent or node as active", got)
		}
	}
}

func TestWindowsManagedServiceRefusesUnknownRegistration(t *testing.T) {
	e, r := managedPlanFixture(t)
	if err := e.selectRuntime(r); err != nil {
		t.Fatal(err)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	trusted := agentServiceResult{UnitName: nodestate.AgentServiceName, Kind: e.defaultServiceManager(), UnitPath: nodestate.WindowsTaskDefinitionPath(base, nodestate.AgentServiceName)}
	for _, change := range []func(*agentServiceResult){
		func(s *agentServiceResult) { s.Kind = "" }, func(s *agentServiceResult) { s.UnitName = "different" },
		func(s *agentServiceResult) { s.UnitPath = filepath.Join(e.home, "other.xml") },
		func(s *agentServiceResult) { s.Installed = true; s.Configured = false },
		func(s *agentServiceResult) { s.Running = true },
	} {
		current := trusted
		change(&current)
		if err := e.prepareManagedService(t.Context(), current); err == nil {
			t.Fatal("adopted an unverified service registration")
		}
	}
}
