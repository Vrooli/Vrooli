package channelmanager

import (
	"context"
	"errors"
	"time"

	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/operator"
	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
)

func (h *api) GetBrowserExecutionReview(ctx context.Context, req *connect.Request[pb.GetBrowserExecutionReviewRequest]) (*connect.Response[pb.GetBrowserExecutionReviewResponse], error) {
	if !operator.Verified(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, errBrowserOperator)
	}
	inspector, ok := h.browser.(core.BrowserInspector)
	if !ok || inspector == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("browser execution review is not configured"))
	}
	ledger, err := h.store.Snapshot(ctx, h.service)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("ledger unavailable"))
	}
	a := ledger.Actions[req.Msg.ActionId]
	if a == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("action not found"))
	}
	id := a.ExecutionID
	if id == "" && a.Status == core.Executing && a.Executor == "browser" {
		id, err = h.lookupBrowser(ctx, a.ID)
	}
	if err != nil || id == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, core.ErrReconcile)
	}
	review, err := inspector.Inspect(ctx, id)
	if err != nil || review.ExecutionID != id {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("could not verify the original execution"))
	}
	return connect.NewResponse(&pb.GetBrowserExecutionReviewResponse{ExecutionId: review.ExecutionID, Status: review.Status, Failure: review.Failure, ArtifactRefs: review.ArtifactRefs}), nil
}

func (h *api) lookupBrowser(ctx context.Context, actionID string) (string, error) {
	lookup, ok := h.browser.(core.BrowserLookup)
	if !ok {
		return "", core.ErrReconcile
	}
	id, err := lookup.Lookup(ctx, actionID)
	if err != nil || id == "" {
		return "", core.ErrReconcile
	}
	return id, nil
}

func (h *api) RecoverBrowserAction(ctx context.Context, req *connect.Request[pb.DispatchBrowserActionRequest]) (*connect.Response[pb.DispatchBrowserActionResponse], error) {
	if !operator.Verified(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, errBrowserOperator)
	}
	id, err := h.resolveBrowserAttempt(ctx, req.Msg.ActionId, false)
	if err != nil {
		return nil, gateError(err)
	}
	return connect.NewResponse(&pb.DispatchBrowserActionResponse{ExecutionId: id}), nil
}

func (h *api) dispatchAndRecord(ctx context.Context, actionID string) (string, error) {
	return h.resolveBrowserAttempt(ctx, actionID, true)
}

func (h *api) resolveBrowserAttempt(ctx context.Context, actionID string, allowInitial bool) (string, error) {
	ledger, err := h.store.Snapshot(ctx, h.service)
	if err != nil {
		return "", err
	}
	var id string
	var artifacts []string
	if a := ledger.Actions[actionID]; a != nil && a.Status == core.Executing && a.Executor == "browser" {
		if a.ExecutionID != "" {
			return a.ExecutionID, nil
		}
		// A repeat after a disconnect is strictly lookup-only.
		id, err = h.lookupBrowser(ctx, actionID)
	} else {
		if !allowInitial || h.browser == nil {
			return "", core.ErrReconcile
		}
		assignment, startErr := ledger.BeginBrowser(actionID)
		if startErr != nil {
			return "", startErr
		}
		if err = h.store.Save(ctx, ledger); err != nil {
			return "", err
		}
		id, artifacts, err = h.browser.Dispatch(ctx, assignment.ProfileRef, assignment.WorkflowRef, actionID)
	}
	if err != nil || id == "" {
		return "", core.ErrReconcile
	}
	// Persist the acknowledgement even when the caller lost its connection.
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	ledger, err = h.store.Snapshot(persist, h.service)
	if err != nil {
		return "", core.ErrReconcile
	}
	if err := ledger.RecordBrowserExecution(actionID, id, artifacts); err != nil {
		return "", err
	}
	if err := h.store.Save(persist, ledger); err != nil {
		return "", core.ErrReconcile
	}
	return id, nil
}
