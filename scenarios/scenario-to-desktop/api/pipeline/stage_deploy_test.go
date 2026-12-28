package pipeline

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/deploy"
	"scenario-to-desktop-api/generation"
)

// testDeployFactory creates a factory that returns clients pointed at the test server.
func testDeployFactory(serverURL string) LPBSClientFactory {
	return func(_ string, resolveLegacy func() string) *deploy.LPBSClient {
		token := ""
		if resolveLegacy != nil {
			token = resolveLegacy()
		}
		return deploy.NewLPBSClientWithResolver(
			func(_ context.Context) (string, error) { return serverURL, nil },
			http.DefaultClient,
			token,
		)
	}
}

// newTestDeployStage supplies the shared deterministic clock and test server
// client used by deployment-stage integration cases. Per-test collaborators
// remain explicit at the call site.
func newTestDeployStage(t *testing.T, serverURL string, extra ...DeployStageOption) *DeployStage {
	t.Helper()
	t.Setenv("LPBS_SERVICE_SECRET", "test-token")
	options := []DeployStageOption{
		WithDeployClientFactory(testDeployFactory(serverURL)),
		WithDeployTimeProvider(newMockTP()),
	}
	return NewDeployStage(append(options, extra...)...)
}

func TestVerifyExpectedArtifactDigestBindsFinalBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "artifact.bin")
	contents := []byte("final-candidate-bytes")
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(contents)
	want := "sha256:" + hex.EncodeToString(sum[:])
	if err := verifyExpectedArtifactDigest(path, want); err != nil {
		t.Fatalf("matching digest rejected: %v", err)
	}
	if err := verifyExpectedArtifactDigest(path, "sha256:"+strings.Repeat("0", 64)); err == nil {
		t.Fatal("mismatched candidate digest was accepted")
	}
}

func TestDeployStageCollectsOnlyMatchingDurableCandidateArtifacts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "qualified.AppImage")
	contents := []byte("qualified-candidate")
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(contents)
	expected := "sha256:" + hex.EncodeToString(sum[:])
	store := build.NewStore()
	store.Save(&build.Status{
		BuildID:      "build-1",
		ScenarioName: "qualified-app",
		Status:       BuildStatusReady,
		PlatformResults: map[string]*build.PlatformResult{
			"linux-x64": {Platform: "linux-x64", Status: BuildStatusReady, Artifact: path},
		},
	})
	stage := NewDeployStage(WithDeployBuildStore(store))
	input := &StageInput{Config: &PipelineConfig{
		ScenarioName:            "qualified-app",
		ArtifactManifestDigest:  "sha256:manifest",
		ExpectedArtifactDigests: map[string]string{"linux-x64": expected},
	}}

	got := stage.collectArtifacts(input)
	if got["linux-x64"] != path {
		t.Fatalf("durable candidate artifacts = %v, want %q", got, path)
	}

	input.Config.ExpectedArtifactDigests["linux-x64"] = "sha256:" + strings.Repeat("0", 64)
	if got := stage.collectArtifacts(input); len(got) != 0 {
		t.Fatalf("mismatched durable candidate was selected: %v", got)
	}
}

