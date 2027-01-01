package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"google.golang.org/protobuf/proto"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/bundle"
	"scenario-to-cloud/deploymentsvc"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/execplan"
	"scenario-to-cloud/persistence"
	"scenario-to-cloud/reach/sshadapter"
	"scenario-to-cloud/release"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments/deploymentsv1connect"
	plansv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/plans"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/plans/plansv1connect"

	"connectrpc.com/connect"
)

func TestReadBundleCloudManifestUsesOnlyUniqueFixedEntry(t *testing.T) {
	makeArchive := func(entries ...string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "candidate.tar.gz")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		for _, name := range entries {
			data := []byte(`{"scenario":{"id":"suite"}}`)
			if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const cloudManifest = `.vrooli/cloud/manifest.json`
	path := makeArchive("elsewhere/manifest.json", cloudManifest)
	got, err := release.ReadBundleCloudManifest(path)
	if err != nil || got != `{"scenario":{"id":"suite"}}` {
		t.Fatalf("read embedded manifest = %q, %v", got, err)
	}
	var manifest domain.CloudManifest
	if err := json.Unmarshal([]byte(got), &manifest); err != nil {
		t.Fatal(err)
	}
	rel := release.Release{Dir: filepath.Dir(path)}
	if err := os.Rename(path, rel.BundlePath()); err != nil {
		t.Fatal(err)
	}
	rel.Manifest.ConfigurationDigest, err = release.ConfigurationDigest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if root, err := rel.ResolveRootScenario(); err != nil || root != "suite" {
		t.Fatalf("legacy app lookup %q %v", root, err)
	}
	rel.Inputs.ScenarioID = "other"
	if _, err := rel.ResolveRootScenario(); err == nil {
		t.Fatal("accepted another app at the same source commit")
	}
	rel.Inputs.ScenarioID = "suite"
	rel.Manifest.ConfigurationDigest = "other"
	if _, err := rel.ResolveRootScenario(); err == nil {
		t.Fatal("accepted mismatch with signed manifest configuration")
	}
	if _, err := release.ReadBundleCloudManifest(makeArchive("elsewhere/manifest.json")); err == nil {
		t.Fatal("accepted archive without the fixed cloud manifest")
	}
	if _, err := release.ReadBundleCloudManifest(makeArchive(cloudManifest, cloudManifest)); err == nil {
		t.Fatal("accepted duplicate cloud manifests")
	}
}

func TestCandidateUpdateBindingDigestIncludesReleaseSource(t *testing.T) {
	base := candidateUpdateBindingDigest("dep", "target", 2, "current", "current-release", "candidate", "sha256:release", "revision-a", "manifest", "bundle", 10, "compatible")
	if changed := candidateUpdateBindingDigest("dep", "target", 2, "current", "current-release", "candidate", "sha256:release", "revision-b", "manifest", "bundle", 10, "compatible"); changed == base {
		t.Fatal("candidate source revision was not bound into review identity")
	}
	if changed := candidateUpdateBindingDigest("dep", "target", 2, "current", "current-release", "candidate", "sha256:other", "revision-a", "manifest", "bundle", 10, "compatible"); changed == base {
		t.Fatal("release digest was not bound into review identity")
	}
}

func TestObservedTargetReleaseBindsActivePointerToBundle(t *testing.T) {
	releaseDigest, bundleDigest := strings.Repeat("b", 64), strings.Repeat("a", 64)
	active := &bundle.ActiveRelease{ActiveRelease: "sha256:" + releaseDigest}
	valid := bundle.TargetReleaseListing{Active: active, Releases: []bundle.TargetRelease{{Digest: releaseDigest, BundleSHA256: bundleDigest}}}
	gotRelease, gotBundle, ok := observedTargetRelease(valid, "sha256:"+releaseDigest, bundleDigest)
	if !ok || gotRelease != active.ActiveRelease || gotBundle != bundleDigest {
		t.Fatalf("valid target active release = %q %q %v", gotRelease, gotBundle, ok)
	}
	wrongBundle := valid
	wrongBundle.Releases = []bundle.TargetRelease{{Digest: releaseDigest, BundleSHA256: strings.Repeat("c", 64)}}
	if _, _, ok := observedTargetRelease(wrongBundle, "sha256:"+releaseDigest, bundleDigest); ok {
		t.Fatal("accepted active target release with a different bundle digest")
	}
	missingActiveArtifact := valid
	missingActiveArtifact.Releases = nil
	if _, _, ok := observedTargetRelease(missingActiveArtifact, "sha256:"+releaseDigest, bundleDigest); ok {
		t.Fatal("accepted active pointer without a matching target release entry")
	}
}

// The deployment record stores its bundle digest with the sha256: scheme
// prefix while the target owner answers with the bare digest. Comparing the
// two as raw strings made every review of a current deployment announce
// "record drift" — the opposite of what the reviewer must see. Drift must be
// reported only when the served bundle really is not the recorded one.
func TestPreviewDeploymentUpdateReportsDriftOnlyForADifferentBundle(t *testing.T) {
	srv, repo, _, _ := planTestServer(t, "candidate-drift")
	seedPlanDeployment(t, repo, "dep-drift", nil)
	dep, err := repo.GetDeployment(context.Background(), "dep-drift")
	if err != nil {
		t.Fatal(err)
	}
	servedBundle := strings.Repeat("a", 64)
	dep.BundleSHA256 = proto.String("sha256:" + servedBundle)
	observedAt := time.Now().UTC().Add(-time.Minute)
	dep.LastDeployedAt = &observedAt
	if err := repo.UpdateDeployment(context.Background(), dep); err != nil {
		t.Fatal(err)
	}
	srv.publicationDeps = &publicationDeps{releaseFor: func(string) domain.ReceiptRelease {
		return domain.ReceiptRelease{ReleaseDigest: "sha256:" + strings.Repeat("b", 64)}
	}}
	var proposed domain.CloudManifest
	if err := json.Unmarshal(dep.Manifest, &proposed); err != nil {
		t.Fatal(err)
	}
	proposed.Bundle.IncludeAutoheal = true
	proposed.Bundle.IncludePackages = true
	manifestJSON, _ := json.Marshal(proposed)
	candidateBytes := []byte("drift candidate bundle")
	candidatePath := filepath.Join(t.TempDir(), "candidate.tar.gz")
	if err := os.WriteFile(candidatePath, candidateBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	candidateSum := sha256.Sum256(candidateBytes)
	request := &deploymentsv1.PreviewDeploymentUpdateRequest{DeploymentId: dep.ID, TargetId: dep.Target.Key(), CandidateId: "drift-1", ManifestJson: string(manifestJSON), CandidateBundleSha256: hex.EncodeToString(candidateSum[:]), CandidateBundleSizeBytes: int64(len(candidateBytes)), CandidateBundlePath: candidatePath, DataCompatibility: "unknown"}
	client := candidateUpdateClient(t, srv, repo)

	response, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(request))
	if err != nil {
		t.Fatalf("typed preview: %v", err)
	}
	if strings.Contains(response.Msg.GetChangeSummary(), "record drift") {
		t.Fatalf("a deployment already serving the recorded bundle was reported as drifted:\n%s", response.Msg.GetChangeSummary())
	}

	// A target serving a different bundle is real drift and must stay visible.
	otherBundle := strings.Repeat("c", 64)
	if runner, ok := srv.sshRunner.(*FakeSSHRunner); ok {
		runner.Handler = func(command string) (sshadapter.Result, error, bool) {
			if strings.Contains(command, "cloud-target' 'release' 'list") || strings.Contains(command, "cloud-target release list") {
				return sshadapter.Result{Stdout: `{"deployment_id":"dep","active":{"active_release":"sha256:` + strings.Repeat("b", 64) + `"},"releases":[{"digest":"` + strings.Repeat("b", 64) + `","bundle_sha256":"` + otherBundle + `"}]}`, ExitCode: 0}, nil, true
			}
			return sshadapter.Result{}, nil, false
		}
	}
	drifted, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(request))
	if err != nil {
		t.Fatalf("typed preview after target change: %v", err)
	}
	if !strings.Contains(drifted.Msg.GetChangeSummary(), "record drift") {
		t.Fatalf("a target serving a different bundle was not reported as drifted:\n%s", drifted.Msg.GetChangeSummary())
	}
}

