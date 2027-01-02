package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"experience-manager/internal/spec"
	"experience-manager/internal/testutil"
)

func TestCaptureFailureReasonExplainsFailuresWithoutEchoingResponse(t *testing.T) {
	for _, tc := range []struct{ message, want string }{
		{"BAS CaptureService returned HTTP 500: sensitive response", "could not complete the capture"},
		{"BAS CaptureService returned HTTP 403: sensitive response", "authorization"},
		{"BAS CaptureService returned HTTP 429: sensitive response", "capacity"},
	} {
		got := captureFailureReason(errors.New(tc.message))
		if !strings.Contains(got, tc.want) || strings.Contains(got, "sensitive") {
			t.Fatalf("reason = %q, want %q without response text", got, tc.want)
		}
	}
}

func TestCollectionLayoutFindings(t *testing.T) {
	number := func(n float64) *float64 { return &n }
	occluded := true
	target := CaptureTarget{StateID: "default", ViewportID: "mobile", ViewportWidth: 390}
	good := CollectionLayoutObservation{ResultTop: number(250), ResultBottom: number(1100), ViewportTop: 50, ViewportBottom: 760, AtScrollStart: true}
	tests := []struct {
		name        string
		observation CollectionLayoutObservation
		want        string
	}{
		{"ordinary collection", good, ""},
		{"covered results", CollectionLayoutObservation{ResultTop: number(250), ResultBottom: number(1100), ViewportTop: 50, ViewportBottom: 760, AtScrollStart: true, ResultsOccluded: &occluded}, "covered by another surface"},
		{"trailing independent forms", CollectionLayoutObservation{ResultTop: number(250), ResultBottom: number(1100), ViewportTop: 50, ViewportBottom: 760, AtScrollStart: true, TrailingForms: 2}, "2 form(s)"},
		{"results below viewport", CollectionLayoutObservation{ResultTop: number(800), ResultBottom: number(1300), ViewportTop: 50, ViewportBottom: 760, AtScrollStart: true}, "shows 0px"},
		{"excessive content before results", CollectionLayoutObservation{ResultTop: number(550), ResultBottom: number(1300), ViewportTop: 56, ViewportBottom: 773, AtScrollStart: true}, "begins after 69%"},
		{"scrolled page is not assessed as initial view", CollectionLayoutObservation{ResultTop: number(800), ResultBottom: number(1300), ViewportTop: 50, ViewportBottom: 760}, "did not provide"},
		{"empty collection is not assessed as hidden results", CollectionLayoutObservation{ViewportTop: 50, ViewportBottom: 760, AtScrollStart: true}, "did not provide"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.observation.ResultsOccluded == nil {
				clear := false
				tt.observation.ResultsOccluded = &clear
			}
			if tt.observation.TrailingActionSections == nil {
				zero := 0
				tt.observation.TrailingActionSections = &zero
			}
			observations := []CollectionLayoutObservation{tt.observation}
			findings := collectionLayoutFindings("experience/pages/example.json", target, Snapshot{CollectionLayouts: &observations})
			if tt.want == "" && len(findings) != 0 {
				t.Fatalf("unexpected findings: %+v", findings)
			}
			if tt.want != "" && (len(findings) != 1 || !strings.Contains(findings[0].Message, tt.want)) {
				t.Fatalf("findings = %+v, want %q", findings, tt.want)
			}
		})
	}
}

