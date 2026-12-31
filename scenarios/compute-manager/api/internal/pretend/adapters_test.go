package pretend_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/catalog"
	"compute-manager/internal/provider/digitalocean"
	"compute-manager/internal/provider/hetzner"
	"compute-manager/internal/provider/linode"
	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/provider/runpod"
	"compute-manager/internal/provider/shadeform"
	"compute-manager/internal/provider/vultr"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/proto"
)

var start = time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)

// owner is what every adapter here can do besides the four calls.
type owner interface {
	provider.AbsenceVerifier
	provider.ResourceOwner
	provider.Marked
	provider.LeftoverSource
	provider.OfferSource
	provider.KeyProber
}

var (
	_ provider.ImageKeeper  = (*hetzner.Provider)(nil)
	_ provider.ImageKeeper  = (*digitalocean.Provider)(nil)
	_ provider.ChargeSource = (*digitalocean.Provider)(nil)
	_ provider.ChargeSource = (*runpod.Provider)(nil)
	_ provider.Pages        = (*digitalocean.Provider)(nil)
	_ provider.Pages        = (*runpod.Provider)(nil)
	_ provider.SelfEnder    = (*shadeform.Provider)(nil)
	_ provider.SpendEnder   = (*shadeform.Provider)(nil)
)

type rig struct {
	owner
	cloud *pretend.Cloud
	key   string
	spec  provider.Spec
}

func names() []string {
	var out []string
	for _, d := range catalog.Implemented() {
		// A lease is proved by its own suite: it has no disk or address to
		// attach, and no provider-side mark.
		if !d.Scope.Lease {
			out = append(out, d.ID)
		}
	}
	return out
}

// onboardingKey is a public key in the shape a provider accepts. It is not a
// secret: nothing here can be used to reach anything.
const onboardingKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIL7pQ8Q9GZ0hVh0Yw0nGk2K0m1cT example@test"

func newRig(t *testing.T, name string) *rig {
	t.Helper()
	cloud, base, stop := pretend.Serve(name, func() time.Time { return start })
	t.Cleanup(stop)
	r := &rig{cloud: cloud, key: pretend.FullKey}
	token := func(context.Context) (string, error) { return r.key, nil }
	tags := map[string]string{"vrooli-managed": "compute-manager", "vrooli-tenant": "person@example.test", "vrooli-request": "request-1", "vrooli-intent-id": "intent-1"}
	r.spec = provider.Spec{IPv4: true, Image: "ubuntu-24.04", UserData: "#!/bin/sh\ntrue", Tags: tags}
	switch name {
	case "hetzner":
		r.owner = &hetzner.Provider{BaseURL: base, Token: token, Now: cloud.Now}
		r.spec.Region, r.spec.Size = "fsn1", "cx23"
	case "digitalocean":
		r.owner = &digitalocean.Provider{BaseURL: base, Token: token, Now: cloud.Now}
		r.spec.Region, r.spec.Size = "nyc3", "s-2vcpu-4gb"
	case "linode":
		r.owner = &linode.Provider{BaseURL: base, Token: token, Now: cloud.Now}
		r.spec.Region, r.spec.Size = "us-east", "g6-standard-1"
		// Linode takes a key to trust instead of a root password. It is
		// registered before, so the first change here is the server's create.
		r.spec.SSHAuthorizedKey = onboardingKey
		cloud.PlantKey("vrooli-compute-onboarding", onboardingKey)
	case "vultr":
		r.owner = &vultr.Provider{BaseURL: base, Token: token, Now: cloud.Now}
		r.spec.Region, r.spec.Size = "ewr", "vc2-1c-2gb"
		r.spec.SSHAuthorizedKey = onboardingKey
		cloud.PlantKey("vrooli-compute-onboarding", onboardingKey)
	case "runpod":
		r.owner = &runpod.Provider{BaseURL: base, Token: token, Now: cloud.Now}
		r.spec.Region, r.spec.Size = "US-KS-2", "2x NVIDIA GeForce RTX 4090"
	case "shadeform":
		r.owner = &shadeform.Provider{BaseURL: base, Token: token, Now: cloud.Now}
		r.spec.Region, r.spec.Size = "canada-1", "hyperstack:A6000"
	}
	return r
}

