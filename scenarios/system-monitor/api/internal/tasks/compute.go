package tasks

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
)

const (
	computeManager = "compute-manager"
	acceptLanguage = "Accept-Language"
)

// Compute is Compute Manager: which computers there are, what can be rented,
// and the one way to rent it.
type Compute interface {
	Computers(ctx context.Context, who Caller) ([]*computersv1.Computer, error)
	// Computer also finds a rental that is over, which Computers leaves out. It
	// returns nil when there is no such computer.
	Computer(ctx context.Context, who Caller, id string) (*computersv1.Computer, error)
	// Receipt says which parts of a rental its provider confirmed gone, also
	// before the rental is over.
	Receipt(ctx context.Context, who Caller, rentalID string) (*rentalv1.Receipt, error)
	// Review says what a change would do, and changes nothing. A *Refusal means
	// the change makes no sense there.
	Review(ctx context.Context, who Caller, change *rentalv1.Change) (*rentalv1.Review, error)
	Offers(ctx context.Context, who Caller, req *rentalv1.ListOffersRequest) ([]*rentalv1.Offer, error)
	// Apply does what a person reviewed. A *Refusal, errNoProof, errNotOwner and
	// errMoved mean nothing was changed.
	Apply(ctx context.Context, who Caller, digest, key string) (*rentalv1.Operation, error)
	// Operation returns nil when there is no such operation.
	Operation(ctx context.Context, who Caller, req *rentalv1.GetOperationRequest) (*rentalv1.Operation, error)
}

// ComputeManager calls the real one.
type ComputeManager struct {
	Auth    authn.Config
	Resolve func(context.Context, string) (string, error)
	// Session is the credential of the person this computer belongs to. It is
	// used for looking only, when a call carries no proof of its own, and
	// never for an agent.
	Session func(context.Context) (string, error)
	Client  *http.Client
}

type session struct {
	client *http.Client
	token  string
}

func (c session) Do(r *http.Request) (*http.Response, error) {
	r.Header.Set("Authorization", c.token)
	return c.client.Do(r)
}

// The code tells the page to ask for a sign-in, that another one is needed, or
// to show the change again with its new price.
var (
	errNoProof  = connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to rent, or to change what is rented"))
	errNotOwner = connect.NewError(connect.CodePermissionDenied, errors.New("only the owner of this installation can rent, or change what is rented"))
	errMoved    = connect.NewError(connect.CodeAborted, errors.New("something changed since you looked, so nothing was done. Look again before you decide"))
)

// forThePage is an answer of Compute Manager that the page acts on by itself,
// or nil. Nothing was changed.
func forThePage(err error) error {
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated:
		return errNoProof
	case connect.CodePermissionDenied:
		return errNotOwner
	case connect.CodeAborted:
		return errMoved
	}
	return nil
}

func (m *ComputeManager) client(ctx context.Context, who Caller, procedure string, change bool) (connect.HTTPClient, string, error) {
	if who.agent() {
		return nil, "", errNoProof
	}
	capability := computeManager + ":read"
	if change {
		capability = computeManager + ":write"
	}
	if who.Request != nil {
		c, err := m.Auth.LocalClientFor(who.Request.WithContext(ctx), computeManager, procedure, capability, m.Resolve)
		switch {
		case err == nil:
			return c, c.BaseURL(), nil
		case !change:
			// Looking goes on with the session below.
		case errors.Is(err, authn.ErrCapability):
			return nil, "", errNotOwner
		case !errors.Is(err, authn.ErrHumanRequired):
			return nil, "", err
		}
	}
	if change || m.Session == nil {
		return nil, "", errNoProof
	}
	token, err := m.Session(ctx)
	if err != nil || token == "" {
		return nil, "", errNoProof
	}
	base, err := m.Resolve(ctx, computeManager)
	if err != nil {
		return nil, "", err
	}
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return session{client, token}, strings.TrimRight(base, "/"), nil
}

func (m *ComputeManager) Computers(ctx context.Context, who Caller) ([]*computersv1.Computer, error) {
	client, base, err := m.client(ctx, who, computersconnect.ComputersServiceListComputersProcedure, false)
	if err != nil {
		return nil, err
	}
	reply, err := computersconnect.NewComputersServiceClient(client, base).ListComputers(ctx, connect.NewRequest(&computersv1.ListComputersRequest{}))
	if err != nil {
		return nil, err
	}
	return reply.Msg.GetComputers(), nil
}

