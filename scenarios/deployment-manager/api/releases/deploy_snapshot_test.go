package releases

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestDeployRequestSnapshotRoundTripPreservesCloudInputs(t *testing.T) {
	request := DeployRequest{
		ProfileID: "profile-1", ReleaseID: "release-1", Channel: "stable",
		Platforms: []string{"linux-x64", "cloud"}, GitCommitHash: "commit-1",
		ArtifactDigest: "sha256:artifact", ReleaseVersion: "1.2.3", ReleaseNotes: "notes",
		CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 7,
		IdempotencyKey: "idem-1", ReadinessReviewKey: "review-1", ReadinessPolicyVersion: 4,
		CloudManifest:             json.RawMessage(`{"service":"demo","version":"1.2.3"}`),
		CloudExistingDeploymentID: "dep-existing-1",
		CloudTargetID:             "host:demo.example", CloudDataCompatibility: "compatible",
		CloudDeploymentName: "demo-prod", CloudBundlePath: "/tmp/demo.tar.gz",
		CloudBundleSHA256: "bundle-sha", CloudBundleSizeBytes: 1234, CloudReviewedPlanDigest: "sha256:reviewed-plan", CloudCandidateReleaseDigest: "sha256:s2c-immutable-release", CloudCandidateSourceRevision: "s2c-source", CloudRunPreflight: true,
		CloudSpendQuoteIdempotencyKey: "cm-spend-key", CloudComputeManagerInstanceID: "cm-instance-1",
	}

	snapshot, err := snapshotForDeployRequest(request)
	if err != nil {
		t.Fatalf("snapshot request: %v", err)
	}
	restored, err := deployRequestFromSnapshot(snapshot, func(context.Context) error { return nil })
	if err != nil {
		t.Fatalf("restore request: %v", err)
	}
	if restored.AuthorizationCheck == nil || restored.ReadinessReviewKey != request.ReadinessReviewKey {
		t.Fatal("process-local authorization or readiness binding was not restored")
	}
	restored.AuthorizationCheck = nil
	request.AuthorizationCheck = nil
	if !reflect.DeepEqual(restored, request) {
		t.Fatalf("restored request differs from original:\nrestored=%#v\noriginal=%#v", restored, request)
	}
}

func TestDeployRequestSnapshotRejectsMissingOrMalformedData(t *testing.T) {
	if _, err := deployRequestFromSnapshot(nil, nil); err == nil {
		t.Fatal("missing snapshot was accepted")
	}
	if _, err := deployRequestFromSnapshot(json.RawMessage(`{"release_id":`), nil); err == nil {
		t.Fatal("malformed snapshot was accepted")
	}
}
