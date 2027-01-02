package instance

import (
	"context"
	"testing"

	"compute-manager/internal/rental/rentaltest"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func TestManagedStagingOwnerReadsRetirementWithoutHumanReview(t *testing.T) {
	world := rentaltest.New(t)
	owner := &service{engine: world.Engine, profiles: map[string]profile{
		"web-console/staging": {Deployment: "Web Console (staging)", Provider: "fake", Size: "small", Regions: []string{"eu"}, Image: "ubuntu-24.04", SSHUser: "root", LifetimeSeconds: 3600},
	}}
	p := identity.Principal{Kind: identity.ActorService, Verified: true, Source: identity.SourceScenarioAuthenticator, Subject: lifecycleSubject, Audience: LifecycleAudience, Scopes: []string{lifecycleScope}}
	as := func(actor identity.Principal) context.Context { return identity.WithPrincipal(t.Context(), actor) }
	ctx := as(p)
	bought, err := owner.AcquireInstance(ctx, ask(staging()))
	if err != nil {
		t.Fatal(err)
	}
	id := bought.Msg.Instance.Id
	joined, err := owner.EnrollInstance(ctx, ask(&instancev1.EnrollInstanceRequest{IdempotencyKey: enrollKey, AcquisitionIdempotencyKey: acquireKey, InstanceId: id}))
	if err != nil || joined.Msg.Receipt.GetState() != instancev1.EnrollmentState_ENROLLMENT_STATE_READY {
		t.Fatal("staging enrollment failed", err)
	}
	read := ask(&instancev1.GetInstanceRequest{Id: id})
	result, err := owner.GetInstance(ctx, read)
	if err != nil {
		t.Fatal(err)
	}
	if !enrolledStagingRead(result.Msg, joined.Msg.Receipt) {
		t.Fatal("lifecycle owner cannot verify its own enrolled server", err)
	}
	assertManagedStagingOwner(t, owner, p, read)
	if _, err := owner.DestroyInstance(ctx, ask(&instancev1.DestroyInstanceRequest{Id: id, IdempotencyKey: releaseKey})); err != nil {
		t.Fatal(err)
	}
	ended, err := owner.GetInstance(ctx, read)
	if err != nil || ended.Msg.ReleaseReceipt.GetState() != instancev1.ReleaseState_RELEASE_STATE_RELEASED || ended.Msg.ReleaseReview != "" {
		t.Fatal("retirement not visible to lifecycle owner", err)
	}
}

func assertManagedStagingOwner(t *testing.T, owner *service, p identity.Principal, read *connect.Request[instancev1.GetInstanceRequest]) {
	t.Helper()
	if _, err := owner.GetInstance(somebody("operator")(t.Context()), read); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("personal inventory crossed ownership boundary: %v", err)
	}
	p.Subject = "service:scenario-to-cloud"
	if _, err := owner.GetInstance(identity.WithPrincipal(t.Context(), p), read); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("unrelated service read managed order: %v", err)
	}
}

func enrolledStagingRead(result *instancev1.GetInstanceResponse, join *instancev1.EnrollmentReceipt) bool {
	return result.Instance.BridgeMachineId == join.BridgeMachineId && result.ReleaseReceipt == nil && result.ReleaseReview == ""
}