// planTestServer builds a server over an in-memory repository with the
// fixture closure catalog and mounts the plan routes on a router without the
// authorization middleware (route classification is owned by the authz
// table; these tests exercise the handlers).
func planTestServer(t *testing.T, name string) (*Server, *persistence.Repository, *sql.DB, *mux.Router) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+name+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	repo := persistence.NewRepository(db)
	if err := repo.InitSchemaOnDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("init schema: %v", err)
	}
	srv := newTestServer()
	if runner, ok := srv.sshRunner.(*FakeSSHRunner); ok {
		runner.Handler = func(command string) (sshadapter.Result, error, bool) {
			if strings.Contains(command, "cloud-target' 'release' 'list") || strings.Contains(command, "cloud-target release list") {
				return sshadapter.Result{Stdout: `{"deployment_id":"dep","active":{"active_release":"sha256:` + strings.Repeat("b", 64) + `"},"releases":[{"digest":"` + strings.Repeat("b", 64) + `","bundle_sha256":"` + strings.Repeat("a", 64) + `"}]}`, ExitCode: 0}, nil, true
			}
			return sshadapter.Result{}, nil, false
		}
	}
	srv.closureSvc = fixtureClosureService(t, "basic")
	srv.repo = repo
	srv.deploymentRepo = repo
	srv.historyRecorder = repo
	router := mux.NewRouter()
	srv.registerPlanRoutes(router.PathPrefix("/api/v1").Subrouter())
	return srv, repo, db, router
}

func candidateUpdateClient(t *testing.T, srv *Server, repo *persistence.Repository) deploymentsv1connect.DeploymentsServiceClient {
	t.Helper()
	path, handler := deploymentsvc.New(repo, srv.createDeploymentForConnect, srv).WithUpdatePreview(srv).WithUpdateApply(srv).Handler()
	router := mux.NewRouter()
	router.Use(srv.authz.Middleware)
	router.Handle(path+"PreviewDeploymentUpdate", handler)
	router.Handle(path+"ApplyDeploymentUpdate", handler)
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return deploymentsv1connect.NewDeploymentsServiceClient(http.DefaultClient, ts.URL)
}

