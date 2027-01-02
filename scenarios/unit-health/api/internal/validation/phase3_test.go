package validation

import (
	"path/filepath"
	"strings"
	"testing"
)

// --- B2: seam bypass-vs-absent matrix -----------------------------------

func goModForSeam(t *testing.T, root string) {
	t.Helper()
	writeFile(t, filepath.Join(root, "go.mod"), "module demo\n\ngo 1.25\n")
	writeFile(t, filepath.Join(root, "svc_test.go"), "package demo\n\nimport \"testing\"\n\nfunc TestN(t *testing.T) { N() }\n")
}

func TestSeamBypassWithDeclaredSeamIsNotFlagged(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	// Production bypasses time.Now() BUT the workspace declares a clock seam.
	writeFile(t, filepath.Join(root, "svc.go"), "package demo\n\nimport \"time\"\n\nfunc N() time.Time { return time.Now() }\n")
	writeFile(t, filepath.Join(root, "clock", "clock.go"), "package clock\n\nimport \"time\"\n\ntype Clock = TimeSource\n\ntype TimeSource interface { Now() time.Time }\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if _, ok := findingByCode(findings, codeMissingInjectableSeam); ok {
		t.Errorf("a declared clock seam should suppress MISSING_INJECTABLE_SEAM, got %v", codes(findings))
	}
}

func TestFunctionFieldSeamSuppressesAmbientClockFinding(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	// A function-valued dependency is a seam even when it is not declared as
	// an interface or placed in a package named clock.
	writeFile(t, filepath.Join(root, "svc.go"), "package demo\n\nimport \"time\"\n\ntype Service struct { Now func() time.Time }\n\nfunc (s Service) N() time.Time { return time.Now() }\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if _, ok := findingByCode(findings, codeMissingInjectableSeam); ok {
		t.Errorf("function-valued Now seam should suppress MISSING_INJECTABLE_SEAM, got %v", codes(findings))
	}
}

func TestSeamBypassInCommentIsNotFlagged(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	// time.Now() appears only in a comment and a string — AST must ignore both.
	writeFile(t, filepath.Join(root, "svc.go"), "package demo\n\n// N does not call time.Now() directly.\nfunc N() string { return \"time.Now()\" }\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if _, ok := findingByCode(findings, codeMissingInjectableSeam); ok {
		t.Errorf("ambient name in a comment/string must not fire the seam finding, got %v", codes(findings))
	}
}

func TestSeamBypassNoSeamIsFlagged(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	writeFile(t, filepath.Join(root, "svc.go"), "package demo\n\nimport \"os\"\n\nfunc N() string { return os.Getenv(\"X\") }\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if _, ok := findingByCode(findings, codeMissingInjectableSeam); !ok {
		t.Errorf("os.Getenv with no env seam should fire MISSING_INJECTABLE_SEAM, got %v", codes(findings))
	}
}

func TestPassingAmbientFunctionAsDependencyIsNotFlagged(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	writeFile(t, filepath.Join(root, "config.go"), "package fixture\n\nimport \"os\"\n\nfunc consumeEnv(read func(string) string) {}\nfunc Configure() { consumeEnv(os.Getenv) }\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if f, found := findingByCode(findings, codeMissingInjectableSeam); found {
		t.Fatalf("passing os.Getenv as an injected function is not a direct ambient call: %+v", f)
	}
}

func TestScopedEnvFunctionFallbackIsNotFlagged(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	writeFile(t, filepath.Join(root, "service.go"), "package fixture\n\nimport \"os\"\n\nfunc targetLocalSessionHeader(getenv func(string) string) string {\n\tif getenv == nil {\n\t\tgetenv = os.Getenv\n\t}\n\treturn getenv(\"TOKEN\")\n}\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if f, found := findingByCode(findings, codeMissingInjectableSeam); found {
		t.Fatalf("scoped env function with ambient fallback is injectable: %+v", f)
	}
}

func TestAmbientCallsInsideTestingTBHelperAreNotProductionSeamFindings(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	writeFile(t, filepath.Join(root, "test_helpers.go"), "package fixture\n\nimport (\"os\"; \"testing\")\n\nfunc setupTestDatabase(t *testing.T) {\n\tt.Helper()\n\t_ = os.Getenv(\"DATABASE_URL\")\n}\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if f, found := findingByCode(findings, codeMissingInjectableSeam); found {
		t.Fatalf("testing.T helper input is not runtime production behavior: %+v", f)
	}
}