func each(t *testing.T, run func(t *testing.T, r *rig)) {
	for _, name := range names() {
		t.Run(name, func(t *testing.T) { run(t, newRig(t, name)) })
	}
}

// The shared suite runs against exactly the providers that sell machines. A
// lease is proved by its own suite, so it is never silently skipped.
func TestTheAccountSuiteCoversEveryMachineProvider(t *testing.T) {
	var want []string
	leases := 0
	for _, d := range catalog.Implemented() {
		if d.Scope.Lease {
			leases++
			continue
		}
		want = append(want, d.ID)
	}
	if got := names(); !slices.Equal(got, want) {
		t.Errorf("the suite runs %v, and the machines are %v", got, want)
	}
	if leases == 0 {
		t.Error("no lease provider is proved by a suite of its own")
	}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func TestRentAndEndLeavesNothing(t *testing.T) { // [REQ:COMPUTEM-P0-001]
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		made := must[provider.Instance](t)(r.Create(ctx, r.spec))
		if made.Region != r.spec.Region || made.Size != r.spec.Size || !made.CreatedAt.Equal(start) {
			t.Fatalf("made %+v", made)
		}
		mark := must[string](t)(r.Mark(ctx, made.ID))
		if mark != provider.RentalBinding("intent-1", "person@example.test", "request-1") {
			t.Fatalf("mark %q", mark)
		}
		listed := must[[]provider.Instance](t)(r.List(ctx))
		if len(listed) != 1 || listed[0].ID != made.ID || listed[0].Tags["vrooli-intent-id"] != "intent-1" {
			t.Fatalf("listed %+v", listed)
		}
		for _, value := range listed[0].Tags {
			if value == "person@example.test" || value == "request-1" {
				t.Fatal("the owner or the request is visible at the provider")
			}
		}
		owned := must[[]provider.Resource](t)(r.ResourcesOf(ctx, made.ID))
		for _, item := range owned {
			if r.ConfirmGone(ctx, item) == nil {
				t.Fatalf("%v confirmed gone while it exists", item)
			}
		}
		for _, item := range owned {
			if err := r.EndResource(ctx, item); err != nil {
				t.Fatal(err)
			}
			if err := r.ConfirmGone(ctx, item); err != nil {
				t.Fatal(err)
			}
			// The end is asked for again when a reply was lost.
			if err := r.EndResource(ctx, item); err != nil {
				t.Fatalf("ending twice: %v", err)
			}
		}
		if left := must[[]provider.Leftover](t)(r.Leftovers(ctx)); len(left) != 0 {
			t.Fatalf("left %+v", left)
		}
	})
}

// A disk or address a person attached is never the rental's. Detached, it is a
// leftover that only a person ends, by its exact ID.
func TestWhatIsAttachedIsNotTheRentals(t *testing.T) {
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		made := must[provider.Instance](t)(r.Create(ctx, r.spec))
		before := must[[]provider.Resource](t)(r.ResourcesOf(ctx, made.ID))
		disk := provider.Resource{Kind: provider.ResourceDisk, ID: r.cloud.PlantDisk(pretend.Disk{Name: "theirs", Region: r.spec.Region, On: made.ID, GB: 50})}
		r.cloud.PlantAddress(pretend.Address{Region: r.spec.Region, On: made.ID, Floating: true})
		if after := must[[]provider.Resource](t)(r.ResourcesOf(ctx, made.ID)); !slices.Equal(before, after) {
			t.Fatalf("attaching changed what the rental owns from %v to %v", before, after)
		}
		if err := r.EndResource(ctx, disk); !errors.Is(err, provider.ErrStillAttached) {
			t.Fatalf("ended a disk in use: %v", err)
		}
		// It is named before the end, as what will be left after it.
		theirs := must[[]provider.Leftover](t)(r.owner.(provider.AttachedSource).Attached(ctx, made.ID))
		for _, item := range before {
			if err := r.EndResource(ctx, item); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.owner.(provider.AttachedSource).Attached(ctx, made.ID); !errors.Is(err, provider.ErrInstanceNotFound) {
			t.Fatalf("what is on a server that is gone: %v", err)
		}
		left := must[[]provider.Leftover](t)(r.Leftovers(ctx))
		if !slices.EqualFunc(theirs, left, func(a, b provider.Leftover) bool {
			return a.Resource == b.Resource && a.Name == b.Name && a.Bytes == b.Bytes && proto.Equal(a.Monthly, b.Monthly)
		}) {
			t.Fatalf("named %+v before the end, and %+v is left", theirs, left)
		}
		at := slices.IndexFunc(left, func(l provider.Leftover) bool { return l.Resource == disk })
		if at < 0 || left[at].Bytes != 50<<30 {
			t.Fatalf("left %+v", left)
		}
		// Only the providers whose API publishes an address of its own list one
		// as a leftover.
		sells := map[string]bool{"hetzner": true, "digitalocean": true, "vultr": true}[r.Name()]
		if address := slices.ContainsFunc(left, func(l provider.Leftover) bool { return l.Kind == provider.ResourceAddress }); address != sells {
			t.Fatalf("their address: left %+v", left)
		}
		if len(r.cloud.Disks()) != 1 || len(r.cloud.Addresses()) != 1 {
			t.Fatalf("ending the server took %v %v", r.cloud.Disks(), r.cloud.Addresses())
		}
		if known := r.Name() != "shadeform"; known != (left[at].Monthly.GetMicros() > 0) {
			t.Fatalf("price %v", left[at].Monthly)
		}
		if err := r.EndResource(ctx, disk); err != nil || r.ConfirmGone(ctx, disk) != nil {
			t.Fatal("disk not ended", err)
		}
	})
}