func TestPreviewDeploymentUpdateIsReadOnlyAndBindsExactTarget(t *testing.T) {
	srv, repo, db, _ := planTestServer(t, "candidate-preview")
	seedPlanDeployment(t, repo, "dep-preview", nil)
	dep, err := repo.GetDeployment(context.Background(), "dep-preview")
	if err != nil {
		t.Fatal(err)
	}
	currentSHA := strings.Repeat("a", 64)
	dep.BundleSHA256 = &currentSHA
	observedAt := time.Now().UTC().Add(-time.Minute)
	dep.LastDeployedAt = &observedAt
	if err := repo.UpdateDeployment(context.Background(), dep); err != nil {
		t.Fatal(err)
	}
	srv.publicationDeps = &publicationDeps{releaseFor: func(string) domain.ReceiptRelease {
		return domain.ReceiptRelease{ReleaseDigest: "sha256:" + strings.Repeat("b", 64)}
	}}
	var proposed domain.CloudManifest
	if err := json.Unmarshal(dep.Manifest, &proposed); err != nil {
		t.Fatal(err)
	}
	proposed.Bundle.IncludeAutoheal = true
	proposed.Bundle.IncludePackages = true
	manifestJSON, _ := json.Marshal(proposed)
	before, _ := json.Marshal(dep)
	candidateBytes := []byte("exact candidate bundle")
	candidatePath := filepath.Join(t.TempDir(), "candidate.tar.gz")
	if err := os.WriteFile(candidatePath, candidateBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	candidateSum := sha256.Sum256(candidateBytes)
	request := &deploymentsv1.PreviewDeploymentUpdateRequest{DeploymentId: dep.ID, TargetId: dep.Target.Key(), CandidateId: "artifact-42", ManifestJson: string(manifestJSON), CandidateBundleSha256: hex.EncodeToString(candidateSum[:]), CandidateBundleSizeBytes: int64(len(candidateBytes)), CandidateBundlePath: candidatePath, DataCompatibility: "compatible"}
	client := candidateUpdateClient(t, srv, repo)
	response, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(request))
	if err != nil {
		t.Fatalf("typed preview: %v", err)
	}
	preview := response.Msg
	observedTargetAt, parseErr := time.Parse(time.RFC3339Nano, preview.GetCurrentDeploymentObservedAt())
	if preview.GetPlanDigest() == "" || preview.GetCandidateId() != request.GetCandidateId() || preview.GetCandidateBundleSha256() != "sha256:"+hex.EncodeToString(candidateSum[:]) || preview.GetDeploymentFence() != dep.Fence || preview.GetCurrentBundleSha256() != currentSHA || preview.GetCurrentReleaseDigest() != "sha256:"+strings.Repeat("b", 64) || preview.GetTargetFingerprint() == "" || parseErr != nil || !observedTargetAt.After(observedAt) {
		t.Fatalf("preview lost candidate or baseline binding: %+v", preview)
	}
	if preview.GetDataCompatibility() != "compatible" || !strings.Contains(preview.GetDataCompatibilityEvidence(), "no independent") {
		t.Fatalf("compatibility declaration was presented as proof: %+v", preview)
	}
	changedCandidate := proto.CloneOf(request)
	changedCandidate.CandidateId = "artifact-43"
	changedPreviewResponse, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(changedCandidate))
	if err != nil {
		t.Fatal(err)
	}
	changedPreview := changedPreviewResponse.Msg
	if changedPreview.GetPlanDigest() == preview.GetPlanDigest() {
		t.Fatal("candidate_id was not bound into the reviewed plan digest")
	}
	changedCompatibility := proto.CloneOf(request)
	changedCompatibility.DataCompatibility = "unknown"
	compatPreviewResponse, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(changedCompatibility))
	if err != nil {
		t.Fatal(err)
	}
	compatPreview := compatPreviewResponse.Msg
	if compatPreview.GetPlanDigest() == preview.GetPlanDigest() {
		t.Fatal("data compatibility declaration was not bound into the reviewed plan digest")
	}
	after, err := repo.GetDeployment(context.Background(), dep.ID)
	if err != nil {
		t.Fatal(err)
	}
	afterJSON, _ := json.Marshal(after)
	if string(before) != string(afterJSON) {
		t.Fatalf("candidate preview mutated deployment record\nbefore: %s\nafter: %s", before, afterJSON)
	}
	if n := countOperations(t, db); n != 0 {
		t.Fatalf("preview admitted %d operations", n)
	}

	wrong := proto.CloneOf(request)
	wrong.TargetId = "host:198.51.100.4"
	if _, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(wrong)); err == nil {
		t.Fatal("mismatched target/deployment identity was accepted")
	}
	var changedTarget domain.CloudManifest
	if err := json.Unmarshal(manifestJSON, &changedTarget); err != nil {
		t.Fatal(err)
	}
	changedTarget.Target.VPS.Host = "198.51.100.4"
	changedJSON, _ := json.Marshal(changedTarget)
	wrong = proto.CloneOf(request)
	wrong.ManifestJson = string(changedJSON)
	if _, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(wrong)); err == nil {
		t.Fatal("candidate manifest target change was accepted")
	}
	wrong = proto.CloneOf(request)
	wrong.CandidateBundleSha256 = strings.Repeat("d", 64)
	if _, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(wrong)); err == nil {
		t.Fatal("candidate bundle bytes that mismatch the declared digest were accepted")
	}
	wrong = proto.CloneOf(request)
	wrong.CandidateBundlePath = ""
	if _, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(wrong)); err == nil {
		t.Fatal("candidate preview without bundle bytes was accepted")
	}
	wrong = proto.CloneOf(request)
	wrong.CandidateBundleSizeBytes++
	if _, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(wrong)); err == nil {
		t.Fatal("candidate bundle bytes that mismatch the declared size were accepted")
	}
	if n := countOperations(t, db); n != 0 {
		t.Fatalf("refused preview admitted %d operations", n)
	}
}

// A candidate update that fails before activation leaves the record `failed`
// while the previous release keeps serving. The reviewed update must be
// re-runnable to recover that target; a deployment that never deployed must not.
func TestPreviewDeploymentUpdateRecoversFailedRecordWithServingBaseline(t *testing.T) {
	srv, repo, db, _ := planTestServer(t, "candidate-recover")
	seedPlanDeployment(t, repo, "dep-recover", nil)
	dep, err := repo.GetDeployment(context.Background(), "dep-recover")
	if err != nil {
		t.Fatal(err)
	}
	currentSHA := strings.Repeat("a", 64)
	observedAt := time.Now().UTC().Add(-time.Minute)
	dep.BundleSHA256 = &currentSHA
	dep.LastDeployedAt = &observedAt
	if err := repo.UpdateDeployment(context.Background(), dep); err != nil {
		t.Fatal(err)
	}
	// The failed candidate update's outcome, through valid lifecycle edges.
	ctx := context.Background()
	if err := repo.UpdateDeploymentStatus(ctx, dep.ID, domain.StatusDeploying, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateDeploymentStatus(ctx, dep.ID, domain.StatusFailed, nil, nil); err != nil {
		t.Fatal(err)
	}
	srv.publicationDeps = &publicationDeps{releaseFor: func(string) domain.ReceiptRelease {
		return domain.ReceiptRelease{ReleaseDigest: "sha256:" + strings.Repeat("b", 64)}
	}}
	var proposed domain.CloudManifest
	if err := json.Unmarshal(dep.Manifest, &proposed); err != nil {
		t.Fatal(err)
	}
	proposed.Bundle.IncludeAutoheal = true
	proposed.Bundle.IncludePackages = true
	manifestJSON, _ := json.Marshal(proposed)
	candidateBytes := []byte("recovery candidate bundle")
	candidatePath := filepath.Join(t.TempDir(), "candidate.tar.gz")
	if err := os.WriteFile(candidatePath, candidateBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	candidateSum := sha256.Sum256(candidateBytes)
	request := &deploymentsv1.PreviewDeploymentUpdateRequest{
		DeploymentId: dep.ID, TargetId: dep.Target.Key(), CandidateId: "recover-1",
		ManifestJson: string(manifestJSON), CandidateBundleSha256: hex.EncodeToString(candidateSum[:]),
		CandidateBundleSizeBytes: int64(len(candidateBytes)), CandidateBundlePath: candidatePath, DataCompatibility: "compatible",
	}
	client := candidateUpdateClient(t, srv, repo)
	previewResponse, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(request))
	if err != nil {
		t.Fatalf("a failed record with a serving baseline must be recoverable by a reviewed update: %v", err)
	}
	preview := previewResponse.Msg

	// A deployment that never reached a serving target has no baseline.
	seedPlanDeployment(t, repo, "dep-never", func(m *domain.CloudManifest) {
		m.Target.VPS.Host = "198.51.100.9"
	})
	never, err := repo.GetDeployment(context.Background(), "dep-never")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateDeploymentStatus(ctx, never.ID, domain.StatusPending, nil, nil); err != nil {
		t.Fatal(err)
	}
	neverReq := proto.CloneOf(request)
	neverReq.DeploymentId = never.ID
	neverReq.TargetId = never.Target.Key()
	if _, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(neverReq)); err == nil {
		t.Fatal("a record with no serving baseline was accepted as a candidate update")
	}
	if n := countOperations(t, db); n != 0 {
		t.Fatalf("preview admitted %d operations", n)
	}

	// The reviewed update must also ADMIT on the failed record: the atomic
	// staging predicate must accept the serving baseline, not only `deployed`.
	admission, err := client.ApplyDeploymentUpdate(context.Background(), connect.NewRequest(&deploymentsv1.ApplyDeploymentUpdateRequest{
		Candidate: request, ReviewedPlanDigest: preview.GetPlanDigest(), RequestKey: "ws35c-recover-1",
		ExpectedTargetFingerprint: preview.GetTargetFingerprint(), ExpectedDeploymentFence: preview.GetDeploymentFence(),
		ExpectedCurrentBundleSha256: preview.GetCurrentBundleSha256(), ExpectedCurrentReleaseDigest: preview.GetCurrentReleaseDigest(),
	}))
	if err != nil {
		t.Fatalf("a failed record with a serving baseline must admit the reviewed update: %v", err)
	}
	if admission.Msg.GetOperationId() == "" || admission.Msg.GetState() != string(domain.OperationAdmitted) {
		t.Fatalf("recovery admission = %+v", admission.Msg)
	}
}