func TestSeamBypassFindingPointsToAmbientCallSite(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	callSite := filepath.Join("internal", "owner", "service.go")
	writeFile(t, filepath.Join(root, callSite), "package owner\n\nimport \"os\"\n\nfunc Target() string { return os.Getenv(\"TARGET\") }\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	f, ok := findingByCode(findings, codeMissingInjectableSeam)
	if !ok {
		t.Fatalf("expected MISSING_INJECTABLE_SEAM, got %v", codes(findings))
	}
	if f.FilePath != filepath.Join(root, callSite) {
		t.Errorf("finding file = %q, want call-site file %q", f.FilePath, filepath.Join(root, callSite))
	}
	if !strings.Contains(f.Evidence, "internal/owner/service.go:5 os.Getenv") {
		t.Errorf("finding evidence must identify the precise ambient call, got %q", f.Evidence)
	}
}

func TestAPIWebhookDirectClockCallProducesActionableFinding(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	writeFile(t, filepath.Join(root, "api", "webhooks.go"), "package webhooks\n\nimport \"time\"\n\nfunc retryDeadline() time.Time { return time.Now().Add(time.Minute) }\n")

	findings := analyzeArchitecture("api-library", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	f, ok := findingByCode(findings, codeMissingInjectableSeam)
	if !ok {
		t.Fatalf("expected direct webhook clock to remain actionable, got %v", codes(findings))
	}
	if f.FilePath != filepath.Join(root, "api", "webhooks.go") || !strings.Contains(f.Evidence, "api/webhooks.go:5 time.Now") {
		t.Errorf("finding must identify the direct webhook clock call, got %+v", f)
	}
}

func TestSeamBypassInMainIsNotFlagged(t *testing.T) {
	root := t.TempDir()
	goModForSeam(t, root)
	// The composition root may read config directly.
	writeFile(t, filepath.Join(root, "main.go"), "package demo\n\nimport \"os\"\n\nfunc main() { _ = os.Getenv(\"PORT\") }\n")

	findings := analyzeArchitecture("demo", []Workspace{{ID: "api", Language: "go", RootPath: root}}, fixedNowStr)
	if _, ok := findingByCode(findings, codeMissingInjectableSeam); ok {
		t.Errorf("main.go config read must not fire the seam finding, got %v", codes(findings))
	}
}

// --- B1: per-file coverage findings + advisory default ------------------

func TestPerFileLowCoverageFindings(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "api")
	// a.go: 0/2 covered (0%, below). b.go: 2/2 (100%, ok). No testing.json =>
	// the 50% advisory default applies.
	writeFile(t, filepath.Join(wsDir, "coverage.out"), "mode: atomic\n"+
		"mod/a.go:1.1,3.2 2 0\n"+
		"mod/b.go:1.1,2.2 2 1\n")
	ws := Workspace{ID: "api", Language: "go", RootPath: wsDir, CoverageCommand: "go test -cover ./..."}
	_, findings := analyzeCoverage("demo", root, []Workspace{ws}, passedCoverageRun(ws), fixedNowStr)

	var perFile, hasA, hasB bool
	for _, f := range findings {
		if f.Code == codeLowCoverage && f.FilePath == "mod/a.go" {
			perFile, hasA = true, true
		}
		if f.Code == codeLowCoverage && f.FilePath == "mod/b.go" {
			hasB = true
		}
	}
	if !perFile || !hasA {
		t.Errorf("expected a per-file LOW_COVERAGE finding for mod/a.go, got %v", codes(findings))
	}
	if hasB {
		t.Errorf("mod/b.go is fully covered and must not be flagged")
	}
}

// --- B5: per-requirement untagged enumeration ---------------------------

func TestLegacyRequirementMentionsDoNotCreateTraceabilityClaims(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "requirements", "core.md"), "- REQ-A-001\n- REQ-B-002\n- REQ-C-003\n")
	writeFile(t, filepath.Join(root, "go.mod"), "module demo\n\ngo 1.25\n")
	// Only REQ-A-001 is referenced; B and C are untagged.
	writeFile(t, filepath.Join(root, "x_test.go"), "package demo\n\nimport \"testing\"\n\n// covers REQ-A-001\nfunc TestX(t *testing.T){ t.Fatal(\"invalid\") }\n")
	ws := Workspace{ID: "api", Language: "go", RootPath: root}
	findings := analyzeQuality("demo", root, []Workspace{ws}, fixedNowStr)

	if _, ok := findingByCode(findings, codeTestUntaggedRequirement); ok {
		t.Errorf("legacy source mentions produced registry evidence: %v", codes(findings))
	}
}
