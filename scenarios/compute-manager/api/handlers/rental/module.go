// Package rental serves renting to a person and to their agents. It checks who
// asks and hands everything else to the engine.
package rental

import (
	"context"
	"errors"
	"strings"

	"compute-manager/internal/module"
	"compute-manager/internal/naming"
	"compute-manager/internal/ownership"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
)

type service struct{ engine *rental.Engine }

// NewModule serves RentalService. Looking, a review included, needs no sign-in
// in the home network. Changing needs the owner's proof, or an agent's.
func NewModule(engine *rental.Engine) module.Module {
	path, handler := rentalconnect.NewRentalServiceHandler(&service{engine}, naming.Answers())
	return module.Module{Name: "rental", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(handler) }, Endpoints: Endpoints}
}

// answer finishes a call that returned one thing.
func answer[T, M any](got T, err error, message func(T) *M) (*connect.Response[M], error) {
	if err != nil {
		return nil, rental.Answered(err)
	}
	return connect.NewResponse(message(got)), nil
}

func (s *service) ListOffers(ctx context.Context, req *connect.Request[rentalv1.ListOffersRequest]) (*connect.Response[rentalv1.ListOffersResponse], error) {
	if _, err := ownership.Looker(ctx); err != nil {
		return nil, err
	}
	m := req.Msg
	got, err := s.engine.ListOffers(ctx, rental.OfferQuery{Need: m.GetNeed(), Duration: m.GetDuration().AsDuration(), Keep: m.GetKeep(), Unconnected: m.GetIncludeUnconnected(), ForTasks: m.GetForTasks(), StartAt: m.GetStartAt()})
	return answer(got, err, func(r *rentalv1.ListOffersResponse) *rentalv1.ListOffersResponse { return r })
}

func (s *service) ReviewChange(ctx context.Context, req *connect.Request[rentalv1.ReviewChangeRequest]) (*connect.Response[rentalv1.ReviewChangeResponse], error) {
	who, err := ownership.Looker(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetChange().GetAction() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("say what to change"))
	}
	if who.Visitor && req.Msg.GetChange().GetRent() == nil {
		// What an offer costs is worked out here. Every other change asks the
		// provider or the rented computer first.
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to change a computer"))
	}
	who.Language = req.Header().Get("Accept-Language")
	got, err := s.engine.Review(ctx, who, req.Msg.GetChange())
	return answer(got, err, func(r *rentalv1.Review) *rentalv1.ReviewChangeResponse {
		return &rentalv1.ReviewChangeResponse{Review: r}
	})
}

func (s *service) ApplyChange(ctx context.Context, req *connect.Request[rentalv1.ApplyChangeRequest]) (*connect.Response[rentalv1.ApplyChangeResponse], error) {
	who, err := ownership.Changer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	op, err := s.engine.Apply(ctx, who, req.Msg.GetDigest(), req.Msg.GetIdempotencyKey())
	return answer(op, err, func(o *rental.Operation) *rentalv1.ApplyChangeResponse {
		return &rentalv1.ApplyChangeResponse{Operation: o.Proto()}
	})
}

func (s *service) GetOperation(ctx context.Context, req *connect.Request[rentalv1.GetOperationRequest]) (*connect.Response[rentalv1.GetOperationResponse], error) {
	who, err := ownership.Looker(ctx)
	if err != nil {
		return nil, err
	}
	read, ref := s.engine.Operation, req.Msg.GetId()
	if key := req.Msg.GetIdempotencyKey(); key != "" {
		read, ref = s.engine.OperationByKey, key
	}
	op, err := read(ctx, who, ref)
	return answer(op, err, func(o *rental.Operation) *rentalv1.GetOperationResponse {
		return &rentalv1.GetOperationResponse{Operation: o.Proto()}
	})
}

func (s *service) ListOperations(ctx context.Context, req *connect.Request[rentalv1.ListOperationsRequest]) (*connect.Response[rentalv1.ListOperationsResponse], error) {
	who, err := ownership.Looker(ctx)
	if err != nil {
		return nil, err
	}
	computer := req.Msg.GetComputerId()
	id, rented := strings.CutPrefix(computer, rental.ComputerID(""))
	if computer != "" && !rented {
		// Only a rented computer has operations here.
		return connect.NewResponse(&rentalv1.ListOperationsResponse{}), nil
	}
	list, err := s.engine.Operations(ctx, who, req.Msg.GetOpen(), id)
	return answer(list, err, func(list []*rental.Operation) *rentalv1.ListOperationsResponse {
		out := &rentalv1.ListOperationsResponse{}
		for _, o := range list {
			out.Operations = append(out.Operations, o.Proto())
		}
		return out
	})
}

func (s *service) CancelOperation(ctx context.Context, req *connect.Request[rentalv1.CancelOperationRequest]) (*connect.Response[rentalv1.CancelOperationResponse], error) {
	who, err := ownership.Changer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	op, err := s.engine.Cancel(ctx, who, req.Msg.GetId())
	return answer(op, err, func(o *rental.Operation) *rentalv1.CancelOperationResponse {
		return &rentalv1.CancelOperationResponse{Operation: o.Proto()}
	})
}

func (s *service) AnswerRequest(ctx context.Context, req *connect.Request[rentalv1.AnswerRequestRequest]) (*connect.Response[rentalv1.AnswerRequestResponse], error) {
	who, err := ownership.Changer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	op, err := s.engine.Answer(ctx, who, req.Msg.GetOperationId(), req.Msg.GetApprove(), req.Msg.GetOfferId())
	return answer(op, err, func(o *rental.Operation) *rentalv1.AnswerRequestResponse {
		return &rentalv1.AnswerRequestResponse{Operation: o.Proto()}
	})
}

func (s *service) ListEnded(ctx context.Context, req *connect.Request[rentalv1.ListEndedRequest]) (*connect.Response[rentalv1.ListEndedResponse], error) {
	who, err := ownership.Looker(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.engine.Ended(ctx, who, int(req.Msg.GetLimit()))
	return answer(list, err, func(list []*rentalv1.Receipt) *rentalv1.ListEndedResponse {
		return &rentalv1.ListEndedResponse{Receipts: list}
	})
}

func (s *service) GetReceipt(ctx context.Context, req *connect.Request[rentalv1.GetReceiptRequest]) (*connect.Response[rentalv1.GetReceiptResponse], error) {
	who, err := ownership.Looker(ctx)
	if err != nil {
		return nil, err
	}
	got, err := s.engine.Receipt(ctx, who, req.Msg.GetRentalId())
	return answer(got, err, func(r *rentalv1.Receipt) *rentalv1.GetReceiptResponse {
		return &rentalv1.GetReceiptResponse{Receipt: r}
	})
}

func (s *service) GetSpendCosts(ctx context.Context, req *connect.Request[rentalv1.GetSpendCostsRequest]) (*connect.Response[rentalv1.GetSpendCostsResponse], error) {
	who, err := ownership.Looker(ctx)
	if err != nil {
		return nil, err
	}
	got, err := s.engine.SpendCosts(ctx, who, req.Msg.GetReviewDigests(), req.Msg.GetCurrency())
	return answer(got, err, func(costs []*rentalv1.SpendCost) *rentalv1.GetSpendCostsResponse {
		return &rentalv1.GetSpendCostsResponse{Costs: costs}
	})
}
