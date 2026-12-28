package costs_test

import (
	"context"
	"database/sql"
	"errors"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"math"
	"math/big"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"compute-manager/internal/accounts"
	"compute-manager/internal/costs"
	"compute-manager/internal/limit"
	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/clouds"
	"compute-manager/internal/provider/digitalocean"
	"compute-manager/internal/rates"
	"compute-manager/internal/reconcile"
	"compute-manager/internal/store"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	_ "modernc.org/sqlite"
)

const (
	do      = "digitalocean"
	hetzner = "hetzner"
	gb      = 1 << 30

	count = sharedv1.Basis_BASIS_OUR_COUNT
	usage = sharedv1.Basis_BASIS_PROVIDER_USAGE
	bill  = sharedv1.Basis_BASIS_INVOICE
)

var (
	ctx   = context.Background()
	start = time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	big1  = provider.Offer{Region: "nyc3", Size: "s-2vcpu-4gb"}
)

type keys map[string]string

func (k keys) Resolve(_ context.Context, field string) (string, error) { return k[field], nil }
func (k keys) Configured(_ context.Context, field string) (bool, error) {
	return k[field] != "", nil
}

type rentals []reconcile.Rented

func (r *rentals) Rented(context.Context) ([]reconcile.Rented, error) {
	return slices.Clone([]reconcile.Rented(*r)), nil
}

func (r *rentals) OutOfSight(context.Context, string, []string) ([]*rentalv1.Consequence, error) {
	return nil, nil
}

// fixed is a rate that never changes, or none at all.
type fixed struct{ euro *big.Rat }

func (fixed) Refresh(context.Context) error { return nil }
func (f fixed) On(_ context.Context, _ time.Time, from, to string) (*big.Rat, error) {
	switch {
	case from == to:
		return big.NewRat(1, 1), nil
	case f.euro != nil && from == "EUR" && to == "USD":
		return f.euro, nil
	}
	return nil, rates.ErrUnknown
}

type promises struct{ actual map[string]*sharedv1.Money }

func (promises) Currency(context.Context) (string, error) { return "USD", nil }
func (p promises) SetActual(_ context.Context, id string, m *sharedv1.Money) error {
	p.actual[id] = m
	return nil
}

type readings struct {
	hours map[string]map[time.Time]bool
	habit map[string]costs.Habit
}

func (r readings) Hours(_ context.Context, id string, _, _ time.Time) (map[time.Time]bool, error) {
	return r.hours[id], nil
}
func (r readings) Habit(_ context.Context, id string) (costs.Habit, error) { return r.habit[id], nil }

type quiet map[string]bool

func (q quiet) NeverSuggest(context.Context) (map[string]bool, error) { return q, nil }

type rig struct {
	*costs.Service
	accounts *accounts.Service
	clouds   map[string]*pretend.Cloud
	rentals  *rentals
	promises promises
	db       *sql.DB
	// owner is the person at the provider's own site.
	owner *digitalocean.Provider
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "costs.db")+"?_pragma=synchronous(off)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(accounts.Schema() + reconcile.Schema() + costs.Schema() + store.Schema()); err != nil {
		t.Fatal(err)
	}
	r := &rig{clouds: map[string]*pretend.Cloud{}, rentals: &rentals{}, promises: promises{map[string]*sharedv1.Money{}}, db: db}
	bases := map[string]string{}
	for _, name := range pretend.Providers() {
		cloud, base, stop := pretend.Serve(name, func() time.Time { return start })
		t.Cleanup(stop)
		r.clouds[name], bases[name] = cloud, base
	}
	now := r.clouds[do].Now
	r.owner = &digitalocean.Provider{BaseURL: bases[do], Now: now, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }}
	r.accounts = &accounts.Service{Repo: accounts.NewRepository(db), Keys: keys{"digitalocean-look-token": pretend.LookKey, "hetzner-look-token": pretend.LookKey}, Rentals: r.rentals, Now: now}
	adapters, err := clouds.New(clouds.Options{Token: r.accounts.Token, BaseURLs: bases, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	r.accounts.Providers = provider.NewRegistry(adapters...)
	r.accounts.Reconcile = &reconcile.Service{DB: db, Providers: r.accounts.Providers, Rentals: r.rentals, Now: now}
	r.Service = &costs.Service{DB: db, Providers: r.accounts.Providers, Rentals: r.rentals, Reconcile: r.accounts.Reconcile, Accounts: r.accounts, Prices: r.accounts, Rates: fixed{}, Limit: r.promises, Now: now}
	return r
}

func (r *rig) advance(d time.Duration) {
	for _, c := range r.clouds {
		c.Advance(d)
	}
}

func (r *rig) look(t *testing.T, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if _, err := r.accounts.Connect(ctx, id, accountsv1.Permission_PERMISSION_LOOK); err != nil {
			t.Fatal(err)
		}
		if a, _, err := r.accounts.Check(ctx, id); err != nil || a.KeyState != "ok" {
			t.Fatalf("%v %v", a, err)
		}
	}
}

