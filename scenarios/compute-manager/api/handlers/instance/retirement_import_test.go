package instance

import (
	"testing"

	"compute-manager/internal/rental/rentaltest"
	"github.com/vrooli/api-core/identity"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/proto"
)

// A deployment which ended independently has no DM-issued retirement
// key. Compute Manager must still be able to prove the exact rental ended.
func TestIndependentStagingRetirementEvidence(t *testing.T) {
	world := rentaltest.New(t)
	owner := &service{engine: world.Engine, profiles: map[string]profile{
		"web-console/staging": {Deployment: "Web Console (staging)", Provider: "fake", Size: "small", Regions: []string{"eu"}, Image: "ubuntu-24.04", SSHUser: "root", LifetimeSeconds: 3600},
	}}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorService, Verified: true, Source: identity.SourceScenarioAuthenticator, Subject: lifecycleSubject, Audience: LifecycleAudience, Scopes: []string{lifecycleScope}})
	bought, err := owner.AcquireInstance(ctx, ask(staging()))
	if err != nil {
		t.Fatal(err)
	}
	id := bought.Msg.Instance.Id
	joined, err := owner.EnrollInstance(ctx, ask(&instancev1.EnrollInstanceRequest{IdempotencyKey: enrollKey, AcquisitionIdempotencyKey: acquireKey, InstanceId: id}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.DestroyInstance(ctx, ask(&instancev1.DestroyInstanceRequest{Id: id, IdempotencyKey: releaseKey})); err != nil {
		t.Fatal(err)
	}
	standing, err := owner.GetInstance(ctx, ask(&instancev1.GetInstanceRequest{Id: id}))
	if err != nil {
		t.Fatal(err)
	}
	observation, err := owner.GetAcquireReceipt(ctx, ask(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: acquireKey}))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(observation.Msg.GetSpendReceipt(), bought.Msg.GetSpendReceipt()) || !proto.Equal(observation.Msg.GetInstance(), standing.Msg.GetInstance()) {
		t.Fatal("original price and independently observed server disagree")
	}
	checkImportedStanding(t, standing.Msg, bought.Msg.GetInstance(), joined.Msg.GetReceipt().GetBridgeMachineId())
}

func checkImportedStanding(t *testing.T, result *instancev1.GetInstanceResponse, original *instancev1.Instance, machine string) {
	t.Helper()
	server, release := result.GetInstance(), result.GetReleaseReceipt()
	if release.GetState() != instancev1.ReleaseState_RELEASE_STATE_RELEASED || release.GetIdempotencyKey() != "" || server.GetState() != instancev1.InstanceState_INSTANCE_STATE_DESTROYED || server.GetRemainingSeconds() != 0 || !server.GetDestroyedAt().IsValid() {
		t.Fatal("missing exact independent retirement evidence")
	}
	if machine == "" || server.GetBridgeMachineId() != machine || server.GetProviderInstanceId() != original.GetProviderInstanceId() || server.GetSpendIdempotencyKey() != acquireKey {
		t.Fatal("server, enrollment or purchase binding changed")
	}
}