func TestReleaseDeployRetainsCandidateAndDurableResultCarriesRefAcrossRetry(t *testing.T) {
	s3 := newTestS3Server()
	defer s3.Close()
	lpbs := newTestDeployServer(t, s3.URL)
	defer lpbs.Close()
	path := filepath.Join(t.TempDir(), "candidate.bin")
	contents := []byte("qualified final candidate")
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(contents)
	want := "sha256:" + hex.EncodeToString(sum[:])
	manifest := "sha256:" + strings.Repeat("a", 64)
	custody, err := artifactcustody.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	q := &CandidateQualificationBinding{Scenario: "demo", ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactManifestDigest: manifest, Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 3, CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 7}
	input := &StageInput{Config: &PipelineConfig{ScenarioName: "demo", ArtifactManifestDigest: manifest, ExpectedArtifactDigests: map[string]string{"linux-x64": want}, DeployConfig: &DeployConfig{ScenarioName: "lpbs", RemoteProfile: "prod", AppKey: "demo-app", ReleaseID: "release-1", CandidateID: q.CandidateID, DestinationRevisionID: q.DestinationRevisionID, AuthorizationEpoch: q.AuthorizationEpoch, ReadinessReviewKey: "review-1", Channel: q.Channel, CandidateQualification: q}}, BuildResult: &build.Status{PlatformResults: map[string]*build.PlatformResult{"linux-x64": {Status: BuildStatusReady, Artifact: path}}}}
	stage := newTestDeployStage(t, lpbs.URL, WithDeployArtifactCustody(custody))
	var priorObject string
	for attempt := 0; attempt < 2; attempt++ {
		got := stage.Execute(context.Background(), input)
		if got.Status != StatusCompleted {
			t.Fatalf("attempt %d: status=%s err=%s", attempt, got.Status, got.Error)
		}
		deployResult, ok := got.Details.(*DeployResult)
		if !ok || len(deployResult.Artifacts) != 1 || deployResult.Artifacts[0].CustodyObjectID == "" {
			t.Fatalf("durable custody ref missing: %#v", got.Details)
		}
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var decoded struct {
			Details struct {
				Artifacts []DeployArtifactResult `json:"artifacts"`
			} `json:"details"`
		}
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatal(err)
		}
		if len(decoded.Details.Artifacts) != 1 || decoded.Details.Artifacts[0].CustodyObjectID != deployResult.Artifacts[0].CustodyObjectID {
			t.Fatalf("custody ref did not survive durable serialization: %s", encoded)
		}
		if attempt == 1 && deployResult.Artifacts[0].CustodyObjectID != priorObject {
			t.Fatal("retry rebound candidate to a different custody object")
		}
		priorObject = deployResult.Artifacts[0].CustodyObjectID
	}
}

// newTestDeployServer creates an LPBS test server that handles profile listing,
// profile testing, and proxy requests (presign/commit/apply).
func newTestDeployServer(t *testing.T, s3URL string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode([]deploy.RemoteProfile{
				{ID: 1, Tag: "prod", APIBase: "https://prod.example.com/api/v1", Status: "active"},
			})
		case r.URL.Path == "/api/v1/admin/remote-profiles/1/test" && r.Method == "POST":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/api/v1/admin/remote-profiles/1/proxy" && r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			var payload map[string]interface{}
			_ = json.Unmarshal(body, &payload)
			path, _ := payload["path"].(string)
			switch {
			case strings.Contains(path, "presign-upload"):
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"upload_url": s3URL + "/bucket/object",
					"bucket":     "test-bucket",
					"object_key": "uploads/artifact",
				})
			case strings.Contains(path, "commit"):
				_, _ = w.Write([]byte(`{"id":42}`))
			case strings.Contains(path, "apply"):
				_, _ = w.Write([]byte(`{"ok":true}`))
			case strings.Contains(path, "/admin/download-channels/head"):
				_, _ = w.Write([]byte(`{"revision":0}`))
			case strings.Contains(path, "/admin/download-channels/promote"):
				_, _ = w.Write([]byte(`{"app_key":"demo-app","variant_key":"default","predecessor_revision":0,"revision":1,"artifact_ids":{"linux":42},"release_id":"release-1","artifact_manifest_digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","candidate_id":"candidate-1","destination_revision_id":"destination-1","authorization_epoch":7,"readiness_review_key":"review-1"}`))
			default:
				t.Errorf("unexpected proxy path: %s", path)
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func newTestS3Server() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func TestDeployStage_Name(t *testing.T) {
	stage := NewDeployStage()
	if stage.Name() != StageDeploy {
		t.Errorf("expected %q, got %q", StageDeploy, stage.Name())
	}
}

func TestDeployStage_Dependencies(t *testing.T) {
	stage := NewDeployStage()
	deps := stage.Dependencies()
	if len(deps) != 1 || deps[0] != StageSmokeTest {
		t.Errorf("expected [%q], got %v", StageSmokeTest, deps)
	}
}

