package validation

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"unit-health/internal/discovery"
)

// [REQ:UH-CORE-003]
func TestOwnUnitPolicyMatchesObservedVitestSurface(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	profile, _, present, findings := loadUnitPolicyProfile("unit-health", root, fixedNowStr)
	if len(findings) != 0 || !present {
		t.Fatalf("load own policy: present=%v findings=%v", present, findings)
	}
	inv := discovery.Inventory{RootPath: root, Surfaces: []discovery.Surface{{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vitest", RootPath: filepath.Join(root, "ui")}}}
	for _, role := range profile.RequiredRoles {
		if role.Role != "ui" {
			continue
		}
		if _, found := findRoleSurface(role, inv); !found {
			t.Fatal("own UI role rejects the observed native test framework")
		}
		inv.Surfaces[0].Framework = ""
		if _, found := findRoleSurface(role, inv); !found {
			t.Fatal("unknown framework metadata should not hide a surface identified by its path, kind, and language")
		}
		inv.Surfaces[0].Framework = "jest"
		if _, found := findRoleSurface(role, inv); found {
			t.Fatal("a different runner incorrectly satisfies the Vitest role")
		}
		return
	}
	t.Fatal("own policy is missing its required UI role")
}

func TestPolicyClassIsolationDoesNotRequireResourceProfile(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	// Path/kind/language roles must project the same policy as surface-ID roles.
	profile.RequiredRoles[0].Match.SurfaceID = ""
	class := profile.PolicyClasses["go_service"]
	class.RunnerProfile = ""
	class.TestKind = "local-integration"
	class.Hermetic = unitHermeticity{Network: "deny", Filesystem: "temporary_root", TemporaryRoot: true, RestoreEnvironment: true}
	profile.PolicyClasses["go_service"] = class
	writeUnitPolicyProfile(t, root, profile)
	workspaces := []Workspace{{ID: "api", TestKind: "unit"}}
	applyRunnerProfiles(discovery.Inventory{RootPath: root, Surfaces: []discovery.Surface{{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")}}}, workspaces)
	ws := workspaces[0]
	if ws.TestKind != "local-integration" || ws.Hermetic.Network != "deny" || ws.Hermetic.Filesystem != "temporary_root" || !ws.Hermetic.TemporaryRoot || !ws.Hermetic.RestoreEnvironment {
		t.Fatalf("class policy was silently discarded: %+v", ws)
	}
}

func TestPureProfileDefaultsRequestEnforcedIsolation(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	class := profile.PolicyClasses["go_service"]
	class.RunnerProfile, class.TestKind, class.Hermetic = "", "pure", unitHermeticity{}
	profile.PolicyClasses["go_service"] = class
	writeUnitPolicyProfile(t, root, profile)
	workspaces := []Workspace{{ID: "api"}}
	applyRunnerProfiles(discovery.Inventory{RootPath: root, Surfaces: []discovery.Surface{{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")}}}, workspaces)
	policy := workspaces[0].Hermetic
	if policy.Network != "deny" || policy.Filesystem != "workspace_readonly" || !policy.TemporaryRoot || !policy.RestoreEnvironment {
		t.Fatalf("pure profile did not request enforced isolation: %+v", policy)
	}
}

func TestIsolationProfilesRejectDowngradeAndRouteLiveWork(t *testing.T) {
	for _, tc := range []struct {
		name, kind, network, filesystem string
		runnable                        bool
	}{
		{"pure downgrade", "pure", "allow", "workspace", false},
		{"domain downgrade", "domain", "allow_declared", "workspace_readonly", false},
		{"explicit integration", "local-integration", "allow", "temporary_root", true},
		{"live requires leased owner", "live-system", "allow", "workspace", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			apiRoot := filepath.Join(root, "api")
			writeFile(t, filepath.Join(apiRoot, "go.mod"), "module isolation.test\n\ngo 1.25\n")
			profile := reactViteUnitPolicyProfile()
			class := profile.PolicyClasses["go_service"]
			class.TestKind, class.Hermetic.Network, class.Hermetic.Filesystem = tc.kind, tc.network, tc.filesystem
			profile.PolicyClasses["go_service"] = class
			writeUnitPolicyProfile(t, root, profile)
			inv := discovery.Inventory{Scenario: "demo", TargetKind: "scenario", RootPath: root, Surfaces: []discovery.Surface{{ID: "api", Kind: "api", Language: "go", RootPath: apiRoot, Status: "known"}}}
			_, _, plan, findings := buildPlan("demo", inv, inv, fixedNowStr)
			if (len(plan.Commands) > 0) != tc.runnable {
				t.Fatalf("incorrect execution boundary: %+v %+v", plan, findings)
			}
			if tc.kind == "live-system" {
				finding, ok := findingByCode(findings, codeUnitTestKindOutOfScope)
				if !ok || !strings.Contains(finding.Remediation, "leased test-storage") {
					t.Fatalf("missing routed storage handoff: %+v", findings)
				}
			}
		})
	}
}

func TestResolveUnitPolicyProfileValidReactViteShape(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vitest", RootPath: filepath.Join(root, "ui")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if len(findings) != 0 {
		t.Fatalf("expected valid profile to be clean, got %v", codes(findings))
	}
}

func TestResolveUnitPolicyProfileAcceptsCodeFactsVitestFramework(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vitest", RootPath: filepath.Join(root, "ui")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitRequiredRoleMissing); ok {
		t.Fatalf("vitest should satisfy the React UI policy role, got %+v", findings)
	}
}

func TestResolveUnitPolicyProfileMissingRequiredRole(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vite", RootPath: filepath.Join(root, "ui")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	var uiFinding Finding
	for _, finding := range findings {
		if finding.ID == codeUnitRequiredRoleMissing+"-ui" {
			uiFinding = finding
			break
		}
	}
	if uiFinding.ID == "" {
		t.Fatalf("expected UNIT_REQUIRED_ROLE_MISSING, got %v", codes(findings))
	}
	if !strings.Contains(uiFinding.Message, "No observed surface satisfies") || !strings.Contains(uiFinding.Evidence, "framework=vitest") {
		t.Fatalf("role finding should identify the unsatisfied policy criteria without claiming the product surface is absent: %+v", uiFinding)
	}
	if !strings.Contains(uiFinding.Evidence, "adapter=react-vitest@1.0.0") || !strings.Contains(uiFinding.Evidence, "required_scripts=test,test:coverage") || !strings.Contains(uiFinding.Remediation, "scripts listed in the evidence") {
		t.Fatalf("role finding should direct an existing surface toward its missing test setup: %+v", uiFinding)
	}
}

func TestResolveUnitPolicyProfileWeakenedCoverage(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	ui := profile.PolicyClasses["react_vite_ui"]
	ui.Coverage.MinimumPercent = 70
	profile.PolicyClasses["react_vite_ui"] = ui
	writeUnitPolicyProfile(t, root, profile)
	inv := discovery.Inventory{Scenario: "demo", RootPath: root}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitPolicyWeakened); !ok {
		t.Fatalf("expected UNIT_POLICY_WEAKENED, got %v", codes(findings))
	}
}

func TestResolveUnitPolicyProfileInvalidWaiver(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	profile.Customization.Waivers = []unitPolicyWaiver{{Finding: codeUnitPolicyWeakened, Reason: "temporary"}}
	writeUnitPolicyProfile(t, root, profile)
	inv := discovery.Inventory{Scenario: "demo", RootPath: root}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitWaiverInvalid); !ok {
		t.Fatalf("expected UNIT_POLICY_WAIVER_INVALID, got %v", codes(findings))
	}
}

func TestResolveUnitPolicyProfileExpiredWaiver(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	profile.Customization.Waivers = []unitPolicyWaiver{{
		Finding:   codeUnitPolicyWeakened,
		Reason:    "temporary policy exception while migrating generated tests",
		Owner:     "unit-health",
		ExpiresAt: "2026-06-01",
		Evidence:  "rec-123",
	}}
	writeUnitPolicyProfile(t, root, profile)
	inv := discovery.Inventory{Scenario: "demo", RootPath: root}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	f, ok := findingByCode(findings, codeUnitWaiverInvalid)
	if !ok {
		t.Fatalf("expected UNIT_POLICY_WAIVER_INVALID, got %v", codes(findings))
	}
	if !strings.Contains(f.Evidence, "expired") {
		t.Fatalf("expected expired waiver evidence, got %+v", f)
	}
}

func TestResolveUnitPolicyProfileValidWaiver(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	profile.Customization.Waivers = []unitPolicyWaiver{{
		Finding:   codeUnitPolicyWeakened,
		Reason:    "temporary policy exception while generated scenarios migrate",
		Owner:     "unit-health",
		ExpiresAt: "2026-07-01T00:00:00Z",
		Evidence:  "rec-123",
	}}
	writeUnitPolicyProfile(t, root, profile)
	inv := discovery.Inventory{Scenario: "demo", RootPath: root}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitWaiverInvalid); ok {
		t.Fatalf("valid waiver should be clean, got %+v", findings)
	}
}

func TestResolveUnitPolicyProfileValidWaiverSuppressesMatchingFinding(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	ui := profile.PolicyClasses["react_vite_ui"]
	ui.Coverage.MinimumPercent = 70
	profile.PolicyClasses["react_vite_ui"] = ui
	profile.Customization.Waivers = []unitPolicyWaiver{{
		Finding:   codeUnitPolicyWeakened,
		Reason:    "temporary policy exception while generated tests migrate",
		Owner:     "unit-health",
		ExpiresAt: "2026-07-01T00:00:00Z",
		Evidence:  "rec-123",
	}}
	writeUnitPolicyProfile(t, root, profile)

	findings := resolveUnitPolicyFindings("demo", discovery.Inventory{Scenario: "demo", RootPath: root}, fixedNowStr)
	weakened, ok := findingByCode(findings, codeUnitPolicyWeakened)
	if !ok || !weakened.Suppressed {
		t.Fatalf("valid waiver should mark matching finding suppressed, got %+v", findings)
	}
}

func TestResolveUnitPolicyProfileExpiredWaiverDoesNotSuppress(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	ui := profile.PolicyClasses["react_vite_ui"]
	ui.Coverage.MinimumPercent = 70
	profile.PolicyClasses["react_vite_ui"] = ui
	profile.Customization.Waivers = []unitPolicyWaiver{{
		Finding:   codeUnitPolicyWeakened,
		Reason:    "temporary policy exception",
		Owner:     "unit-health",
		ExpiresAt: "2026-06-01T00:00:00Z",
		Evidence:  "rec-123",
	}}
	writeUnitPolicyProfile(t, root, profile)

	findings := resolveUnitPolicyFindings("demo", discovery.Inventory{Scenario: "demo", RootPath: root}, fixedNowStr)
	weakened, ok := findingByCode(findings, codeUnitPolicyWeakened)
	if !ok || weakened.Suppressed {
		t.Fatalf("expired waiver must not suppress matching finding, got %+v", findings)
	}
	if _, ok := findingByCode(findings, codeUnitWaiverInvalid); !ok {
		t.Fatalf("expired waiver must emit %s, got %+v", codeUnitWaiverInvalid, findings)
	}
}

func TestResolveUnitPolicyProfileMalformedWaiverDoesNotSuppress(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	ui := profile.PolicyClasses["react_vite_ui"]
	ui.Coverage.MinimumPercent = 70
	profile.PolicyClasses["react_vite_ui"] = ui
	profile.Customization.Waivers = []unitPolicyWaiver{{Finding: codeUnitPolicyWeakened, Reason: "temporary"}}
	writeUnitPolicyProfile(t, root, profile)

	findings := resolveUnitPolicyFindings("demo", discovery.Inventory{Scenario: "demo", RootPath: root}, fixedNowStr)
	weakened, ok := findingByCode(findings, codeUnitPolicyWeakened)
	if !ok || weakened.Suppressed {
		t.Fatalf("malformed waiver must not suppress matching finding, got %+v", findings)
	}
	if _, ok := findingByCode(findings, codeUnitWaiverInvalid); !ok {
		t.Fatalf("malformed waiver must emit %s, got %+v", codeUnitWaiverInvalid, findings)
	}
}

func TestResolveUnitPolicyProfileUnknownWaiverFinding(t *testing.T) {
	root := t.TempDir()
	profile := reactViteUnitPolicyProfile()
	profile.Customization.Waivers = []unitPolicyWaiver{{
		Finding:  "NOT_A_FINDING",
		Reason:   "temporary policy exception",
		Owner:    "unit-health",
		Revisit:  "after generated scenarios migrate",
		Evidence: "rec-123",
	}}
	writeUnitPolicyProfile(t, root, profile)
	inv := discovery.Inventory{Scenario: "demo", RootPath: root}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	f, ok := findingByCode(findings, codeUnitWaiverInvalid)
	if !ok {
		t.Fatalf("expected UNIT_POLICY_WAIVER_INVALID, got %v", codes(findings))
	}
	if !strings.Contains(f.Evidence, "unknown finding") {
		t.Fatalf("expected unknown finding evidence, got %+v", f)
	}
}

func TestResolveUnitPolicyProfileUngovernedUnsupportedSurface(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vite", RootPath: filepath.Join(root, "ui")},
			{ID: "native", Kind: "worker", Language: "rust", RootPath: filepath.Join(root, "native")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitSurfaceUngoverned); !ok {
		t.Fatalf("expected UNIT_SURFACE_UNGOVERNED, got %v", codes(findings))
	}
}

func TestResolveUnitPolicyProfileAvoidsDuplicateRoleFindingForUnsupportedFramework(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "javascript", Framework: "react-scripts", RootPath: filepath.Join(root, "ui")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitRequiredRoleMissing); ok {
		t.Fatalf("unsupported observed UI should not also be described as a missing surface role: %+v", findings)
	}
	ungoverned, ok := findingByCode(findings, codeUnitSurfaceUngoverned)
	if !ok || ungoverned.SurfaceID != "ui" {
		t.Fatalf("expected the specific ungoverned UI finding to remain actionable, got %+v", findings)
	}
}

func TestResolveUnitPolicyProfileIgnoresMissingSurface(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vite", RootPath: filepath.Join(root, "ui")},
			{ID: "runtime", Kind: "runtime", Language: "unknown", RootPath: filepath.Join(root, "runtime"), Status: "missing"},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitSurfaceUngoverned); ok {
		t.Fatalf("missing surfaces must not require a unit policy role, got %+v", findings)
	}

	_, workspaces, _, findings := buildPlan("demo", inv, inv, fixedNowStr)
	if len(workspaces) != 3 {
		t.Fatalf("missing surfaces must not become workspaces, got %+v", workspaces)
	}
	if _, ok := findingByCode(findings, codeUnsupportedParseUnit); ok {
		t.Fatalf("missing surfaces must not produce unsupported-workspace findings, got %+v", findings)
	}
}

func TestResolveUnitPolicyProfileAddedPythonSurfaceUsesUnitHealthDefault(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vite", RootPath: filepath.Join(root, "ui")},
			{ID: "worker", Kind: "worker", Language: "python", RootPath: filepath.Join(root, "worker")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	if _, ok := findingByCode(findings, codeUnitSurfaceUngoverned); ok {
		t.Fatalf("python surfaces should use the Unit Health default instead of becoming ungoverned, got %+v", findings)
	}
}

func TestResolveUnitPolicyProfileJestUIDoesNotSatisfyReactViteRole(t *testing.T) {
	root := t.TempDir()
	writeUnitPolicyProfile(t, root, reactViteUnitPolicyProfile())
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "jest", RootPath: filepath.Join(root, "ui")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	f, ok := findingByCode(findings, codeUnitRequiredRoleMissing)
	if !ok {
		t.Fatalf("expected UNIT_REQUIRED_ROLE_MISSING for the React/Vite UI role, got %v", codes(findings))
	}
	if !strings.Contains(f.Evidence, "role=ui") {
		t.Fatalf("expected UI role evidence, got %+v", f)
	}
}

func TestResolveUnitPolicyProfileMissingPolicyProfileIsInvalid(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".vrooli", "testing.json"), `{
  "version": "2.0.0",
  "unit": {}
}`)
	inv := discovery.Inventory{
		Scenario: "demo",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vite", RootPath: filepath.Join(root, "ui")},
		},
	}

	findings := resolveUnitPolicyFindings("demo", inv, fixedNowStr)
	f, ok := findingByCode(findings, codeUnitPolicyInvalid)
	if !ok {
		t.Fatalf("expected UNIT_POLICY_PROFILE_INVALID, got %v", codes(findings))
	}
	if !strings.Contains(f.Observed, "missing unit.policy_profile") {
		t.Fatalf("expected missing profile evidence, got %+v", f)
	}
}

func TestResolveUnitPolicyProfileReactViteTemplateClean(t *testing.T) {
	repoRoot := findRepoRoot(t)
	root := filepath.Join(repoRoot, "templates", "scenarios", "react-vite")
	inv := discovery.Inventory{
		Scenario: "react-vite",
		RootPath: root,
		Surfaces: []discovery.Surface{
			{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api")},
			{ID: "cli", Kind: "cli", Language: "go", RootPath: filepath.Join(root, "cli")},
			{ID: "ui", Kind: "ui", Language: "typescript", Framework: "vitest", RootPath: filepath.Join(root, "ui")},
		},
	}

	findings := resolveUnitPolicyFindings("react-vite", inv, fixedNowStr)
	if len(findings) != 0 {
		t.Fatalf("react-vite template policy profile should be clean, got %+v", findings)
	}
}

func writeUnitPolicyProfile(t *testing.T, root string, profile unitPolicyProfile) {
	t.Helper()
	doc := unitPolicyDocument{}
	doc.Unit.PolicyProfile = profile
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal unit policy profile: %v", err)
	}
	writeFile(t, filepath.Join(root, ".vrooli", "testing.json"), string(raw))
}

func reactViteUnitPolicyProfile() unitPolicyProfile {
	return unitPolicyProfile{
		Version: "2.0.0",
		Template: unitPolicyTemplate{
			ID:            "react-vite",
			ScenarioClass: "react-vite",
		},
		RequiredRoles: []unitPolicyRequiredRole{
			{
				Role:        "api",
				PolicyClass: "go_service",
				Match:       unitPolicyMatch{SurfaceID: "api", Kind: "api", Path: "api", Language: "go"},
			},
			{
				Role:        "cli",
				PolicyClass: "go_cli",
				Match:       unitPolicyMatch{SurfaceID: "cli", Kind: "cli", Path: "cli", Language: "go"},
			},
			{
				Role:        "ui",
				PolicyClass: "react_vite_ui",
				Match:       unitPolicyMatch{SurfaceID: "ui", Kind: "ui", Path: "ui", Language: "typescript", Framework: "vitest"},
			},
		},
		PolicyClasses: map[string]unitPolicyClass{
			"go_service": {
				Language:       "go",
				Framework:      "go test",
				PackageManager: "go",
				Adapter:        unitAdapterRef{ID: "go", Version: "1.0.0"}, RunnerProfile: "default", TestKind: "unit",
				Hermetic:   unitHermeticity{Network: "allow", Filesystem: "workspace", RestoreEnvironment: true},
				Coverage:   unitCoveragePolicy{MinimumPercent: 75, Mode: "total"},
				TestUtils:  unitTestUtilsPolicy{RequiredRoots: []string{"api/internal/testutil"}, ProductionImportBan: true},
				Projection: unitProjectionPolicy{RequiredFiles: []string{"api/internal/testutil/no_prod_import_test.go"}},
			},
			"go_cli": {
				Language:       "go",
				Framework:      "go test",
				PackageManager: "go",
				Adapter:        unitAdapterRef{ID: "go", Version: "1.0.0"}, RunnerProfile: "default", TestKind: "unit",
				Hermetic:   unitHermeticity{Network: "allow", Filesystem: "workspace", RestoreEnvironment: true},
				Coverage:   unitCoveragePolicy{MinimumPercent: 75, Mode: "total"},
				TestUtils:  unitTestUtilsPolicy{RequiredRoots: []string{"cli/internal/testutil"}, ProductionImportBan: true},
				Projection: unitProjectionPolicy{RequiredFiles: []string{"cli/app_test.go", "cli/internal/testutil/no_prod_import_test.go"}},
			},
			"react_vite_ui": {
				Language:       "typescript",
				Framework:      "vitest",
				PackageManager: "pnpm",
				Adapter:        unitAdapterRef{ID: "react-vitest", Version: "1.0.0"}, RunnerProfile: "default", TestKind: "unit",
				Hermetic: unitHermeticity{Network: "allow", Filesystem: "workspace", RestoreEnvironment: true},
				Coverage: unitCoveragePolicy{
					MinimumPercent: 85,
					Mode:           "both",
					Provider:       "v8",
					Reporters:      []string{"text", "json-summary", "json"},
				},
				TestUtils: unitTestUtilsPolicy{
					RequiredRoots:         []string{"ui/src/test-utils"},
					ProductionImportBan:   true,
					CanonicalRenderHelper: "ui/src/test-utils/renderWithProviders.tsx",
				},
				Projection: unitProjectionPolicy{
					RequiredFiles:   []string{"ui/vite.config.ts", "ui/src/test-setup.ts", "ui/src/test-utils/renderWithProviders.tsx"},
					RequiredScripts: []string{"test", "test:coverage"},
					Settings: map[string]json.RawMessage{
						"environment":       json.RawMessage(`"jsdom"`),
						"setup_files":       json.RawMessage(`["./src/test-setup.ts"]`),
						"coverage_provider": json.RawMessage(`"v8"`),
					},
				},
			},
		},
		RunnerProfiles: map[string]unitRunnerProfile{"default": {CPUWeight: 1, MaxWorkers: 1, TimeoutSeconds: 600, NoOutputTimeoutSeconds: 60, Sharding: "none", Network: "allow", Filesystem: "workspace"}},
		Customization:  unitPolicyCustomization{Mode: "monotonic", Waivers: []unitPolicyWaiver{}},
	}
}
