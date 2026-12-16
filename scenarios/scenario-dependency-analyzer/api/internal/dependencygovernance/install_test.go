package dependencygovernance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/vrooli/vrooli/scenarios/scenario-dependency-analyzer/api/internal/installgateway"

	governancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/dependency_governance"
)

func TestPythonBootstrapGovernsEveryAuthoredDirectRequirement(t *testing.T) {
	const wheelVersion = "2.8.3.post2+cu12torch2.7cxx11abiTRUE"
	for _, tc := range []struct {
		name, record, verdict string
		blocked               bool
	}{
		{"unrecorded", "", "unrecorded", true},
		{"denied", `,{"ecosystem":"pip","package_name":"flash-attn","version_range":"*","state":"denied"}`, "denied", true},
		{"wrong version", `,{"ecosystem":"pip","package_name":"flash-attn","version_range":"2.8.3.post2","state":"approved"}`, "range_unparseable", true},
		{"wrong surface", `,{"ecosystem":"pip","package_name":"flash-attn","version_range":"*","state":"approved","allowed_surfaces":["api"]}`, "surface_not_allowed", true},
		{"exact wheel approved", `,{"ecosystem":"pip","package_name":"flash-attn","version_range":"` + wheelVersion + `","state":"approved","allowed_surfaces":["resource"]}`, "approved", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			fixture := `{"records":[{"ecosystem":"pip","package_name":"torch","version_range":"2.7.1+cu126","state":"approved","allowed_surfaces":["resource"]}` + tc.record + `]}`
			writeRegistry(t, repo, strings.ReplaceAll(fixture, `"state":`, `"rationale":"Isolated reviewed fixture","state":`))
			root := filepath.Join(repo, "resources", "demo")
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string]string{
				"requirements.in": "torch==2.7.1+cu126\nflash-attn @ https://example.com/flash_attn-" + wheelVersion + "-cp312-cp312-linux_x86_64.whl#sha256=" + strings.Repeat("a", 64),
				"resource.json":   `{"compose":[{"kind":"python-wheels","lockfile":"requirements.lock","index_url":"https://pypi.org/simple"}]}`,
			} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			installer := &recordingInstaller{}
			h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(repo, "scenarios") }, installer: installer})
			resp, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{Scenario: "demo", Surface: "resource", Ecosystem: "pip", PackageName: "torch", Version: "2.7.1+cu126", Apply: true}))
			if err != nil {
				t.Fatal(err)
			}
			if resp.Msg.Blocked != tc.blocked || resp.Msg.Verdict != tc.verdict || installer.called == tc.blocked {
				t.Fatalf("verdict=%s blocked=%t installer=%t", resp.Msg.Verdict, resp.Msg.Blocked, installer.called)
			}
			if !tc.blocked && (!resp.Msg.SourceUpdated || resp.Msg.Installed) {
				t.Fatal("lock bootstrap claimed runtime installation")
			}
		})
	}
}

