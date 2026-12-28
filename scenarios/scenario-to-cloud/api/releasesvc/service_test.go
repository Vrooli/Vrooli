package releasesvc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/release"

	"github.com/vrooli/vrooli/packages/cloudrelease"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases/releasesv1connect"
)

func writeFile(t *testing.T, root, rel string, contents []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rel), contents, 0o644); err != nil {
		t.Fatal(err)
	}
}

func liveRepoContract(t *testing.T) []byte {
	t.Helper()
	dir, _ := os.Getwd()
	for {
		if data, err := os.ReadFile(filepath.Join(dir, ".vrooli", "repo-contract.json")); err == nil {
			return data
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("live repo contract not found")
		}
		dir = parent
	}
}

func fixtureService(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, ".vrooli/repo-contract.json", liveRepoContract(t))
	writeFile(t, root, ".vrooli/service.json", []byte(`{"version":"2.0.0"}`))
	writeFile(t, root, "go.mod", []byte("module fixture\n\ngo 1.24.0\n"))
	writeFile(t, root, "scenarios/app/README.md", []byte("app\n"))
	native, _ := filepath.Abs(filepath.Join("..", "release", "testdata", "nativecli"))
	return New(Config{RepoRoot: root, StoreDir: t.TempDir(), NativeCLI: release.NativeCLIOptions{ModuleDir: native, Package: "."}, TrustMode: release.TrustDevelopmentLocal})
}

func fixtureManifest() domain.CloudManifest {
	return domain.CloudManifest{
		Version:      "1.0.0",
		Target:       domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10"}},
		Scenario:     domain.ManifestScenario{ID: "app"},
		Dependencies: domain.ManifestDependencies{Scenarios: []string{"app"}, ClosureDigest: "sha256:" + strings.Repeat("c", 64)},
		Bundle:       domain.ManifestBundle{Scenarios: []string{"app"}},
		Edge:         domain.ManifestEdge{Domain: "example.com"},
	}
}

