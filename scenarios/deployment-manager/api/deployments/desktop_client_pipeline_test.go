package deployments

import (
	"context"
	"deployment-manager/releases"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"google.golang.org/protobuf/proto"
)

func TestPrivateInstallerRequestsSharedRuntimeReadiness(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var envelope pipelinev1.PipelineRunRequest
		body, err := io.ReadAll(r.Body)
		if err != nil || proto.Unmarshal(body, &envelope) != nil {
			t.Error("invalid pipeline request")
			http.Error(w, "bad input", http.StatusBadRequest)
			return
		}
		cfg := envelope.GetConfig()
		if cfg.GetStrategyId() != "electron-optimized" || !cfg.GetOptimizationProfile().GetSharedRuntimeReadiness() ||
			cfg.GetLocationMode() != "staging" || cfg.GetArtifactTrustMode() != "development-local" ||
			cfg.GetSign() || cfg.GetPublish() || cfg.GetDistribute() || cfg.GetDeploy() != nil {
			t.Error("private runtime must launch on critical readiness without signing or publishing")
		}
		w.Header().Set("Content-Type", "application/proto")
		response, err := proto.Marshal(&pipelinev1.PipelineRunResponse{PipelineId: "job-1"})
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(response)
	}))
	defer server.Close()
	client := &DesktopPackagerClient{httpClient: server.Client(), baseURL: server.URL}
	id, err := client.Pack(t.Context(), "web-console", "linux", "key")
	if id != "job-1" || err != nil {
		t.Fatalf("private job %q: %v", id, err)
	}
}

func testRetainedArtifact() *pipelinev1.CandidateArtifactRef {
	return &pipelinev1.CandidateArtifactRef{ObjectId: "retained-1", TargetIdentity: &pipelinev1.CandidateTargetIdentity{Id: "linux-x64", Platform: "linux", Os: "linux", Architecture: "x64", Format: "appimage"}, Size: 1024, Sha256: "sha256:artifact", SignatureDigest: "sha512:approved", SignerRef: "release-authority"}
}