func TestApplyDeploymentUpdateAtomicallyStagesAndReplaysExactCandidate(t *testing.T) {
	srv, repo, db, _ := planTestServer(t, "candidate-apply")
	seedPlanDeployment(t, repo, "dep-update", nil)
	dep, err := repo.GetDeployment(context.Background(), "dep-update")
	if err != nil {
		t.Fatal(err)
	}
	currentSHA := strings.Repeat("a", 64)
	observedAt := time.Now().UTC().Add(-time.Minute)
	dep.BundleSHA256, dep.LastDeployedAt = &currentSHA, &observedAt
	if err := repo.UpdateDeployment(context.Background(), dep); err != nil {
		t.Fatal(err)
	}
	dep, err = repo.GetDeployment(context.Background(), dep.ID)
	if err != nil {
		t.Fatal(err)
	}
	srv.publicationDeps = &publicationDeps{releaseFor: func(string) domain.ReceiptRelease {
		return domain.ReceiptRelease{ReleaseDigest: "sha256:" + strings.Repeat("b", 64)}
	}}
	var proposed domain.CloudManifest
	if err := json.Unmarshal(dep.Manifest, &proposed); err != nil {
		t.Fatal(err)
	}
	proposed.Bundle.IncludeAutoheal, proposed.Bundle.IncludePackages = true, true
	manifestJSON, _ := json.Marshal(proposed)
	candidateBytes := []byte("reviewed candidate release")
	candidatePath := filepath.Join(t.TempDir(), "candidate.tar.gz")
	if err := os.WriteFile(candidatePath, candidateBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	candidateSum := sha256.Sum256(candidateBytes)
	candidate := &deploymentsv1.PreviewDeploymentUpdateRequest{DeploymentId: dep.ID, TargetId: dep.Target.Key(), CandidateId: "release-candidate-1", ManifestJson: string(manifestJSON), CandidateBundleSha256: hex.EncodeToString(candidateSum[:]), CandidateBundleSizeBytes: int64(len(candidateBytes)), CandidateBundlePath: candidatePath, DataCompatibility: "compatible"}
	client := candidateUpdateClient(t, srv, repo)
	previewResponse, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(candidate))
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	preview := previewResponse.Msg
	request := &deploymentsv1.ApplyDeploymentUpdateRequest{Candidate: candidate, ReviewedPlanDigest: preview.GetPlanDigest(), RequestKey: "dm-op-1", ExpectedTargetFingerprint: preview.GetTargetFingerprint(), ExpectedDeploymentFence: preview.GetDeploymentFence(), ExpectedCurrentBundleSha256: preview.GetCurrentBundleSha256(), ExpectedCurrentReleaseDigest: preview.GetCurrentReleaseDigest()}
	beforeBytes, _ := json.Marshal(dep)
	first, err := client.ApplyDeploymentUpdate(context.Background(), connect.NewRequest(request))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if first.Msg.GetState() != string(domain.OperationAdmitted) || first.Msg.GetReplayed() || first.Msg.GetOperationId() == "" || first.Msg.GetPlanDigest() != preview.GetPlanDigest() {
		t.Fatalf("admission = %+v", first.Msg)
	}
	staged, err := repo.GetDeployment(context.Background(), dep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if staged.Status != domain.StatusSetupRunning || staged.BundleSHA256 == nil || *staged.BundleSHA256 != "sha256:"+hex.EncodeToString(candidateSum[:]) || staged.BundlePath == nil || *staged.BundlePath != candidatePath {
		t.Fatalf("candidate was not atomically staged: %+v", staged)
	}
	var stagedManifest domain.CloudManifest
	if err := json.Unmarshal(staged.Manifest, &stagedManifest); err != nil || stagedManifest.Bundle.IncludeAutoheal != proposed.Bundle.IncludeAutoheal || stagedManifest.Bundle.IncludePackages != proposed.Bundle.IncludePackages {
		t.Fatalf("candidate manifest was not staged: %v %+v", err, stagedManifest)
	}
	if n := countOperations(t, db); n != 1 {
		t.Fatalf("admitted operations = %d", n)
	}
	second, err := client.ApplyDeploymentUpdate(context.Background(), connect.NewRequest(request))
	if err != nil {
		t.Fatalf("lost-ack replay: %v", err)
	}
	if second.Msg.GetOperationId() != first.Msg.GetOperationId() || !second.Msg.GetReplayed() || second.Msg.GetPlanDigest() != first.Msg.GetPlanDigest() {
		t.Fatalf("replay changed admission: first=%+v second=%+v", first.Msg, second.Msg)
	}
	replayedDep, err := repo.GetDeployment(context.Background(), dep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(replayedDep.Manifest) != string(staged.Manifest) || replayedDep.UpdatedAt != staged.UpdatedAt {
		t.Fatal("lost-ack replay changed the staged deployment")
	}
	if n := countOperations(t, db); n != 1 {
		t.Fatalf("replay created %d operations", n)
	}
	if string(beforeBytes) == string(mustJSON(t, staged)) {
		t.Fatal("successful admission did not stage candidate")
	}
}

func TestApplyDeploymentUpdateStaleReviewLeavesDeploymentAndOperationLedgerUntouched(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Server, *persistence.Repository, *deploymentsv1.PreviewDeploymentUpdateRequest, *deploymentsv1.ApplyDeploymentUpdateRequest)
	}{
		{name: "target", mutate: func(_ *Server, _ *persistence.Repository, candidate *deploymentsv1.PreviewDeploymentUpdateRequest, _ *deploymentsv1.ApplyDeploymentUpdateRequest) {
			candidate.TargetId = "host:198.51.100.4"
		}},
		{name: "target_fingerprint", mutate: func(_ *Server, repo *persistence.Repository, _ *deploymentsv1.PreviewDeploymentUpdateRequest, _ *deploymentsv1.ApplyDeploymentUpdateRequest) {
			dep, err := repo.GetDeployment(context.Background(), "dep-stale")
			if err != nil {
				t.Fatal(err)
			}
			dep.Target.Locator.Workdir = "/srv/changed-workdir"
			if err := repo.UpdateTargetBinding(context.Background(), dep.ID, dep.Target); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "fence", mutate: func(_ *Server, repo *persistence.Repository, _ *deploymentsv1.PreviewDeploymentUpdateRequest, _ *deploymentsv1.ApplyDeploymentUpdateRequest) {
			_, _ = repo.BumpFence(context.Background(), "dep-stale")
		}},
		{name: "plan", mutate: func(_ *Server, _ *persistence.Repository, _ *deploymentsv1.PreviewDeploymentUpdateRequest, request *deploymentsv1.ApplyDeploymentUpdateRequest) {
			request.ReviewedPlanDigest = "sha256:" + strings.Repeat("0", 64)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, repo, db, _ := planTestServer(t, "candidate-stale-"+tc.name)
			seedPlanDeployment(t, repo, "dep-stale", nil)
			dep, err := repo.GetDeployment(context.Background(), "dep-stale")
			if err != nil {
				t.Fatal(err)
			}
			currentSHA := strings.Repeat("a", 64)
			observedAt := time.Now().UTC().Add(-time.Minute)
			dep.BundleSHA256, dep.LastDeployedAt = &currentSHA, &observedAt
			if err := repo.UpdateDeployment(context.Background(), dep); err != nil {
				t.Fatal(err)
			}
			dep, err = repo.GetDeployment(context.Background(), dep.ID)
			if err != nil {
				t.Fatal(err)
			}
			srv.publicationDeps = &publicationDeps{releaseFor: func(string) domain.ReceiptRelease {
				return domain.ReceiptRelease{ReleaseDigest: "sha256:" + strings.Repeat("b", 64)}
			}}
			var manifest domain.CloudManifest
			if err := json.Unmarshal(dep.Manifest, &manifest); err != nil {
				t.Fatal(err)
			}
			manifest.Bundle.IncludeAutoheal, manifest.Bundle.IncludePackages = true, true
			manifestJSON, _ := json.Marshal(manifest)
			candidateBytes := []byte("stale candidate")
			path := filepath.Join(t.TempDir(), "candidate.tar.gz")
			if err := os.WriteFile(path, candidateBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(candidateBytes)
			candidate := &deploymentsv1.PreviewDeploymentUpdateRequest{DeploymentId: dep.ID, TargetId: dep.Target.Key(), CandidateId: "candidate-stale", ManifestJson: string(manifestJSON), CandidateBundleSha256: hex.EncodeToString(sum[:]), CandidateBundleSizeBytes: int64(len(candidateBytes)), CandidateBundlePath: path, DataCompatibility: "compatible"}
			client := candidateUpdateClient(t, srv, repo)
			previewResponse, err := client.PreviewDeploymentUpdate(context.Background(), connect.NewRequest(candidate))
			if err != nil {
				t.Fatal(err)
			}
			preview := previewResponse.Msg
			request := &deploymentsv1.ApplyDeploymentUpdateRequest{Candidate: candidate, ReviewedPlanDigest: preview.GetPlanDigest(), RequestKey: "stale-" + tc.name, ExpectedTargetFingerprint: preview.GetTargetFingerprint(), ExpectedDeploymentFence: preview.GetDeploymentFence(), ExpectedCurrentBundleSha256: preview.GetCurrentBundleSha256(), ExpectedCurrentReleaseDigest: preview.GetCurrentReleaseDigest()}
			tc.mutate(srv, repo, candidate, request)
			beforeRecord, err := repo.GetDeployment(context.Background(), dep.ID)
			if err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(beforeRecord)
			_, err = client.ApplyDeploymentUpdate(context.Background(), connect.NewRequest(request))
			if err == nil {
				t.Fatal("stale candidate update was admitted")
			}
			after, readErr := repo.GetDeployment(context.Background(), dep.ID)
			if readErr != nil {
				t.Fatal(readErr)
			}
			afterJSON, _ := json.Marshal(after)
			if string(before) != string(afterJSON) {
				t.Fatalf("stale refusal mutated deployment\nbefore=%s\nafter=%s", before, afterJSON)
			}
			if n := countOperations(t, db); n != 0 {
				t.Fatalf("stale refusal admitted %d operations", n)
			}
		})
	}
}

func TestLegacyExecuteAndPlanApplyRefuseAlreadyDeployedUpdates(t *testing.T) {
	srv, repo, db, _ := planTestServer(t, "legacy-update-gate")
	seedPlanDeployment(t, repo, "dep-legacy", nil)
	dep, err := repo.GetDeployment(context.Background(), "dep-legacy")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(dep)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-legacy/execute", strings.NewReader(`{"request_key":"legacy"}`)))
	if got := apierrors.FromHTTP(rec.Code, rec.Body.Bytes()).Code; got != apierrors.CodePreviewRequired {
		t.Fatalf("legacy execute code=%q status=%d body=%s", got, rec.Code, rec.Body.String())
	}
	if _, err := srv.applyDeploymentPlan(context.Background(), dep.ID, PlanApplyRequest{PlanDigest: "sha256:reviewed", RequestKey: "legacy-plan"}); !apierrors.Is(err, apierrors.CodePreviewRequired) {
		t.Fatalf("legacy plan apply = %v", err)
	}
	after, err := repo.GetDeployment(context.Background(), dep.ID)
	if err != nil {
		t.Fatal(err)
	}
	afterJSON, _ := json.Marshal(after)
	if string(before) != string(afterJSON) {
		t.Fatal("legacy update refusal changed deployment record")
	}
	if n := countOperations(t, db); n != 0 {
		t.Fatalf("legacy update routes admitted %d operations", n)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func seedPlanDeployment(t *testing.T, repo *persistence.Repository, id string, mutate func(*domain.CloudManifest)) {
	t.Helper()
	bundle := filepath.Join(t.TempDir(), "app.tar.gz")
	if err := os.WriteFile(bundle, []byte("bundle-"+id), 0o644); err != nil {
		t.Fatal(err)
	}
	m := domain.CloudManifest{
		Version:      "1",
		Target:       domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10", Port: 22, User: "root", Workdir: "/root/Vrooli"}},
		Scenario:     domain.ManifestScenario{ID: "app"},
		Dependencies: domain.ManifestDependencies{Resources: []string{"store", "cache"}, Scenarios: []string{"app", "records-service"}},
		Ports:        domain.ManifestPorts{"ui": 3000, "api": 3001},
		Edge:         domain.ManifestEdge{Domain: "app.example.test", Caddy: domain.ManifestCaddy{Enabled: true}},
	}
	if mutate != nil {
		mutate(&m)
	}
	raw, _ := json.Marshal(m)
	now := time.Now().UTC()
	if err := repo.CreateDeployment(context.Background(), &domain.Deployment{
		ID: id, Name: "app", ScenarioID: "app", Environment: "production",
		Status: domain.StatusDeployed, Manifest: raw, BundlePath: &bundle, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// seedInitialPlanDeployment sets up a deployment record that has not reached a
// serving target yet. Existing serving targets must use the reviewed candidate
// update operation instead of the generic initial deployment plan.
func seedInitialPlanDeployment(t *testing.T, repo *persistence.Repository, id string) {
	t.Helper()
	seedPlanDeployment(t, repo, id, nil)
	if err := repo.UpdateDeploymentStatus(context.Background(), id, domain.StatusPending, nil, nil); err != nil {
		t.Fatalf("mark initial deployment pending: %v", err)
	}
}

func countOperations(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM cloud_operations").Scan(&n); err != nil {
		t.Fatalf("count operations: %v", err)
	}
	return n
}

func postPlan(t *testing.T, router http.Handler, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var decoded map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &decoded)
	return rec, decoded
}

func nonReadOnlyCalls(calls []string) []string {
	var out []string
	for _, call := range calls {
		if !strings.Contains(call, "'cloud-target' 'release' 'list'") && !strings.Contains(call, "cloud-target release list") {
			out = append(out, call)
		}
	}
	return out
}

func errorCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}

// [REQ:STC-P0-016] Preview is pure: two previews create no operation rows
// and reach the target zero times, and return one digest.
func TestDeploymentPlanPreviewIsPureAndStable(t *testing.T) {
	srv, repo, db, router := planTestServer(t, "plan-preview")
	seedPlanDeployment(t, repo, "dep-1", nil)
	fake := srv.sshRunner.(*FakeSSHRunner)

	rec1, body1 := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)
	rec2, body2 := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)
	if rec1.Code != http.StatusOK || rec2.Code != http.StatusOK {
		t.Fatalf("preview status %d / %d: %s", rec1.Code, rec2.Code, rec1.Body.String())
	}
	if body1["plan_digest"] == "" || body1["plan_digest"] != body2["plan_digest"] {
		t.Fatalf("preview digests differ: %v vs %v", body1["plan_digest"], body2["plan_digest"])
	}
	if countOperations(t, db) != 0 {
		t.Fatalf("preview must not create operation rows")
	}
	if unexpected := nonReadOnlyCalls(fake.Calls); len(unexpected) != 0 {
		t.Fatalf("preview may only read the target's release listing: %v", unexpected)
	}
	if body1["closure_status"] != "derived" {
		t.Fatalf("expected the fixture closure to be derived, got %v", body1["closure_status"])
	}
	preview := body1["preview"].(map[string]any)
	if preview["outcome"] != execplan.OutcomeApply {
		t.Fatalf("expected apply outcome, got %v", preview["outcome"])
	}
	plan := body1["plan"].(map[string]any)
	if plan["closure_digest"] == "" {
		t.Fatalf("plan must bind the closure digest")
	}
}

// [REQ:STC-P0-016] P06-A01/A02: apply consumes the exact reviewed digest;
// a wrong digest is refused with zero effects and zero rows; the right digest
// admits exactly one operation and replays under the same request key.
func TestDeploymentPlanApplyConsumesReviewedDigest(t *testing.T) {
	srv, repo, db, router := planTestServer(t, "plan-apply")
	seedInitialPlanDeployment(t, repo, "dep-1")
	fake := srv.sshRunner.(*FakeSSHRunner)

	_, preview := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)
	digest := preview["plan_digest"].(string)

	rec, body := postPlan(t, router, "/api/v1/deployments/dep-1/plan/apply", map[string]any{"request_key": "k1"})
	if rec.Code != http.StatusBadRequest || errorCode(body) != "invalid_request" {
		t.Fatalf("missing digest: %d %s", rec.Code, rec.Body.String())
	}
	rec, body = postPlan(t, router, "/api/v1/deployments/dep-1/plan/apply", map[string]any{"plan_digest": "sha256:not-reviewed", "request_key": "k1"})
	if rec.Code != http.StatusConflict || errorCode(body) != "plan_digest_mismatch" {
		t.Fatalf("wrong digest: %d %s", rec.Code, rec.Body.String())
	}
	if countOperations(t, db) != 0 || len(nonReadOnlyCalls(fake.Calls)) != 0 {
		t.Fatalf("a refused apply must have zero rows and zero effects")
	}

	rec, body = postPlan(t, router, "/api/v1/deployments/dep-1/plan/apply", map[string]any{"plan_digest": digest, "request_key": "k1"})
	if rec.Code != http.StatusAccepted || body["state"] != "admitted" || body["plan_digest"] != digest || body["operation_id"] == "" {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	opID := body["operation_id"].(string)
	if countOperations(t, db) != 1 {
		t.Fatalf("expected one admitted operation")
	}
	op, err := repo.GetOperation(context.Background(), opID)
	if err != nil || op == nil || op.PlanDigest != digest {
		t.Fatalf("operation not persisted with the reviewed digest: %v %+v", err, op)
	}
	var stored execplan.Plan
	if err := json.Unmarshal(op.Plan, &stored); err != nil || stored.MustDigest() != digest {
		t.Fatalf("stored plan must hash to the admitted digest: %v", err)
	}

	rec, body = postPlan(t, router, "/api/v1/deployments/dep-1/plan/apply", map[string]any{"plan_digest": digest, "request_key": "k1"})
	if rec.Code != http.StatusAccepted || body["operation_id"] != opID {
		t.Fatalf("replay must return the same operation: %d %s", rec.Code, rec.Body.String())
	}
	if countOperations(t, db) != 1 {
		t.Fatalf("replay must not create a second row")
	}
}

// [REQ:STC-P0-016] P06-A02: a material precondition injected after preview
// makes apply refuse with plan_stale and zero partial effects.
func TestDeploymentPlanApplyRefusesStalePreconditions(t *testing.T) {
	srv, repo, db, router := planTestServer(t, "plan-stale")
	seedInitialPlanDeployment(t, repo, "dep-1")
	fake := srv.sshRunner.(*FakeSSHRunner)

	_, preview := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)
	digest := preview["plan_digest"].(string)
	reviewed := preview["plan"]

	// Inject: the deployment revision advances (fence bump) after review.
	if _, err := repo.BumpFence(context.Background(), "dep-1"); err != nil {
		t.Fatal(err)
	}
	rec, body := postPlan(t, router, "/api/v1/deployments/dep-1/plan/apply", map[string]any{"plan_digest": digest, "request_key": "k1", "plan": reviewed})
	if rec.Code != http.StatusConflict || errorCode(body) != "plan_stale" {
		t.Fatalf("expected plan_stale, got %d %s", rec.Code, rec.Body.String())
	}
	details := body["error"].(map[string]any)["details"].(map[string]any)
	reasons, _ := details["reasons"].([]any)
	if len(reasons) == 0 || reasons[0].(map[string]any)["kind"] != execplan.PreconditionDeploymentRevision {
		t.Fatalf("expected a deployment_revision reason, got %v", details)
	}
	if countOperations(t, db) != 0 || len(nonReadOnlyCalls(fake.Calls)) != 0 {
		t.Fatalf("stale apply must have zero rows and zero effects")
	}
}

// fakeObserver returns fixed observations; closure credentials are marked
// satisfied unless satisfyNone is set.
type fakeObserver struct {
	obs         execplan.Observations
	satisfyNone bool
}

func (f fakeObserver) Observe(_ context.Context, _ *domain.Deployment, _ domain.CloudManifest, closure *domain.Closure) (execplan.Observations, error) {
	obs := f.obs
	if closure != nil && !f.satisfyNone {
		for _, component := range closure.ComponentsOfKind(domain.ClosureKindCredentialDescriptor) {
			if component.Credential != nil {
				obs.SatisfiedInputs = append(obs.SatisfiedInputs, component.Credential.LogicalID+":"+component.Credential.Field)
			}
		}
	}
	return obs, nil
}

// [REQ:STC-P0-016] P06-A03/A04: a satisfied target yields a no-op apply with
// no operation; a required input yields one onboarding handoff.
func TestDeploymentPlanNoOpAndNeedsInput(t *testing.T) {
	srv, repo, db, router := planTestServer(t, "plan-outcomes")
	seedInitialPlanDeployment(t, repo, "dep-1")
	_ = srv

	// First learn the desired digests from a normal preview.
	_, preview := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)
	plan := preview["plan"].(map[string]any)
	planObserverOverride = fakeObserver{obs: execplan.Observations{
		ActiveReleaseDigest:       plan["release_digest"].(string),
		ActiveConfigurationDigest: plan["configuration_digest"].(string),
		ActiveClosureDigest:       plan["closure_digest"].(string),
	}}
	t.Cleanup(func() { planObserverOverride = nil })
	_, noop := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)
	if noop["plan"].(map[string]any)["outcome"] != execplan.OutcomeNoOp {
		t.Fatalf("expected no_op outcome, got %v", noop["plan"].(map[string]any)["outcome"])
	}
	rec, body := postPlan(t, router, "/api/v1/deployments/dep-1/plan/apply", map[string]any{"plan_digest": noop["plan_digest"], "request_key": "k-noop"})
	if rec.Code != http.StatusAccepted || body["state"] != "no_op" || body["operation_id"] != nil {
		t.Fatalf("no-op apply: %d %s", rec.Code, rec.Body.String())
	}
	if countOperations(t, db) != 0 {
		t.Fatalf("a no-op must not admit an operation")
	}

	planObserverOverride = fakeObserver{satisfyNone: true}
	_, needs := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)
	needsPlan := needs["plan"].(map[string]any)
	if needsPlan["outcome"] != execplan.OutcomeNeedsInput {
		t.Fatalf("expected needs_input, got %v", needsPlan["outcome"])
	}
	handoff := needsPlan["handoff"].(map[string]any)
	if handoff["owner"] != execplan.HandoffOwner || handoff["kind"] != execplan.HandoffKind || !strings.HasPrefix(handoff["reference"].(string), "vrooli-onboarding://deployments/dep-1/") {
		t.Fatalf("unexpected handoff %v", handoff)
	}
	rec, body = postPlan(t, router, "/api/v1/deployments/dep-1/plan/apply", map[string]any{"plan_digest": needs["plan_digest"], "request_key": "k-needs"})
	if rec.Code != http.StatusPreconditionRequired || errorCode(body) != "needs_input" {
		t.Fatalf("needs_input apply: %d %s", rec.Code, rec.Body.String())
	}
	next := body["error"].(map[string]any)["next_action"].(map[string]any)
	if next["reference"] != handoff["reference"] {
		t.Fatalf("apply must return the same handoff reference: %v vs %v", next["reference"], handoff["reference"])
	}
}

