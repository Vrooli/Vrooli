package releases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/profiles"
	"github.com/gorilla/mux"
)

type cloudComputeAdmissionFixture struct {
	quoteKey, instanceID string
	calls                int
	err                  error
}

func (f *cloudComputeAdmissionFixture) VerifyCloudComputeAdmission(_ context.Context, quoteKey, instanceID string) error {
	f.calls++
	f.quoteKey, f.instanceID = quoteKey, instanceID
	return f.err
}

func TestCloudStartRequiresAndBindsAdmittedQuoteAndInstanceBeforeEffects(t *testing.T) {
	valid := StartRequest{
		CloudManifest:                 json.RawMessage(`{"target":{"type":"vps","vps":{"compute_manager_instance_id":"cm-instance-1"}}}`),
		CloudSpendQuoteIdempotencyKey: "cm-spend-key", CloudComputeManagerInstanceID: "cm-instance-1",
	}
	verifier := &cloudComputeAdmissionFixture{}
	h := NewHandler(nil, nil, nil, nil, nil).WithCloudComputeAdmissionVerifier(verifier)
	if err := h.validateCloudComputeRequest(context.Background(), "web-console/staging", valid); err != nil {
		t.Fatal(err)
	}
	if verifier.calls != 1 || verifier.quoteKey != "cm-spend-key" || verifier.instanceID != "cm-instance-1" {
		t.Fatalf("verifier call = %+v", verifier)
	}

	cases := []struct {
		name    string
		request StartRequest
		want    string
	}{
		{name: "missing quote", request: StartRequest{CloudManifest: valid.CloudManifest, CloudComputeManagerInstanceID: valid.CloudComputeManagerInstanceID}, want: "quote/admission reference is required"},
		{name: "missing instance", request: StartRequest{CloudManifest: valid.CloudManifest, CloudSpendQuoteIdempotencyKey: valid.CloudSpendQuoteIdempotencyKey}, want: "instance reference is required"},
		{name: "mismatched target", request: StartRequest{CloudManifest: json.RawMessage(`{"target":{"vps":{"compute_manager_instance_id":"cm-other"}}}`), CloudSpendQuoteIdempotencyKey: "cm-spend-key", CloudComputeManagerInstanceID: "cm-instance-1"}, want: "does not match"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := verifier.calls
			err := h.validateCloudComputeRequest(context.Background(), "web-console/staging", tc.request)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v, want substring %q", err, tc.want)
			}
			if verifier.calls != before {
				t.Fatal("invalid cloud refs reached Compute Manager verifier")
			}
		})
	}
}

func TestCloudStartFailsClosedWhenVerifierIsUnavailable(t *testing.T) {
	h := NewHandler(nil, nil, nil, nil, nil)
	request := StartRequest{CloudManifest: json.RawMessage(`{"target":{"vps":{"compute_manager_instance_id":"cm-instance-1"}}}`), CloudSpendQuoteIdempotencyKey: "cm-spend-key", CloudComputeManagerInstanceID: "cm-instance-1"}
	err := h.validateCloudComputeRequest(context.Background(), "web-console/staging", request)
	if err == nil || !strings.Contains(err.Error(), "verification is unavailable") {
		t.Fatalf("error=%v", err)
	}
}

func TestOperationReadbackIncludesExactPersistedComputeReferences(t *testing.T) {
	request := DeployRequest{ProfileID: "web-console/staging", ReleaseID: "release-1", CloudManifest: json.RawMessage(`{"target":{"vps":{"compute_manager_instance_id":"cm-instance-exact"}}}`), CloudSpendQuoteIdempotencyKey: "cm-spend-exact", CloudComputeManagerInstanceID: "cm-instance-exact"}
	snapshot, err := snapshotForDeployRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	operation := Operation{ID: operationIDForRelease(request.ReleaseID), RequestSnapshot: snapshot}
	hydrateOperationCloudComputeRefs(&operation)
	wire := operation.Proto()
	if operation.CloudSpendQuoteIdempotencyKey != "cm-spend-exact" || operation.CloudComputeManagerInstanceID != "cm-instance-exact" || wire.GetCloudSpendQuoteIdempotencyKey() != "cm-spend-exact" || wire.GetCloudComputeManagerInstanceId() != "cm-instance-exact" {
		t.Fatalf("readback operation=%+v wire=%+v", operation, wire)
	}
}

