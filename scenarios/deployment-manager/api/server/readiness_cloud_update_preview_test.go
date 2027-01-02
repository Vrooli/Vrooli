package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/readiness"
	"deployment-manager/releases"
)

type cloudPreviewIdentityRepository struct {
	destination *releases.DestinationRevisionRecord
	candidate   *releases.CandidateRecord
}

type cloudPreviewIntentRepository struct {
	intent                *releases.CandidateIntentRecord
	intentID, candidateID string
}

func (r cloudPreviewIntentRepository) RegisterCandidateIntent(context.Context, releases.CandidateIntent) (*releases.CandidateIntentRecord, error) {
	return nil, errors.New("not used")
}
func (r cloudPreviewIntentRepository) GetCandidateIntent(_ context.Context, id string) (*releases.CandidateIntentRecord, error) {
	if id != r.intentID {
		return nil, nil
	}
	return r.intent, nil
}
func (r cloudPreviewIntentRepository) BindCandidateIntent(context.Context, string, string) error {
	return errors.New("not used")
}
func (r cloudPreviewIntentRepository) CandidateIntentCandidate(context.Context, string) (string, error) {
	return r.candidateID, nil
}
func (r cloudPreviewIntentRepository) CandidateIntentForCandidate(_ context.Context, candidateID string) (string, error) {
	if candidateID != r.candidateID {
		return "", errors.New("candidate binding missing")
	}
	return r.intentID, nil
}

var cloudSourceDigest = strings.Repeat("a", 64)

func cloudPreviewIntent() cloudPreviewIntentRepository {
	return cloudPreviewIntentRepository{intentID: "intent-2", candidateID: "candidate-2", intent: &releases.CandidateIntentRecord{ID: "intent-2", CandidateIntent: releases.CandidateIntent{SourceReleaseDigest: cloudSourceDigest, Scenario: "lpbs", CandidateCommit: "commit-2", ProfileID: "profile-lpbs", Targets: []releases.TargetIdentity{{ID: "linux-x64"}}, DestinationRevisionID: "destination-production", Channel: "production", PolicyVersion: int32(readiness.ChecklistVersion), AuthorizationEpoch: 2}}}
}

func (r cloudPreviewIdentityRepository) RegisterCandidate(context.Context, releases.Candidate) (*releases.CandidateRecord, error) {
	return nil, errors.New("not used")
}
func (r cloudPreviewIdentityRepository) GetCandidate(_ context.Context, id string) (*releases.CandidateRecord, error) {
	if r.candidate == nil || r.candidate.ID != id {
		return nil, nil
	}
	return r.candidate, nil
}
func (r cloudPreviewIdentityRepository) RegisterDestinationRevision(context.Context, releases.DestinationRevision) (*releases.DestinationRevisionRecord, error) {
	return nil, errors.New("not used")
}
func (r cloudPreviewIdentityRepository) GetDestinationRevision(_ context.Context, id string) (*releases.DestinationRevisionRecord, error) {
	if r.destination == nil || r.destination.ID != id {
		return nil, nil
	}
	return r.destination, nil
}
func (r cloudPreviewIdentityRepository) RegisterReview(context.Context, string, releases.ReviewBinding, string, *time.Time) (*releases.ReviewRecord, error) {
	return nil, errors.New("not used")
}
func (r cloudPreviewIdentityRepository) GetReview(context.Context, string) (*releases.ReviewRecord, error) {
	return nil, errors.New("not used")
}

type cloudUpdatePreviewClientFake struct {
	calls   int
	request deployments.CloudDeploymentUpdatePreviewRequest
	result  *deployments.CloudDeploymentUpdatePreview
	err     error
}

func (f *cloudUpdatePreviewClientFake) PreviewCloudDeploymentUpdate(_ context.Context, request deployments.CloudDeploymentUpdatePreviewRequest) (*deployments.CloudDeploymentUpdatePreview, error) {
	f.calls++
	f.request = request
	return f.result, f.err
}

func cloudPreviewIdentity() readiness.ReviewIdentity {
	return readiness.ReviewIdentity{
		Scenario: "lpbs", ProfileID: "profile-lpbs", CandidateCommit: "commit-2", ArtifactDigest: "sha256:manifest",
		Targets: []string{"linux-x64"}, Channel: "production", PolicyVersion: readiness.ChecklistVersion,
		CandidateID: "candidate-2", DestinationRevisionID: "destination-production", AuthorizationEpoch: 2,
	}
}