// [REQ:STC-P0-016] The Connect PlansService mirrors REST: same digest, same
// typed refusal code.
func TestConnectPlansServiceMirrorsREST(t *testing.T) {
	srv, repo, _, router := planTestServer(t, "plan-connect")
	seedInitialPlanDeployment(t, repo, "dep-1")
	_, preview := postPlan(t, router, "/api/v1/deployments/dep-1/plan", nil)

	path, handler := srv.PlansService().Handler()
	connectMux := http.NewServeMux()
	connectMux.Handle(path, handler)
	server := httptest.NewServer(connectMux)
	t.Cleanup(server.Close)
	client := plansv1connect.NewPlansServiceClient(http.DefaultClient, server.URL)

	resp, err := client.CompilePlan(context.Background(), connect.NewRequest(&plansv1.CompilePlanRequest{DeploymentId: "dep-1"}))
	if err != nil {
		t.Fatalf("CompilePlan: %v", err)
	}
	if resp.Msg.GetPlanDigest() != preview["plan_digest"] {
		t.Fatalf("Connect digest %s != REST digest %v", resp.Msg.GetPlanDigest(), preview["plan_digest"])
	}
	// Release delivery is the bootstrap boundary; host preparation follows it.
	actions := resp.Msg.GetPlan().GetActions()
	if len(actions) < 2 || actions[0].GetOwnerOperation() != execplan.OpReleaseDeliver || actions[1].GetOwnerOperation() != execplan.OpHostPrepare {
		t.Fatalf("expected proto actions led by release delivery then host preparation, got %v", actions)
	}
	_, err = client.ApplyPlan(context.Background(), connect.NewRequest(&plansv1.ApplyPlanRequest{DeploymentId: "dep-1", PlanDigest: "sha256:wrong", RequestKey: "k"}))
	var cerr *connect.Error
	if !errorsAs(err, &cerr) || cerr.Code() != connect.CodeAborted && cerr.Code() != connect.CodeFailedPrecondition && cerr.Code() != connect.CodeAlreadyExists {
		t.Fatalf("expected a conflict-class Connect error, got %v", err)
	}
	if !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected the digest mismatch message, got %v", err)
	}
}

