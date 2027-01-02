package datasetbuild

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

func TestBuildSplitsByGroupAndDeduplicates(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rows := []string{
		`{"id":"a1","repo":"alpha","task_family":"fix","text":"alpha one"}`,
		`{"id":"a2","repo":"alpha","task_family":"fix","text":"alpha two"}`,
		`{"id":"a3","repo":"alpha","task_family":"fix","text":"alpha one"}`,
		`{"id":"b1","repo":"beta","task_family":"add","text":"beta one"}`,
		`{"id":"b2","repo":"beta","task_family":"add","text":"beta two"}`,
		`{"id":"c1","repo":"gamma","task_family":"docs","text":"gamma one"}`,
		`{"id":"c2","repo":"gamma","task_family":"docs","text":"gamma two"}`,
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "traces.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dataset")
	spec := testSpec(t, dir, sourceDir, out)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	manifest, report, err := Build(spec, now)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if err := modelvariant.ValidateDataset(manifest); err != nil {
		t.Fatalf("manifest invalid: %v", err)
	}
	if report.RowsRead != len(rows) || report.Duplicates != 1 {
		t.Fatalf("rows read=%d duplicates=%d", report.RowsRead, report.Duplicates)
	}
	if report.RowsWritten != len(rows)-1 {
		t.Fatalf("rows written = %d, want %d", report.RowsWritten, len(rows)-1)
	}
	if _, ok := manifest.Splits["train"]; !ok {
		t.Fatal("train split missing")
	}
	if _, ok := manifest.Splits["heldout"]; !ok {
		t.Fatal("heldout split missing")
	}
	seen := map[string]string{}
	for name, split := range manifest.Splits {
		for _, file := range split.Files {
			for _, row := range readJSONL(t, file.Path) {
				group, _ := row["repo"].(string)
				if previous, ok := seen[group]; ok && previous != name {
					t.Fatalf("group %q leaked from %s to %s", group, previous, name)
				}
				seen[group] = name
			}
		}
	}
	if groups := report.Splits["train"].Groups + report.Splits["heldout"].Groups; groups != 3 {
		t.Fatalf("group count = %d, want 3", groups)
	}

	first, err := modelvariant.DatasetDigest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifest.CreatedAt = manifest.CreatedAt.Add(24 * time.Hour)
	stable, err := modelvariant.DatasetDigest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if stable != first {
		t.Fatalf("dataset digest changed with build time: %s vs %s", first, stable)
	}
	again, _, err := Build(spec, now)
	if err != nil {
		t.Fatalf("Build again: %v", err)
	}
	second, err := modelvariant.DatasetDigest(again)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("dataset digest is not deterministic: %s vs %s", first, second)
	}
}

func TestGroupSplitKeepsSpeakerAndEnvironmentComponentsTogether(t *testing.T) {
	rows := []inputRow{
		{ID: "a", GroupValues: groupValuesFor(map[string]any{"speaker": "s1", "environment": "room1"}, Source{GroupMode: "overlap", GroupFields: []string{"speaker", "environment"}}, "a")},
		{ID: "b", GroupValues: groupValuesFor(map[string]any{"speaker": "s1", "environment": "room2"}, Source{GroupMode: "overlap", GroupFields: []string{"speaker", "environment"}}, "b")},
		{ID: "c", GroupValues: groupValuesFor(map[string]any{"speaker": "s2", "environment": "room2"}, Source{GroupMode: "overlap", GroupFields: []string{"speaker", "environment"}}, "c")},
		{ID: "d", GroupValues: groupValuesFor(map[string]any{"speaker": "s3", "environment": "room3"}, Source{GroupMode: "overlap", GroupFields: []string{"speaker", "environment"}}, "d")},
	}
	coalesceGroups(rows)
	if rows[0].Group != rows[1].Group || rows[1].Group != rows[2].Group {
		t.Fatalf("transitive speaker/environment overlap was split: %q %q %q", rows[0].Group, rows[1].Group, rows[2].Group)
	}
	if rows[0].Group == rows[3].Group {
		t.Fatal("independent speaker/environment component was merged")
	}
}

