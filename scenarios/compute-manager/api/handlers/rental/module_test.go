package rental

import (
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"
	"compute-manager/internal/rental"
	"compute-manager/internal/rental/rentaltest"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func twoHours() *rentalv1.Change {
	return &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: rentaltest.Offer, Name: "Vega", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(2 * time.Hour)}}}}
}

func open(t *testing.T) (*rentaltest.World, func(string) rentalconnect.RentalServiceClient) {
	w := rentaltest.New(t)
	site := rentaltest.Serve(t, NewModule(w.Engine), map[string]rentaltest.As{"me": rentaltest.Person, "agent": rentaltest.Agent})
	return w, func(who string) rentalconnect.RentalServiceClient {
		return rentalconnect.NewRentalServiceClient(site.Client, site.URL, rentaltest.By(who))
	}
}

func TestAnOfferForTasksCostsWhatItsReviewSays(t *testing.T) {
	w, as := open(t)
	tasks := &rentalv1.ForTasks{TaskIds: []string{"t1"}, Expected: durationpb.New(time.Hour), AtMost: durationpb.New(3 * time.Hour)}
	at := timestamppb.New(w.At.Add(30 * time.Hour))
	offers, err := as("nobody").ListOffers(t.Context(), connect.NewRequest(&rentalv1.ListOffersRequest{ForTasks: tasks, StartAt: at}))
	if err != nil || len(offers.Msg.Offers) != 1 {
		t.Fatalf("%v %v", offers, err)
	}
	offer := offers.Msg.Offers[0]
	review, err := as("nobody").ReviewChange(t.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: &rentalv1.Change{Action: &rentalv1.Change_Rent{
		Rent: &rentalv1.Rent{OfferId: offer.Id, StartAt: at, Term: &rentalv1.Rent_ForTasks{ForTasks: tasks}}}}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := review.Msg.Review; offer.AtMost == nil || !proto.Equal(offer.AtMost, got.AtMost) || !proto.Equal(offer.About, got.About) {
		t.Fatalf("the offer says %v to %v, its review %v to %v", offer.About, offer.AtMost, got.About, got.AtMost)
	}
}

func TestAPersonRentsWhatTheyReviewed(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w, as := open(t)
	ctx := t.Context()
	offers, err := as("nobody").ListOffers(ctx, connect.NewRequest(&rentalv1.ListOffersRequest{Duration: durationpb.New(2 * time.Hour)}))
	if err != nil || len(offers.Msg.Offers) != 1 {
		t.Fatalf("looking here needed a sign-in: %v %v", offers, err)
	}
	// The price is read before signing in, and still counts after it.
	review, err := as("nobody").ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: twoHours()}))
	if err != nil || review.Msg.Review.Gate != rentalv1.Gate_GATE_UNSPECIFIED || review.Msg.Review.AtMost == nil {
		t.Fatalf("%v %v", review, err)
	}
	press := &rentalv1.ApplyChangeRequest{Digest: review.Msg.Review.Digest, IdempotencyKey: "one press of rent"}
	for _, who := range []string{"nobody", "elsewhere"} {
		if _, err := as(who).ApplyChange(ctx, connect.NewRequest(press)); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("%s rented: %v", who, err)
		}
	}
	first, err := as("me").ApplyChange(ctx, connect.NewRequest(press))
	if err != nil {
		t.Fatal(err)
	}
	again, err := as("me").ApplyChange(ctx, connect.NewRequest(press))
	if err != nil || again.Msg.Operation.Id != first.Msg.Operation.Id {
		t.Fatalf("a second send did something else: %v %v", again, err)
	}
	if err := w.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	byKey, err := as("nobody").GetOperation(ctx, connect.NewRequest(&rentalv1.GetOperationRequest{Ref: &rentalv1.GetOperationRequest_IdempotencyKey{IdempotencyKey: press.IdempotencyKey}}))
	if err != nil || byKey.Msg.Operation.Id != first.Msg.Operation.Id {
		t.Fatalf("a lost reply cannot be looked up: %v %v", byKey, err)
	}
	if servers, err := w.Fake.List(ctx); err != nil || len(servers) != 1 {
		t.Fatalf("one press rented %d servers, %v", len(servers), err)
	}
	computer := first.Msg.Operation.ComputerId
	list, err := as("nobody").ListOperations(ctx, connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: computer}))
	if err != nil || len(list.Msg.Operations) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	if list, err = as("nobody").ListOperations(ctx, connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: "node:tower"})); err != nil || len(list.Msg.Operations) != 0 {
		t.Fatalf("an owned computer shows rental changes: %v %v", list, err)
	}

	w.At = w.At.Add(3 * time.Hour)
	for range 3 {
		if err := w.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		w.At = w.At.Add(2 * time.Minute)
	}
	ended, err := as("nobody").ListEnded(ctx, connect.NewRequest(&rentalv1.ListEndedRequest{}))
	if err != nil || len(ended.Msg.Receipts) != 1 || !ended.Msg.Receipts[0].ReallyGone {
		t.Fatalf("%v %v", ended, err)
	}
	receipt, err := as("nobody").GetReceipt(ctx, connect.NewRequest(&rentalv1.GetReceiptRequest{RentalId: ended.Msg.Receipts[0].RentalId}))
	if err != nil || receipt.Msg.Receipt.ComputerName != "Vega" {
		t.Fatalf("%v %v", receipt, err)
	}
}