func TestLoadCollectionExperienceContract(t *testing.T) {
	contract, err := loadCollectionExperienceContract(testutil.RepoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	if contract.Version == "" || contract.MinimumVisiblePixels != 40 || contract.MaximumInitialViewportFraction != 0.6 || !contract.ReviewTrailingForms || !contract.ReviewTrailingActionSections {
		t.Fatalf("unexpected collection contract: %+v", contract)
	}
}

func TestCollectionContractRejectsDuplicateParameters(t *testing.T) {
	original, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "scenarios", "react-component-library", "experience", "components", "collection-page.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(original, &document); err != nil {
		t.Fatal(err)
	}
	claims := document["claims"].([]any)
	for _, id := range []string{"collection-reachable", "collection-continuation"} {
		t.Run(id, func(t *testing.T) {
			for _, claim := range claims {
				if claim.(map[string]any)["id"] == id {
					document["claims"] = append(append([]any{}, claims...), claim)
					data, err := json.Marshal(document)
					if err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(t.TempDir(), "contract.json")
					if err := os.WriteFile(path, data, 0600); err != nil {
						t.Fatal(err)
					}
					if _, err := readCollectionExperienceContract(path); err == nil || !strings.Contains(err.Error(), "duplicate "+id) {
						t.Fatalf("expected duplicate %s error, got %v", id, err)
					}
					return
				}
			}
			t.Fatalf("missing fixture claim %s", id)
		})
	}
}

func TestReleasedCollectionHistoryIncludesPreviousConsumer(t *testing.T) {
	contracts, err := loadCollectionExperienceContracts(testutil.RepoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"1.7.6", "1.7.7", "1.7.8", "1.7.9"} {
		if contracts[version].Version != version {
			t.Fatalf("missing contract for %s: %+v", version, contracts)
		}
	}
}

func TestCollectionContractsRetainPriorVersion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "react-component-library", "experience", "components")
	history := filepath.Join(dir, "history", "collection-page")
	if err := os.MkdirAll(history, 0755); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "scenarios", "react-component-library", "experience", "components", "collection-page.json"))
	if err != nil {
		t.Fatal(err)
	}
	old, err := loadCollectionExperienceContract(testutil.RepoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(history, old.Version+".json"), original, 0644); err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(original), "/versions/"+old.Version+"/story.json", "/versions/9.9.9/story.json", 1)
	if err := os.WriteFile(filepath.Join(dir, "collection-page.json"), []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	contracts, err := loadCollectionExperienceContracts(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(contracts) != 2 || contracts[old.Version] != old || contracts["9.9.9"].Version != "9.9.9" {
		t.Fatalf("contracts = %+v", contracts)
	}
}

func TestExternalScenarioPathUsesServiceRepositoryContract(t *testing.T) {
	root := testutil.RepoRoot(t)
	contract, err := loadCollectionExperienceContract(root)
	if err != nil {
		t.Fatal(err)
	}
	top, bottom, zero := 100.0, 700.0, 0
	snapshot := passingSnapshot()
	snapshot.CollectionLayouts = &[]CollectionLayoutObservation{{ComponentID: "react-component-library:CollectionPage", ComponentVersion: contract.Version, ResultTop: &top, ResultBottom: &bottom, ViewportBottom: 800, AtScrollStart: true, TrailingActionSections: &zero}}
	report := activeReport("action", spec.Binding{TestID: "primary-action"})
	report.TargetPath = t.TempDir()
	var targets []CaptureTarget
	findings := (Check{RepoRoot: root, Capturer: fakeCapturer{snapshot: snapshot, targets: &targets}, CaptureProfiles: testProfiles()}).Run(context.Background(), report)
	for _, finding := range findings {
		if strings.Contains(finding.Message, "canonical experience contract") || strings.Contains(finding.Message, "advisory defaults") {
			t.Fatalf("external path lost the canonical contract: %+v", findings)
		}
	}
}

func TestCollectionObservationDecodesFromCapture(t *testing.T) {
	var snapshot Snapshot
	input := `{"contract":"bas-accessibility-snapshot/v1","root":{"role":"WebArea"},"collectionLayouts":[{"resultTop":900,"resultBottom":1200,"viewportTop":50,"viewportBottom":760,"atScrollStart":true,"trailingForms":1,"trailingActionSections":0}]}`
	if err := json.Unmarshal([]byte(input), &snapshot); err != nil {
		t.Fatal(err)
	}
	findings := collectionLayoutFindings("experience/pages/example.json", CaptureTarget{StateID: "default", ViewportID: "mobile"}, snapshot)
	if len(findings) != 2 || !strings.Contains(findings[0].Message, "1 form(s)") || !strings.Contains(findings[1].Message, "shows 0px") {
		t.Fatalf("capture findings = %+v", findings)
	}
}

func TestDraftPageStillReceivesSharedCollectionReview(t *testing.T) {
	report := activeReport("action", spec.Binding{TestID: "primary-action"})
	report.Spec.Index.Pages[0].Status = "draft"
	page := report.Spec.Pages["home"]
	page.Kind = "experience-page"
	page.Claims = nil
	report.Spec.Pages["home"] = page
	snapshot := passingSnapshot()
	snapshot.CollectionLayouts = &[]CollectionLayoutObservation{{TrailingForms: 1}}
	var targets []CaptureTarget
	findings := Check{Capturer: fakeCapturer{snapshot: snapshot, targets: &targets}, CaptureProfiles: testProfiles()}.Run(context.Background(), report)
	if len(targets) != 1 || targets[0].Route != "/" {
		t.Fatalf("capture targets = %+v", targets)
	}
	for _, finding := range findings {
		if strings.Contains(finding.Message, "1 form(s)") {
			return
		}
	}
	t.Fatalf("missing trailing form finding: %+v", findings)
}

func TestNavigationDiscoveryWithoutExperienceSpec(t *testing.T) {
	snapshot := passingSnapshot()
	snapshot.NavigationDiscovery = &NavigationDiscovery{Paths: []string{"/", "/meals", "/logout", "//elsewhere", "/meals?token=secret"}}
	var targets []CaptureTarget
	findings := Check{Capturer: fakeCapturer{snapshot: snapshot, targets: &targets}, CaptureProfiles: testProfiles()}.Run(context.Background(), spec.Report{Scenario: "demo"})
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "runtime discovery covers") {
		t.Fatalf("coverage findings = %+v", findings)
	}
	if len(targets) != 2 || targets[0].Route != "/" || targets[1].Route != "/meals" {
		t.Fatalf("discovered capture targets = %+v", targets)
	}
	targets = nil
	_ = Check{Capturer: fakeCapturer{snapshot: snapshot, targets: &targets}, CaptureProfiles: testProfiles()}.Run(context.Background(), spec.Report{Scenario: "demo", Spec: &spec.ScenarioSpec{}})
	if len(targets) != 2 || targets[0].Route != "/" || targets[1].Route != "/meals" {
		t.Fatalf("empty index capture targets = %+v", targets)
	}
}