func (r *rig) refresh(t *testing.T) {
	t.Helper()
	if err := r.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) month(t *testing.T, month string) *costsv1.GetMonthResponse {
	t.Helper()
	m, err := r.Month(ctx, month)
	if err != nil {
		t.Fatal(err)
	}
	addsUp(t, m)
	return m
}

// addsUp holds for every month there is: days, rows and shares all come to the
// same total.
func addsUp(t *testing.T, m *costsv1.GetMonthResponse) {
	t.Helper()
	var days, unused, shares, rows int64
	for _, d := range m.Days {
		days += d.Used.Micros + d.Unused.Micros
		unused += d.Unused.Micros
		for _, s := range d.Shares {
			shares += s.Cost.Micros
		}
	}
	for _, r := range m.Rows {
		if r.SoFar.Currency == m.SoFar.Currency {
			rows += r.SoFar.Micros
		}
	}
	if days != m.SoFar.Micros || shares != days || rows != days || unused != m.Unused.GetMicros() {
		t.Errorf("total %d, days %d, shares %d, rows %d; unused %d of %d", m.SoFar.Micros, days, shares, rows, unused, m.Unused.GetMicros())
	}
	if m.Likely.Micros < m.SoFar.Micros {
		t.Errorf("likely %d is under what was already spent, %d", m.Likely.Micros, m.SoFar.Micros)
	}
}

func rented(id, server string, price limit.Price, from, until time.Time) reconcile.Rented {
	live := until.IsZero() || until.After(from) && until.After(start.AddDate(1, 0, 0))
	r := reconcile.Rented{ID: id, Name: id, Provider: do, Live: live, Kept: until.IsZero(), ServerID: server, Offer: big1, StartedAt: from,
		Costs: []limit.Commitment{{ID: id + "-1", RentalID: id, Price: price, From: from, Until: until, Open: live}}}
	if !live {
		r.EndedAt = until
	}
	return r
}

func dollars(hourly, monthly int64) limit.Price {
	return limit.Price{Currency: "USD", HourlyMicros: hourly, MonthlyMicros: monthly, Unit: time.Second, Minimum: time.Minute}
}

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if math.Abs(got-want) > want*within {
		t.Errorf("%s: %.4f, want %.4f within %.1f%%", what, got, want, within*100)
	}
}

func row(m *costsv1.GetMonthResponse, id string) *costsv1.CostRow {
	i := slices.IndexFunc(m.Rows, func(r *costsv1.CostRow) bool { return r.Id == id })
	if i < 0 {
		return nil
	}
	return m.Rows[i]
}

