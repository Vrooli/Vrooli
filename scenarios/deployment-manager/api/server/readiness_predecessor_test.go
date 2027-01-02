package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/modules"
	store "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/readiness"
	"deployment-manager/releases"
)

// Test owner double records the exact comparison supplied by the preparer.
type comparisonProbe struct {
	baseline *readiness.Predecessor
}

func (p *comparisonProbe) Collect(context.Context, readiness.ReviewIdentity, readiness.Item) (readiness.EvidenceItem, error) {
	return readiness.EvidenceItem{}, errors.New("expected preparation context")
}

func (p *comparisonProbe) CollectForPrepare(_ context.Context, id readiness.ReviewIdentity, criterion readiness.Item, req *readiness.PrepareRequest) (readiness.EvidenceItem, error) {
	p.baseline = req.ResolvedPredecessor
	if p.baseline == nil {
		return readiness.EvidenceItem{}, errors.New("no verified baseline")
	}
	return readiness.EvidenceItem{
		CriterionID: criterion.ID, Producer: criterion.Owner, Status: readiness.SignalPassed,
		CandidateCommit: id.CandidateCommit, ArtifactDigest: id.ArtifactDigest, PolicyVersion: id.PolicyVersion,
		ObservedAt: time.Now().UTC(), Reference: "comparison:" + p.baseline.ReleaseID,
	}, nil
}

