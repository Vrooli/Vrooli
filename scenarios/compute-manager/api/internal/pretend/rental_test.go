package pretend_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/catalog"
	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/rental"
	"compute-manager/internal/rental/rentaltest"
	"compute-manager/internal/store"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/durationpb"
	_ "modernc.org/sqlite"
)

// line is the connection to a provider. From the first change on it loses every
// read, and also that change's reply if asked, until it is mended.
type line struct{ loseReply, down, mended bool }

// registeringKey names the paths a provider registers the onboarding key at.
// Handing over that key is not the rental's create: only the create's reply is
// ever lost, so key registration is not the POST that takes the line down.
var registeringKey = []string{"/account/keys", "/profile/sshkeys", "/ssh-keys"}

func (l *line) RoundTrip(r *http.Request) (*http.Response, error) {
	if l.down && r.Method == http.MethodGet {
		return nil, errors.New("the line dropped")
	}
	reply, err := http.DefaultTransport.RoundTrip(r)
	if r.Method == http.MethodPost && err == nil && !l.mended && !slices.ContainsFunc(registeringKey, func(path string) bool { return strings.HasSuffix(r.URL.Path, path) }) {
		l.down = true
		if l.loseReply {
			reply.Body.Close()
			return nil, errors.New("the line dropped")
		}
	}
	return reply, err
}

// story is one rental by the real engine at a pretend provider.
type story struct {
	*testing.T
	*rental.Engine
	cloud   *pretend.Cloud
	adapter provider.Provider
	line    *line
	at      time.Time
	id      string
}

var renter = rental.Actor{Owner: "me", Everything: true}

func (s *story) apply(c *rentalv1.Change) *rental.Operation {
	s.Helper()
	review := must[*rentalv1.Review](s.T)(s.Review(s.Context(), renter, c))
	op, err := s.Apply(s.Context(), renter, review.Digest, uuid.NewString())
	if err != nil {
		s.Fatalf("%v (%v)", err, review)
	}
	return op
}

// rentBlind rents one and leaves the line down.
func rentBlind(t *testing.T, row rentable.Row, loseReply bool, prepare func(*pretend.Cloud)) *story {
	t.Helper()
	s := &story{T: t, line: &line{loseReply: loseReply}, at: start}
	now := func() time.Time { return s.at }
	cloud, base, stop := pretend.Serve(row.ID, now)
	t.Cleanup(stop)
	s.cloud = cloud
	if prepare != nil {
		prepare(cloud)
	}
	s.adapter = row.New(rentable.Parts{BaseURL: base, HTTPClient: &http.Client{Transport: s.line}, Now: now, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }})
	db := must[*sql.DB](t)(sql.Open("sqlite", filepath.Join(t.TempDir(), "rent.db")+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(OFF)"))
	t.Cleanup(func() { db.Close() })
	for _, schema := range []string{store.Schema(), limit.Schema(), rental.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	s.Engine = &rental.Engine{DB: db, Providers: provider.NewRegistry(s.adapter), Limit: &limit.Gate{DB: db, Now: now}, Accounts: rentaltest.Full{}, Effects: rentaltest.Full{}, Bridge: &rentaltest.Bridge{State: "ONBOARDING_STATE_SUCCEEDED"}, Now: now}
	currency := map[bool]string{true: "EUR", false: "USD"}[row.ID == "hetzner"]
	if err := s.Limit.SetLimit(t.Context(), limit.Money(currency, 100_000_000), "me"); err != nil {
		t.Fatal(err)
	}
	want := newRig(t, row.ID).spec
	s.id = s.apply(&rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: row.ID + "/" + want.Region + "/" + want.Size, Name: "Harbor", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(2 * time.Hour)}}}}).RentalID
	s.pass(5)
	if n := len(cloud.Machines()); n != 1 || !s.line.down {
		t.Fatalf("%d servers, line down: %v", n, s.line.down)
	}
	return s
}

// pass looks once a minute, as often as it matters here.
func (s *story) pass(minutes int) {
	for range minutes {
		if err := s.Tick(s.Context()); err != nil {
			s.Log(err)
		}
		s.at = s.at.Add(time.Minute)
	}
}