// Our own count of a month, before the provider said anything, comes out
// within two percent of the bill that follows. Then the bill takes its place.
func TestOurCountMatchesTheBill(t *testing.T) { // [REQ:COMPUTEM-P1-005]
	r := newRig(t)
	cloud := r.clouds[do]
	kept := cloud.Plant(pretend.Machine{Name: "site", Size: "s-2vcpu-4gb", Region: "nyc3"})
	short := cloud.Plant(pretend.Machine{Name: "render", Size: "s-2vcpu-4gb", Region: "nyc3"})
	cloud.Plant(pretend.Machine{Name: "old-blog", Size: "s-1vcpu-1gb", Region: "ams3"})
	cloud.PlantDisk(pretend.Disk{Name: "data", Region: "nyc3", GB: 100})
	price := dollars(35_710, 24_000_000)
	*r.rentals = rentals{rented("site", kept, price, start, time.Time{}), rented("render", short, price, start, start.Add(50*time.Hour))}
	r.advance(50 * time.Hour)
	if err := r.owner.Destroy(ctx, short); err != nil {
		t.Fatal(err)
	}
	r.look(t, do)

	// To the end of November, UTC, and a day over.
	r.advance(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).Sub(cloud.Now()))
	before := r.month(t, "2026-11")
	if before.Rows[0].Basis != count || before.CheckedThrough != "" {
		t.Fatalf("nothing was read yet: %v", before)
	}
	r.refresh(t)
	after := r.month(t, "2026-11")
	near(t, "the month", float64(before.SoFar.Micros), float64(after.SoFar.Micros), 0.02)
	for _, id := range []string{"rental:site", "hourly"} {
		near(t, id, float64(row(before, id).SoFar.Micros), float64(row(after, id).SoFar.Micros), 0.02)
		if got := row(after, id).Basis; got != bill {
			t.Errorf("%s still rests on %v", id, got)
		}
	}
	if after.CheckedThrough != "2026-11-30" || after.Likely.Micros != after.SoFar.Micros {
		t.Errorf("checked through %q, likely %v", after.CheckedThrough, after.Likely)
	}
	if paid := r.promises.actual["render-1"]; paid == nil || paid.Micros != row(after, "hourly").SoFar.Micros {
		t.Errorf("the limit was told %v", paid)
	}

	december := r.month(t, "")
	if site := row(december, "rental:site"); site == nil || site.Basis != usage || row(december, "hourly") != nil {
		t.Errorf("this month: %v", december.Rows)
	}
}

// The same hour belongs to October in New York and to November in UTC.
func TestDaysAndMonthsFollowThePerson(t *testing.T) {
	from := time.Date(2026, 11, 1, 2, 0, 0, 0, time.UTC)
	fourHours := rentals{rented("night", "1", dollars(1_000_000, 0), from, from.Add(4*time.Hour))}

	inZone(t, "UTC", func(t *testing.T) {
		r := newRig(t)
		*r.rentals = fourHours
		if m := r.month(t, "2026-11"); m.SoFar.Micros != 4_000_000 || m.Days[0].Used.Micros != 4_000_000 {
			t.Errorf("November: %v", m.SoFar)
		}
		for _, bad := range []string{"2026-12", "November"} {
			if _, err := r.Month(ctx, bad); !errors.Is(err, costs.ErrInput) {
				t.Errorf("%v: %v", bad, err)
			}
		}
	})
	inZone(t, "America/New_York", func(t *testing.T) {
		r := newRig(t)
		*r.rentals = fourHours
		// Midnight in New York is 04:00 UTC that day.
		october, november := r.month(t, "2026-10"), r.month(t, "2026-11")
		if october.SoFar.Micros != 2_000_000 || october.Days[30].Date != "2026-10-31" || october.Days[30].Used.Micros != 2_000_000 {
			t.Errorf("October: %v", october.SoFar)
		}
		if november.SoFar.Micros != 2_000_000 || november.Days[0].Used.Micros != 2_000_000 || november.Days[1].Used.Micros != 0 {
			t.Errorf("November: %v", november.SoFar)
		}
		// Clocks go back that day, so it has 25 hours.
		*r.rentals = rentals{rented("week", "1", dollars(1_000_000, 0), from.AddDate(0, 0, -5), from.AddDate(0, 0, 5))}
		if m := r.month(t, "2026-11"); m.Days[0].Used.Micros != 25_000_000 || m.Days[1].Used.Micros != 24_000_000 {
			t.Errorf("the long day: %v, then %v", m.Days[0].Used, m.Days[1].Used)
		}
	})
	// Half an hour off the hour, and today ends now.
	inZone(t, "Asia/Kolkata", func(t *testing.T) {
		if m := newRig(t).month(t, ""); len(m.Days) != 10 || m.Days[9].Date != "2026-11-10" {
			t.Errorf("today: %v", m.Days)
		}
	})
}

