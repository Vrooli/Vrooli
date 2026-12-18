package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/sourceintake"
)

// [REQ:PLAN-P1-007]
func TestPrivateWorkspaceSourceIntake(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now().UTC()
	alice := workspaceJWT(t, key, "agent-review-fixture-owner", testAudience, now.Add(time.Hour))
	bob := workspaceJWT(t, key, "agent-review-second-owner", testAudience, now.Add(time.Hour))
	workspaceRoot := t.TempDir()
	server, stop := openWorkspaceRuntime(t, workspaceRoot, config)
	t.Cleanup(stop)
	ctx := t.Context()
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	root := sourceintakeH.Root
	tomorrow := now.AddDate(0, 0, 1)
	date := tomorrow.Format("2006-01-02")
	at := func(hour, minute int) time.Time {
		return time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), hour, minute, 0, 0, time.UTC)
	}
	minutes, original := 25, 45
	delivery := sourceintake.Delivery{CommandKey: "fixture-" + uuid.NewString(), Intent: sourceintake.Intent{
		SchemaVersion: 1, Source: sourceintake.Reference{
			AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: "fixture-agent-run",
			SourceRevision: "opaque-z-first", Sequence: 1,
		},
		Title: "Review the synthetic run", Kind: "human_work", Attention: "exclusive",
		Effort: &sourceintake.Effort{Basis: "source", Original: &original, Remaining: sourceintake.Remaining{Central: &minutes}},
		Timing: &sourceintake.Timing{
			Zone: "UTC", PreferredDate: date,
			EligibleWindows: []sourceintake.Window{{Start: at(9, 0), End: at(13, 0)}},
		},
		Constraints: &sourceintake.Constraints{
			Version: "fixture-constraints-1", ValidatedAt: now, ValidUntil: now.Add(48 * time.Hour),
			AllowedActions: []string{"reserve_review"},
		},
	}}
	var capabilities []sourceintake.Capability
	sourceCall(t, server, http.MethodGet, root+"/capabilities", "", nil, http.StatusUnauthorized, nil)
	sourceCall(t, server, http.MethodGet, root+"/capabilities", alice, nil, http.StatusOK, &capabilities)
	require.Len(t, capabilities, 4)
	require.False(t, capabilities[0].Live)
	require.Equal(t, sourceintake.AgentWorkSource, capabilities[0].ID)
	require.Equal(t, sourceintake.AgentManagerSource, capabilities[1].ID)
	require.Equal(t, "Agent Manager review", capabilities[1].DisplayName)
	require.False(t, capabilities[1].Live)
	require.Equal(t, sourceintake.NutritionPlannerSource, capabilities[2].ID)
	require.Equal(t, []string{"meal_prep"}, capabilities[2].SupportedObjectTypes)
	require.Equal(t, sourceintake.ContentDeskSource, capabilities[3].ID)
	require.Equal(t, []string{"marketing.work-intent"}, capabilities[3].SupportedObjectTypes)

	var first sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, delivery, http.StatusOK, &first)
	require.Equal(t, "pending", first.State)
	require.Empty(t, first.AllocationID)
	path := root + "/intents/" + first.ID
	var repeated sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, delivery, http.StatusOK, &repeated)
	require.Equal(t, first.ID, repeated.ID)
	altered := delivery
	altered.Intent.Title = "Different submitted title"
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, altered, http.StatusConflict, nil)
	altered.CommandKey = "fixture-conflicting-same-sequence"
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, altered, http.StatusConflict, nil)
	var other []sourceintake.Entry
	sourceCall(t, server, http.MethodGet, root+"/intents?source=agent-work", bob, nil, http.StatusOK, &other)
	require.Empty(t, other)
	var b sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root+"/intents", bob, delivery, http.StatusOK, &b)
	require.NotEqual(t, first.ID, b.ID)
	fake := delivery
	fake.Intent.Source.AppID = "cadence"
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, fake, http.StatusBadRequest, nil)
	sourceCall(t, server, http.MethodPost, path+"/preview", bob, sourceintake.Placement{Date: date, Start: 600}, http.StatusNotFound, nil)

	// An unrelated fixed obligation still constrains the source-filtered view.
	addBusy := func(title string, hour int) {
		t.Helper()
		_, err := calendar.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{
			IdempotencyKey: title, Event: &calv1.CalendarEvent{
				Title: title, Availability: "busy", Timezone: "UTC",
				StartAt: at(hour, 0).Format(time.RFC3339Nano), EndAt: at(hour, 30).Format(time.RFC3339Nano),
			},
		}, alice))
		require.NoError(t, err)
	}
	addBusy("Private appointment", 9)
	blocked := sourceCall(t, server, http.MethodPost, path+"/preview", alice,
		sourceintake.Placement{Date: date, Start: 540}, http.StatusConflict, nil)
	require.NotContains(t, string(blocked), "Private appointment")
	sourceCall(t, server, http.MethodPost, path+"/preview", alice,
		sourceintake.Placement{Date: date, Start: 810}, http.StatusBadRequest, nil)

	previewRequest := sourceintake.Placement{Date: date, Start: 600}
	var p sourceintake.Preview
	sourceCall(t, server, http.MethodPost, path+"/preview", alice, previewRequest, http.StatusOK, &p)
	require.Equal(t, minutes, p.Duration)
	apply := sourceintake.Apply{Placement: previewRequest, CommandKey: "owner-apply", Digest: p.Digest}

	addBusy("Another private appointment", 12)
	sourceCall(t, server, http.MethodPost, path+"/apply", alice, apply, http.StatusConflict, nil)
	sourceCall(t, server, http.MethodPost, path+"/preview", alice, previewRequest, http.StatusOK, &p)
	apply.Digest = p.Digest

	newer := delivery
	newer.CommandKey = "fixture-" + uuid.NewString()
	newer.Intent.Source.Sequence = 3
	newer.Intent.Source.SourceRevision = "opaque-a-newer"
	constraints := *newer.Intent.Constraints
	constraints.Version = "fixture-constraints-3"
	newer.Intent.Constraints = &constraints
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, newer, http.StatusOK, &repeated)
	require.Equal(t, first.ID, repeated.ID)
	outOfOrder := delivery
	outOfOrder.CommandKey = "fixture-" + uuid.NewString()
	outOfOrder.Intent.Source.Sequence = 2
	outOfOrder.Intent.Source.SourceRevision = "late-delivery"
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, outOfOrder, http.StatusOK, &repeated)
	require.EqualValues(t, 3, repeated.Intent.Source.Sequence)
	sourceCall(t, server, http.MethodPost, path+"/apply", alice, apply, http.StatusConflict, nil)
	allocations, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, alice))
	require.NoError(t, err)
	require.Empty(t, allocations.Msg.GetAllocations())

	sourceCall(t, server, http.MethodPost, path+"/preview", alice, previewRequest, http.StatusOK, &p)
	apply.Digest = p.Digest
	var accepted sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path+"/apply", alice, apply, http.StatusOK, &accepted)
	require.Equal(t, "scheduled", accepted.State)
	require.NotEmpty(t, accepted.AllocationID)
	require.Equal(t, constraints.Version, accepted.Reservation.ConstraintVersion)
	require.Equal(t, "opaque-a-newer", accepted.Reservation.SourceRevision)
	sourceCall(t, server, http.MethodPost, path+"/apply", alice, apply, http.StatusOK, &repeated)
	require.Equal(t, accepted.AllocationID, repeated.AllocationID)
	allocations, err = calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, alice))
	require.NoError(t, err)
	require.Len(t, allocations.Msg.GetAllocations(), 1)
	require.Equal(t, accepted.AllocationID, allocations.Msg.GetAllocations()[0].GetId())
	require.EqualValues(t, minutes, allocations.Msg.GetAllocations()[0].GetDurationMinutes())
	require.Zero(t, allocations.Msg.GetAllocations()[0].GetSetupMinutes())
	workID := allocations.Msg.GetAllocations()[0].GetWorkItemId()

	// Generic native commands cannot bypass source constraint and completion ownership.
	_, err = calendar.ChangeAllocation(ctx, workspaceRequest(&calv1.ChangeAllocationRequest{
		AllocationId: accepted.AllocationID, ExpectedRevision: accepted.AllocationRevision, IdempotencyKey: "native-cancel-attempt",
		Change: &calv1.ChangeAllocationRequest_Cancel{Cancel: &calv1.CancelAllocation{}},
	}, alice))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = work.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: workID}, alice))
	require.NoError(t, err, "the owner can inspect accepted work")
	policyRevision := int64(0)
	_, err = work.SetWorkSessionPolicy(ctx, workspaceRequest(&workv1.SetWorkSessionPolicyRequest{WorkItemId: workID,
		ExpectedRevision: &policyRevision, Change: &workv1.SetWorkSessionPolicyRequest_Policy{Policy: &workv1.SessionPolicy{
			AllowSplit: true, MinimumMinutes: 5, PreferredMinutes: 10, SetupMinutes: 5,
		}},
	}, alice))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "native Work does not split an authoritative source review")
	sourceCall(t, server, http.MethodPost, "/api/v1/work/"+workID+"/complete", alice, nil, http.StatusBadRequest, nil)

	tombstone := sourceintake.Delivery{CommandKey: "fixture-delete-4", Intent: sourceintake.Intent{
		SchemaVersion: 1, Removed: true, Source: newer.Intent.Source,
	}}
	tombstone.Intent.Source.Sequence = 4
	tombstone.Intent.Source.SourceRevision = "withdrawn"
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, tombstone, http.StatusOK, &repeated)
	require.Equal(t, "needs_review", repeated.State)
	require.Equal(t, accepted.AllocationID, repeated.AllocationID)
	require.Equal(t, constraints.Version, repeated.Reservation.ConstraintVersion)
	resurrection := newer
	resurrection.CommandKey = "fixture-attempt-5"
	resurrection.Intent.Source.Sequence = 5
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, resurrection, http.StatusOK, &repeated)
	require.True(t, repeated.Intent.Removed)
	require.EqualValues(t, 4, repeated.Intent.Source.Sequence)
	sourceCall(t, server, http.MethodPost, path+"/preview", alice, previewRequest, http.StatusConflict, nil)

	release := sourceintake.Release{CommandKey: "owner-release", AllocationRevision: accepted.AllocationRevision}
	sourceCall(t, server, http.MethodPost, path+"/release", bob, release, http.StatusNotFound, nil)
	staleRelease := release
	staleRelease.AllocationRevision++
	sourceCall(t, server, http.MethodPost, path+"/release", alice, staleRelease, http.StatusConflict, nil)
	repeated = sourceintake.Entry{}
	sourceCall(t, server, http.MethodPost, path+"/release", alice, release, http.StatusOK, &repeated)
	require.Equal(t, "withdrawn", repeated.State)
	require.Empty(t, repeated.AllocationID)
	sourceCall(t, server, http.MethodPost, path+"/release", alice, release, http.StatusOK, &repeated)
	allocations, err = calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, alice))
	require.NoError(t, err)
	require.Empty(t, allocations.Msg.GetAllocations())

	marker := delivery
	marker.CommandKey = "passive-run-marker"
	marker.Intent.Source.ObjectType = "run_marker"
	marker.Intent.Kind, marker.Intent.Attention = "marker", "none"
	marker.Intent.Effort = nil
	marker.Intent.Timing = &sourceintake.Timing{Zone: "UTC"}
	markerConstraints := *delivery.Intent.Constraints
	markerConstraints.AllowedActions = nil
	marker.Intent.Constraints = &markerConstraints
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, marker, http.StatusOK, &repeated)
	require.Equal(t, "marker", repeated.State)
	require.Empty(t, repeated.AllocationID)
	sourceCall(t, server, http.MethodPost, root+"/intents/"+repeated.ID+"/preview", alice, previewRequest, http.StatusBadRequest, nil)

	unknown := delivery
	unknown.CommandKey = "unknown-review-time"
	unknown.Intent.Source.ObjectID = "unknown-review-run"
	unknown.Intent.Effort = &sourceintake.Effort{Basis: "source"}
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, unknown, http.StatusOK, &repeated)
	require.Equal(t, "pending", repeated.State)
	sourceCall(t, server, http.MethodPost, root+"/intents/"+repeated.ID+"/preview", alice, previewRequest, http.StatusBadRequest, nil)

	stale := delivery
	stale.CommandKey = "expired-source-intent"
	stale.Intent.Source.ObjectID = "expired-fixture-run"
	expired := *delivery.Intent.Constraints
	expired.ValidatedAt, expired.ValidUntil = now.Add(-2*time.Hour), now.Add(-time.Hour)
	stale.Intent.Constraints = &expired
	sourceCall(t, server, http.MethodPost, root+"/intents", alice, stale, http.StatusOK, &repeated)
	require.Equal(t, "stale", repeated.State)
	sourceCall(t, server, http.MethodPost, root+"/intents/"+repeated.ID+"/preview", alice, previewRequest, http.StatusConflict, nil)

	stop()
	reopened, closeReopened := openWorkspaceRuntime(t, workspaceRoot, config)
	t.Cleanup(closeReopened)
	var afterRestart sourceintake.Entry
	sourceCall(t, reopened, http.MethodPost, root+"/intents", alice, resurrection, http.StatusOK, &afterRestart)
	require.Equal(t, first.ID, afterRestart.ID)
	require.Equal(t, "withdrawn", afterRestart.State)
	sourceCall(t, reopened, http.MethodPost, path+"/release", alice, release, http.StatusOK, &afterRestart)
	require.Empty(t, afterRestart.AllocationID)
}

