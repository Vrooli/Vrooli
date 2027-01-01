package rental

// This file is overlaid into Compute Manager's handlers/rental package by
// TestOptionalServicesPaidComputeSettlementAndCleanup. It runs the real
// production rental handler and engine with Compute Manager's own LPBSCredits
// production client against an isolated loopback LPBS fixture. It never
// contacts a live provider, account or store.

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/integration"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	rentalcore "compute-manager/internal/rental"
	"compute-manager/internal/rental/rentaltest"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/durationpb"
)

type prosePaidWithCredit struct{ rentaltest.Full }

func (prosePaidWithCredit) Account(context.Context, string) (rentalcore.Account, error) {
	return rentalcore.Account{Name: "Fake", Permission: accountsv1.Permission_PERMISSION_RENT, Payer: sharedv1.Payer_PAYER_VROOLI_CREDIT}, nil
}

func TestProsePaidComputeEndToEnd(t *testing.T) {
	base := os.Getenv("PROSE_PAID_OWNER_FIXTURE")
	subject := os.Getenv("PROSE_PAID_OWNER_SUBJECT")
	token := os.Getenv("PROSE_PAID_OWNER_TOKEN")
	capText := os.Getenv("PROSE_PAID_OWNER_CAP")
	if base == "" || subject == "" || token == "" || capText == "" {
		t.Skip("the Prose owner fixture env is not set")
	}
	cap, err := strconv.ParseInt(capText, 10, 64)
	if err != nil || cap <= 0 {
		t.Fatalf("bad cap %q: %v", capText, err)
	}
	ctx := t.Context()
	w := rentaltest.New(t)
	w.Accounts = prosePaidWithCredit{}
	w.CreditCeiling = cap
	credits := &integration.LPBSCredits{
		BaseURL: base,
		Bindings: []authn.OwnerBinding{{
			Source: identity.SourceConsumerAccessToken, Subject: subject, CanonicalSubject: "me",
		}},
		Token: func(context.Context) (string, error) { return token, nil },
	}
	w.Credits = credits

	if err := credits.CheckComputeMinutes(ctx, subject, cap); err != nil {
		t.Fatalf("signed allowance does not cover the rented cap: %v", err)
	}
	if err := credits.CheckComputeMinutes(ctx, subject, cap+1); !errors.Is(err, meter.ErrInsufficientCredits) {
		t.Fatalf("allowance admitted more than its cap: %v", err)
	}

	site := rentaltest.Serve(t, NewModule(w.Engine), map[string]rentaltest.As{"me": rentaltest.Person})
	client := rentalconnect.NewRentalServiceClient(site.Client, site.URL, rentaltest.By("me"))
	change := &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{
		OfferId: rentaltest.Offer, Name: "Paid", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(time.Hour)},
	}}}
	review, err := client.ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: change}))
	if err != nil || review.Msg.GetReview().GetDigest() == "" || review.Msg.GetReview().GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
		t.Fatalf("review: %v %v", review, err)
	}

	// Lose both the LPBS reserve reply (inside the production client) and the
	// provider create reply. The same press must reconcile to one rental.
	w.Fake.Set(func(f *provider.Fake) { f.LoseCreateResponse = true })
	press := &rentalv1.ApplyChangeRequest{Digest: review.Msg.GetReview().GetDigest(), IdempotencyKey: "prose-paid-owner-press-one"}
	first, err := client.ApplyChange(ctx, connect.NewRequest(press))
	if err != nil || first.Msg.GetOperation().GetId() == "" {
		t.Fatalf("apply: %v %v", first, err)
	}
	if err := w.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	again, err := client.ApplyChange(ctx, connect.NewRequest(press))
	if err != nil || again.Msg.GetOperation().GetId() != first.Msg.GetOperation().GetId() {
		t.Fatalf("lost reply did not reconcile: %v %v", again, err)
	}
	rentalID := strings.TrimPrefix(first.Msg.GetOperation().GetComputerId(), "rental:")
	if rentalID == "" {
		if err := w.DB.QueryRowContext(ctx, `SELECT id FROM rentals ORDER BY created_at DESC LIMIT 1`).Scan(&rentalID); err != nil {
			t.Fatalf("rental id: %v", err)
		}
	}
	actor := rentalcore.Actor{Owner: "me", Everything: true}
	var rental *rentalcore.Rental
	for range 12 {
		if err := w.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		rental, err = w.Rental(ctx, actor, rentalID)
		if err != nil {
			t.Fatal(err)
		}
		if rental.State == rentalcore.On {
			break
		}
		w.At = w.At.Add(time.Minute)
	}
	if rental.State != rentalcore.On {
		t.Fatalf("rental did not start: %+v", rental)
	}
	if w.Fake.CreateCalls != 1 {
		t.Fatalf("provider creates=%d, want 1", w.Fake.CreateCalls)
	}
	heldMinutes := rental.CreditMinutes
	if rental.ReservationID == "" || heldMinutes <= 0 || heldMinutes > cap {
		t.Fatalf("reservation=%q credit_minutes=%d, want a positive hold within cap %d", rental.ReservationID, heldMinutes, cap)
	}
	var reservedState string
	var reservedQty int64
	if err := w.DB.QueryRowContext(ctx, `SELECT state,quantity FROM reservations WHERE id=? AND instance_id=?`, rental.ReservationID, rentalID).Scan(&reservedState, &reservedQty); err != nil || reservedState != "held" || reservedQty != heldMinutes {
		t.Fatalf("hold row state=%q quantity=%d err=%v", reservedState, reservedQty, err)
	}
	missing := cap - heldMinutes
	if missing < 0 {
		t.Fatalf("hold %d exceeded cap %d", heldMinutes, cap)
	}
	if err := credits.CheckComputeMinutes(ctx, subject, missing); err != nil {
		t.Fatalf("remaining %d not available while held: %v", missing, err)
	}
	if err := credits.CheckComputeMinutes(ctx, subject, missing+1); !errors.Is(err, meter.ErrInsufficientCredits) {
		t.Fatalf("a hold past its cap still left capacity: %v", err)
	}
	if _, err := credits.ReserveComputeMinutes(ctx, "me", "prose-over-cap-direct", missing+1, time.Hour); !errors.Is(err, meter.ErrInsufficientCredits) {
		t.Fatalf("LPBS admitted a hold over its cap: %v", err)
	}

	// A second rental past the capped allowance is refused before any new
	// provider resource is created.
	second, err := client.ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: change}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: second.Msg.GetReview().GetDigest(), IdempotencyKey: "prose-paid-owner-press-two"}))
	if err == nil || connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("over-cap rental error=%v code=%v", err, connect.CodeOf(err))
	}
	var gate rentalv1.Gate
	if connectErr := new(connect.Error); errors.As(err, &connectErr) {
		for _, detail := range connectErr.Details() {
			message, err := detail.Value()
			if err != nil {
				continue
			}
			if refusal, ok := message.(*rentalv1.RefusalDetail); ok {
				gate = refusal.GetGate()
			}
		}
	}
	if gate != rentalv1.Gate_GATE_NO_CREDIT {
		t.Fatalf("over-cap refusal gate=%v, want GATE_NO_CREDIT", gate)
	}
	if w.Fake.CreateCalls != 1 {
		t.Fatalf("over-cap rental created %d servers", w.Fake.CreateCalls)
	}

	// Run, then end. Settlement must finalize the hold once for actual minutes,
	// and cleanup must prove every provider resource is gone.
	w.At = w.At.Add(5 * time.Minute)
	if err := w.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	endChange := &rentalv1.Change{ComputerId: rentalcore.ComputerID(rentalID), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}
	endReview, err := client.ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: endChange}))
	if err != nil || endReview.Msg.GetReview().GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
		t.Fatalf("end review: %v %v", endReview, err)
	}
	if _, err := client.ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: endReview.Msg.GetReview().GetDigest(), IdempotencyKey: "prose-paid-owner-end-one"})); err != nil {
		t.Fatalf("end apply: %v", err)
	}
	for range 12 {
		if err := w.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		rental, err = w.Rental(ctx, actor, rentalID)
		if err != nil {
			t.Fatal(err)
		}
		if rental.State == rentalcore.Ended {
			break
		}
		w.At = w.At.Add(2 * time.Minute)
	}
	if rental.State != rentalcore.Ended {
		t.Fatalf("rental did not end: %+v", rental)
	}
	ended, err := client.ListEnded(ctx, connect.NewRequest(&rentalv1.ListEndedRequest{}))
	if err != nil || len(ended.Msg.GetReceipts()) != 1 || !ended.Msg.GetReceipts()[0].GetReallyGone() || len(ended.Msg.GetReceipts()[0].GetGone()) < 3 {
		t.Fatalf("cleanup receipt: %v %v", ended, err)
	}
	receipt, err := client.GetReceipt(ctx, connect.NewRequest(&rentalv1.GetReceiptRequest{RentalId: rentalID}))
	if err != nil || !receipt.Msg.GetReceipt().GetReallyGone() || receipt.Msg.GetReceipt().GetComputerName() != "Paid" {
		t.Fatalf("receipt: %v %v", receipt, err)
	}
	if left := w.Fake.Charging(); len(left) != 0 {
		t.Fatalf("provider still charges for %v", left)
	}
	if servers, err := w.Fake.List(ctx); err != nil || len(servers) != 0 {
		t.Fatalf("provider still lists %v, %v", servers, err)
	}

	var rows, minutes, settledQty int64
	if err := w.DB.QueryRowContext(ctx, `SELECT count(*),COALESCE(SUM(quantity),0) FROM usage_records WHERE instance_id=? AND tenant='me'`, rentalID).Scan(&rows, &minutes); err != nil {
		t.Fatal(err)
	}
	if err := w.DB.QueryRowContext(ctx, `SELECT quantity FROM reservations WHERE id=?`, rental.ReservationID).Scan(&settledQty); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || minutes <= 0 || minutes > heldMinutes || settledQty != heldMinutes {
		t.Fatalf("settlement rows=%d minutes=%d <=held %d settledQty=%d", rows, minutes, heldMinutes, settledQty)
	}
	if err := w.DB.QueryRowContext(ctx, `SELECT state FROM reservations WHERE id=?`, rental.ReservationID).Scan(&reservedState); err != nil || reservedState != "finalized" {
		t.Fatalf("reservation state=%q err=%v", reservedState, err)
	}
	if held, _, err := w.CreditHeld(ctx, "me"); err != nil || held != 0 {
		t.Fatalf("held after settlement=%d err=%v", held, err)
	}
	if rental.Payer.String() == "" || rental.CreditMinutes != 0 {
		t.Fatalf("payer=%s credit_minutes after settlement=%d", rental.Payer, rental.CreditMinutes)
	}
	remaining := cap - minutes
	if err := credits.CheckComputeMinutes(ctx, subject, remaining); err != nil {
		t.Fatalf("remaining %d not available: %v", remaining, err)
	}
	if err := credits.CheckComputeMinutes(ctx, subject, remaining+1); !errors.Is(err, meter.ErrInsufficientCredits) {
		t.Fatalf("settlement did not release exactly the unused cap: %v", err)
	}
}