func TestDeployStage_CanSkip(t *testing.T) {
	stage := NewDeployStage()

	// No deploy config → skip
	if !stage.CanSkip(&StageInput{Config: &PipelineConfig{}}) {
		t.Error("expected CanSkip=true when DeployConfig is nil")
	}

	// With deploy config → don't skip
	if stage.CanSkip(&StageInput{Config: &PipelineConfig{DeployConfig: &DeployConfig{AppKey: "test"}}}) {
		t.Error("expected CanSkip=false when DeployConfig is set")
	}
}

func TestDeployStageRejectsDevelopmentLocalBundle(t *testing.T) {
	stage := NewDeployStage()
	result := stage.Execute(context.Background(), &StageInput{
		Config:                 &PipelineConfig{DeployConfig: &DeployConfig{AppKey: "demo"}},
		ResourceDeploymentPlan: &ResourceDeploymentPlan{ArtifactTrustMode: "development-local", Promotable: false},
	})
	if result.Status != StatusFailed || !strings.Contains(result.Error, "non-promotable") {
		t.Fatalf("result = %#v, want development-local promotion refusal", result)
	}
}

func TestDeployStage_Execute_NilConfig(t *testing.T) {
	stage := NewDeployStage(WithDeployTimeProvider(newMockTP()))

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{},
	})

	if result.Status != StatusFailed {
		t.Errorf("expected failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "deploy config not set") {
		t.Errorf("unexpected error: %s", result.Error)
	}
}

func TestDeployStage_Execute_MissingServiceToken(t *testing.T) {
	// Ensure env var is unset and secrets file lookup cannot find a value.
	t.Setenv("LPBS_SERVICE_SECRET", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_ROOT", t.TempDir())
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	tmpWD := t.TempDir()
	if err := os.Chdir(tmpWD); err != nil {
		t.Fatalf("chdir tempdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	stage := NewDeployStage(WithDeployTimeProvider(newMockTP()))

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			DeployConfig: &DeployConfig{
				ScenarioName:  "lpbs",
				RemoteProfile: "prod",
				AppKey:        "my-app",
			},
		},
	})

	if result.Status != StatusFailed {
		t.Errorf("expected failed, got %s", result.Status)
	}
	if strings.Contains(result.Error, "LPBS_SERVICE_SECRET") {
		t.Errorf("unexpected error: %s", result.Error)
	}
}

func TestDeployStage_Execute_InlineConfig(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	// Create temp artifact
	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "app.exe")
	_ = os.WriteFile(artifactPath, []byte("binary"), 0o644)

	dm := newTestDMServer(t, true)
	defer dm.Close()
	stage := newTestDeployStage(t, lpbsServer.URL, WithDeployDMClientFactory(testDMClientFactory(dm.URL)))

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version: "1.0.0",
			DeployConfig: &DeployConfig{
				ScenarioName:  "lpbs",
				RemoteProfile: "prod", DeploymentManagerProfileID: "profile-1",
				AppKey: "my-app",
			},
		},
		Provenance: &BuildProvenance{GitCommitHash: "abc123"}, BuildResult: &build.Status{
			PlatformResults: map[string]*build.PlatformResult{
				"win": {Status: BuildStatusReady, Artifact: artifactPath},
			},
		},
	})

	if result.Status != StatusCompleted {
		t.Fatalf("expected completed, got %s: %s", result.Status, result.Error)
	}

	// Verify details
	deployResult, ok := result.Details.(*DeployResult)
	if !ok {
		t.Fatalf("expected *DeployResult, got %T", result.Details)
	}
	if len(deployResult.Artifacts) != 1 {
		t.Errorf("expected 1 artifact, got %d", len(deployResult.Artifacts))
	}
	if deployResult.Artifacts[0].ArtifactID != 42 {
		t.Errorf("expected artifact ID 42, got %d", deployResult.Artifacts[0].ArtifactID)
	}
	digest := sha512.Sum512([]byte("binary"))
	if deployResult.Artifacts[0].SHA512 != hex.EncodeToString(digest[:]) {
		t.Errorf("expected artifact sha512 %s, got %s", hex.EncodeToString(digest[:]), deployResult.Artifacts[0].SHA512)
	}
	if deployResult.UpdateURL == "" {
		t.Error("expected update URL to be derived")
	}
}