func TestGovernInstallVerdicts(t *testing.T) {
	repoRoot := t.TempDir()
	writeRegistry(t, repoRoot, `{
		"records": [
			{"ecosystem":"npm","package_name":"react-hook-form","version_range":">=7.0.0 <8.0.0","state":"approved","rationale":"Approved forms lib.","allowed_surfaces":["ui"]},
			{"ecosystem":"npm","package_name":"react-hook-form-x","version_range":"^4.0.0","state":"approved","rationale":"Approved successor."},
			{"ecosystem":"npm","package_name":"left-pad","version_range":"*","state":"denied","rationale":"Denied.","replacement":"Use native padding."}
		]
	}`)
	registry := NewRegistry(repoRoot)

	cases := []struct {
		name                             string
		ecosystem, pkg, surface, version string
		wantVerdict                      string
		wantBlocked                      bool
	}{
		{"approved-in-range", "npm", "react-hook-form", "ui", "7.2.0", "approved", false},
		{"out-of-range", "npm", "react-hook-form", "ui", "8.1.0", "out_of_range", true},
		{"surface-not-allowed", "npm", "react-hook-form", "api", "7.2.0", "surface_not_allowed", true},
		{"denied", "npm", "left-pad", "ui", "1.0.0", "denied", true},
		{"approved-npm-alias", "npm", "react-hook-form", "ui", "npm:react-hook-form-x@^4.0.0", "approved", false},
		{"unrecorded", "npm", "totally-new-pkg", "ui", "1.0.0", "unrecorded", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := &governancev1.InstallDependencyRequest{
				Ecosystem:   tc.ecosystem,
				PackageName: tc.pkg,
				Surface:     tc.surface,
				Version:     tc.version,
			}
			verdict, blocked, _, _ := registry.governInstall(msg, installgateway.Resolution{})
			if verdict != tc.wantVerdict || blocked != tc.wantBlocked {
				t.Fatalf("verdict=%q blocked=%v, want verdict=%q blocked=%v", verdict, blocked, tc.wantVerdict, tc.wantBlocked)
			}
		})
	}
}

func TestNpmAliasTarget(t *testing.T) {
	pkg, version, ok := npmAliasTarget("npm:@scope/plugin@^4.0.0")
	if !ok || pkg != "@scope/plugin" || version != "^4.0.0" {
		t.Fatalf("npmAliasTarget() = %q, %q, %v", pkg, version, ok)
	}
	if _, _, ok := npmAliasTarget("not-an-alias"); ok {
		t.Fatal("non-alias must not parse as npm alias")
	}
}

// recordingInstaller is a fake PackageInstaller that records whether Install ran.
type recordingInstaller struct {
	called bool
	plan   installgateway.Resolution
	output string
	err    error
}

func (r *recordingInstaller) Install(_ context.Context, res installgateway.Resolution) (string, error) {
	r.called = true
	r.plan = res
	if r.output == "" {
		r.output = "ok"
	}
	return r.output, r.err
}