func TestCloudStartRejectsUnconfiguredReleaseProfile(t *testing.T) {
	verifier := &cloudComputeAdmissionFixture{}
	h := NewHandler(nil, nil, nil, nil, nil).WithCloudComputeAdmissionVerifier(verifier)
	request := StartRequest{CloudManifest: json.RawMessage(`{"target":{"vps":{"compute_manager_instance_id":"cm-instance-1"}}}`), CloudSpendQuoteIdempotencyKey: "cm-spend-key", CloudComputeManagerInstanceID: "cm-instance-1"}
	err := h.validateCloudComputeRequest(context.Background(), "other-profile", request)
	if err == nil || !strings.Contains(err.Error(), "no configured quote and spend ceiling policy") {
		t.Fatalf("error=%v", err)
	}
	if verifier.calls != 0 {
		t.Fatal("unconfigured profile reached admission verifier")
	}
}

func TestStartRefusesMissingOrUnadmittedComputeFactsBeforePersistingRelease(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		verifyErr error
	}{
		{name: "missing quote", body: `{"profile_id":"web-console/staging","git_commit_hash":"commit","release_version":"1.0.0","cloud_manifest":{"target":{"vps":{"compute_manager_instance_id":"cm-1"}}},"cloud_compute_manager_instance_id":"cm-1"}`},
		{name: "missing target", body: `{"profile_id":"web-console/staging","git_commit_hash":"commit","release_version":"1.0.0","cloud_manifest":{"target":{"vps":{"compute_manager_instance_id":"cm-1"}}},"cloud_spend_quote_idempotency_key":"quote-1"}`},
		{name: "over cap or stale receipt", body: `{"profile_id":"web-console/staging","git_commit_hash":"commit","release_version":"1.0.0","cloud_manifest":{"target":{"vps":{"compute_manager_instance_id":"cm-1"}}},"cloud_spend_quote_idempotency_key":"quote-1","cloud_compute_manager_instance_id":"cm-1"}`, verifyErr: errors.New("persisted quote exceeds A2 cap")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, orch := newMockRepo(), &mockOrch{}
			verifier := &cloudComputeAdmissionFixture{err: tc.verifyErr}
			h := NewHandler(repo, &mockLPBSConfig{configs: map[string]*profiles.LPBSReleaseConfig{}}, nil, orch, nil).
				WithAuthorization(func(context.Context) error { return nil }).
				WithCloudComputeAdmissionVerifier(verifier).WithDurableOperations(true)
			req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/api/v1/profiles/web-console/staging/releases/start", strings.NewReader(tc.body)), map[string]string{"id": "web-console/staging"})
			response := httptest.NewRecorder()
			h.Start(response, req)
			if response.Code != http.StatusPreconditionFailed {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if len(repo.store) != 0 || orch.called != 0 {
				t.Fatalf("invalid compute refs caused effects: releases=%d orchestration=%d", len(repo.store), orch.called)
			}
			if tc.verifyErr != nil && verifier.calls != 1 {
				t.Fatalf("verifier calls=%d, want one", verifier.calls)
			}
		})
	}
}