// end mends the line and ends the rental early, so no provider ends it on its
// own first.
func (s *story) end() *rentalv1.Receipt {
	s.Helper()
	s.line.down, s.line.mended = false, true
	s.pass(1)
	s.apply(&rentalv1.Change{ComputerId: rental.ComputerID(s.id), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}})
	s.pass(10)
	receipt := must[*rentalv1.Receipt](s.T)(s.Receipt(s.Context(), renter, s.id))
	if !receipt.ReallyGone || len(s.cloud.Machines()) != 0 {
		s.Fatalf("the rental did not end: %v", receipt)
	}
	return receipt
}

// What came with a rental may only be learned long after its start. By then a
// person may have attached a disk full of files to it, or an address of theirs.
func TestWhatAPersonAttachedOutlivesTheRental(t *testing.T) {
	for _, row := range rentable.All() {
		// A lease has no disk or address of its own to attach or leave behind,
		// and no provider-side mark to be found by. Its own suite proves it.
		if d, ok := catalog.Get(row.ID); ok && d.Scope.Lease {
			continue
		}
		// Nothing is rented from a provider of containers: Bridge cannot join one.
		if _, container := row.New(rentable.Parts{}).(provider.Unjoinable); container {
			continue
		}
		for name, loseReply := range map[string]bool{"reads fail": false, "create reply lost": true} {
			t.Run(row.ID+"/"+name, func(t *testing.T) {
				s := rentBlind(t, row, loseReply, nil)
				server := s.cloud.Machines()[0]
				theirs := []provider.ResourceKind{provider.ResourceDisk}
				s.cloud.PlantDisk(pretend.Disk{Name: "family photos", Region: server.Region, On: server.ID, GB: 100})
				// RunPod and Shadeform have no addresses of their own to attach.
				if row.ID == "hetzner" || row.ID == "digitalocean" {
					s.cloud.PlantAddress(pretend.Address{Region: server.Region, On: server.ID, Floating: true})
					theirs = append(theirs, provider.ResourceAddress)
				}
				receipt := s.end()
				if disks := s.cloud.Disks(); len(disks) != 1 || disks[0].Name != "family photos" {
					t.Errorf("their disk was deleted with the rental: %+v", disks)
				}
				var kinds []provider.ResourceKind
				for _, l := range must[[]provider.Leftover](t)(s.adapter.(provider.LeftoverSource).Leftovers(t.Context())) {
					kinds = append(kinds, l.Kind)
					if slices.ContainsFunc(receipt.Gone, func(g *rentalv1.GoneFact) bool { return g.ProviderResourceId == l.ID }) {
						t.Errorf("the receipt calls %s %s gone", l.Kind, l.ID)
					}
				}
				if !slices.Equal(kinds, theirs) {
					t.Errorf("left over: %v, want %v", kinds, theirs)
				}
			})
		}
	}
}

// The address our own create made is ours, also when it is not set to go with
// its server. The create answer names it, before anyone can change anything.
func TestAnAddressThatStaysBehindIsEndedWithItsRental(t *testing.T) {
	row, _ := rentable.Get("hetzner")
	s := rentBlind(t, row, false, (*pretend.Cloud).KeepAddresses)
	ours := s.cloud.Addresses()
	if len(ours) != 1 || ours[0].AutoDelete {
		t.Fatalf("made with %+v", ours)
	}
	s.cloud.PlantAddress(pretend.Address{Region: ours[0].Region})
	receipt := s.end()
	if !slices.ContainsFunc(receipt.Gone, func(g *rentalv1.GoneFact) bool {
		return g.Kind == string(provider.ResourceAddress) && g.ProviderResourceId == ours[0].ID && g.ConfirmedGoneAt != nil
	}) {
		t.Errorf("not confirmed gone: %v", receipt.Gone)
	}
	if left := s.cloud.Addresses(); len(left) != 1 || left[0].ID == ours[0].ID {
		t.Errorf("want only the person's own address left, got %+v", left)
	}
}