func TestRunPublishPipelineConnectRequestsDeployOnly(t *testing.T) {
	signatures := candidateAppImageSignatures(&releases.CandidateRecord{Candidate: releases.Candidate{Artifacts: []releases.CandidateArtifact{
		{Target: releases.TargetIdentity{ID: "linux-x64", OS: "linux", Format: "AppImage"}, SignatureDigest: "sha512:approved", SignerRef: "release-authority"},
		{Target: releases.TargetIdentity{ID: "windows-x64", OS: "windows", Format: "exe"}, SignatureDigest: "sha256:windows", SignerRef: "msi-owner"},
	}}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request: %v", err)
		}
		envelope := &pipelinev1.PipelineRunRequest{}
		if err := proto.Unmarshal(body, envelope); err != nil {
			t.Fatalf("decode Connect request: %v", err)
		}
		if len(envelope.GetConfig().GetStages()) != 1 || envelope.GetConfig().GetStages()[0].String() != "STAGE_NAME_DEPLOY" {
			t.Fatalf("requested stages = %v, want [STAGE_NAME_DEPLOY]", envelope.GetConfig().GetStages())
		}
		deploy := envelope.GetConfig().GetDeploy()
		if deploy == nil || deploy.GetCandidateId() != "candidate-1" || deploy.GetDestinationRevisionId() != "destination-1" || deploy.GetAuthorizationEpoch() != 7 || deploy.GetReadinessReviewKey() != "review-1" {
			t.Fatalf("release identity = %+v", deploy)
		}
		if r.Header.Get("Authorization") != "fixture-authority" || envelope.GetConfig().GetSign() || !envelope.GetConfig().GetPublish() || !proto.Equal(deploy.GetRetainedArtifact(), testRetainedArtifact()) {
			t.Errorf("missing independent staging authority, deploy-only settings or retained identity")
		}
		qualification := deploy.GetCandidateQualification()
		if qualification == nil || qualification.GetScenario() != "qualified-app" || qualification.GetProfileId() != "desktop-prod" || qualification.GetCandidateCommit() != "0123456789abcdef" || qualification.GetArtifactManifestDigest() != "sha256:manifest" || qualification.GetPolicyVersion() != 4 || qualification.GetCandidateId() != "candidate-1" || qualification.GetDestinationRevisionId() != "destination-1" || qualification.GetAuthorizationEpoch() != 7 || len(qualification.GetTargets()) != 1 || qualification.GetTargets()[0] != "linux-x64" {
			t.Fatalf("candidate qualification identity = %+v", qualification)
		}
		proof := deploy.GetAppimageSignatures()["linux-x64"]
		if len(deploy.GetAppimageSignatures()) != 1 || proof.GetDigest() != "sha512:approved" || proof.GetSignerRef() != "release-authority" {
			t.Fatalf("approved Linux signature identity was not projected: %+v", deploy.GetAppimageSignatures())
		}
		w.Header().Set("Content-Type", "application/proto")
		response, err := proto.Marshal(&pipelinev1.PipelineRunResponse{PipelineId: "pipe-1"})
		if err != nil {
			t.Fatalf("encode Connect response: %v", err)
		}
		_, _ = w.Write(response)
	}))
	defer server.Close()

	client := &DesktopPackagerClient{stageAuthorization: func(context.Context) (string, error) { return "fixture-authority", nil }, httpClient: server.Client(), baseURL: server.URL, log: func(string, map[string]interface{}) {}}
	response, err := client.RunPublishPipelineConnect(context.Background(), &PublishPipelineRequest{
		ScenarioName: "qualified-app", Publish: true, ReleaseID: "release-1", Channel: "stable",
		Platforms:               []string{"linux-x64"},
		ArtifactDigest:          "sha256:manifest",
		ExpectedArtifactDigests: map[string]string{"linux-x64": "sha256:artifact"},
		ReleaseVersion:          "1.2.3",
		CandidateID:             "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
		DeployConfig: &PublishDeployConfig{AppImageSignatures: signatures, ProfileID: "desktop-prod", RetainedArtifact: testRetainedArtifact(), AppKey: "qualified-app", ReleaseID: "release-1", Channel: "stable", CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1", CandidateQualification: &PublishQualificationBinding{Scenario: "qualified-app", ProfileID: "desktop-prod", CandidateCommit: "0123456789abcdef", ArtifactManifestDigest: "sha256:manifest", Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 4, CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 7}},
	})
	if err != nil {
		t.Fatalf("RunPublishPipelineConnect() error = %v", err)
	}
	if response.PipelineID != "pipe-1" {
		t.Fatalf("pipeline id = %q, want pipe-1", response.PipelineID)
	}
}

func TestValidatePublishQualificationRejectsIncompleteOrMismatchedIdentity(t *testing.T) {
	req := &PublishPipelineRequest{ScenarioName: "demo", Publish: true, ReleaseID: "release-1", Channel: "stable", CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 2, ReadinessReviewKey: "review-1", ExpectedArtifactDigests: map[string]string{"linux-x64": "sha256:artifact"}, ArtifactDigest: "sha256:manifest", Platforms: []string{"linux-x64"}}
	deploy := &PublishDeployConfig{ReleaseID: "release-1", ProfileID: "profile-1", RetainedArtifact: testRetainedArtifact(), ReadinessReviewKey: "review-1", Channel: "stable", CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 2,
		CandidateQualification: &PublishQualificationBinding{Scenario: "demo", ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactManifestDigest: "sha256:manifest", Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 3, CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 2}}
	if err := validatePublishQualification(req, deploy); err != nil {
		t.Fatalf("valid qualification rejected: %v", err)
	}
	deploy.CandidateQualification.PolicyVersion = 0
	if err := validatePublishQualification(req, deploy); err == nil {
		t.Fatal("missing policy version accepted")
	}
	deploy.CandidateQualification.PolicyVersion = 3
	deploy.CandidateQualification.Targets = []string{"windows-x64"}
	if err := validatePublishQualification(req, deploy); err == nil {
		t.Fatal("qualification for a different target accepted")
	}
}
