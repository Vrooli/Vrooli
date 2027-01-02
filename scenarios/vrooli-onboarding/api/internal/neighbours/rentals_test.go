package neighbours

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	rentedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const personProof = "the person's own proof"

// rentingStandIn is Compute Manager as its contract describes it.
type rentingStandIn struct {
	rentedconnect.UnimplementedComputersServiceHandler
	rentalconnect.UnimplementedRentalServiceHandler
	computers []*rentedv1.Computer
	review    *rentalv1.Review
	receipt   *rentalv1.Receipt
	asked     []string
	keys      []string
}

func (r *rentingStandIn) ListComputers(context.Context, *connect.Request[rentedv1.ListComputersRequest]) (*connect.Response[rentedv1.ListComputersResponse], error) {
	return connect.NewResponse(&rentedv1.ListComputersResponse{Computers: r.computers}), nil
}

func (r *rentingStandIn) change(header http.Header, what string) error {
	if header.Get("X-Vrooli-Local-Session") != personProof {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("who are you"))
	}
	r.asked = append(r.asked, what)
	return nil
}

func (r *rentingStandIn) ReviewChange(_ context.Context, request *connect.Request[rentalv1.ReviewChangeRequest]) (*connect.Response[rentalv1.ReviewChangeResponse], error) {
	what := "review " + request.Msg.GetChange().GetComputerId()
	if request.Msg.GetChange().GetEndNow().GetCopyFiles() {
		what += " and copy its files"
	}
	return connect.NewResponse(&rentalv1.ReviewChangeResponse{Review: r.review}), r.change(request.Header(), what)
}

func (r *rentingStandIn) ApplyChange(_ context.Context, request *connect.Request[rentalv1.ApplyChangeRequest]) (*connect.Response[rentalv1.ApplyChangeResponse], error) {
	r.keys = append(r.keys, request.Msg.GetIdempotencyKey())
	return connect.NewResponse(&rentalv1.ApplyChangeResponse{}), r.change(request.Header(), "apply "+request.Msg.GetDigest())
}

func (r *rentingStandIn) GetReceipt(context.Context, *connect.Request[rentalv1.GetReceiptRequest]) (*connect.Response[rentalv1.GetReceiptResponse], error) {
	if r.receipt == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no receipt"))
	}
	return connect.NewResponse(&rentalv1.GetReceiptResponse{Receipt: r.receipt}), nil
}

func (r *rentingStandIn) serve(t *testing.T) Rentals {
	mux := http.NewServeMux()
	mux.Handle(rentedconnect.NewComputersServiceHandler(r))
	mux.Handle(rentalconnect.NewRentalServiceHandler(r))
	app := served(t, mux)
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(personProof, "x:write")}}
	return Rentals{App: app, Auth: func() authn.Config { return auth }, SetUp: func(context.Context, string) bool { return true }}
}

// asked runs do inside a request that carries this proof.
func asked(t *testing.T, proof string, do func(ctx context.Context) error) (err error) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	request.RemoteAddr = "127.0.0.1:4343"
	if proof != "" {
		request.Header.Set("X-Vrooli-Local-Session", proof)
	}
	WithRequest(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { err = do(r.Context()) })).ServeHTTP(httptest.NewRecorder(), request)
	return err
}