func TestDeployStage_ReleaseBoundDeployFailsWhenUpdateURLCannotBeDerived(t *testing.T) {
	var profileLookups int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == http.MethodGet:
			profileLookups++
			if profileLookups == 1 {
				_ = json.NewEncoder(w).Encode([]deploy.RemoteProfile{{ID: 1, Tag: "prod", Status: "active"}})
				return
			}
			_ = json.NewEncoder(w).Encode([]deploy.RemoteProfile{})
		case r.URL.Path == "/api/v1/admin/remote-profiles/1/test" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	stage := newTestDeployStage(t, server.URL)
	result := stage.Execute(context.Background(), &StageInput{Config: &PipelineConfig{
		Version:                "1.0.0",
		ArtifactManifestDigest: "sha256:" + strings.Repeat("0", 64),
		ExpectedArtifactDigests: map[string]string{
			"win": "sha256:" + strings.Repeat("0", 64),
		},
		DeployConfig: &DeployConfig{ScenarioName: "lpbs", RemoteProfile: "prod", AppKey: "my-app", ReleaseID: "release-1", CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 1, ReadinessReviewKey: "review-1", Channel: "stable"},
	}})
	if result.Status != StatusFailed || !strings.Contains(result.Error, "could not derive update URL") {
		t.Fatalf("release-bound deploy result = %#v", result)
	}
}

func TestDeployStage_ReleaseBoundDeployRejectsConfiguredURLOutsideOwnerDestination(t *testing.T) {
	server := newTestDeployServer(t, "http://unused.example")
	defer server.Close()
	stage := newTestDeployStage(t, server.URL)
	result := stage.Execute(context.Background(), &StageInput{Config: &PipelineConfig{
		Version:                "1.0.0",
		ArtifactManifestDigest: "sha256:" + strings.Repeat("0", 64),
		ExpectedArtifactDigests: map[string]string{
			"win": "sha256:" + strings.Repeat("0", 64),
		},
		DeployConfig: &DeployConfig{
			ScenarioName:  "lpbs",
			RemoteProfile: "prod",
			AppKey:        "my-app",
			UpdateURL:     "https://unexpected.example/updates/my-app",
			ReleaseID:     "release-1",
			CandidateID:   "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 1, ReadinessReviewKey: "review-1",
			Channel: "stable",
		},
	}})
	if result.Status != StatusFailed || !strings.Contains(result.Error, "does not match owner-derived destination") {
		t.Fatalf("release-bound URL mismatch result = %#v", result)
	}
}

func TestDeployStageRejectsPackageThatChecksAnotherFeed(t *testing.T) {
	const owner = "https://prod.example.com/api/v1/updates/my-app"
	for name, tc := range map[string]struct {
		feed     string
		release  bool
		rejected bool
	}{
		"local feed, plain deploy":  {"http://127.0.0.1:39565/api/v1/updates/my-app", false, true},
		"local feed, release":       {"http://127.0.0.1:39565/api/v1/updates/my-app", true, true},
		"other feed, release":       {"https://other.example/updates/my-app", true, true},
		"other feed, plain deploy":  {"https://other.example/updates/my-app", false, false},
		"destination feed, release": {owner + "/", true, false},
		"destination feed, plain":   {owner, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			server := newTestDeployServer(t, "http://unused.example")
			defer server.Close()
			deployConfig := &DeployConfig{ScenarioName: "lpbs", RemoteProfile: "prod", AppKey: "my-app"}
			if tc.release {
				deployConfig.ReleaseID, deployConfig.CandidateID, deployConfig.DestinationRevisionID = "release-1", "candidate-1", "destination-1"
				deployConfig.AuthorizationEpoch, deployConfig.ReadinessReviewKey, deployConfig.Channel = 1, "review-1", "stable"
			}
			result := newTestDeployStage(t, server.URL).Execute(context.Background(), &StageInput{Config: &PipelineConfig{
				Version:                 "1.0.0",
				ArtifactManifestDigest:  "sha256:" + strings.Repeat("0", 64),
				ExpectedArtifactDigests: map[string]string{"win": "sha256:" + strings.Repeat("0", 64)},
				UpdateConfig:            &generation.UpdateConfig{Provider: "generic", Generic: &generation.GenericUpdateConfig{URL: tc.feed}},
				DeployConfig:            deployConfig,
			}})
			// Without artifacts every accepted case still stops, but later and for that reason.
			if result.Status != StatusFailed {
				t.Fatalf("result = %#v", result)
			}
			if rejected := strings.Contains(result.Error, "packaged app checks"); rejected != tc.rejected {
				t.Fatalf("rejected=%v, want %v: %s", rejected, tc.rejected, result.Error)
			}
		})
	}
}

