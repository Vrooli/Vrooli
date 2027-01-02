package main

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	commitmentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"
	commitmentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	goalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals"
	goalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals/goals_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/proto"

	portabilityH "personal-planner/handlers/portability"
	workH "personal-planner/handlers/work"
	"personal-planner/internal/portability"
	"personal-planner/internal/workspaceaccess"
)

// [REQ:PLAN-P1-010]
func TestPrivateWorkspacePortabilityRoundTrip(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	expires := time.Now().Add(time.Hour)
	source := workspaceJWT(t, key, "portability-source", testAudience, expires)
	target := workspaceJWT(t, key, "portability-target", testAudience, expires)
	third := workspaceJWT(t, key, "portability-third", testAudience, expires)
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	commitments := commitmentsconnect.NewCommitmentsServiceClient(server.Client(), server.URL)
	focus := focusconnect.NewFocusServiceClient(server.Client(), server.URL)
	goals := goalsconnect.NewGoalsServiceClient(server.Client(), server.URL)
	workspace := workspaceconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	ctx := t.Context()
	const date = "2031-03-12"

	_, err := workspace.GetProfile(ctx, workspaceRequest(&workspacev1.GetProfileRequest{}, source))
	require.NoError(t, err)
	// The Settings page reads the destination profile before previewing.
	_, err = workspace.GetProfile(ctx, workspaceRequest(&workspacev1.GetProfileRequest{}, target))
	require.NoError(t, err)
	_, err = workspace.UpdateProfile(ctx, workspaceRequest(&workspacev1.UpdateProfileRequest{Timezone: "America/New_York", WeekStart: "sunday", DailyCapacityMinutes: 480, ReserveMinutes: 60, FocusSessionMinutes: 30, ExpectedRevision: 1}, source))
	require.NoError(t, err)
	created, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Portable work", RemainingMinutes: 60, IdempotencyKey: "synthetic-private-command-key"}, source))
	require.NoError(t, err)
	workID := created.Msg.GetWorkItem().GetId()
	estimate, estimateBody := portabilityRequest(t, server, http.MethodPut, "/api/v1/work/"+workID+"/estimate", source,
		[]byte(`{"remaining_minutes":4294967399}`), "")
	require.Equal(t, http.StatusBadRequest, estimate.StatusCode, string(estimateBody))
	unchanged, err := work.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: workID}, source))
	require.NoError(t, err)
	require.EqualValues(t, 60, unchanged.Msg.GetWorkItem().GetRemainingMinutes())
	policy := &workv1.SessionPolicy{AllowSplit: true, MinimumMinutes: 25, PreferredMinutes: 45, SetupMinutes: 5}
	_, err = work.SetWorkSessionPolicy(ctx, workspaceRequest(&workv1.SetWorkSessionPolicyRequest{
		WorkItemId: workID, ExpectedRevision: proto.Int64(0), Change: &workv1.SetWorkSessionPolicyRequest_Policy{Policy: policy},
	}, source))
	require.NoError(t, err)
	archived, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Portable previously archived task", RemainingMinutes: 5}, source))
	require.NoError(t, err)
	archiveID := archived.Msg.GetWorkItem().GetId()
	archiveStatus, _ := lifecycleRequest(t, server, http.MethodPost, "/api/v1/work/"+archiveID+"/archive", source, "", "")
	require.Equal(t, http.StatusOK, archiveStatus)
	allocated, err := calendar.CreateAllocation(ctx, workspaceRequest(&calv1.CreateAllocationRequest{WorkItemId: workID, LocalDate: date, StartMinutes: 540, DurationMinutes: 25, IdempotencyKey: "allocate"}, source))
	require.NoError(t, err)
	_, err = calendar.ChangeAllocation(ctx, workspaceRequest(&calv1.ChangeAllocationRequest{
		AllocationId: allocated.Msg.Allocation.Id, ExpectedRevision: allocated.Msg.Allocation.Revision, IdempotencyKey: "portable-lock-key",
		Change: &calv1.ChangeAllocationRequest_SetLock{SetLock: &calv1.SetAllocationLock{Locked: true}},
	}, source))
	require.NoError(t, err)
	goal, err := goals.CreateGoal(ctx, workspaceRequest(&goalsv1.CreateGoalRequest{Title: "Portable goal", ProgressMethod: "manual", TargetBasisPoints: 9000}, source))
	require.NoError(t, err)
	event, err := calendar.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{IdempotencyKey: "event", Event: &calv1.CalendarEvent{
		Title: "Private, event; title", Notes: "private calendar notes", Availability: "busy", Timezone: "America/New_York",
		AllDay: true, StartDate: "2031-03-13", EndDateExclusive: "2031-03-14",
	}}, source))
	require.NoError(t, err)
	routine, err := calendar.CreateRoutine(ctx, workspaceRequest(&calv1.CreateRoutineRequest{Title: "Recurring work", Kind: "fixed", Timezone: "America/New_York", StartDate: "2031-03-01", Weekdays: []int32{3}, StartMinute: 1200, DurationMinutes: 15}, source))
	require.NoError(t, err)
	promise, err := commitments.CreateCommitment(ctx, workspaceRequest(&commitmentsv1.CreateCommitmentRequest{Result: "A revised promise", PromisedBoundary: "2031-03-13", Timezone: "America/New_York", State: "active"}, source))
	require.NoError(t, err)
	_, err = commitments.ReviseCommitment(ctx, workspaceRequest(&commitmentsv1.ReviseCommitmentRequest{Id: promise.Msg.GetCommitment().GetId(), PromisedBoundary: "2031-03-14", Reason: "A documented revision", ExpectedRevision: 1}, source))
	require.NoError(t, err)
	actual, err := focus.RecordManualActual(ctx, workspaceRequest(&focusv1.RecordManualActualRequest{Title: "=11+1", LocalDate: date, WorkItemId: workID, ReportedMinutes: 18}, source))
	require.NoError(t, err)
	_, err = focus.CorrectActual(ctx, workspaceRequest(&focusv1.CorrectActualRequest{Id: actual.Msg.GetActual().GetId(), ReportedMinutes: 21, ExpectedRevision: 1}, source))
	require.NoError(t, err)
	live, err := focus.StartFocus(ctx, workspaceRequest(&focusv1.StartFocusRequest{Title: "Interrupted focus", WorkItemId: workID, Mode: "timed", WorkSeconds: 120, IdempotencyKey: "private-focus-retry"}, source))
	require.NoError(t, err)
	paused, err := focus.PauseFocus(ctx, workspaceRequest(&focusv1.TransitionFocusRequest{SessionId: live.Msg.Session.Id, ExpectedRevision: live.Msg.Session.Revision, PauseReason: "interrupted", IdempotencyKey: "private-pause-retry"}, source))
	require.NoError(t, err)
	_, err = focus.ResumeFocus(ctx, workspaceRequest(&focusv1.TransitionFocusRequest{SessionId: live.Msg.Session.Id, ExpectedRevision: paused.Msg.Session.Revision, IdempotencyKey: "private-resume-retry"}, source))
	require.NoError(t, err)
	sourceKey := workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", "portability-source")
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "workspaces", sourceKey+".db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	// Seed the authority canaries only in the disposable source partition.
	_, err = db.ExecContext(ctx, `INSERT INTO provider_connections(id,provider,display_name,source_kind,status) VALUES ('fixture-connection','fixture','private-provider','fixture','active');
		INSERT INTO provider_calendar_sync VALUES('fixture-connection','calendar','scope','synthetic-private-provider-token','2031-03-01','2031-04-01');
		CREATE TABLE fixture_share_grants(token TEXT);
		INSERT INTO fixture_share_grants VALUES('synthetic-private-grant-token');`)
	require.NoError(t, err)

	anon, _ := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, "", nil, "")
	require.Equal(t, http.StatusUnauthorized, anon.StatusCode)
	resp, backup := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, source, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(backup))
	require.Equal(t, "private, no-store", resp.Header.Get("Cache-Control"))
	require.NotContains(t, string(backup), "synthetic-private-")
	require.NotContains(t, string(backup), "portability-source")
	require.NotContains(t, string(backup), "fixture-connection")
	require.Contains(t, string(backup), "needs_review")
	require.NotContains(t, string(backup), "private-focus-retry")
	require.NotContains(t, string(backup), "private-pause-retry")
	var focusBundle struct {
		Collections map[string][]map[string]any `json:"collections"`
	}
	require.NoError(t, json.Unmarshal(backup, &focusBundle))
	require.Len(t, focusBundle.Collections["focus_session_timers"], 1)
	require.Nil(t, focusBundle.Collections["focus_session_timers"][0]["phase_started_at"])
	require.Equal(t, float64(120), focusBundle.Collections["focus_session_timers"][0]["work_seconds"])
	require.Len(t, focusBundle.Collections["focus_session_segments"], 1)
	require.NotNil(t, focusBundle.Collections["focus_session_segments"][0]["ended_at"])
	require.Contains(t, string(backup), "A documented revision")
	policyRows := focusBundle.Collections["work_session_policies"]
	require.Len(t, policyRows, 1)
	policyRows[0]["maximum_minutes"] = 30
	var invalidSnapshot map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(backup, &invalidSnapshot))
	invalidSnapshot["collections"], err = json.Marshal(focusBundle.Collections)
	require.NoError(t, err)
	invalidBackup, err := json.Marshal(invalidSnapshot)
	require.NoError(t, err)
	invalid, rejected := portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, target, invalidBackup, "")
	require.Equal(t, http.StatusBadRequest, invalid.StatusCode, string(rejected))
	require.Contains(t, string(rejected), "work_session_policies")

	resp, other := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, third, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NotContains(t, string(other), "Portable work")
	resp, previewBytes := portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, target, backup, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(previewBytes))
	var preview portability.Preview
	require.NoError(t, json.Unmarshal(previewBytes, &preview))
	require.True(t, preview.CanRestore)
	require.Equal(t, 1, preview.FocusNeedsReview)
	require.Equal(t, 2, preview.Counts["commitment_revisions"])
	require.Equal(t, 1, preview.Counts["routines"])
	require.Equal(t, 1, preview.Counts["work_item_archives"])
	require.Equal(t, 1, preview.Counts["work_session_policies"])
	require.Equal(t, 1, preview.Counts["calendar_allocation_locks"])
	items, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, target))
	require.NoError(t, err)
	require.Empty(t, items.Msg.GetWorkItems(), "preview must not persist rows")

	resp, body := portabilityRequest(t, server, http.MethodPost, portabilityH.RestorePath, target, append([]byte(" "), backup...), preview.Digest)
	require.Equal(t, http.StatusConflict, resp.StatusCode, string(body))
	resp, body = portabilityRequest(t, server, http.MethodPost, portabilityH.RestorePath, target, backup, preview.Digest)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	resp, body = portabilityRequest(t, server, http.MethodPost, portabilityH.RestorePath, target, backup, preview.Digest)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	require.Contains(t, string(body), `"already_restored":true`)
	resp, body = portabilityRequest(t, server, http.MethodPost, portabilityH.RestorePath, source, backup, preview.Digest)
	require.Equal(t, http.StatusConflict, resp.StatusCode, string(body))

	gotWork, err := work.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: workID}, target))
	require.NoError(t, err)
	require.Equal(t, "Portable work", gotWork.Msg.GetWorkItem().GetTitle())
	restoredPolicy, err := work.GetWorkSessionPolicy(ctx, workspaceRequest(&workv1.GetWorkSessionPolicyRequest{WorkItemId: workID}, target))
	require.NoError(t, err)
	require.EqualValues(t, 1, restoredPolicy.Msg.Revision)
	require.True(t, proto.Equal(policy, restoredPolicy.Msg.Policy))
	restoredDay, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: date}, target))
	require.NoError(t, err)
	require.Len(t, restoredDay.Msg.Allocations, 1)
	require.True(t, restoredDay.Msg.Allocations[0].Locked)
	require.Equal(t, allocated.Msg.Allocation.Id, restoredDay.Msg.Allocations[0].Id)
	archiveStatus, archiveBody := lifecycleRequest(t, server, http.MethodGet, workH.LifecycleListPath+"?scope=archived", target, "", "")
	require.Equal(t, http.StatusOK, archiveStatus)
	require.Contains(t, string(archiveBody), archiveID)
	gotEvent, err := calendar.GetEvent(ctx, workspaceRequest(&calv1.GetEventRequest{EventId: event.Msg.GetEvent().GetId()}, target))
	require.NoError(t, err)
	require.Equal(t, "2031-03-14", gotEvent.Msg.GetEvent().GetEndDateExclusive())
	gotGoals, err := goals.ListGoals(ctx, workspaceRequest(&goalsv1.ListGoalsRequest{}, target))
	require.NoError(t, err)
	require.Len(t, gotGoals.Msg.GetGoals(), 1)
	require.Equal(t, goal.Msg.GetGoal().GetId(), gotGoals.Msg.GetGoals()[0].GetId())
	gotRoutines, err := calendar.ListRoutines(ctx, workspaceRequest(&calv1.ListRoutinesRequest{}, target))
	require.NoError(t, err)
	require.Len(t, gotRoutines.Msg.GetRoutines(), 1)
	require.Equal(t, routine.Msg.GetRoutine().GetId(), gotRoutines.Msg.GetRoutines()[0].GetId())
	gotActuals, err := focus.ListActualCorrections(ctx, workspaceRequest(&focusv1.ListActualCorrectionsRequest{ActualId: actual.Msg.GetActual().GetId()}, target))
	require.NoError(t, err)
	require.Len(t, gotActuals.Msg.GetCorrections(), 1)
	require.EqualValues(t, 21, gotActuals.Msg.GetCorrections()[0].GetNewMinutes())
	current, err := focus.GetCurrentSession(ctx, workspaceRequest(&focusv1.GetCurrentSessionRequest{}, target))
	require.NoError(t, err)
	require.False(t, current.Msg.GetHasSession())
	waiting, err := focus.ListActuals(ctx, workspaceRequest(&focusv1.ListActualsRequest{}, target))
	require.NoError(t, err)
	require.Len(t, waiting.Msg.UnconfirmedSessions, 1)
	require.Equal(t, live.Msg.GetSession().GetId(), waiting.Msg.UnconfirmedSessions[0].Id)
	require.True(t, waiting.Msg.UnconfirmedSessions[0].NeedsActualReview)
	stillRunning, err := focus.GetCurrentSession(ctx, workspaceRequest(&focusv1.GetCurrentSessionRequest{}, source))
	require.NoError(t, err)
	require.Equal(t, live.Msg.GetSession().GetId(), stillRunning.Msg.GetSession().GetId())

	resp, body = portabilityRequest(t, server, http.MethodGet, portabilityH.ActualsPath, target, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	csvRows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	require.NoError(t, err)
	require.Len(t, csvRows, 2)
	require.Equal(t, "'=11+1", csvRows[1][4])
	require.Equal(t, "1260", csvRows[1][5])
	require.Equal(t, "60", csvRows[1][7])

	icsPath := portabilityH.CalendarPath + "?from=2031-03-12&through=2031-03-13&include_sessions=true"
	resp, body = portabilityRequest(t, server, http.MethodGet, icsPath, target, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	require.Contains(t, string(body), "DTSTART:20310312T130000Z\r\n")
	require.Contains(t, string(body), "DTEND;VALUE=DATE:20310314\r\n")
	require.NotContains(t, string(body), "private calendar notes")
	require.NotContains(t, string(body), "Private, event")
	resp, body = portabilityRequest(t, server, http.MethodGet, icsPath+"&include_titles=true", target, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	require.Contains(t, string(body), "SUMMARY:Private\\, event\\; title\r\n")

	// Duplicate otherwise valid records trigger an actual SQL constraint
	// during preview. The surrounding transaction must discard all rows.
	var withDuplicate map[string]any
	require.NoError(t, json.Unmarshal(backup, &withDuplicate))
	contents := withDuplicate["collections"].(map[string]any)
	tasks := contents["work_items"].([]any)
	first := tasks[0].(map[string]any)
	for _, field := range []string{"remaining_minutes", "original_estimate_minutes"} {
		previous := first[field]
		first[field] = int64(4294967399)
		oversized, err := json.Marshal(withDuplicate)
		require.NoError(t, err)
		response, body := portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, third, oversized, "")
		require.Equal(t, http.StatusBadRequest, response.StatusCode, string(body))
		require.Contains(t, string(body), "work_items record 1")
		first[field] = previous
	}
	contents["work_items"] = append(tasks, tasks[0])
	bad, err := json.Marshal(withDuplicate)
	require.NoError(t, err)
	resp, body = portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, third, bad, "")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode, string(body))
	require.Contains(t, string(body), "work_items record 3")
	contents["work_items"] = tasks
	contents["fixture_share_grants"] = []any{map[string]any{"token": "planted"}}
	bad, err = json.Marshal(withDuplicate)
	require.NoError(t, err)
	resp, body = portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, third, bad, "")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode, string(body))
	require.Contains(t, string(body), "unsupported collections")
	delete(contents, "fixture_share_grants")
	contents["focus_sessions"].([]any)[0].(map[string]any)["state"] = "running"
	bad, err = json.Marshal(withDuplicate)
	require.NoError(t, err)
	resp, body = portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, third, bad, "")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode, string(body))
	require.Contains(t, string(body), "focus_sessions record 1")
	thirdItems, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, third))
	require.NoError(t, err)
	require.Empty(t, thirdItems.Msg.GetWorkItems())
}

func portabilityRequest(t *testing.T, server *httptest.Server, method, path, token string, raw []byte, digest string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, bytes.NewReader(raw))
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if strings.HasPrefix(method, "POST") {
		req.Header.Set("Content-Type", "application/json")
	}
	if digest != "" {
		req.Header.Set(portabilityH.DigestHeader, digest)
	}
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, body
}
