package main

import (
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	inboxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"

	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/sourceintake"
)

// The Inbox end to end: one list over Planner work and source requests, the
// badge count, triage into a day for both kinds, and undo.
func TestPrivateWorkspaceInboxTriage(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now().UTC()
	owner := workspaceJWT(t, key, "inbox-owner", testAudience, now.Add(time.Hour))
	other := workspaceJWT(t, key, "inbox-other", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	inbox := inboxconnect.NewInboxServiceClient(server.Client(), server.URL)
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	tomorrow := now.AddDate(0, 0, 1)
	date := tomorrow.Format(time.DateOnly)
	midnight := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 0, 0, 0, 0, time.UTC)
	workEveryDay(t, server, owner)

	captured, err := tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{Title: "Call the bank", RemainingMinutes: 20, IdempotencyKey: "inbox-capture"}, owner))
	require.NoError(t, err)
	minutes := 25
	var request sourceintake.Entry
	sourceCall(t, server, http.MethodPost, sourceintakeH.Root+"/intents", owner, sourceintake.Delivery{CommandKey: "inbox-delivery", Intent: sourceintake.Intent{
		SchemaVersion: 1, Title: "Review the synthetic run", Kind: "human_work", Attention: "exclusive",
		Source:      sourceintake.Reference{AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: "inbox-run", SourceRevision: "r1", Sequence: 1},
		Effort:      &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &minutes}},
		Timing:      &sourceintake.Timing{Zone: "UTC", PreferredDate: date, EligibleWindows: []sourceintake.Window{{Start: midnight.Add(9 * time.Hour), End: midnight.Add(13 * time.Hour)}}},
		Constraints: &sourceintake.Constraints{Version: "c1", ValidatedAt: now, ValidUntil: now.Add(48 * time.Hour), AllowedActions: []string{"reserve_review"}},
	}}, http.StatusOK, &request)

	listed, err := inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetItems(), 2)
	require.Equal(t, inboxv1.InboxItemKind_INBOX_ITEM_KIND_WORK, listed.Msg.GetItems()[0].GetRef().GetKind())
	source := listed.Msg.GetItems()[1]
	require.Equal(t, request.ID, source.GetRef().GetId())
	require.Equal(t, "agent-work", source.GetSourceId())
	// The fixture source has no app, so its request carries no open address.
	require.Empty(t, source.GetOpenUrl())
	require.Equal(t, int32(25), source.GetEstimateMinutes())
	require.NotContains(t, source.GetAllowedActions(), inboxv1.TriageAction_TRIAGE_ACTION_GOAL)
	count, err := inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(2), count.Msg.GetCount())
	empty, err := inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, other))
	require.NoError(t, err)
	require.Zero(t, empty.Msg.GetCount(), "the Inbox is private to its workspace")

	// Planner work: schedule a timed slot tomorrow, then undo.
	workRef := &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_WORK, Id: captured.Msg.GetWorkItem().GetId()}
	placed, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: workRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_SCHEDULE,
		LocalDate: date, StartMinutes: proto.Int32(14 * 60), IdempotencyKey: "triage-work"}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(14*60), placed.Msg.GetReservation().GetStartMinutes())
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: placed.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)

	// Source request: the first slot the source and calendar accept.
	sourceRef := &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_SOURCE_REQUEST, Id: request.ID}
	_, err = inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: sourceRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_GOAL, GoalId: "g", IdempotencyKey: "triage-goal"}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	scheduled, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: sourceRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_SCHEDULE,
		LocalDate: date, IdempotencyKey: "triage-source"}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(9*60), scheduled.Msg.GetReservation().GetStartMinutes())
	require.Equal(t, int32(25), scheduled.Msg.GetReservation().GetDurationMinutes())
	replayed, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: sourceRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_SCHEDULE,
		LocalDate: date, IdempotencyKey: "triage-source"}, owner))
	require.NoError(t, err)
	require.Equal(t, scheduled.Msg.GetUndoToken(), replayed.Msg.GetUndoToken())

	// Source-managed work stays read-only to Planner's work verbs.
	managed := scheduled.Msg.GetWorkItemId()
	got, err := tasks.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: managed}, owner))
	require.NoError(t, err)
	require.True(t, got.Msg.GetWorkItem().GetReadOnly())
	_, err = tasks.UpdateWorkItem(ctx, workspaceRequest(&workv1.UpdateWorkItemRequest{Id: managed, ExpectedRevision: got.Msg.GetWorkItem().GetRevision(), Title: proto.String("Mine now")}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = tasks.CompleteWork(ctx, workspaceRequest(&workv1.CompleteWorkRequest{Id: managed}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = tasks.DropWork(ctx, workspaceRequest(&workv1.DropWorkRequest{Id: managed}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	reservations, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, owner))
	require.NoError(t, err)
	require.Len(t, reservations.Msg.GetAllocations(), 1)
	back, err := inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: scheduled.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	require.Equal(t, request.ID, back.Msg.GetRef().GetId())
	reservations, err = calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, owner))
	require.NoError(t, err)
	require.Empty(t, reservations.Msg.GetAllocations())
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: scheduled.Msg.GetUndoToken()}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// Declining is durable and undoable.
	dropped, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: sourceRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_DROP, IdempotencyKey: "triage-drop"}, owner))
	require.NoError(t, err)
	count, err = inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(1), count.Msg.GetCount())
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: dropped.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	count, err = inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(2), count.Msg.GetCount())
}