func TestDeployStage_ReleaseBoundDeployRequiresDurableIdentity(t *testing.T) {
	stage := NewDeployStage(WithDeployTimeProvider(newMockTP()))
	result := stage.Execute(context.Background(), &StageInput{Config: &PipelineConfig{
		ArtifactManifestDigest:  "sha256:manifest",
		ExpectedArtifactDigests: map[string]string{"linux-x64": "sha256:artifact"},
		DeployConfig:            &DeployConfig{AppKey: "my-app", ReleaseID: "release-1", Channel: "stable"},
	}})
	if result.Status != StatusFailed || !strings.Contains(result.Error, "candidate, destination, authorization epoch, and readiness review identity") {
		t.Fatalf("release-bound identity result = %#v", result)
	}
}

func TestDeployStage_ReleaseBoundDeploySkipsLegacyApprovalGate(t *testing.T) {
	dmServer := newTestDMServer(t, true)
	defer dmServer.Close()
	var dmFactoryCalls int

	server := newTestDeployServer(t, "http://unused.example")
	defer server.Close()
	stage := newTestDeployStage(t, server.URL,
		WithDeployDMClientFactory(func(context.Context) (*deploy.DMClient, error) {
			dmFactoryCalls++
			return deploy.NewDMClientWithResolver(func(context.Context) (string, error) { return dmServer.URL, nil }, http.DefaultClient), nil
		}),
	)

	result := stage.Execute(context.Background(), &StageInput{Config: &PipelineConfig{
		Version:                 "1.0.0",
		ArtifactManifestDigest:  "sha256:" + strings.Repeat("0", 64),
		ExpectedArtifactDigests: map[string]string{"win": "sha256:" + strings.Repeat("0", 64)},
		DeployConfig: &DeployConfig{
			ScenarioName:               "lpbs",
			RemoteProfile:              "prod",
			AppKey:                     "my-app",
			DeploymentManagerProfileID: "profile-1",
			ReleaseID:                  "release-1",
			CandidateID:                "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 1, ReadinessReviewKey: "review-1",
			Channel:   "stable",
			UpdateURL: "https://unexpected.example/updates/my-app",
		},
	}})

	if result.Status != StatusFailed || !strings.Contains(result.Error, "does not match owner-derived destination") {
		t.Fatalf("release-bound deploy result = %#v", result)
	}
	if dmFactoryCalls != 0 {
		t.Fatalf("release-bound deploy constructed legacy approval client %d time(s)", dmFactoryCalls)
	}
}

func TestDeployStage_ReleaseBoundDeployRejectsUnapprovedArtifactTarget(t *testing.T) {
	server := newTestDeployServer(t, "http://unused.example")
	defer server.Close()
	stage := newTestDeployStage(t, server.URL)
	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version:                "1.0.0",
			ArtifactManifestDigest: "sha256:" + strings.Repeat("0", 64),
			ExpectedArtifactDigests: map[string]string{
				"win": "sha256:" + strings.Repeat("0", 64),
			},
			DeployConfig: &DeployConfig{
				ScenarioName:  "lpbs",
				RemoteProfile: "prod",
				AppKey:        "my-app",
				ReleaseID:     "release-1",
				CandidateID:   "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 1, ReadinessReviewKey: "review-1",
				Channel: "stable",
			},
		},
		BuildResult: &build.Status{PlatformResults: map[string]*build.PlatformResult{
			"win":   {Status: BuildStatusReady, Artifact: "approved.exe"},
			"linux": {Status: BuildStatusReady, Artifact: "unapproved.AppImage"},
		}},
	})
	if result.Status != StatusFailed || !strings.Contains(result.Error, "exact approved artifact target set") {
		t.Fatalf("release-bound target-set result = %#v", result)
	}
}