func cloudPreviewFixture() *deployments.CloudDeploymentUpdatePreview {
	return &deployments.CloudDeploymentUpdatePreview{
		SchemaVersion: "1", DeploymentID: "dep-production", TargetID: "compute-manager:instance-9",
		TargetFingerprint: "sha256:target", DeploymentFence: 8, CurrentBundleSHA256: "sha256:" + strings.Repeat("c", 64),
		CurrentReleaseDigest: "sha256:" + strings.Repeat("b", 64), CandidateID: "candidate-2", CandidateReleaseDigest: cloudSourceDigest, CandidateSourceRevision: "commit-2", CandidateSourceDirty: false, CandidateReleaseTrustMode: "production", CandidateReleaseSignerKeyID: "signer-key-1", CandidateManifestDigest: "sha256:candidate-manifest",
		CandidateBundleSHA256: "sha256:new-bundle", CandidateBundleSizeBytes: 42, PlanDigest: "sha256:plan",
		PreviewJSON: `{"steps":[{"id":"deploy"}]}`, ChangeSummary: "replace LPBS",
		DataEffects: []string{"replace application bundle"}, DowntimeSummary: "30 seconds",
		RecoverySummary: "restore previous bundle", DataCompatibility: "compatible",
		DataCompatibilityEvidence:   "caller declaration only; no independent compatibility proof",
		CurrentDeploymentObservedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}
}

func TestExistingCloudUpdatePreviewProducerPersistsOwnerPreviewIdentity(t *testing.T) {
	destination := &releases.DestinationRevisionRecord{
		ID:       "destination-production",
		Revision: releases.DestinationRevision{Kind: "cloud", DestinationID: "dep-production", ConfigurationDigest: "sha256:config", Channel: "production"},
	}
	client := &cloudUpdatePreviewClientFake{result: cloudPreviewFixture()}
	producer := existingCloudUpdatePreviewProducer{
		identities: cloudPreviewIdentityRepository{destination: destination, candidate: &releases.CandidateRecord{ID: "candidate-2", ArtifactManifestDigest: "sha256:manifest", Candidate: releases.Candidate{SourceRevision: "commit-2"}}}, intents: cloudPreviewIntent(), client: client,
		now: func() time.Time { return time.Date(2026, 12, 8, 12, 5, 0, 0, time.UTC) },
	}
	criterion := findCloudUpdatePreviewCriterion(t)
	input := &readiness.ExistingCloudUpdatePreviewInput{
		DeploymentID: "dep-production", TargetID: "compute-manager:instance-9",
		CandidateReleaseDigest: cloudSourceDigest,
		DataCompatibility:      "compatible",
	}
	request := &readiness.PrepareRequest{ExistingCloudUpdatePreview: input}
	evidence, err := producer.CollectForPrepare(context.Background(), cloudPreviewIdentity(), criterion, request)
	if err != nil {
		t.Fatalf("CollectForPrepare() error = %v", err)
	}
	if client.request.DeploymentID != input.DeploymentID || client.request.TargetID != input.TargetID || client.request.CandidateID != "candidate-2" || client.request.CandidateReleaseDigest != input.CandidateReleaseDigest || client.request.CandidateSourceRevision != "commit-2" || client.request.ManifestJSON != "" || client.request.CandidateBundleSHA256 != "" || client.request.CandidateBundleSizeBytes != 0 || client.request.CandidateBundlePath != "" || client.request.DataCompatibility != input.DataCompatibility {
		t.Fatalf("owner request = %+v", client.request)
	}
	if evidence.Status != readiness.SignalPassed || evidence.Reference != "scenario-to-cloud:update-preview:sha256:plan" || !evidence.ObservedAt.Equal(time.Date(2026, 12, 8, 12, 5, 0, 0, time.UTC)) {
		t.Fatalf("evidence = %+v", evidence)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(evidence.Detail), &detail); err != nil {
		t.Fatalf("decode stored preview detail: %v", err)
	}
	if detail["plan_digest"] != "sha256:plan" || detail["deployment_fence"] != float64(8) || detail["current_deployment_observed_at"] != "2026-12-08T12:00:00Z" || detail["current_deployment_observed_at_scope"] != "deployment record last_deployed_at; not a live target observation" || detail["target_fingerprint"] != "sha256:target" || detail["candidate_manifest_digest"] != "sha256:candidate-manifest" || detail["candidate_release_digest"] != cloudSourceDigest || detail["candidate_source_revision"] != "commit-2" || detail["candidate_source_dirty"] != false || detail["candidate_release_trust_mode"] != "production" || detail["candidate_release_signer_key_id"] != "signer-key-1" || detail["data_compatibility_evidence"] != "caller declaration only; no independent compatibility proof" {
		t.Fatalf("stored preview detail omitted exact binding/caveat fields: %s", evidence.Detail)
	}
	projected, err := cloudUpdatePreviewFromEvidence(context.Background(), producer.identities, cloudPreviewIdentity(), []readiness.EvidenceItem{evidence})
	if err != nil || projected == nil || projected.PlanDigest != "sha256:plan" || projected.DeploymentFence != 8 || !projected.CurrentDeploymentObservedAt.Equal(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("persisted review projection = %+v err=%v", projected, err)
	}
}