func TestLikelyCountsWhatIsPromised(t *testing.T) {
	r := newRig(t)
	price := dollars(100_000, 30_000_000)
	*r.rentals = rentals{
		rented("kept", "1", price, start.Add(-10*time.Hour), time.Time{}),
		{ID: "hours", Name: "hours", Provider: do, Live: true, ServerID: "2", Costs: []limit.Commitment{{ID: "h", Price: dollars(1_000_000, 0), From: start.Add(-time.Hour), Until: start.Add(3 * time.Hour), Open: true}}},
		// Its end is past and nobody confirmed it.
		{ID: "stuck", Name: "stuck", Provider: do, Live: true, StillCharging: true, ServerID: "3", Costs: []limit.Commitment{{ID: "s", Price: dollars(1_000_000, 0), From: start.Add(-5 * time.Hour), Until: start.Add(-3 * time.Hour), Open: true}}},
	}
	m := r.month(t, "")
	if m.SoFar.Micros != 1_000_000+1_000_000+5_000_000 || row(m, "rental:stuck").State != "still_charging" {
		t.Errorf("so far %v", m.SoFar)
	}
	// The kept one reaches its monthly price and no more.
	if m.Likely.Micros != 30_000_000+4_000_000+5_000_000 {
		t.Errorf("likely %v", m.Likely)
	}
}

// The image a computer will be parked as is only promised until it is there.
func TestAPromisedImageIsAheadAndNotSpent(t *testing.T) {
	r := newRig(t)
	site := rented("site", "1", dollars(100_000, 30_000_000), start.Add(-10*time.Hour), time.Time{})
	*r.rentals = rentals{site}
	before := r.month(t, "")
	site.Costs = append(site.Costs, limit.Commitment{ID: "image", RentalID: "site", Price: limit.Price{Currency: "USD", MonthlyMicros: 5_000_000, Shared: true}, Open: true})
	*r.rentals = rentals{site}
	after := r.month(t, "")
	if after.SoFar.Micros != before.SoFar.Micros || row(after, "rental:site").Monthly.GetMicros() != 30_000_000 {
		t.Errorf("spent %v, was %v; a month costs %v", after.SoFar, before.SoFar, row(after, "rental:site").Monthly)
	}
	if after.Likely.Micros <= before.Likely.Micros {
		t.Errorf("likely %v, was %v", after.Likely, before.Likely)
	}
}

// Until the provider has made the server it is promised, not spent. Else the
// month would go down again when it never starts.
func TestNothingIsSpentBeforeTheServerExists(t *testing.T) {
	r := newRig(t)
	*r.rentals = rentals{rented("asked", "", dollars(36_000, 24_000_000), start.Add(-time.Hour), time.Time{})}
	if m := r.month(t, ""); m.SoFar.GetMicros() != 0 {
		t.Errorf("spent %d on a server nobody has made", m.SoFar.GetMicros())
	}
}