// TestConnectReleasesServiceBuildsGetsAndVerifies [REQ:STC-P0-026] drives
// the typed surface end to end and proves failures carry the stable codes.
func TestConnectReleasesServiceBuildsGetsAndVerifies(t *testing.T) {
	svc := fixtureService(t)
	mux := http.NewServeMux()
	mux.Handle(svc.Handler())
	ts := httptest.NewServer(mux)
	defer ts.Close()
	client := releasesv1connect.NewReleasesServiceClient(http.DefaultClient, ts.URL)
	ctx := context.Background()

	manifest, err := ManifestStruct(fixtureManifest())
	if err != nil {
		t.Fatal(err)
	}
	built, err := client.BuildRelease(ctx, connect.NewRequest(&releasesv1.BuildReleaseRequest{Manifest: manifest, Goos: "linux", Goarch: "amd64"}))
	if err != nil {
		t.Fatalf("BuildRelease: %v", err)
	}
	rel := built.Msg.GetRelease()
	if built.Msg.GetSchemaVersion() != SchemaVersion || !cloudrelease.IsDigest(rel.GetReleaseDigest()) || !rel.GetComplete() {
		t.Fatalf("unexpected build response: %+v", built.Msg)
	}
	if rel.GetManifest().GetNativeCli().GetGoarch() != "amd64" || rel.GetInputs().GetProvenance().GetPolicy() != cloudrelease.PolicyDevelopmentLocalUnsigned {
		t.Fatalf("release projection incomplete: %+v", rel)
	}

	got, err := client.GetRelease(ctx, connect.NewRequest(&releasesv1.GetReleaseRequest{ReleaseDigest: rel.GetReleaseDigest()}))
	if err != nil || got.Msg.GetRelease().GetReleaseDigest() != rel.GetReleaseDigest() {
		t.Fatalf("GetRelease: %v %+v", err, got)
	}
	stored, err := svc.VerifiedBundle(ctx, rel.GetReleaseDigest())
	if err != nil {
		t.Fatalf("VerifiedBundle: %v", err)
	}
	bundleBytes, err := os.ReadFile(stored.BundlePath())
	if err != nil {
		t.Fatalf("read stored bundle: %v", err)
	}
	if stored.Digest != rel.GetReleaseDigest() || stored.Inputs.Source.Snapshot == "" || stored.Inputs.Bundle.SizeBytes != int64(len(bundleBytes)) || stored.Manifest.BundleSHA256 != fmt.Sprintf("%x", sha256.Sum256(bundleBytes)) {
		t.Fatalf("verified bundle is not bound to its stored release identity: digest=%s source=%+v size=%d manifest_sha=%s", stored.Digest, stored.Inputs.Source, len(bundleBytes), stored.Manifest.BundleSHA256)
	}

	listed, err := client.ListReleases(ctx, connect.NewRequest(&releasesv1.ListReleasesRequest{PageSize: 1}))
	if err != nil || listed.Msg.GetSchemaVersion() != SchemaVersion || len(listed.Msg.GetReleases()) != 1 {
		t.Fatalf("ListReleases: %v %+v", err, listed)
	}
	candidate := listed.Msg.GetReleases()[0]
	if candidate.GetReleaseDigest() != rel.GetReleaseDigest() || !candidate.GetComplete() || candidate.GetBundleSha256() == "" || candidate.GetGoos() != "linux" || candidate.GetGoarch() != "amd64" || candidate.GetSourceCommit() != rel.GetInputs().GetSource().GetCommit() || candidate.GetSourceDirty() != rel.GetInputs().GetSource().GetDirty() {
		t.Fatalf("unexpected candidate projection: %+v", candidate)
	}
	filtered, err := client.ListReleases(ctx, connect.NewRequest(&releasesv1.ListReleasesRequest{PageSize: 1, SourceCommit: candidate.GetSourceCommit()}))
	if err != nil || len(filtered.Msg.GetReleases()) != 1 || filtered.Msg.GetReleases()[0].GetReleaseDigest() != candidate.GetReleaseDigest() {
		t.Fatalf("source-filtered ListReleases: %v %+v", err, filtered)
	}
	filtered, err = client.ListReleases(ctx, connect.NewRequest(&releasesv1.ListReleasesRequest{PageSize: 1, SourceCommit: "no-such-source-commit"}))
	if err != nil || len(filtered.Msg.GetReleases()) != 0 || filtered.Msg.GetNextPageToken() != "" {
		t.Fatalf("nonmatching source filter should be empty: %v %+v", err, filtered)
	}
	filtered, err = client.ListReleases(ctx, connect.NewRequest(&releasesv1.ListReleasesRequest{PageSize: 1, SourceCommit: candidate.GetSourceCommit(), RequireCleanSource: true}))
	if err != nil || (candidate.GetSourceDirty() && len(filtered.Msg.GetReleases()) != 0) || (!candidate.GetSourceDirty() && len(filtered.Msg.GetReleases()) != 1) {
		t.Fatalf("clean-source filter mismatch: %v %+v", err, filtered)
	}
	if _, err := client.ListReleases(ctx, connect.NewRequest(&releasesv1.ListReleasesRequest{PageToken: "-1"})); err == nil {
		t.Fatal("ListReleases accepted a negative page token")
	}

	verified, err := client.VerifyRelease(ctx, connect.NewRequest(&releasesv1.VerifyReleaseRequest{ReleaseDigest: rel.GetReleaseDigest(), Goos: "linux", Goarch: "amd64"}))
	if err != nil || !verified.Msg.GetVerified() || len(verified.Msg.GetChecks()) == 0 {
		t.Fatalf("VerifyRelease: %v %+v", err, verified)
	}

	_, err = client.VerifyRelease(ctx, connect.NewRequest(&releasesv1.VerifyReleaseRequest{ReleaseDigest: rel.GetReleaseDigest(), Goos: "linux", Goarch: "arm64"}))
	assertConnectCode(t, err, apierrors.CodeUnsupportedCapability)

	_, err = client.GetRelease(ctx, connect.NewRequest(&releasesv1.GetReleaseRequest{ReleaseDigest: strings.Repeat("0", 64)}))
	assertConnectCode(t, err, apierrors.CodeReleaseVerificationFailed)

	_, err = client.BuildRelease(ctx, connect.NewRequest(&releasesv1.BuildReleaseRequest{Manifest: manifest, Goos: "windows", Goarch: "amd64"}))
	assertConnectCode(t, err, apierrors.CodeUnsupportedCapability)

	_, err = client.BuildRelease(ctx, connect.NewRequest(&releasesv1.BuildReleaseRequest{Goos: "linux", Goarch: "amd64"}))
	assertConnectCode(t, err, apierrors.CodeManifestInvalid)

	_, err = client.BuildRelease(ctx, connect.NewRequest(&releasesv1.BuildReleaseRequest{Manifest: manifest, Goos: "linux", Goarch: "amd64", TrustMode: "production"}))
	assertConnectCode(t, err, apierrors.CodeReleaseVerificationFailed)
}

func TestPinnedBuildRejectsPathTraversalAndUnknownCommit(t *testing.T) {
	svc := fixtureService(t)
	for _, scenario := range []string{"..", ".", "../outside", "nested/app"} {
		_, err := svc.Build(context.Background(), BuildRequest{SourceCommit: "deadbeef", ScenarioID: scenario})
		if err == nil {
			t.Fatalf("accepted scenario_id %q", scenario)
		}
	}
	root := t.TempDir()
	writeFile(t, root, ".vrooli/repo-contract.json", liveRepoContract(t))
	if err := exec.Command("git", "init", root).Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", root, "-c", "user.name=test", "-c", "user.email=test@example.com", "add", ".").Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", root, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "fixture").Run(); err != nil {
		t.Fatal(err)
	}
	svc = New(Config{RepoRoot: root, StoreDir: t.TempDir(), TrustMode: release.TrustDevelopmentLocal})
	_, err := svc.Build(context.Background(), BuildRequest{SourceCommit: strings.Repeat("f", 40), ScenarioID: "app", GOOS: "linux", GOARCH: "amd64"})
	if err == nil {
		t.Fatal("accepted unknown commit")
	}
}

