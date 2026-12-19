// Package inbox exposes the Inbox read model and triage commands over Connect.
package inbox

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/schedule"
	"google.golang.org/protobuf/types/known/timestamppb"

	inboxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"

	commitmentsH "personal-planner/handlers/commitments"
	"personal-planner/handlers/portfoliostatus"
	workH "personal-planner/handlers/work"
	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/httpx"
	d "personal-planner/internal/inbox"
	"personal-planner/internal/module"
	"personal-planner/internal/portfoliosync"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/work"
	"personal-planner/internal/workspaceaccess"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "inbox_list", Path: inboxconnect.InboxServiceListInboxProcedure, Method: "POST", Summary: "List the Inbox", Description: "Returns everything that needs the owner's decision, each with its allowed actions: captured work without a day, source requests, Content Desk owner work, actionable Portfolio rows, changed source bookings and Portfolio changes; or the Someday view.", Category: "inbox"},
	{ID: "inbox_count", Path: inboxconnect.InboxServiceCountInboxProcedure, Method: "POST", Summary: "Count the Inbox", Description: "Returns the number of items waiting for a decision.", Category: "inbox"},
	{ID: "inbox_triage", Path: inboxconnect.InboxServiceTriageInboxItemProcedure, Method: "POST", Summary: "Decide an Inbox item", Description: "Applies one of the item's allowed actions (today, schedule, goal, someday, drop, estimate, keep, release, accept, move); returns an undo token when the decision can be undone.", Category: "inbox"},
	{ID: "inbox_undo_triage", Path: inboxconnect.InboxServiceUndoTriageProcedure, Method: "POST", Summary: "Undo an Inbox decision", Description: "Puts a triaged item back while nothing has changed it since.", Category: "inbox"},
	{ID: "inbox_preview_move", Path: inboxconnect.InboxServicePreviewInboxMoveProcedure, Method: "POST", Summary: "Preview moving a block a Portfolio change affects", Description: "Checks a destination for one affected block and returns a proposal to apply with the MOVE action.", Category: "inbox"},
}

func Schema() string { return d.Schema() }

// Module mounts the Inbox. portfolio is this installation's Portfolio (nil
// without one); reading the Inbox refreshes it when due.
func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger, portfolio *portfoliosync.Sync) module.Module {
	deps := d.Deps{
		Work:     work.NewStore(db, clock, work.StoreOptions{}),
		Sources:  sourceintake.NewStore(db, clock),
		Promises: commitmentsH.NewService(db, clock),
		Moves:    calendar.NewService(calendar.NewSQLiteRepository(db, clock)),
	}
	if portfolio != nil {
		deps.Portfolio = portfolio.For(db)
	}
	service := d.NewService(db, clock, deps)
	path, handler := inboxconnect.NewInboxServiceHandler(&connectHandler{service: service, logger: logger, resolve: discovery.ResolveExternalURL})
	return module.Module{Name: "inbox", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}}
}

type connectHandler struct {
	service *d.Service
	logger  *log.Logger
	// resolve turns a source request's owner route into the absolute address
	// the item carries as open_url.
	resolve sourceintake.URLResolver
}

