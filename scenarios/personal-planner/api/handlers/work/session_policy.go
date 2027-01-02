package work

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"

	"personal-planner/internal/httpx"
	"personal-planner/internal/sessionpolicy"
	"personal-planner/internal/work"
)

func (h *connectHandler) GetWorkSessionPolicy(ctx context.Context, req *connect.Request[workv1.GetWorkSessionPolicyRequest]) (*connect.Response[workv1.WorkSessionPolicyView], error) {
	state, err := h.deps.SessionPolicies.Get(ctx, req.Msg.WorkItemId)
	if err != nil {
		return nil, work.ToConnectError(err)
	}
	return sessionPolicyView(req.Msg.WorkItemId, state)
}

func (h *connectHandler) SetWorkSessionPolicy(ctx context.Context, req *connect.Request[workv1.SetWorkSessionPolicyRequest]) (*connect.Response[workv1.WorkSessionPolicyView], error) {
	in := req.Msg
	if in.ExpectedRevision == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("expected session policy revision is required"))
	}
	var policy *sessionpolicy.Policy
	if p := in.GetPolicy(); p != nil {
		policy = &sessionpolicy.Policy{
			AllowSplit: p.AllowSplit, AllowShortFinal: p.AllowShortFinal,
			MinimumMinutes: int(p.MinimumMinutes), PreferredMinutes: int(p.PreferredMinutes),
			MaximumMinutes: int(p.MaximumMinutes), SetupMinutes: int(p.SetupMinutes),
		}
	} else if !in.GetClear() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("provide a session policy or request a clear"))
	}
	state, err := h.deps.SessionPolicies.Set(ctx, in.WorkItemId, *in.ExpectedRevision, policy)
	var conflict work.ErrSessionPolicyRevision
	if errors.As(err, &conflict) {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	if err != nil {
		return nil, work.ToConnectError(err)
	}
	return sessionPolicyView(in.WorkItemId, state)
}

func sessionPolicyView(id string, state sessionpolicy.State) (*connect.Response[workv1.WorkSessionPolicyView], error) {
	view := &workv1.WorkSessionPolicyView{WorkItemId: id, Revision: state.Revision}
	if p := state.Policy; p != nil {
		minimum, minErr := httpx.Int32(p.MinimumMinutes, "minimum session minutes")
		preferred, preferredErr := httpx.Int32(p.PreferredMinutes, "preferred session minutes")
		maximum, maxErr := httpx.Int32(p.MaximumMinutes, "maximum session minutes")
		setup, setupErr := httpx.Int32(p.SetupMinutes, "session setup minutes")
		if err := errors.Join(minErr, preferredErr, maxErr, setupErr); err != nil {
			return nil, err
		}
		view.Policy = &workv1.SessionPolicy{
			AllowSplit: p.AllowSplit, AllowShortFinal: p.AllowShortFinal,
			MinimumMinutes: minimum, PreferredMinutes: preferred,
			MaximumMinutes: maximum, SetupMinutes: setup,
		}
	}
	return connect.NewResponse(view), nil
}