func TestScenarioCapturesPagesInStableOrder(t *testing.T) {
	report := activeReport("action", spec.Binding{TestID: "primary-action"})
	page := report.Spec.Pages["home"]
	page.Page.ID = "zebra"
	page.Page.Routes = []string{"/zebra"}
	report.Spec.Pages["zebra"] = page
	report.Spec.Index.Pages = append(report.Spec.Index.Pages, spec.DocumentRef{ID: "zebra", Status: "active"})
	var targets []CaptureTarget
	_ = (Check{Capturer: fakeCapturer{snapshot: passingSnapshot(), targets: &targets}, CaptureProfiles: testProfiles()}).Run(context.Background(), report)
	if len(targets) != 2 || targets[0].PageID != "home" || targets[1].PageID != "zebra" {
		t.Fatalf("capture order = %+v", targets)
	}
}

func TestCaptureMatrixDoesNotOverwriteSameNamedViewportAtDifferentSizes(t *testing.T) {
	first := CaptureTarget{Scenario: "demo", DocumentKind: "page", PageID: "home", StateID: "default", Route: "/", ViewportID: "mobile", ViewportWidth: 320, ViewportHeight: 700}
	second := first
	second.ViewportWidth = 390
	var seen []CaptureTarget
	results := (Check{}).captureMatrix(context.Background(), fakeCapturer{snapshot: passingSnapshot(), targets: &seen}, []CaptureTarget{first, second})
	if len(results) != 2 || results[captureTargetKey(first)].target.ViewportWidth != 320 || results[captureTargetKey(second)].target.ViewportWidth != 390 {
		t.Fatalf("distinct viewport evidence was overwritten: %+v", results)
	}
	if profileKey(CaptureProfile{ID: "mobile", Width: 320, Height: 700}) == profileKey(CaptureProfile{ID: "mobile", Width: 390, Height: 700}) {
		t.Fatal("different viewport sizes must retain separate profile targets")
	}
}

