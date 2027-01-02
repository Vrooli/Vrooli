//go:build compute_qualification

package instance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"compute-manager/internal/integration"
	"compute-manager/internal/meter"
	"compute-manager/internal/rental"
	"compute-manager/internal/rental/rentaltest"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/durationpb"
)

// paidWithCredit is an account whose rentals Vrooli credit pays for.
type paidWithCredit struct{ rentaltest.Full }

func (paidWithCredit) Account(context.Context, string) (rental.Account, error) {
	return rental.Account{Name: "Fake", Permission: accountsv1.Permission_PERMISSION_RENT, Payer: sharedv1.Payer_PAYER_VROOLI_CREDIT}, nil
}

// The business suite's own test starts this one. It brings a throwaway
// subscription for sixty minutes and loses the first reply to every change.
func TestSubscriptionComputeAdmissionJourney(t *testing.T) {
	base := os.Getenv("VROOLI_COMPUTE_QUOTA_JOURNEY")
	if base == "" {
		t.Skip("the business suite's compute quota journey starts this")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("needs a test server on this computer")
	}
	var fixture struct{ Subject, Session string }
	if err := json.NewDecoder(os.Stdin).Decode(&fixture); err != nil || fixture.Subject == "" || fixture.Session == "" {
		t.Fatal("needs the test's own session")
	}
	const owner = "operator"
	credits := &integration.LPBSCredits{
		BaseURL:  base,
		Bindings: []authn.OwnerBinding{{Source: identity.SourceConsumerAccessToken, Subject: fixture.Subject, CanonicalSubject: owner}},
		Token:    func(context.Context) (string, error) { return fixture.Session, nil },
		Client:   &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}},
	}
	spare := func(minutes int64) bool {
		t.Helper()
		err := credits.CheckComputeMinutes(t.Context(), fixture.Subject, minutes)
		if err != nil && !errors.Is(err, meter.ErrInsufficientCredits) {
			t.Fatal(err)
		}
		return err == nil
	}

	w := rentaltest.New(t)
	w.Accounts, w.Credits, w.CreditWindow, w.Now = paidWithCredit{}, credits, 8*time.Second, nil
	w.Fake.Now, w.Fake.Sells[0].BillingUnit = time.Now, time.Minute
	person := rental.Actor{Owner: owner, Everything: true}
	apply := func(change *rentalv1.Change, key string) *rental.Operation {
		t.Helper()
		seen, err := w.Review(t.Context(), person, change)
		if err != nil {
			t.Fatal(err)
		}
		op, err := w.Apply(t.Context(), person, seen.GetDigest(), key)
		if err != nil {
			t.Fatalf("%v (%s)", err, seen.GetGateReason())
		}
		if err := w.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		return op
	}
	id := apply(&rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: rentaltest.Offer, Name: "paid", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(time.Hour)}}}}, "subscription-rent-1").RentalID
	if r, err := w.Rental(t.Context(), person, id); err != nil || r.State != rental.On || r.CreditMinutes != 60 {
		t.Fatalf("%+v %v", r, err)
	}
	hold := func() (id string, expires time.Time) {
		t.Helper()
		var at string
		if err := w.DB.QueryRowContext(t.Context(), `SELECT id,expires_at FROM reservations WHERE state='held' AND quantity=60`).Scan(&id, &at); err != nil {
			t.Fatal(err)
		}
		if expires, err = time.Parse(time.RFC3339Nano, at); err != nil {
			t.Fatal(err)
		}
		return id, expires
	}
	first, expires := hold()
	if spare(1) {
		t.Fatal("a plan that is all held still has a minute")
	}

	// The subscription itself decides when a hold is half over.
	time.Sleep(time.Until(expires.Add(-w.CreditWindow/2 + 50*time.Millisecond)))
	if err := w.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if again, later := hold(); again != first || !later.Equal(expires.Add(w.CreditWindow/2)) || spare(1) {
		t.Fatalf("the same hold is not kept: %s until %s", again, later)
	}

	apply(&rentalv1.Change{ComputerId: rental.ComputerID(id), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}, "subscription-end-1")
	if err := w.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r, err := w.Rental(t.Context(), person, id); err != nil || r.State != rental.Ended {
		t.Fatalf("%+v %v", r, err)
	}
	if !spare(59) || spare(60) {
		t.Fatal("not exactly one minute was used")
	}
	var rows, minutes int
	if err := w.DB.QueryRowContext(t.Context(), `SELECT COUNT(*),SUM(quantity) FROM usage_records WHERE tenant=? AND instance_id=?`, owner, id).Scan(&rows, &minutes); err != nil || rows != 1 || minutes != 1 {
		t.Fatalf("%d rows, %d minutes, %v", rows, minutes, err)
	}
}