func TestContentDeskWorkIntentUsesPlannerEstimateAndExistingAllocationLifecycle(t *testing.T) {
	now := time.Now().UTC()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "content-desk-fixture-owner", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	date := now.AddDate(0, 0, 2).Format(time.DateOnly)
	item := sourceintake.ContentDeskWorkIntent{
		ID: "content-work-42", Revision: 1, SourceRevisionID: "draft-rev-a", SemanticType: "review", Status: "open",
		WantedByDate: date, TimeZone: "UTC", ObservedAt: now, OwnerRoute: "/content?workIntentId=content-work-42",
		CompletionMeaning: "reviewed",
	}
	root := sourceintakeH.Root
	var pending sourceintake.Entry
	registered := sourceCall(t, server, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "content-observation-1", "intent": item}, http.StatusOK, &pending)
	require.Contains(t, string(registered), `"wantedByDate":"`+date+`"`)
	require.Equal(t, "pending", pending.State)
	require.Equal(t, sourceintake.ContentDeskSource, pending.Intent.Source.AppID)
	require.Equal(t, "marketing.work-intent", pending.Intent.Source.ObjectType)
	require.Equal(t, item.ID, pending.Intent.Source.ObjectID)
	require.Equal(t, item.Revision, pending.Intent.Source.SourceItemRevision)
	require.Equal(t, item.Revision, pending.Intent.Source.Sequence)
	require.Equal(t, item.SourceRevisionID, pending.Intent.Source.SourceRevision)
	require.Equal(t, item.OwnerRoute, pending.Intent.OwnerRoute)
	require.Equal(t, item.ObservedAt, *pending.Intent.ObservedAt)
	require.Equal(t, item.CompletionMeaning, pending.Intent.CompletionMeaning)
	require.Equal(t, date, pending.Intent.Timing.WantedByDate)
	require.Empty(t, pending.Intent.Timing.PreferredDate, "a wanted-by date is not a preferred work date")
	require.Nil(t, pending.Intent.Effort.Remaining.Central)
	require.Nil(t, pending.Intent.PlannerEstimateMinutes)
	require.NotEmpty(t, pending.WorkItemID)
	intentPath := root + "/intents/" + pending.ID

	// Source intake keeps unknown effort visible and cannot place it until a
	// Planner-owned estimate is explicitly entered by the owner.
	sourceCall(t, server, http.MethodPost, intentPath+"/preview", owner,
		sourceintake.Placement{Date: date, Start: 600}, http.StatusBadRequest, nil)
	forgedEstimate := pending.Intent
	forgedEstimate.PlannerEstimateMinutes = new(int)
	*forgedEstimate.PlannerEstimateMinutes = 15
	sourceCall(t, server, http.MethodPost, root+"/intents", owner,
		sourceintake.Delivery{CommandKey: "forged-planner-estimate", Intent: forgedEstimate}, http.StatusBadRequest, nil)
	plannerEstimate := sourceintake.PlannerEstimate{Minutes: 30, CommandKey: "planner-estimate-content-42"}
	var ready sourceintake.Entry
	sourceCall(t, server, http.MethodPost, intentPath+"/planner-estimate", owner, plannerEstimate, http.StatusOK, &ready)
	require.Equal(t, "ready", ready.State)
	require.Nil(t, ready.Intent.Effort.Remaining.Central)
	require.Equal(t, 30, *ready.Intent.PlannerEstimateMinutes)
	var replay sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "content-observation-retry", "intent": item}, http.StatusOK, &replay)
	require.Equal(t, ready.ID, replay.ID, "source replay ignores the independent Planner estimate")
	require.Equal(t, 30, *replay.Intent.PlannerEstimateMinutes)

	placement := sourceintake.Placement{Date: date, Start: 600}
	var preview sourceintake.Preview
	sourceCall(t, server, http.MethodPost, intentPath+"/preview", owner, placement, http.StatusOK, &preview)
	require.Equal(t, 30, preview.Duration)
	var accepted sourceintake.Entry
	sourceCall(t, server, http.MethodPost, intentPath+"/apply", owner,
		sourceintake.Apply{Placement: placement, CommandKey: "accept-content-42", Digest: preview.Digest}, http.StatusOK, &accepted)
	require.Equal(t, "scheduled", accepted.State)
	require.Equal(t, ready.WorkItemID, accepted.WorkItemID)
	require.Equal(t, item.ID, accepted.Intent.Source.ObjectID)
	require.NotEmpty(t, accepted.AllocationID)
	require.EqualValues(t, item.Revision, accepted.AppliedSequence)
	require.Equal(t, item.SourceRevisionID, accepted.Reservation.SourceRevision)

	// Exercise PP6's existing allocation move/apply/undo on the linked Planner
	// allocation; the source reference and Content Desk-owned status remain fixed.
	var moveProposal struct {
		ID           string `json:"id"`
		BaseRevision int64  `json:"baseRevision"`
		State        string `json:"state"`
	}
	sourceCall(t, server, http.MethodPost, "/api/v1/calendar/move-proposals", owner, map[string]any{
		"allocation_id": accepted.AllocationID, "expected_revision": accepted.AllocationRevision,
		"target_local_date": now.AddDate(0, 0, 3).Format(time.DateOnly), "start_minutes": 660,
	}, http.StatusOK, &moveProposal)
	require.Equal(t, "feasible", moveProposal.State)
	sourceCall(t, server, http.MethodPost, "/api/v1/calendar/move-proposals/"+moveProposal.ID+"/apply", owner,
		map[string]any{"expected_schedule_revision": moveProposal.BaseRevision, "idempotency_key": "move-content-42"},
		http.StatusOK, nil)
	var undone struct {
		Restored bool `json:"restored"`
	}
	sourceCall(t, server, http.MethodPost, "/api/v1/calendar/move-proposals/"+moveProposal.ID+"/undo", owner,
		map[string]any{"idempotency_key": "undo-content-42"}, http.StatusOK, &undone)
	require.True(t, undone.Restored)
	allocations, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, owner))
	require.NoError(t, err)
	require.Len(t, allocations.Msg.GetAllocations(), 1)
	require.Equal(t, accepted.AllocationID, allocations.Msg.GetAllocations()[0].GetId())
	require.Equal(t, accepted.WorkItemID, allocations.Msg.GetAllocations()[0].GetWorkItemId())

	completed := item
	completed.Revision, completed.SourceRevisionID, completed.Status = 2, "draft-rev-completed", "completed"
	sourceCall(t, server, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "content-source-completion", "intent": completed}, http.StatusBadRequest, nil)
	sourceCall(t, server, http.MethodGet, intentPath+"?source=content-desk", owner, nil, http.StatusOK, &replay)
	require.Equal(t, "open", replay.Intent.OwnerStatus, "Planner does not mirror or own Content Desk completion")
	require.EqualValues(t, item.Revision, replay.Intent.Source.SourceItemRevision)
	require.Equal(t, accepted.AllocationID, replay.AllocationID)

	// A newer source item revision is not collapsed into draft revision ID and
	// cannot move or erase the accepted allocation. Older delivery is ignored.
	newer := item
	newer.Revision, newer.SourceRevisionID = 2, "draft-rev-b"
	newer.ObservedAt = now.Add(time.Minute)
	sourceCall(t, server, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "content-observation-2", "intent": newer}, http.StatusOK, &replay)
	require.Equal(t, "needs_review", replay.State)
	require.Equal(t, accepted.AllocationID, replay.AllocationID)
	require.Equal(t, accepted.WorkItemID, replay.WorkItemID)
	require.EqualValues(t, 1, replay.AppliedSequence)
	require.EqualValues(t, 2, replay.Intent.Source.SourceItemRevision)
	require.Equal(t, "draft-rev-b", replay.Intent.Source.SourceRevision)
	older := item
	sourceCall(t, server, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "content-observation-late", "intent": older}, http.StatusOK, &replay)
	require.EqualValues(t, 2, replay.Intent.Source.SourceItemRevision)
	require.Equal(t, accepted.AllocationID, replay.AllocationID)

	withdrawn := newer
	withdrawn.Revision, withdrawn.SourceRevisionID, withdrawn.Status, withdrawn.Tombstone = 3, "draft-rev-c", "withdrawn", true
	sourceCall(t, server, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "content-withdraw-3", "intent": withdrawn}, http.StatusOK, &replay)
	require.Equal(t, "needs_review", replay.State)
	require.True(t, replay.Intent.Removed)
	require.Empty(t, replay.Intent.Outcome, "Planner does not claim source completion")
	require.Equal(t, accepted.AllocationID, replay.AllocationID)
	require.Equal(t, accepted.WorkItemID, replay.WorkItemID)
	release := sourceintake.Release{CommandKey: "release-content-42", AllocationRevision: replay.AllocationRevision}
	replay = sourceintake.Entry{}
	sourceCall(t, server, http.MethodPost, intentPath+"/release", owner, release, http.StatusOK, &replay)
	require.Equal(t, "withdrawn", replay.State)
	require.Empty(t, replay.AllocationID)
	require.Empty(t, replay.Intent.Outcome)
}

func sourceCall(t *testing.T, server *httptest.Server, method, path, token string, input any, wantStatus int, target any) []byte {
	t.Helper()
	var raw []byte
	if input != nil {
		var err error
		raw, err = json.Marshal(input)
		require.NoError(t, err)
	}
	resp, body := portabilityRequest(t, server, method, path, token, raw, "")
	require.Equal(t, wantStatus, resp.StatusCode, string(body))
	if target != nil {
		require.NoError(t, json.Unmarshal(body, target), string(body))
	}
	return body
}