// Hetzner takes back an address that is set to go with its server. One that is
// not was brought by the person, or they chose to keep it.
func TestHetznerOwnsOnlyTheAddressThatGoesWithTheServer(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, "hetzner")
	made := must[provider.Instance](t)(r.Create(ctx, r.spec))
	owned := must[[]provider.Resource](t)(r.ResourcesOf(ctx, made.ID))
	if len(owned) != 2 || owned[1].Kind != provider.ResourceAddress {
		t.Fatalf("owned %v", owned)
	}
	r.spec.IPv4 = false
	bare := must[provider.Instance](t)(r.Create(ctx, r.spec))
	r.cloud.PlantAddress(pretend.Address{Region: r.spec.Region, On: bare.ID})
	if owned := must[[]provider.Resource](t)(r.ResourcesOf(ctx, bare.ID)); len(owned) != 1 || owned[0].ID != bare.ID {
		t.Fatalf("owned %v", owned)
	}
}

func TestSlowDeleteIsNotGoneYet(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		r.cloud.DeletesTake(2 * time.Minute)
		made := must[provider.Instance](t)(r.Create(ctx, r.spec))
		server := provider.Resource{Kind: provider.ResourceServer, ID: made.ID}
		if err := r.EndResource(ctx, server); err != nil {
			t.Fatal(err)
		}
		if r.ConfirmGone(ctx, server) == nil {
			t.Fatal("confirmed gone while the provider still lists it")
		}
		r.cloud.Advance(2 * time.Minute)
		if err := r.ConfirmGone(ctx, server); err != nil {
			t.Fatal(err)
		}
	})
}

// Nothing but the provider's own "no such thing" may count as gone.
func TestFailuresNeverReadAsGone(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		made := must[provider.Instance](t)(r.Create(ctx, r.spec))
		server := provider.Resource{Kind: provider.ResourceServer, ID: made.ID}
		must[struct{}](t)(struct{}{}, r.Destroy(ctx, made.ID))
		r.key = "wrong"
		if err := r.ConfirmGone(ctx, server); !errors.Is(err, provider.ErrKeyRefused) {
			t.Fatalf("refused key: %v", err)
		}
		r.key = pretend.FullKey
		for _, status := range []int{403, 429, 500, 503} {
			r.cloud.AddFault(pretend.Fault{Method: "GET", Status: status})
			if r.ConfirmGone(ctx, server) == nil {
				t.Fatalf("HTTP %d read as gone", status)
			}
			r.cloud.ClearFaults()
		}
		r.cloud.AddFault(pretend.Fault{Method: "GET", LoseReply: true})
		if err := r.ConfirmGone(ctx, server); !errors.Is(err, provider.ErrProviderUnavailable) {
			t.Fatalf("lost reply: %v", err)
		}
	})
}