func TestDisconnectingAndReturningGivesTheSameBill(t *testing.T) {
	r := newRig(t)
	cloud := r.clouds[do]
	cloud.Plant(pretend.Machine{Name: "old-blog", Size: "s-2vcpu-4gb", Region: "nyc3"})
	cloud.PlantDisk(pretend.Disk{Name: "data", Region: "nyc3", GB: 100})
	r.look(t, do)
	r.advance(5 * 24 * time.Hour)
	r.refresh(t)
	left := r.month(t, "")
	if _, err := r.accounts.Disconnect(ctx, do); err != nil {
		t.Fatal(err)
	}
	r.advance(3 * 24 * time.Hour)
	r.refresh(t)
	away := r.month(t, "")
	near(t, "while away", float64(away.SoFar.Micros), float64(left.SoFar.Micros), 0.005)
	if away.Likely.Micros != away.SoFar.Micros || len(away.Savings) != 0 || len(away.Problems) != 0 || row(away, "found:digitalocean/"+cloud.Machines()[0].ID).Monthly != nil {
		t.Errorf("it is out of sight, but the page says %v", away)
	}
	r.look(t, do)
	r.refresh(t)
	back := r.month(t, "")

	stayed := newRig(t)
	stayed.clouds[do].Plant(pretend.Machine{Name: "old-blog", Size: "s-2vcpu-4gb", Region: "nyc3"})
	stayed.clouds[do].PlantDisk(pretend.Disk{Name: "data", Region: "nyc3", GB: 100})
	stayed.look(t, do)
	stayed.advance(8 * 24 * time.Hour)
	stayed.refresh(t)
	if want := stayed.month(t, ""); back.SoFar.Micros != want.SoFar.Micros || back.Likely.Micros != want.Likely.Micros {
		t.Errorf("after coming back %v, likely %v; had it stayed %v, likely %v", back.SoFar, back.Likely, want.SoFar, want.Likely)
	}
}

func TestAnotherCurrency(t *testing.T) { // [REQ:COMPUTEM-P1-005]
	r := newRig(t)
	r.clouds[hetzner].Plant(pretend.Machine{Name: "blog", Size: "cx23", Region: "fsn1"})
	*r.rentals = rentals{rented("box", "1", dollars(1_000_000, 0), start, start.Add(2*time.Hour))}
	r.look(t, hetzner)
	r.advance(24 * time.Hour)

	apart := r.month(t, "")
	if apart.Converted || apart.SoFar.Micros != 2_000_000 || len(apart.Apart) != 1 || apart.Apart[0].Currency != "EUR" || apart.Apart[0].Micros <= 0 {
		t.Fatalf("with no rate: %v, apart %v", apart.SoFar, apart.Apart)
	}
	euros := apart.Apart[0].Micros
	if blog := apart.Rows[len(apart.Rows)-1]; blog.SoFar.Currency != "EUR" || blog.SoFar.Micros != euros {
		t.Errorf("its row: %v", blog)
	}

	r.Rates = fixed{big.NewRat(2, 1)}
	m := r.month(t, "")
	if !m.Converted || len(m.Apart) != 0 {
		t.Fatalf("with a rate: %v", m)
	}
	near(t, "converted", float64(m.SoFar.Micros-2_000_000), float64(2*euros), 0.0001)
	by, err := r.ByProvider(ctx)
	if err != nil || by[hetzner].GetCurrency() != "USD" || by[hetzner].Micros+by[do].Micros != m.SoFar.Micros {
		t.Errorf("%v %v", by, err)
	}
}

func TestAnOutageKeepsTheLastFigures(t *testing.T) { // [REQ:COMPUTEM-P1-005]
	r := newRig(t)
	cloud := r.clouds[do]
	cloud.Plant(pretend.Machine{Name: "blog", Size: "s-2vcpu-4gb", Region: "nyc3"})
	r.look(t, do)
	r.advance(24 * time.Hour)
	r.refresh(t)
	good := cloud.Now()
	r.advance(24 * time.Hour)
	cloud.AddFault(pretend.Fault{Status: 503})
	if r.Refresh(ctx) == nil {
		t.Fatal("an outage passed for a good read")
	}
	m := r.month(t, "")
	if len(m.Problems) != 1 || m.Problems[0].Source != do || !m.Problems[0].LastGoodAt.AsTime().Equal(good) || m.CheckedThrough != "2026-11-11" {
		t.Fatalf("%v, checked through %q", m.Problems, m.CheckedThrough)
	}
	near(t, "the day nobody could read is counted here", float64(m.SoFar.Micros), 48*35_710, 0.02)
	if m.Rows[0].Basis != count || m.Days[9].Basis != usage {
		t.Errorf("row %v, first day %v", m.Rows[0].Basis, m.Days[9].Basis)
	}
}

func TestNothingYet(t *testing.T) {
	r := newRig(t)
	if m := r.month(t, ""); !m.NothingConnected || m.SoFar.Micros != 0 || m.Unused != nil {
		t.Fatalf("%v", m)
	}
	r.look(t, do)
	if m := r.month(t, ""); m.NothingConnected {
		t.Fatal("a provider is connected")
	}
}

