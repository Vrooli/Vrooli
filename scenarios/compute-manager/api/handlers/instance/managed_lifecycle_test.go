package instance

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/instance"
	"compute-manager/internal/integration"
	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"compute-manager/internal/provision"
	"compute-manager/internal/store"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	_ "modernc.org/sqlite"
)

type managedProvider struct {
	inner *provider.Fake
	name  string
}

func (p *managedProvider) Name() string { return p.name }
func (*managedProvider) Facts() provider.BillingFacts {
	return provider.BillingFacts{RoundingUnit: time.Hour, MinimumBillable: time.Hour}
}
func (p *managedProvider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	return p.inner.Create(ctx, spec)
}
func (p *managedProvider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	return p.inner.Describe(ctx, id)
}
func (p *managedProvider) List(ctx context.Context) ([]provider.Instance, error) {
	return p.inner.List(ctx)
}
func (p *managedProvider) Destroy(ctx context.Context, id string) error {
	return p.inner.Destroy(ctx, id)
}

type overCapPrices struct{}

func (overCapPrices) LookupPrice(_ context.Context, p, r, size string, _ bool) (provider.PriceFact, error) {
	now := time.Now().UTC()
	return provider.PriceFact{Provider: p, OfferID: "fixture-over-cap", Region: r, Size: size, Currency: "USD", ServerMinor: 710, TaxBasis: "pre-tax", SourceURL: "fixture://over-cap", SourceVersion: "fixture-only", ObservedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}, nil
}

type lifecycleTestAuth struct{}

func (lifecycleTestAuth) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (lifecycleTestAuth) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return identity.Principal{}, errors.New("unused")
}

type managedBridgeFake struct {
	t                      *testing.T
	repo                   *instance.Repository
	creates, starts, finds int
	evidence               integration.OnboardingEvidence
	loseStartResponse      bool
}

func (b *managedBridgeFake) RegisterRental(ctx context.Context, host string, since time.Time, readOnly bool) (string, error) {
	if readOnly {
		return b.evidence.MachineID, nil
	}
	return b.CreateMachine(ctx, host)
}
func (b *managedBridgeFake) CreateMachine(_ context.Context, host string) (string, error) {
	if _, err := b.repo.Get(context.Background(), "fake-1"); err != nil {
		b.t.Fatalf("Bridge called before durable instance: %v", err)
	}
	b.creates++
	b.evidence.MachineID = "machine-1"
	b.evidence.Host = host
	return "machine-1", nil
}
func (b *managedBridgeFake) StartOnboarding(_ context.Context, host, user, machine string) (string, error) {
	b.starts++
	b.evidence = integration.OnboardingEvidence{OperationID: "onboard-1", MachineID: machine, Host: host, User: user, State: "ONBOARDING_STATE_SUCCEEDED"}
	if b.loseStartResponse {
		return "", errors.New("synthetic response loss")
	}
	return "onboard-1", nil
}
func (b *managedBridgeFake) FindOnboarding(context.Context, string, string) (integration.OnboardingEvidence, bool, error) {
	b.finds++
	return b.evidence, b.evidence.OperationID != "", nil
}
func (b *managedBridgeFake) GetOnboarding(_ context.Context, operation string) (integration.OnboardingEvidence, error) {
	if operation != b.evidence.OperationID {
		return integration.OnboardingEvidence{}, errors.New("missing")
	}
	return b.evidence, nil
}

func (b *managedBridgeFake) FindMachine(context.Context, string) (string, bool, error) {
	return "machine-1", false, nil
}

func managedContext() context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Subject: deploymentLifecycleSubject, Audience: deploymentLifecycleAudience, Verified: true, Scopes: []string{deploymentLifecycleScope}})
}

func managedFixture(t *testing.T, loseResponse bool) (*service, *provider.Fake, *sql.DB, *managedBridgeFake) {
	t.Helper()
	return cloudFixture(t, loseResponse, "hetzner")
}

func cloudFixture(t *testing.T, loseResponse bool, name string) (*service, *provider.Fake, *sql.DB, *managedBridgeFake) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:managed-lifecycle-"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err = db.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	fake := &provider.Fake{LoseCreateResponse: loseResponse, Now: time.Now}
	bridge := &managedBridgeFake{t: t}
	return newCloudService(t, db, fake, name, bridge, &lifecycleCredits{}), fake, db, bridge
}