func TestInstallDependencyPostconditionFailureIsNotInstalledAndCleansAdmission(t *testing.T) {
	repo := t.TempDir()
	writeRegistry(t, repo, `{"records":[{"ecosystem":"npm","package_name":"react-hook-form","version_range":">=7.0.0 <8.0.0","state":"approved","rationale":"Approved fixture.","allowed_surfaces":["ui"]}]}`)
	ui := filepath.Join(repo, "scenarios", "demo", "ui")
	if err := os.MkdirAll(ui, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"package.json": `{"name":"demo-ui"}`, "pnpm-lock.yaml": ""} {
		if err := os.WriteFile(filepath.Join(ui, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	installer := &recordingInstaller{output: "pnpm installed but local package postcondition failed: export target missing"}
	installer.err = fmt.Errorf("local package postcondition failed: export target missing")
	h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(repo, "scenarios") }, installer: installer})
	request := installRequest(true)
	response, err := h.InstallDependency(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	msg := response.Msg
	receipt := strings.Join(msg.GetSecurityNotes(), "\n")
	if !installer.called || msg.GetInstalled() || !strings.Contains(msg.GetMessage(), "Install failed") || !strings.Contains(msg.GetMessage(), "local package postcondition failed") {
		t.Fatalf("failed package postcondition was reported as installed: called=%t response=%v", installer.called, msg)
	}
	if !strings.Contains(receipt, "status=completed cleanup_verified=true") {
		t.Fatalf("failed postcondition did not preserve verified disk-admission cleanup: %s", receipt)
	}
}

func TestInstallDependencyDryRunDoesNotInstall(t *testing.T) {
	repoRoot := t.TempDir()
	writeRegistry(t, repoRoot, `{
		"records": [
			{"ecosystem":"npm","package_name":"react-hook-form","version_range":">=7.0.0 <8.0.0","state":"approved","rationale":"Approved.","allowed_surfaces":["ui"]}
		]
	}`)
	uiDir := filepath.Join(repoRoot, "scenarios", "demo", "ui")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiDir, "pnpm-lock.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	installer := &recordingInstaller{}
	h := withTestDiskAdmission(t, &connectHandler{
		scenariosDir: func() string { return filepath.Join(repoRoot, "scenarios") },
		installer:    installer,
	})

	// Dry run (apply=false): the command is returned but the installer never runs.
	resp, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{
		Scenario: "demo", Surface: "ui", Ecosystem: "npm", PackageName: "react-hook-form", Version: "7.2.0",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if installer.called {
		t.Fatal("dry run must not invoke the installer")
	}
	if !resp.Msg.GetDryRun() || resp.Msg.GetInstalled() {
		t.Fatalf("dry run resp = %#v", resp.Msg)
	}
	if resp.Msg.GetCommand() != "pnpm add --ignore-scripts react-hook-form@7.2.0" {
		t.Fatalf("command = %q", resp.Msg.GetCommand())
	}

	// Apply: the installer runs.
	resp, err = h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{
		Scenario: "demo", Surface: "ui", Ecosystem: "npm", PackageName: "react-hook-form", Version: "7.2.0", Apply: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !installer.called || !resp.Msg.GetInstalled() {
		t.Fatalf("apply should install: called=%v resp=%#v", installer.called, resp.Msg)
	}
	if installer.plan.SurfaceRoot != uiDir {
		t.Fatalf("installer surface root = %q, want %q", installer.plan.SurfaceRoot, uiDir)
	}
}

func TestInstallDependencyBlockedNeverInstalls(t *testing.T) {
	repoRoot := t.TempDir()
	writeRegistry(t, repoRoot, `{
		"records": [
			{"ecosystem":"npm","package_name":"left-pad","version_range":"*","state":"denied","rationale":"Denied."}
		]
	}`)
	uiDir := filepath.Join(repoRoot, "scenarios", "demo", "ui")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(uiDir, "pnpm-lock.yaml"), nil, 0o644)

	installer := &recordingInstaller{}
	h := withTestDiskAdmission(t, &connectHandler{
		scenariosDir: func() string { return filepath.Join(repoRoot, "scenarios") },
		installer:    installer,
	})
	// Even with apply=true, a denied package must never install (fail closed).
	resp, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{
		Scenario: "demo", Surface: "ui", Ecosystem: "npm", PackageName: "left-pad", Apply: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if installer.called {
		t.Fatal("blocked install must never invoke the installer")
	}
	if !resp.Msg.GetBlocked() || resp.Msg.GetInstalled() {
		t.Fatalf("blocked resp = %#v", resp.Msg)
	}
}

func TestInstallDependencyEnforcesScenarioScopeBeforeEffects(t *testing.T) {
	for _, tc := range []struct {
		name, scope string
		blocked     bool
	}{
		{"global", ``, false},
		{"allowed", `,"allowed_scenarios":["demo"]`, false},
		{"other-scenario", `,"allowed_scenarios":["other"]`, true},
		{"denied", `,"denied_scenarios":["demo"]`, true},
		{"denial-precedes-grant", `,"allowed_scenarios":["demo"],"denied_scenarios":["demo"]`, true},
	} {
		for _, version := range []string{"4.3.2", "override:4.3.2"} {
			t.Run(tc.name+"/"+version, func(t *testing.T) {
				root := t.TempDir()
				writeRegistry(t, root, fmt.Sprintf(`{"records":[{"ecosystem":"npm","package_name":"js-yaml","version_range":">=4.3.2","state":"approved","rationale":"fixture"%s}]}`, tc.scope))
				dir := filepath.Join(root, "scenarios", "demo", "ui")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				const original = `{"name":"fixture","pnpm":{"overrides":{"js-yaml@^4.0.0":"4.3.1"}}}`
				manifest := filepath.Join(dir, "package.json")
				if err := os.WriteFile(manifest, []byte(original), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "pnpm-lock.yaml"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				installer := &recordingInstaller{}
				h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(root, "scenarios") }, installer: installer})
				resp, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{
					Scenario: "demo", Surface: "ui", Ecosystem: "npm", PackageName: "js-yaml", Version: version, Apply: true,
				}))
				if err != nil {
					t.Fatal(err)
				}
				if resp.Msg.GetBlocked() != tc.blocked || installer.called == tc.blocked {
					t.Fatalf("blocked=%v installer called=%v, want blocked=%v", resp.Msg.GetBlocked(), installer.called, tc.blocked)
				}
				if tc.blocked {
					data, err := os.ReadFile(manifest)
					if err != nil || string(data) != original || resp.Msg.GetInstalled() {
						t.Fatalf("rejected request changed manifest or installed: %s, %v", data, err)
					}
				}
			})
		}
	}
}

