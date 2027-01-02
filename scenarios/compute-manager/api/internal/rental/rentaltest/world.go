// Package rentaltest is a rental engine on a temporary database with a pretend
// provider, for tests of what sits on top of the engine.
package rentaltest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"compute-manager/internal/enroll"
	"compute-manager/internal/limit"
	"compute-manager/internal/provider"
	"compute-manager/internal/rental"
	"compute-manager/internal/store"

	"github.com/vrooli/api-core/databasetest"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Offer is the id of the one thing the pretend provider sells, for one cent an
// hour and five dollars a month.
const Offer = "fake/eu/small"

type World struct {
	*rental.Engine
	Fake *provider.Fake
	// Local is a free provider on this computer, "local", with only the four
	// calls every provider has and no offers.
	Local  *provider.Fake
	Bridge *Bridge
	// Minor is what the price list says one month of an order costs, in cents.
	Minor int64
	// At is the time everything here reads.
	At time.Time
}

// New makes an engine that may spend up to a hundred dollars a month.
func New(t *testing.T) *World {
	t.Helper()
	db := databasetest.NewSQLite(t)
	// As many as the app has: work on several rentals goes on side by side.
	db.SetMaxOpenConns(8)
	for _, schema := range []string{store.Schema(), limit.Schema(), rental.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	w := &World{Bridge: &Bridge{State: "ONBOARDING_STATE_SUCCEEDED"}, At: time.Date(2026, time.March, 10, 12, 0, 0, 0, time.Local)}
	now := func() time.Time { return w.At }
	w.Fake = &provider.Fake{WithDisk: true, Account: "acme", ImageReady: true, Now: now, Sells: []provider.Offer{
		{Region: "eu", Size: "small", Cores: 2, MemoryBytes: 4 << 30, DiskBytes: 40 << 30, Hourly: limit.Money("USD", 10_000), Monthly: limit.Money("USD", 5_000_000), TaxBasis: "before tax", UsuallyReady: time.Minute},
	}}
	w.Minor, w.Local = 500, &provider.Fake{Now: now}
	w.Engine = &rental.Engine{DB: db, Providers: provider.NewRegistry(w.Fake, local{w.Local}), Prices: w, OrderCap: rental.Cap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"}, Ready: func(context.Context, string, string, string) (bool, error) { return true, nil }, Limit: &limit.Gate{DB: db, Now: now}, Accounts: Full{}, Effects: Full{}, Bridge: w.Bridge, Programs: monitored{}, Now: now}
	if err := w.Limit.SetLimit(t.Context(), limit.Money("USD", 100_000_000), "me"); err != nil {
		t.Fatal(err)
	}
	return w
}

// Full is a connected account with every permission.
type Full struct{}

func (Full) Account(context.Context, string) (rental.Account, error) {
	return rental.Account{Name: "Fake", Permission: accountsv1.Permission_PERMISSION_RENT, Payer: sharedv1.Payer_PAYER_OWN_ACCOUNT}, nil
}
func (Full) AllowsMutation(string) bool { return true }

// Bridge joins at once, with the outcome State names.
type Bridge struct {
	Old    bool
	Left   []string
	State  string
	Starts int
	joins  []rental.Onboarding
}

// JoinsRented is yes unless Old says the running Bridge is from before.
func (b *Bridge) JoinsRented(context.Context) bool        { return !b.Old }
func (*Bridge) FirstBoot(context.Context) (string, error) { return "#!/bin/sh\n", nil }
func (*Bridge) OnboardingKey(context.Context) (string, error) {
	return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBRIDGEFIRSTBOOTKEY", nil
}
func (*Bridge) RegisterRental(_ context.Context, host string, _ int, _ time.Time) (string, error) {
	return "machine-" + host, nil
}
func (*Bridge) Delivery(context.Context, string, string) (rental.Delivery, error) {
	return rental.Delivery{}, nil
}
func (b *Bridge) FindOnboarding(_ context.Context, host, machine string) (rental.Onboarding, bool, error) {
	for _, j := range b.joins {
		if j.Host == host && j.MachineID == machine {
			j.State = b.State
			return j, true, nil
		}
	}
	return rental.Onboarding{}, false, nil
}
func (b *Bridge) Leave(_ context.Context, machine string) error {
	b.Left = append(b.Left, machine)
	return nil
}
func (b *Bridge) StartOnboarding(_ context.Context, computer enroll.Computer) (string, error) {
	host, user, machine := computer.Host, computer.User, computer.MachineID
	b.Starts++
	b.joins = append(b.joins, rental.Onboarding{OperationID: fmt.Sprintf("join-%d", b.Starts), Host: host, User: user, MachineID: machine})
	return b.joins[len(b.joins)-1].OperationID, nil
}
func (b *Bridge) GetOnboarding(_ context.Context, id string) (rental.Onboarding, error) {
	for _, j := range b.joins {
		if j.OperationID == id {
			j.State = b.State
			return j, nil
		}
	}
	return rental.Onboarding{}, errors.New("no such join")
}

// monitored computers have System Monitor from the start.
type monitored struct{}

func (monitored) TakesTasks(context.Context, string, string) (bool, string) { return true, "" }

func (monitored) Monitor(context.Context, string, string, time.Time) (rental.Program, error) {
	return rental.Program{State: rental.ProgramDone}, nil
}

func (monitored) HasMonitor(context.Context, string, string) (bool, error) { return true, nil }

type local struct{ provider.Provider }

func (local) Name() string { return "local" }

// LookupPrice is the price list for orders other apps place.
func (w *World) LookupPrice(_ context.Context, id, region, size string, _ bool) (provider.PriceFact, error) {
	fact := provider.PriceFact{Provider: id, OfferID: id + "/" + size, Region: region, Size: size, Currency: "USD", ServerMinor: w.Minor, TaxBasis: "pre-tax", SourceURL: "https://prices.test", SourceVersion: "1", ObservedAt: w.At.Add(-time.Minute), ExpiresAt: w.At.Add(time.Hour)}
	if id == "local" {
		fact.ServerMinor = 0
	}
	return fact, nil
}
