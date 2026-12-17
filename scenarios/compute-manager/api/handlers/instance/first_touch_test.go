package instance

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"compute-manager/internal/instance"
	"compute-manager/internal/integration"
	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/adoptedvps"
	"compute-manager/internal/provision"
	"compute-manager/internal/setup"
	"compute-manager/internal/store"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	_ "modernc.org/sqlite"
)

type firstTouchBridgeFake struct {
	starts int
	got    integration.OnboardingEvidence
}

func (b *firstTouchBridgeFake) CreateMachine(context.Context, string) (string, error) {
	return "bridge-machine-1", nil
}
func (b *firstTouchBridgeFake) StartOnboarding(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (b *firstTouchBridgeFake) StartOnboardingWithPassword(_ context.Context, host, user, machine string, password []byte) (string, error) {
	defer clear(password)
	b.starts++
	if string(password) != "transient-test-password" {
		return "", nil
	}
	b.got = integration.OnboardingEvidence{OperationID: "bridge-op-1", MachineID: machine, Host: host, User: user, State: "ONBOARDING_STATE_SUCCEEDED"}
	return b.got.OperationID, nil
}
func (b *firstTouchBridgeFake) GetOnboarding(_ context.Context, id string) (integration.OnboardingEvidence, error) {
	if id != b.got.OperationID {
		return integration.OnboardingEvidence{}, sql.ErrNoRows
	}
	return b.got, nil
}
func (b *firstTouchBridgeFake) FindOnboarding(context.Context, string, string) (integration.OnboardingEvidence, bool, error) {
	return integration.OnboardingEvidence{}, false, nil
}
func (*firstTouchBridgeFake) ArchiveMachine(context.Context, string) error { return nil }

func TestSubmitAdoptionCredentialPersistsOnlyExactBridgeReadback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(setup.Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	selected := &adoptedvps.Adapter{Now: func() time.Time { return now }}
	catalog := setup.Catalog{Repo: setup.NewRepository(db), Now: func() time.Time { return now }}
	provisioner := &provision.Service{
		Intents: intent.Service{Store: intent.SQLStore{DB: db}, Provider: selected, Now: func() time.Time { return now }},
		Meter:   meter.Service{Credits: &lifecycleCredits{}}, Prices: catalog,
		MoneyCap: provision.MoneyCap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"},
		Provider: selected, Providers: provider.NewRegistry(selected), Effects: fixtureInstanceLiveEffects(t), Window: time.Hour, DB: db, Now: func() time.Time { return now },
	}
	bridge := &firstTouchBridgeFake{}
	verifier := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: firstTouchAudience, ExclusiveAudience: true, Kind: identity.ActorService})
	s := &service{provider: selected, providers: provider.NewRegistry(selected), now: func() time.Time { return now }, items: map[string]*instancev1.Instance{}, reservationIDs: map[string]string{}, repo: &instance.Repository{DB: db}, provisioner: provisioner, enroller: bridge, firstTouchAuth: verifier}
	humanCtx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Subject: "operator-1", Verified: true})
	adopted, err := s.AdoptInstance(humanCtx, connect.NewRequest(&instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-first-touch-1", Host: "198.51.100.7", User: "root", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}))
	if err != nil {
		t.Fatal(err)
	}
	credential := []byte("transient-test-password")
	serviceCtx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Subject: firstTouchPrincipalSubject, Audience: firstTouchAudience, Scopes: []string{firstTouchCapability}, Verified: true})
	request := connect.NewRequest(&instancev1.SubmitAdoptionCredentialRequest{InstanceId: adopted.Msg.GetInstance().GetId(), IdempotencyKey: "random-retry-key-abcdef", SshPassword: credential})
	response, err := s.SubmitAdoptionCredential(serviceCtx, request)
	if err != nil {
		t.Fatal(err)
	}
	if string(request.Msg.GetSshPassword()) != "" || bridge.starts != 1 {
		t.Fatalf("request credential not cleared or bridge calls wrong: request_credential_len=%d starts=%d", len(request.Msg.GetSshPassword()), bridge.starts)
	}
	got := response.Msg.GetInstance()
	if !response.Msg.GetEvidenceVerified() || got.GetAdoptionState() != "ready" || !got.GetAdoptionEvidenceVerified() || got.GetBridgeOnboardingOpId() != "bridge-op-1" || got.GetAdoptionEvidenceStatus() != "bridge_onboarding_succeeded" || got.GetAdoptionEvidenceObservedAt() == nil {
		t.Fatalf("first-touch response lacks persisted readback proof: %+v", response.Msg)
	}
	persisted, err := s.repo.Get(context.Background(), got.GetId())
	if err != nil {
		t.Fatal(err)
	}
	if persisted.AdoptionState != "ready" || persisted.BridgeOnboardingOpID != "bridge-op-1" || persisted.AdoptionAttemptKey != "random-retry-key-abcdef" || persisted.AdoptionEvidenceStatus != "bridge_onboarding_succeeded" || persisted.AdoptionEvidenceObservedAt.IsZero() {
		t.Fatalf("persisted readback evidence = %+v", persisted)
	}
	var encoded string
	if err := db.QueryRow(`SELECT idempotency_key || bridge_onboarding_op_id || evidence_status FROM adopted_vps_first_touch WHERE instance_id=?`, got.GetId()).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	if encoded == "" {
		t.Fatal("non-secret first-touch evidence was not persisted")
	}

	// A new process can return the exact enrolled target and Bridge receipt
	// without replaying the credential capability or any Bridge operation.
	restarted := &service{provider: selected, providers: provider.NewRegistry(selected), now: func() time.Time { return now }, items: map[string]*instancev1.Instance{}, reservationIDs: map[string]string{}, repo: &instance.Repository{DB: db}, provisioner: provisioner}
	replayed, err := restarted.AdoptInstance(humanCtx, connect.NewRequest(&instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-first-touch-1", Host: "198.51.100.7", User: "root", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}))
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Msg.GetInstance().GetId() != got.GetId() || replayed.Msg.GetInstance().GetTenant() != "operator-1" || replayed.Msg.GetInstance().GetAdoptionState() != "ready" || replayed.Msg.GetInstance().GetBridgeMachineId() != "bridge-machine-1" || replayed.Msg.GetInstance().GetBridgeOnboardingOpId() != "bridge-op-1" || replayed.Msg.GetInstance().GetAdoptionEvidenceStatus() != "bridge_onboarding_succeeded" || !replayed.Msg.GetInstance().GetAdoptionEvidenceVerified() || replayed.Msg.GetSpendReceipt().GetInstanceId() != got.GetId() {
		t.Fatalf("restart replay lost exact Bridge/owner/receipt binding: instance=%+v receipt=%+v", replayed.Msg.GetInstance(), replayed.Msg.GetSpendReceipt())
	}
	assertFleetRental(t, s, humanCtx)
	if bridge.starts != 1 {
		t.Fatalf("adoption readback replay repeated Bridge first touch: starts=%d", bridge.starts)
	}
}

func TestSubmitAdoptionCredentialRejectsWrongServiceAuthorityBeforeBridge(t *testing.T) {
	bridge := &firstTouchBridgeFake{}
	s := &service{firstTouchAuth: authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: firstTouchAudience, ExclusiveAudience: true, Kind: identity.ActorService}), enroller: bridge}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Subject: "service:wrong", Audience: firstTouchAudience, Scopes: []string{firstTouchCapability}, Verified: true})
	request := connect.NewRequest(&instancev1.SubmitAdoptionCredentialRequest{InstanceId: "adopted-vps:test", IdempotencyKey: "random-retry-key-abcdef", SshPassword: []byte("secret")})
	_, err := s.SubmitAdoptionCredential(ctx, request)
	if connect.CodeOf(err) != connect.CodePermissionDenied || bridge.starts != 0 {
		t.Fatalf("wrong authority was not refused before effects: err=%v starts=%d", err, bridge.starts)
	}
	if len(request.Msg.GetSshPassword()) != 0 {
		t.Fatal("rejected first-touch request retained its transient password")
	}
}