func TestPythonLockUpdateDoesNotClaimRuntimeInstallation(t *testing.T) {
	repo := t.TempDir()
	writeRegistry(t, repo, `{"records":[{"ecosystem":"pip","package_name":"trimesh","version_range":"4.7.4","state":"approved","rationale":"Isolated mesh fixture","allowed_surfaces":["api"]}]}`)
	api := filepath.Join(repo, "scenarios", "demo", "api")
	owner := filepath.Join(api, "internal", "pydeps")
	if err := os.MkdirAll(owner, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(api, "requirements.txt"):    "-r internal/pydeps/requirements.lock\n",
		filepath.Join(owner, "requirements.in"):   "trimesh>=4\n",
		filepath.Join(owner, "requirements.lock"): "trimesh==4.7.3\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	installer := &recordingInstaller{}
	h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(repo, "scenarios") }, installer: installer})
	result, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{Scenario: "demo", Surface: "api", Ecosystem: "pip", PackageName: "trimesh", Version: "4.7.4", Apply: true}))
	if err != nil {
		t.Fatal(err)
	}
	if !installer.called || result.Msg.Blocked || !result.Msg.SourceUpdated || result.Msg.Installed {
		t.Fatalf("lock update was reported as runtime install: %+v", result.Msg)
	}
}

func TestHarnessInstallGovernanceBeforeEffects(t *testing.T) {
	for _, tc := range []struct{ state, version, surface, verdict string }{{"approved", "0.164.0", "host-tool", "approved"}, {"denied", "0.164.0", "host-tool", "denied"}, {"approved", "0.163.0", "host-tool", "out_of_range"}, {"approved", "0.164.0", "cli", "surface_not_allowed"}, {"unrecorded", "0.164.0", "host-tool", "unrecorded"}} {
		t.Run(tc.verdict, func(t *testing.T) {
			root := t.TempDir()
			record := `{"records":[]}`
			if tc.state != "unrecorded" {
				record = fmt.Sprintf(`{"records":[{"ecosystem":"npm","package_name":"@openai/codex","state":"%s","rationale":"Reviewed fixture.","version_range":"0.164.0","allowed_surfaces":["%s"]}]}`, tc.state, tc.surface)
			}
			writeRegistry(t, root, record)
			dir := filepath.Join(root, "resources", "codex")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "resources", "codex", "resource.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "resource.json"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			installer := &recordingInstaller{}
			h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(root, "scenarios") }, installer: installer})
			resp, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{Scenario: "codex", Surface: "host-tool", Ecosystem: "npm", PackageName: "@openai/codex", Version: tc.version, ExactVersion: true, Apply: true}))
			if err != nil {
				t.Fatal(err)
			}
			want := tc.verdict == "approved"
			if installer.called != want || resp.Msg.GetInstalled() != want || resp.Msg.GetBlocked() == want || resp.Msg.GetVerdict() != tc.verdict {
				t.Fatalf("unsafe governance outcome: called=%v resp=%v", installer.called, resp.Msg)
			}
		})
	}
}

