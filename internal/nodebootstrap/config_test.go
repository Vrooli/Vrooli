package nodebootstrap

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

func writeJoinConfig(t *testing.T, stateDir string, cfg JoinConfig) {
	t.Helper()
	cfg.Version = joinConfigVersion
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeText(t, JoinConfigPath(stateDir), string(encoded)+"\n")
}

func stateDirEnv(home, stateDir string) ParseEnv {
	return ParseEnv{
		Getenv: func(key string) string {
			if key == "BRIDGE_AGENT_STATE_DIR" {
				return stateDir
			}
			return ""
		},
		Home:     home,
		Hostname: "host-name",
		GOOS:     "linux",
	}
}

func writeNodeIdentity(t *testing.T, stateDir string, updated int64, detail string) {
	t.Helper()
	payload := fmt.Sprintf(`{"state":"connected","node_id":"node-1","control_plane_url":"http://cp:18767","updated_unix":%d,"updated_at":"2023-11-14T22:13:20Z","detail":%q}`, updated, detail)
	writeText(t, nodestate.FilePath(stateDir), payload)
	writeText(t, nodestate.NodeIDPath(stateDir), "node-1\n")
	writeText(t, nodestate.ControlPlaneKeyPath(stateDir), "pin")
}

func TestParseOptionsLoadsSavedJoinConfigAndExplicitFlagsWin(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	writeJoinConfig(t, stateDir, JoinConfig{
		ControlPlaneURL: "http://saved-cp:18767",
		NodeName:        "saved-node",
		SetupProfile:    "minimal",
		Capabilities:    "scenario",
		IncludeOptional: true,
		VerifyTimeout:   45,
		WorkDir:         "~/saved-work",
		ServiceUser:     "saved-user",
		ProvisionHelper: "off",
	})
	env := stateDirEnv(home, stateDir)
	opts, err := ParseOptions(nil, env)
	if err != nil {
		t.Fatalf("ParseOptions from saved config: %v", err)
	}
	if opts.ControlPlaneURL != "http://saved-cp:18767" || opts.NodeName != "saved-node" || opts.SetupProfile != "minimal" || opts.Capabilities != "scenario" || !opts.IncludeOptional || opts.VerifyTimeout != 45 || opts.WorkDir != filepath.Join(home, "saved-work") || opts.ServiceUser != "saved-user" || opts.ProvisionHelper != "off" {
		t.Fatalf("saved config not applied: %+v", opts)
	}

	opts, err = ParseOptions([]string{
		"--control-plane-url", "http://flag-cp:18767",
		"--node-name", "flag-node",
		"--setup-profile", "development",
		"--verify-timeout", "90",
	}, env)
	if err != nil {
		t.Fatalf("ParseOptions overrides: %v", err)
	}
	if opts.ControlPlaneURL != "http://flag-cp:18767" || opts.NodeName != "flag-node" || opts.SetupProfile != "development" || opts.VerifyTimeout != 90 {
		t.Fatalf("explicit flags did not win: %+v", opts)
	}
	if opts.Capabilities != "scenario" || opts.ServiceUser != "saved-user" || opts.ProvisionHelper != "off" {
		t.Fatalf("unspecified saved fields were dropped: %+v", opts)
	}
}

func TestExplicitProfileDoesNotInheritSavedSelectors(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	writeJoinConfig(t, stateDir, JoinConfig{
		ControlPlaneURL:  "http://saved-cp:18767",
		NodeName:         "saved-node",
		SetupProfile:     "development",
		SetupEnvironment: "production",
		SetupResources:   "postgres",
		SetupScenarios:   "web-console",
		IncludeOptional:  true,
		ServiceUser:      "saved-user",
	})
	env := stateDirEnv(home, stateDir)
	opts, err := ParseOptions([]string{"--setup-profile", "minimal"}, env)
	if err != nil {
		t.Fatalf("ParseOptions: %v", err)
	}
	if opts.SetupProfile != "minimal" || opts.SetupEnvironment != "" || opts.SetupResources != "" || opts.SetupScenarios != "" || opts.IncludeOptional {
		t.Fatalf("explicit profile inherited saved selectors: %+v", opts)
	}
	if opts.ServiceUser != "saved-user" {
		t.Fatalf("non-selector saved field was dropped: %+v", opts)
	}
}

