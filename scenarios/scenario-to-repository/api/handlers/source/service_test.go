package source

import (
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	_ "modernc.org/sqlite"
	domain "scenario-to-repository/internal/source"

	"github.com/stretchr/testify/require"
	sourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-repository/v1/source"
)

func TestSQLiteStoreRetainsArtifactAndDistributionIdentity(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(domain.Schema())
	require.NoError(t, err)
	store := NewSQLiteStore(db)
	ctx := context.Background()
	artifact := domain.Artifact{ArtifactID: "artifact-1", ArchiveDigest: "sha256:archive", Status: "assembled"}
	require.NoError(t, store.saveArtifact(ctx, artifact))
	gotArtifact, ok, err := store.loadArtifact(ctx, artifact.ArtifactID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, artifact, gotArtifact)
	distribution := domain.Distribution{DistributionID: "distribution-1", ArtifactID: artifact.ArtifactID, UpdatedAt: time.Now().UTC()}
	require.NoError(t, store.saveDistribution(ctx, distribution))
	gotDistribution, ok, err := store.loadDistribution(ctx, distribution.DistributionID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, distribution, gotDistribution)
}

func TestAnalyzeClosureAcceptsTypedResourceTargetAndIncludesItsSource(t *testing.T) {
	root := t.TempDir()
	resourceDir := filepath.Join(root, "resources", "cache")
	require.NoError(t, os.MkdirAll(resourceDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(resourceDir, "resource.json"), []byte(`{"name":"cache"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(resourceDir, "cache.go"), []byte("package cache\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(resourceDir, "go.mod"), []byte("module example.com/cache\n\ngo 1.26.0\n"), 0o644))
	handler := NewHandler(NewStore(), t.TempDir(), log.Default())
	response, err := handler.AnalyzeClosure(context.Background(), connect.NewRequest(&sourcev1.AnalyzeClosureRequest{
		SourceRoot: root,
		TargetKind: "resource",
		TargetId:   "cache",
	}))
	require.NoError(t, err)
	require.Len(t, response.Msg.Closure.GetSourceTargets(), 1)
	require.Equal(t, "resource", response.Msg.Closure.GetSourceTargets()[0].GetKind())
	require.Equal(t, "cache", response.Msg.Closure.GetSourceTargets()[0].GetId())
	paths := map[string]bool{}
	for _, file := range response.Msg.Closure.GetFiles() {
		paths[file.GetExportPath()] = true
	}
	require.True(t, paths["resources/cache/resource.json"])
	require.True(t, paths["resources/cache/cache.go"])
	assembled, err := handler.AssembleExport(context.Background(), connect.NewRequest(&sourcev1.AssembleExportRequest{
		SourceRoot:   root,
		SourceDigest: response.Msg.Closure.GetSourceDigest(),
		TargetKind:   "resource",
		TargetId:     "cache",
	}))
	require.NoError(t, err)
	require.NotEmpty(t, assembled.Msg.Artifact.GetArtifactId())
	require.Equal(t, domain.LayoutProfileVrooliWorkspaceSlice, assembled.Msg.Artifact.GetLayoutProfile())
	distributions, err := handler.store.listDistributions(context.Background(), "", 10)
	require.NoError(t, err)
	require.Len(t, distributions, 1)
	require.Equal(t, "resource", distributions[0].TargetKind)
	require.Equal(t, "cache", distributions[0].TargetID)
	require.Equal(t, domain.LayoutProfileVrooliWorkspaceSlice, distributions[0].LayoutProfile)

	require.NoError(t, os.WriteFile(filepath.Join(resourceDir, "cache.go"), []byte("package cache\n// changed\n"), 0o644))
	_, err = handler.AnalyzeClosure(context.Background(), connect.NewRequest(&sourcev1.AnalyzeClosureRequest{
		SourceRoot:   root,
		SourceDigest: response.Msg.Closure.GetSourceDigest(),
		TargetKind:   "resource",
		TargetId:     "cache",
	}))
	require.ErrorIs(t, err, domain.ErrSourceChanged)
}

func TestListSourceTargetsUsesRepositoryContractAndFiltersKinds(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	root := fixture.Root
	write := func(path, content string) {
		t.Helper()
		absolute := filepath.Join(root, filepath.FromSlash(path))
		require.NoError(t, os.MkdirAll(filepath.Dir(absolute), 0o755))
		require.NoError(t, os.WriteFile(absolute, []byte(content), 0o644))
	}
	write("scenarios/sample/.vrooli/service.json", `{}`)
	write("resources/sample/resource.json", `{"name":"sample"}`)
	write("resources/incomplete/README.md", "not a canonical resource")
	handler := NewHandlerAtRoot(NewStore(), t.TempDir(), log.Default(), root)
	response, err := handler.ListSourceTargets(context.Background(), connect.NewRequest(&sourcev1.ListSourceTargetsRequest{Query: "sam", Limit: 500}))
	require.NoError(t, err)
	require.Len(t, response.Msg.Targets, 2)
	require.Equal(t, "resource:sample", response.Msg.Targets[0].GetKind()+":"+response.Msg.Targets[0].GetId())
	require.Equal(t, "scenario:sample", response.Msg.Targets[1].GetKind()+":"+response.Msg.Targets[1].GetId())

	resources, err := handler.ListSourceTargets(context.Background(), connect.NewRequest(&sourcev1.ListSourceTargetsRequest{Kind: "resource", Limit: 500}))
	require.NoError(t, err)
	require.Len(t, resources.Msg.Targets, 1)
	require.Equal(t, "resource", resources.Msg.Targets[0].GetKind())
}

func TestScenarioExportIncludesDeclaredResourceClosureAtCanonicalPaths(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	root := fixture.Root
	write := func(path, content string) {
		t.Helper()
		absolute := filepath.Join(root, filepath.FromSlash(path))
		require.NoError(t, os.MkdirAll(filepath.Dir(absolute), 0o755))
		require.NoError(t, os.WriteFile(absolute, []byte(content), 0o644))
	}
	write("scenarios/worker/.vrooli/service.json", `{"service":{"name":"worker"},"dependencies":{"resources":{"cache":{"required":true}}}}`)
	write("scenarios/worker/main.py", "def run(): return True\n")
	write("resources/cache/resource.json", `{"name":"cache"}`)
	write("resources/cache/cache.py", "def get(key): return key\n")
	handler := NewHandlerAtRoot(NewStore(), t.TempDir(), log.Default(), root)

	closure, err := handler.AnalyzeClosure(context.Background(), connect.NewRequest(&sourcev1.AnalyzeClosureRequest{
		TargetKind: "scenario",
		TargetId:   "worker",
	}))
	require.NoError(t, err)
	paths := map[string]bool{}
	for _, file := range closure.Msg.Closure.GetFiles() {
		paths[file.GetExportPath()] = true
	}
	require.True(t, paths["scenarios/worker/main.py"])
	require.True(t, paths["resources/cache/resource.json"])
	require.True(t, paths["resources/cache/cache.py"])
	require.Empty(t, closure.Msg.Closure.GetUnresolved())

	assembled, err := handler.AssembleExport(context.Background(), connect.NewRequest(&sourcev1.AssembleExportRequest{
		TargetKind:   "scenario",
		TargetId:     "worker",
		SourceDigest: closure.Msg.Closure.GetSourceDigest(),
	}))
	require.NoError(t, err)
	verified, err := handler.VerifyExport(context.Background(), connect.NewRequest(&sourcev1.VerifyExportRequest{
		ArtifactId:            assembled.Msg.Artifact.GetArtifactId(),
		ExpectedArchiveDigest: assembled.Msg.Artifact.GetArchiveDigest(),
	}))
	require.NoError(t, err)
	require.Equal(t, "passed", verified.Msg.GetStatus())
	require.Empty(t, verified.Msg.GetFailures())
}

func TestAssembleExportRefusesUnresolvedLocalModuleClosure(t *testing.T) {
	root := t.TempDir()
	write := func(relative, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(relative))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	write("scenarios/demo/.vrooli/service.json", `{"service":{"name":"demo"},"components":{"api":{"build":{"kind":"go_module","dir":"api","entry":"."}}}}`)
	write("scenarios/demo/api/go.mod", "module example.com/demo\n\ngo 1.26.0\n\nrequire example.com/vrooli v0.0.0\n\nreplace example.com/vrooli => ../../..\n")
	write("scenarios/demo/api/main.go", "package main\n\nimport \"example.com/vrooli/packages/missing\"\n\nfunc main() { missing.Use() }\n")
	write("go.mod", "module example.com/vrooli\n\ngo 1.26.0\n")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")

	handler := NewHandler(NewStore(), t.TempDir(), log.Default())
	closure, err := handler.AnalyzeClosure(context.Background(), connect.NewRequest(&sourcev1.AnalyzeClosureRequest{
		SourceRoot: root, TargetKind: "scenario", TargetId: "demo",
	}))
	require.NoError(t, err)
	require.NotEmpty(t, closure.Msg.Closure.GetUnresolved())
	_, err = handler.AssembleExport(context.Background(), connect.NewRequest(&sourcev1.AssembleExportRequest{
		SourceRoot: root, TargetKind: "scenario", TargetId: "demo",
	}))
	require.Error(t, err)
	require.Contains(t, err.Error(), "unresolved source closure obligation")
}

func TestDownloadVerifiedExportStreamsExactBoundedArtifact(t *testing.T) {
	ctx := context.Background()
	handler, artifact := verifiedExportFixture(t, "passed")
	var err error
	var received []byte
	var nextOffset uint64
	complete := false
	err = handler.downloadVerifiedExport(ctx, &sourcev1.DownloadVerifiedExportRequest{ArtifactId: artifact.ArtifactID, ExpectedArchiveDigest: artifact.ArchiveDigest}, func(chunk *sourcev1.ExportChunk) error {
		require.Equal(t, nextOffset, chunk.GetOffset())
		if chunk.GetComplete() {
			complete = true
			require.Empty(t, chunk.GetData())
			require.Equal(t, artifact.ArchiveDigest, chunk.GetArchiveDigest())
			return nil
		}
		require.NotEmpty(t, chunk.GetData())
		received = append(received, chunk.GetData()...)
		nextOffset += uint64(len(chunk.GetData()))
		return nil
	})
	require.NoError(t, err)
	require.True(t, complete)
	want, err := os.ReadFile(artifact.ArchivePath)
	require.NoError(t, err)
	require.Equal(t, want, received)
}

func TestDownloadVerifiedExportRequiresCurrentOwnerVerification(t *testing.T) {
	ctx := context.Background()
	handler, artifact := verifiedExportFixture(t, "pending")
	var err error
	err = handler.downloadVerifiedExport(ctx, &sourcev1.DownloadVerifiedExportRequest{ArtifactId: artifact.ArtifactID, ExpectedArchiveDigest: artifact.ArchiveDigest}, func(*sourcev1.ExportChunk) error { return nil })
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

func TestDownloadVerifiedExportRefusesDigestMismatchAndChangedArchive(t *testing.T) {
	ctx := context.Background()
	handler, artifact := verifiedExportFixture(t, "passed")
	sent := 0
	err := handler.downloadVerifiedExport(ctx, &sourcev1.DownloadVerifiedExportRequest{ArtifactId: artifact.ArtifactID, ExpectedArchiveDigest: "sha256:wrong"}, func(*sourcev1.ExportChunk) error { sent++; return nil })
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Zero(t, sent)

	require.NoError(t, os.WriteFile(artifact.ArchivePath, []byte("changed after verification"), 0o600))
	err = handler.downloadVerifiedExport(ctx, &sourcev1.DownloadVerifiedExportRequest{ArtifactId: artifact.ArtifactID, ExpectedArchiveDigest: artifact.ArchiveDigest}, func(*sourcev1.ExportChunk) error { sent++; return nil })
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Zero(t, sent)
}

func verifiedExportFixture(t *testing.T, verificationStatus string) (*Handler, domain.Artifact) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("scenario source"), 0o644))
	closure, err := domain.AnalyzeClosure(root, "demo", "sha256:source")
	require.NoError(t, err)
	artifact, err := domain.Assemble(root, filepath.Join(t.TempDir(), "demo.tar.gz"), closure, domain.Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true})
	require.NoError(t, err)
	verification, err := domain.VerifyArchive(artifact)
	require.NoError(t, err)
	require.Equal(t, "passed", verification.Status)
	distribution := domain.Distribution{DistributionID: "distribution-" + artifact.ArtifactID, ArtifactID: artifact.ArtifactID, ArtifactDigest: artifact.ArchiveDigest, VerificationStatus: verificationStatus, UpdatedAt: time.Now().UTC()}
	if verificationStatus == "passed" {
		distribution.VerificationReceipt = verification.ReceiptDigest
	}
	store := NewStore()
	require.NoError(t, store.saveArtifact(ctx, artifact))
	require.NoError(t, store.saveDistribution(ctx, distribution))
	return NewHandler(store, t.TempDir(), log.Default()), artifact
}