func TestMutableCloudReviewRefreshesPredecessorAndEvidenceTogether(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	if err := modules.Initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	ledger := releases.NewSQLRepository(db)
	reviews := store.NewSQLRepository(db, "sqlite")
	destination, err := ledger.RegisterDestinationRevision(ctx, releases.CloudDestinationRevision("v1", "landing-page-business-suite", "production", "dep-production", "compute-manager:instance-9", "example.invalid"))
	if err != nil {
		t.Fatal(err)
	}
	policy := readiness.DefaultChecklist()
	items := policy.ByID()
	policy.Items = []readiness.Item{items["compatibility-proven"], items["migration-upgrade-proven"], items[existingCloudUpdatePreviewCriterion]}
	id := readiness.ReviewIdentity{
		Scenario: "landing-page-business-suite", ProfileID: "p1", CandidateCommit: "new", ArtifactDigest: "sha256:new", Targets: []string{"linux-x64"},
		Channel: "stable", PolicyVersion: policy.Version, CandidateID: "new-build", DestinationRevisionID: destination.ID, AuthorizationEpoch: 2,
	}
	// This is the earlier bug's persisted result. The next preparation must
	// revoke the stale exemption even when the review key has not changed.
	legacy := readiness.Review{Identity: id, ComparisonMode: readiness.ComparisonFirstRelease}
	if _, err := reviews.CreateOrGet(ctx, &legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE readiness_reviews SET status='approved', approved_at=created_at, approved_by='reviewer' WHERE review_key=?`, legacy.Key); err != nil {
		t.Fatal(err)
	}
	owner := &comparisonProbe{}
	packet := cloudPreviewFixture()
	packet.CandidateID, packet.CandidateSourceRevision = id.CandidateID, id.CandidateCommit
	intents := cloudPreviewIntent()
	intents.candidateID = id.CandidateID
	intents.intent.ProfileID, intents.intent.Channel = id.ProfileID, id.Channel
	intents.intent.Scenario, intents.intent.CandidateCommit, intents.intent.DestinationRevisionID = id.Scenario, id.CandidateCommit, id.DestinationRevisionID
	records := cloudPreviewIdentityRepository{destination: destination, candidate: &releases.CandidateRecord{
		ID: id.CandidateID, ArtifactManifestDigest: id.ArtifactDigest, Candidate: releases.Candidate{SourceRevision: id.CandidateCommit},
	}}
	client := &cloudUpdatePreviewClientFake{result: packet}
	preview := existingCloudUpdatePreviewProducer{identities: records, intents: intents, client: client}
	input := &readiness.ExistingCloudUpdatePreviewInput{DeploymentID: packet.DeploymentID, TargetID: packet.TargetID, CandidateReleaseDigest: cloudSourceDigest}
	preparer := readiness.Preparer{
		Repository: reviews, Policy: policy, Goals: scopeGoals{},
		Predecessor: readinessPredecessorResolver{releases: ledger, reviews: reviews},
		Producers:   map[string]readiness.EvidenceProducer{policy.Items[0].ProducerBinding(): owner, existingCloudUpdatePreviewBinding: preview},
	}
	refresh := func(t *testing.T, mode readiness.ComparisonMode, status readiness.ReviewStatus, compatibility, migration readiness.SignalStatus) readiness.Review {
		t.Helper()
		before := client.calls
		result, err := preparer.Prepare(ctx, readiness.PrepareRequest{Identity: id, ExistingCloudUpdatePreview: input})
		if err != nil {
			t.Fatal(err)
		}
		if client.calls != before+1 {
			t.Fatalf("compiled the owner preview %d times", client.calls-before)
		}
		r := result.Review
		if r.Key != legacy.Key || r.Status != status || r.ComparisonMode != mode || r.ApprovedAt != nil || r.ApprovedBy != "" {
			t.Fatalf("unexpected saved comparison: %+v", r)
		}
		evidence, _, err := reviews.ListEvaluation(ctx, r.Key)
		if err != nil || len(evidence) != 3 || evidence[0].Status != compatibility || evidence[1].Status != readiness.SignalPassed || evidence[2].Status != migration {
			t.Fatalf("unexpected evidence for %s: %+v, %v", mode, evidence, err)
		}
		return r
	}
	refresh(t, readiness.ComparisonUnavailable, readiness.ReviewBlocked, readiness.SignalUnknown, readiness.SignalUnknown)
	publishPredecessor(t, db, id)
	for _, tc := range []struct {
		name, reason string
		field        *string
	}{
		{"release drift", "current release", &packet.CurrentReleaseDigest},
		{"bundle drift", "current bundle", &packet.CurrentBundleSHA256},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := *tc.field
			*tc.field = "sha256:" + strings.Repeat("e", 64)
			defer func() { *tc.field = original }()
			r := refresh(t, readiness.ComparisonUnavailable, readiness.ReviewBlocked, readiness.SignalUnknown, readiness.SignalUnknown)
			evidence, _, err := reviews.ListEvaluation(ctx, r.Key)
			if err != nil || owner.baseline != nil || r.PredecessorReleaseID != "" || !strings.Contains(evidence[0].Detail, tc.reason) || !strings.Contains(evidence[1].Detail, *tc.field) {
				t.Fatalf("lost mismatch diagnosis or independent preview: %+v, %v", evidence, err)
			}
		})
	}
	// Even a verified baseline cannot stand in for the migration owner.
	r := refresh(t, readiness.ComparisonComparable, readiness.ReviewBlocked, readiness.SignalPassed, readiness.SignalUnknown)
	if r.PredecessorReleaseID != "previous" || r.PredecessorCommit != "old" || r.PredecessorArtifactDigest != "sha256:old" ||
		owner.baseline == nil || owner.baseline.ReleaseID != r.PredecessorReleaseID || owner.baseline.PolicyVersion != id.PolicyVersion {
		t.Fatalf("saved comparison and owner input differ: %+v, %+v", r, owner.baseline)
	}
	preparer.Producers[policy.Items[1].ProducerBinding()] = owner
	refresh(t, readiness.ComparisonComparable, readiness.ReviewAgentReview, readiness.SignalPassed, readiness.SignalPassed)
	owner.baseline = nil
	step, err := ledger.GetCloudStep(ctx, "release-op-previous")
	if err != nil || step == nil {
		t.Fatal("fixture has no deployment receipt", err)
	}
	if _, err := db.Exec("UPDATE release_operation_cloud_steps SET receipt_json=NULL"); err != nil {
		t.Fatal(err)
	}
	refresh(t, readiness.ComparisonUnavailable, readiness.ReviewBlocked, readiness.SignalUnknown, readiness.SignalUnknown)
	if _, err := db.Exec("UPDATE release_operation_cloud_steps SET receipt_json=?; DELETE FROM release_publication_receipts", string(step.Receipt)); err != nil {
		t.Fatal(err)
	}
	refresh(t, readiness.ComparisonUnavailable, readiness.ReviewBlocked, readiness.SignalUnknown, readiness.SignalUnknown)
	if owner.baseline != nil {
		t.Fatal("comparison owner received a baseline with missing receipts")
	}
	if _, err := db.Exec("UPDATE releases SET status='superseded' WHERE id='previous'"); err != nil {
		t.Fatal(err)
	}
	owner.baseline = nil
	r = refresh(t, readiness.ComparisonUnavailable, readiness.ReviewBlocked, readiness.SignalUnknown, readiness.SignalUnknown)
	if r.PredecessorReleaseID != "" || r.PredecessorCommit != "" || r.PredecessorArtifactDigest != "" || owner.baseline != nil {
		t.Fatalf("lost history kept a stale predecessor: %+v, %+v", r, owner.baseline)
	}
}

func publishPredecessor(t *testing.T, db *sql.DB, id readiness.ReviewIdentity) {
	t.Helper()
	prior := readiness.Review{Identity: id}
	prior.Identity.CandidateCommit, prior.Identity.ArtifactDigest, prior.Identity.CandidateID = "old", "sha256:old", "old-build"
	prior.Identity.AuthorizationEpoch = 1
	if _, err := store.NewSQLRepository(db, "sqlite").CreateOrGet(t.Context(), &prior); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO releases(id,profile_id,git_commit_hash,artifact_digest,candidate_id,destination_revision_id,
		readiness_review_key,release_version,status,deployment_id) VALUES ('previous',?,'old','sha256:old','old-build',?,?,'1','published','dep-production');
		INSERT INTO release_platforms(release_id,platform,status) VALUES ('previous','linux-x64','published');
		UPDATE readiness_reviews SET status='promoted' WHERE candidate_commit='old'`, id.ProfileID, id.DestinationRevisionID, prior.Key); err != nil {
		t.Fatal(err)
	}

	ledger := releases.NewSQLRepository(db)
	digest, bundle := strings.Repeat("b", 64), strings.Repeat("c", 64)
	const operation, deployment, target = "release-op-previous", "dep-production", "compute-manager:instance-9"
	snapshot, err := json.Marshal(map[string]any{
		"release_id": "previous", "profile_id": id.ProfileID, "candidate_id": prior.Identity.CandidateID,
		"destination_revision_id": id.DestinationRevisionID, "readiness_review_key": prior.Key,
		"artifact_digest": prior.Identity.ArtifactDigest, "git_commit_hash": prior.Identity.CandidateCommit,
		"authorization_epoch": 1, "channel": id.Channel, "platforms": id.Targets,
		"cloud_existing_deployment_id": deployment, "cloud_target_id": target,
		"cloud_bundle_sha256": bundle, "cloud_candidate_release_digest": digest,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.InsertOperation(t.Context(), &releases.Operation{ID: operation, ReleaseID: "previous", ProfileID: id.ProfileID, RequestSnapshot: snapshot, Status: releases.OperationComplete}); err != nil {
		t.Fatal(err)
	}
	host := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(id.Scenario+"\x00host\x00/srv/www\x00example.invalid")))
	publication := releases.PublicationReceipt{
		CandidateID: prior.Identity.CandidateID, DestinationRevisionID: id.DestinationRevisionID,
		TargetID: "cloud:" + id.Scenario, ArtifactDigest: digest, DestinationObject: host, Producer: "scenario-to-cloud",
		ExternalReceipt: "cloud:previous", Outcome: releases.ReceiptVerified, ObservedAt: time.Now().UTC(), ReviewKey: prior.Key,
	}
	envelope, err := json.Marshal(map[string]any{
		"receipt": map[string]any{
			"scenario_id": id.Scenario, "deployment_id": deployment, "target_key": target, "operation_id": "owner-previous",
			"destination_id": host, "destination_host": "host", "destination_workdir": "/srv/www", "destination_domain": "example.invalid",
			"release_digest": digest, "bundle_sha256": bundle, "producer_ref": publication.Producer, "external_receipt": publication.ExternalReceipt,
			"outcome": "deployed", "health": "healthy", "observed_at": publication.ObservedAt,
		},
		"publication": map[string]any{"review_ref": prior.Key, "state": "published", "release_digest": digest, "activated_release_digest": digest, "target_key": target},
		"evidence":    map[string]any{"passed": true, "producer_ref": publication.Producer, "required_cells": 1, "release_digest": digest, "target_key": target},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.RecordCloudStep(t.Context(), releases.CloudStep{OperationID: operation, RequestKey: "dm-cloud:" + operation,
		RequestDigest: "request", State: "downstream_started", DeploymentID: deployment, OwnerOperationID: "owner-previous", Receipt: envelope}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.RecordPublicationReceipt(t.Context(), "previous", publication); err != nil {
		t.Fatal(err)
	}
}