func TestManagedServiceArtifactGovernanceStagesWithoutClaimingActivation(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		apply       bool
	}{{"preview", "approved", false}, {"stage", "approved", true}, {"refused", "denied", true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "resources", "cloudflared")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "resources", "cloudflared", "resource.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "resource.json"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			var manifest struct {
				ManagedService struct {
					Artifact struct {
						Version string `json:"version"`
					} `json:"artifact"`
				} `json:"managed_service"`
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
			version := manifest.ManagedService.Artifact.Version
			writeRegistry(t, root, fmt.Sprintf(`{"records":[{"ecosystem":"source","package_name":"cloudflared","state":"%s","rationale":"Reviewed fixture.","version_range":"%s","allowed_surfaces":["host-tool"]}]}`, tc.state, version))
			installer := &recordingInstaller{}
			h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(root, "scenarios") }, installer: installer})
			resp, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{Scenario: "cloudflared", Surface: "host-tool", Ecosystem: "source", PackageName: "cloudflared", Version: version, ExactVersion: true, Apply: tc.apply}))
			if err != nil {
				t.Fatal(err)
			}
			wantInstall := tc.state == "approved" && tc.apply
			if installer.called != wantInstall || resp.Msg.GetInstalled() != wantInstall || resp.Msg.GetBlocked() != (tc.state == "denied") {
				t.Fatalf("staging governance failed: called=%v resp=%v", installer.called, resp.Msg)
			}
			if tc.state == "approved" && !strings.Contains(resp.Msg.Message, "serving process unchanged") && !strings.Contains(resp.Msg.Message, "serving process remains unchanged") {
				t.Fatalf("artifact install overclaims activation: %v", resp.Msg)
			}
		})
	}
}

// admissionFixture builds a handler over a pnpm surface whose dependency is
// approved, with a planner the test controls.
func admissionFixture(t *testing.T, planner diskAdmissionPlanner) (*connectHandler, *testDiskJobBroker, *recordingInstaller) {
	t.Helper()
	repoRoot := t.TempDir()
	writeRegistry(t, repoRoot, `{"records":[{"ecosystem":"npm","package_name":"react-hook-form","version_range":">=7.0.0 <8.0.0","state":"approved","rationale":"Approved.","allowed_surfaces":["ui"]}]}`)
	uiDir := filepath.Join(repoRoot, "scenarios", "demo", "ui")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiDir, "pnpm-lock.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	broker := &testDiskJobBroker{}
	installer := &recordingInstaller{}
	return &connectHandler{
		scenariosDir: func() string { return filepath.Join(repoRoot, "scenarios") },
		installer:    installer, diskBroker: broker, diskPlanner: planner,
	}, broker, installer
}

func installRequest(apply bool) *connect.Request[governancev1.InstallDependencyRequest] {
	return connect.NewRequest(&governancev1.InstallDependencyRequest{
		Scenario: "demo", Surface: "ui", Ecosystem: "npm", PackageName: "react-hook-form", Version: "7.2.0", Apply: apply,
	})
}

func TestDryRunReturnsTheDiskAdmissionVerdictApplyWouldReturn(t *testing.T) {
	// The evidence case: a dry run said "approved" and --apply was then denied.
	refuse := func(context.Context, installgateway.Resolution) (installgateway.DiskAdmissionPlan, error) {
		return installgateway.DiskAdmissionPlan{Unsupported: "Go package \"gopkg.in/yaml.v3\" is not backed by an exact repository-local module"}, nil
	}
	h, broker, installer := admissionFixture(t, refuse)
	var verdicts [2]string
	for i, apply := range []bool{false, true} {
		resp, err := h.InstallDependency(context.Background(), installRequest(apply))
		if err != nil {
			t.Fatal(err)
		}
		msg := resp.Msg
		if !msg.GetBlocked() || msg.GetVerdict() != "disk_admission_denied" || !strings.Contains(msg.GetMessage(), "not backed by an exact repository-local module") || len(msg.GetNextSteps()) == 0 {
			t.Fatalf("apply=%t response = %v", apply, msg)
		}
		verdicts[i] = msg.GetVerdict()
	}
	if verdicts[0] != verdicts[1] || installer.called || len(broker.requests) != 0 {
		t.Fatalf("dry run and apply disagree or something ran: %v installer=%t reservations=%d", verdicts, installer.called, len(broker.requests))
	}
}