func TestExistingCloudUpdatePreviewProducerBlocksMissingOrMismatchedInput(t *testing.T) {
	destination := &releases.DestinationRevisionRecord{
		ID:       "destination-production",
		Revision: releases.DestinationRevision{Kind: "cloud", DestinationID: "dep-production", ConfigurationDigest: "sha256:config", Channel: "production"},
	}
	producer := existingCloudUpdatePreviewProducer{
		identities: cloudPreviewIdentityRepository{destination: destination, candidate: &releases.CandidateRecord{ID: "candidate-2", ArtifactManifestDigest: "sha256:manifest", Candidate: releases.Candidate{SourceRevision: "commit-2"}}}, intents: cloudPreviewIntent(), client: &cloudUpdatePreviewClientFake{result: cloudPreviewFixture()},
	}
	criterion := findCloudUpdatePreviewCriterion(t)
	if _, err := producer.CollectForPrepare(context.Background(), cloudPreviewIdentity(), criterion, &readiness.PrepareRequest{}); err == nil || !strings.Contains(err.Error(), "requires an owner-backed update preview") {
		t.Fatalf("missing input error = %v", err)
	}
	if _, err := cloudUpdatePreviewFromEvidence(context.Background(), producer.identities, cloudPreviewIdentity(), nil); err == nil || !strings.Contains(err.Error(), "missing current owner-produced") {
		t.Fatalf("missing persisted preview error = %v", err)
	}
	wrong := &readiness.ExistingCloudUpdatePreviewInput{DeploymentID: "dep-other"}
	if _, err := producer.CollectForPrepare(context.Background(), cloudPreviewIdentity(), criterion, &readiness.PrepareRequest{ExistingCloudUpdatePreview: wrong}); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatched input error = %v", err)
	}
}

func TestExistingCloudUpdatePreviewProducerRequiresSelectedS2CReleaseFromExactCandidateIntent(t *testing.T) {
	destination := &releases.DestinationRevisionRecord{ID: "destination-production", Revision: releases.DestinationRevision{Kind: "cloud", DestinationID: "dep-production", ConfigurationDigest: "sha256:config", Channel: "production"}}
	client := &cloudUpdatePreviewClientFake{result: cloudPreviewFixture()}
	producer := existingCloudUpdatePreviewProducer{identities: cloudPreviewIdentityRepository{destination: destination, candidate: &releases.CandidateRecord{ID: "candidate-2", ArtifactManifestDigest: "sha256:manifest", Candidate: releases.Candidate{SourceRevision: "commit-2"}}}, intents: cloudPreviewIntent(), client: client}
	input := &readiness.ExistingCloudUpdatePreviewInput{DeploymentID: "dep-production", TargetID: "compute-manager:instance-9", CandidateReleaseDigest: strings.Repeat("b", 64), DataCompatibility: "compatible"}
	_, err := producer.CollectForPrepare(context.Background(), cloudPreviewIdentity(), findCloudUpdatePreviewCriterion(t), &readiness.PrepareRequest{ExistingCloudUpdatePreview: input})
	if err == nil || !strings.Contains(err.Error(), "do not match candidate") {
		t.Fatalf("mismatched S2C source digest error = %v", err)
	}
	if client.request.CandidateID != "" {
		t.Fatal("S2C preview must not run for a digest unrelated to the candidate intent")
	}
}