func TestCollectionContractRequiresExactRenderedVersion(t *testing.T) {
	top, bottom := 350.0, 1000.0
	zero := 0
	clear := false
	observation := CollectionLayoutObservation{ComponentID: "react-component-library:CollectionPage", ComponentVersion: "1.2.3", ResultTop: &top, ResultBottom: &bottom, ViewportTop: 0, ViewportBottom: 800, AtScrollStart: true, TrailingActionSections: &zero, ResultsOccluded: &clear}
	snapshot := Snapshot{CollectionLayouts: &[]CollectionLayoutObservation{observation}}
	contract := collectionExperienceContract{Version: "1.2.3", MinimumVisiblePixels: 40, NarrowViewportMaximumWidth: 600, MaximumInitialViewportFraction: 0.4, ReviewTrailingForms: true}
	target := CaptureTarget{StateID: "default", ViewportID: "mobile", ViewportWidth: 390}
	findings := collectionLayoutFindingsWithContract("page", target, snapshot, &contract, "")
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "begins after") {
		t.Fatalf("matching contract findings = %+v", findings)
	}
	contract.Version = "1.2.4"
	findings = collectionLayoutFindingsWithContract("page", target, snapshot, &contract, "")
	if len(findings) != 1 || findings[0].Code != spec.CodeClaimUnverifiable {
		t.Fatalf("mismatched contract findings = %+v", findings)
	}
}

func TestMissingOcclusionEvidenceIsUnverified(t *testing.T) {
	top, bottom, sections := 100.0, 700.0, 0
	observation := CollectionLayoutObservation{ResultTop: &top, ResultBottom: &bottom, ViewportBottom: 800, AtScrollStart: true, TrailingActionSections: &sections}
	findings := collectionLayoutFindings("page", CaptureTarget{}, Snapshot{CollectionLayouts: &[]CollectionLayoutObservation{observation}})
	if len(findings) != 1 || findings[0].Code != spec.CodeClaimUnverifiable || !strings.Contains(findings[0].Message, "unobstructed-results") {
		t.Fatalf("missing occlusion evidence findings = %+v", findings)
	}
}

func TestCollectionInstancesUseTheirOwnVersionContracts(t *testing.T) {
	top, bottom, sections, clear := 350.0, 1000.0, 0, false
	first := CollectionLayoutObservation{ComponentID: "react-component-library:CollectionPage", ComponentVersion: "1.0.0", ResultTop: &top, ResultBottom: &bottom, ViewportBottom: 800, AtScrollStart: true, TrailingActionSections: &sections, ResultsOccluded: &clear}
	second := first
	second.ComponentVersion = "2.0.0"
	contracts := map[string]collectionExperienceContract{
		"1.0.0": {Version: "1.0.0", MinimumVisiblePixels: 40, NarrowViewportMaximumWidth: 600, MaximumInitialViewportFraction: 0.4},
		"2.0.0": {Version: "2.0.0", MinimumVisiblePixels: 40, NarrowViewportMaximumWidth: 600, MaximumInitialViewportFraction: 0.6},
	}
	observations := []CollectionLayoutObservation{first, second}
	findings := collectionLayoutFindingsWithContracts("page", CaptureTarget{ViewportWidth: 390}, Snapshot{CollectionLayouts: &observations}, contracts, "")
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "collection 1") {
		t.Fatalf("version-specific findings = %+v", findings)
	}
}

