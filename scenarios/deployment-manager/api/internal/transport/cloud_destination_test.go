package transport

import (
	"context"
	"database/sql"
	internalreleases "deployment-manager/internal/releases"
	"errors"
	_ "modernc.org/sqlite"
	"testing"

	"connectrpc.com/connect"
	"deployment-manager/deployments"
	"deployment-manager/releases"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

type cloudInventoryStub []deployments.CloudDeploymentOption

func (s cloudInventoryStub) ListScenarioDeployments(context.Context, string) ([]deployments.CloudDeploymentOption, error) {
	return s, nil
}

func TestPrepareCloudDestinationRechecksCurrentProfileAndServerBeforeRegistration(t *testing.T) {
	ctx := context.Background()
	allow := func(context.Context) error { return nil }
	deny := func(context.Context) error { return errors.New("denied") }
	profile := releases.CandidatePreparationContext{Scenario: "landing-page-business-suite", ProfileID: "prod", ProfileVersion: 3, ProfileRevision: "prod:3"}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(internalreleases.Schema()); err != nil {
		t.Fatal(err)
	}
	repository := releases.NewSQLRepository(db)
	count := func() int {
		var n int
		if err := db.QueryRow("select count(*) from release_destination_revisions").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	h := &Handler{releaseIdentity: repository, readAuthorize: allow, candidateIntentAuthorize: allow, candidatePreparationContext: func(context.Context, string) (releases.CandidatePreparationContext, error) { return profile, nil }}
	h.cloudInventory = cloudInventoryStub{{ScenarioID: profile.Scenario, DeploymentID: "dep", TargetID: "machine:prod", Environment: "production", Domain: "example.invalid"}}
	run := func(expected connect.Code, msg *pb.PrepareCloudDestinationRequest) *pb.PrepareCloudDestinationResponse {
		t.Helper()
		before := count()
		got, err := (releasesService{h}).PrepareCloudDestination(ctx, connect.NewRequest(msg))
		if expected != 0 {
			if connect.CodeOf(err) != expected || count() != before {
				t.Fatalf("wrong admission: %v, %v", got, err)
			}
			return nil
		}
		if err != nil || got.Msg.Destination.DestinationRevisionId == "" {
			t.Fatalf("destination: %v, %v", got, err)
		}
		return got.Msg
	}
	msg := &pb.PrepareCloudDestinationRequest{ProfileId: "prod", ExpectedProfileVersion: 2, Environment: "production", DeploymentId: "dep", TargetId: "machine:prod"}
	run(connect.CodeAborted, msg)
	msg.ExpectedProfileVersion = 3
	h.readAuthorize = deny
	run(connect.CodePermissionDenied, msg)
	h.readAuthorize = allow
	h.candidateIntentAuthorize = deny
	run(connect.CodePermissionDenied, msg)
	h.candidateIntentAuthorize = allow
	msg.Environment = "staging"
	run(connect.CodeFailedPrecondition, msg)
	msg.Environment = "production"
	msg.AcquireRegion = "nbg1"
	run(connect.CodeFailedPrecondition, msg)
	msg.AcquireRegion = ""
	msg.TargetId = "machine:moved"
	run(connect.CodeFailedPrecondition, msg)
	msg.TargetId = "machine:prod"
	got := run(0, msg)
	if got.Destination.Revision.Kind != "cloud" || got.Destination.Revision.Channel != "stable" || got.Destination.Revision.DestinationId != "dep" || got.CloudManifestJson != "" {
		t.Fatalf("unexpected destination: %v", got)
	}

	profile = releases.CandidatePreparationContext{Scenario: "web-console", ProfileID: releases.CloudA2ProfileID, ProfileVersion: 1, ProfileRevision: "staging:1"}
	h.cloudInventory = cloudInventoryStub{}
	staging := &pb.PrepareCloudDestinationRequest{ProfileId: profile.ProfileID, ExpectedProfileVersion: 1, Environment: "staging", AcquireRegion: "nbg1"}
	plan := run(0, staging)
	if plan.Destination.Revision.Kind != "cloud-provision" || plan.Destination.Revision.DestinationId != "staging.vrooli.com/nbg1" || plan.CloudManifestJson == "" {
		t.Fatalf("wrong staging template: %v", plan)
	}

	staging.AcquireRegion = "fsn1"
	if other := run(0, staging); other.Destination.DestinationRevisionId == plan.Destination.DestinationRevisionId {
		t.Fatal("region changed without changing the reviewed revision")
	}

	h.cloudInventory = cloudInventoryStub{{Environment: "staging"}}
	run(connect.CodeFailedPrecondition, staging)

	// Retained rows are never enough to authorize a replacement. The exact
	// deployment and target must have a locally verified retirement.
	retired := deployments.CloudDeploymentOption{ScenarioID: "web-console", DeploymentID: "old", TargetID: "machine:old", Environment: "staging", Status: "deployed"}
	source := deployments.CloudInventory{Reader: cloudInventoryStub{retired}, StagingOrders: func(context.Context) (releases.StagingOrders, error) {
		return releases.StagingOrders{LatestID: "order", LatestRetired: true, Retired: map[string]releases.RetiredServer{
			"old": {OperationID: "order", InstanceID: "rental", TargetID: "machine:old"},
		}}, nil
	}}
	h.WithCloudInventory(source)
	run(0, staging)
	run(connect.CodeFailedPrecondition, &pb.PrepareCloudDestinationRequest{ProfileId: profile.ProfileID, ExpectedProfileVersion: 1, Environment: "staging", DeploymentId: "old", TargetId: "machine:old"})
	live := retired
	live.TargetID = "machine:moved"
	source.Reader = cloudInventoryStub{live}
	h.WithCloudInventory(source)
	run(connect.CodeFailedPrecondition, staging)
	live.DeploymentID = "live"
	source.Reader = cloudInventoryStub{retired, live}
	h.WithCloudInventory(source)
	run(connect.CodeFailedPrecondition, staging)
	source.StagingOrders = func(context.Context) (releases.StagingOrders, error) {
		return releases.StagingOrders{}, errors.New("unavailable")
	}
	h.WithCloudInventory(source)
	run(connect.CodeUnavailable, staging)
}