func (h *connectHandler) ListInbox(ctx context.Context, req *connect.Request[inboxv1.ListInboxRequest]) (*connect.Response[inboxv1.ListInboxResponse], error) {
	view := d.ViewInbox
	if req.Msg.View == inboxv1.InboxView_INBOX_VIEW_SOMEDAY {
		view = d.ViewSomeday
	}
	list, err := h.service.List(ctx, view)
	if err != nil {
		return nil, h.fail("ListInbox", err)
	}
	out := &inboxv1.ListInboxResponse{Portfolio: portfoliostatus.ToProto(list.Portfolio), Items: make([]*inboxv1.InboxItem, 0, len(list.Items))}
	links := sourceintake.NewOwnerLinks(ctx, h.resolve)
	for _, item := range list.Items {
		converted, err := itemToProto(item)
		if err != nil {
			return nil, err
		}
		converted.OpenUrl = links.OpenURL(item.OwnerApp, item.OwnerRoute)
		out.Items = append(out.Items, converted)
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CountInbox(ctx context.Context, _ *connect.Request[inboxv1.CountInboxRequest]) (*connect.Response[inboxv1.CountInboxResponse], error) {
	count, err := h.service.Count(ctx)
	if err != nil {
		return nil, h.fail("CountInbox", err)
	}
	total, err := httpx.Int32(count, "inbox count")
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&inboxv1.CountInboxResponse{Count: total}), nil
}

func (h *connectHandler) TriageInboxItem(ctx context.Context, req *connect.Request[inboxv1.TriageInboxItemRequest]) (*connect.Response[inboxv1.TriageInboxItemResponse], error) {
	owner, err := workspaceaccess.RequestKey(ctx, req.Header())
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("open your private workspace to triage"))
	}
	in := req.Msg
	action, ok := actionsFromProto[in.Action]
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose one of the item's allowed actions"))
	}
	triage := d.TriageInput{Ref: refFromProto(in.Ref), Action: action, LocalDate: in.LocalDate, GoalID: in.GoalId,
		ProposalID: in.ProposalId, ExpectedScheduleRevision: in.ExpectedScheduleRevision, IdempotencyKey: in.IdempotencyKey}
	if in.StartMinutes != nil {
		start := int(*in.StartMinutes)
		triage.StartMinutes = &start
	}
	if in.EstimateMinutes != nil {
		minutes := int(*in.EstimateMinutes)
		triage.EstimateMinutes = &minutes
	}
	result, err := h.service.Triage(ctx, owner, triage)
	if err != nil {
		return nil, h.fail("TriageInboxItem", err)
	}
	out := &inboxv1.TriageInboxItemResponse{UndoToken: result.UndoToken, WorkItemId: result.WorkItemID}
	if result.Reservation != nil {
		if out.Reservation, err = workH.ReservationToProto(*result.Reservation); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) UndoTriage(ctx context.Context, req *connect.Request[inboxv1.UndoTriageRequest]) (*connect.Response[inboxv1.UndoTriageResponse], error) {
	owner, err := workspaceaccess.RequestKey(ctx, req.Header())
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("open your private workspace to undo"))
	}
	ref, err := h.service.Undo(ctx, owner, req.Msg.UndoToken)
	if err != nil {
		return nil, h.fail("UndoTriage", err)
	}
	return connect.NewResponse(&inboxv1.UndoTriageResponse{Ref: refToProto(ref)}), nil
}

func (h *connectHandler) PreviewInboxMove(ctx context.Context, req *connect.Request[inboxv1.PreviewInboxMoveRequest]) (*connect.Response[inboxv1.PreviewInboxMoveResponse], error) {
	in := req.Msg
	preview, err := h.service.PreviewMove(ctx, d.MovePreviewInput{Ref: refFromProto(in.Ref), AllocationID: in.AllocationId,
		LocalDate: in.LocalDate, StartMinutes: int(in.StartMinutes)})
	if err != nil {
		return nil, h.fail("PreviewInboxMove", err)
	}
	before, err := blockToProto(preview.Before)
	if err != nil {
		return nil, err
	}
	start, startErr := httpx.Int32(preview.StartMinutes, "move start")
	minutes, minutesErr := httpx.Int32(preview.Minutes, "move minutes")
	if err := errors.Join(startErr, minutesErr); err != nil {
		return nil, err
	}
	return connect.NewResponse(&inboxv1.PreviewInboxMoveResponse{ProposalId: preview.ProposalID, ExpectedScheduleRevision: preview.BaseRevision,
		Feasible: preview.Feasible, Reason: preview.Reason, Before: before, LocalDate: preview.LocalDate, StartMinutes: start, DurationMinutes: minutes}), nil
}

