package shopper

import (
	"context"
	"database/sql"
	"deployment-manager/internal/testutil"
	"errors"
	"strings"
	"testing"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

var target = Candidate{App: "hidden-app", Shop: "website", Platform: "linux", Version: "2", Digest: strings.Repeat("a", 64), PreviousVersion: "1", Offer: ramp.ObservedOffer{Currency: "USD", AmountMinor: 800, Interval: "month", Audience: "new"}, Action: "save note", Expected: "Note saved"}

func testDB(t *testing.T) *sql.DB {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	return db
}

type fixture struct {
	checkoutError error
	isolation     Isolation
	observe       func(string, *Observation) error
	calls         int
	disposed      bool
}

func fresh() *fixture {
	return &fixture{isolation: Isolation{Device: "guest", SystemVersion: "Linux", ImageSHA256: strings.Repeat("b", 64), BootID: "first", FreshDisk: true, CleanBrowser: true, HostDenied: true, LANDenied: true, NoHostShares: true, EgressLogged: true}}
}
func (f *fixture) Acquire(context.Context) (Session, Isolation, error) { return f, f.isolation, nil }
func (f *fixture) VerifyTestCheckout(context.Context, Candidate) error { return f.checkoutError }
func (f *fixture) Destroy(context.Context) ([]string, error) {
	f.disposed = true
	return []string{"test.invalid", "tracker.invalid"}, nil
}
func (f *fixture) Observe(_ context.Context, c Candidate, id string) (Observation, error) {
	f.calls++
	o := Observation{Words: "Note saved", Found: true, PriceLink: true, CardField: true, Offer: &ramp.ObservedOffer{Currency: "USD", AmountMinor: 800, Interval: "month", Audience: "new"}, DownloadSHA256: target.Digest, Opened: true, Action: "save note", TestMode: true, TestOrder: true, Unlocked: true, Receipt: true, PreviousVersion: "1", CurrentVersion: "2", Automatic: true, SavedDataKept: true, Cancelled: true, Refunded: true, Removed: true}
	for _, label := range []string{"before", "after"} {
		o.Pictures = append(o.Pictures, ramp.EvidenceReference{ID: id + label, URI: "device-control://" + id + label, Redacted: true, Checksum: strings.Repeat("c", 64)})
	}
	var err error
	if f.observe != nil {
		err = f.observe(id, &o)
	}
	return o, err
}
func check(t *testing.T, s *Service, c Candidate, want bool) {
	t.Helper()
	got, err := s.PassedForOffer(t.Context(), c.App, c.Shop, c.Platform, c.Version, c.Digest, ramp.ListingPrice{MonthlyCents: 800, Audience: "new"})
	if err != nil || got != want {
		t.Fatalf("passed=%v want=%v err=%v", got, want, err)
	}
}
func TestWalkFaults(t *testing.T) {
	faults := []func(*Observation){
		func(o *Observation) { o.PriceLink = false },
		func(o *Observation) { o.DownloadSHA256 = strings.Repeat("f", 64) },
		func(o *Observation) { o.Words = "Saving failed" },
		func(o *Observation) { o.Unlocked = false },
		func(o *Observation) { o.SavedDataKept = false },
		func(o *Observation) { o.Refunded = false },
	}
	for n, fault := range faults {
		t.Run(steps[n], func(t *testing.T) {
			f := fresh()
			f.observe = func(id string, o *Observation) error {
				if id == steps[n] {
					fault(o)
				}
				return nil
			}
			s := New(testDB(t), f)
			r, err := s.Run(t.Context(), target)
			if err != nil {
				t.Fatal(err)
			}
			if !f.disposed || f.calls != n+1 || r.Disposition != ramp.DispositionFailed || r.Steps[n].Decision.Verdict != "turned_back" || r.Walk.Reason == "" {
				t.Fatalf("%+v", r)
			}
			check(t, s, target, false)
		})
	}
}
func TestWalkAdmission(t *testing.T) {
	for _, fail := range []func(*Isolation){
		func(i *Isolation) { i.FreshDisk = false }, func(i *Isolation) { i.CleanBrowser = false }, func(i *Isolation) { i.HostDenied = false }, func(i *Isolation) { i.LANDenied = false }, func(i *Isolation) { i.NoHostShares = false }, func(i *Isolation) { i.EgressLogged = false },
	} {
		f := fresh()
		fail(&f.isolation)
		s := New(testDB(t), f)
		r, err := s.Run(t.Context(), target)
		if err != nil || !f.disposed || f.calls != 0 || r.Disposition != ramp.DispositionUnavailable {
			t.Fatalf("admission failed open: %v %v", r, err)
		}
	}
}
func TestExactCandidateAndFreshness(t *testing.T) {
	db := testDB(t)
	f := fresh()
	s := New(db, f)
	check(t, s, target, false)
	r, err := s.Run(t.Context(), target)
	if err != nil || r.Walk.Destinations[1] != "tracker.invalid" || !f.disposed {
		t.Fatal(err)
	}
	check(t, New(db, nil), target, true)
	other := target
	other.Digest = strings.Repeat("d", 64)
	check(t, s, other, false)
	// A reused boot must fail even across service restart.
	f = fresh()
	r, err = New(db, f).Run(t.Context(), target)
	if err != nil || f.calls != 0 || r.Disposition != ramp.DispositionUnavailable {
		t.Fatal(r, err)
	}
	check(t, s, target, false)
	f.isolation.BootID = "second"
	f.observe = func(string, *Observation) error { return errors.New("unplugged") }
	r, err = New(db, f).Run(t.Context(), target)
	if err != nil || r.Steps[0].Decision.Verdict != "could_not_check" {
		t.Fatal(r, err)
	}
	check(t, s, target, false)
}
func TestMissingUpdateStillLeaves(t *testing.T) {
	c := target
	c.PreviousVersion = ""
	s := New(testDB(t), fresh())
	r, err := s.Run(t.Context(), c)
	if err != nil || r.Steps[4].Decision.Verdict != "not_yet" || r.Steps[5].Disposition != ramp.StepPassed {
		t.Fatal(r, err)
	}
	check(t, s, c, false)
}

func TestNoPurchaseBeforeTestCheckout(t *testing.T) {
	f := fresh()
	f.checkoutError = errors.New("wrong account")
	s := New(testDB(t), f)
	r, err := s.Run(t.Context(), target)
	if err != nil || f.calls != 3 || r.Steps[3].Decision.Verdict != "could_not_check" {
		t.Fatal(r, err)
	}
	check(t, s, target, false)
}

func TestCannotPromoteEditedSummary(t *testing.T) {
	for _, fault := range []struct {
		name string
		edit func(*ramp.JourneyResult)
	}{
		{"legacy summary without measurements", func(r *ramp.JourneyResult) { r.Steps[4].Decision.Measurements = nil }},
		{"missing card field", func(r *ramp.JourneyResult) { r.Steps[0].Decision.Measurements.CardField = false }},
		{"launch warning", func(r *ramp.JourneyResult) { r.Steps[2].Decision.Measurements.Warning = true }},
		{"no unlock", func(r *ramp.JourneyResult) { r.Steps[3].Decision.Measurements.Unlocked = false }},
		{"manual update", func(r *ramp.JourneyResult) { r.Steps[4].Decision.Measurements.Automatic = false }},
		{"wrong update", func(r *ramp.JourneyResult) { r.Steps[4].Decision.Measurements.CurrentVersion = "3" }},
		{"wrong predecessor", func(r *ramp.JourneyResult) { r.Steps[4].Decision.Measurements.PreviousVersion = "another" }},
		{"changed offer on both steps", func(r *ramp.JourneyResult) {
			r.Steps[0].Decision.Offer.TrialDays = 5
			r.Steps[3].Decision.Offer.TrialDays = 5
		}},
		{"same version", func(r *ramp.JourneyResult) { r.Steps[4].Decision.Measurements.PreviousVersion = target.Version }},
		{"lost work", func(r *ramp.JourneyResult) { r.Steps[4].Decision.Measurements.SavedDataKept = false }},
		{"no refund", func(r *ramp.JourneyResult) { r.Steps[5].Decision.Measurements.Refunded = false }},
		{"not removed", func(r *ramp.JourneyResult) { r.Steps[5].Decision.Measurements.Removed = false }},
		{"legacy walk without terms", func(r *ramp.JourneyResult) { r.Steps[0].Decision.Offer = nil }},
		{"trial changed", func(r *ramp.JourneyResult) { r.Steps[3].Decision.Offer.TrialDays = 7 }},
		{"wrong result", func(r *ramp.JourneyResult) { r.Steps[2].ObservedState = "Window opened" }},
		{"missing action", func(r *ramp.JourneyResult) { r.Steps[2].Action = "" }},
		{"wrong capability", func(r *ramp.JourneyResult) { r.Capability = "other" }},
		{"missing capture", func(r *ramp.JourneyResult) { r.Steps[2].AfterCaptureID = "unlinked" }},
		{"overlapping steps", func(r *ramp.JourneyResult) { r.Steps[2].StartedAt = r.CreatedAt }},
		{"model only", func(r *ramp.JourneyResult) { r.Steps[3].Decision.Judge = "model" }},
		{"real card", func(r *ramp.JourneyResult) { r.Steps[3].Decision.Money = "real" }},
		{"raw picture", func(r *ramp.JourneyResult) { r.Steps[1].Evidence[0].Redacted = false }},
		{"missing step", func(r *ramp.JourneyResult) { r.Steps = r.Steps[:5] }},
		{"missing disk disposal", func(r *ramp.JourneyResult) { r.Walk.Destroyed = false }},
	} {
		t.Run(fault.name, func(t *testing.T) {
			s := New(testDB(t), fresh())
			r, err := s.Run(t.Context(), target)
			if err != nil {
				t.Fatal(err)
			}
			fault.edit(r)
			if err = s.finish(t.Context(), r); err != nil {
				t.Fatal(err)
			}
			got, err := s.Latest(t.Context(), target.App, target.Shop, target.Platform, target.Version, target.Digest)
			if err != nil || got == nil || got.Disposition != ramp.DispositionUnavailable || len(got.Steps) != 0 || got.Walk.Reason == "" {
				t.Fatalf("invalid read: %+v %v", got, err)
			}
			check(t, s, target, false)
		})
	}
}

func TestNewerAttemptWinsEvenWhenOlderFinishesLast(t *testing.T) {
	db := testDB(t)
	f := fresh()
	s := New(db, f)
	f.observe = func(id string, _ *Observation) error {
		if id == "finds" {
			_, err := New(db, nil).Run(t.Context(), target)
			return err
		}
		return nil
	}
	r, err := s.Run(t.Context(), target)
	if err != nil || r.Disposition != ramp.DispositionPass {
		t.Fatal(r, err)
	}
	check(t, s, target, false)
}

func TestLinuxAndWebsiteUseIndependentWalks(t *testing.T) {
	c := target
	c.Shop = "linux"
	s := New(testDB(t), fresh())
	if _, err := s.Run(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	check(t, s, c, true)
	check(t, s, target, false)
}

func TestCopiedPassCannotReplaceNewAttempt(t *testing.T) {
	db := testDB(t)
	s := New(db, fresh())
	r, err := s.Run(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE shopper_walks SET id=? WHERE id=?", "retry", r.Walk.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.PassedForOffer(t.Context(), target.App, target.Shop, target.Platform, target.Version, target.Digest, ramp.ListingPrice{MonthlyCents: 800, Audience: "new"}); ok || err == nil {
		t.Fatalf("copied result accepted: %v %v", ok, err)
	}
}

func TestOfferMustMatchAtBothStepsAndAtRelease(t *testing.T) {
	for _, id := range []string{"finds", "pays"} {
		for name, edit := range map[string]func(*ramp.ObservedOffer){
			"price":    func(o *ramp.ObservedOffer) { o.AmountMinor++ },
			"trial":    func(o *ramp.ObservedOffer) { o.TrialDays = 14 },
			"currency": func(o *ramp.ObservedOffer) { o.Currency = "EUR" },
			"interval": func(o *ramp.ObservedOffer) { o.Interval = "year" },
			"audience": func(o *ramp.ObservedOffer) { o.Audience = "all" },
		} {
			t.Run(id+"/"+name, func(t *testing.T) {
				device := fresh()
				device.observe = func(step string, o *Observation) error {
					if id == step {
						edit(o.Offer)
					}
					return nil
				}
				s := New(testDB(t), device)
				r, err := s.Run(t.Context(), target)
				if err != nil || r.Disposition != ramp.DispositionFailed {
					t.Fatal(r, err)
				}
				check(t, s, target, false)
			})
		}
	}
	s := New(testDB(t), fresh())
	if _, err := s.Run(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		price ramp.ListingPrice
		want  bool
	}{
		{ramp.ListingPrice{MonthlyCents: 800, Audience: "all"}, false},
		{ramp.ListingPrice{MonthlyCents: 800, Audience: "new", TrialDays: 7}, false},
		{ramp.ListingPrice{MonthlyCents: 799, Audience: "new"}, false},
		{ramp.ListingPrice{MonthlyCents: 800, Audience: "new", Tax: true}, true},
		{ramp.ListingPrice{MonthlyCents: 800, Audience: "new"}, true},
	} {
		ok, err := s.PassedForOffer(t.Context(), target.App, target.Shop, target.Platform, target.Version, target.Digest, tc.price)
		if err != nil || ok != tc.want {
			t.Fatalf("price=%+v passed=%v err=%v", tc.price, ok, err)
		}
	}
}

func TestHistoryRequiresTheExactDestinationAndFile(t *testing.T) {
	db := testDB(t)
	s := New(db, fresh())
	check := func(c Candidate, want string) {
		t.Helper()
		if got := s.History(t.Context(), c); got != want {
			t.Fatalf("%+v: got %q, want %q", c, got, want)
		}
	}
	check(target, "untried")
	if _, err := s.Run(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	c := target
	c.Digest = "sha256:" + strings.ToUpper(target.Digest)
	check(c, "attempted")
	for _, change := range []func(*Candidate){
		func(c *Candidate) { c.App = "elsewhere" }, func(c *Candidate) { c.Shop = "linux" }, func(c *Candidate) { c.Platform = "windows" }, func(c *Candidate) { c.Version = "3" }, func(c *Candidate) { c.Digest = strings.Repeat("c", 64) },
	} {
		c = target
		change(&c)
		check(c, "untried")
	}
	c.Digest = ""
	check(c, "unknown")
	db.Close()
	check(target, "unknown")
}

func TestVerifiedPredecessorUsesOneOfferAndWalk(t *testing.T) {
	ctx := t.Context()
	s := New(testDB(t), fresh())
	price := ramp.ListingPrice{MonthlyCents: 800, Audience: "new"}
	assertVersion := func(want string) {
		t.Helper()
		got, err := s.VerifiedPredecessor(ctx, target.App, target.Shop, target.Platform, target.Version, target.Digest, price)
		if err != nil || got != want {
			t.Fatalf("previous version = %q, want %q: %v", got, want, err)
		}
	}
	assertVersion("")
	if _, err := s.Run(ctx, target); err != nil {
		t.Fatal(err)
	}
	assertVersion("1")
	price.MonthlyCents++
	assertVersion("")
	price.MonthlyCents--
	retry := fresh()
	retry.isolation.BootID = "retry"
	retry.observe = func(id string, o *Observation) error {
		if id == "updates" {
			o.PreviousVersion = "1.5"
			o.SavedDataKept = false
		}
		return nil
	}
	c := target
	c.PreviousVersion = "1.5"
	if _, err := New(s.db, retry).Run(ctx, c); err != nil {
		t.Fatal(err)
	}
	assertVersion("")
}