func newCloudService(t *testing.T, db *sql.DB, fake *provider.Fake, name string, bridge *managedBridgeFake, credits *lifecycleCredits) *service {
	t.Helper()
	named := &managedProvider{inner: fake, name: name}
	provisioner := &provision.Service{PurchaseCheck: func(context.Context, string, string, string) (bool, error) { return true, nil }, Bootstrap: func(context.Context, time.Time) (string, error) { return "#!/bin/sh\nexit 0\n", nil }, Intents: intent.Service{Store: intent.SQLStore{DB: db}, Provider: named, Now: time.Now}, Meter: meter.Service{Credits: credits}, Prices: lifecyclePrices{observed: time.Now().UTC()}, MoneyCap: provision.MoneyCap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"}, Effects: fixtureInstanceLiveEffects(t), Provider: named, Providers: provider.NewRegistry(named), Window: time.Hour, DB: db, Now: time.Now}
	repo := &instance.Repository{DB: db}
	bridge.repo = repo
	s := &service{provider: named, providers: provider.NewRegistry(named), items: map[string]*instancev1.Instance{}, reservationIDs: map[string]string{}, now: time.Now, repo: repo, provisioner: provisioner, enroller: bridge, deploymentLifecycleAuth: lifecycleTestAuth{}}
	return s
}

func TestManagedAcquirePersistsTargetAndReceiptBeforeEnrollmentAndSurvivesRestart(t *testing.T) {
	s, fake, db, bridge := managedFixture(t, false)
	ctx := managedContext()
	acquired, err := s.AcquireInstance(ctx, connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: "dm-acquire:release-op-1", ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600}))
	if err != nil {
		t.Fatal(err)
	}
	item := acquired.Msg.GetInstance()
	if item.GetId() == "" || item.GetSpendIdempotencyKey() != "dm-acquire:release-op-1" || acquired.Msg.GetSpendReceipt().GetInstanceId() != item.GetId() || acquired.Msg.GetSpendReceipt().GetAdmissionDecision() != "approved" {
		t.Fatalf("incomplete acquisition receipt: %#v", acquired.Msg)
	}
	if bridge.creates != 0 || bridge.starts != 0 {
		t.Fatalf("acquire crossed Bridge boundary: creates=%d starts=%d", bridge.creates, bridge.starts)
	}
	// Exercise recovery after approval and before trust enrollment.
	restarted := restoreManagedFixture(t, s, db, fake, bridge)
	replayed, err := restarted.AcquireInstance(ctx, connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: "dm-acquire:release-op-1", ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600}))
	if err != nil || replayed.Msg.GetInstance().GetId() != item.GetId() || fake.CreateCalls != 1 {
		t.Fatalf("restart replay=%#v err=%v creates=%d", replayed, err, fake.CreateCalls)
	}
	enrolled, err := restarted.EnrollInstance(ctx, connect.NewRequest(&instancev1.EnrollInstanceRequest{IdempotencyKey: "dm-enroll:release-op-1", AcquisitionIdempotencyKey: "dm-acquire:release-op-1", InstanceId: item.GetId()}))
	if err != nil || enrolled.Msg.GetReceipt().GetState() != instancev1.EnrollmentState_ENROLLMENT_STATE_READY || enrolled.Msg.GetInstance().GetBridgeMachineId() != "machine-1" {
		t.Fatalf("enrollment=%#v err=%v", enrolled, err)
	}
	if bridge.creates != 1 || bridge.starts != 1 {
		t.Fatalf("Bridge effects creates=%d starts=%d", bridge.creates, bridge.starts)
	}
	retry, err := restarted.EnrollInstance(ctx, connect.NewRequest(&instancev1.EnrollInstanceRequest{IdempotencyKey: "dm-enroll:release-op-1", AcquisitionIdempotencyKey: "dm-acquire:release-op-1", InstanceId: item.GetId()}))
	if err != nil || retry.Msg.GetReceipt().GetState() != instancev1.EnrollmentState_ENROLLMENT_STATE_READY || bridge.creates != 1 || bridge.starts != 1 {
		t.Fatalf("enrollment replay=%#v err=%v bridge=%d/%d", retry, err, bridge.creates, bridge.starts)
	}
}

// Restore into a separate file and sever every connection to the original.
// Only external systems (provider, credits and Bridge) survive the interruption.
func restoreManagedFixture(t *testing.T, original *service, db *sql.DB, fake *provider.Fake, bridge *managedBridgeFake) *service {
	t.Helper()
	restored := restoreCheckpoint(t, db)
	return newCloudService(t, restored, fake, "hetzner", bridge, original.provisioner.Meter.Credits.(*lifecycleCredits))
}

func restoreCheckpoint(t *testing.T, db *sql.DB) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "checkpoint.db")
	if _, err := db.Exec("VACUUM INTO ?", path); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.Close() })
	var result string
	if err := restored.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		t.Fatalf("checkpoint integrity %q: %v", result, err)
	}
	if _, err = restored.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	return restored
}

func TestManagedAcquireRefusesWrongAuthAndProfileBeforeProvider(t *testing.T) {
	s, fake, _, _ := managedFixture(t, false)
	_, err := s.AcquireInstance(context.Background(), connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: "dm-acquire:release-op-2", ProfileId: "web-console/staging", Region: "nbg1"}))
	if connect.CodeOf(err) != connect.CodePermissionDenied || fake.CreateCalls != 0 {
		t.Fatalf("unauthenticated acquire err=%v creates=%d", err, fake.CreateCalls)
	}
	wrongPrincipal := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Subject: "service:another-scenario", Audience: deploymentLifecycleAudience, Verified: true, Scopes: []string{deploymentLifecycleScope}})
	_, err = s.AcquireInstance(wrongPrincipal, connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: "dm-acquire:release-op-wrong-principal", ProfileId: "web-console/staging", Region: "nbg1"}))
	if connect.CodeOf(err) != connect.CodePermissionDenied || fake.CreateCalls != 0 {
		t.Fatalf("wrong principal acquire err=%v creates=%d", err, fake.CreateCalls)
	}
	_, err = s.AcquireInstance(managedContext(), connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: "dm-acquire:release-op-2", ProfileId: "other", Region: "nbg1"}))
	if err == nil || fake.CreateCalls != 0 {
		t.Fatalf("unapproved profile err=%v creates=%d", err, fake.CreateCalls)
	}
}