func TestLostCreateReplyIsFoundByItsMark(t *testing.T) {
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		r.cloud.AddFault(pretend.Fault{Method: "POST", Times: 1, LoseReply: true})
		if _, err := r.Create(ctx, r.spec); !errors.Is(err, provider.ErrCreateResponseLost) {
			t.Fatalf("lost reply: %v", err)
		}
		listed := must[[]provider.Instance](t)(r.List(ctx))
		if len(listed) != 1 || listed[0].Tags["vrooli-intent-id"] != "intent-1" {
			t.Fatalf("listed %+v", listed)
		}
	})
}

func TestLostDeleteReplyIsNotALostCreate(t *testing.T) {
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		made := must[provider.Instance](t)(r.Create(ctx, r.spec))
		r.cloud.AddFault(pretend.Fault{Times: 1, Path: made.ID, LoseReply: true, Method: map[bool]string{true: "POST", false: "DELETE"}[r.Name() == "shadeform"]})
		if err := r.Destroy(ctx, made.ID); err == nil || errors.Is(err, provider.ErrCreateResponseLost) {
			t.Fatalf("lost delete: %v", err)
		}
		if err := provider.DestroyAndVerify(ctx, r.owner, made.ID); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSoldOutAndRefusedKeysAreNamed(t *testing.T) {
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		size := r.spec.Size
		if r.Name() == "runpod" {
			size = "NVIDIA GeForce RTX 4090"
		}
		r.cloud.SellOut(size, r.spec.Region, true)
		if _, err := r.Create(ctx, r.spec); !errors.Is(err, provider.ErrSoldOut) || errors.Is(err, provider.ErrCreateResponseLost) {
			t.Fatalf("sold out: %v", err)
		}
		r.cloud.SellOut(size, r.spec.Region, false)
		r.key = pretend.LookKey
		if _, err := r.Create(ctx, r.spec); !errors.Is(err, provider.ErrKeyRefused) {
			t.Fatalf("look key made a server: %v", err)
		}
		if len(r.cloud.Machines()) != 0 {
			t.Fatal("something was made")
		}
	})
}

func TestAServerWithoutOurMarkIsNeverEnded(t *testing.T) {
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		id := r.cloud.Plant(pretend.Machine{Name: "theirs", Size: r.spec.Size, Region: r.spec.Region, Image: "ubuntu-24.04"})
		if err := r.EndResource(ctx, provider.Resource{Kind: provider.ResourceServer, ID: id}); !errors.Is(err, provider.ErrNotOurs) {
			t.Fatalf("ended a stranger's server: %v", err)
		}
		powers := must[provider.KeyPowers](t)(r.ProbeKey(ctx))
		if len(powers.Foreign) != 1 || powers.Foreign[0].ID != id || powers.Look == nil || !*powers.Look {
			t.Fatalf("powers %+v", powers)
		}
		if len(r.cloud.Writes()) != 0 {
			t.Fatalf("wrote %v", r.cloud.Writes())
		}
	})
}

func TestOffersCarryWholePricesAndStock(t *testing.T) { // [REQ:COMPUTEM-P0-001]
	ctx := context.Background()
	want := map[string]struct{ hourly, monthly int64 }{
		// The server and the address it is made with.
		"hetzner":      {8_800, 5_490_000},
		"digitalocean": {35_710, 24_000_000},
		"linode":       {18_000, 12_000_000},
		"vultr":        {12_000, 10_000_000},
		// Two GPUs and 100 GB of disk for an hour.
		"runpod":    {1_380_000 + 13_699, 0},
		"shadeform": {500_000, 0},
	}
	each(t, func(t *testing.T, r *rig) {
		size := r.spec.Size
		if r.Name() == "runpod" {
			size = "NVIDIA GeForce RTX 4090"
		}
		find := func() provider.Offer {
			offers := must[[]provider.Offer](t)(r.Offers(ctx))
			at := slices.IndexFunc(offers, func(o provider.Offer) bool { return o.Size == r.spec.Size && o.Region == r.spec.Region })
			if at < 0 {
				t.Fatalf("no offer for %s", r.spec.Size)
			}
			return offers[at]
		}
		got := find()
		if got.Hourly.GetMicros() != want[r.Name()].hourly || got.Monthly.GetMicros() != want[r.Name()].monthly || got.MemoryBytes == 0 || got.DiskBytes == 0 || got.Cores == 0 || got.BillingUnit == 0 || got.TaxBasis != "before tax" {
			t.Fatalf("offer %+v", got)
		}
		// A provider that does not publish per-size stock leaves it unknown.
		if got.Available == nil {
			if r.Name() != "linode" && r.Name() != "vultr" {
				t.Fatalf("%s publishes no stock and none was expected", r.Name())
			}
			return
		}
		if !*got.Available {
			t.Fatalf("offered but out of stock: %+v", got)
		}
		// DigitalOcean drops a region that has none of a size, so the last
		// region with stock is the one that shows as sold out.
		if r.Name() == "digitalocean" {
			for _, at := range []string{"ams3", "fra1"} {
				r.cloud.SellOut(size, at, true)
			}
		}
		r.cloud.SellOut(size, r.spec.Region, true)
		if got := find(); got.Available == nil || *got.Available {
			t.Fatalf("sold out but offered: %+v", got)
		}
	})
}

