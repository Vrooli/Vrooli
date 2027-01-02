package evalgen

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestBuildSuiteFromMessagesAndPromptPairs(t *testing.T) {
	dir := t.TempDir()
	rows := []string{
		`{"id":"one","repo":"r1","task_family":"fix","messages":[{"role":"user","content":"Why did the test fail?"},{"role":"assistant","content":"The fixture was stale."}]}`,
		`{"id":"two","repo":"r2","task_family":"add","prompt":"Add a health check.","response":"Added /healthz."}`,
		`{"id":"three","repo":"r2","task_family":"add","prompt":"Add a health check.","response":"Added /healthz."}`,
		`{"id":"four","repo":"r3","messages":[{"role":"assistant","content":"orphan answer"}]}`,
	}
	body := strings.Join(rows, "\n") + "\n"
	splitPath := filepath.Join(dir, "heldout.jsonl")
	if err := os.WriteFile(splitPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := testManifest(t, dir, splitPath, []byte(body))
	suite, report, err := Build(manifest, Spec{Split: "heldout", ID: "demo-eval", Grader: "contains"}, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(suite.Cases) != 2 {
		t.Fatalf("cases = %d, want 2", len(suite.Cases))
	}
	if report.Duplicates != 1 || report.Skipped != 1 {
		t.Fatalf("report = %+v", report)
	}
	if suite.Cases[0].Input == "" || suite.Cases[0].Expected == "" {
		t.Fatalf("case mapping failed: %+v", suite.Cases[0])
	}
	if suite.Revision == "" || suite.GraderRevision == "" {
		t.Fatalf("suite revision not derived: %+v", suite)
	}
	again, _, err := Build(manifest, Spec{Split: "heldout", ID: "demo-eval", Grader: "contains"}, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if again.Revision != suite.Revision || again.GraderRevision != suite.GraderRevision {
		t.Fatalf("suite derivation is not deterministic: %s/%s vs %s/%s", suite.Revision, suite.GraderRevision, again.Revision, again.GraderRevision)
	}
}

func TestBuildRejectsTamperedSplit(t *testing.T) {
	dir := t.TempDir()
	body := []byte(`{"id":"one","prompt":"q","response":"a"}` + "\n")
	splitPath := filepath.Join(dir, "heldout.jsonl")
	if err := os.WriteFile(splitPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := testManifest(t, dir, splitPath, body)
	if err := os.WriteFile(splitPath, []byte(`{"id":"one","prompt":"q","response":"changed"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Build(manifest, Spec{Split: "heldout", ID: "demo-eval"}, time.Now()); err == nil {
		t.Fatal("tampered split was accepted")
	}
}

func testManifest(t *testing.T, dir, splitPath string, body []byte) modelvariant.DatasetManifest {
	t.Helper()
	rightsBody := []byte(`{"license":"Apache-2.0"}`)
	rightsPath := filepath.Join(dir, "rights.json")
	if err := os.WriteFile(rightsPath, rightsBody, 0o600); err != nil {
		t.Fatal(err)
	}
	rightsSum := sha256.Sum256(rightsBody)
	bodySum := sha256.Sum256(body)
	return modelvariant.DatasetManifest{
		Schema: modelvariant.DatasetSchema, ID: "demo-dataset", Revision: strings.Repeat("a", 40),
		CreatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
		Source:    "operator traces", License: "Apache-2.0",
		Rights: modelvariant.RightsPin{
			Ref: rightsPath, SHA256: hex.EncodeToString(rightsSum[:]), License: "Apache-2.0",
			Classification: "unrestricted", Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
		},
		Splits: map[string]modelvariant.Split{
			"heldout": {Files: []modelvariant.FilePin{{
				Path: splitPath, SHA256: hex.EncodeToString(bodySum[:]), Bytes: int64(len(body)),
			}}},
		},
		Scrub:      modelvariant.ScrubPolicy{PIIRemoved: true, SecretsRemoved: true, Deduplicated: true, LicenseReviewed: true, Reviewer: "operator"},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
}

func TestBuildInputOnlySuiteNeedsNoExpected(t *testing.T) {
	for _, kind := range []string{"slop", "rewrite_v1", "rewrite_v2"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			body := []byte(`{"id":"style","prompt":"Explain the bug plainly."}` + "\n")
			splitPath := filepath.Join(dir, "heldout.jsonl")
			if err := os.WriteFile(splitPath, body, 0o600); err != nil {
				t.Fatal(err)
			}
			manifest := testManifest(t, dir, splitPath, body)
			suite, report, err := Build(manifest, Spec{Split: "heldout", ID: "style-suite", Grader: kind}, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if len(suite.Cases) != 1 || suite.Cases[0].Grader.Kind != kind || suite.Cases[0].Grader.Value != "" {
				t.Fatalf("suite = %+v", suite.Cases)
			}
			if report.Skipped != 0 {
				t.Fatalf("report = %+v", report)
			}
		})
	}
}

func TestSlugKeepsCaseIDsValid(t *testing.T) {
	for _, input := range []string{"run:1/part", "UPPER", "!!", "a.b-c_d"} {
		got := slug(input)
		if got == "" || !idPattern.MatchString(got) {
			t.Fatalf("slug(%q) = %q is invalid", input, got)
		}
	}
}

func TestMapRowDottedFields(t *testing.T) {
	row := map[string]any{"meta": map[string]any{"question": "q", "answer": "a"}}
	input, expected := mapRow(row, Spec{InputField: "meta.question", ExpectedField: "meta.answer"})
	if input != "q" || expected != "a" {
		t.Fatalf("mapRow = %q, %q", input, expected)
	}
	body, _ := json.Marshal(row)
	if !strings.Contains(string(body), "question") {
		t.Fatal("unexpected row")
	}
}