func TestManagedAcquirePersistsOverCapRefusalWithoutCreate(t *testing.T) {
	s, fake, _, _ := managedFixture(t, false)
	s.provisioner.Prices = overCapPrices{}
	ctx := managedContext()
	key := "dm-acquire:release-op-over-cap"
	_, err := s.AcquireInstance(ctx, connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: key, ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || fake.CreateCalls != 0 {
		t.Fatalf("refusal err=%v creates=%d", err, fake.CreateCalls)
	}
	stored, err := s.GetAcquireReceipt(ctx, connect.NewRequest(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: key}))
	if err != nil || stored.Msg.GetState() != "blocked" || stored.Msg.GetInstance() != nil || !strings.HasPrefix(stored.Msg.GetSpendReceipt().GetAdmissionDecision(), "refused") {
		t.Fatalf("stored refusal state=%q receipt=%#v err=%v", stored.Msg.GetState(), stored.Msg.GetSpendReceipt(), err)
	}
}

func TestManagedAcquisitionDigestConflictDoesNotCreateAgain(t *testing.T) {
	s, fake, _, _ := managedFixture(t, false)
	ctx := managedContext()
	key := "dm-acquire:release-op-digest"
	first, err := s.AcquireInstance(ctx, connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: key, ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AcquireInstance(ctx, connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: key, ProfileId: "web-console/staging", Region: "fsn1", LifetimeSeconds: 3600}))
	if connect.CodeOf(err) != connect.CodeAlreadyExists || fake.CreateCalls != 1 || first.Msg.GetInstance().GetId() == "" {
		t.Fatalf("digest conflict err=%v creates=%d", err, fake.CreateCalls)
	}
}

func TestManagedAcquireLostProviderResponseIsReadbackOnly(t *testing.T) {
	s, fake, db, bridge := managedFixture(t, true)
	ctx := managedContext()
	request := connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: "dm-acquire:release-op-3", ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600})
	if _, err := s.AcquireInstance(ctx, request); err == nil {
		t.Fatal("first call should expose lost provider response")
	}
	restarted := restoreManagedFixture(t, s, db, fake, bridge)
	if _, err := restarted.AcquireInstance(ctx, request); err != nil {
		t.Fatalf("same-key readback should recover: %v", err)
	}
	if fake.CreateCalls != 1 || bridge.creates != 0 || bridge.starts != 0 {
		t.Fatalf("creates=%d Bridge=%d/%d", fake.CreateCalls, bridge.creates, bridge.starts)
	}
}

func TestManagedEnrollmentLostBridgeStartResponseReattachesAfterRestart(t *testing.T) {
	s, fake, db, bridge := managedFixture(t, false)
	ctx := managedContext()
	acquired, err := s.AcquireInstance(ctx, connect.NewRequest(&instancev1.AcquireInstanceRequest{IdempotencyKey: "dm-acquire:release-op-4", ProfileId: "web-console/staging", Region: "nbg1", LifetimeSeconds: 3600}))
	if err != nil {
		t.Fatal(err)
	}
	bridge.loseStartResponse = true
	first, err := s.EnrollInstance(ctx, connect.NewRequest(&instancev1.EnrollInstanceRequest{IdempotencyKey: "dm-enroll:release-op-4", AcquisitionIdempotencyKey: "dm-acquire:release-op-4", InstanceId: acquired.Msg.GetInstance().GetId()}))
	if err != nil || first.Msg.GetReceipt().GetState() != instancev1.EnrollmentState_ENROLLMENT_STATE_AMBIGUOUS {
		t.Fatalf("lost reply receipt=%#v err=%v", first, err)
	}
	bridge.loseStartResponse = false
	restarted := restoreManagedFixture(t, s, db, fake, bridge)
	second, err := restarted.EnrollInstance(ctx, connect.NewRequest(&instancev1.EnrollInstanceRequest{IdempotencyKey: "dm-enroll:release-op-4", AcquisitionIdempotencyKey: "dm-acquire:release-op-4", InstanceId: acquired.Msg.GetInstance().GetId()}))
	if err != nil || second.Msg.GetReceipt().GetState() != instancev1.EnrollmentState_ENROLLMENT_STATE_READY || second.Msg.GetReceipt().GetBridgeOperationId() != "onboard-1" {
		t.Fatalf("reattached receipt=%#v err=%v", second, err)
	}
	if fake.CreateCalls != 1 || bridge.creates != 1 || bridge.starts != 1 {
		t.Fatalf("provider/Bridge effects repeated: provider=%d create=%d start=%d", fake.CreateCalls, bridge.creates, bridge.starts)
	}
}
