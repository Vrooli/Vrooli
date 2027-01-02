package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/policygate"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/cli-core/cliutil"
	source_mirror "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/source_mirror"
	sourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-repository/v1/source"
)

type mirrorManifestFile struct {
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	Mode       uint32 `json:"mode"`
	SourcePath string `json:"sourcePath"`
	SizeBytes  int64  `json:"sizeBytes"`
}

type mirrorManifest struct {
	SchemaVersion int                  `json:"schemaVersion"`
	LayoutProfile string               `json:"layoutProfile"`
	Files         []mirrorManifestFile `json:"files"`
}

type repeatableMirrorReader struct {
	*recordingSourceReader
	archive []byte
}

func (r *repeatableMirrorReader) Download(_ context.Context, artifactID, digest string) (VerifiedExportStream, error) {
	if r.item == nil || r.item.GetArtifactId() != artifactID || r.item.GetArtifactDigest() != digest {
		return nil, os.ErrNotExist
	}
	r.calls = append(r.calls, "download")
	data := append([]byte(nil), r.archive...)
	return &fixtureExportStream{chunks: []*sourcev1.ExportChunk{
		{Offset: 0, Data: data},
		{Offset: uint64(len(data)), Complete: true, ArchiveDigest: digest},
	}}, nil
}

// [REQ:GCT-P1-012] Fake-backed end-to-end mirror flow: plan is read-only,
// unresolved closure blocks confirmation, a verified human intent is required,
// and apply is read back from the temporary destination.
func TestSourceMirrorConnectWritesOnlyAfterBoundHumanConfirmation(t *testing.T) {
	ctx := context.Background()
	content := []byte("package demo\n")
	fileSum := sha256.Sum256(content)
	fileDigest := hex.EncodeToString(fileSum[:])
	manifest, err := json.Marshal(mirrorManifest{SchemaVersion: 1, LayoutProfile: sourceMirrorVrooliWorkspaceSlice, Files: []mirrorManifestFile{{
		Path: "scenarios/demo/api/main.go", SHA256: fileDigest, Mode: 0o644,
		SourcePath: "scenarios/demo/api/main.go", SizeBytes: int64(len(content)),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(gz)
	for _, entry := range []struct {
		name string
		data []byte
	}{{"scenarios/demo/api/main.go", content}, {"SOURCE-MANIFEST.json", manifest}} {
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
	distribution := testDistribution()
	distribution.ArtifactDigest = archiveDigest
	reader := &repeatableMirrorReader{
		recordingSourceReader: &recordingSourceReader{
			item: distribution,
			contentsResponse: &sourcev1.DistributionContentsResponse{
				DistributionId:        distribution.GetDistributionId(),
				Contents:              []*sourcev1.DistributionContent{{Path: "scenarios/demo/api/main.go", Digest: fileDigest, SizeBytes: uint64(len(content))}},
				UnresolvedObligations: []string{"unresolved local dependency: packages/shared"},
				RuntimeRequirements:   []string{"go"},
			},
		},
		archive: archive.Bytes(),
	}

	db := databasetest.OpenSQLiteMemory(t)
	if err := ensureRepoSchema(db); err != nil {
		t.Fatal(err)
	}
	destination := t.TempDir()
	repoStore := NewSQLiteRepoStore(db)
	repoRecord, err := repoStore.Upsert(ctx, RepoRecord{Path: destination, Name: "destination"})
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	server := &Server{
		repos:               NewRepoService(repoStore, NewFakeGitRunner()),
		repoLock:            NewRepoLock(),
		sourceDistributions: reader,
		sourceMirrorStore:   NewSourceMirrorStore(db),
		intentService:       policygate.NewIntentService(policygate.NewMemoryIntentStore()).WithClock(func() time.Time { return clock }),
	}
	handler := &sourceMirrorConnectServer{server: server}
	human := policygate.WithPrincipal(ctx, policygate.Principal{Subject: "operator", Kind: cliutil.CallerKindHuman, Verified: true})
	request := connect.NewRequest(&source_mirror.PrepareMirrorRequest{
		DistributionId: distribution.GetDistributionId(), RepositoryId: strconv.FormatInt(repoRecord.ID, 10), DestinationPrefix: "exports/demo",
	})
	blocked, err := handler.PrepareMirror(human, request)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(destination, "exports", "demo", "scenarios", "demo", "api", "main.go")
	if blocked.Msg.GetState() != "prepared" || blocked.Msg.GetDestinationPrefix() != "exports/demo" || blocked.Msg.GetClosureDigest() != "sha256:closure" || len(blocked.Msg.GetFiles()) != 1 || blocked.Msg.GetFiles()[0].GetPath() != "exports/demo/scenarios/demo/api/main.go" || len(blocked.Msg.GetUnresolvedObligations()) != 1 {
		t.Fatalf("blocked mirror preview = %+v", blocked.Msg)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("preview wrote destination before confirmation: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(destination, "scenarios", "demo", "api", "main.go")); !os.IsNotExist(err) {
		t.Fatalf("preview wrote canonical paths outside the selected destination folder: %v", err)
	}
	if _, err := handler.ConfirmMirror(human, connect.NewRequest(&source_mirror.ConfirmMirrorRequest{OperationId: blocked.Msg.GetOperationId(), AcknowledgeUnresolved: true})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("confirmation bypassed unresolved dependency closure = %v", err)
	}
	principal, _ := policygate.PrincipalFromContext(human)
	legacyIntent, err := server.intentService.Issue(human, principal, policygate.IntentRequest{
		RepositoryID: blocked.Msg.GetRepositoryId(), Operation: sourceMirrorApplyOperation,
		ExpectedRevision: blocked.Msg.GetPlanDigest(), SubjectDigest: blocked.Msg.GetApprovalDigest(),
		PolicyVersion: "gct-source-mirror-v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handler.ApplyMirror(human, connect.NewRequest(&source_mirror.ApplyMirrorRequest{OperationId: blocked.Msg.GetOperationId(), IntentId: legacyIntent.ID})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("apply bypassed a pre-existing intent for unresolved dependency closure = %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("unresolved dependency preview wrote destination: %v", err)
	}
	reader.contentsResponse.UnresolvedObligations = nil
	prepared, err := handler.PrepareMirror(human, request)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := handler.ListMirrorOperations(human, connect.NewRequest(&source_mirror.ListMirrorOperationsRequest{
		DistributionId: distribution.GetDistributionId(), RepositoryId: blocked.Msg.GetRepositoryId(), PageSize: 1,
	}))
	if err != nil || len(listed.Msg.GetOperations()) != 1 || listed.Msg.GetNextPageToken() == "" {
		t.Fatalf("first filtered mirror history page = %+v, %v", listed, err)
	}
	if _, err := handler.ListMirrorOperations(policygate.WithPrincipal(ctx, policygate.Principal{Subject: "agent", Kind: cliutil.CallerKindVrooliAgent, Verified: true}), connect.NewRequest(&source_mirror.ListMirrorOperationsRequest{DistributionId: distribution.GetDistributionId()})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("agent mirror history error = %v", err)
	}
	secondPage, err := handler.ListMirrorOperations(human, connect.NewRequest(&source_mirror.ListMirrorOperationsRequest{
		DistributionId: distribution.GetDistributionId(), RepositoryId: blocked.Msg.GetRepositoryId(), PageSize: 1, PageToken: listed.Msg.GetNextPageToken(),
	}))
	if err != nil || len(secondPage.Msg.GetOperations()) != 1 || secondPage.Msg.GetOperations()[0].GetOperationId() == listed.Msg.GetOperations()[0].GetOperationId() {
		t.Fatalf("second filtered mirror history page = %+v, %v", secondPage, err)
	}
	if _, err := handler.ListMirrorOperations(human, connect.NewRequest(&source_mirror.ListMirrorOperationsRequest{
		DistributionId: distribution.GetDistributionId(), RepositoryId: "different-repo", PageSize: 1, PageToken: listed.Msg.GetNextPageToken(),
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("cross-filter mirror history token error = %v", err)
	}
	if _, err := handler.ConfirmMirror(policygate.WithPrincipal(ctx, policygate.Principal{Subject: "agent", Kind: cliutil.CallerKindVrooliAgent, Verified: true}), connect.NewRequest(&source_mirror.ConfirmMirrorRequest{OperationId: prepared.Msg.GetOperationId()})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("agent confirmation error = %v", err)
	}
	reader.item.ClosureDigest = "sha256:changed-closure"
	if _, err := handler.ConfirmMirror(human, connect.NewRequest(&source_mirror.ConfirmMirrorRequest{OperationId: prepared.Msg.GetOperationId()})); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("changed dependency closure confirmation error = %v", err)
	}
	reader.item.ClosureDigest = "sha256:closure"
	confirmed, err := handler.ConfirmMirror(human, connect.NewRequest(&source_mirror.ConfirmMirrorRequest{OperationId: prepared.Msg.GetOperationId()}))
	if err != nil || !confirmed.Msg.GetSingleUse() || confirmed.Msg.GetIntentId() == "" {
		t.Fatalf("human confirmation = %+v, %v", confirmed, err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("confirmation wrote destination before apply: %v", err)
	}
	reader.contentsResponse.UnresolvedObligations = []string{"unresolved local dependency: packages/another"}
	if _, err := handler.ApplyMirror(human, connect.NewRequest(&source_mirror.ApplyMirrorRequest{OperationId: prepared.Msg.GetOperationId(), IntentId: confirmed.Msg.GetIntentId()})); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("new unresolved dependency apply error = %v", err)
	}
	reader.contentsResponse.UnresolvedObligations = nil
	applied, err := handler.ApplyMirror(human, connect.NewRequest(&source_mirror.ApplyMirrorRequest{OperationId: prepared.Msg.GetOperationId(), IntentId: confirmed.Msg.GetIntentId()}))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("destination read-back = %q, %v", got, err)
	}
	if applied.Msg.GetState() != "applied" || len(applied.Msg.GetAppliedPaths()) != 1 || applied.Msg.GetManifestDigest() == "" {
		t.Fatalf("applied receipt = %+v", applied.Msg)
	}
	replayed, err := handler.ApplyMirror(human, connect.NewRequest(&source_mirror.ApplyMirrorRequest{OperationId: prepared.Msg.GetOperationId(), IntentId: confirmed.Msg.GetIntentId()}))
	if err != nil || replayed.Msg.GetState() != "applied" || len(replayed.Msg.GetAppliedPaths()) != 1 {
		t.Fatalf("idempotent apply = %+v, %v", replayed, err)
	}
}
