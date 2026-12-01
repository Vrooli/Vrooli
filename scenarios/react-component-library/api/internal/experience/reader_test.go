package experience

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const drawerContract = `{"component":{"id":"drawer-shell","title":"DrawerShell","purpose":"Named dialog surface."},"states":[{"id":"full-open","example":"full-open","description":"Open."}],"claims":[{"id":"dialog-present","type":"element-present","statement":"A dialog is present.","tier":"machine","states":["full-open"]}]}`

// writeLibrary lays out a repository root with a canonical contract and, when
// stories is non-nil, the version's story.json.
func writeLibrary(t *testing.T, contract string, version string, stories []string) string {
	t.Helper()
	root := t.TempDir()
	scenario := filepath.Join(root, "scenarios", "react-component-library")
	if contract != "" {
		writeFile(t, filepath.Join(scenario, "experience", "components", "drawer-shell.json"), contract)
	}
	if stories != nil {
		entries := make([]string, 0, len(stories))
		for _, id := range stories {
			entries = append(entries, `{"id":"`+id+`"}`)
		}
		writeFile(t, filepath.Join(scenario, "library", "components", "DrawerShell", "versions", version, "story.json"), `{"stories":[`+strings.Join(entries, ",")+`]}`)
	}
	return root
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func captureOn(version, state, verdict, checkedAt string) Evidence {
	ref := "scenario=react-component-library,path=/preview/react-component-library:DrawerShell/harness.html?story=" + state + "&version=" + version
	return Evidence{ClaimID: "dialog-present", Verdict: verdict, StateID: state, ExampleName: state, CaptureRef: ref, CheckedAt: checkedAt}
}

func drawer(version string) Component {
	return Component{ID: "cmp-1", LibraryID: "react-component-library:DrawerShell", Slug: "DrawerShell", Version: version}
}

func readerWith(root string, rows ...Evidence) *reader {
	return &reader{repoRoot: root, listEvidence: func(_ context.Context, componentID string) ([]Evidence, error) {
		if componentID != "drawer-shell" {
			return nil, errors.New("unexpected component id " + componentID)
		}
		return rows, nil
	}}
}

func TestReaderJoinsContractAndEvidenceCapturedOnTheRequestedVersion(t *testing.T) {
	root := writeLibrary(t, drawerContract, "1.0.0", []string{"full-open"})
	got, err := readerWith(root, captureOn("1.0.0", "full-open", "passed", "2026-11-20T10:00:00Z")).Get(context.Background(), drawer("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ContractID != "drawer-shell" || got.Title != "DrawerShell" || len(got.States) != 1 || len(got.Claims) != 1 || len(got.Evidence) != 1 || got.EvidenceStatus != "covered" {
		t.Fatalf("snapshot = %+v", got)
	}
	if got.Evidence[0].CapturedVersion != "1.0.0" {
		t.Fatalf("captured version = %q, want 1.0.0", got.Evidence[0].CapturedVersion)
	}
}

func TestReaderReportsEvidenceFromAnotherVersionAsStaleAndNamesIt(t *testing.T) {
	root := writeLibrary(t, drawerContract, "1.0.1", []string{"full-open"})
	got, err := readerWith(root, captureOn("1.0.0", "full-open", "passed", "2026-11-20T10:00:00Z")).Get(context.Background(), drawer("1.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "stale" {
		t.Fatalf("status = %q, want stale", got.EvidenceStatus)
	}
	if !strings.Contains(got.EvidenceMessage, "1.0.0") || !strings.Contains(got.EvidenceMessage, "1.0.1") {
		t.Fatalf("message = %q, want it to name both versions", got.EvidenceMessage)
	}
	if len(got.Evidence) != 1 || got.Evidence[0].CapturedVersion != "1.0.0" {
		t.Fatalf("the row must keep the version it was captured on: %+v", got.Evidence)
	}
}

func TestReaderNamesContractStatesWithNoStoryInTheRequestedVersion(t *testing.T) {
	contract := `{"component":{"id":"drawer-shell"},"states":[{"id":"full-open","example":"full-open"},{"id":"collapsed","example":"collapsed-gone"},{"id":"bare"}],"claims":[]}`
	root := writeLibrary(t, contract, "1.0.1", []string{"full-open"})
	got, err := readerWith(root, captureOn("1.0.1", "full-open", "passed", "2026-11-20T10:00:00Z")).Get(context.Background(), drawer("1.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "partial" {
		t.Fatalf("status = %q: states without a story must not be counted as covered", got.EvidenceStatus)
	}
	if !strings.Contains(got.EvidenceMessage, "collapsed, bare") || !strings.Contains(got.EvidenceMessage, "1.0.1") {
		t.Fatalf("message = %q, want the uncheckable states named", got.EvidenceMessage)
	}
}

func TestReaderSkipsTheStoryCheckWhenTheVersionHasNoStoryFile(t *testing.T) {
	root := writeLibrary(t, drawerContract, "1.0.0", nil)
	got, err := readerWith(root, captureOn("1.0.0", "full-open", "passed", "2026-11-20T10:00:00Z")).Get(context.Background(), drawer("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "covered" || got.EvidenceMessage != "" {
		t.Fatalf("snapshot = %+v", got)
	}
}

func TestAssessCoverageCountsOnlyPassesCapturedOnTheRequestedVersion(t *testing.T) {
	states := []State{{ID: "default"}, {ID: "ready"}}
	on := func(version, state, verdict string) Evidence {
		return Evidence{StateID: state, Verdict: verdict, CapturedVersion: version}
	}
	cases := []struct {
		name     string
		evidence []Evidence
		want     string
	}{
		{name: "no evidence", want: "unmeasured"},
		{name: "skipped capture", evidence: []Evidence{on("2.0.0", "default", "skipped")}, want: "unmeasured"},
		{name: "one passing state", evidence: []Evidence{on("2.0.0", "default", "passed")}, want: "partial"},
		{name: "all passing states", evidence: []Evidence{on("2.0.0", "default", "passed"), on("2.0.0", "ready", "passed")}, want: "covered"},
		{name: "renamed state is ignored", evidence: []Evidence{on("2.0.0", "old", "passed")}, want: "unmeasured"},
		{name: "passes on an older version are stale", evidence: []Evidence{on("1.9.0", "default", "passed"), on("1.9.0", "ready", "passed")}, want: "stale"},
		{name: "an older pass is still stale beside a current failure", evidence: []Evidence{on("2.0.0", "default", "failed"), on("1.9.0", "default", "passed")}, want: "stale"},
		{name: "a current pass beats an old one", evidence: []Evidence{on("2.0.0", "default", "passed"), on("1.9.0", "ready", "passed")}, want: "partial"},
		{name: "a pass with no recorded version proves nothing", evidence: []Evidence{on("", "default", "passed"), on("", "ready", "passed")}, want: "unmeasured"},
		{name: "one failing claim outweighs a passing one on the same state", evidence: []Evidence{on("2.0.0", "default", "passed"), on("2.0.0", "default", "failed"), on("2.0.0", "ready", "passed")}, want: "partial"},
		{name: "a warning keeps its state from counting as covered", evidence: []Evidence{on("2.0.0", "default", "passed"), on("2.0.0", "default", "warn"), on("2.0.0", "ready", "passed"), on("2.0.0", "ready", "passed")}, want: "partial"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := assessCoverage(states, tc.evidence, "2.0.0").status; got != tc.want {
				t.Fatalf("assessCoverage().status = %q, want %q", got, tc.want)
			}
		})
	}
	if got := assessCoverage(nil, nil, "2.0.0").status; got != "unmeasured" {
		t.Fatalf("contract without states = %q, want unmeasured", got)
	}
	if got := assessCoverage(states, []Evidence{on("", "default", "passed")}, "").status; got != "unmeasured" {
		t.Fatalf("an unversioned request must not match unversioned captures, got %q", got)
	}
}

func TestCapturedVersionReadsTheVersionQueryOfACaptureReference(t *testing.T) {
	cases := map[string]string{
		"scenario=react-component-library,path=/preview/react-component-library:AppNavigation/harness.html?story=desktop&version=1.1.6": "1.1.6",
		"http://localhost:1/preview/x/harness.html?version=1.3.2-draft.1&story=a":                                                       "1.3.2-draft.1",
		"scenario=react-component-library,path=/activity":                                                                               "",
		"http://captures/button.png": "",
		"":                           "",
	}
	for ref, want := range cases {
		if got := capturedVersion(ref, ""); got != want {
			t.Errorf("capturedVersion(%q) = %q, want %q", ref, got, want)
		}
	}
}

func TestCapturedVersionFallsBackToTheRouteForBundleCaptures(t *testing.T) {
	const bundle = "ux-capture://bundle-1/screenshot.png#sha256=abc"
	const route = "/preview/react-component-library:Card/harness.html?story=card-grid-raised&version=1.3.0"
	if got := capturedVersion(bundle, route); got != "1.3.0" {
		t.Fatalf("a bundle reference has no version; the route must supply it, got %q", got)
	}
	if got := capturedVersion("scenario=x,path=/p?version=2.0.0", route); got != "2.0.0" {
		t.Fatalf("the capture reference wins when it names a version, got %q", got)
	}
	if got := capturedVersion(bundle, "/activity"); got != "" {
		t.Fatalf("neither names a version, got %q", got)
	}
}

func TestReaderCountsABundleCaptureByTheVersionItsRouteNames(t *testing.T) {
	root := writeLibrary(t, drawerContract, "1.0.0", []string{"full-open"})
	row := Evidence{ClaimID: "dialog-present", Verdict: "passed", StateID: "full-open", CaptureRef: "ux-capture://bundle-1/screenshot.png#sha256=abc", Route: "/preview/x/harness.html?story=full-open&version=1.0.0", CheckedAt: "2026-11-20T10:00:00Z"}
	got, err := readerWith(root, row).Get(context.Background(), drawer("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "covered" || got.Evidence[0].CapturedVersion != "1.0.0" {
		t.Fatalf("snapshot = %+v", got)
	}
}

func TestReaderSaysSoWhenNoCaptureRecordsItsVersion(t *testing.T) {
	root := writeLibrary(t, drawerContract, "1.0.0", []string{"full-open"})
	row := Evidence{ClaimID: "dialog-present", Verdict: "passed", StateID: "full-open", CaptureRef: "ux-capture://bundle-1/screenshot.png#sha256=abc", Route: "/preview/x/harness.html?story=full-open", CheckedAt: "2026-11-20T10:00:00Z"}
	got, err := readerWith(root, row).Get(context.Background(), drawer("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "unmeasured" || !strings.Contains(got.EvidenceMessage, "do not record which version") || !strings.Contains(got.EvidenceMessage, "1.0.0") {
		t.Fatalf("an all-unversioned evidence set must be explained, not silently unmeasured: %+v", got)
	}
}

func TestReaderNamesTheStatesAClaimFailedOn(t *testing.T) {
	root := writeLibrary(t, drawerContract, "1.0.0", []string{"full-open"})
	got, err := readerWith(root, captureOn("1.0.0", "full-open", "failed", "2026-11-20T10:00:00Z")).Get(context.Background(), drawer("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "unmeasured" || !strings.Contains(got.EvidenceMessage, "failed or warned on: full-open") {
		t.Fatalf("snapshot = %+v", got)
	}
}

func TestReaderUsesOnlyTheCanonicalScenarioLevelContract(t *testing.T) {
	root := writeLibrary(t, `{"component":{"id":"drawer-shell"}}`, "1.0.0", nil)
	// A contract copied into a version folder is not an authority and must not
	// shadow or supplement the canonical declaration.
	writeFile(t, filepath.Join(root, "scenarios", "react-component-library", "library", "components", "DrawerShell", "versions", "1.0.0", "experience-contract.json"), drawerContract)
	got, err := readerWith(root).Get(context.Background(), drawer("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ContractID != "drawer-shell" || got.Title != "" {
		t.Fatalf("snapshot = %+v", got)
	}
}

func TestReaderIgnoresAVersionLocalContractWhenNoCanonicalOneExists(t *testing.T) {
	root := writeLibrary(t, "", "1.0.0", nil)
	writeFile(t, filepath.Join(root, "scenarios", "react-component-library", "library", "components", "DrawerShell", "versions", "1.0.0", "experience-contract.json"), drawerContract)
	called := false
	r := &reader{repoRoot: root, listEvidence: func(context.Context, string) ([]Evidence, error) { called = true; return nil, nil }}
	got, err := r.Get(context.Background(), drawer("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "not-configured" || called {
		t.Fatalf("snapshot = %+v called=%t", got, called)
	}
}

func TestReaderReportsNoContractWithoutCallingEvidence(t *testing.T) {
	called := false
	r := &reader{repoRoot: t.TempDir(), listEvidence: func(context.Context, string) ([]Evidence, error) { called = true; return nil, nil }}
	got, err := r.Get(context.Background(), Component{ID: "cmp-1", LibraryID: "react-component-library:Unknown", Slug: "Unknown"})
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceStatus != "not-configured" || called {
		t.Fatalf("snapshot = %+v called=%t", got, called)
	}
}

func TestNormalizeEvidenceKeepsOneLatestVerdictPerDeclaredClaimAndState(t *testing.T) {
	claims := []Claim{{ID: "card-grid-present"}, {ID: "layout-stable"}}
	raw := []Evidence{
		{ClaimID: "card-grid-present", StateID: "default", Verdict: "failed", CheckedAt: "2026-11-20T10:00:00Z"},
		{ClaimID: "card-grid-present", StateID: "default", Verdict: "passed", CheckedAt: "2026-11-22T10:00:00Z"},
		{ClaimID: "card-grid-present", StateID: "default", Verdict: "skipped", CheckedAt: "2026-11-22T10:00:00Z"},
		{ClaimID: "card-grid-present", StateID: "default", Verdict: "passed", CheckedAt: "2026-11-22T10:00:00Z"},
		{ClaimID: "layout-stable", StateID: "default", Verdict: "skipped", CheckedAt: "2026-11-21T10:00:00Z"},
		{ClaimID: "floor-no-component-overflow", StateID: "default", Verdict: "passed", CheckedAt: "2026-11-22T10:00:00Z"},
	}
	got := normalizeEvidence(raw, claims, "1.0.0")

	if len(got) != 2 {
		t.Fatalf("evidence = %+v, want two rows", got)
	}
	if got[0].ClaimID != "card-grid-present" || got[0].Verdict != "pass" {
		t.Fatalf("first row = %+v, want the latest decisive pass", got[0])
	}
	if got[1].ClaimID != "layout-stable" || got[1].Verdict != "unmeasured" {
		t.Fatalf("second row = %+v, want skipped normalized to unmeasured", got[1])
	}
	for _, row := range got {
		if row.ClaimID == "floor-no-component-overflow" {
			t.Fatalf("undeclared floor claim leaked into the contract evidence: %+v", row)
		}
	}
}

func TestNormalizeEvidenceSortsNewestCaptureFirst(t *testing.T) {
	got := normalizeEvidence([]Evidence{
		{ClaimID: "a", StateID: "default", Verdict: "passed", CheckedAt: "2026-11-20T00:00:00Z"},
		{ClaimID: "b", StateID: "default", Verdict: "failed", CheckedAt: "2026-11-23T00:00:00Z"},
	}, nil, "1.0.0")
	if len(got) != 2 || got[0].ClaimID != "b" {
		t.Fatalf("evidence = %+v, want newest first", got)
	}
}

func TestVerdictMapsEveryRecordedVocabulary(t *testing.T) {
	cases := map[string]string{
		"passed": "pass", "pass": "pass", "ok": "pass",
		"failed": "fail", "fail": "fail", "error": "fail",
		"warned": "warn", "warning": "warn",
		"skipped": "unmeasured", "unknown": "unmeasured", "": "unmeasured",
	}
	for raw, want := range cases {
		if got := Verdict(raw); got != want {
			t.Errorf("Verdict(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeEvidenceDropsStatesTheContractNoLongerDeclares(t *testing.T) {
	claims := []Claim{{ID: "card-grid-present", States: []string{"card-grid-raised"}}}
	raw := []Evidence{
		{ClaimID: "card-grid-present", StateID: "card-grid", Verdict: "passed", CheckedAt: "2026-11-22T10:00:00Z"},
		{ClaimID: "card-grid-present", StateID: "card-grid-raised", Verdict: "skipped", CheckedAt: "2026-11-22T10:00:00Z"},
	}
	got := normalizeEvidence(raw, claims, "1.0.0")
	if len(got) != 1 || got[0].StateID != "card-grid-raised" {
		t.Fatalf("evidence = %+v, want only the declared state", got)
	}
}

func TestNormalizeEvidencePrefersACaptureOfTheRequestedVersionOverANewerOne(t *testing.T) {
	claims := []Claim{{ID: "dialog-present"}}
	raw := []Evidence{
		captureOn("1.0.0", "full-open", "passed", "2026-11-25T10:00:00Z"),
		captureOn("1.0.1", "full-open", "failed", "2026-11-20T10:00:00Z"),
	}
	got := normalizeEvidence(raw, claims, "1.0.1")
	if len(got) != 1 || got[0].CapturedVersion != "1.0.1" || got[0].Verdict != "fail" {
		t.Fatalf("evidence = %+v, want the older capture of the requested version", got)
	}
	got = normalizeEvidence(raw, claims, "1.0.2")
	if len(got) != 1 || got[0].CapturedVersion != "1.0.0" {
		t.Fatalf("evidence = %+v, want the newest capture when none matches the version", got)
	}
}