func TestDeployStage_Execute_SavedTarget(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	// Create temp artifact
	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "app.exe")
	_ = os.WriteFile(artifactPath, []byte("binary"), 0o644)

	// Set up target repo
	targetDir := t.TempDir()
	repo := deploy.NewTargetRepository(filepath.Join(targetDir, "deploy-targets.json"))
	_ = repo.Save("production", &deploy.DeployTarget{
		Label:         "Production",
		ScenarioName:  "lpbs",
		RemoteProfile: "prod", DeploymentManagerProfileID: "profile-1",
	})

	dm := newTestDMServer(t, true)
	defer dm.Close()
	stage := newTestDeployStage(t, lpbsServer.URL, WithDeployDMClientFactory(testDMClientFactory(dm.URL)), WithDeployTargetRepo(repo))

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version: "1.0.0",
			DeployConfig: &DeployConfig{
				TargetName: "production",
				AppKey:     "my-app",
			},
		},
		Provenance: &BuildProvenance{GitCommitHash: "abc123"}, BuildResult: &build.Status{
			PlatformResults: map[string]*build.PlatformResult{
				"linux": {Status: BuildStatusReady, Artifact: artifactPath},
			},
		},
	})

	if result.Status != StatusCompleted {
		t.Fatalf("expected completed, got %s: %s", result.Status, result.Error)
	}
}

func TestDeployStage_Execute_NoArtifacts(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	stage := newTestDeployStage(t, lpbsServer.URL)

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			DeployConfig: &DeployConfig{
				ScenarioName:  "lpbs",
				RemoteProfile: "prod",
				AppKey:        "my-app",
			},
		},
		// No BuildResult → no artifacts
	})

	if result.Status != StatusFailed {
		t.Errorf("expected failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "no built artifacts") {
		t.Errorf("unexpected error: %s", result.Error)
	}
}

func TestDeployStage_Execute_Cancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	stage := NewDeployStage(WithDeployTimeProvider(newMockTP()))

	result := stage.Execute(ctx, &StageInput{
		Config: &PipelineConfig{
			DeployConfig: &DeployConfig{
				ScenarioName:  "lpbs",
				RemoteProfile: "prod",
				AppKey:        "my-app",
			},
		},
	})

	if result.Status != StatusCancelled {
		t.Errorf("expected cancelled, got %s", result.Status)
	}
}

func TestDeployStage_Execute_MissingInlineConfig(t *testing.T) {
	t.Setenv("LPBS_SERVICE_SECRET", "test-token")

	stage := NewDeployStage(WithDeployTimeProvider(newMockTP()))

	// Missing scenario_name
	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			DeployConfig: &DeployConfig{
				RemoteProfile: "prod",
				AppKey:        "my-app",
			},
		},
	})
	if result.Status != StatusFailed {
		t.Errorf("expected failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "scenario_name") {
		t.Errorf("expected scenario_name error, got: %s", result.Error)
	}

	// Missing remote_profile
	result = stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			DeployConfig: &DeployConfig{
				ScenarioName: "lpbs",
				AppKey:       "my-app",
			},
		},
	})
	if result.Status != StatusFailed {
		t.Errorf("expected failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "remote_profile") {
		t.Errorf("expected remote_profile error, got: %s", result.Error)
	}
}

func TestDeployStage_Execute_TargetNotFound(t *testing.T) {
	t.Setenv("LPBS_SERVICE_SECRET", "test-token")

	targetDir := t.TempDir()
	repo := deploy.NewTargetRepository(filepath.Join(targetDir, "deploy-targets.json"))

	stage := NewDeployStage(
		WithDeployTargetRepo(repo),
		WithDeployTimeProvider(newMockTP()),
	)

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			DeployConfig: &DeployConfig{
				TargetName: "nonexistent",
				AppKey:     "my-app",
			},
		},
	})
	if result.Status != StatusFailed {
		t.Errorf("expected failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "nonexistent") {
		t.Errorf("expected target name in error, got: %s", result.Error)
	}
}

