package accounts_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/accounts"
	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/clouds"
	"compute-manager/internal/reconcile"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/operatordecision"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	_ "modernc.org/sqlite"
)

const (
	none = accountsv1.Permission_PERMISSION_NONE
	look = accountsv1.Permission_PERMISSION_LOOK
	rent = accountsv1.Permission_PERMISSION_RENT
)

var ctx = context.Background()

type keys map[string]string

func (k keys) Resolve(_ context.Context, field string) (string, error) {
	if k[field] == "" {
		return "", errors.New("missing")
	}
	return k[field], nil
}
func (k keys) Configured(_ context.Context, field string) (bool, error) { return k[field] != "", nil }

type rentals []reconcile.Rented

func (r *rentals) OutOfSight(_ context.Context, _ string, others []string) ([]*rentalv1.Consequence, error) {
	out := []*rentalv1.Consequence{{Kind: "task_unseen", Subject: "Checks"}}
	for range others {
		out = append(out, &rentalv1.Consequence{Kind: "task_unseen", Subject: "on a found server"})
	}
	return out, nil
}

func (r *rentals) Rented(context.Context) ([]reconcile.Rented, error) {
	return slices.Clone([]reconcile.Rented(*r)), nil
}

type phone struct{ asked int }

func (p *phone) PublishDomainEvent(context.Context, eventbus.DomainEvent) error {
	p.asked++
	return nil
}

