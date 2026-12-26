package instance

import (
	"context"
	"testing"
	"time"

	"compute-manager/internal/instance"
	"compute-manager/internal/integration"
	"compute-manager/internal/provider"
	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

// Losing a durable Bridge operation must never repeat first touch. A matching
// IP is insufficient if the operation belongs to another user.
func TestRentalEnrollmentReadbackOnlyAfterLostReply(t *testing.T) {
	for _, recovery := range []string{"exact", "no operation", "wrong user", "released before enrollment", "effects disabled"} {
		t.Run(recovery, func(t *testing.T) {
			s, _, db, bridge := cloudFixture(t, false, "hetzner")
			ctx := context.Background()
			r := instance.Record{ID: "fake-1", Provider: "hetzner", ProviderInstanceID: "42", State: "INSTANCE_STATE_RUNNING", Tenant: "operator", CreatedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Hour), Address: "192.0.2.5", SSHUser: "root", ReservationID: "original"}
			if err := s.repo.Save(ctx, r); err != nil {
				t.Fatal(err)
			}
			if recovery == "released before enrollment" {
				claimOriginal(t, s, r)
			}
			if recovery == "effects disabled" {
				s.provisioner.Effects = nil
			}
			bridge.loseStartResponse = true
			if err := s.enqueueEnrollment(ctx, r); err != nil {
				t.Fatal(err)
			}
			switch recovery {
			case "no operation":
				bridge.evidence = integration.OnboardingEvidence{}
			case "wrong user":
				bridge.evidence.User = "foreign"
			}
			for range 2 {
				if err := RetryPendingEnrollments(ctx, db, bridge, s.provisioner.Effects, time.Now); err != nil {
					t.Fatal(err)
				}
			}
			var state string
			if err := db.QueryRow("SELECT state FROM enrollment_queue WHERE instance_id=?", r.ID).Scan(&state); err != nil {
				t.Fatal(err)
			}
			expected, n := "pending", 1
			if recovery == "effects disabled" {
				n = 0
			}
			if recovery == "exact" {
				expected = "started"
			}
			if recovery == "released before enrollment" {
				expected, n = "cancelled", 0
			}
			if state != expected || bridge.starts != n || bridge.creates != n {
				t.Fatalf("state=%s creates=%d starts=%d", state, bridge.creates, bridge.starts)
			}
		})
	}
}

func claimOriginal(t *testing.T, s *service, r instance.Record) instance.Release {
	t.Helper()
	claim, started, err := s.repo.BeginReviewedRelease(context.Background(), instance.Release{Key: "reviewed-release-1", Owner: r.Tenant, InstanceID: r.ID, Provider: r.Provider, ProviderInstanceID: r.ProviderInstanceID, Action: "release", CreatedAt: time.Now().UTC()}, r)
	if err != nil || !started {
		t.Fatalf("claim started=%v err=%v", started, err)
	}
	return claim
}

type fencedBridge struct {
	*managedBridgeFake
	beforeRead func()
}

func (b *fencedBridge) GetOnboarding(ctx context.Context, key string) (integration.OnboardingEvidence, error) {
	b.beforeRead()
	return b.managedBridgeFake.GetOnboarding(ctx, key)
}

func TestManagedEnrollmentCannotResurrectReleasingRental(t *testing.T) {
	s, _, _, bridge := managedFixture(t, false)
	ctx := managedContext()
	const acquisition = "dm-acquire:release-fence"
	got, err := s.AcquireInstance(ctx, connect.NewRequest(&v1.AcquireInstanceRequest{IdempotencyKey: acquisition, ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600}))
	if err != nil {
		t.Fatal(err)
	}
	original, err := s.repo.Get(ctx, got.Msg.Instance.Id)
	if err != nil {
		t.Fatal(err)
	}
	s.enroller = &fencedBridge{managedBridgeFake: bridge, beforeRead: func() { claimOriginal(t, s, original) }}
	req := &v1.EnrollInstanceRequest{IdempotencyKey: "dm-enroll:release-fence", AcquisitionIdempotencyKey: acquisition, InstanceId: original.ID}
	for range 2 {
		enrollment, err := s.EnrollInstance(ctx, connect.NewRequest(req))
		if err != nil || enrollment.Msg.Receipt.State != v1.EnrollmentState_ENROLLMENT_STATE_BLOCKED {
			t.Fatalf("releasing target passed: %v %v", enrollment, err)
		}
	}
	req.IdempotencyKey += "-another"
	if _, err := s.EnrollInstance(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("alternate enrollment claim: %v", err)
	}
	current, err := s.repo.Get(ctx, original.ID)
	if err != nil || current.BridgeMachineID != "" || current.ReservationID != original.ReservationID || bridge.creates != 1 || bridge.starts != 1 {
		t.Fatalf("rental changed after release: %v", err)
	}
}

type exactCloud struct{ *managedProvider }

func (*exactCloud) SupportsExactAbsence() {}

// The only replay that may dispatch deletion is a matching fresh review
// whose durable claim still has an unused dispatch right.
func TestReviewedRentalReleaseAfterCrash(t *testing.T) {
	for _, scenario := range []string{"before send", "after send", "readback unavailable", "provider effects disabled"} {
		t.Run(scenario, func(t *testing.T) {
			s, fake, _, _ := cloudFixture(t, false, "hetzner")
			ctx := directOwnerContext("operator")
			item := instance.Record{ID: "cm-1", Provider: "hetzner", ProviderInstanceID: "42", Tenant: "operator", State: "INSTANCE_STATE_RUNNING", Address: "192.0.2.3", CreatedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Hour)}
			if err := s.repo.Save(ctx, item); err != nil {
				t.Fatal(err)
			}
			fake.Instances = map[string]provider.Instance{"42": {ID: "42"}}
			if scenario != "readback unavailable" {
				exact := &exactCloud{&managedProvider{inner: fake, name: "hetzner"}}
				s.provider = exact
				s.providers = provider.NewRegistry(exact)
			}
			claim := claimOriginal(t, s, item)
			want, state := 0, v1.ReleaseState_RELEASE_STATE_REFUSED
			switch scenario {
			case "before send":
				want, state = 1, v1.ReleaseState_RELEASE_STATE_RELEASED
			case "after send":
				state = v1.ReleaseState_RELEASE_STATE_PENDING
				if _, err := s.repo.SetReleaseState(ctx, claim.Key, "pending", "awaiting provider readback", time.Now()); err != nil {
					t.Fatal(err)
				}
			case "provider effects disabled":
				s.provisioner.Effects = nil
			}
			req := &v1.DestroyInstanceRequest{Id: item.ID, IdempotencyKey: claim.Key, ReleaseReview: releaseReview(item)}
			for range 2 {
				result, err := s.DestroyInstance(ctx, connect.NewRequest(req))
				if err != nil || result.Msg.Receipt.State != state || fake.DestroyCalls != want {
					t.Fatalf("result=%v err=%v deletes=%d", result, err, fake.DestroyCalls)
				}
			}
		})
	}
}
