package instance

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	internalinstance "compute-manager/internal/instance"
	internalintent "compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/adoptedvps"
	"compute-manager/internal/provider/localqemu"
	"compute-manager/internal/provision"
	"compute-manager/internal/setup"
	internalstore "compute-manager/internal/store"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instancev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	effectgate "github.com/vrooli/vrooli/packages/provider-effect-gate"
	"golang.org/x/crypto/ssh"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"
)

func fixtureManagedPublicKey() string {
	public := make(ed25519.PublicKey, ed25519.PublicKeySize)
	for i := range public {
		public[i] = byte(i + 1)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

type lifecyclePrices struct{}

func (lifecyclePrices) LookupPrice(_ context.Context, p, r, s string, _ bool) (provider.PriceFact, error) {
	now := time.Now().UTC()
	return provider.PriceFact{Provider: p, OfferID: p + "-" + s, Region: r, Size: s, Currency: "USD", ServerMinor: 100, TaxBasis: "pre-tax", SourceURL: "https://fixture.invalid/prices", SourceVersion: "fixture", ObservedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}, nil
}

func fixtureInstanceLiveEffects(t *testing.T) *effectgate.Gate {
	t.Helper()
	gate, err := effectgate.New(effectgate.Config{Default: effectgate.Live})
	if err != nil {
		t.Fatal(err)
	}
	return gate
}

type lifecycleIntentStore struct {
	records map[string]internalintent.Record
}

func (s *lifecycleIntentStore) Create(_ context.Context, record internalintent.Record) (internalintent.Record, error) {
	if record.ID == "" {
		record.ID = record.IdempotencyKey
	}
	if record.State == "" {
		record.State = internalintent.StateOpen
	}
	s.records[record.IdempotencyKey] = record
	return record, nil
}

func (s *lifecycleIntentStore) GetByIDOrKey(_ context.Context, key string) (internalintent.Record, error) {
	record, ok := s.records[key]
	if !ok {
		return internalintent.Record{}, internalintent.ErrNotFound
	}
	return record, nil
}

func (s *lifecycleIntentStore) SaveOpen(_ context.Context, record internalintent.Record) error {
	current, ok := s.records[record.IdempotencyKey]
	if !ok || current.State != internalintent.StateOpen || record.State != internalintent.StateOpen {
		return internalintent.ErrInvalidTransition
	}
	s.records[record.IdempotencyKey] = record
	return nil
}

func (s *lifecycleIntentStore) Transition(_ context.Context, from internalintent.State, record internalintent.Record) error {
	current, ok := s.records[record.IdempotencyKey]
	if !ok || current.State != from || !internalintent.CanTransition(from, record.State) {
		return internalintent.ErrInvalidTransition
	}
	s.records[record.IdempotencyKey] = record
	return nil
}

type lifecycleCredits struct{ reserved, finalized bool }

func (c *lifecycleCredits) ReserveCredits(context.Context, string, string, float64, time.Duration) (meter.Reservation, error) {
	c.reserved = true
	return meter.Reservation{ID: "reservation-1"}, nil
}
func (*lifecycleCredits) ReleaseReservation(context.Context, string) error { return nil }
func (c *lifecycleCredits) FinalizeReservation(context.Context, string, float64) error {
	c.finalized = true
	return nil
}

func TestRequestToDestroyPersistsLifecycleAndSettlesReservation(t *testing.T) { // [REQ:COMPUTEM-P0-001] [REQ:COMPUTEM-P0-006]
	fakeProvider := &provider.Fake{}
	credits := &lifecycleCredits{}
	intentStore := &lifecycleIntentStore{records: map[string]internalintent.Record{}}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(internalstore.Schema()); err != nil {
		t.Fatal(err)
	}
	provisioner := &provision.Service{
		Intents:  internalintent.Service{Store: intentStore, Provider: fakeProvider},
		Meter:    meter.Service{Credits: credits},
		Prices:   lifecyclePrices{},
		MoneyCap: provision.MoneyCap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"},
		Effects:  fixtureInstanceLiveEffects(t),
		Provider: fakeProvider,
		Window:   time.Hour,
		DB:       db,
	}
	now := time.Date(2026, 9, 4, 3, 0, 0, 0, time.UTC)
	service := &service{provider: fakeProvider, providers: provider.NewRegistry(fakeProvider), now: func() time.Time { return now }, items: map[string]*instancev1.Instance{}, reservationIDs: map[string]string{}, provisioner: provisioner, repo: &internalinstance.Repository{DB: db}, deploymentLifecycleAuth: lifecycleTestAuth{}}
	created, err := service.RequestInstance(context.Background(), connect.NewRequest(&instancev1.RequestInstanceRequest{IdempotencyKey: "lifecycle-1", RequestedBy: "tenant-1", Region: "fsn1", Size: "small", LifetimeSeconds: 3600}))
	if err != nil {
		t.Fatal(err)
	}
	if created.Msg.GetInstance().GetState() != instancev1.InstanceState_INSTANCE_STATE_RUNNING || !credits.reserved || fakeProvider.CreateCalls != 1 {
		t.Fatalf("created=%#v reserved=%t create_calls=%d", created.Msg.GetInstance(), credits.reserved, fakeProvider.CreateCalls)
	}
	renewalReq := &instancev1.RequestRenewalRequest{IdempotencyKey: "renewal-lifecycle-001", InstanceId: created.Msg.GetInstance().GetId(), RequestedUntil: timestamppb.New(created.Msg.GetInstance().GetExpiresAt().AsTime().Add(time.Hour))}
	renewed, err := service.RequestRenewal(managedContext(), connect.NewRequest(renewalReq))
	if err != nil || renewed.Msg.GetReceipt().GetState() != instancev1.RenewalState_RENEWAL_STATE_REFUSED || fakeProvider.CreateCalls != 1 || fakeProvider.DestroyCalls != 0 {
		t.Fatalf("renewal=%v err=%v provider create/destroy=%d/%d", renewed, err, fakeProvider.CreateCalls, fakeProvider.DestroyCalls)
	}
	replayRenewal, err := service.RequestRenewal(managedContext(), connect.NewRequest(renewalReq))
	if err != nil || replayRenewal.Msg.GetReceipt().GetIdempotencyKey() != "renewal-lifecycle-001" || replayRenewal.Msg.GetReceipt().GetState() != instancev1.RenewalState_RENEWAL_STATE_REFUSED {
		t.Fatalf("renewal replay=%v err=%v", replayRenewal, err)
	}
	if _, err := service.GetRenewalReceipt(managedContext(), connect.NewRequest(&instancev1.GetRenewalReceiptRequest{IdempotencyKey: "renewal-lifecycle-001"})); err != nil {
		t.Fatalf("exact renewal receipt readback: %v", err)
	}
	changedRenewal := *renewalReq
	changedRenewal.RequestedUntil = timestamppb.New(renewalReq.GetRequestedUntil().AsTime().Add(time.Hour))
	if _, err := service.RequestRenewal(managedContext(), connect.NewRequest(&changedRenewal)); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("renewal key rebind error=%v", err)
	}
	destroyed, err := service.DestroyInstance(managedContext(), connect.NewRequest(&instancev1.DestroyInstanceRequest{Id: created.Msg.GetInstance().GetId(), IdempotencyKey: "release-lifecycle-001"}))
	if err != nil {
		t.Fatal(err)
	}
	if destroyed.Msg.GetInstance().GetState() != instancev1.InstanceState_INSTANCE_STATE_DESTROYED || destroyed.Msg.GetReceipt().GetState() != instancev1.ReleaseState_RELEASE_STATE_RELEASED || fakeProvider.DestroyCalls != 1 || !credits.finalized {
		t.Fatalf("destroyed=%#v destroy_calls=%d finalized=%t", destroyed.Msg.GetInstance(), fakeProvider.DestroyCalls, credits.finalized)
	}
	replay, err := service.DestroyInstance(managedContext(), connect.NewRequest(&instancev1.DestroyInstanceRequest{Id: created.Msg.GetInstance().GetId(), IdempotencyKey: "release-lifecycle-001"}))
	if err != nil || replay.Msg.GetReceipt().GetState() != instancev1.ReleaseState_RELEASE_STATE_RELEASED || fakeProvider.DestroyCalls != 1 {
		t.Fatalf("release replay=%v err=%v destroy calls=%d", replay, err, fakeProvider.DestroyCalls)
	}
	wrong := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Subject: "service:wrong", Audience: deploymentLifecycleAudience, Verified: true, Scopes: []string{deploymentLifecycleScope}})
	if _, err := service.GetDestroyReceipt(wrong, connect.NewRequest(&instancev1.GetDestroyReceiptRequest{IdempotencyKey: "release-lifecycle-001"})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong principal receipt read error=%v", err)
	}
}