func idle(days int) *int { return &days }

func TestUnusedNeedsReadings(t *testing.T) { // [REQ:COMPUTEM-P1-006]
	r := newRig(t)
	price := dollars(1_000_000, 0)
	*r.rentals = rentals{rented("read", "1", price, start, time.Time{}), rented("unread", "2", price, start, time.Time{})}
	r.advance(6 * time.Hour)
	if m := r.month(t, ""); m.Unused != nil || m.Rows[0].Unused != nil {
		t.Fatal("nobody can say what was unused")
	}
	hours := map[time.Time]bool{}
	for h := range 4 {
		hours[start.Add(time.Duration(h)*time.Hour)] = h == 0
	}
	r.Usage = readings{hours: map[string]map[time.Time]bool{"rental:read": hours}}
	m := r.month(t, "")
	if m.Unused.GetMicros() != 3_000_000 || row(m, "rental:read").Unused.GetMicros() != 3_000_000 || row(m, "rental:unread").Unused != nil {
		t.Errorf("unused %v, rows %v", m.Unused, m.Rows)
	}
}

func kinds(m *costsv1.GetMonthResponse) map[string]string {
	out := map[string]string{}
	for _, s := range m.Savings {
		out[s.SubjectId] = s.Kind
	}
	return out
}

func TestSavingsNeedEvidence(t *testing.T) { // [REQ:COMPUTEM-P1-006]
	r := newRig(t)
	price := dollars(35_710, 24_000_000)
	r.look(t, do)
	offers, err := r.accounts.Offers(ctx, do)
	if err != nil {
		t.Fatal(err)
	}
	now := offers[slices.IndexFunc(offers, func(o provider.Offer) bool { return o.Region == "nyc3" && o.Size == "s-2vcpu-4gb" })]
	kept := func(id string, p limit.Price) reconcile.Rented {
		one := rented(id, id, p, start, time.Time{})
		one.Offer = now
		return one
	}
	site := kept("site", price)
	site.Deployment = true
	*r.rentals = rentals{kept("idle", price), kept("roomy", price), kept("busy", price), kept("cheap", dollars(20_000, 14_000_000)), kept("quiet", price), kept("new", price), site}
	low := costs.Habit{Days: 30, IdleDays: idle(0), Cores: .4, MemoryBytes: gb / 2, DiskBytes: 5 * gb}
	high, short, unused := low, low, low
	high.Cores, short.Days, unused.IdleDays = 1.9, 10, idle(12)
	r.Usage = readings{habit: map[string]costs.Habit{"rental:idle": unused, "rental:roomy": low, "rental:busy": high, "rental:cheap": low, "rental:quiet": unused, "rental:new": short, "rental:site": unused}}
	r.Preferences = quiet{"rental:quiet": true}
	r.advance(time.Hour)

	m := r.month(t, "")
	if got := kinds(m); len(got) != 2 || got["rental:idle"] != "unused_computer" || got["rental:roomy"] != "smaller" {
		t.Fatalf("savings %v", got)
	}
	for _, s := range m.Savings {
		if s.Change.GetComputerId() != s.SubjectId {
			t.Errorf("nothing to review for %v", s)
		}
	}
	smaller := m.Savings[1]
	if smaller.Change.GetMoveToSmaller().GetOfferId() != "digitalocean/nyc3/s-1vcpu-1gb" || smaller.Monthly.Micros != 18_000_000 || smaller.Evidence[0].SmallerHas != 1 {
		t.Errorf("%v", smaller)
	}
	if len(m.Keep) != 1 || m.Keep[0].ComputerId != "rental:cheap" || m.Keep[0].Pays.Micros != 14_000_000 || m.Keep[0].Today.Micros != 24_000_000 {
		t.Errorf("keep %v", m.Keep)
	}

	r.Usage = nil
	if m := r.month(t, ""); len(m.Savings) != 0 {
		t.Errorf("advice without readings: %v", m.Savings)
	}
}

