package work

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	"personal-planner/internal/work"
	"personal-planner/internal/workdeps"
)

func (h *connectHandler) GetWorkPrerequisites(ctx context.Context, req *connect.Request[v.GetWorkPrerequisitesRequest]) (*connect.Response[v.WorkPrerequisitesView], error) {
	result, err := h.deps.Dependencies.Get(ctx, req.Msg.WorkItemId)
	if err != nil {
		return nil, dependencyError(err)
	}
	return connect.NewResponse(dependencyView(result)), nil
}

func (h *connectHandler) SetWorkPrerequisites(ctx context.Context, req *connect.Request[v.SetWorkPrerequisitesRequest]) (*connect.Response[v.WorkPrerequisitesView], error) {
	in := workdeps.Edit{WorkItemID: req.Msg.WorkItemId, ExpectedRevision: req.Msg.ExpectedRevision, IdempotencyKey: req.Msg.IdempotencyKey}
	for _, item := range req.Msg.Prerequisites {
		edge := workdeps.Edge{PredecessorID: item.GetWorkItemId(), LagMinutes: item.GetLagMinutes()}
		if wait := item.GetPassiveWait(); wait != nil {
			edge.WaitLabel, edge.Earliest, edge.Latest = wait.Label, wait.ReleaseEarliest, wait.ReleaseLatest
		}
		in.Edges = append(in.Edges, edge)
	}
	result, err := h.deps.Dependencies.Set(ctx, in)
	if err != nil {
		return nil, dependencyError(err)
	}
	return connect.NewResponse(dependencyView(result)), nil
}

func dependencyView(result workdeps.Set) *v.WorkPrerequisitesView {
	out := &v.WorkPrerequisitesView{WorkItemId: result.WorkItemID, Revision: result.Revision}
	for _, edge := range result.Dependencies {
		item := &v.WorkPrerequisite{LagMinutes: edge.LagMinutes}
		if edge.PredecessorID != "" {
			item.Prerequisite = &v.WorkPrerequisite_WorkItemId{WorkItemId: edge.PredecessorID}
		} else {
			item.Prerequisite = &v.WorkPrerequisite_PassiveWait{PassiveWait: &v.PassivePrerequisite{
				Label: edge.WaitLabel, ReleaseEarliest: edge.Earliest, ReleaseLatest: edge.Latest,
			}}
		}
		resolved := &v.ResolvedWorkPrerequisite{Dependency: item, State: edge.State}
		if !edge.ReleasedAt.IsZero() {
			resolved.ReleasedAt = workdeps.Release(edge.ReleasedAt, edge.LagMinutes).Format(time.RFC3339Nano)
		}
		out.Prerequisites = append(out.Prerequisites, resolved)
	}
	return out
}

func dependencyError(err error) error {
	var invalid workdeps.ErrInvalidGraph
	if errors.As(err, &invalid) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	var revision workdeps.ErrGraphRevision
	if errors.As(err, &revision) {
		return connect.NewError(connect.CodeAborted, err)
	}
	var conflict workdeps.ErrGraphCommandConflict
	if errors.As(err, &conflict) {
		return connect.NewError(connect.CodeAlreadyExists, err)
	}
	return work.ToConnectError(err)
}