func TestParseOptionsSavedConfigFaultsAndMissingEndpoint(t *testing.T) {
	home := t.TempDir()
	env := ParseEnv{
		Getenv:   func(string) string { return "" },
		Home:     home,
		Hostname: "host-name",
		GOOS:     "linux",
	}
	if _, err := ParseOptions(nil, env); err == nil || !strings.Contains(err.Error(), "no saved join config") {
		t.Fatalf("missing config endpoint error = %v", err)
	}

	stateDir := filepath.Join(home, "state")
	writeText(t, JoinConfigPath(stateDir), "{not-json")
	env.Getenv = func(key string) string {
		if key == "BRIDGE_AGENT_STATE_DIR" {
			return stateDir
		}
		return ""
	}
	if _, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767"}, env); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("corrupt config error = %v", err)
	}
}

func TestPersistJoinConfigIsOwnerOnlyAndSecretFree(t *testing.T) {
	stateDir := t.TempDir()
	opts := Options{
		ControlPlaneURL: "http://cp:18767",
		NodeName:        "node-a",
		RepoURL:         DefaultRepoURL,
		SetupProfile:    "minimal",
		Capabilities:    "scenario",
		VerifyTimeout:   120,
	}
	engine := &Engine{stateDir: stateDir, opts: opts, logOut: io.Discard}
	engine.persistJoinConfig()

	path := JoinConfigPath(stateDir)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("join config mode = %o, want 0600", info.Mode().Perm())
	}
	raw := readFileString(path)
	if strings.Contains(raw, "secret") || strings.Contains(raw, "passphrase") || strings.Contains(raw, "BRIDGE_PAIRING_CODE") {
		t.Fatalf("join config leaked a secret field: %s", raw)
	}
	cfg, ok, err := LoadJoinConfig(stateDir)
	if err != nil || !ok {
		t.Fatalf("LoadJoinConfig ok=%v err=%v", ok, err)
	}
	if cfg.ControlPlaneURL != "http://cp:18767" || cfg.NodeName != "node-a" || cfg.SetupProfile != "minimal" || cfg.Capabilities != "scenario" || cfg.VerifyTimeout != 120 {
		t.Fatalf("loaded config = %+v", cfg)
	}
}

