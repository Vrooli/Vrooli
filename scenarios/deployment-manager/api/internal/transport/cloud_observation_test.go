package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/deployments"
	"deployment-manager/internal/modules"
	reviewdb "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/releases"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

type observationOwner struct {
	reads   []deployments.DeploymentHealthRequest
	deploys int
	sample  *deployments.CloudHealthResult
}

func (o *observationOwner) CheckDeploymentHealth(_ context.Context, req deployments.DeploymentHealthRequest) (*deployments.CloudHealthResult, error) {
	o.reads = append(o.reads, req)
	return o.sample, nil
}

func (o *observationOwner) DeployCloud(context.Context, *deployments.CloudDeploymentRequest) (*deployments.CloudDeploymentReceipt, error) {
	o.deploys++
	return nil, errors.New("deploying during a service observation is forbidden")
}

const observationOp = "release-op-r"

func observationFixture(t *testing.T, failed bool) (*sql.DB, *releases.SQLRepository, *observationOwner, releasesService) {
	t.Helper()
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	if err := modules.Initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO profiles(id,name,scenario) VALUES ('p','Production','web-console');
		INSERT INTO releases(id, profile_id, deployment_id, git_commit_hash, artifact_digest, candidate_id, destination_revision_id, readiness_review_key, release_version, status)
		VALUES ('r','p','east','commit','manifest','candidate','destination','review','1.2.3','published');
		INSERT INTO release_platforms (release_id, platform) VALUES ('r', 'linux-x64');
		INSERT INTO readiness_reviews(review_key,scenario,profile_id,candidate_commit,artifact_digest,targets_json,channel,policy_version,status,comparison_mode,created_at,updated_at,approved_at)
		VALUES ('review','web-console','p','commit','manifest','["linux-x64"]','stable',2,'approved','upgrade',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
		INSERT INTO readiness_review_release_bindings(review_key,candidate_id,destination_revision_id,authorization_epoch,created_at)
		VALUES ('review','candidate','destination',1,CURRENT_TIMESTAMP);
	`); err != nil {
		t.Fatal(err)
	}
	repo := releases.NewSQLRepository(db)
	op := releases.Operation{
		ID: observationOp, ReleaseID: "r", ProfileID: "p", Status: releases.OperationComplete,
		RequestSnapshot: json.RawMessage(`{"profile_id":"p","release_id":"r","release_version":"1.2.3","platforms":["linux-x64"],"channel":"stable",
			"git_commit_hash":"commit","artifact_digest":"manifest","candidate_id":"candidate","destination_revision_id":"destination","readiness_review_key":"review","authorization_epoch":1,
			"cloud_existing_deployment_id":"east","cloud_target_id":"host:east","cloud_bundle_sha256":"sha256:bundle","cloud_candidate_release_digest":"release","cloud_reviewed_plan_digest":"plan","cloud_expected_deployment_fence":1}`),
	}
	now := time.Now().UTC()
	original := now.Add(-time.Minute)
	step := releases.CloudStep{
		OperationID: op.ID, RequestKey: "dm-cloud:" + op.ID, RequestDigest: "request", OwnerOperationID: "owner",
		State: "verification_passed", DeploymentID: "east", VerificationState: "passed", VerificationAttemptedAt: &original,
		Receipt:                 json.RawMessage(`{"receipt":{"deployment_id":"east","operation_id":"owner","target_key":"host:east","bundle_sha256":"bundle","release_digest":"release","producer_ref":"scenario-to-cloud"}}`),
		TargetVerificationState: "passed", TargetVerificationReceipt: json.RawMessage(`{"receipt_id":"journey"}`),
	}
	if failed {
		if _, err := db.Exec("UPDATE releases SET status='failed'"); err != nil {
			t.Fatal(err)
		}
		op.Status = releases.OperationFailed
		step.State, step.VerificationState, step.Reason = "recovery_decision_required", "failed", "original verification failed"
		step.RecoveryIdempotencyKey = releases.CloudRecoveryIdempotencyKey(op.ID)
		step.RecoveryState, step.RecoveryReason = "awaiting_human_recovery", "review the rollback"
		step.RecoveryReceipt = json.RawMessage(`{"preview_ref":"preserve"}`)
		step.TargetVerificationState, step.TargetVerificationReceipt = "", nil
	} else if err := reviewdb.NewSQLRepository(db, "sqlite").MarkPromoted(ctx, "review", now); err != nil {
		t.Fatal(err)
	}
	step.VerificationReceipt, _ = json.Marshal(deployments.CloudHealthResult{DeploymentID: "east", Healthy: !failed, ObservedAt: original, ObservedReleaseDigest: "sha256:bundle"})
	if err := repo.InsertOperation(ctx, &op); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordCloudStep(ctx, step); err != nil {
		t.Fatal(err)
	}
	owner := &observationOwner{sample: &deployments.CloudHealthResult{
		DeploymentID: "east", Healthy: true, ObservedAt: now, TLSStatus: "healthy", ObservedReleaseDigest: "sha256:bundle",
	}}
	orch := deployments.NewOrchestratorFull(nil, nil, nil, repo, nil, owner, nil, nil)
	return db, repo, owner, releasesService{&Handler{orchestrator: orch, authorize: func(context.Context) error { return nil }}}
}

func TestObserveCloudHealthReadsOwnerAndPreservesTerminalEvidence(t *testing.T) {
	for _, failed := range []bool{false, true} {
		name := "promoted"
		if failed {
			name = "failed_with_recovery"
		}
		t.Run(name, func(t *testing.T) {
			db, repo, owner, svc := observationFixture(t, failed)
			ctx := t.Context()
			standing := func() []any {
				t.Helper()
				op, err := repo.GetOperation(ctx, observationOp)
				if err != nil {
					t.Fatal(err)
				}
				release, err := repo.Get(ctx, "r")
				if err != nil {
					t.Fatal(err)
				}
				step, err := repo.GetCloudStep(ctx, observationOp)
				if err != nil {
					t.Fatal(err)
				}
				var status string
				if err := db.QueryRow("SELECT status FROM readiness_reviews WHERE review_key='review'").Scan(&status); err != nil {
					t.Fatal(err)
				}
				if !failed && status != "promoted" {
					t.Fatal(status)
				}
				return []any{op, release, step, status}
			}
			before := standing()
			request := connect.NewRequest(&pb.ObserveCloudHealthRequest{OperationId: observationOp})
			first, err := svc.ObserveCloudHealth(ctx, request)
			if err != nil || len(owner.reads) != 1 || !first.Msg.Healthy || !first.Msg.ObservedAt.AsTime().Equal(owner.sample.ObservedAt) ||
				first.Msg.DeploymentId != "east" || first.Msg.OperationId != observationOp || first.Msg.ProfileId != "p" || first.Msg.ReleaseId != "r" {
				t.Fatalf("first sample: %v reads=%v err=%v", first, owner.reads, err)
			}
			owner.sample.ObservedAt = time.Now().UTC()
			owner.sample.Healthy = false
			owner.sample.ReasonCode = deployments.HealthReasonTLSNotHealthy
			second, err := svc.ObserveCloudHealth(ctx, request)
			if err != nil || len(owner.reads) != 2 || owner.deploys != 0 || second.Msg.Healthy || second.Msg.ReasonCode != owner.sample.ReasonCode ||
				!second.Msg.ObservedAt.AsTime().After(first.Msg.ObservedAt.AsTime()) || !second.Msg.ObservedAt.AsTime().Equal(owner.sample.ObservedAt) {
				t.Fatalf("second sample: %v reads=%v deploys=%d err=%v", second, owner.reads, owner.deploys, err)
			}
			for _, r := range owner.reads {
				if r.DeploymentID != "east" || r.ExpectedReleaseDigest != "bundle" || !r.Selector.IsZero() {
					t.Fatalf("probe escaped receipt: %+v", r)
				}
			}
			if !reflect.DeepEqual(before, standing()) {
				t.Fatal("observation changed saved release, review, operation or cloud step")
			}
			t.Logf("owner reads=%d deployments=%d samples=%s, %s", len(owner.reads), owner.deploys, first.Msg.ObservedAt.AsTime(), second.Msg.ObservedAt.AsTime())
		})
	}
}

func TestObserveCloudHealthRefusesMissingStaleOrForeignEvidence(t *testing.T) {
	db, repo, owner, svc := observationFixture(t, false)
	ctx := t.Context()
	step, err := repo.GetCloudStep(ctx, observationOp)
	if err != nil {
		t.Fatal(err)
	}
	request := connect.NewRequest(&pb.ObserveCloudHealthRequest{OperationId: observationOp})
	probe := func(want connect.Code) {
		t.Helper()
		if result, err := svc.ObserveCloudHealth(ctx, request); result != nil || connect.CodeOf(err) != want {
			t.Fatalf("result=%v err=%v want=%s", result, err, want)
		}
	}
	allow := svc.authorize
	svc.authorize = nil
	probe(connect.CodeUnauthenticated)
	ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "reviewer", Verified: true})
	svc.authorize = func(context.Context) error { return errors.New("denied") }
	probe(connect.CodePermissionDenied)
	svc.authorize = allow
	if len(owner.reads) != 0 {
		t.Fatal("unauthorized owner read")
	}
	owner.sample.ObservedAt = *step.VerificationAttemptedAt
	probe(connect.CodeFailedPrecondition)
	owner.sample.ObservedAt = time.Now().Add(-4 * time.Minute)
	probe(connect.CodeFailedPrecondition)
	owner.sample.ObservedAt = time.Now()
	owner.sample.DeploymentID = "west"
	probe(connect.CodeFailedPrecondition)
	owner.sample = &deployments.CloudHealthResult{DeploymentID: "east", ReasonCode: deployments.HealthReasonTransportError}
	probe(connect.CodeUnavailable)
	owner.sample = nil
	probe(connect.CodeUnavailable)
	if _, err := db.Exec("UPDATE release_operation_cloud_steps SET owner_operation_id='another'"); err != nil {
		t.Fatal(err)
	}
	probe(connect.CodeFailedPrecondition)
	if _, err := db.Exec("UPDATE release_operation_cloud_steps SET owner_operation_id='owner'; UPDATE releases SET deployment_id='west'"); err != nil {
		t.Fatal(err)
	}
	probe(connect.CodeFailedPrecondition)
	if len(owner.reads) != 5 || owner.deploys != 0 {
		t.Fatalf("reads=%d deployments=%d", len(owner.reads), owner.deploys)
	}
}
