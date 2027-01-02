package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	gctsourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/source_distributions"
	sourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-repository/v1/source"
)

type recordingSourceReader struct {
	item             *sourcev1.Distribution
	contentsResponse *sourcev1.DistributionContentsResponse
	exportStream     VerifiedExportStream
	downloadErr      error
	unavailable      bool
	partial          bool
	calls            []string
}

func (f *recordingSourceReader) List(context.Context, string, string, int) ([]*sourcev1.Distribution, string, string, error) {
	f.calls = append(f.calls, "list")
	if f.unavailable {
		return nil, "scenario-to-repository", "unavailable", errors.New("owner offline")
	}
	return []*sourcev1.Distribution{f.item}, "scenario-to-repository", "current", nil
}
func (f *recordingSourceReader) Get(context.Context, string) (*sourcev1.Distribution, error) {
	f.calls = append(f.calls, "get")
	if f.unavailable {
		return nil, errors.New("owner offline")
	}
	return f.item, nil
}
func (f *recordingSourceReader) Contents(context.Context, string) (*sourcev1.DistributionContentsResponse, error) {
	f.calls = append(f.calls, "contents")
	if f.partial {
		return nil, errors.New("contents replica unavailable")
	}
	if f.contentsResponse != nil {
		return f.contentsResponse, nil
	}
	return &sourcev1.DistributionContentsResponse{Contents: []*sourcev1.DistributionContent{{Path: "api/main.go", Category: "application", Digest: "sha256:file"}}, Exclusions: []*sourcev1.DistributionExclusion{{Path: ".env", Category: "private material", SafeReason: "privacy policy"}}, RuntimeRequirements: []string{"postgres"}, SourceOfTruth: "scenario-to-repository", Freshness: "current"}, nil
}
func (f *recordingSourceReader) Handoff(context.Context, string) (*sourcev1.PublicationHandoffResponse, error) {
	f.calls = append(f.calls, "handoff")
	return &sourcev1.PublicationHandoffResponse{Status: "awaiting_human", ApprovalReference: "decision-1", ReadbackOracle: "exact manifest read-back"}, nil
}
func (f *recordingSourceReader) Drift(context.Context, string) (*sourcev1.DistributionDriftResponse, error) {
	f.calls = append(f.calls, "drift")
	return &sourcev1.DistributionDriftResponse{State: "destination_edits_detected", DestinationChanged: true, Actions: []string{"review independent edits"}}, nil
}
func (f *recordingSourceReader) Download(_ context.Context, artifactID, digest string) (VerifiedExportStream, error) {
	f.calls = append(f.calls, "download")
	if f.downloadErr != nil {
		return nil, f.downloadErr
	}
	if f.item == nil || f.item.GetArtifactId() != artifactID || f.item.GetArtifactDigest() != digest {
		return nil, errors.New("artifact identity mismatch")
	}
	return f.exportStream, nil
}

type fixtureExportStream struct {
	chunks []*sourcev1.ExportChunk
	err    error
	index  int
}

func (f *fixtureExportStream) Receive() bool {
	if f.index >= len(f.chunks) {
		return false
	}
	f.index++
	return true
}
func (f *fixtureExportStream) Msg() *sourcev1.ExportChunk { return f.chunks[f.index-1] }
func (f *fixtureExportStream) Err() error                 { return f.err }

func testDistribution() *sourcev1.Distribution {
	return &sourcev1.Distribution{DistributionId: "distribution-1", Scenario: "demo", TargetKind: "scenario", TargetId: "demo", LayoutProfile: sourceMirrorVrooliWorkspaceSlice, SourceDigest: "sha256:source", ClosureDigest: "sha256:closure", RecipeDigest: "sha256:recipe", PolicyDigest: "sha256:policy", ArtifactId: "artifact-1", ArtifactDigest: "sha256:artifact", VerificationStatus: "passed", VerificationReceipt: "receipt-1", DeploymentManagerDecision: "decision-1", PublicationStatus: "awaiting_human", DestinationReference: "operator/repo", SourceOfTruth: "scenario-to-repository", Freshness: "current", DriftState: "up_to_date"}
}