func (m *ComputeManager) Computer(ctx context.Context, who Caller, id string) (*computersv1.Computer, error) {
	client, base, err := m.client(ctx, who, computersconnect.ComputersServiceGetComputerProcedure, false)
	if err != nil {
		return nil, err
	}
	reply, err := computersconnect.NewComputersServiceClient(client, base).GetComputer(ctx, connect.NewRequest(&computersv1.GetComputerRequest{Id: id}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return reply.Msg.GetComputer(), nil
}

func (m *ComputeManager) Receipt(ctx context.Context, who Caller, rentalID string) (*rentalv1.Receipt, error) {
	client, base, err := m.client(ctx, who, rentalconnect.RentalServiceGetReceiptProcedure, false)
	if err != nil {
		return nil, err
	}
	reply, err := rentalconnect.NewRentalServiceClient(client, base).GetReceipt(ctx, connect.NewRequest(&rentalv1.GetReceiptRequest{RentalId: rentalID}))
	if err != nil {
		return nil, err
	}
	return reply.Msg.GetReceipt(), nil
}

func (m *ComputeManager) Offers(ctx context.Context, who Caller, req *rentalv1.ListOffersRequest) ([]*rentalv1.Offer, error) {
	client, base, err := m.client(ctx, who, rentalconnect.RentalServiceListOffersProcedure, false)
	if err != nil {
		return nil, err
	}
	ask := connect.NewRequest(req)
	if who.Request != nil {
		// Compute Manager names offers and places in the reader's language.
		if language := who.Request.Header.Get(acceptLanguage); language != "" {
			ask.Header().Set(acceptLanguage, language)
		}
	}
	reply, err := rentalconnect.NewRentalServiceClient(client, base).ListOffers(ctx, ask)
	if err != nil {
		return nil, err
	}
	return reply.Msg.GetOffers(), nil
}

func (m *ComputeManager) Review(ctx context.Context, who Caller, change *rentalv1.Change) (*rentalv1.Review, error) {
	client, base, err := m.client(ctx, who, rentalconnect.RentalServiceReviewChangeProcedure, false)
	if err != nil {
		return nil, err
	}
	reply, err := rentalconnect.NewRentalServiceClient(client, base).ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: change}))
	if err != nil {
		if answer := forThePage(err); answer != nil {
			return nil, answer
		}
		var said *connect.Error
		if errors.As(err, &said) && definite(said.Code()) {
			return nil, &Refusal{Detail: said.Message()}
		}
		return nil, err
	}
	return reply.Msg.GetReview(), nil
}

func (m *ComputeManager) Apply(ctx context.Context, who Caller, digest, key string) (*rentalv1.Operation, error) {
	client, base, err := m.client(ctx, who, rentalconnect.RentalServiceApplyChangeProcedure, true)
	if err != nil {
		return nil, err
	}
	reply, err := rentalconnect.NewRentalServiceClient(client, base).ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: digest, IdempotencyKey: key}))
	if err != nil {
		if answer := forThePage(err); answer != nil {
			return nil, answer
		}
		var said *connect.Error
		if errors.As(err, &said) && definite(said.Code()) {
			return nil, &Refusal{Detail: said.Message()}
		}
		return nil, err
	}
	return reply.Msg.GetOperation(), nil
}

// definite says the other side judged the call and changed nothing.
func definite(code connect.Code) bool {
	switch code {
	case connect.CodeInvalidArgument, connect.CodeFailedPrecondition, connect.CodePermissionDenied, connect.CodeUnauthenticated,
		connect.CodeNotFound, connect.CodeResourceExhausted, connect.CodeOutOfRange, connect.CodeUnimplemented:
		return true
	}
	return false
}

func (m *ComputeManager) Operation(ctx context.Context, who Caller, req *rentalv1.GetOperationRequest) (*rentalv1.Operation, error) {
	client, base, err := m.client(ctx, who, rentalconnect.RentalServiceGetOperationProcedure, false)
	if err != nil {
		return nil, err
	}
	reply, err := rentalconnect.NewRentalServiceClient(client, base).GetOperation(ctx, connect.NewRequest(req))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return reply.Msg.GetOperation(), nil
}