type rig struct {
	*accounts.Service
	clouds  map[string]*pretend.Cloud
	keys    keys
	rentals *rentals
	phone   *phone
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "accounts.db")+"?_pragma=synchronous(off)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(accounts.Schema() + reconcile.Schema()); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	r := &rig{clouds: map[string]*pretend.Cloud{}, keys: keys{}, rentals: &rentals{}, phone: &phone{}}
	bases := map[string]string{}
	for _, name := range pretend.Providers() {
		cloud, base, stop := pretend.Serve(name, func() time.Time { return start })
		t.Cleanup(stop)
		r.clouds[name], bases[name] = cloud, base
	}
	now := r.clouds["digitalocean"].Now
	r.Service = &accounts.Service{Repo: accounts.NewRepository(db), Keys: r.keys, Rentals: r.rentals, Publisher: r.phone, Now: now}
	adapters, err := clouds.New(clouds.Options{Token: r.Token, BaseURLs: bases, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	r.Providers = provider.NewRegistry(adapters...)
	r.Reconcile = &reconcile.Service{DB: db, Providers: r.Providers, Rentals: r.rentals, Now: now}
	return r
}

func (r *rig) connect(t *testing.T, id string, p accountsv1.Permission) *accountsv1.Account {
	t.Helper()
	a, err := r.Connect(ctx, id, p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (r *rig) check(t *testing.T, id string) (*accountsv1.Account, []*accountsv1.FoundComputer) {
	t.Helper()
	heard := 0
	r.Changed = func(provider string) {
		if provider == id {
			heard++
		}
	}
	a, found, err := r.Check(ctx, id)
	if r.Changed = nil; heard != 1 {
		t.Errorf("a checked key was told %d times", heard)
	}
	if err != nil {
		t.Fatal(err)
	}
	return a, found
}

func (r *rig) account(t *testing.T, id string) *accountsv1.Account {
	t.Helper()
	list, err := r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(a *accountsv1.Account) bool { return a.ProviderId == id })
	return list[i]
}

func ownKey(id string) string {
	for _, p := range accounts.Catalogue() {
		if p.ID == id {
			return p.Rent.Field
		}
	}
	return ""
}

var orders = map[string]provider.Spec{
	"digitalocean": {Region: "nyc3", Size: "s-2vcpu-4gb", Image: "ubuntu-24.04"},
	"hetzner":      {Region: "fsn1", Size: "cx23", Image: "ubuntu-24.04", IPv4: true},
	"runpod":       {Region: "US-KS-2", Size: "NVIDIA GeForce RTX 4090", Image: "runpod/base"},
	"shadeform":    {Region: "canada-1", Size: "hyperstack:A6000", Image: "ubuntu22.04_cuda12.2"},
}

// The key itself could do everything here. Only the person's choice stands in
// the way.
func TestLookingCannotChangeAnythingWithAFullKey(t *testing.T) { // [REQ:COMPUTEM-P1-004]
	for id, order := range orders {
		t.Run(id, func(t *testing.T) {
			r := newRig(t)
			cloud := r.clouds[id]
			r.keys[ownKey(id)] = pretend.FullKey
			order.Tags = map[string]string{provider.MarkIntent: "rental-1"}
			ours := cloud.Plant(pretend.Machine{Name: "box", Size: order.Size, Region: order.Region})
			r.connect(t, id, look)
			r.check(t, id)
			adapter, err := r.Providers.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := adapter.Create(ctx, order); !errors.Is(err, accounts.ErrLookOnly) {
				t.Errorf("create: %v", err)
			}
			if err := adapter.Destroy(ctx, ours); !errors.Is(err, accounts.ErrLookOnly) {
				t.Errorf("destroy: %v", err)
			}
			if err := r.Allows(ctx, id, rent); !errors.Is(err, accounts.ErrLookOnly) {
				t.Errorf("allows: %v", err)
			}
			if r.AllowsMutation(id) {
				t.Error("changes are switched on")
			}
			if writes := cloud.Writes(); len(writes) != 0 {
				t.Errorf("the provider was asked to change something: %v", writes)
			}
			r.connect(t, id, rent)
			if _, err := adapter.Create(ctx, order); err != nil {
				t.Errorf("renting after it was allowed: %v", err)
			}
		})
	}
}

func TestConnectingShowsWhatIsAlreadyThere(t *testing.T) {
	r := newRig(t)
	cloud := r.clouds["digitalocean"]
	cloud.Plant(pretend.Machine{Name: "shop-db", Size: "s-2vcpu-4gb", Region: "nyc3"})
	mine := cloud.Plant(pretend.Machine{Name: "render", Size: "s-1vcpu-1gb", Region: "ams3"})
	*r.rentals = rentals{{ID: "r1", Provider: "digitalocean", Name: "Render box", Live: true, ServerID: mine}}

	if a := r.connect(t, "digitalocean", look); a.KeyState != "missing" || a.Permission != look || a.Steps[len(a.Steps)-1].State != "todo" {
		t.Fatalf("before the key: %v", a)
	}
	r.keys["digitalocean-look-token"] = pretend.LookKey
	if a := r.account(t, "digitalocean"); a.KeyState != "" {
		t.Fatalf("a key nobody tried reads as %q", a.KeyState)
	}
	a, found := r.check(t, "digitalocean")
	if a.KeyState != "ok" || a.Problem != "" || len(a.Regions) != 3 || r.account(t, "digitalocean").Computers != 2 {
		t.Fatalf("after the check: %v", a)
	}
	if len(found) != 2 || !found[0].AlreadyListed || found[0].ComputerId != "rental:r1" {
		t.Fatalf("found %v", found)
	}
	db := found[1]
	if db.AlreadyListed || db.Name != "shop-db" || db.Monthly.GetMicros() != 24_000_000 || db.Monthly.GetCurrency() != "USD" {
		t.Fatalf("the person's own server: %v", db)
	}
	if len(cloud.Writes()) != 0 {
		t.Fatal("checking changed something")
	}
}

func TestARefusedKeyIsNotAnEmptyAccount(t *testing.T) { // [REQ:COMPUTEM-P1-004]
	r := newRig(t)
	cloud := r.clouds["hetzner"]
	cloud.Plant(pretend.Machine{Name: "blog", Size: "cx23", Region: "fsn1"})
	r.keys["hetzner-look-token"] = pretend.LookKey
	r.connect(t, "hetzner", look)
	r.check(t, "hetzner")

	cloud.AddFault(pretend.Fault{Status: 503})
	if a, found := r.check(t, "hetzner"); a.KeyState != "unreachable" || len(found) != 1 {
		t.Fatalf("while it is down: %v, %v", a, found)
	}
	if err := r.Allows(ctx, "hetzner", look); err != nil {
		t.Fatalf("a short outage took the permission away: %v", err)
	}
	cloud.ClearFaults()

	r.keys["hetzner-look-token"] = "revoked"
	if a, found := r.check(t, "hetzner"); a.KeyState != "refused" || a.Problem == "" || len(found) != 1 {
		t.Fatalf("with a refused key: %v, %v", a, found)
	}
	if err := r.Allows(ctx, "hetzner", look); !errors.Is(err, provider.ErrKeyRefused) {
		t.Fatalf("allows: %v", err)
	}
	comparisons, err := r.Reconcile.Comparisons(ctx)
	if err != nil || len(comparisons) != 1 || comparisons[0].Problem == "" || comparisons[0].GoodAt.IsZero() {
		t.Fatalf("comparisons %v %v", comparisons, err)
	}
}

// In another account every server answers "not found". That must not end a
// rental that still runs in the first one.
func TestAKeyForAnotherAccountIsRefusedWhileSomethingIsRented(t *testing.T) {
	r := newRig(t)
	cloud := r.clouds["digitalocean"]
	r.keys["digitalocean-api-token"] = pretend.FullKey
	r.connect(t, "digitalocean", rent)
	r.check(t, "digitalocean")
	*r.rentals = rentals{{ID: "r1", Provider: "digitalocean", Name: "Render box", Live: true, ServerID: "404"}}
	r.Reconcile.Outside = func(context.Context, string, string) error {
		t.Error("a rental was reported gone")
		return nil
	}
	cloud.SetKey("pretend-other-team", pretend.Key{Look: true, Create: true, Delete: true, Account: "another-team"})
	r.keys["digitalocean-api-token"] = "pretend-other-team"
	if a, _ := r.check(t, "digitalocean"); a.KeyState != "refused" || a.Problem == "" {
		t.Fatalf("%v", a)
	}
	if err := r.Allows(ctx, "digitalocean", rent); err == nil {
		t.Fatal("it may still rent with the wrong account")
	}
	*r.rentals = nil
	if a, _ := r.check(t, "digitalocean"); a.KeyState != "ok" {
		t.Fatalf("with nothing rented, a new account is fine: %v", a)
	}
}

func TestDisconnectAndReturn(t *testing.T) {
	r := newRig(t)
	cloud := r.clouds["digitalocean"]
	cloud.Plant(pretend.Machine{Name: "shop-db", Size: "s-2vcpu-4gb", Region: "nyc3"})
	r.keys["digitalocean-look-token"] = pretend.LookKey
	r.keys["digitalocean-api-token"] = pretend.FullKey
	r.connect(t, "digitalocean", rent)
	r.check(t, "digitalocean")

	*r.rentals = rentals{{ID: "r1", Provider: "digitalocean", Name: "Night render", Live: true, ServerID: "404", EndsAt: time.Date(2026, 12, 26, 18, 0, 0, 0, time.Local)}}
	var inUse *accounts.InUse
	_, blocked, err := r.ReviewDisconnect(ctx, "digitalocean")
	if err != nil || !strings.Contains(blocked, "Night render ends on 26 December at 18:00.") {
		t.Fatalf("review with something still to end: %q %v", blocked, err)
	}
	if _, err := r.Disconnect(ctx, "digitalocean"); !errors.As(err, &inUse) {
		t.Fatalf("disconnect: %v", err)
	}
	if _, err := r.Connect(ctx, "digitalocean", look); !errors.As(err, &inUse) {
		t.Fatalf("allowing less: %v", err)
	}

	(*r.rentals)[0].Kept, (*r.rentals)[0].EndsAt = true, time.Time{}
	consequences, blocked, err := r.ReviewDisconnect(ctx, "digitalocean")
	if err != nil || blocked != "" || len(consequences) != 4 || consequences[2].Kind != "task_unseen" || consequences[3].Subject != "on a found server" {
		t.Fatalf("review: %v %q %v", consequences, blocked, err)
	}
	if last := consequences[1]; last.Kind != "keeps_charging" || last.Subject != "shop-db" || last.Monthly.GetMicros() != 24_000_000 {
		t.Fatalf("%v", last)
	}
	if a, err := r.Disconnect(ctx, "digitalocean"); err != nil || a.Permission != none {
		t.Fatalf("%v %v", a, err)
	}
	if err := r.Allows(ctx, "digitalocean", look); !errors.Is(err, accounts.ErrNotConnected) {
		t.Fatalf("after disconnecting: %v", err)
	}
	if _, _, err := r.Check(ctx, "digitalocean"); !errors.Is(err, accounts.ErrNotConnected) {
		t.Fatalf("a disconnected account was read: %v", err)
	}
	if a := r.connect(t, "digitalocean", look); a.KeyState != "ok" {
		t.Fatalf("coming back: %v", a)
	}
	if _, found := r.check(t, "digitalocean"); len(found) != 2 {
		t.Fatalf("coming back: %v", found)
	}
}

func TestAskingForThePaymentMethod(t *testing.T) {
	r := newRig(t)
	payment := func() string {
		for _, step := range r.account(t, "digitalocean").Steps {
			if step.Id == "payment" {
				return step.State
			}
		}
		return ""
	}
	r.connect(t, "digitalocean", look)
	if r.phone.asked != 0 || payment() != "" {
		t.Fatal("looking needs no payment method")
	}
	r.connect(t, "digitalocean", rent)
	if r.phone.asked != 1 || payment() != "waiting" {
		t.Fatalf("asked %d times, step %q", r.phone.asked, payment())
	}
	effect := accounts.ResolutionEffect{Repo: r.Repo}
	about := map[string]string{"provider_id": "digitalocean", "step_id": "payment"}
	for _, answer := range []operatordecision.DecisionResolution{
		{Correlation: about, State: operatordecision.StateExpired},
		{Correlation: about, State: operatordecision.StateAnswered, Answer: "complete"},
	} {
		if _, err := effect.Apply(ctx, answer); err != nil {
			t.Fatal(err)
		}
		if payment() != "todo" {
			t.Fatalf("after %v the step is %q", answer.State, payment())
		}
	}
	if _, err := effect.Apply(ctx, operatordecision.DecisionResolution{Correlation: about, State: operatordecision.StateAnswered, Answer: "complete", Late: true}); err != nil {
		t.Fatal(err)
	}
	if payment() != "done" {
		t.Fatalf("a late yes left the step at %q", payment())
	}
	r.connect(t, "digitalocean", rent)
	if r.phone.asked != 1 {
		t.Fatal("asked again after a yes")
	}
}

func TestOrderPrices(t *testing.T) {
	r := newRig(t)
	r.keys["hetzner-look-token"] = pretend.LookKey
	r.connect(t, "hetzner", look)
	catalog := r.Catalog()
	fact, err := catalog.LookupPrice(ctx, "hetzner", "fsn1", "cx23", true)
	if err != nil || fact.ServerMinor != 499 || fact.IPv4Minor <= 0 || fact.Currency != "EUR" {
		t.Fatalf("%+v %v", fact, err)
	}
	r.clouds["hetzner"].SetPrice("cx23", "0.0081", "5.0010000000")
	if again, _ := catalog.LookupPrice(ctx, "hetzner", "fsn1", "cx23", true); again.ServerMinor != 499 {
		t.Fatalf("a fresh price was read again: %+v", again)
	}
	r.clouds["digitalocean"].Advance(6 * time.Minute)
	if again, err := catalog.LookupPrice(ctx, "hetzner", "fsn1", "cx23", true); err != nil || again.ServerMinor+again.IPv4Minor != 501+fact.IPv4Minor {
		t.Fatalf("part of a cent must round up: %+v %v", again, err)
	}
	r.clouds["digitalocean"].Advance(6 * time.Minute)
	r.clouds["hetzner"].SellOut("cx23", "fsn1", true)
	if _, err := catalog.LookupPrice(ctx, "hetzner", "fsn1", "cx23", true); err == nil {
		t.Fatal("a sold-out size still has a price to order at")
	}
	r.clouds["hetzner"].AddFault(pretend.Fault{Status: 500})
	if _, err := catalog.LookupPrice(ctx, "hetzner", "nbg1", "cx33", true); err != nil {
		t.Fatalf("a price that is still fresh needs no answer from the provider: %v", err)
	}
}

func TestAPretendAddressMustBeOnThisComputer(t *testing.T) {
	token := func(string) func(context.Context) (string, error) { return nil }
	for _, address := range []string{"https://api.example.com", "http://127.0.0.1.example.com", "http://me@127.0.0.1", "http://10.0.0.4:80"} {
		if _, err := clouds.New(clouds.Options{Token: token, BaseURLs: map[string]string{"hetzner": address}}); err == nil {
			t.Errorf("%s would be sent the key", address)
		}
	}
}

// A provider declared ahead of its adapter is listed so a person sees it
// coming, says what is missing, and cannot be connected until one exists.
func TestAProviderWithoutAnAdapterIsListedAndRefused(t *testing.T) {
	r := newRig(t)
	list, err := r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range list {
		if a.GetProviderId() != "aws" {
			continue
		}
		found = true
		if a.GetImplemented() || a.GetProblem() == "" || a.GetUnproven() == "" {
			t.Errorf("aws: %+v", a)
		}
	}
	if !found {
		t.Fatal("aws is not listed")
	}
	if _, err := r.Connect(ctx, "aws", rent); !errors.Is(err, accounts.ErrUnsupported) {
		t.Fatalf("got %v, want a provider with no adapter to be refused", err)
	}
}