// [REQ:STC-P0-016] The ad hoc VPS apply endpoints require the reviewed digest
// and refuse mismatches before touching the target.
func TestVPSSetupApplyRequiresReviewedDigest(t *testing.T) {
	srv := newTestServer()
	router := mux.NewRouter()
	api := router.PathPrefix("/api/v1").Subrouter()
	api.HandleFunc("/vps/setup/plan", srv.handleVPSSetupPlan).Methods("POST")
	api.HandleFunc("/vps/setup/apply", srv.handleVPSSetupApply).Methods("POST")
	fake := srv.sshRunner.(*FakeSSHRunner)
	bundle := filepath.Join(t.TempDir(), "app.tar.gz")
	if err := os.WriteFile(bundle, []byte("bundle"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"version":      "1.0.0",
		"target":       map[string]any{"type": "vps", "vps": map[string]any{"host": "203.0.113.10", "port": 22, "user": "root", "workdir": "/root/Vrooli"}},
		"scenario":     map[string]any{"id": "landing-page-business-suite"},
		"dependencies": map[string]any{"scenarios": []string{"landing-page-business-suite", "vrooli-autoheal"}, "resources": []string{"postgres"}, "analyzer": map[string]any{"tool": "scenario-dependency-analyzer"}},
		"bundle":       map[string]any{"include_packages": true, "include_autoheal": true, "scenarios": []string{"landing-page-business-suite", "vrooli-autoheal"}},
		"ports":        map[string]any{"ui": 3000, "api": 3001},
		"edge":         map[string]any{"domain": "example.com", "caddy": map[string]any{"enabled": true}},
	}
	rec, body := postPlan(t, router, "/api/v1/vps/setup/plan", map[string]any{"manifest": manifest, "bundle_path": bundle})
	if rec.Code != http.StatusOK || body["plan_digest"] == "" {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body.String())
	}
	steps := body["plan"].([]any)
	if steps[0].(map[string]any)["id"] != execplan.OpReleaseDeliver || steps[1].(map[string]any)["id"] != execplan.OpHostPrepare {
		t.Fatalf("legacy step view must carry action ids in execution order: %v", steps[:2])
	}
	rec, body = postPlan(t, router, "/api/v1/vps/setup/apply", map[string]any{"manifest": manifest, "bundle_path": bundle})
	if rec.Code != http.StatusBadRequest || errorCode(body) != "invalid_request" {
		t.Fatalf("apply without digest: %d %s", rec.Code, rec.Body.String())
	}
	rec, body = postPlan(t, router, "/api/v1/vps/setup/apply", map[string]any{"manifest": manifest, "bundle_path": bundle, "plan_digest": "sha256:stale"})
	if rec.Code != http.StatusConflict || errorCode(body) != "plan_digest_mismatch" {
		t.Fatalf("apply with wrong digest: %d %s", rec.Code, rec.Body.String())
	}
	if len(fake.Calls) != 0 {
		t.Fatalf("refused apply must not reach the target: %v", fake.Calls)
	}
}