func TestDeployStage_Execute_RemoteProfileTestFails(t *testing.T) {
	// LPBS server that fails profile test
	lpbsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode([]deploy.RemoteProfile{
				{ID: 1, Tag: "prod"},
			})
		case r.URL.Path == "/api/v1/admin/remote-profiles/1/test" && r.Method == "POST":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("session expired"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer lpbsServer.Close()

	stage := newTestDeployStage(t, lpbsServer.URL)

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			DeployConfig: &DeployConfig{
				ScenarioName:  "lpbs",
				RemoteProfile: "prod",
				AppKey:        "my-app",
			},
		},
	})

	if result.Status != StatusFailed {
		t.Errorf("expected failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "deploy failed") {
		t.Errorf("expected deploy failed error, got: %s", result.Error)
	}
}

// newMockTP creates a mock time provider for deploy stage tests.
func newMockTP() *mockTimeProvider {
	return &mockTimeProvider{now: 1000}
}

// testDMClientFactory creates a factory pointing at a test DM server.
func testDMClientFactory(serverURL string) DMClientFactory {
	return func(_ context.Context) (*deploy.DMClient, error) {
		return deploy.NewDMClientWithResolver(
			func(_ context.Context) (string, error) { return serverURL, nil },
			http.DefaultClient,
		), nil
	}
}

func newTestDMServer(t *testing.T, ready bool) *httptest.Server {
	return gateServer(t, func() string {
		if ready {
			return "approved"
		}
		return "pending"
	})
}
func gateServer(t *testing.T, status func() string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["profile_id"] != "profile-1" || body["git_commit_hash"] != "abc123" || r.Method != "POST" {
			t.Errorf("invalid gate request %v %v", body, err)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/CheckReleaseGate") {
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		state := status()
		_ = json.NewEncoder(w).Encode(map[string]any{"profile_id": "profile-1", "git_commit_hash": "abc123", "ready": state == "approved", "platforms": []map[string]any{{"platform": "win", "required": true, "status": state}, {"platform": "linux", "required": true, "status": state}}})
	}))
}
func TestDeployStage_Execute_GateReady(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	dmServer := newTestDMServer(t, true)
	defer dmServer.Close()

	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "app.exe")
	_ = os.WriteFile(artifactPath, []byte("binary"), 0o644)

	stage := newTestDeployStage(t, lpbsServer.URL, WithDeployDMClientFactory(testDMClientFactory(dmServer.URL)))

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version: "1.0.0",
			DeployConfig: &DeployConfig{
				ScenarioName:               "lpbs",
				RemoteProfile:              "prod",
				AppKey:                     "my-app",
				DeploymentManagerProfileID: "profile-1",
			},
		},
		Provenance: &BuildProvenance{GitCommitHash: "abc123"},
		BuildResult: &build.Status{
			PlatformResults: map[string]*build.PlatformResult{
				"win": {Status: BuildStatusReady, Artifact: artifactPath},
			},
		},
	})

	if result.Status != StatusCompleted {
		t.Fatalf("expected completed, got %s: %s", result.Status, result.Error)
	}
}

func TestDeployStage_Execute_GateBlocked_Timeout(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	dmServer := newTestDMServer(t, false)
	defer dmServer.Close()

	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "app.exe")
	_ = os.WriteFile(artifactPath, []byte("binary"), 0o644)

	stage := newTestDeployStage(t, lpbsServer.URL, WithDeployDMClientFactory(testDMClientFactory(dmServer.URL)))

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version: "1.0.0",
			DeployConfig: &DeployConfig{
				ScenarioName:               "lpbs",
				RemoteProfile:              "prod",
				AppKey:                     "my-app",
				DeploymentManagerProfileID: "profile-1",
				GateTimeout:                "100ms",
				GatePollInterval:           "10ms",
			},
		},
		Provenance: &BuildProvenance{GitCommitHash: "abc123"},
		BuildResult: &build.Status{
			PlatformResults: map[string]*build.PlatformResult{
				"win": {Status: BuildStatusReady, Artifact: artifactPath},
			},
		},
	})

	if result.Status != StatusFailed {
		t.Fatalf("expected failed, got %s", result.Status)
	}
	if !strings.Contains(result.Error, "timed out") {
		t.Errorf("expected timeout error, got: %s", result.Error)
	}
}

