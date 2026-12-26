package orchestration

import (
	"context"
	"strings"
	"testing"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	"agent-manager/internal/rolepolicy"

	"github.com/google/uuid"
)

func TestResolveBrowserSessionProfileModePersistsCanonicalMode(t *testing.T) {
	for _, tc := range []struct {
		mode browsercapability.Mode
		want browsercapability.SessionProfileMode
	}{
		{browsercapability.ModeManaged, browsercapability.SessionProfileFresh},
		{browsercapability.ModeInstalled, browsercapability.SessionProfileIsolated},
		{browsercapability.ModeAttached, browsercapability.SessionProfileUserAttached},
		{browsercapability.ModeRemote, browsercapability.SessionProfileRemote},
	} {
		capability := browsercapability.Capability{Mode: tc.mode}
		if err := resolveBrowserSessionProfileMode(&capability); err != nil {
			t.Errorf("mode %q: %v", tc.mode, err)
		} else if capability.Permissions.ProfileMode != tc.want {
			t.Errorf("mode %q persisted profile mode %q, want %q", tc.mode, capability.Permissions.ProfileMode, tc.want)
		}
	}
	conflict := browsercapability.Capability{
		Mode:        browsercapability.ModeInstalled,
		Permissions: browsercapability.PermissionProfileSpec{ProfileMode: browsercapability.SessionProfileFresh},
	}
	if err := resolveBrowserSessionProfileMode(&conflict); err == nil || !strings.Contains(err.Error(), "must match") {
		t.Fatalf("caller-selected profile mode conflicting with backend accepted: %v", err)
	}
	unknown := browsercapability.Capability{Mode: "unknown"}
	if err := resolveBrowserSessionProfileMode(&unknown); err == nil {
		t.Fatal("unknown browser backend produced a session profile mode")
	}
}

func TestResolveRunConfigRejectsBrowserCapabilityWithoutPolicyResolvedBrowserRole(t *testing.T) {
	f := newModeFixture(t, nil)
	role := "code.default"
	requested := browsercapability.Capability{
		Enabled:      true,
		GrantReceipt: "caller-chosen-value-must-not-survive",
		Candidates:   []browsercapability.Candidate{{Harness: "codex", ResourceRole: "browser.session"}},
		Mode:         browsercapability.ModeManaged,
		Permissions:  browsercapability.PermissionProfileSpec{ProfileID: "profile-browser-observe", Level: browsercapability.ProfileObserve, AllowedOrigins: []string{"https://example.test"}},
		Budget:       browsercapability.Budget{SessionMinutes: 5, Actions: 20, Bytes: 100_000},
	}
	if _, _, err := f.o.resolveRunConfig(context.Background(), CreateRunRequest{RoleRef: &role, BrowserCapability: &requested}); err == nil || !strings.Contains(err.Error(), "no eligible browser capability candidate") {
		t.Fatalf("role with only code.default must not confer browser authority: %v", err)
	}
	requested.Candidates = nil
	if _, _, err := f.o.resolveRunConfig(context.Background(), CreateRunRequest{RoleRef: &role, BrowserCapability: &requested}); err == nil {
		t.Fatal("omitted candidates must not infer browser access from an ordinary execution role")
	}
}

func TestResolveRunConfigBindsBrowserGrantToExplicitRoleProfileBudgetAndModelCandidate(t *testing.T) {
	f := newModeFixture(t, nil)
	role := "browser.agent"
	requested := browsercapability.Capability{
		Enabled: true, GrantReceipt: "caller-chosen-value-must-not-survive",
		Candidates:  []browsercapability.Candidate{{Harness: "codex", ResourceRole: browsercapability.ResourceRoleSession}},
		Mode:        browsercapability.ModeManaged,
		Permissions: browsercapability.PermissionProfileSpec{ProfileID: "profile-browser-act", Level: browsercapability.ProfileAct, AllowedOrigins: []string{"https://example.test"}},
		Budget:      browsercapability.Budget{SessionMinutes: 7, Actions: 80, Bytes: 200_000, InferenceTokens: 4096},
	}
	cfg, _, err := f.o.resolveRunConfig(context.Background(), CreateRunRequest{RoleRef: &role, BrowserCapability: &requested})
	if err != nil {
		t.Fatalf("explicit browser role failed to resolve: %v", err)
	}
	capability := cfg.Features.BrowserCapability
	if capability == nil || !capability.Enabled || capability.GrantReceipt == "" || capability.GrantReceipt == requested.GrantReceipt {
		t.Fatalf("run-scoped grant was not minted from resolved capability: %+v", capability)
	}
	if capability.Permissions.ProfileID != "profile-browser-act" || capability.Permissions.ProfileMode != browsercapability.SessionProfileFresh || capability.Budget.SessionMinutes != 7 || capability.Budget.Actions != 80 || capability.Budget.Bytes != 200_000 || capability.Budget.InferenceTokens != 4096 {
		t.Fatalf("saved browser permission profile or budget changed: %+v", capability)
	}
	if cfg.PolicySnapshot == nil || cfg.PolicySnapshot.RoleRef != "browser.agent" || len(cfg.PolicySnapshot.Candidates) != 1 || cfg.PolicySnapshot.Candidates[0].ResourceRole != "code.default" {
		t.Fatalf("browser capability must not become the selected model candidate: %+v", cfg.PolicySnapshot)
	}
	if len(cfg.PolicySnapshot.BrowserCandidates) != 1 || !cfg.PolicySnapshot.BrowserCandidates[0].Available || cfg.PolicySnapshot.BrowserCandidates[0].ResourceRole != browsercapability.ResourceRoleSession {
		t.Fatalf("browser candidate was not separately persisted: %+v", cfg.PolicySnapshot.BrowserCandidates)
	}
}