func gitFixture(t *testing.T, root string) string {
	t.Helper()
	for _, args := range [][]string{{"init", root}, {"-C", root, "add", "."}, {"-C", root, "-c", "user.name=fixture", "-c", "user.email=fixture@example.test", "commit", "-m", "fixture"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestPinnedBuildUsesExactCleanCloneAndCleansFailure(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".vrooli/repo-contract.json", liveRepoContract(t))
	writeFile(t, root, ".vrooli/service.json", []byte(`{"version":"2.0.0"}`))
	writeFile(t, root, "go.mod", []byte("module fixture\n\ngo 1.24.0\n"))
	writeFile(t, root, "scenarios/app/README.md", []byte("app\n"))
	manifestBytes, err := json.Marshal(fixtureManifest())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "scenarios/app/cloud-manifest.json", manifestBytes)
	writeFile(t, root, "cmd/fake/go.mod", []byte("module fakecli\n\ngo 1.24.0\n"))
	writeFile(t, root, "cmd/fake/main.go", []byte("package main\nfunc main() {}\n"))
	commit := gitFixture(t, root)
	status := func() string {
		b, e := exec.Command("git", "-C", root, "status", "--porcelain", "--untracked-files=all").Output()
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	before := status()
	store := t.TempDir()
	svc := New(Config{RepoRoot: root, StoreDir: store, TrustMode: release.TrustDevelopmentLocal, NativeCLI: release.NativeCLIOptions{ModuleDir: "cmd/fake", Package: "."}})
	rel, err := svc.Build(context.Background(), BuildRequest{SourceCommit: commit, ScenarioID: "app", GOOS: "linux", GOARCH: "amd64"})
	if err != nil {
		t.Fatalf("pinned Build: %v", err)
	}
	if rel.Inputs.Source.Commit != commit || rel.Inputs.Source.Snapshot != domain.ReleaseSnapshotPinnedGitCommit || rel.Inputs.Source.Dirty || rel.Inputs.Source.DirtyPaths != 0 {
		t.Fatalf("unexpected pinned source metadata: %+v", rel.Inputs.Source)
	}
	if got := status(); got != before {
		t.Fatalf("source repo mutated: before %q after %q", before, got)
	}

	// A clean checkout failure must remove its temporary clone as well.
	badRoot := t.TempDir()
	writeFile(t, badRoot, ".vrooli/repo-contract.json", liveRepoContract(t))
	writeFile(t, badRoot, "scenarios/app/cloud-manifest.json", []byte(`{"scenario":{"id":"other"}}`))
	badCommit := gitFixture(t, badRoot)
	clonesBefore := pinnedCloneDirs(t)
	_, err = New(Config{RepoRoot: badRoot, StoreDir: t.TempDir(), TrustMode: release.TrustDevelopmentLocal}).Build(context.Background(), BuildRequest{SourceCommit: badCommit, ScenarioID: "app", GOOS: "linux", GOARCH: "amd64"})
	if err == nil {
		t.Fatal("accepted mismatched pinned manifest scenario")
	}
	if clonesAfter := pinnedCloneDirs(t); strings.Join(clonesBefore, "\n") != strings.Join(clonesAfter, "\n") {
		t.Fatalf("pinned clone leaked on failure: before=%v after=%v", clonesBefore, clonesAfter)
	}
}

func pinnedCloneDirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "s2c-pinned-source-") {
			dirs = append(dirs, entry.Name())
		}
	}
	return dirs
}

func assertConnectCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s, got success", code)
	}
	cerr, ok := err.(*connect.Error)
	if !ok {
		t.Fatalf("expected connect error, got %T %v", err, err)
	}
	for _, detail := range cerr.Details() {
		msg, err := detail.Value()
		if err != nil {
			continue
		}
		if typed, ok := msg.(interface{ GetCode() string }); ok {
			if typed.GetCode() != code {
				t.Fatalf("code = %s, want %s", typed.GetCode(), code)
			}
			return
		}
	}
	t.Fatalf("no typed error detail on %v", err)
}

func TestPinnedRPCResolvesManifestOnlyFromApprovedSource(t *testing.T) {
	svc := New(Config{RepoRoot: t.TempDir(), StoreDir: t.TempDir()})
	for _, tt := range []struct{ commit, scenario, closure, expected string }{
		{"", "app", "", "manifest is required"},
		{"invalid", "app", "", "full hexadecimal source commit"},
		{strings.Repeat("f", 40), "../app", "", "simple scenario_id"},
		{strings.Repeat("f", 40), "app", "override", "no manifest or closure override"},
	} {
		_, err := svc.BuildRelease(context.Background(), connect.NewRequest(&releasesv1.BuildReleaseRequest{SourceCommit: tt.commit, ScenarioId: tt.scenario, ClosureDigest: tt.closure}))
		if err == nil || !strings.Contains(err.Error(), tt.expected) {
			t.Fatalf("expected %s, got %v", tt.expected, err)
		}
	}
}