func TestSavedImageBringsAServerBack(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	ctx := context.Background()
	for _, name := range []string{"hetzner", "digitalocean"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, name)
			keeper := r.owner.(provider.ImageKeeper)
			made := must[provider.Instance](t)(r.Create(ctx, r.spec))
			saved := must[provider.SavedImage](t)(keeper.SaveImage(ctx, made.ID, "parked-1"))
			if saved = must[provider.SavedImage](t)(keeper.Image(ctx, saved.ID)); saved.Ready {
				t.Fatal("ready before it was made")
			}
			r.cloud.Advance(time.Minute)
			saved = must[provider.SavedImage](t)(keeper.Image(ctx, saved.ID))
			if !saved.Ready || saved.Bytes == 0 || saved.Monthly.GetMicros() == 0 {
				t.Fatalf("saved %+v", saved)
			}
			if told := must[*sharedv1.Money](t)(r.owner.(provider.ImagePricer).ImageMonthly(ctx, saved.Bytes)); !proto.Equal(told, saved.Monthly) {
				t.Fatalf("an image of this size was said to cost %v, and costs %v", told, saved.Monthly)
			}
			must[struct{}](t)(struct{}{}, r.Destroy(ctx, made.ID))
			r.spec.Image = saved.ID
			must[provider.Instance](t)(r.Create(ctx, r.spec))
			if err := keeper.EndImage(ctx, saved.ID); err != nil {
				t.Fatal(err)
			}
			if err := r.ConfirmGone(ctx, provider.Resource{Kind: provider.ResourceImage, ID: saved.ID}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEveryPageIsRead(t *testing.T) { // [REQ:COMPUTEM-P0-001]
	ctx := context.Background()
	each(t, func(t *testing.T, r *rig) {
		for range 230 {
			r.cloud.Plant(pretend.Machine{Name: "one-of-many", Size: r.spec.Size, Region: r.spec.Region})
		}
		if listed := must[[]provider.Instance](t)(r.List(ctx)); len(listed) != 230 {
			t.Fatalf("listed %d", len(listed))
		}
	})
}

func TestShadeformEndsByItselfByDateOrSpend(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(*rig, provider.Instance) error{
		"date": func(r *rig, _ provider.Instance) error { return nil },
		"spend": func(r *rig, m provider.Instance) error {
			return r.owner.(provider.SpendEnder).EndAtSpend(ctx, m.ID, &sharedv1.Money{Currency: "USD", Micros: 1_000_000})
		},
		"later": func(r *rig, m provider.Instance) error {
			return r.owner.(provider.SelfEnder).EndAt(ctx, m.ID, start.Add(5*time.Hour))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "shadeform")
			r.spec.EndAt = start.Add(3 * time.Hour)
			made := must[provider.Instance](t)(r.Create(ctx, r.spec))
			if err := change(r, made); err != nil {
				t.Fatal(err)
			}
			// $1 buys two hours at $0.50.
			ends := map[string]time.Duration{"date": 3 * time.Hour, "spend": 2 * time.Hour, "later": 5 * time.Hour}[name]
			r.cloud.Advance(ends - time.Minute)
			if len(r.cloud.Machines()) != 1 {
				t.Fatal("ended early")
			}
			r.cloud.Advance(time.Minute)
			if len(r.cloud.Machines()) != 0 {
				t.Fatal("still running past its end")
			}
		})
	}
}