func TestExistingCloudUpdatePreviewProducerRejectsIncompleteReviewPacket(t *testing.T) {
	destination := &releases.DestinationRevisionRecord{
		ID:       "destination-production",
		Revision: releases.DestinationRevision{Kind: "cloud", DestinationID: "dep-production", ConfigurationDigest: "sha256:config", Channel: "production"},
	}
	for name, mutate := range map[string]func(*deployments.CloudDeploymentUpdatePreview){
		"missing previous release": func(preview *deployments.CloudDeploymentUpdatePreview) { preview.CurrentReleaseDigest = "" },
		"missing previous bundle":  func(preview *deployments.CloudDeploymentUpdatePreview) { preview.CurrentBundleSHA256 = "" },
		"missing target fence":     func(preview *deployments.CloudDeploymentUpdatePreview) { preview.DeploymentFence = 0 },
		"missing change summary":   func(preview *deployments.CloudDeploymentUpdatePreview) { preview.ChangeSummary = "" },
		"missing recovery plan":    func(preview *deployments.CloudDeploymentUpdatePreview) { preview.RecoverySummary = "" },
		"missing downtime estimate": func(preview *deployments.CloudDeploymentUpdatePreview) {
			preview.DowntimeSummary = ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			preview := cloudPreviewFixture()
			mutate(preview)
			producer := existingCloudUpdatePreviewProducer{
				identities: cloudPreviewIdentityRepository{destination: destination, candidate: &releases.CandidateRecord{ID: "candidate-2", ArtifactManifestDigest: "sha256:manifest", Candidate: releases.Candidate{SourceRevision: "commit-2"}}}, intents: cloudPreviewIntent(),
				client: &cloudUpdatePreviewClientFake{result: preview},
			}
			_, err := producer.CollectForPrepare(context.Background(), cloudPreviewIdentity(), findCloudUpdatePreviewCriterion(t), &readiness.PrepareRequest{ExistingCloudUpdatePreview: &readiness.ExistingCloudUpdatePreviewInput{
				DeploymentID: "dep-production", TargetID: "compute-manager:instance-9", ManifestJSON: `{"scenario":{"id":"lpbs"}}`,
				CandidateReleaseDigest: cloudSourceDigest,
				CandidateBundleSHA256:  "sha256:new-bundle", CandidateBundleSizeBytes: 42, CandidateBundlePath: "/s2c/candidate.tar.gz", DataCompatibility: "compatible",
			}})
			if err == nil || !strings.Contains(err.Error(), "incomplete review identity") {
				t.Fatalf("CollectForPrepare() error = %v, want incomplete review rejection", err)
			}
		})
	}
}

func TestExistingCloudUpdatePreviewProducerMarksNonCloudDestinationNotApplicable(t *testing.T) {
	destination := &releases.DestinationRevisionRecord{
		ID:       "destination-lpbs",
		Revision: releases.DestinationRevision{Kind: "lpbs", DestinationID: "staging", ConfigurationDigest: "sha256:config", Channel: "stable"},
	}
	producer := existingCloudUpdatePreviewProducer{identities: cloudPreviewIdentityRepository{destination: destination}}
	criterion := findCloudUpdatePreviewCriterion(t)
	identity := cloudPreviewIdentity()
	identity.DestinationRevisionID = "destination-lpbs"
	evidence, err := producer.CollectForPrepare(context.Background(), identity, criterion, &readiness.PrepareRequest{})
	if err != nil || evidence.Status != readiness.SignalNotApplicable || evidence.Applicability != "not_applicable" {
		t.Fatalf("evidence=%+v err=%v", evidence, err)
	}
}

func findCloudUpdatePreviewCriterion(t *testing.T) readiness.Item {
	t.Helper()
	for _, criterion := range readiness.DefaultChecklist().Items {
		if criterion.ID == existingCloudUpdatePreviewCriterion {
			return criterion
		}
	}
	t.Fatal("existing cloud update preview criterion is missing from policy")
	return readiness.Item{}
}