func TestWhatCostsMoneyIsListed(t *testing.T) {
	ends := time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC)
	dollars := func(micros int64) *sharedv1.Money { return &sharedv1.Money{Currency: "USD", Micros: micros} }
	terms := func(id string, watched bool) *rentedv1.RentalTerms {
		return &rentedv1.RentalTerms{RentalId: id, ProviderName: "Cloud", Price: &rentedv1.Price{Hourly: dollars(600_000)}, SoFar: dollars(1_800_000), EndsAt: timestamppb.New(ends), Watched: watched}
	}
	stand := &rentingStandIn{computers: []*rentedv1.Computer{
		{Id: "node:mine", Name: "attic", NodeId: "mine"},
		{Id: "node:n1", Name: "gpu", NodeId: "n1", State: rentedv1.ComputerState_COMPUTER_STATE_ON, Rental: terms("r1", true)},
		{Id: "rental:r2", Name: "new", State: rentedv1.ComputerState_COMPUTER_STATE_STILL_CHARGING, Rental: terms("r2", true), StillCharging: &rentedv1.StillCharging{Reason: "a disk is left"}},
		{Id: "rental:r3", Name: "alone", State: rentedv1.ComputerState_COMPUTER_STATE_NOT_ANSWERING, Rental: terms("r3", false)},
		{Id: "rental:r4", Name: "gone", State: rentedv1.ComputerState_COMPUTER_STATE_ENDED, Rental: terms("r4", true)},
	}}
	rented, err := stand.serve(t).List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	bill := func(id, node, rental, name string, whenOff, on bool) computers.Rented {
		return computers.Rented{ID: id, NodeID: node, RentalID: rental, Name: name, Provider: "Cloud", PerHour: computers.Money{Currency: "USD", Micros: 600_000}, SoFar: computers.Money{Currency: "USD", Micros: 1_800_000}, SwitchesOff: ends, CostsWhenOff: whenOff, On: on}
	}
	want := []computers.Rented{bill("node:n1", "n1", "r1", "gpu", false, true), bill("rental:r2", "", "r2", "new", true, false), bill("rental:r3", "", "r3", "alone", true, false)}
	if !slices.Equal(rented, want) {
		t.Fatalf("rented = %+v\nwant     %+v", rented, want)
	}
}

func TestARentalEndsOnlyInThePersonsName(t *testing.T) {
	stand := &rentingStandIn{review: &rentalv1.Review{Digest: "exactly this"}}
	rentals := stand.serve(t)
	end := func(ctx context.Context) error { return rentals.End(ctx, "node:n1", "once") }
	saysNo(t, end(t.Context()), computers.NeedsPerson)
	saysNo(t, asked(t, "", end), computers.NeedsPerson)
	saysNo(t, asked(t, "somebody else's", end), computers.NeedsPerson)
	if len(stand.asked) != 0 {
		t.Fatalf("it was asked to %q", stand.asked)
	}
	if err := asked(t, personProof, end); err != nil {
		t.Fatal(err)
	}
	if want := []string{"review node:n1 and copy its files", "apply exactly this"}; !slices.Equal(stand.asked, want) || !slices.Equal(stand.keys, []string{"once"}) {
		t.Fatalf("asked = %q with %q", stand.asked, stand.keys)
	}
	stand.asked, stand.review = nil, &rentalv1.Review{Digest: "d", Gate: rentalv1.Gate_GATE_LOOK_ONLY, GateReason: "This account may only look."}
	err := asked(t, personProof, end)
	saysNo(t, err, computers.NotNow)
	if err.Error() != "This account may only look." || len(stand.asked) != 1 {
		t.Fatalf("it says %q and was asked to %q", err, stand.asked)
	}
}

func TestABillEndsOnlyWhenTheProviderSaysSo(t *testing.T) {
	ended := time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)
	stand := &rentingStandIn{computers: []*rentedv1.Computer{{Id: "node:n1", Rental: &rentedv1.RentalTerms{RentalId: "r1"}, StillCharging: &rentedv1.StillCharging{Reason: "A disk is left."}}}}
	rentals := stand.serve(t)
	read := func() computers.Receipt {
		t.Helper()
		receipt, err := rentals.Receipt(t.Context(), "r1")
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	if got := read(); got.Gone || got.Trouble != "A disk is left." {
		t.Fatalf("without a receipt: %+v", got)
	}
	// It ended here, but the provider has not said that everything is gone.
	stand.receipt = &rentalv1.Receipt{RentalId: "r1", EndedAt: timestamppb.New(ended), Files: &rentalv1.FilesFact{State: "copied", Place: "this computer"}}
	if got := read(); got.Gone || !got.GoneAt.IsZero() || got.Files != "Its files were copied to this computer." {
		t.Fatalf("not confirmed: %+v", got)
	}
	stand.receipt.ReallyGone = true
	stand.receipt.Cost = &sharedv1.Money{Currency: "USD", Micros: 2_000_000}
	if got := read(); !got.Gone || !got.GoneAt.Equal(ended) || got.Cost.String() != "$2.00" || got.Trouble != "" {
		t.Fatalf("confirmed: %+v", got)
	}
}
