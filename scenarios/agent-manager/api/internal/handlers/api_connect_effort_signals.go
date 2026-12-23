package handlers

import (
	"context"
	"errors"

	"agent-manager/internal/supervision"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

// ListEffortSignals is the check-in dispatcher's read. Like the board, it is
// an unauthenticated read of owner facts.
func (h *AgentManagerConnectHandler) ListEffortSignals(ctx context.Context, req *connect.Request[pb.ListEffortSignalsRequest]) (*connect.Response[pb.ListEffortSignalsResponse], error) {
	s, err := h.effortService()
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request required"))
	}
	out, err := s.ListSignals(ctx, req.Msg)
	if err != nil {
		return nil, watchConnectError(err)
	}
	return connect.NewResponse(out), nil
}

// RecordEffortSignal accepts measurement, step_back and feedback signals. Any
// attributed run must carry the effort reference before the signal is recorded.
func (h *AgentManagerConnectHandler) RecordEffortSignal(ctx context.Context, req *connect.Request[pb.RecordEffortSignalRequest]) (*connect.Response[pb.EffortSignal], error) {
	s, err := h.effortService()
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request required"))
	}
	if req.Msg.GetKind() == supervision.SignalMeasurement {
		principal, ok := identity.PrincipalFromContext(ctx)
		if !ok || principal.Kind != identity.ActorAgent || !principal.IsVerified() || principal.Subject == "" || principal.Subject != req.Msg.GetRunId() {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("typed measurement run must match the verified caller run"))
		}
	}
	out, err := s.RecordCallerSignal(ctx, req.Msg)
	if errors.Is(err, supervision.ErrSignalKindNotAccepted) {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if err != nil {
		return nil, watchConnectError(err)
	}
	return connect.NewResponse(out), nil
}