func TestCloudAcquireRequestIsBoundToApprovedStagingProfile(t *testing.T) {
	manifest := json.RawMessage(`{"environment":"staging","target":{"type":"vps","vps":{}},"scenario":{"id":"web-console"},"edge":{"domain":"staging.vrooli.com"}}`)
	base := StartRequest{IdempotencyKey: "client-key", CloudAcquireCompute: true, CloudAcquireRegion: "nbg1", CloudManifest: manifest}
	if err := validateCloudAcquireRequest("web-console/staging", base); err != nil {
		t.Fatalf("valid A2 acquire refused: %v", err)
	}
	for name, mutate := range map[string]func(*StartRequest){
		"missing stable release key": func(r *StartRequest) { r.IdempotencyKey = "" },
		"unsupported region":         func(r *StartRequest) { r.CloudAcquireRegion = "ash" },
		"preselected instance":       func(r *StartRequest) { r.CloudComputeManagerInstanceID = "cm-guess" },
		"caller quote":               func(r *StartRequest) { r.CloudSpendQuoteIdempotencyKey = "quote-guess" },
		"wrong scenario": func(r *StartRequest) {
			r.CloudManifest = json.RawMessage(`{"environment":"staging","target":{"type":"vps","vps":{}},"scenario":{"id":"other"},"edge":{"domain":"staging.vrooli.com"}}`)
		},
		"outside DNS scope": func(r *StartRequest) {
			r.CloudManifest = json.RawMessage(`{"environment":"staging","target":{"type":"vps","vps":{}},"scenario":{"id":"web-console"},"edge":{"domain":"other.example"}}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			request := base
			mutate(&request)
			if err := validateCloudAcquireRequest("web-console/staging", request); err == nil {
				t.Fatal("invalid acquire was accepted")
			}
		})
	}
}

func TestCloudAcquireSnapshotRetainsStableKeyAndExactTargetAfterReadback(t *testing.T) {
	request := DeployRequest{ProfileID: "web-console/staging", ReleaseID: "release-1", IdempotencyKey: "start-key", CloudAcquireCompute: true, CloudAcquireRegion: "nbg1", CloudAcquireIdempotencyKey: "dm-acquire:release-op-release-1", CloudSpendQuoteIdempotencyKey: "dm-acquire:release-op-release-1", CloudManifest: json.RawMessage(`{"environment":"staging","target":{"type":"vps","vps":{}},"scenario":{"id":"web-console"},"edge":{"domain":"staging.vrooli.com"}}`)}
	boundManifest, err := bindCloudManifestInstance(request.CloudManifest, "cm-instance-1")
	if err != nil {
		t.Fatal(err)
	}
	request.CloudManifest, request.CloudComputeManagerInstanceID = boundManifest, "cm-instance-1"
	snapshot, err := snapshotForDeployRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := deployRequestFromSnapshot(snapshot, nil)
	if err != nil {
		t.Fatal(err)
	}
	if restored.CloudAcquireIdempotencyKey != request.CloudAcquireIdempotencyKey || restored.CloudSpendQuoteIdempotencyKey != request.CloudSpendQuoteIdempotencyKey || restored.CloudComputeManagerInstanceID != "cm-instance-1" || !restored.CloudAcquireCompute {
		t.Fatalf("restored acquire request=%+v", restored)
	}
	if restored.CloudAcquirePlan == nil || restored.CloudAcquirePlan.Provider != CloudA2Provider || restored.CloudAcquirePlan.Region != "nbg1" || restored.CloudAcquirePlan.Size != CloudA2Size || restored.CloudAcquirePlan.QuoteIdempotencyKey != request.CloudAcquireIdempotencyKey || restored.CloudAcquirePlan.CapMonthlyMinor != CloudA2CapMonthlyMinor {
		t.Fatalf("restored acquisition plan=%+v", restored.CloudAcquirePlan)
	}
	var manifest releaseCloudTarget
	if err := json.Unmarshal(restored.CloudManifest, &manifest); err != nil || manifest.Target.VPS.ComputeManagerInstanceID != "cm-instance-1" {
		t.Fatalf("persisted manifest target=%q err=%v", manifest.Target.VPS.ComputeManagerInstanceID, err)
	}
}

func TestCloudManifestBindingAcceptsExactSavedTargetDuringEnrollmentResume(t *testing.T) {
	raw := json.RawMessage(`{"target":{"type":"vps","vps":{"compute_manager_instance_id":"cm-instance-1"}}}`)
	bound, err := bindCloudManifestInstance(raw, "cm-instance-1")
	if err != nil {
		t.Fatalf("same saved target was rejected on enrollment resume: %v", err)
	}
	var target releaseCloudTarget
	if err := json.Unmarshal(bound, &target); err != nil {
		t.Fatal(err)
	}
	if target.Target.VPS.ComputeManagerInstanceID != "cm-instance-1" {
		t.Fatalf("target=%q", target.Target.VPS.ComputeManagerInstanceID)
	}
}

func TestCloudAcquireIdempotentReplayReusesTheSavedAcquireIntent(t *testing.T) {
	snapshot, err := json.Marshal(durableDeployRequest{CloudAcquireCompute: true, CloudAcquireRegion: "nbg1", CloudAcquireIdempotencyKey: "dm-acquire:release-op-rel-1", CloudSpendQuoteIdempotencyKey: "dm-acquire:release-op-rel-1", CloudReviewedPlanDigest: "sha256:reviewed-plan", CloudManifest: json.RawMessage(`{"environment":"staging","target":{"type":"vps","vps":{}},"scenario":{"id":"web-console"},"edge":{"domain":"staging.vrooli.com"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	replay := StartRequest{CloudAcquireCompute: true, CloudAcquireRegion: "nbg1", CloudReviewedPlanDigest: "sha256:reviewed-plan", CloudManifest: json.RawMessage(`{"environment":"staging","target":{"type":"vps","vps":{}},"scenario":{"id":"web-console"},"edge":{"domain":"staging.vrooli.com"}}`)}
	if !sameCloudOperationRequest(snapshot, replay) {
		t.Fatal("same acquire request did not bind to its persisted intent")
	}
	replay.CloudAcquireRegion = "fsn1"
	if sameCloudOperationRequest(snapshot, replay) {
		t.Fatal("changed acquisition region replayed the original operation")
	}
	replay.CloudAcquireRegion = "nbg1"
	replay.CloudReviewedPlanDigest = "sha256:other-plan"
	if sameCloudOperationRequest(snapshot, replay) {
		t.Fatal("changed reviewed plan digest replayed the original operation")
	}
}

func TestValidateCloudUpdateReviewRequiresExactOwnerPreview(t *testing.T) {
	preview := &CloudUpdatePreview{
		DeploymentID: "dep-1", TargetID: "host:vps.example", CandidateID: "candidate-1",
		CandidateReleaseDigest:  "sha256:s2c-candidate",
		CandidateSourceRevision: "s2c-source",
		PlanDigest:              "sha256:plan-1", CandidateBundleSHA256: "sha256:" + strings.Repeat("a", 64),
		CandidateBundleSizeBytes: 456, DataCompatibility: "compatible",
	}
	base := StartRequest{
		CandidateID: "candidate-1", CloudExistingDeploymentID: "dep-1", CloudTargetID: "host:vps.example",
		CloudReviewedPlanDigest: "sha256:plan-1", CloudDataCompatibility: "compatible",
		CloudCandidateReleaseDigest:  "sha256:s2c-candidate",
		CloudCandidateSourceRevision: "s2c-source",
		CloudManifest:                json.RawMessage(`{"scenario":{"id":"demo"}}`),
		CloudBundleSHA256:            "sha256:" + strings.Repeat("a", 64), CloudBundleSizeBytes: 456,
	}
	if err := validateCloudUpdateReview(base, &ReadinessApproval{CloudUpdatePreview: preview}); err != nil {
		t.Fatalf("exact approved preview rejected: %v", err)
	}
	for name, mutate := range map[string]func(*StartRequest){
		"wrong deployment":  func(r *StartRequest) { r.CloudExistingDeploymentID = "dep-other" },
		"wrong target":      func(r *StartRequest) { r.CloudTargetID = "host:other.example" },
		"wrong plan":        func(r *StartRequest) { r.CloudReviewedPlanDigest = "sha256:plan-other" },
		"wrong candidate":   func(r *StartRequest) { r.CandidateID = "candidate-other" },
		"wrong bundle":      func(r *StartRequest) { r.CloudBundleSHA256 = "sha256:" + strings.Repeat("b", 64) },
		"wrong size":        func(r *StartRequest) { r.CloudBundleSizeBytes++ },
		"wrong declaration": func(r *StartRequest) { r.CloudDataCompatibility = "unknown" },
	} {
		t.Run(name, func(t *testing.T) {
			request := base
			mutate(&request)
			if err := validateCloudUpdateReview(request, &ReadinessApproval{CloudUpdatePreview: preview}); err == nil {
				t.Fatal("mismatched request was accepted")
			}
		})
	}
	if err := validateCloudUpdateReview(base, &ReadinessApproval{}); err == nil {
		t.Fatal("existing update without persisted preview was accepted")
	}
	if err := validateCloudUpdateReview(StartRequest{}, nil); err != nil {
		t.Fatalf("request without an existing-cloud update should remain valid: %v", err)
	}
}

func TestCloudUpdateUsesOwnerReleaseWithoutNewComputeOrManifest(t *testing.T) {
	body := StartRequest{
		CloudExistingDeploymentID: "lpbs", CloudTargetID: "machine:bound",
		CloudReviewedPlanDigest: "plan", CloudDataCompatibility: "compatible",
		GitCommitHash: "commit", CandidateID: "candidate", CloudRunPreflight: true,
		IdempotencyKey: "update:plan",
	}
	preview := CloudUpdatePreview{
		DeploymentID: "lpbs", TargetID: body.CloudTargetID, PlanDigest: "plan",
		DataCompatibility: "compatible", CandidateID: "candidate", CandidateSourceRevision: "commit",
		CandidateManifestDigest: "manifest", CandidateBundleSHA256: "bundle", CandidateBundleSizeBytes: 99,
		CandidateReleaseDigest: "signed", CurrentBundleSHA256: "previous", CurrentReleaseDigest: "baseline",
		DeploymentFence: 3, TargetFingerprint: "fingerprint",
	}
	approval := ReadinessApproval{CloudUpdatePreview: &preview}
	h := &Handler{}
	if err := h.validateCloudComputeRequest(context.Background(), "lpbs-prod", body); err != nil {
		t.Fatal(err)
	}
	if err := validateCloudUpdateReview(body, &approval); err != nil {
		t.Fatal(err)
	}
	_, request := h.prepareRelease("lpbs-prod", body, &approval, "test")
	if !request.HasCloudTarget() || request.CloudBundleSHA256 != "bundle" || request.CloudCandidateReleaseDigest != "signed" || request.CloudAcquireCompute || request.CloudExpectedDeploymentFence != 3 {
		t.Fatalf("incorrect approved binding %+v", request)
	}
	raw, err := snapshotForDeployRequest(request)
	if err != nil || !sameCloudOperationRequest(raw, body) {
		t.Fatalf("exact retry lost its binding: %v", err)
	}
	for _, mutate := range []func(*StartRequest){
		func(r *StartRequest) { r.CloudAcquireCompute = true },
		func(r *StartRequest) { r.CloudBundlePath = "/unreviewed" },
		func(r *StartRequest) { r.CloudRunPreflight = false },
		func(r *StartRequest) { r.CloudTargetID = "machine:another" },
		func(r *StartRequest) { r.GitCommitHash = "other" },
		func(r *StartRequest) { r.CloudSpendQuoteIdempotencyKey = "new" },
	} {
		modified := body
		mutate(&modified)
		if err := validateCloudUpdateReview(modified, &approval); err == nil {
			t.Fatalf("accepted drift %+v", modified)
		}
	}
	preview.DeploymentFence = 0
	if validateCloudUpdateReview(body, &approval) == nil {
		t.Fatal("accepted missing owner fence")
	}
}

func TestCloudStagingOrderReplayAfterEnrollment(t *testing.T) {
	_, manifest, err := CloudStagingDestination("rev", "nbg1")
	if err != nil {
		t.Fatal(err)
	}
	req := StartRequest{CloudAcquireCompute: true, CloudAcquireRegion: "nbg1", CloudManifest: json.RawMessage(manifest), CloudRunPreflight: true, CloudBundleSHA256: strings.Repeat("f", 64)}
	bound, err := bindCloudManifestInstance(req.CloudManifest, "instance-1")
	if err != nil {
		t.Fatal(err)
	}
	previous := durableDeployRequest{CloudComputeManagerInstanceID: "instance-1", CloudSpendQuoteIdempotencyKey: "order", CloudManifest: bound, CloudAcquireCompute: true, CloudAcquireRegion: "nbg1", CloudTargetID: "machine:enrolled", CloudRunPreflight: true, CloudBundleSHA256: req.CloudBundleSHA256}
	if !previous.matchesCloudRequest(req) {
		t.Fatal("did not recognize replay of original server order")
	}
	for _, mutate := range []func(*StartRequest){
		func(r *StartRequest) { r.CloudManifest = bound }, func(r *StartRequest) { r.CloudBundleSHA256 = strings.Repeat("e", 64) },
		func(r *StartRequest) { r.CloudTargetID = "machine:enrolled" }, func(r *StartRequest) { r.CloudAcquireRegion = "fsn1" },
	} {
		changed := req
		mutate(&changed)
		if previous.matchesCloudRequest(changed) {
			t.Fatal("replay accepted altered server or candidate")
		}
	}
}

func TestRecoveredPlatformRequiresExactCloudDestination(t *testing.T) {
	dest := CloudDestinationRevision("rev", "land", "production", "deployment", "machine:server", "land.example")
	id, err := dest.Identity()
	if err != nil {
		t.Fatal(err)
	}
	intent := CandidateIntent{ProfileRevision: "rev", Scenario: "land", Channel: "stable", DestinationRevisionID: id}
	intent.Targets = []TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}}
	if !intent.MatchesCloudDestination("deployment", "machine:server", "land.example") {
		t.Fatal("exact production recovery could not find candidate")
	}
	if intent.MatchesCloudDestination("deployment", "machine:other", "land.example") || intent.MatchesCloudDestination("older", "machine:server", "land.example") || intent.MatchesCloudDestination("deployment", "machine:server", "other.example") {
		t.Fatal("accepted a different deployment, server or domain")
	}
}