func TestDeployStage_Execute_DMUnreachable(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "app.exe")
	_ = os.WriteFile(artifactPath, []byte("binary"), 0o644)

	stage := newTestDeployStage(t, lpbsServer.URL, WithDeployDMClientFactory(testDMClientFactory("http://127.0.0.1:1")))

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version: "1.0.0",
			DeployConfig: &DeployConfig{
				ScenarioName:               "lpbs",
				RemoteProfile:              "prod",
				AppKey:                     "my-app",
				DeploymentManagerProfileID: "profile-1",
			},
		},
		Provenance: &BuildProvenance{GitCommitHash: "abc123"},
		BuildResult: &build.Status{
			PlatformResults: map[string]*build.PlatformResult{
				"win": {Status: BuildStatusReady, Artifact: artifactPath},
			},
		},
	})

	if result.Status != StatusFailed {
		t.Fatalf("expected failed, got %s", result.Status)
	}
}

func TestDeployStage_Execute_NoProfileID_Refused(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "app.exe")
	_ = os.WriteFile(artifactPath, []byte("binary"), 0o644)

	stage := newTestDeployStage(t, lpbsServer.URL)

	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version: "1.0.0",
			DeployConfig: &DeployConfig{
				ScenarioName:  "lpbs",
				RemoteProfile: "prod",
				AppKey:        "my-app",
			},
		},
		BuildResult: &build.Status{
			PlatformResults: map[string]*build.PlatformResult{
				"win": {Status: BuildStatusReady, Artifact: artifactPath},
			},
		},
	})

	if result.Status != StatusFailed || !strings.Contains(result.Error, "deployment-manager profile") {
		t.Fatalf("expected missing approval refusal, got %s: %s", result.Status, result.Error)
	}
}

func TestDeployStage_Execute_GateBlocked_ThenClears(t *testing.T) {
	s3Server := newTestS3Server()
	defer s3Server.Close()

	lpbsServer := newTestDeployServer(t, s3Server.URL)
	defer lpbsServer.Close()

	var callCount int
	dmServer := gateServer(t, func() string {
		callCount++
		switch callCount {
		case 1, 2:
			return "pending"
		default:
			return "approved"
		}
	})
	defer dmServer.Close()

	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "app.exe")
	_ = os.WriteFile(artifactPath, []byte("binary"), 0o644)

	stage := newTestDeployStage(t, lpbsServer.URL, WithDeployDMClientFactory(testDMClientFactory(dmServer.URL)))

	var gateBlocked bool
	result := stage.Execute(context.Background(), &StageInput{
		Config: &PipelineConfig{
			Version: "1.0.0",
			DeployConfig: &DeployConfig{
				ScenarioName:               "lpbs",
				RemoteProfile:              "prod",
				AppKey:                     "my-app",
				DeploymentManagerProfileID: "profile-1",
				GateTimeout:                "30s",
				GatePollInterval:           "10ms",
			},
		},
		Provenance: &BuildProvenance{GitCommitHash: "abc123"},
		BuildResult: &build.Status{
			PlatformResults: map[string]*build.PlatformResult{
				"win": {Status: BuildStatusReady, Artifact: artifactPath},
			},
		},
		GateStateReporter: func(blocked bool) {
			gateBlocked = blocked
		},
	})

	if result.Status != StatusCompleted {
		t.Fatalf("expected completed, got %s: %s", result.Status, result.Error)
	}
	if callCount < 3 {
		t.Errorf("expected at least 3 gate checks, got %d", callCount)
	}
	_ = gateBlocked
}

func TestStandaloneStagingRefusesMissingReview(t *testing.T) {
	server := gateServer(t, func() string { return "missing" })
	defer server.Close()
	stage := NewDeployStage(WithDeployDMClientFactory(testDMClientFactory(server.URL)))
	input := &StageInput{Provenance: &BuildProvenance{GitCommitHash: "abc123"}}
	err := stage.handleApprovalGate(t.Context(), input, &StageResult{}, &DeployConfig{DeploymentManagerProfileID: "profile-1", GateTimeout: "500ms"}, []string{"win"})
	if err == nil || !strings.Contains(err.Error(), "missing deployment-manager approval for win") {
		t.Fatalf("missing review: %v", err)
	}
}