func TestInspectNodeStatusHealthyWithRunningService(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	now := time.Unix(1_700_000_100, 0)
	writeNodeIdentity(t, stateDir, 1_700_000_000, "dial-out stream open")
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeJoinConfig(t, stateDir, JoinConfig{ControlPlaneURL: "http://cp:18767", NodeName: "edge-node", SetupProfile: "minimal"})
	writeText(t, filepath.Join(nodestate.BootstrapDir(stateDir), "setup-abc.done"), "")

	sourceRoot := repocontract.SourceRootInCache(home, "abc")
	writeText(t, repocontract.ContractPath(sourceRoot), "{}\n")
	writeText(t, repocontract.SourceRootPointerPath(home), sourceRoot+"\n")

	binDir := nodestate.RuntimeBinDir(home)
	writeExecutable(t, filepath.Join(binDir, "vrooli"), "cli")
	agentPath := filepath.Join(binDir, "vrooli-bridge-agent")
	writeExecutable(t, agentPath, "agent")
	writeExecutable(t, filepath.Join(binDir, "vrooli-watchdog"), "watchdog")
	writeExecutable(t, filepath.Join(binDir, "vrooli-autoheal-loop"), "loop")
	writeText(t, filepath.Join(binDir, "vrooli-autoheal-loop.freshness.json"), "{}")
	if err := cliinstall.RecordInstallEntries(home, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary,
		Path: agentPath, Prefix: binDir,
	}); err != nil {
		t.Fatal(err)
	}

	servicePath := filepath.Join(home, ".config", "systemd", "user", "vrooli-bridge-agent.service")
	writeText(t, servicePath, "[Unit]\n")
	if err := cliinstall.RecordInstallEntries(home, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryService,
		Path: servicePath, Prefix: filepath.Dir(servicePath),
		ServiceManager: "systemd", ServiceName: "vrooli-bridge-agent.service",
	}); err != nil {
		t.Fatal(err)
	}
	probed := false
	status, err := InspectNodeStatus(stateDir, now, NodeInspectOptions{
		Home: home,
		GOOS: "linux",
		ServiceProbe: func(query ServiceQuery) (ServiceObservation, error) {
			probed = true
			if query.Name != "vrooli-bridge-agent.service" {
				t.Fatalf("service query = %+v", query)
			}
			return ServiceObservation{Running: true, Enabled: true, State: "running"}, nil
		},
	})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	if !probed {
		t.Fatal("service probe was not called")
	}
	if !status.Healthy || len(status.NextSteps) != 0 {
		t.Fatalf("healthy=%v next=%v checks=%+v", status.Healthy, status.NextSteps, status.Checks)
	}
	if status.NodeName != "edge-node" || status.SetupProfile != "minimal" {
		t.Fatalf("config fields missing: %+v", status)
	}
	for _, check := range status.Checks {
		if check.Status != NodeCheckOK {
			t.Fatalf("unexpected non-ok check: %+v", check)
		}
	}
}

func TestInspectNodeStatusWarnsOnBroadStateDirPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses ACLs, not POSIX mode bits")
	}
	stateDir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	status, err := InspectNodeStatus(stateDir, time.Unix(1_700_000_100, 0), NodeInspectOptions{})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	found := false
	for _, check := range status.Checks {
		if check.ID != "state-dir" {
			continue
		}
		found = true
		if check.Status != NodeCheckWarn || check.Remediation != "chmod 700 "+stateDir || !strings.Contains(check.Detail, "0755") {
			t.Fatalf("state-dir check = %+v", check)
		}
	}
	if !found {
		t.Fatalf("state-dir check missing: %+v", status.Checks)
	}
}

func TestInspectNodeStatusFailsOnInvalidSavedProfile(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	writeNodeIdentity(t, stateDir, 1_700_000_000, "dial-out stream open")
	writeJoinConfig(t, stateDir, JoinConfig{ControlPlaneURL: "http://cp:18767", SetupProfile: "staging"})
	status, err := InspectNodeStatus(stateDir, time.Unix(1_700_000_100, 0), NodeInspectOptions{Home: home, GOOS: "linux"})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	if status.Healthy {
		t.Fatalf("node with invalid saved profile reported healthy: %+v", status)
	}
	found := false
	for _, check := range status.Checks {
		if check.ID == "config" {
			found = true
			if check.Status != NodeCheckFail || !strings.Contains(check.Detail, "unknown setup profile") {
				t.Fatalf("config check = %+v", check)
			}
		}
	}
	if !found {
		t.Fatalf("config check missing: %+v", status.Checks)
	}
}

func TestInspectNodeStatusFailsOnControlPlaneTargetMismatch(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	writeNodeIdentity(t, stateDir, 1_700_000_000, "dial-out stream open")
	writeJoinConfig(t, stateDir, JoinConfig{ControlPlaneURL: "http://new-cp:18767", SetupProfile: "minimal"})
	status, err := InspectNodeStatus(stateDir, time.Unix(1_700_000_100, 0), NodeInspectOptions{Home: home, GOOS: "linux"})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	if status.Healthy {
		t.Fatalf("node with stale control-plane target reported healthy: %+v", status)
	}
	found := false
	for _, check := range status.Checks {
		if check.ID != "target" {
			continue
		}
		found = true
		if check.Status != NodeCheckFail || !strings.Contains(check.Detail, "http://cp:18767") || !strings.Contains(check.Detail, "http://new-cp:18767") {
			t.Fatalf("target check = %+v", check)
		}
	}
	if !found {
		t.Fatalf("target check missing: %+v", status.Checks)
	}
}