// The price is shown before the sign-in. Nothing is left behind to press, and
// what would ask a provider or a computer first waits for the sign-in.
func TestADeviceAtHomeSeesWhatAnOfferCosts(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w, as := open(t)
	ctx := t.Context()
	kept := func() (n int) {
		t.Helper()
		if err := w.Engine.DB.QueryRowContext(ctx, `SELECT count(*) FROM rental_reviews`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	seen, err := as("phone").ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: twoHours()}))
	if err != nil || seen.Msg.Review.AtMost == nil || seen.Msg.Review.LatestEndAt == nil || seen.Msg.Review.Digest != "" || kept() != 0 {
		t.Fatalf("%v %v, %d kept", seen, err, kept())
	}
	same, err := as("me").ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: twoHours()}))
	if err != nil || same.Msg.Review.Digest == "" || !proto.Equal(same.Msg.Review.AtMost, seen.Msg.Review.AtMost) {
		t.Fatalf("%v %v", same, err)
	}
	op, err := as("me").ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: same.Msg.Review.Digest, IdempotencyKey: "one press of rent"}))
	if err != nil {
		t.Fatal(err)
	}
	end := &rentalv1.Change{ComputerId: op.Msg.Operation.ComputerId, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}
	if _, err := as("phone").ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: end})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("the end of a rental was worked out for a phone: %v", err)
	}
}

// Nobody can tell whose name it is before the task is saved, so the computer
// is called by its size, in the language of who reads it.
func TestAComputerForANewTaskIsNamedInTheReadersLanguage(t *testing.T) {
	_, as := open(t)
	names := map[string]string{}
	for _, language := range []string{"en", "ja"} {
		change := twoHours()
		change.GetRent().Name = "backup --password swordfish"
		change.GetRent().Term = &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: []string{"new"}, Expected: durationpb.New(time.Hour)}}
		req := connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: change})
		req.Header().Set("Accept-Language", language)
		got, err := as("me").ReviewChange(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		names[language] = got.Msg.Review.Change.GetRent().GetName()
	}
	if names["en"] == "" || names["en"] == names["ja"] || strings.Contains(names["en"]+names["ja"], "swordfish") {
		t.Errorf("%q", names)
	}
}

