package executionevidence

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestWriterStreamsArtifactAndPublishesValidatedManifest(t *testing.T) {
	root := t.TempDir()
	writer, err := NewWriter(root)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	findings, err := writer.StreamArtifact(context.Background(), "findings", "findings.document", "details/findings.ndjson", "application/x-ndjson", "security", strings.NewReader("one\ntwo\n"), 1024)
	if err != nil {
		t.Fatalf("StreamArtifact: %v", err)
	}
	if findings.SizeBytes != int64(len("one\ntwo\n")) || findings.SHA256 == "" {
		t.Fatalf("artifact reference = %#v", findings)
	}
	manifest := Manifest{
		SchemaVersion: SchemaVersion,
		RunID:         "run-1",
		Scenario:      "demo",
		CreatedAt:     time.Now().UTC(),
		Verdict:       "PASS",
		Findings:      findings,
		Phases: []PhaseSummary{{
			Name: "security", Status: "failed", FindingCount: 2, ObservationCount: intPointer(2), Findings: &findings,
		}},
	}
	if err := writer.WriteManifest(manifest); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ManifestFile)); err != nil {
		t.Fatalf("manifest was not published: %v", err)
	}
}

func TestWriterPreservesPreviouslyPublishedArtifactOnPathCollision(t *testing.T) {
	root := t.TempDir()
	writer, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	const relativePath = "details/findings.ndjson"
	first, err := writer.StreamArtifact(context.Background(), "findings", "findings.document", relativePath, "application/x-ndjson", "security", strings.NewReader("original findings\n"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.StreamArtifact(context.Background(), "findings", "findings.document", relativePath, "application/x-ndjson", "security", strings.NewReader("replacement findings\n"), 1024); !errors.Is(err, ErrArtifactConflict) {
		t.Fatalf("conflicting immutable artifact error = %v, want ErrArtifactConflict", err)
	}
	got, err := os.ReadFile(filepath.Join(root, relativePath))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original findings\n" {
		t.Fatalf("path collision replaced original user evidence: %q", got)
	}
	entries, err := os.ReadDir(filepath.Join(root, "details"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "findings.ndjson" {
		t.Fatalf("rejected replay left temporary evidence: %v", entries)
	}
	if first.SHA256 == "" {
		t.Fatal("first immutable reference lost its digest")
	}
}

func TestWriterAllowsExactArtifactReplay(t *testing.T) {
	root := t.TempDir()
	writer, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	const relativePath = "details/findings.ndjson"
	first, err := writer.StreamArtifact(context.Background(), "findings", "findings.document", relativePath, "application/x-ndjson", "security", strings.NewReader("same findings\n"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := writer.StreamArtifact(context.Background(), "findings", "findings.document", relativePath, "application/x-ndjson", "security", strings.NewReader("same findings\n"), 1024)
	if err != nil {
		t.Fatalf("exact immutable replay: %v", err)
	}
	if replayed.SizeBytes != first.SizeBytes || replayed.SHA256 != first.SHA256 {
		t.Fatalf("replayed reference = %#v, first = %#v", replayed, first)
	}
}

func intPointer(value int) *int { return &value }

func TestReadManifestDoesNotOpenDetailedArtifact(t *testing.T) {
	root := t.TempDir()
	writer, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := writer.StreamArtifact(context.Background(), "findings", "findings.document", "findings.json", "application/json", "", strings.NewReader(`{"phases":[]}`), 1024)
	if err != nil {
		t.Fatal(err)
	}
	want := Manifest{SchemaVersion: SchemaVersion, RunID: "run-1", Scenario: "demo", Verdict: "PASS", CreatedAt: time.Now().UTC(), Findings: findings, Phases: []PhaseSummary{{Name: "unit", Status: "passed"}}}
	if err := writer.WriteManifest(want); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(root, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifestBytes), `"observationCount"`) {
		t.Fatalf("unknown historical observation count must stay omitted: %s", manifestBytes)
	}
	if err := os.Remove(filepath.Join(root, "findings.json")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifest(root)
	if err != nil {
		t.Fatalf("ReadManifest: %v", err)
	}
	if got.RunID != want.RunID || got.Verdict != want.Verdict || len(got.Phases) != 1 {
		t.Fatalf("manifest = %#v", got)
	}
}

func TestWriterRejectsOversizedAndEscapingArtifactsWithoutPublishing(t *testing.T) {
	root := t.TempDir()
	writer, err := NewWriter(root)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	_, err = writer.StreamArtifact(context.Background(), "video", "workflow.video", "media/video.webm", "video/webm", "workflow", strings.NewReader("too-large"), 3)
	if !errors.Is(err, ErrArtifactTooLarge) {
		t.Fatalf("oversized error = %v, want ErrArtifactTooLarge", err)
	}
	if _, err := os.Stat(filepath.Join(root, "media", "video.webm")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized artifact published unexpectedly: %v", err)
	}
	_, err = writer.StreamArtifact(context.Background(), "escape", "workflow.video", "../escape.webm", "video/webm", "workflow", strings.NewReader("x"), 10)
	if !errors.Is(err, ErrCorruptEvidence) {
		t.Fatalf("escape error = %v, want ErrCorruptEvidence", err)
	}
}

func TestManifestRejectsCompetingFindingsOwners(t *testing.T) {
	canonical := ArtifactRef{ID: "findings", Kind: "findings.document", RelativePath: "details/findings.ndjson", SizeBytes: 1, SHA256: "abc"}
	other := ArtifactRef{ID: "other", Kind: "findings.document", RelativePath: "details/other.ndjson", SizeBytes: 1, SHA256: "def"}
	err := (Manifest{
		SchemaVersion: SchemaVersion, RunID: "run", Scenario: "demo", CreatedAt: time.Now(), Verdict: "FAIL", Findings: canonical,
		Phases: []PhaseSummary{{Name: "security", Status: "failed", Findings: &other}},
	}).Validate()
	if !errors.Is(err, ErrCorruptEvidence) {
		t.Fatalf("Validate error = %v, want ErrCorruptEvidence", err)
	}
}

func TestPresentationDetailsStayOutOfManifest(t *testing.T) {
	root := t.TempDir()
	w, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := w.StreamArtifact(context.Background(), "findings", "findings.document", "findings.json", "application/json", "", strings.NewReader("{}"), 10)
	if err != nil {
		t.Fatal(err)
	}
	detail := strings.Repeat("x", maxManifestBytes)
	p := &commonv1.PhasePresentation{NextAction: "Repair", Capabilities: []*commonv1.PhaseCapabilityPresentation{{Id: "security", BlockingFindingCodes: []string{"G101"}, Findings: []*commonv1.PhasePresentationFinding{{Message: detail}}}}}
	m := Manifest{SchemaVersion: SchemaVersion, RunID: "run", Scenario: "demo", CreatedAt: time.Now(), Verdict: "FAIL", Findings: ref, Phases: []PhaseSummary{{Name: "security", Status: "failed", FindingCount: 1, Findings: &ref, PhasePresentation: p}}}
	check := func() {
		t.Helper()
		got, err := ReadManifest(root)
		if err != nil {
			t.Fatal(err)
		}
		phase := got.Phases[0]
		summary := phase.PhasePresentation
		cap := summary.Capabilities[0]
		if phase.FindingCount != 1 || *phase.Findings != ref || summary.NextAction != "Repair" || cap.Id != "security" || cap.BlockingFindingCodes[0] != "G101" || len(cap.Findings) != 0 {
			t.Fatal("unexpected summary or findings reference")
		}
	}
	legacy, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.ManifestPath(), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	check()
	if err := w.WriteManifest(m); err != nil {
		t.Fatal(err)
	}
	if len(m.Phases[0].PhasePresentation.Capabilities[0].Findings) != 1 {
		t.Fatal("writer mutated detailed evidence")
	}
	if info, err := os.Stat(w.ManifestPath()); err != nil || info.Size() > 4096 {
		t.Fatal("index contains detail", err)
	}
	p.NextAction = detail
	if err := w.WriteManifest(m); !errors.Is(err, ErrArtifactTooLarge) {
		t.Fatalf("oversized write: %v", err)
	}
	check()
	oversized, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.ManifestPath(), oversized, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(root); !errors.Is(err, ErrArtifactTooLarge) {
		t.Fatalf("oversized read: %v", err)
	}
}