func shippingBrowserPolicy(t *testing.T) *rolepolicy.State {
	t.Helper()
	state, err := rolepolicy.NewState("../../../config/role-policy-catalog.json", rolepolicy.Requirement{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestManagedBrowserDefault(t *testing.T) {
	f := newModeFixture(t, nil)
	f.o.rolePolicy = shippingBrowserPolicy(t)
	role := "code.default"
	disabled := false
	none := domain.NetworkAccessNone
	local := domain.NetworkAccessLocalhost
	for _, req := range []CreateRunRequest{{}, {EnableBrowser: &disabled}, {NetworkAccess: &none}, {NetworkAccess: &local}, {SandboxConfig: &domain.SandboxConfig{NetworkMode: local}}} {
		req.RoleRef = &role
		cfg, _, err := f.o.resolveRunConfig(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		c := cfg.Features.BrowserCapability
		if req.EnableBrowser != nil || req.NetworkAccess != nil || req.SandboxConfig != nil {
			if c != nil {
				t.Fatal("restricted run received browser capability")
			}
			continue
		}
		if c == nil || !c.SelectedTabBrowser || !c.Permissions.View || !c.Permissions.Control || c.Mode != browsercapability.ModeManaged || c.Permissions.ProfileMode != browsercapability.SessionProfileFresh || c.Permissions.AllowHistory || c.GrantReceipt == "" || len(c.Permissions.CredentialRefs) != 0 {
			t.Fatalf("unexpected default %+v", c)
		}
	}
	cfg, _, err := f.o.resolveRunConfig(context.Background(), CreateRunRequest{RoleRef: &role})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Features.BrowserCapability = nil
	f.o.applyManagedBrowser(cfg, CreateRunRequest{}, &domain.AgentProfile{NetworkAccess: local})
	if cfg.Features.BrowserCapability != nil {
		t.Fatal("localhost profile received browser")
	}
	resumed, _, err := f.o.resolveRunConfig(context.Background(), CreateRunRequest{RoleRef: &role, NetworkAccess: &local, BrowserCapability: managedBrowser(domain.RunnerTypeCodex), recoveringManagedBrowser: true})
	if err != nil || resumed.Features.BrowserCapability == nil {
		t.Fatalf("resume lost managed browser: %v", err)
	}
	escalated := managedBrowser(domain.RunnerTypeCodex)
	escalated.SelectedTabBrowser = true
	if _, _, err := f.o.resolveRunConfig(context.Background(), CreateRunRequest{RoleRef: &role, BrowserCapability: escalated}); err == nil {
		t.Fatal("request supplied a role-owned selected-tab grant")
	}
	escalated.SelectedTabBrowser = false
	escalated.Permissions.AllowHistory = true
	if _, _, err := f.o.resolveRunConfig(context.Background(), CreateRunRequest{RoleRef: &role, BrowserCapability: escalated}); err == nil {
		t.Fatal("ordinary role granted personal history")
	}
}

func TestShippingBrowserRolesGiveOrdinaryRunsOneFreshCandidate(t *testing.T) {
	f := newModeFixture(t, nil)
	f.o.rolePolicy = shippingBrowserPolicy(t)
	parent := uuid.New()
	empty := " "
	for _, req := range []CreateRunRequest{{ParentRunID: &parent}, {RoleRef: &empty}} {
		if _, _, err := f.o.resolveRunConfig(context.Background(), req); err == nil {
			t.Fatal("child or blank role silently inherited the catalog default")
		}
	}
	for _, tc := range []struct{ name, role, want string }{
		{"catalog default", "", "code.default"},
		{"explicit default", "code.default", "code.default"},
		{"browser task", "browser.agent", "browser.agent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := CreateRunRequest{}
			if tc.role != "" {
				req.RoleRef = &tc.role
			}
			cfg, profile, err := f.o.resolveRunConfig(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.RoleRef != tc.want {
				t.Fatalf("role = %q, want %q", cfg.RoleRef, tc.want)
			}
			if profile != nil || cfg.NetworkAccess != domain.NetworkAccessLocalhost || cfg.PolicySnapshot == nil || len(cfg.PolicySnapshot.BrowserCandidates) != 1 {
				t.Fatal("expected local runner, no profile and one browser candidate")
			}
			c := cfg.Features.BrowserCapability
			if c == nil || !c.Enabled || c.Mode != browsercapability.ModeManaged || c.Permissions.ProfileMode != browsercapability.SessionProfileFresh ||
				c.Permissions.Level != browsercapability.ProfileAct || c.GrantReceipt == "" || len(c.Candidates) != 1 {
				t.Fatal("expected a fresh isolated browser with a bounded grant")
			}
		})
	}
}
