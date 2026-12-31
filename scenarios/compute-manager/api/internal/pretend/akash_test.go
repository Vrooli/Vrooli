package pretend_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/akash"
	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/rental"
	"compute-manager/internal/rental/rentaltest"
	"compute-manager/internal/store"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/durationpb"
	_ "modernc.org/sqlite"
)

const (
	akashRegion = "us-west"
	akashSize   = "akash-cpu-small"
)

func akashAdapter(t *testing.T, base string, cloud *pretend.Cloud, key string) *akash.Provider {
	t.Helper()
	return &akash.Provider{BaseURL: base, Token: func(context.Context) (string, error) { return key, nil }, Now: cloud.Now}
}

func akashSpec() provider.Spec {
	return provider.Spec{
		Region: akashRegion, Size: akashSize,
		Tags: map[string]string{provider.MarkIntent: "intent-1", "vrooli-tenant": "person@example.test", "vrooli-request": "request-1"},
	}
}

// A lease is reached at the address and port the provider's gateway names, so
// Bridge can join it the way it joins any other rental.
func TestAkashRentCapturesAnAddressAndPort(t *testing.T) {
	ctx := context.Background()
	cloud, base, stop := pretend.Serve("akash", func() time.Time { return start })
	defer stop()
	p := akashAdapter(t, base, cloud, pretend.FullKey)
	made, err := p.Create(ctx, akashSpec())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(made.Address, ".akash.test") || made.SSHPort <= 0 || made.SSHUser == "" {
		t.Fatalf("no reachable lease: %+v", made)
	}
	if len(cloud.Machines()) != 1 {
		t.Fatalf("leases %v", cloud.Machines())
	}
	// It can be read back by the same reference.
	got, err := p.Describe(ctx, made.ID)
	if err != nil || got.ID != made.ID || got.Address != made.Address {
		t.Fatalf("described %+v %v", got, err)
	}
}

// Offers are in the chain's own denomination, never in dollars.
func TestAkashOffersAreInTheChainsDenomination(t *testing.T) {
	ctx := context.Background()
	cloud, base, stop := pretend.Serve("akash", func() time.Time { return start })
	defer stop()
	p := akashAdapter(t, base, cloud, pretend.FullKey)
	offers, err := p.Offers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(offers) == 0 {
		t.Fatal("no offers")
	}
	for _, o := range offers {
		if o.Hourly.GetCurrency() != "AKT" || o.Hourly.GetMicros() <= 0 {
			t.Fatalf("offer priced %v", o.Hourly)
		}
		if o.BillingUnit != time.Hour || o.TaxBasis != "before tax" {
			t.Fatalf("offer %+v", o)
		}
	}
}

// A look-only key may read the market and may not make a lease.
func TestAkashRefusesALookOnlyKey(t *testing.T) {
	ctx := context.Background()
	cloud, base, stop := pretend.Serve("akash", func() time.Time { return start })
	defer stop()
	p := akashAdapter(t, base, cloud, pretend.LookKey)
	if _, err := p.Create(ctx, akashSpec()); !errors.Is(err, provider.ErrKeyRefused) {
		t.Fatalf("look key made a lease: %v", err)
	}
	if len(cloud.Machines()) != 0 {
		t.Fatal("something was made")
	}
	powers, err := p.ProbeKey(ctx)
	if err != nil || powers.Account == "" || !powers.SmallKeys {
		t.Fatalf("powers %+v %v", powers, err)
	}
}

// A create whose reply was lost is found again by the intent alone, so nothing
// is made twice.
func TestAkashRecoversALostCreateByItsIntent(t *testing.T) {
	ctx := context.Background()
	cloud, base, stop := pretend.Serve("akash", func() time.Time { return start })
	defer stop()
	p := akashAdapter(t, base, cloud, pretend.FullKey)
	made, err := p.Create(ctx, akashSpec())
	if err != nil {
		t.Fatal(err)
	}
	found, ok, err := p.RecoverIntent(ctx, provider.IntentRecoveryRequest{Provider: "akash", IntentID: "intent-1"})
	if err != nil || !ok || found.ID != made.ID {
		t.Fatalf("recovered %+v %v %v", found, ok, err)
	}
	// A second create for the same intent does not make a second lease.
	again, err := p.Create(ctx, akashSpec())
	if err != nil || again.ID != made.ID {
		t.Fatalf("made twice: %+v %v", again, err)
	}
	if len(cloud.Machines()) != 1 {
		t.Fatalf("leases %v", cloud.Machines())
	}
}