func TestSourceDistributionConnectListProjectsExactIdentity(t *testing.T) {
	fake := &recordingSourceReader{item: testDistribution()}
	srv := &Server{sourceDistributions: fake}
	resp, err := (sourceDistributionConnectServer{server: srv}).ListDistributions(context.Background(), connect.NewRequest(&gctsourcev1.ListDistributionsRequest{Scenario: "demo", RepositoryContext: "repo-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Msg.GetAvailable() || len(resp.Msg.GetDistributions()) != 1 || resp.Msg.GetDistributions()[0].GetClosureDigest() != "sha256:closure" || resp.Msg.GetDistributions()[0].GetDeploymentManagerDecision() != "decision-1" || resp.Msg.GetDistributions()[0].GetTargetKind() != "scenario" || resp.Msg.GetDistributions()[0].GetTargetId() != "demo" {
		t.Fatalf("unexpected typed list response: %+v", resp.Msg)
	}
	if len(fake.calls) != 1 || fake.calls[0] != "list" {
		t.Fatalf("unexpected owner calls: %v", fake.calls)
	}
}

func TestSourceDistributionConnectDetailKeepsApprovalPublicationAndDriftSeparate(t *testing.T) {
	fake := &recordingSourceReader{item: testDistribution()}
	srv := &Server{sourceDistributions: fake}
	resp, err := (sourceDistributionConnectServer{server: srv}).GetDistributionDetails(context.Background(), connect.NewRequest(&gctsourcev1.GetDistributionDetailsRequest{DistributionId: "distribution-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Msg.GetAvailable() || resp.Msg.GetDistribution().GetPublicationStatus() != "awaiting_human" || resp.Msg.GetDistribution().GetDeploymentManagerDecision() != "decision-1" || resp.Msg.GetDrift().GetState() != "destination_edits_detected" || resp.Msg.GetExclusions()[0].GetCategory() != "private material" {
		t.Fatalf("typed detail lost independent evidence: %+v", resp.Msg)
	}
	if len(fake.calls) != 4 {
		t.Fatalf("expected owner read set, got %v", fake.calls)
	}
}

func TestSourceDistributionConnectUnavailableIsTypedAndNonMutating(t *testing.T) {
	fake := &recordingSourceReader{unavailable: true}
	srv := &Server{sourceDistributions: fake}
	_, err := (sourceDistributionConnectServer{server: srv}).ListDistributions(context.Background(), connect.NewRequest(&gctsourcev1.ListDistributionsRequest{}))
	if connect.CodeOf(err) != connect.CodeUnavailable || err == nil || !strings.Contains(err.Error(), "owner offline") || len(fake.calls) != 1 || fake.calls[0] != "list" {
		t.Fatalf("unexpected unavailable result: err=%v calls=%v", err, fake.calls)
	}
}

func TestSourceDistributionConnectPreservesPartialEvidenceReason(t *testing.T) {
	fake := &recordingSourceReader{item: testDistribution(), partial: true}
	resp, err := (sourceDistributionConnectServer{server: &Server{sourceDistributions: fake}}).GetDistributionDetails(context.Background(), connect.NewRequest(&gctsourcev1.GetDistributionDetailsRequest{DistributionId: "distribution-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Msg.GetAvailable() || resp.Msg.GetUnavailableReason() != "contents unavailable: contents replica unavailable" || len(resp.Msg.GetContents()) != 0 {
		t.Fatalf("partial read hid its missing evidence: %+v", resp.Msg)
	}
}

func TestCopyVerifiedExportChecksChunkSequenceAndDigest(t *testing.T) {
	data := []byte("verified archive bytes")
	sum := sha256.Sum256(data)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	stream := &fixtureExportStream{chunks: []*sourcev1.ExportChunk{
		{Offset: 0, Data: data[:8]},
		{Offset: 8, Data: data[8:]},
		{Offset: uint64(len(data)), Complete: true, ArchiveDigest: digest},
	}}
	var destination bytes.Buffer
	written, err := CopyVerifiedExport(stream, digest, &destination)
	if err != nil || written != int64(len(data)) || !bytes.Equal(destination.Bytes(), data) {
		t.Fatalf("copy = %d, %v, bytes=%q", written, err, destination.Bytes())
	}

	badOffset := &fixtureExportStream{chunks: []*sourcev1.ExportChunk{{Offset: 1, Data: data}, {Offset: uint64(len(data)), Complete: true, ArchiveDigest: digest}}}
	if _, err := CopyVerifiedExport(badOffset, digest, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "offset mismatch") {
		t.Fatalf("bad offset accepted: %v", err)
	}
	missingTerminal := &fixtureExportStream{chunks: []*sourcev1.ExportChunk{{Offset: 0, Data: data}}}
	if _, err := CopyVerifiedExport(missingTerminal, digest, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "without a terminal frame") {
		t.Fatalf("missing terminal accepted: %v", err)
	}
	wrongDigest := &fixtureExportStream{chunks: []*sourcev1.ExportChunk{{Offset: 0, Data: data}, {Offset: uint64(len(data)), Complete: true, ArchiveDigest: "sha256:wrong"}}}
	if _, err := CopyVerifiedExport(wrongDigest, digest, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("wrong digest accepted: %v", err)
	}
}

func TestStageVerifiedSourceExportChecksOwnerEvidenceAndCleansPrivateSnapshot(t *testing.T) {
	content := []byte("package main\n")
	fileSum := sha256.Sum256(content)
	fileDigest := hex.EncodeToString(fileSum[:])
	type manifestFile struct {
		Path       string `json:"path"`
		SHA256     string `json:"sha256"`
		Mode       uint32 `json:"mode"`
		SourcePath string `json:"sourcePath"`
		SizeBytes  int64  `json:"sizeBytes"`
	}
	manifest, err := json.Marshal(struct {
		SchemaVersion int            `json:"schemaVersion"`
		Files         []manifestFile `json:"files"`
	}{1, []manifestFile{{Path: "api/main.go", SHA256: fileDigest, Mode: 0o644, SourcePath: "scenarios/demo/api/main.go", SizeBytes: int64(len(content))}}})
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(gz)
	for _, entry := range []struct {
		name string
		data []byte
	}{{"api/main.go", content}, {"SOURCE-MANIFEST.json", manifest}} {
		if err := tarWriter.WriteHeader(&tar.Header{Name: entry.name, Mode: 0o644, Size: int64(len(entry.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarWriter.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	archiveSum := sha256.Sum256(archive.Bytes())
	archiveDigest := "sha256:" + hex.EncodeToString(archiveSum[:])
	archiveBytes := archive.Bytes()
	fake := &recordingSourceReader{
		item:             &sourcev1.Distribution{DistributionId: "distribution-1", ArtifactId: "artifact-1", ArtifactDigest: archiveDigest, VerificationStatus: "passed", VerificationReceipt: "receipt-1"},
		contentsResponse: &sourcev1.DistributionContentsResponse{DistributionId: "distribution-1", Contents: []*sourcev1.DistributionContent{{Path: "api/main.go", Digest: fileDigest, SizeBytes: uint64(len(content))}}},
		exportStream:     &fixtureExportStream{chunks: []*sourcev1.ExportChunk{{Offset: 0, Data: archiveBytes}, {Offset: uint64(len(archiveBytes)), Complete: true, ArchiveDigest: archiveDigest}}},
	}
	staged, err := (&Server{sourceDistributions: fake}).StageVerifiedSourceExport(context.Background(), "distribution-1")
	if err != nil {
		t.Fatal(err)
	}
	privateRoot := staged.privateRoot
	got, err := os.ReadFile(filepath.Join(staged.Root, "api", "main.go"))
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("staged file = %q, %v", got, err)
	}
	if err := staged.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(privateRoot); !os.IsNotExist(err) {
		t.Fatalf("private snapshot remains after close: %v", err)
	}
	if strings.Join(fake.calls, ",") != "get,contents,download" {
		t.Fatalf("source owner calls = %v", fake.calls)
	}
}