func TestInspectNodeStatusFailsOnNodeIDMismatch(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	writeNodeIdentity(t, stateDir, 1_700_000_000, "dial-out stream open")
	writeText(t, nodestate.NodeIDPath(stateDir), "node-2\n")
	status, err := InspectNodeStatus(stateDir, time.Unix(1_700_000_100, 0), NodeInspectOptions{Home: home, GOOS: "linux"})
	if err != nil {
		t.Fatalf("InspectNodeStatus: %v", err)
	}
	if status.Healthy {
		t.Fatalf("node with conflicting identity reported healthy: %+v", status)
	}
	found := false
	for _, check := range status.Checks {
		if check.ID != "identity" {
			continue
		}
		found = true
		if check.Status != NodeCheckFail || !strings.Contains(check.Detail, "node-1") || !strings.Contains(check.Detail, "node-2") {
			t.Fatalf("identity check = %+v", check)
		}
	}
	if !found {
		t.Fatalf("identity check missing: %+v", status.Checks)
	}
}

func TestInspectNodeStatusReportsStaleAndMissingServiceEvidence(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	now := time.Unix(1_700_000_500, 0)
	writeNodeIdentity(t, stateDir, 1_700_000_000, "")
	writeJoinConfig(t, stateDir, JoinConfig{ControlPlaneURL: "http://cp:18767", SetupProfile: "minimal"})

	servicePath := filepath.Join(home, "agent.service")
	writeText(t, servicePath, "unit")
	if err := cliinstall.RecordInstallEntries(home, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryService,
		Path: servicePath, Prefix: home,
		ServiceManager: "systemd", ServiceName: "vrooli-bridge-agent.service",
	}); err != nil {
		t.Fatal(err)
	}
	status, err := InspectNodeStatus(stateDir, now, NodeInspectOptions{
		Home: home,
		GOOS: "linux",
		ServiceProbe: func(ServiceQuery) (ServiceObservation, error) {
			return ServiceObservation{Running: false, Enabled: false, State: "failed", Detail: "active_state=failed"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if status.Healthy {
		t.Fatalf("stale node reported healthy: %+v", status)
	}
	byID := map[string]NodeCheck{}
	for _, check := range status.Checks {
		byID[check.ID] = check
	}
	for _, id := range []string{"status", "service", "autostart", "runtime"} {
		if byID[id].Status != NodeCheckFail {
			t.Fatalf("check %s = %+v, want fail", id, byID[id])
		}
	}
	if len(status.NextSteps) == 0 || !strings.Contains(status.NextSteps[0], "vrooli node join --control-plane-url http://cp:18767") {
		t.Fatalf("next steps = %v", status.NextSteps)
	}
}

func TestEngineRunPersistsJoinConfigBeforeSteps(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "linux", "amd64", 0)
	engine := New(Options{
		ControlPlaneURL: "http://cp:18767",
		NodeName:        "persisted-node",
		SetupProfile:    "minimal",
		StateDir:        stateDir,
		SourceDir:       filepath.Join(home, "missing-source"),
		SkipPrereqs:     true,
		SkipSetup:       true,
		VrooliBin:       filepath.Join(home, "missing-vrooli"),
	}, rt)
	_ = engine.Run(t.Context())
	cfg, ok, err := LoadJoinConfig(stateDir)
	if err != nil || !ok {
		t.Fatalf("join config not persisted: ok=%v err=%v", ok, err)
	}
	if cfg.ControlPlaneURL != "http://cp:18767" || cfg.NodeName != "persisted-node" || cfg.SetupProfile != "minimal" {
		t.Fatalf("persisted config = %+v", cfg)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(stateDir)
		if err != nil {
			t.Fatalf("stat state dir: %v", err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("state dir mode = %o, want 700", info.Mode().Perm())
		}
	}
}

func TestParseOptionsIgnoreConfigRequiresExplicitEndpoint(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	writeJoinConfig(t, stateDir, JoinConfig{ControlPlaneURL: "http://saved-cp:18767", NodeName: "saved-node"})
	env := stateDirEnv(home, stateDir)
	if _, err := ParseOptions([]string{"--ignore-config"}, env); err == nil || !strings.Contains(err.Error(), "--control-plane-url") {
		t.Fatalf("ignore-config without endpoint error = %v", err)
	}
	opts, err := ParseOptions([]string{"--ignore-config", "--control-plane-url", "http://new-cp:18767"}, env)
	if err != nil {
		t.Fatal(err)
	}
	if opts.NodeName != "host-name" || opts.ControlPlaneURL != "http://new-cp:18767" {
		t.Fatalf("ignore-config did not reset saved intent: %+v", opts)
	}
}

func TestJoinConfigNeverPersistsSourceIdentity(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	env := stateDirEnv(home, stateDir)
	opts, err := ParseOptions([]string{
		"--control-plane-url", "http://cp:18767",
		"--revision", "abc123",
		"--checkout-dir", filepath.Join(home, "custom-vrooli"),
		"--git-base-branch", "main",
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(opts.joinConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"revision", "checkout_dir", "git_base_branch", "abc123", "custom-vrooli"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("join config persisted source identity %q: %s", forbidden, encoded)
		}
	}
}

// A limit is not part of the saved join: a repair must not bring back one that a
// person lifted, and an older file's "presence_only" says nothing any more.
func TestARepairBringsNoLimitBack(t *testing.T) {
	home := t.TempDir()
	env := ParseEnv{Getenv: func(string) string { return "" }, Home: home, Hostname: "host", GOOS: "linux"}
	opts, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767", "--limit", "look-only"}, env)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(opts.StateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"version":1,"control_plane_url":"http://cp:18767","presence_only":"true"}`
	if err := os.WriteFile(JoinConfigPath(opts.StateDir), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := ParseOptions(nil, env)
	if err != nil || again.Limit != "" || again.ControlPlaneURL != "http://cp:18767" {
		t.Fatalf("the repair has %+v, %v", again, err)
	}
	if said := allowedAfterJoining(again); !strings.Contains(said, "full control") {
		t.Fatalf("it says %q", said)
	}
}

func TestParseOptionsRejectsAnUnknownLimitAndHelper(t *testing.T) {
	home := t.TempDir()
	env := ParseEnv{Getenv: func(string) string { return "" }, Home: home, Hostname: "host", GOOS: "linux"}
	if _, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767", "--limit", "sometimes"}, env); err == nil {
		t.Fatal("an unknown --limit was accepted")
	}
	env.Getenv = func(key string) string {
		if key == "BRIDGE_PROVISION_HELPER" {
			return "maybe"
		}
		return ""
	}
	if _, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767"}, env); err == nil {
		t.Fatal("invalid BRIDGE_PROVISION_HELPER was accepted")
	}
	env.Getenv = func(string) string { return "" }
	opts, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767", "--limit", "operate"}, env)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Limit != "operate" || opts.ProvisionHelper != provisionHelperAuto {
		t.Fatalf("normalized options = %+v", opts)
	}
}

func TestJoinConfigPathRequiresStateDir(t *testing.T) {
	if got := JoinConfigPath("   "); got != "" {
		t.Fatalf("JoinConfigPath(blank) = %q, want empty", got)
	}
}
