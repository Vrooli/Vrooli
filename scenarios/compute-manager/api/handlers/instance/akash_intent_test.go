package instance

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	internalinstance "compute-manager/internal/instance"
	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/akash"
	akashclient "compute-manager/internal/provider/akash/client"
	"compute-manager/internal/provision"
	"compute-manager/internal/setup"
	internalstore "compute-manager/internal/store"
	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	effectgate "github.com/vrooli/vrooli/packages/provider-effect-gate"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

type akashNoEffectClient struct{ creates, gets, lists, releases int }

func (c *akashNoEffectClient) CreateLease(context.Context, akashclient.CreateRequest) (akashclient.Lease, error) {
	c.creates++
	return akashclient.Lease{}, nil
}
func (c *akashNoEffectClient) GetLease(context.Context, akashclient.LeaseReference) (akashclient.Lease, error) {
	c.gets++
	return akashclient.Lease{}, akashclient.ErrLeaseNotFound
}
func (c *akashNoEffectClient) ListLeases(context.Context) ([]akashclient.Lease, error) {
	c.lists++
	return nil, nil
}
func (c *akashNoEffectClient) ReleaseLease(context.Context, akashclient.LeaseReference) error {
	c.releases++
	return nil
}

func TestAkashSelectedBidIntentIsDurableAndRefusesUnpricedReplay(t *testing.T) {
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
	now := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	client := &akashNoEffectClient{}
	gate, err := effectgate.New(effectgate.Config{Default: effectgate.Stub})
	if err != nil {
		t.Fatal(err)
	}
	selected := &akash.Adapter{Config: akash.Config{Network: akashclient.NetworkSandbox2, ChainID: "sandbox-2-fixture", Endpoint: "https://rest.fixture.invalid", ProviderAddress: "akash1manager", WalletCredentialRef: akash.TestnetWalletCredentialRef}, Gate: gate, SandboxClient: client, Now: func() time.Time { return now }}
	registry := provider.NewRegistry(selected)
	intents := intent.Service{Store: intent.SQLStore{DB: db}, Provider: selected, Providers: registry, Now: func() time.Time { return now }}
	provisioner := &provision.Service{Intents: intents, Meter: meter.Service{Credits: &lifecycleCredits{}}, Prices: setup.Catalog{Repo: setup.NewRepository(db), Now: func() time.Time { return now }}, MoneyCap: provision.MoneyCap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"}, Effects: gate, Provider: selected, Providers: registry, Window: time.Hour, DB: db, Now: func() time.Time { return now }}
	s := &service{provider: selected, providers: registry, now: func() time.Time { return now }, items: map[string]*instancev1.Instance{}, reservationIDs: map[string]string{}, repo: &internalinstance.Repository{DB: db}, provisioner: provisioner}
	request := &instancev1.RequestInstanceRequest{IdempotencyKey: "akash-selected-bid-001", Provider: akash.Name, Region: akashclient.NetworkSandbox2, Size: "lease", Image: "fixture-deployment-sdl", LifetimeSeconds: 3600, RequestedBy: "operator-1", AkashDseq: "42", AkashGseq: 2, AkashOseq: 1, AkashBidProvider: "akash1bidprovider", AkashRateAmount: "0.025", AkashRateDenom: "uakt"}
	_, firstErr := s.RequestInstance(directOwnerContext("operator-1"), connect.NewRequest(request))
	if connect.CodeOf(firstErr) != connect.CodeFailedPrecondition || !strings.Contains(firstErr.Error(), "price fact unavailable") {
		t.Fatalf("unpriced Akash request error=%v, want durable pricing refusal", firstErr)
	}
	record, err := intents.Store.GetByIDOrKey(context.Background(), request.GetIdempotencyKey())
	if err != nil || record.State != intent.StateRefused {
		t.Fatalf("persisted Akash intent=%+v err=%v, want refused", record, err)
	}
	facts, ok := record.Spec["akash_lease"].(map[string]any)
	if !ok || facts["dseq"] != "42" || facts["gseq"] != "2" || facts["oseq"] != "1" || facts["provider"] != "akash1bidprovider" || facts["rate_amount"] != "0.025" || facts["rate_denom"] != "uakt" || facts["lifetime_seconds"] != "3600" {
		t.Fatalf("durable intent lost exact selected bid facts: %#v", record.Spec)
	}
	if client.creates != 0 || client.gets != 0 || client.lists != 0 || client.releases != 0 {
		t.Fatalf("stub or missing-price path reached Akash client: %+v", client)
	}
	if _, replayErr := s.RequestInstance(directOwnerContext("operator-1"), connect.NewRequest(request)); connect.CodeOf(replayErr) != connect.CodeFailedPrecondition || !strings.Contains(replayErr.Error(), "durably refused") {
		t.Fatalf("exact refused replay error=%v, want the same durable refusal", replayErr)
	}
	changed := proto.CloneOf(request)
	changed.AkashDseq = "43"
	if _, reboundErr := s.RequestInstance(directOwnerContext("operator-1"), connect.NewRequest(changed)); connect.CodeOf(reboundErr) != connect.CodeAlreadyExists {
		t.Fatalf("changed selected bid under same key error=%v, want AlreadyExists", reboundErr)
	}
	changedRate := proto.CloneOf(request)
	changedRate.AkashRateAmount = "0.026"
	if _, reboundErr := s.RequestInstance(directOwnerContext("operator-1"), connect.NewRequest(changedRate)); connect.CodeOf(reboundErr) != connect.CodeAlreadyExists {
		t.Fatalf("changed selected rate under same key error=%v, want AlreadyExists", reboundErr)
	}
	var quoteCount, intentCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM spend_quotes WHERE idempotency_key=?`, request.GetIdempotencyKey()).Scan(&quoteCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM instance_intents WHERE idempotency_key=?`, request.GetIdempotencyKey()).Scan(&intentCount); err != nil {
		t.Fatal(err)
	}
	if quoteCount != 1 || intentCount != 1 {
		t.Fatalf("replay duplicated durable facts: quotes=%d intents=%d", quoteCount, intentCount)
	}
}

func TestAkashSelectedBidRequiresCompleteFactsBeforeIntent(t *testing.T) {
	selected := &akash.Adapter{}
	registry := provider.NewRegistry(selected)
	s := &service{provider: selected, providers: registry, now: time.Now, items: map[string]*instancev1.Instance{}}
	_, err := s.RequestInstance(directOwnerContext("operator-1"), connect.NewRequest(&instancev1.RequestInstanceRequest{IdempotencyKey: "akash-incomplete-bid", Provider: akash.Name, Region: akashclient.NetworkSandbox2, Size: "lease", RequestedBy: "operator-1"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "complete selected bid tuple") {
		t.Fatalf("incomplete selected bid error=%v", err)
	}
}
