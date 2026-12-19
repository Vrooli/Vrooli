package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"

	portabilityH "personal-planner/handlers/portability"
	workH "personal-planner/handlers/work"
	"personal-planner/internal/work"
)

// [REQ:PLAN-P1-010]
func TestPrivateWorkspaceTaskLifecycle(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	expires := time.Now().Add(time.Hour)
	alice := workspaceJWT(t, key, "lifecycle-alice", testAudience, expires)
	bob := workspaceJWT(t, key, "lifecycle-bob", testAudience, expires)
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	focus := focusconnect.NewFocusServiceClient(server.Client(), server.URL)

	draft := &workv1.CreateWorkItemRequest{Title: "Lifecycle synthetic task", Description: "Unique synthetic erasure canary", RemainingMinutes: 60, IdempotencyKey: "lifecycle-original-create"}
	created, err := tasks.CreateWorkItem(ctx, workspaceRequest(draft, alice))
	require.NoError(t, err)
	id := created.Msg.GetWorkItem().GetId()
	other, err := tasks.CreateWorkItem(ctx, workspaceRequest(draft, bob))
	require.NoError(t, err)
	const date = "2031-03-12"
	allocation, err := calendar.CreateAllocation(ctx, workspaceRequest(&calv1.CreateAllocationRequest{WorkItemId: id, LocalDate: date, StartMinutes: 540, DurationMinutes: 25, IdempotencyKey: "to-be-erased-allocation"}, alice))
	require.NoError(t, err)
	createdActual, err := focus.RecordManualActual(ctx, workspaceRequest(&focusv1.RecordManualActualRequest{WorkItemId: id, Title: "Unique synthetic actual", LocalDate: date, ReportedMinutes: 18}, alice))
	require.NoError(t, err)
	_, err = focus.CorrectActual(ctx, workspaceRequest(&focusv1.CorrectActualRequest{Id: createdActual.Msg.GetActual().GetId(), ExpectedRevision: 1, ReportedMinutes: 20}, alice))
	require.NoError(t, err)
	session, err := focus.StartFocus(ctx, workspaceRequest(&focusv1.StartFocusRequest{WorkItemId: id, Title: "Unique synthetic focus", Mode: "timed"}, alice))
	require.NoError(t, err)
	rootPath := "/api/v1/work/" + id
	status, body := lifecycleRequest(t, server, http.MethodPost, rootPath+"/archive", alice, "", "")
	require.Equal(t, http.StatusConflict, status, string(body))
	_, err = focus.EndFocus(ctx, workspaceRequest(&focusv1.EndFocusRequest{SessionId: session.Msg.GetSession().GetId(), ExpectedRevision: 1, ReportedRemainingMinutes: 60}, alice))
	require.NoError(t, err)
	status, _ = lifecycleRequest(t, server, http.MethodPost, rootPath+"/archive", "", "", "")
	require.Equal(t, http.StatusUnauthorized, status)
	status, _ = lifecycleRequest(t, server, http.MethodPost, rootPath+"/archive", bob, "", "")
	require.Equal(t, http.StatusNotFound, status)
	status, body = lifecycleRequest(t, server, http.MethodPost, rootPath+"/archive", alice, "", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var archive work.LifecycleTask
	require.NoError(t, json.Unmarshal(body, &archive))
	require.NotEmpty(t, archive.ArchiveRevision)
	status, body = lifecycleRequest(t, server, http.MethodGet, workH.LifecycleListPath+"?scope=archived", alice, "", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), id)

	listed, err := tasks.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, alice))
	require.NoError(t, err)
	require.Empty(t, listed.Msg.GetWorkItems())
	allocations, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, alice))
	require.NoError(t, err)
	require.Empty(t, allocations.Msg.GetAllocations())
	require.Equal(t, 1, lifecycleActualCount(t, focus, alice, date, id), "the archive preserves linked learning evidence")

	occupant, err := tasks.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Independent conflict task", RemainingMinutes: 30}, alice))
	require.NoError(t, err)
	occupied, err := calendar.CreateAllocation(ctx, workspaceRequest(&calv1.CreateAllocationRequest{WorkItemId: occupant.Msg.GetWorkItem().GetId(), LocalDate: date, StartMinutes: 540, DurationMinutes: 25, IdempotencyKey: "hold-released-slot"}, alice))
	require.NoError(t, err)
	status, body = lifecycleRequest(t, server, http.MethodPost, rootPath+"/archive/undo", alice, workH.ArchiveRevisionHeader, archive.ArchiveRevision)
	require.Equal(t, http.StatusConflict, status, string(body))
	require.Contains(t, string(body), "released time slot")
	_, err = calendar.ChangeAllocation(ctx, workspaceRequest(&calv1.ChangeAllocationRequest{
		AllocationId: occupied.Msg.GetAllocation().GetId(), ExpectedRevision: 1, IdempotencyKey: "release-conflicting-slot",
		Change: &calv1.ChangeAllocationRequest_Cancel{Cancel: &calv1.CancelAllocation{}},
	}, alice))
	require.NoError(t, err)
	status, body = lifecycleRequest(t, server, http.MethodPost, rootPath+"/archive/undo", alice, workH.ArchiveRevisionHeader, archive.ArchiveRevision)
	require.Equal(t, http.StatusNoContent, status, string(body))
	allocations, err = calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, alice))
	require.NoError(t, err)
	require.Len(t, allocations.Msg.GetAllocations(), 1)
	require.Equal(t, allocation.Msg.GetAllocation().GetId(), allocations.Msg.GetAllocations()[0].GetId())

	status, _ = lifecycleRequest(t, server, http.MethodPost, rootPath+"/archive", alice, "", "")
	require.Equal(t, http.StatusOK, status)
	status, body = lifecycleRequest(t, server, http.MethodGet, rootPath+"/deletion-preview", alice, "", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var preview work.DeletionPreview
	require.NoError(t, json.Unmarshal(body, &preview))
	require.Equal(t, 1, preview.Allocations)
	require.Equal(t, 1, preview.Actuals)
	require.Equal(t, 1, preview.FocusSessions)
	status, _ = lifecycleRequest(t, server, http.MethodDelete, rootPath+"/permanent", alice, workH.DeletionDigestHeader, strings.Repeat("a", 64))
	require.Equal(t, http.StatusConflict, status)
	status, _ = lifecycleRequest(t, server, http.MethodDelete, rootPath+"/permanent", bob, workH.DeletionDigestHeader, preview.Digest)
	require.Equal(t, http.StatusNotFound, status)
	status, body = lifecycleRequest(t, server, http.MethodDelete, rootPath+"/permanent", alice, workH.DeletionDigestHeader, preview.Digest)
	require.Equal(t, http.StatusNoContent, status, string(body))
	status, body = lifecycleRequest(t, server, http.MethodDelete, rootPath+"/permanent", alice, workH.DeletionDigestHeader, preview.Digest)
	require.Equal(t, http.StatusNoContent, status, string(body))
	_, err = tasks.CreateWorkItem(ctx, workspaceRequest(draft, alice))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	_, err = tasks.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: id}, alice))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	theirs, err := tasks.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: other.Msg.GetWorkItem().GetId()}, bob))
	require.NoError(t, err)
	require.Equal(t, draft.Title, theirs.Msg.GetWorkItem().GetTitle())
	require.Zero(t, lifecycleActualCount(t, focus, alice, date, id), "permanent deletion erases the linked actuals")
	status, body = lifecycleRequest(t, server, http.MethodGet, portabilityH.ExportPath, alice, "", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), id)
	require.NotContains(t, string(body), "Unique synthetic")
	require.Contains(t, string(body), "Independent conflict task")
}

// lifecycleActualCount counts the recorded actuals linked to one work item
// on a day. The work in this test is never finished, so it has no estimate
// ratio; its learning evidence is the actual itself.
func lifecycleActualCount(t *testing.T, focus focusconnect.FocusServiceClient, token, date, workID string) int {
	t.Helper()
	listed, err := focus.ListActuals(t.Context(), workspaceRequest(&focusv1.ListActualsRequest{LocalDate: date}, token))
	require.NoError(t, err)
	count := 0
	for _, actual := range listed.Msg.GetActuals() {
		if actual.GetWorkItemId() == workID {
			count++
		}
	}
	return count
}

func lifecycleRequest(t *testing.T, server *httptest.Server, method, path, token, header, value string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, bytes.NewReader(nil))
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if header != "" {
		req.Header.Set(header, value)
	}
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, body
}