func TestDryRunWithoutBrokerIsBlockedLikeApply(t *testing.T) {
	h, _, _ := admissionFixture(t, func(context.Context, installgateway.Resolution) (installgateway.DiskAdmissionPlan, error) {
		return installgateway.DiskAdmissionPlan{}, nil
	})
	h.diskBroker = nil
	for _, apply := range []bool{false, true} {
		resp, err := h.InstallDependency(context.Background(), installRequest(apply))
		if err != nil {
			t.Fatal(err)
		}
		if resp.Msg.GetVerdict() != "disk_admission_denied" || !strings.Contains(strings.Join(resp.Msg.GetNextSteps(), " "), "capacity broker") {
			t.Fatalf("apply=%t without a broker = %v", apply, resp.Msg)
		}
	}
}

func TestDryRunPreviewsAdmissionWithoutReserving(t *testing.T) {
	var released bool
	h, broker, installer := admissionFixture(t, func(context.Context, installgateway.Resolution) (installgateway.DiskAdmissionPlan, error) {
		released = true
		return installgateway.DiskAdmissionPlan{
			Paths:     []installgateway.DiskPathRequirement{{Path: t.TempDir(), Role: "env", PeakBytes: 3 << 20}},
			CachePath: t.TempDir(), Manager: "pnpm", Notes: []string{"tarball dependency x: https://cdn.example/x-1.0.0.tgz, lock integrity sha512-ABC"},
		}, nil
	})
	resp, err := h.InstallDependency(context.Background(), installRequest(false))
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(resp.Msg.GetSecurityNotes(), "\n")
	if resp.Msg.GetBlocked() || !released || !strings.Contains(notes, "disk admission (preview): peak 3.0 MiB") || !strings.Contains(notes, "sha512-ABC") {
		t.Fatalf("preview = blocked:%t notes:\n%s", resp.Msg.GetBlocked(), notes)
	}
	if installer.called || len(broker.requests) != 0 {
		t.Fatalf("a dry run reserved or installed: installer=%t reservations=%d", installer.called, len(broker.requests))
	}
}

