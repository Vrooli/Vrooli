package journal

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"source-ledger/internal/access"
	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"

	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
)

func (h *connectHandler) SetSourceTrust(ctx context.Context, req *connect.Request[journalv1.SetSourceTrustRequest]) (*connect.Response[journalv1.SetSourceTrustResponse], error) {
	if req.Msg.ExpectedRevision == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errRequired("expected_revision"))
	}
	actor := sourcepolicy.SubmitterFromContext(ctx, access.Actor(ctx)).PrincipalID
	if actor == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("verified reviewer required"))
	}
	if h.trust == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source trust unavailable"))
	}
	scope := string(policy.NormalizeScope(req.Msg.GetScope()))
	next := sourcepolicy.Decision{Target: sourcepolicy.TargetFromProto(req.Msg.GetTarget()), State: req.Msg.GetState(), Reason: req.Msg.GetReason(), Reviewer: actor}
	decision, invalidated, err := h.trust.Set(ctx, scope, next, req.Msg.GetExpectedRevision())
	if err != nil {
		return nil, sourceTrustError(err)
	}
	return connect.NewResponse(&journalv1.SetSourceTrustResponse{Decision: decision.Proto(), InvalidatedSummaries: int32(invalidated)}), nil
}

func (h *connectHandler) ListSourceTrust(ctx context.Context, req *connect.Request[journalv1.ListSourceTrustRequest]) (*connect.Response[journalv1.ListSourceTrustResponse], error) {
	if h.trust == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source trust unavailable"))
	}
	decisions, revision, err := h.trust.List(ctx, string(policy.NormalizeScope(req.Msg.GetScope())), req.Msg.GetAfterRevision(), int(req.Msg.GetLimit()))
	if err != nil {
		return nil, sourceTrustError(err)
	}
	out := &journalv1.ListSourceTrustResponse{Revision: revision}
	for _, decision := range decisions {
		out.Decisions = append(out.Decisions, decision.Proto())
	}
	return connect.NewResponse(out), nil
}

func sourceTrustError(err error) error {
	switch {
	case errors.Is(err, sourcepolicy.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, access.ErrExpired):
		return connect.NewError(connect.CodeUnavailable, access.ErrExpired)
	case errors.Is(err, sourcepolicy.ErrConflict), errors.Is(err, access.ErrConflict):
		return connect.NewError(connect.CodeAborted, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