// Ending a lease leaves nothing behind, and only the provider's own "no such
// lease" counts as gone.
func TestAkashEndingLeavesNothingBehind(t *testing.T) {
	ctx := context.Background()
	cloud, base, stop := pretend.Serve("akash", func() time.Time { return start })
	defer stop()
	p := akashAdapter(t, base, cloud, pretend.FullKey)
	made, err := p.Create(ctx, akashSpec())
	if err != nil {
		t.Fatal(err)
	}
	server := provider.Resource{Kind: provider.ResourceServer, ID: made.ID}
	if err := p.ConfirmGone(ctx, server); err == nil {
		t.Fatal("confirmed gone while it exists")
	}
	if err := p.EndResource(ctx, server); err != nil {
		t.Fatal(err)
	}
	if err := p.ConfirmGone(ctx, server); err != nil {
		t.Fatal(err)
	}
	// Ending again is what was asked for.
	if err := p.EndResource(ctx, server); err != nil {
		t.Fatalf("ending twice: %v", err)
	}
	if left, err := p.Leftovers(ctx); err != nil || len(left) != 0 {
		t.Fatalf("left %v %v", left, err)
	}
}

// A refused key never reads as gone.
func TestAkashFailuresNeverReadAsGone(t *testing.T) {
	ctx := context.Background()
	cloud, base, stop := pretend.Serve("akash", func() time.Time { return start })
	defer stop()
	p := akashAdapter(t, base, cloud, pretend.FullKey)
	made, err := p.Create(ctx, akashSpec())
	if err != nil {
		t.Fatal(err)
	}
	server := provider.Resource{Kind: provider.ResourceServer, ID: made.ID}
	if err := p.EndResource(ctx, server); err != nil {
		t.Fatal(err)
	}
	refused := akashAdapter(t, base, cloud, "wrong")
	if err := refused.ConfirmGone(ctx, server); !errors.Is(err, provider.ErrKeyRefused) {
		t.Fatalf("refused key read as gone: %v", err)
	}
}

// A deployment nobody bids on is named as sold out, and nothing is left behind.
func TestAkashSoldOutIsNamed(t *testing.T) {
	ctx := context.Background()
	cloud, base, stop := pretend.Serve("akash", func() time.Time { return start })
	defer stop()
	p := akashAdapter(t, base, cloud, pretend.FullKey)
	cloud.SellOutAkash(true)
	if _, err := p.Create(ctx, akashSpec()); !errors.Is(err, provider.ErrSoldOut) {
		t.Fatalf("sold out: %v", err)
	}
	if len(cloud.Machines()) != 0 {
		t.Fatal("a lease was made with no bid")
	}
}

// The whole loop through the real rental engine: rent a lease, reach it, join
// it, and end it.
func TestAkashRentalJoinsAndEndsThroughTheEngine(t *testing.T) {
	ctx := context.Background()
	row, ok := rentable.Get("akash")
	if !ok {
		t.Fatal("no akash row")
	}
	at := start
	now := func() time.Time { return at }
	cloud, base, stop := pretend.Serve("akash", now)
	defer stop()
	adapter := row.New(rentable.Parts{BaseURL: base, HTTPClient: &http.Client{}, Now: now, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }})
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "rent.db")+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(OFF)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{store.Schema(), limit.Schema(), rental.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	bridge := &rentaltest.Bridge{State: "ONBOARDING_STATE_SUCCEEDED"}
	engine := &rental.Engine{DB: db, Providers: provider.NewRegistry(adapter), Limit: &limit.Gate{DB: db, Now: now}, Accounts: rentaltest.Full{}, Effects: rentaltest.Full{}, Bridge: bridge, Now: now}
	if err := engine.Limit.SetLimit(ctx, limit.Money("AKT", 1_000_000_000), "me"); err != nil {
		t.Fatal(err)
	}
	renter := rental.Actor{Owner: "me", Everything: true}
	change := &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{
		OfferId: "akash/" + akashRegion + "/" + akashSize, Name: "Harbor",
		Term: &rentalv1.Rent_Duration{Duration: durationpb.New(2 * time.Hour)},
	}}}
	review := must[*rentalv1.Review](t)(engine.Review(ctx, renter, change))
	if review.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
		t.Fatalf("gate %v %q", review.GetGate(), review.GetGateReason())
	}
	op := must[*rental.Operation](t)(engine.Apply(ctx, renter, review.GetDigest(), uuid.NewString()))
	for range 8 {
		if err := engine.Tick(ctx); err != nil {
			t.Log(err)
		}
		at = at.Add(time.Minute)
	}
	got, err := engine.Rental(ctx, renter, op.RentalID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != rental.On {
		t.Fatalf("state %q", got.State)
	}
	if got.Address == "" || got.Spec.SSHPort == 0 {
		t.Fatalf("no address to join: %+v", got)
	}
	if bridge.Starts == 0 {
		t.Fatal("Bridge was never asked to join the lease")
	}
	// End it.
	end := &rentalv1.Change{ComputerId: rental.ComputerID(op.RentalID), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}
	er := must[*rentalv1.Review](t)(engine.Review(ctx, renter, end))
	must[*rental.Operation](t)(engine.Apply(ctx, renter, er.GetDigest(), uuid.NewString()))
	for range 15 {
		if err := engine.Tick(ctx); err != nil {
			t.Log(err)
		}
		at = at.Add(time.Minute)
	}
	receipt := must[*rentalv1.Receipt](t)(engine.Receipt(ctx, renter, op.RentalID))
	if !receipt.GetReallyGone() || len(cloud.Machines()) != 0 {
		t.Fatalf("not really gone: %v", receipt)
	}
}