func TestNobodyElsewhereMayLook(t *testing.T) {
	_, as := open(t)
	if _, err := as("elsewhere").ListEnded(t.Context(), connect.NewRequest(&rentalv1.ListEndedRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatal(err)
	}
}

// No allowance is set up, so an agent may look and is refused when it rents.
func TestAnAgentLooksButDoesNotRentUntilEnabled(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	w, as := open(t)
	review, err := as("agent").ReviewChange(t.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: twoHours()}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := as("agent").ApplyChange(t.Context(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: review.Msg.Review.Digest, IdempotencyKey: "agent press"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatal(err)
	}
	if n := len(w.Fake.Charging()); n != 0 {
		t.Fatalf("%d things are charging", n)
	}
}

func TestAnAgentCannotAnswerItsOwnRequest(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	_, as := open(t)
	if _, err := as("agent").AnswerRequest(t.Context(), connect.NewRequest(&rentalv1.AnswerRequestRequest{OperationId: "any", Approve: true})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatal(err)
	}
}

func TestProblemsSayWhatToDo(t *testing.T) {
	_, as := open(t)
	me := as("me")
	for name, tc := range map[string]struct {
		call func() error
		code connect.Code
	}{
		"nothing to change": {func() error {
			_, err := me.ReviewChange(t.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{}))
			return err
		}, connect.CodeInvalidArgument},
		"never reviewed": {func() error {
			_, err := me.ApplyChange(t.Context(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: "r1-made-up", IdempotencyKey: "a press of rent"}))
			return err
		}, connect.CodeAborted},
		"unknown computer": {func() error {
			_, err := me.ReviewChange(t.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: &rentalv1.Change{ComputerId: rental.ComputerID("gone"), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}}))
			return err
		}, connect.CodeNotFound},
		"unknown operation": {func() error {
			_, err := me.CancelOperation(t.Context(), connect.NewRequest(&rentalv1.CancelOperationRequest{Id: "none"}))
			return err
		}, connect.CodeNotFound},
	} {
		if err := tc.call(); connect.CodeOf(err) != tc.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Commerce acceptance through the real rental handler: a changed quote cannot
// be pressed, an unauthenticated remote caller cannot use it, a lost reply and
// repeated press reconcile to one provider resource, and ending leaves a
// receipt and nothing charging. Provider and database are hermetic fixtures.
func TestCommerceAcceptanceThroughRealOwnerPaths(t *testing.T) { // [REQ:COMPUTEM-P0-002] [REQ:COMPUTEM-P0-006] [REQ:COMPUTEM-P0-009]
	w := rentaltest.New(t)
	site := rentaltest.Serve(t, NewModule(w.Engine), map[string]rentaltest.As{"me": rentaltest.Person})
	as := func(who string) rentalconnect.RentalServiceClient {
		return rentalconnect.NewRentalServiceClient(site.Client, site.URL, rentaltest.By(who))
	}
	ctx := t.Context()
	oneHour := &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{
		OfferId: rentaltest.Offer, Name: "Harbor", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(time.Hour)},
	}}}
	quote, err := as("me").ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: oneHour}))
	if err != nil || quote.Msg.Review.Digest == "" || quote.Msg.Review.AtMost.GetMicros() != 10_000 {
		t.Fatalf("initial quote: %v %v", quote, err)
	}
	// A price change invalidates the old digest before any provider mutation.
	w.Fake.Set(func(f *provider.Fake) {
		f.Sells = slices.Clone(f.Sells)
		f.Sells[0].Hourly = limit.Money("USD", 50_000)
	})
	if _, err := as("me").ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: quote.Msg.Review.Digest, IdempotencyKey: "commerce press one"})); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("changed quote was accepted: %v", err)
	}
	if w.Fake.CreateCalls != 0 {
		t.Fatalf("changed quote created %d servers", w.Fake.CreateCalls)
	}
	fresh, err := as("me").ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: oneHour}))
	if err != nil || fresh.Msg.Review.AtMost.GetMicros() != 50_000 || fresh.Msg.Review.Digest == quote.Msg.Review.Digest {
		t.Fatalf("fresh quote: %v %v", fresh, err)
	}
	// A remote unauthenticated caller cannot use this quote.
	if _, err := as("elsewhere").ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: fresh.Msg.Review.Digest, IdempotencyKey: "commerce press one"})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("remote caller used the quote: %v", err)
	}
	// A second review under the same key is different input, so it conflicts.
	otherQuote, err := as("me").ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: twoHours()}))
	if err != nil {
		t.Fatal(err)
	}
	// Lose the provider's create reply, then repeat the identical press.
	w.Fake.Set(func(f *provider.Fake) { f.LoseCreateResponse = true })
	first, err := as("me").ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: fresh.Msg.Review.Digest, IdempotencyKey: "commerce press one"}))
	if err != nil || first.Msg.Operation.GetId() == "" {
		t.Fatalf("lost-reply apply: %v %v", first, err)
	}
	if err := w.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	again, err := as("me").ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: fresh.Msg.Review.Digest, IdempotencyKey: "commerce press one"}))
	if err != nil || again.Msg.Operation.GetId() != first.Msg.Operation.GetId() || w.Fake.CreateCalls != 1 {
		t.Fatalf("repeat apply: %v %v creates=%d", again, err, w.Fake.CreateCalls)
	}
	if _, err := as("me").ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: otherQuote.Msg.Review.Digest, IdempotencyKey: "commerce press one"})); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("reused key with changed input: %v", err)
	}
	byKey, err := as("nobody").GetOperation(ctx, connect.NewRequest(&rentalv1.GetOperationRequest{Ref: &rentalv1.GetOperationRequest_IdempotencyKey{IdempotencyKey: "commerce press one"}}))
	if err != nil || byKey.Msg.Operation.GetId() != first.Msg.Operation.GetId() {
		t.Fatalf("lost reply lookup: %v %v", byKey, err)
	}
	if err := w.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if servers, err := w.Fake.List(ctx); err != nil || len(servers) != 1 {
		t.Fatalf("one press left %d servers: %v", len(servers), err)
	}
	// End the rental and check both cleanup evidence and settlement owner state.
	w.At = w.At.Add(3 * time.Hour)
	for range 5 {
		if err := w.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		w.At = w.At.Add(2 * time.Minute)
	}
	ended, err := as("nobody").ListEnded(ctx, connect.NewRequest(&rentalv1.ListEndedRequest{}))
	if err != nil || len(ended.Msg.Receipts) != 1 || !ended.Msg.Receipts[0].ReallyGone {
		t.Fatalf("receipts: %v %v", ended, err)
	}
	receipt, err := as("nobody").GetReceipt(ctx, connect.NewRequest(&rentalv1.GetReceiptRequest{RentalId: ended.Msg.Receipts[0].RentalId}))
	if err != nil || receipt.Msg.Receipt.ComputerName != "Harbor" || len(w.Fake.Charging()) != 0 {
		t.Fatalf("cleanup receipt: %v %v charging=%v", receipt, err, w.Fake.Charging())
	}
	if w.Fake.CreateCalls != 1 {
		t.Fatalf("total creates=%d", w.Fake.CreateCalls)
	}
}
