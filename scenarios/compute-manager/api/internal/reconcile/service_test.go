package reconcile_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/digitalocean"
	"compute-manager/internal/reconcile"

	_ "modernc.org/sqlite"
)

var ctx = context.Background()

type rentals []reconcile.Rented

func (r *rentals) Rented(context.Context) ([]reconcile.Rented, error) {
	return slices.Clone([]reconcile.Rented(*r)), nil
}

type rig struct {
	*reconcile.Service
	cloud   *pretend.Cloud
	rentals *rentals
	adapter *digitalocean.Provider
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "found.db")+"?_pragma=synchronous(off)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(reconcile.Schema()); err != nil {
		t.Fatal(err)
	}
	cloud, base, stop := pretend.Serve("digitalocean", func() time.Time { return time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC) })
	t.Cleanup(stop)
	r := &rig{cloud: cloud, rentals: &rentals{}}
	r.adapter = &digitalocean.Provider{BaseURL: base, Now: cloud.Now, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }}
	r.Service = &reconcile.Service{DB: db, Providers: provider.NewRegistry(r.adapter), Rentals: r.rentals, Now: cloud.Now}
	return r
}

func (r *rig) compare(t *testing.T) {
	t.Helper()
	offers, err := r.adapter.Offers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Compare(ctx, "digitalocean", offers); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) found(t *testing.T) map[string]reconcile.Found {
	t.Helper()
	all, err := r.Found(ctx, "digitalocean")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]reconcile.Found{}
	for _, f := range all {
		out[f.Name] = f
	}
	return out
}

func TestOnlyWhatWeDidNotRentIsFound(t *testing.T) { // [REQ:COMPUTEM-P0-003]
	r := newRig(t)
	r.cloud.Plant(pretend.Machine{Name: "shop", Size: "s-2vcpu-4gb", Region: "nyc3"})
	known := r.cloud.Plant(pretend.Machine{Name: "known", Size: "s-1vcpu-1gb", Region: "nyc3"})
	// Its create reply was lost, so only the mark ties it to a rental.
	lost, err := r.adapter.Create(ctx, provider.Spec{Region: "nyc3", Size: "s-1vcpu-1gb", Image: "ubuntu-24.04", Tags: map[string]string{provider.MarkIntent: "r2"}})
	if err != nil {
		t.Fatal(err)
	}
	mark, err := r.adapter.Mark(ctx, lost.ID)
	if err != nil {
		t.Fatal(err)
	}
	*r.rentals = rentals{{ID: "r1", Provider: "digitalocean", Live: true, ServerID: known}, {ID: "r2", Provider: "digitalocean", Live: true, Mark: mark}}
	writes := len(r.cloud.Writes())
	r.compare(t)
	found := r.found(t)
	shop, ok := found["shop"]
	if len(found) != 1 || !ok || shop.Monthly.GetMicros() != 24_000_000 || shop.Offer.Cores != 2 {
		t.Fatalf("found %+v", found)
	}
	if len(r.cloud.Writes()) != writes {
		t.Fatal("comparing changed something at the provider")
	}
}

func TestWhatAnEndedRentalLeftBehindNamesIt(t *testing.T) {
	r := newRig(t)
	disk := r.cloud.PlantDisk(pretend.Disk{Name: "data", Region: "nyc3", GB: 100})
	resource := provider.Resource{Kind: provider.ResourceDisk, ID: disk}
	leftovers, err := r.adapter.Leftovers(ctx)
	if err != nil || len(leftovers) != 1 {
		t.Fatalf("%v %v", leftovers, err)
	}
	resource = leftovers[0].Resource
	*r.rentals = rentals{{ID: "r1", Provider: "digitalocean", EndedAt: r.cloud.Now().Add(-48 * time.Hour), Resources: []provider.Resource{resource}}}
	r.compare(t)
	left := r.found(t)["data"]
	if left.RentalID != "r1" || left.Monthly.GetMicros() != 10_000_000 {
		t.Fatalf("%+v", left)
	}
	if id, back, ok := reconcile.ParseLeftover(left.PublicID()); !ok || id != "digitalocean" || back != resource {
		t.Fatalf("%q does not read back", left.PublicID())
	}

	// A rental that is still ending clears up its own disk.
	*r.rentals = rentals{{ID: "r1", Provider: "digitalocean", Live: true, Resources: []provider.Resource{resource}}}
	r.compare(t)
	if found := r.found(t); len(found) != 0 {
		t.Fatalf("a disk of a live rental is no leftover: %+v", found)
	}
}

func TestOnlyAnExactAnswerMeansGone(t *testing.T) { // [REQ:COMPUTEM-P0-003]
	r := newRig(t)
	r.cloud.Plant(pretend.Machine{Name: "shop", Size: "s-2vcpu-4gb", Region: "nyc3"})
	r.compare(t)
	seen := r.cloud.Now()

	r.cloud.Advance(time.Hour)
	r.cloud.AddFault(pretend.Fault{Status: 500})
	if err := r.Compare(ctx, "digitalocean", nil); err == nil {
		t.Fatal("an outage passed for a good comparison")
	}
	if shop := r.found(t)["shop"]; !shop.GoneAt.IsZero() || !shop.LastSeenAt.Equal(seen) {
		t.Fatalf("%+v", shop)
	}
	r.cloud.ClearFaults()

	if err := r.adapter.Destroy(ctx, r.cloud.Machines()[0].ID); err != nil {
		t.Fatal(err)
	}
	r.compare(t)
	if shop := r.found(t)["shop"]; !shop.GoneAt.Equal(seen) {
		t.Fatalf("gone at %v, last seen %v", shop.GoneAt, seen)
	}
}

func TestARentalEndedElsewhereIsReportedOnce(t *testing.T) { // [REQ:COMPUTEM-P0-003]
	r := newRig(t)
	server := r.cloud.Plant(pretend.Machine{Name: "box", Size: "s-1vcpu-1gb", Region: "nyc3"})
	*r.rentals = rentals{{ID: "r1", Provider: "digitalocean", Live: true, ServerID: server}, {ID: "r2", Provider: "digitalocean", Live: true, Parked: true, ServerID: "404"}}
	var gone []string
	r.Outside = func(_ context.Context, _, id string) error {
		gone = append(gone, id)
		return nil
	}
	r.compare(t)
	if len(gone) != 0 {
		t.Fatalf("reported %v while it runs", gone)
	}
	if err := r.adapter.Destroy(ctx, server); err != nil {
		t.Fatal(err)
	}
	r.compare(t)
	if !slices.Equal(gone, []string{server}) {
		t.Fatalf("reported %v", gone)
	}
}