func (h *connectHandler) fail(method string, err error) error {
	mapped := toConnectError(err)
	if connect.CodeOf(mapped) == connect.CodeInternal && h.logger != nil {
		h.logger.Printf("inbox.%s: %v", method, err)
	}
	return mapped
}

func toConnectError(err error) error {
	var invalid d.ErrInvalid
	var sourceInvalid sourceintake.Invalid
	var allocation calendar.ErrAllocationRevisionConflict
	switch {
	case errors.As(err, &invalid), errors.As(err, &sourceInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, d.ErrNotFound), errors.Is(err, sourceintake.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, d.ErrKeyConflict), errors.Is(err, sourceintake.ErrConflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.As(err, &allocation):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, d.ErrNotAllowed), errors.Is(err, d.ErrNoFreeTime), errors.Is(err, d.ErrUndoUnavailable),
		errors.Is(err, sourceintake.ErrStale), errors.Is(err, sourceintake.ErrWithdrawn), errors.Is(err, sourceintake.ErrPreview),
		errors.Is(err, sourceintake.ErrAccepted), errors.Is(err, sourceintake.ErrUnavailableSlot), errors.Is(err, sourceintake.ErrUnsupported):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	// The stores the Inbox decides through own their own error vocabulary.
	for _, mapping := range []func(error) error{calendar.ToConnectError, commitments.ToConnectError} {
		if mapped := mapping(err); connect.CodeOf(mapped) != connect.CodeInternal && connect.CodeOf(mapped) != connect.CodeUnknown {
			return mapped
		}
	}
	return work.ToConnectError(err)
}

var kindsToProto = map[d.ItemKind]inboxv1.InboxItemKind{
	d.KindWork:              inboxv1.InboxItemKind_INBOX_ITEM_KIND_WORK,
	d.KindSourceRequest:     inboxv1.InboxItemKind_INBOX_ITEM_KIND_SOURCE_REQUEST,
	d.KindPortfolioAction:   inboxv1.InboxItemKind_INBOX_ITEM_KIND_PORTFOLIO_ACTION,
	d.KindOwnerWork:         inboxv1.InboxItemKind_INBOX_ITEM_KIND_OWNER_WORK,
	d.KindReservationReview: inboxv1.InboxItemKind_INBOX_ITEM_KIND_RESERVATION_REVIEW,
	d.KindPortfolioChange:   inboxv1.InboxItemKind_INBOX_ITEM_KIND_PORTFOLIO_CHANGE,
}

var actionsToProto = map[d.Action]inboxv1.TriageAction{
	d.ActionToday:    inboxv1.TriageAction_TRIAGE_ACTION_TODAY,
	d.ActionSchedule: inboxv1.TriageAction_TRIAGE_ACTION_SCHEDULE,
	d.ActionGoal:     inboxv1.TriageAction_TRIAGE_ACTION_GOAL,
	d.ActionSomeday:  inboxv1.TriageAction_TRIAGE_ACTION_SOMEDAY,
	d.ActionDrop:     inboxv1.TriageAction_TRIAGE_ACTION_DROP,
	d.ActionEstimate: inboxv1.TriageAction_TRIAGE_ACTION_ESTIMATE,
	d.ActionKeep:     inboxv1.TriageAction_TRIAGE_ACTION_KEEP,
	d.ActionRelease:  inboxv1.TriageAction_TRIAGE_ACTION_RELEASE,
	d.ActionAccept:   inboxv1.TriageAction_TRIAGE_ACTION_ACCEPT,
	d.ActionMove:     inboxv1.TriageAction_TRIAGE_ACTION_MOVE,
}

var actionsFromProto = func() map[inboxv1.TriageAction]d.Action {
	out := make(map[inboxv1.TriageAction]d.Action, len(actionsToProto))
	for domain, wire := range actionsToProto {
		out[wire] = domain
	}
	return out
}()

func refToProto(ref d.Ref) *inboxv1.InboxItemRef {
	return &inboxv1.InboxItemRef{Kind: kindsToProto[ref.Kind], Id: ref.ID}
}

func refFromProto(ref *inboxv1.InboxItemRef) d.Ref {
	for domain, wire := range kindsToProto {
		if wire == ref.GetKind() {
			return d.Ref{Kind: domain, ID: ref.GetId()}
		}
	}
	return d.Ref{ID: ref.GetId()}
}

func optionalInt32(value *int, field string) (*int32, error) {
	if value == nil {
		return nil, nil
	}
	out, err := httpx.Int32(*value, field)
	return &out, err
}

func itemToProto(item d.Item) (*inboxv1.InboxItem, error) {
	estimate, estimateErr := optionalInt32(item.EstimateMinutes, "inbox estimate")
	start, startErr := optionalInt32(item.StartMinutes, "inbox start")
	if err := errors.Join(estimateErr, startErr); err != nil {
		return nil, err
	}
	out := &inboxv1.InboxItem{
		Ref: refToProto(item.Ref), Title: item.Title, SourceId: item.SourceID, SourceLabel: item.SourceLabel, CalendarSourceId: item.CalendarSourceID, Line: item.Line,
		Note: item.Note, EstimateMinutes: estimate, Date: item.Date, Late: item.Late, StartMinutes: start, OwnerRoute: item.OwnerRoute,
		WorkKind: workH.KindToProto(item.WorkKind), GoalId: item.GoalID, DueDate: item.DueDate, SourceState: item.SourceState,
	}
	if !item.ReceivedAt.IsZero() {
		out.ReceivedAt = timestamppb.New(item.ReceivedAt.UTC())
	}
	if item.PortfolioLine != "" || item.PortfolioMilestone != "" {
		out.PortfolioRef = &inboxv1.PortfolioRef{Line: item.PortfolioLine, Milestone: item.PortfolioMilestone}
	}
	for _, action := range item.Allowed {
		out.AllowedActions = append(out.AllowedActions, actionsToProto[action])
	}
	if review := item.Review; review != nil {
		start, startErr := httpx.Int32(review.StartMinutes, "review start")
		minutes, minutesErr := httpx.Int32(review.Minutes, "review minutes")
		if err := errors.Join(startErr, minutesErr); err != nil {
			return nil, err
		}
		out.Review = &inboxv1.ReservationReview{Reason: review.Reason, LocalDate: review.LocalDate, StartMinutes: start, DurationMinutes: minutes}
	}
	if change := item.Change; change != nil {
		converted := &inboxv1.PortfolioChange{Kind: change.Kind, BeforeTargetDate: change.BeforeTargetDate, AfterTargetDate: change.AfterTargetDate,
			Reason: change.Reason, BaselineAccepted: change.BaselineAccepted}
		for _, promise := range change.Promises {
			converted.Promises = append(converted.Promises, &inboxv1.FollowingPromise{Id: promise.ID, Result: promise.Result, PromisedDate: promise.PromisedDate})
		}
		for _, block := range change.Affected {
			affected, err := blockToProto(block)
			if err != nil {
				return nil, err
			}
			converted.Affected = append(converted.Affected, affected)
		}
		out.PortfolioChange = converted
	}
	return out, nil
}

func blockToProto(block d.AffectedBlock) (*inboxv1.AffectedBlock, error) {
	start, startErr := httpx.Int32(block.StartMinutes, "block start")
	minutes, minutesErr := httpx.Int32(block.Minutes, "block minutes")
	if err := errors.Join(startErr, minutesErr); err != nil {
		return nil, err
	}
	return &inboxv1.AffectedBlock{AllocationId: block.AllocationID, WorkItemId: block.WorkItemID, Title: block.Title,
		LocalDate: block.LocalDate, StartMinutes: start, DurationMinutes: minutes}, nil
}