func TestGovernanceRefusalSkipsDiskPlanning(t *testing.T) {
	planned := false
	h, _, _ := admissionFixture(t, func(context.Context, installgateway.Resolution) (installgateway.DiskAdmissionPlan, error) {
		planned = true
		return installgateway.DiskAdmissionPlan{}, nil
	})
	request := installRequest(false)
	request.Msg.Version = "9.0.0" // outside the approved range
	resp, err := h.InstallDependency(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Msg.GetVerdict() != "out_of_range" || planned {
		t.Fatalf("verdict=%s planned=%t; a governance refusal must not run network planning", resp.Msg.GetVerdict(), planned)
	}
}

func TestUnrecordedRefusalOffersBothApprovalPaths(t *testing.T) {
	// approve-observed needs observed fleet usage, so a package new to the fleet
	// needs the plain approve verb; the refusal must name both.
	h, _, _ := admissionFixture(t, nil)
	request := installRequest(false)
	request.Msg.PackageName = "brand-new-package"
	resp, err := h.InstallDependency(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	steps := strings.Join(resp.Msg.GetNextSteps(), "\n")
	if resp.Msg.GetVerdict() != "unrecorded" || !strings.Contains(steps, "approve-observed npm/brand-new-package") || !strings.Contains(steps, "deps approved approve npm/brand-new-package --range") {
		t.Fatalf("unrecorded next steps = %q", steps)
	}
}

func TestInstallAcceptsEcosystemAliasesForGovernanceAndResolution(t *testing.T) {
	h, _, _ := admissionFixture(t, func(context.Context, installgateway.Resolution) (installgateway.DiskAdmissionPlan, error) {
		return installgateway.DiskAdmissionPlan{Paths: []installgateway.DiskPathRequirement{{Path: t.TempDir(), Role: "env", PeakBytes: 1}}, CachePath: t.TempDir()}, nil
	})
	request := installRequest(false)
	request.Msg.Ecosystem = "javascript"
	resp, err := h.InstallDependency(context.Background(), request)
	if err != nil {
		t.Fatalf("javascript alias: %v", err)
	}
	if resp.Msg.GetBlocked() || resp.Msg.GetPackageManager() != "pnpm" {
		t.Fatalf("javascript alias response = %v", resp.Msg)
	}
}

// A shared package is recorded once as file:../../../packages/x, the spelling a
// scenario UI uses. packages/file-viewer reaches its sibling as
// file:../react-component-library; both name the same package.
func TestInstallRecognisesASharedPackageDeclaredFromAnotherDepth(t *testing.T) {
	repoRoot := t.TempDir()
	writeRegistry(t, repoRoot, `{"records":[{"ecosystem":"npm","package_name":"@vrooli/react-component-library","version_range":"file:../../../packages/react-component-library","range_policy":"exact","state":"approved","rationale":"Shared package.","allowed_surfaces":["ui","tools/file-viewer"]}]}`)
	for _, dir := range []string{"packages/file-viewer", "packages/react-component-library", "scenarios/demo/ui"} {
		if err := os.MkdirAll(filepath.Join(repoRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "packages", "file-viewer", "pnpm-lock.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(repoRoot, "scenarios") }, installer: &recordingInstaller{}})
	for _, test := range []struct {
		name, version string
		blocked       bool
	}{
		{"the sibling spelling", "file:../react-component-library", false},
		{"another package", "file:../other", true},
	} {
		resp, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{
			Scenario: "demo", Surface: "tools/file-viewer", Ecosystem: "npm", PackageName: "@vrooli/react-component-library", Version: test.version,
		}))
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if resp.Msg.GetBlocked() != test.blocked {
			t.Errorf("%s: blocked=%t verdict=%s message=%s", test.name, resp.Msg.GetBlocked(), resp.Msg.GetVerdict(), resp.Msg.GetMessage())
		}
	}
}

func TestOverrideSelectorMustNameThePackageBeingGoverned(t *testing.T) {
	root := t.TempDir()
	writeRegistry(t, root, `{"records":[{"ecosystem":"npm","package_name":"brace-expansion","version_range":">=1.1.18","state":"approved","rationale":"fixture"}]}`)
	dir := filepath.Join(root, "scenarios", "demo", "ui")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"package.json": `{"name":"fixture"}`, "pnpm-lock.yaml": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	installer := &recordingInstaller{}
	h := withTestDiskAdmission(t, &connectHandler{scenariosDir: func() string { return filepath.Join(root, "scenarios") }, installer: installer})
	for selector, ok := range map[string]bool{"minimatch@3>brace-expansion": true, "brace-expansion@1": true, "minimatch@3>left-pad": false, "brace-expansion;x": false} {
		_, err := h.InstallDependency(context.Background(), connect.NewRequest(&governancev1.InstallDependencyRequest{
			Scenario: "demo", Surface: "ui", Ecosystem: "npm", PackageName: "brace-expansion", Version: "override:1.1.21", OverrideSelector: selector,
		}))
		if (err == nil) != ok {
			t.Errorf("selector %q: err = %v, want accepted=%v", selector, err, ok)
		}
	}
	if installer.called {
		t.Fatal("previews never install")
	}
}