// The Inbox composes the owner's other decisions too: a booked request that
// changed asks keep-or-release, a Content Desk request of unknown length takes
// the owner's estimate, and Portfolio moves preview through the Inbox.
func TestPrivateWorkspaceInboxReviewsAndEstimates(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now().UTC()
	owner := workspaceJWT(t, key, "inbox-review-owner", testAudience, now.Add(time.Hour))
	portfolio := &contentDeskPortfolio{}
	server, stop := openWorkspaceRuntimeWithPortfolio(t, t.TempDir(), config, ownedPortfolio(portfolio, "inbox-review-owner"))
	t.Cleanup(stop)
	ctx := t.Context()
	inbox := inboxconnect.NewInboxServiceClient(server.Client(), server.URL)
	tomorrow := now.AddDate(0, 0, 1)
	date := tomorrow.Format(time.DateOnly)
	midnight := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 0, 0, 0, 0, time.UTC)
	workEveryDay(t, server, owner)
	deliver := func(revision string, sequence int64) sourceintake.Entry {
		minutes := 25
		var entry sourceintake.Entry
		sourceCall(t, server, http.MethodPost, sourceintakeH.Root+"/intents", owner, sourceintake.Delivery{CommandKey: "review-delivery-" + revision, Intent: sourceintake.Intent{
			SchemaVersion: 1, Title: "Review the synthetic run", Kind: "human_work", Attention: "exclusive",
			Source:      sourceintake.Reference{AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: "review-run", SourceRevision: revision, Sequence: sequence},
			Effort:      &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &minutes}},
			Timing:      &sourceintake.Timing{Zone: "UTC", PreferredDate: date, EligibleWindows: []sourceintake.Window{{Start: midnight.Add(9 * time.Hour), End: midnight.Add(13 * time.Hour)}}},
			Constraints: &sourceintake.Constraints{Version: "c1", ValidatedAt: now, ValidUntil: now.Add(48 * time.Hour), AllowedActions: []string{"reserve_review"}},
		}}, http.StatusOK, &entry)
		return entry
	}
	request := deliver("r1", 1)
	listed, err := inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetItems(), 1)
	require.Equal(t, "Run review", listed.Msg.GetItems()[0].GetLine(), "the object type reads as its registered label")
	sourceRef := &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_SOURCE_REQUEST, Id: request.ID}
	_, err = inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: sourceRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_SCHEDULE,
		LocalDate: date, IdempotencyKey: "review-book"}, owner))
	require.NoError(t, err)

	deliver("r2", 2)
	listed, err = inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetItems(), 1)
	review := listed.Msg.GetItems()[0]
	require.Equal(t, inboxv1.InboxItemKind_INBOX_ITEM_KIND_RESERVATION_REVIEW, review.GetRef().GetKind())
	require.Equal(t, "changed", review.GetReview().GetReason())
	require.Equal(t, date, review.GetReview().GetLocalDate())
	require.Equal(t, int32(9*60), review.GetReview().GetStartMinutes())
	require.Equal(t, []inboxv1.TriageAction{inboxv1.TriageAction_TRIAGE_ACTION_KEEP, inboxv1.TriageAction_TRIAGE_ACTION_RELEASE}, review.GetAllowedActions())
	released, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: review.GetRef(), Action: inboxv1.TriageAction_TRIAGE_ACTION_RELEASE, IdempotencyKey: "review-release"}, owner))
	require.NoError(t, err)
	listed, err = inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, inboxv1.InboxItemKind_INBOX_ITEM_KIND_SOURCE_REQUEST, listed.Msg.GetItems()[0].GetRef().GetKind(), "released time returns the request")
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: released.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	count, err := inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, owner))
	require.NoError(t, err)
	require.Zero(t, count.Msg.GetCount(), "undo holds the time again under the current version")

	portfolio.publish(t, server, owner, sourceintake.ContentDeskWorkIntent{
		ID: "desk-1", Revision: 1, SourceRevisionID: "srv-1", SemanticType: "review", Status: "open", TimeZone: "UTC", ObservedAt: now,
		OwnerRoute: "/content?workIntentId=desk-1", CompletionMeaning: "The draft is reviewed",
	})
	deskRef := &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_OWNER_WORK, Id: "desk-1"}
	listed, err = inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetItems(), 1)
	waiting := listed.Msg.GetItems()[0]
	require.Equal(t, deskRef.GetKind(), waiting.GetRef().GetKind())
	require.Equal(t, "Content work", waiting.GetLine())
	require.Equal(t, "The draft is reviewed", waiting.GetNote())
	require.Nil(t, waiting.EstimateMinutes)
	require.Contains(t, waiting.GetAllowedActions(), inboxv1.TriageAction_TRIAGE_ACTION_ESTIMATE)
	require.NotContains(t, waiting.GetAllowedActions(), inboxv1.TriageAction_TRIAGE_ACTION_TODAY)
	_, err = inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: deskRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_ESTIMATE, IdempotencyKey: "desk-no-minutes"}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	estimated, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: deskRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_ESTIMATE,
		EstimateMinutes: proto.Int32(40), IdempotencyKey: "desk-estimate"}, owner))
	require.NoError(t, err)
	listed, err = inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(40), listed.Msg.GetItems()[0].GetEstimateMinutes())
	require.Contains(t, listed.Msg.GetItems()[0].GetAllowedActions(), inboxv1.TriageAction_TRIAGE_ACTION_TODAY)
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: estimated.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)

	_, err = inbox.PreviewInboxMove(ctx, workspaceRequest(&inboxv1.PreviewInboxMoveRequest{
		Ref:          &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_PORTFOLIO_CHANGE, Id: "step:O10:M2"},
		AllocationId: "none", LocalDate: date, StartMinutes: 600,
	}, owner))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "only a current Portfolio change's blocks move here")
}