func TestAdHocVPSApplyRequiresDurableDeployment(t *testing.T) {
	srv := newTestServer()
	rec := httptest.NewRecorder()
	_, ok := srv.admitAdHocOperation(context.Background(), rec, "", "request-1", &execplan.Plan{})
	if ok {
		t.Fatal("ad hoc VPS apply must not execute without a durable deployment owner")
	}
	if rec.Code != http.StatusBadRequest || errorCodeFromResponse(t, rec) != "invalid_request" {
		t.Fatalf("expected typed durable-owner refusal, got %d %s", rec.Code, rec.Body.String())
	}
}

func errorCodeFromResponse(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	return errorCode(body)
}

func errorsAs(err error, target **connect.Error) bool {
	for err != nil {
		if cerr, ok := err.(*connect.Error); ok {
			*target = cerr
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}

// TestDeploymentPlanCompileBuildsOrRefusesBundle [REQ:STC-P0-028] proves the
// preview path shares the execute path's bundle contract: force_bundle_build
// without a release builder is a typed refusal rather than a silently
// unchanged digest, and a plain preview of a deployment with a recorded
// bundle stays pure.
func TestDeploymentPlanCompileBuildsOrRefusesBundle(t *testing.T) {
	_, repo, _, router := planTestServer(t, "plan-bundle")
	seedPlanDeployment(t, repo, "dep-1", nil)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/plan", strings.NewReader(`{"scope":"full","force_bundle_build":true}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("forced rebuild without a builder: status %d body %s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Error struct {
			Code    string            `json:"code"`
			Details map[string]string `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if refused := envelope.Error; refused.Code != "invalid_request" || refused.Details["step"] != "bundle_build" {
		t.Fatalf("refusal must name the bundle_build step: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/deployments/dep-1/plan", strings.NewReader(`{"scope":"full"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("plain preview: status %d body %s", rec.Code, rec.Body.String())
	}
}