func TestChargesMatchTheTimeUsed(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"digitalocean", "runpod"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, name)
			made := must[provider.Instance](t)(r.Create(ctx, r.spec))
			r.cloud.Advance(10 * time.Hour)
			must[struct{}](t)(struct{}{}, r.Destroy(ctx, made.ID))
			r.cloud.Advance(time.Hour)
			charges := must[[]provider.Charge](t)(r.owner.(provider.ChargeSource).Charges(ctx, start, r.cloud.Now()))
			var total int64
			for _, charge := range charges {
				if charge.ID != made.ID || charge.Kind != provider.ResourceServer || charge.Basis != sharedv1.Basis_BASIS_PROVIDER_USAGE {
					t.Fatalf("charge %+v", charge)
				}
				total += charge.Amount.GetMicros()
			}
			want := map[string]int64{"digitalocean": 360_000, "runpod": 13_936_986}[name]
			if off := total - want; off > 20 || off < -20 {
				t.Fatalf("total %d, want %d", total, want)
			}
			if name == "digitalocean" {
				r.cloud.Advance(30 * 24 * time.Hour)
				charges = must[[]provider.Charge](t)(r.owner.(provider.ChargeSource).Charges(ctx, start, r.cloud.Now()))
				if len(charges) != 1 || charges[0].Basis != sharedv1.Basis_BASIS_INVOICE {
					t.Fatalf("after the month closed: %+v", charges)
				}
			}
		})
	}
}

// onDelete runs once, just before the first delete is sent, and keeps the
// clock of the last reply.
type onDelete struct {
	run  func()
	date string
}

func (o *onDelete) RoundTrip(r *http.Request) (*http.Response, error) {
	if run := o.run; run != nil && (r.Method == http.MethodDelete || strings.HasSuffix(r.URL.Path, "/delete")) {
		o.run = nil
		run()
	}
	reply, err := http.DefaultTransport.RoundTrip(r)
	if err == nil {
		o.date = reply.Header.Get("Date")
	}
	return reply, err
}

func TestWhatWentAMomentEarlierIsEnded(t *testing.T) {
	ctx := context.Background()
	for _, row := range rentable.All() {
		if d, ok := catalog.Get(row.ID); ok && d.Scope.Lease {
			// A lease ends by closing, not by a delete the line can hold up.
			continue
		}
		t.Run(row.ID, func(t *testing.T) {
			spec := newRig(t, row.ID).spec
			cloud, base, stop := pretend.Serve(row.ID, func() time.Time { return start })
			defer stop()
			wire := &onDelete{}
			p := row.New(rentable.Parts{BaseURL: base, HTTPClient: &http.Client{Transport: wire}, Now: cloud.Now, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }})
			made := must[provider.Instance](t)(p.Create(ctx, spec))
			wire.run = func() {
				if err := p.Destroy(ctx, made.ID); err != nil {
					t.Error(err)
				}
				cloud.Advance(time.Hour)
			}
			if err := p.(provider.ResourceOwner).EndResource(ctx, provider.Resource{Kind: provider.ResourceServer, ID: made.ID}); err != nil {
				t.Errorf("it had already gone: %v", err)
			}
			if want := cloud.Now().Format(http.TimeFormat); wire.date != want {
				t.Errorf("dated %s by a provider whose clock says %s", wire.date, want)
			}
		})
	}
}

// A provider that injects the key at create needs it registered once and
// reused after that, so nothing is ever added twice.
func TestAnOnboardingKeyIsRegisteredOnce(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"linode", "vultr"} {
		t.Run(name, func(t *testing.T) {
			cloud, base, stop := pretend.Serve(name, func() time.Time { return start })
			defer stop()
			row, ok := rentable.Get(name)
			if !ok {
				t.Fatalf("no row for %s", name)
			}
			p := row.New(rentable.Parts{BaseURL: base, Now: cloud.Now, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }})
			spec := newRig(t, name).spec
			for range 2 {
				if _, err := p.Create(ctx, spec); err != nil {
					t.Fatal(err)
				}
			}
			if keys := cloud.Keys(); len(keys) != 1 {
				t.Fatalf("registered %d keys: %+v", len(keys), keys)
			}
		})
	}
}