func TestRequestWithoutAdmissionNeverCallsProvider(t *testing.T) {
	fakeProvider := &provider.Fake{}
	s := &service{provider: fakeProvider, providers: provider.NewRegistry(fakeProvider), now: time.Now, items: map[string]*instancev1.Instance{}}
	_, err := s.RequestInstance(context.Background(), connect.NewRequest(&instancev1.RequestInstanceRequest{IdempotencyKey: "no-admission", RequestedBy: "tenant", Region: "nbg1", Size: "cx23"}))
	if err == nil || fakeProvider.CreateCalls != 0 {
		t.Fatalf("err=%v provider create calls=%d", err, fakeProvider.CreateCalls)
	}
}

type retryBridgeFake struct{ creates, starts int }

type adoptedReleaseBridgeFake struct {
	retryBridgeFake
	archived []string
}

func (f *retryBridgeFake) CreateMachine(context.Context, string) (string, error) {
	f.creates++
	return "machine-1", nil
}

func TestAdoptInstanceUsesDeclaredAdmissionAndWaitsForSecureCredentialStep(t *testing.T) { // [REQ:COMPUTEM-P1-001] [REQ:COMPUTEM-P0-005]
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(internalstore.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(setup.Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 3, 1, 0, 0, 0, time.UTC)
	selected := &adoptedvps.Adapter{Now: func() time.Time { return now }}
	catalog := setup.Catalog{Repo: setup.NewRepository(db), Now: func() time.Time { return now }}
	credits := &lifecycleCredits{}
	provisioner := &provision.Service{
		Intents: internalintent.Service{Store: internalintent.SQLStore{DB: db}, Provider: selected, Now: func() time.Time { return now }},
		Meter:   meter.Service{Credits: credits}, Prices: catalog,
		MoneyCap: provision.MoneyCap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"},
		Provider: selected, Providers: provider.NewRegistry(selected), Effects: fixtureInstanceLiveEffects(t), Window: time.Hour, DB: db, Now: func() time.Time { return now },
	}
	s := &service{provider: selected, providers: provider.NewRegistry(selected), now: func() time.Time { return now }, items: map[string]*instancev1.Instance{}, reservationIDs: map[string]string{}, repo: &internalinstance.Repository{DB: db}, provisioner: provisioner, onboardingURL: func(context.Context) (string, error) { return "https://onboarding.example", nil }}
	_, err = s.AdoptInstance(context.Background(), connect.NewRequest(&instancev1.AdoptInstanceRequest{IdempotencyKey: "unauthenticated", Host: "198.51.100.8", User: "root", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("adoption without verified human = %v, want permission denied", err)
	}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator-1", Verified: true})
	response, err := s.AdoptInstance(ctx, connect.NewRequest(&instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-one", Host: "198.51.100.7", User: "root", DisplayName: "staging", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}))
	if err != nil {
		t.Fatal(err)
	}
	item := response.Msg.GetInstance()
	credentialRef, parseErr := url.Parse(item.GetCredentialStepRef())
	if item.GetProvider() != adoptedvps.Name || item.GetAddress() != "198.51.100.7" || item.GetTenant() != "operator-1" || item.GetState() != instancev1.InstanceState_INSTANCE_STATE_REQUESTED || item.GetAdoptionState() != "awaiting_secret" || item.GetAdoptionEvidenceVerified() || parseErr != nil || credentialRef.Query().Get("target") != "local" || credentialRef.Query().Get("adoption_id") != item.GetId() || item.GetSpendIdempotencyKey() != "adopt-one" {
		t.Fatalf("adopted instance = %#v", response.Msg.GetInstance())
	}
	if response.Msg.GetSpendReceipt() == nil || response.Msg.GetSpendReceipt().GetAdmissionDecision() != "approved" || response.Msg.GetSpendReceipt().GetTotalMinorPerMonth() != 599 || response.Msg.GetSpendReceipt().GetSourceUrl() == "" || response.Msg.GetSpendReceipt().GetSourceVersion() == "" {
		t.Fatalf("adopted quote receipt = %#v", response.Msg.GetSpendReceipt())
	}
	if !credits.reserved {
		t.Fatal("shared admission did not reserve the operation after quote approval")
	}
	persisted, err := s.GetInstance(context.Background(), connect.NewRequest(&instancev1.GetInstanceRequest{Id: item.GetId()}))
	if err != nil || persisted.Msg.GetInstance().GetAdoptionState() != "awaiting_secret" || persisted.Msg.GetInstance().GetDisplayName() != "staging" {
		t.Fatalf("persisted adoption = %#v err=%v", persisted, err)
	}
	var leaked string
	if err := db.QueryRow(`SELECT COALESCE(spec_json,'') FROM instance_intents WHERE idempotency_key=?`, "adopt-one").Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(leaked, "password") || strings.Contains(leaked, "secret") {
		t.Fatalf("adoption intent should contain only non-secret facts: %s", leaked)
	}
	var persistedSpec string
	if err := db.QueryRow(`SELECT spec_json FROM instance_intents WHERE idempotency_key=?`, "adopt-one").Scan(&persistedSpec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(persistedSpec, `"host":"198.51.100.7"`) || !strings.Contains(persistedSpec, `"user":"root"`) || !strings.Contains(persistedSpec, `"display_name":"staging"`) {
		t.Fatalf("intent did not persist exact non-secret target binding: %s", persistedSpec)
	}

	// Simulate process restart/lost response: a fresh handler has no in-memory
	// instance map and must replay from the existing intent, instance and quote.
	restarted := &service{provider: selected, providers: provider.NewRegistry(selected), now: func() time.Time { return now }, items: map[string]*instancev1.Instance{}, reservationIDs: map[string]string{}, repo: &internalinstance.Repository{DB: db}, provisioner: provisioner, onboardingURL: s.onboardingURL}
	replay, err := restarted.AdoptInstance(ctx, connect.NewRequest(&instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-one", Host: "198.51.100.7", User: "root", DisplayName: "staging", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}))
	if err != nil {
		t.Fatalf("exact adoption replay after restart: %v", err)
	}
	if replay.Msg.GetInstance().GetId() != item.GetId() || replay.Msg.GetInstance().GetTenant() != "operator-1" || replay.Msg.GetInstance().GetAddress() != item.GetAddress() || replay.Msg.GetInstance().GetSshUser() != item.GetSshUser() || replay.Msg.GetSpendReceipt().GetInstanceId() != item.GetId() || replay.Msg.GetSpendReceipt().GetTotalMinorPerMonth() != 599 {
		t.Fatalf("replay changed persisted identity/receipt: instance=%#v receipt=%#v", replay.Msg.GetInstance(), replay.Msg.GetSpendReceipt())
	}
	for _, changed := range []struct {
		name string
		req  *instancev1.AdoptInstanceRequest
		ctx  context.Context
	}{
		{name: "host", req: &instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-one", Host: "198.51.100.99", User: "root", DisplayName: "staging", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}, ctx: ctx},
		{name: "user", req: &instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-one", Host: "198.51.100.7", User: "deploy", DisplayName: "staging", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}, ctx: ctx},
		{name: "display name", req: &instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-one", Host: "198.51.100.7", User: "root", DisplayName: "other", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}, ctx: ctx},
		{name: "cost", req: &instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-one", Host: "198.51.100.7", User: "root", DisplayName: "staging", MonthlyCostMinor: 600, Currency: "USD", TaxBasis: "pre-tax"}, ctx: ctx},
		{name: "owner", req: &instancev1.AdoptInstanceRequest{IdempotencyKey: "adopt-one", Host: "198.51.100.7", User: "root", DisplayName: "staging", MonthlyCostMinor: 599, Currency: "USD", TaxBasis: "pre-tax"}, ctx: identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator-2", Verified: true})},
	} {
		t.Run(changed.name, func(t *testing.T) {
			if _, err := restarted.AdoptInstance(changed.ctx, connect.NewRequest(changed.req)); connect.CodeOf(err) != connect.CodeAlreadyExists {
				t.Fatalf("rebound adoption key returned %v, want AlreadyExists", err)
			}
		})
	}
}

func (f *retryBridgeFake) StartOnboarding(context.Context, string, string, string) (string, error) {
	f.starts++
	return "op-1", nil
}

func (f *adoptedReleaseBridgeFake) ArchiveMachine(_ context.Context, id string) error {
	f.archived = append(f.archived, id)
	return nil
}

func TestDestroyAdoptedVPSArchivesBridgeAttachmentWithoutProviderDestroy(t *testing.T) {
	selected := &adoptedvps.Adapter{}
	bridge := &adoptedReleaseBridgeFake{}
	now := time.Date(2026, 11, 23, 18, 0, 0, 0, time.UTC)
	item := &instancev1.Instance{Id: "adopted-vps:instance-1", Provider: adoptedvps.Name, ProviderInstanceId: "adopted-vps:instance-1", State: instancev1.InstanceState_INSTANCE_STATE_REQUESTED, Address: "vps.example.net", BridgeMachineId: "bridge-machine-1", AdoptionState: "ready", CredentialStepRef: "compute-manager/adopt-vps-first-touch", AdoptionEvidenceVerified: true, CreatedAt: timestamppb.New(now)}
	db, err := sql.Open("sqlite", "file:adopt-release-"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(internalstore.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := &internalinstance.Repository{DB: db}
	if err := repo.Save(context.Background(), internalinstance.Record{ID: item.GetId(), Provider: item.GetProvider(), ProviderInstanceID: item.GetProviderInstanceId(), State: "requested", Address: item.GetAddress(), BridgeMachineID: item.GetBridgeMachineId(), Tenant: "owner", DisplayName: "adopted", AdoptionState: "ready", CredentialStepRef: item.GetCredentialStepRef(), AdoptionEvidenceVerified: true, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	s := &service{provider: selected, providers: provider.NewRegistry(selected), now: func() time.Time { return now }, items: map[string]*instancev1.Instance{item.GetId(): item}, reservationIDs: map[string]string{}, enroller: bridge, repo: repo, deploymentLifecycleAuth: lifecycleTestAuth{}}
	response, err := s.DestroyInstance(managedContext(), connect.NewRequest(&instancev1.DestroyInstanceRequest{Id: item.GetId(), IdempotencyKey: "release-adopted-001"}))
	if err != nil {
		t.Fatal(err)
	}
	if response.Msg.GetInstance().GetState() != instancev1.InstanceState_INSTANCE_STATE_DESTROYED || response.Msg.GetInstance().GetAdoptionState() != "released" || response.Msg.GetInstance().GetCredentialStepRef() != "" || response.Msg.GetInstance().GetAdoptionEvidenceVerified() {
		t.Fatalf("released adopted instance = %#v", response.Msg.GetInstance())
	}
	if len(bridge.archived) != 1 || bridge.archived[0] != "bridge-machine-1" {
		t.Fatalf("Bridge archive calls = %#v", bridge.archived)
	}
}

func TestReleaseRestartAfterLostProviderReplyIsAmbiguousWithoutReplay(t *testing.T) {
	db, err := sql.Open("sqlite", "file:release-restart-"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(internalstore.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := &internalinstance.Repository{DB: db}
	now := time.Now().UTC()
	item := internalinstance.Record{ID: "cm-1", Provider: "fake", ProviderInstanceID: "fake-1", State: "running", Tenant: "owner-1", CreatedAt: now, ReservationID: ""}
	if err := repo.Save(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	fake := &provider.Fake{Instances: map[string]provider.Instance{}}
	// Model provider success followed by a lost API response: the exact target
	// is already gone while the durable operation remains pending.
	fake.DestroyCalls = 1
	_, created, err := repo.BeginRelease(context.Background(), internalinstance.Release{Key: "release-restart-001", Owner: "owner-1", InstanceID: "cm-1", Provider: "fake", ProviderInstanceID: "fake-1", Action: "release", State: "pending", CreatedAt: now})
	if err != nil || !created {
		t.Fatalf("begin release created=%t err=%v", created, err)
	}
	s := &service{provider: fake, providers: provider.NewRegistry(fake), now: time.Now, items: map[string]*instancev1.Instance{}, repo: repo, deploymentLifecycleAuth: lifecycleTestAuth{}}
	response, err := s.DestroyInstance(managedContext(), connect.NewRequest(&instancev1.DestroyInstanceRequest{Id: "cm-1", IdempotencyKey: "release-restart-001"}))
	if err != nil || response.Msg.GetReceipt().GetState() != instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS || fake.DestroyCalls != 1 {
		t.Fatalf("response=%v err=%v destroy calls=%d", response, err, fake.DestroyCalls)
	}
	_, _, err = repo.BeginRelease(context.Background(), internalinstance.Release{Key: "release-restart-001", Owner: "owner-2", InstanceID: "cm-1", Provider: "fake", ProviderInstanceID: "fake-1", Action: "release", State: "pending", CreatedAt: now})
	if err == nil || fake.DestroyCalls != 1 {
		t.Fatalf("rebound key accepted err=%v destroy calls=%d", err, fake.DestroyCalls)
	}
}

func TestRetryPendingEnrollmentsStartsQueuedWorkWithoutChangingInstanceState(t *testing.T) { // [REQ:COMPUTEM-P0-005]
	db, err := sql.Open("sqlite", "file:retry?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE enrollment_queue (id TEXT PRIMARY KEY,instance_id TEXT,host TEXT,user_name TEXT,machine_id TEXT,state TEXT,last_error TEXT,attempts INTEGER,created_at TEXT,updated_at TEXT); INSERT INTO enrollment_queue VALUES ('q1','i1','198.51.100.1','root','','pending','offline',0,'','2026-09-03T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	fake := &retryBridgeFake{}
	if err := RetryPendingEnrollments(context.Background(), db, fake, func() time.Time { return time.Date(2026, 9, 3, 1, 0, 0, 0, time.UTC) }); err != nil {
		t.Fatal(err)
	}
	if fake.creates != 1 || fake.starts != 1 {
		t.Fatalf("bridge calls = %d/%d, want 1/1", fake.creates, fake.starts)
	}
	var state, machine string
	if err := db.QueryRow(`SELECT state,machine_id FROM enrollment_queue WHERE id='q1'`).Scan(&state, &machine); err != nil {
		t.Fatal(err)
	}
	if state != "started" || machine != "machine-1" {
		t.Fatalf("queue = %s/%s, want started/machine-1", state, machine)
	}
}

func TestExtendInstanceReloadsAfterRestartWithoutUnlockPanic(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	db, err := sql.Open("sqlite", "file:extend-reload?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE instances (id TEXT PRIMARY KEY,provider TEXT,provider_instance_id TEXT,state TEXT,region TEXT,size TEXT,image TEXT,address TEXT,ssh_user TEXT NOT NULL DEFAULT '',ssh_port INTEGER NOT NULL DEFAULT 0,bridge_machine_id TEXT,tenant TEXT,reservation_id TEXT,spend_idempotency_key TEXT NOT NULL DEFAULT '',expires_at TEXT,created_at TEXT,running_at TEXT,destroyed_at TEXT); CREATE TABLE adopted_vps_instances(instance_id TEXT PRIMARY KEY,display_name TEXT,adoption_state TEXT,credential_step_ref TEXT,evidence_verified BOOLEAN,spend_idempotency_key TEXT,updated_at TEXT); CREATE TABLE adopted_vps_first_touch(instance_id TEXT PRIMARY KEY,idempotency_key TEXT,bridge_onboarding_op_id TEXT,evidence_status TEXT,evidence_observed_at TEXT,updated_at TEXT); INSERT INTO instances(id,provider,provider_instance_id,state,region,size,image,address,bridge_machine_id,tenant,reservation_id,expires_at,created_at,running_at,destroyed_at) VALUES ('i1','fake','fake-1','running','r','s','i','198.51.100.1','','tenant','res-1','2026-09-04T02:00:00Z','2026-09-04T00:00:00Z','2026-09-04T00:00:00Z','')`)
	if err != nil {
		t.Fatal(err)
	}
	s := &service{
		provider:       &provider.Fake{},
		providers:      provider.NewRegistry(&provider.Fake{}),
		now:            func() time.Time { return time.Date(2026, 9, 4, 1, 0, 0, 0, time.UTC) },
		items:          map[string]*instancev1.Instance{},
		reservationIDs: map[string]string{},
		repo:           &internalinstance.Repository{DB: db},
	}
	_, err = s.ExtendInstance(context.Background(), connect.NewRequest(&instancev1.ExtendInstanceRequest{Id: "i1"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid extension error = %v, want invalid argument", err)
	}
	until := timestamppb.New(time.Date(2026, 9, 4, 3, 0, 0, 0, time.UTC))
	_, err = s.ExtendInstance(context.Background(), connect.NewRequest(&instancev1.ExtendInstanceRequest{Id: "i1", Until: until}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("extension error = %v, want unsupported failed precondition", err)
	}
	var stored string
	if err := db.QueryRow(`SELECT expires_at FROM instances WHERE id='i1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "2026-09-04T02:00:00Z" {
		t.Fatalf("stored expiry = %q", stored)
	}
}

func TestExtendInstanceRefusesWhenTenantCeilingWouldBeExceeded(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	db, err := sql.Open("sqlite", "file:extend-ceiling?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE instances (id TEXT PRIMARY KEY,provider TEXT,provider_instance_id TEXT,state TEXT,region TEXT,size TEXT,image TEXT,address TEXT,ssh_user TEXT NOT NULL DEFAULT '',ssh_port INTEGER NOT NULL DEFAULT 0,bridge_machine_id TEXT,tenant TEXT,reservation_id TEXT,spend_idempotency_key TEXT NOT NULL DEFAULT '',expires_at TEXT,created_at TEXT,running_at TEXT,destroyed_at TEXT);
CREATE TABLE adopted_vps_instances(instance_id TEXT PRIMARY KEY,display_name TEXT,adoption_state TEXT,credential_step_ref TEXT,evidence_verified BOOLEAN,spend_idempotency_key TEXT,updated_at TEXT);
CREATE TABLE adopted_vps_first_touch(instance_id TEXT PRIMARY KEY,idempotency_key TEXT,bridge_onboarding_op_id TEXT,evidence_status TEXT,evidence_observed_at TEXT,updated_at TEXT);
CREATE TABLE instance_intents (id TEXT PRIMARY KEY,requested_by TEXT);
CREATE TABLE reservations (id TEXT PRIMARY KEY,instance_id TEXT,intent_id TEXT,state TEXT,quantity INTEGER);
INSERT INTO instances(id,provider,provider_instance_id,state,region,size,image,address,bridge_machine_id,tenant,reservation_id,expires_at,created_at,running_at,destroyed_at) VALUES ('i1','fake','fake-1','running','r','s','i','198.51.100.1','','tenant','res-1','2026-09-04T02:00:00Z','2026-09-04T00:00:00Z','2026-09-04T00:00:00Z','');
INSERT INTO instance_intents VALUES ('intent-1','tenant');
INSERT INTO reservations VALUES ('res-1','i1','intent-1','held',60)`)
	if err != nil {
		t.Fatal(err)
	}
	service := &service{
		provider:       &provider.Fake{},
		providers:      provider.NewRegistry(&provider.Fake{}),
		now:            func() time.Time { return time.Date(2026, 9, 4, 1, 0, 0, 0, time.UTC) },
		items:          map[string]*instancev1.Instance{},
		reservationIDs: map[string]string{},
		repo:           &internalinstance.Repository{DB: db},
		provisioner:    &provision.Service{Meter: meter.Service{DB: db, TenantCeilingMinutes: 90}},
	}
	until := timestamppb.New(time.Date(2026, 9, 4, 3, 0, 0, 0, time.UTC))
	_, err = service.ExtendInstance(context.Background(), connect.NewRequest(&instancev1.ExtendInstanceRequest{Id: "i1", Until: until}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("extension error = %v, want failed precondition", err)
	}
	var stored string
	if err := db.QueryRow(`SELECT expires_at FROM instances WHERE id='i1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "2026-09-04T02:00:00Z" {
		t.Fatalf("expiry changed after refusal: %q", stored)
	}
}

type testDataRoots struct{ data string }

func (r testDataRoots) Pick(context.Context, storage.Class) (string, error) { return r.data, nil }
func (testDataRoots) RecordWrite(context.Context)                           {}

type refusingQEMUAdmission struct {
	db            *sql.DB
	calls         int
	quoteObserved bool
}

func (a *refusingQEMUAdmission) Acquire(context.Context, localqemu.AdmissionRequest) (*localqemu.QEMULease, error) {
	a.calls++
	if a.db != nil {
		var count int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM spend_quotes q JOIN spend_admissions a USING(idempotency_key) WHERE q.state='approved' AND a.decision='approved'`).Scan(&count); err != nil {
			return nil, err
		}
		a.quoteObserved = count == 1
		if !a.quoteObserved {
			return nil, errors.New("capacity boundary reached before the durable quote and approval")
		}
	}
	return nil, errors.New("fixture capacity broker refused before QEMU effect")
}
func (*refusingQEMUAdmission) Reattach(context.Context, localqemu.CapacityReceipt) (*localqemu.QEMULease, error) {
	return nil, errors.New("not used")
}
func (*refusingQEMUAdmission) FindOrphan(context.Context, string, string) (localqemu.CapacityReceipt, bool, error) {
	return localqemu.CapacityReceipt{}, false, nil
}
func (*refusingQEMUAdmission) Reconcile(context.Context, localqemu.CapacityReceipt) error { return nil }
func (*refusingQEMUAdmission) ReleaseResources(context.Context, localqemu.CapacityReceipt) error {
	return nil
}

// This generated-Connect request traverses durable spend admission and reaches
// the manager-owned capacity gate, which refuses before qemu-img or a QEMU
// process can start. S2C's generated client emits this same RPC payload.
func TestGeneratedRequestInstanceReachesCapacityGateAndRefusesBeforeQEMU(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(internalstore.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(setup.Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	credits := &lifecycleCredits{}
	catalog := setup.Catalog{Repo: setup.NewRepository(db), Now: func() time.Time { return now }}
	if _, err := catalog.RecordLocalQEMUOffer(context.Background(), "headless-linux"); err != nil {
		t.Fatal(err)
	}
	gate := &refusingQEMUAdmission{db: db}
	imageCreates, processStarts := 0, 0
	managerProvider := &localqemu.Adapter{
		Roots: testDataRoots{data: filepath.Join(t.TempDir(), "manager-data")},
		Now:   func() time.Time { return now }, Admission: gate, RequireCapacity: true,
		QEMU: localqemu.LocalQEMUProvider{
			MeasureImage: func(string) (int64, error) { return 1 << 30, nil },
			RunImage:     func(...string) error { imageCreates++; return nil },
			StartProcess: func(string, []string, string) (int, error) { processStarts++; return 1234, nil },
		},
	}
	if err := managerProvider.RecoverCapacity(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = managerProvider.CloseCapacity() })
	provisioner := &provision.Service{
		Intents: internalintent.Service{Store: internalintent.SQLStore{DB: db}, Provider: managerProvider, Now: func() time.Time { return now }},
		Meter:   meter.Service{Credits: credits}, Prices: catalog,
		MoneyCap: provision.MoneyCap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"},
		Provider: managerProvider, Window: time.Hour, DB: db, Now: func() time.Time { return now },
	}
	provisioner.Effects, err = effectgate.New(effectgate.Config{Modes: map[string]effectgate.Mode{"local-qemu": effectgate.Live}})
	if err != nil {
		t.Fatal(err)
	}
	module, err := NewModuleWithRuntimeProviders(provider.NewRegistry(managerProvider), func() time.Time { return now }, nil, provisioner, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	module.Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := instancev1connect.NewInstanceServiceClient(server.Client(), server.URL)
	_, privateErr := client.RequestInstance(context.Background(), connect.NewRequest(&instancev1.RequestInstanceRequest{
		IdempotencyKey: "scenario-to-cloud:qemu:fixture-private:target-a", Provider: "local-qemu",
		RequestedBy: "scenario-to-cloud:qemu-certification", Region: "local", Size: "headless-linux",
		Image: "/fixture/ubuntu-24.04-server-cloudimg-amd64.img", LifetimeSeconds: 3600,
		Memory: "2048", Cpus: 2, SshUser: "runner", Profile: "headless-linux",
		SshAuthorizedKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nfixture-private-material\n-----END OPENSSH PRIVATE KEY-----",
	}))
	if connect.CodeOf(privateErr) != connect.CodeInvalidArgument || gate.calls != 0 {
		t.Fatalf("private-key request err=%v capacity gate calls=%d; key must be refused before durable intent or host admission", privateErr, gate.calls)
	}
	_, err = client.RequestInstance(context.Background(), connect.NewRequest(&instancev1.RequestInstanceRequest{
		IdempotencyKey: "scenario-to-cloud:qemu:fixture-run:target-a", Provider: "local-qemu",
		RequestedBy: "scenario-to-cloud:qemu-certification", Region: "local", Size: "headless-linux",
		Image: "/fixture/ubuntu-24.04-server-cloudimg-amd64.img", LifetimeSeconds: 3600,
		Memory: "2048", Cpus: 2, SshUser: "runner", Profile: "headless-linux",
		SshAuthorizedKey: fixtureManagedPublicKey(),
	}))
	if err == nil || gate.calls != 1 || !gate.quoteObserved {
		t.Fatalf("RequestInstance err=%v capacity gate calls=%d; expected capacity refusal", err, gate.calls)
	}
	if imageCreates != 0 || processStarts != 0 {
		t.Fatalf("QEMU effects after capacity refusal: qemu-img creates=%d process starts=%d", imageCreates, processStarts)
	}
	if !credits.reserved {
		t.Fatal("request did not traverse durable quote/admission before reaching capacity gate")
	}
}