func TestCollectionCoverageEvidenceReportsWhatWasObserved(t *testing.T) {
	contracts := map[string]collectionExperienceContract{"1.0.0": {Version: "1.0.0", MinimumVisiblePixels: 40, NarrowViewportMaximumWidth: 600, MaximumInitialViewportFraction: 0.6}}
	target := CaptureTarget{StateID: "default", ViewportWidth: 390}
	if got := collectionCoverageEvidence(target, Snapshot{}, contracts); len(got) != 1 || got[0].Verdict != "unverifiable" {
		t.Fatalf("missing capture evidence = %+v", got)
	}
	if got := collectionCoverageEvidence(target, Snapshot{CollectionLayouts: &[]CollectionLayoutObservation{}}, contracts); len(got) != 1 || got[0].Verdict != "skipped" {
		t.Fatalf("empty capture evidence = %+v", got)
	}
	top, bottom, sections, covered := 100.0, 700.0, 0, false
	observation := CollectionLayoutObservation{ComponentID: "react-component-library:CollectionPage", ComponentVersion: "1.0.0", ResultTop: &top, ResultBottom: &bottom, ViewportBottom: 800, AtScrollStart: true, TrailingActionSections: &sections, ResultsOccluded: &covered}
	snapshot := Snapshot{CollectionLayouts: &[]CollectionLayoutObservation{observation}}
	if got := collectionCoverageEvidence(target, snapshot, contracts); len(got) != 1 || got[0].Verdict != "unverifiable" || !strings.Contains(got[0].Message, "not proven") || got[0].MeasurementJSON == "" {
		t.Fatalf("observed collection evidence = %+v", got)
	}
	covered = true
	if got := collectionCoverageEvidence(target, snapshot, contracts); len(got) != 1 || got[0].Verdict != "unverifiable" {
		t.Fatalf("covered collection evidence = %+v", got)
	}
}

func TestCollectionContractCanDisableActionSectionReview(t *testing.T) {
	top, bottom, count := 100.0, 700.0, 1
	clear := false
	observation := CollectionLayoutObservation{ComponentID: "react-component-library:CollectionPage", ComponentVersion: "1.2.3", ResultTop: &top, ResultBottom: &bottom, ViewportBottom: 800, AtScrollStart: true, TrailingActionSections: &count, ResultsOccluded: &clear}
	contract := collectionExperienceContract{Version: "1.2.3", MinimumVisiblePixels: 40, NarrowViewportMaximumWidth: 600, MaximumInitialViewportFraction: 0.6}
	findings := collectionLayoutFindingsWithContract("page", CaptureTarget{}, Snapshot{CollectionLayouts: &[]CollectionLayoutObservation{observation}}, &contract, "")
	if len(findings) != 0 {
		t.Fatalf("disabled review findings = %+v", findings)
	}
}

func TestTrailingActionSectionsAreAdvisoryAndOldCapturesAreUnverified(t *testing.T) {
	top, bottom, sections := 100.0, 700.0, 1
	clear := false
	observation := CollectionLayoutObservation{ResultTop: &top, ResultBottom: &bottom, ViewportBottom: 800, AtScrollStart: true, TrailingActionSections: &sections, ResultsOccluded: &clear}
	findings := collectionLayoutFindings("page", CaptureTarget{}, Snapshot{CollectionLayouts: &[]CollectionLayoutObservation{observation}})
	if len(findings) != 1 || findings[0].Severity != spec.SeverityWarning || !strings.Contains(findings[0].Message, "1 independent action area") {
		t.Fatalf("findings = %+v", findings)
	}
	observation.TrailingActionSections = nil
	findings = collectionLayoutFindings("page", CaptureTarget{}, Snapshot{CollectionLayouts: &[]CollectionLayoutObservation{observation}})
	if len(findings) != 1 || findings[0].Code != spec.CodeClaimUnverifiable {
		t.Fatalf("old capture findings = %+v", findings)
	}
}