func TestCompositeGroupModePreservesLegacyMultiFieldBehavior(t *testing.T) {
	fields := []string{"speaker", "environment"}
	source := Source{GroupFields: fields}
	rows := []inputRow{
		{ID: "a", GroupValues: groupValuesFor(map[string]any{"speaker": "s1", "environment": "room1"}, source, "a")},
		{ID: "b", GroupValues: groupValuesFor(map[string]any{"speaker": "s1", "environment": "room2"}, source, "b")},
	}
	coalesceGroups(rows)
	if rows[0].Group == rows[1].Group {
		t.Fatal("default composite mode changed legacy multi-field grouping")
	}
}

func TestBuildOverlapGroupsCannotLeakAcrossHashSplits(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rows := []string{
		`{"id":"a","speaker":"s1","environment":"room1","text":"first utterance"}`,
		`{"id":"b","speaker":"s1","environment":"room2","text":"second utterance"}`,
		`{"id":"c","speaker":"s2","environment":"room2","text":"third utterance"}`,
		`{"id":"d","speaker":"s3","environment":"room3","text":"fourth utterance"}`,
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "audio.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := testSpec(t, dir, sourceDir, filepath.Join(dir, "out"))
	spec.Sources[0].GroupMode = "overlap"
	spec.Sources[0].GroupFields = []string{"speaker", "environment"}
	manifest, report, err := Build(spec, time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if report.RowsWritten != len(rows) || report.GroupCount != 2 {
		t.Fatalf("rows=%d groups=%d; want 4 rows and 2 overlap components", report.RowsWritten, report.GroupCount)
	}
	assigned := map[string]string{}
	for splitName, split := range manifest.Splits {
		for _, file := range split.Files {
			for _, row := range readJSONL(t, file.Path) {
				assigned[row["id"].(string)] = splitName
			}
		}
	}
	if assigned["a"] != assigned["b"] || assigned["b"] != assigned["c"] {
		t.Fatalf("speaker/environment identities leaked across splits: %+v", assigned)
	}
	if assigned["a"] == assigned["d"] {
		t.Fatalf("independent overlap component was unexpectedly collapsed: %+v", assigned)
	}
}

func TestExplicitSplitRejectsSpeakerOrEnvironmentLeakage(t *testing.T) {
	rows := []inputRow{
		{ID: "a", GroupValues: []string{"speaker=s1", "environment=room1"}, GroupStrict: true, Payload: map[string]any{"split": "train"}},
		{ID: "b", GroupValues: []string{"speaker=s1", "environment=room2"}, GroupStrict: true, Payload: map[string]any{"split": "heldout"}},
	}
	coalesceGroups(rows)
	_, _, err := assignSplits(rows, SplitSpec{Field: "split", Ratios: map[string]float64{"train": 0.5, "heldout": 0.5}})
	if err == nil || !strings.Contains(err.Error(), "crosses explicit splits") {
		t.Fatalf("expected explicit split leakage error, got %v", err)
	}
}

func TestRejectModeFailsOnSensitiveSpan(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "rows.jsonl"), []byte(`{"id":"1","repo":"a","text":"contact me at alice@example.com"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := testSpec(t, dir, sourceDir, filepath.Join(dir, "out"))
	spec.Scrub.Mode = "reject"
	_, report, err := Build(spec, time.Now().UTC())
	if err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("expected reject error, got %v", err)
	}
	if report.RejectedKinds["email"] != 1 {
		t.Fatalf("rejected kinds = %+v", report.RejectedKinds)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "out", "dataset.json")); !os.IsNotExist(statErr) {
		t.Fatal("dataset manifest was written despite a rejected build")
	}
}

func TestRedactModeReplacesSpan(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"id":"1","repo":"a","text":"contact me at alice@example.com"}` + "\n" +
		`{"id":"2","repo":"a","text":"a clean row"}` + "\n"
	if err := os.WriteFile(filepath.Join(sourceDir, "rows.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := testSpec(t, dir, sourceDir, filepath.Join(dir, "out"))
	spec.Scrub.Mode = "redact"
	spec.Split.Strategy = "row_hash"
	manifest, report, err := Build(spec, time.Now().UTC())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if report.Redactions["email"] != 1 {
		t.Fatalf("redactions = %+v", report.Redactions)
	}
	if !manifest.Scrub.PIIRemoved || !manifest.Scrub.SecretsRemoved {
		t.Fatalf("scrub facts not set: %+v", manifest.Scrub)
	}
	var found bool
	for _, split := range manifest.Splits {
		for _, file := range split.Files {
			for _, row := range readJSONL(t, file.Path) {
				text, _ := row["text"].(string)
				if strings.Contains(text, "alice@example.com") {
					t.Fatalf("email survived redaction: %s", text)
				}
				if strings.Contains(text, "REDACTED:email") {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("redaction token missing from output")
	}
}

func TestSpecRequiresLicenseReview(t *testing.T) {
	dir := t.TempDir()
	spec := testSpec(t, dir, dir, filepath.Join(dir, "out"))
	spec.Scrub.LicenseReviewed = false
	if err := validateSpec(spec); err == nil {
		t.Fatal("spec without license review was accepted")
	}
}

func TestOverlapGroupingRequiresExplicitIdentityFields(t *testing.T) {
	dir := t.TempDir()
	spec := testSpec(t, dir, dir, filepath.Join(dir, "out"))
	spec.Sources[0].GroupFields = nil
	spec.Sources[0].GroupMode = "overlap"
	if err := validateSpec(spec); err == nil || !strings.Contains(err.Error(), "without group_fields") {
		t.Fatalf("expected overlap grouping without fields to fail, got %v", err)
	}
	spec.Sources[0].GroupFields = []string{"speaker", "environment"}
	if err := validateSpec(spec); err != nil {
		t.Fatalf("valid overlap grouping rejected: %v", err)
	}
}

func TestPrepartitionedTrainingOnlyDatasetDoesNotRequireLocalHeldout(t *testing.T) {
	dir := t.TempDir()
	spec := testSpec(t, dir, dir, filepath.Join(dir, "out"))
	spec.Split = SplitSpec{Field: "partition", Ratios: map[string]float64{"train": 1}}
	if err := validateSpec(spec); err != nil {
		t.Fatalf("curated training-only dataset rejected: %v", err)
	}
	spec.Split.Field = ""
	if err := validateSpec(spec); err == nil || !strings.Contains(err.Error(), "heldout") {
		t.Fatalf("hash-assigned dataset without heldout should fail, got %v", err)
	}
}

func TestAssignSplitsRebalancesTinyDataset(t *testing.T) {
	rows := []inputRow{
		{ID: "1", Group: "a"}, {ID: "2", Group: "b"}, {ID: "3", Group: "c"},
	}
	assignments, rebalanced, err := assignSplits(rows, SplitSpec{Ratios: map[string]float64{"train": 0.999, "heldout": 0.001}})
	if err != nil {
		t.Fatalf("assignSplits: %v", err)
	}
	seen := map[string]bool{}
	for _, split := range assignments {
		seen[split] = true
	}
	if !seen["train"] || !seen["heldout"] {
		t.Fatalf("both splits were not populated: %+v", assignments)
	}
	if len(rebalanced) == 0 {
		t.Fatal("expected a rebalance record")
	}
}

func TestScanCreditCardUsesLuhn(t *testing.T) {
	findings := ScanText("card 4111 1111 1111 1111 and junk 1234 5678 9012 3456")
	kinds := CountFindings(findings)
	if kinds["credit_card"] != 1 {
		t.Fatalf("credit card findings = %+v", kinds)
	}
	if !strings.Contains(DescribeFindings(findings), "credit_card=1") {
		t.Fatalf("unexpected summary: %s", DescribeFindings(findings))
	}
}

func TestBuildPinsMediaFilesAndHonorsExplicitSplitField(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	images := []string{"red.png", "blue.png", "green.png", "heldout.png"}
	for _, name := range images {
		if err := os.WriteFile(filepath.Join(sourceDir, name), []byte("image:"+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rows := []string{
		`{"id":"a","split":"train","image":"red.png","text":"same caption"}`,
		`{"id":"b","split":"train","image":"blue.png","text":"same caption"}`,
		`{"id":"c","split":"train","image":"green.png","text":"same caption"}`,
		`{"id":"d","split":"heldout","image":"heldout.png","text":"same caption"}`,
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "rows.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := testSpec(t, dir, sourceDir, filepath.Join(dir, "dataset"))
	spec.Split = SplitSpec{Ratios: map[string]float64{"train": 0.75, "heldout": 0.25}, Field: "split"}
	spec.PinFields = []string{"image"}
	manifest, report, err := Build(spec, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if err := modelvariant.ValidateDataset(manifest); err != nil {
		t.Fatalf("manifest invalid: %v", err)
	}
	if report.PinnedFiles != 4 {
		t.Fatalf("pinned files = %d, want 4", report.PinnedFiles)
	}
	if report.Duplicates != 0 || report.RowsWritten != 4 {
		t.Fatalf("rows written=%d duplicates=%d; pinned media must be row identity", report.RowsWritten, report.Duplicates)
	}
	for name, wantRows := range map[string]int{"train": 3, "heldout": 1} {
		split, ok := manifest.Splits[name]
		if !ok {
			t.Fatalf("%s split missing", name)
		}
		// One JSONL manifest plus the referenced images.
		if len(split.Files) != wantRows+1 {
			t.Fatalf("%s split has %d files, want %d", name, len(split.Files), wantRows+1)
		}
		for _, file := range split.Files {
			if file.Bytes <= 0 || len(file.SHA256) != 64 {
				t.Fatalf("%s has an incomplete pin: %+v", name, file)
			}
		}
	}
}

func TestBuildRejectsMissingPinField(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "rows.jsonl"), []byte(`{"id":"a","split":"train","image":"missing.png"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := testSpec(t, dir, sourceDir, filepath.Join(dir, "dataset"))
	spec.Split = SplitSpec{Ratios: map[string]float64{"train": 0.5, "heldout": 0.5}, Field: "split"}
	spec.PinFields = []string{"image"}
	if _, _, err := Build(spec, time.Now().UTC()); err == nil {
		t.Fatal("expected a missing pinned file to fail the build")
	}
}

func testSpec(t *testing.T, dir, sourceDir, out string) Spec {
	t.Helper()
	rightsBody := []byte(`{"license":"Apache-2.0","reviewed":"2026-12-04"}`)
	rightsPath := filepath.Join(dir, "dataset-rights.json")
	if err := os.WriteFile(rightsPath, rightsBody, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(rightsBody)
	return Spec{
		Schema: SpecSchema, ID: "demo-dataset", Revision: strings.Repeat("a", 40),
		Source: "operator-owned traces", License: "Apache-2.0",
		Rights: modelvariant.RightsPin{
			Ref: rightsPath, SHA256: hex.EncodeToString(sum[:]), License: "Apache-2.0",
			Classification: "unrestricted", EvidenceURL: "https://example.invalid/license",
			Uses: []modelvariant.RightsUse{modelvariant.UseLocalInference},
		},
		OutputDir: out,
		Sources: []Source{{
			Path: sourceDir, Include: []string{"*.jsonl"}, Format: "jsonl",
			GroupFields: []string{"repo", "task_family"},
		}},
		Split: SplitSpec{Ratios: map[string]float64{"train": 0.5, "heldout": 0.5}, Salt: "test"},
		Scrub: ScrubSpec{Mode: "reject", LicenseReviewed: true, Reviewer: "operator"},
		Provenance: modelvariant.Provenance{
			SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04",
		},
	}
}

func readJSONL(t *testing.T, path string) []map[string]any {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]map[string]any, 0)
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}