// Only what can really be deleted here is offered. Anything else says what it
// costs and where its owner deletes it.
func TestLeftovers(t *testing.T) {
	r := newRig(t)
	cloud := r.clouds[do]
	cloud.PlantDisk(pretend.Disk{Name: "our-disk", Region: "nyc3", GB: 100})
	cloud.PlantImage(pretend.Image{Name: "our-image", GB: 50, Region: "nyc3"})
	r.look(t, do)
	found, err := r.accounts.Reconcile.Found(ctx, do)
	if err != nil || len(found) != 2 {
		t.Fatalf("%v %v", found, err)
	}
	old := rented("old", "9", dollars(1_000_000, 0), start.Add(-3*time.Hour), start.Add(-time.Hour))
	old.Resources = []provider.Resource{found[0].Resource, found[1].Resource}
	*r.rentals = rentals{old}
	cloud.PlantDisk(pretend.Disk{Name: "their-disk", Region: "nyc3", GB: 10})
	cloud.PlantImage(pretend.Image{Name: "their-backup", GB: 10, Region: "nyc3"})
	r.look(t, do)
	r.advance(24 * time.Hour)
	m := r.month(t, "")
	savings := map[string]*costsv1.Saving{}
	for _, s := range m.Savings {
		savings[s.SubjectName] = s
	}
	if len(savings) != 3 || savings["their-backup"] != nil {
		t.Fatalf("a person's own image may be a backup: %v", m.Savings)
	}
	image := savings["our-image"]
	if got := image.GetChange().GetDeleteLeftover().GetLeftoverId(); got == "" || got != image.GetSubjectId() || !image.Evidence[0].EndedAt.AsTime().Equal(old.EndedAt) {
		t.Errorf("%v", image)
	}
	for name, why := range map[string]string{"our-disk": "its files cannot be copied first", "their-disk": "we did not rent it"} {
		saving := savings[name]
		if saving.GetChange() != nil {
			t.Errorf("offers to delete %s, and %s: %v", name, why, saving)
		}
		at := slices.IndexFunc(m.Rows, func(row *costsv1.CostRow) bool { return row.Id == saving.GetSubjectId() })
		if at < 0 || m.Rows[at].ProviderUrl != "https://cloud.digitalocean.com/volumes" || m.Rows[at].Monthly.GetMicros() == 0 {
			t.Errorf("a person needs the price of %s and where to delete it: %v", name, m.Rows)
		}
	}
	old.Deployment = true
	*r.rentals = rentals{old}
	if m := r.month(t, ""); len(m.Savings) != 1 {
		t.Errorf("a deployment's leftovers are not ours to advise about: %v", m.Savings)
	}
}

// Nothing uses a leftover, so no readings are needed to say it is unused.
func TestALeftoverIsUnusedSinceItWasLastInUse(t *testing.T) {
	r := newRig(t)
	cloud := r.clouds[do]
	r.look(t, do)
	server := cloud.Plant(pretend.Machine{Name: "shop", Size: "s-2vcpu-4gb", Region: "nyc3"})
	cloud.PlantDisk(pretend.Disk{Name: "photos", Region: "nyc3", GB: 100, On: server})
	r.look(t, do)
	r.advance(24 * time.Hour)
	if err := r.owner.Destroy(ctx, server); err != nil {
		t.Fatal(err)
	}
	r.look(t, do)
	r.advance(24 * time.Hour)
	m := r.month(t, "")
	at := slices.IndexFunc(m.Rows, func(row *costsv1.CostRow) bool { return row.Name == "photos" })
	if at < 0 {
		t.Fatalf("%v", m.Rows)
	}
	disk := m.Rows[at]
	if disk.Unused.GetMicros() == 0 || m.Unused.GetMicros() != disk.Unused.GetMicros() {
		t.Fatalf("unused %v of %v, month %v", disk.Unused, disk.SoFar, m.Unused)
	}
	near(t, "the day in use is not counted as unused", float64(disk.Unused.Micros)/float64(disk.SoFar.Micros), .5, .02)
}
