package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	cv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"
	cc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
	fv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	fc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	sv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	sc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing/sharing_v1connect"
	wv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	wc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/encoding/protojson"

	portabilityH "personal-planner/handlers/portability"
	"personal-planner/internal/workspaceaccess"
)

// [REQ:PLAN-P1-009]
func TestSharingHTTPRecipientT24(t *testing.T) {
	const publicResult = "Deliver the public prototype"
	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	promised := now.AddDate(0, 0, 20).Format("2006-01-02")
	expiry := now.Add(time.Hour)
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "share-owner-fixture", testAudience, expiry)
	viewer := workspaceJWT(t, key, "share-viewer-fixture", testAudience, expiry)
	incorrect := workspaceJWT(t, key, "share-other-fixture", testAudience, expiry)
	ownerCode := shareFixtureRecipientCode("share-owner-fixture")
	viewerCode := shareFixtureRecipientCode("share-viewer-fixture")
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()

	commitments := cc.NewCommitmentsServiceClient(server.Client(), server.URL)
	work := wc.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	focus := fc.NewFocusServiceClient(server.Client(), server.URL)
	shares := sc.NewSharingServiceClient(server.Client(), server.URL)
	sharedViewer := sc.NewSharedViewerServiceClient(server.Client(), server.URL)

	private, err := commitments.CreateCommitment(ctx, workspaceRequest(&cv.CreateCommitmentRequest{
		Result: "Private source title", DefinitionOfDone: "Private completion criteria",
		Beneficiary: "Private beneficiary", ScopeExclusions: "Private scope",
		PromisedBoundary: promised, Timezone: "UTC", State: "active",
	}, owner))
	require.NoError(t, err)
	privateID := private.Msg.Commitment.Id
	task, err := work.CreateWorkItem(ctx, workspaceRequest(&wv.CreateWorkItemRequest{
		Title: "Private task title", RemainingMinutes: 20, IdempotencyKey: "fixture-share-task",
	}, owner))
	require.NoError(t, err)
	event, err := calendar.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{
		IdempotencyKey: "fixture-share-delay", Event: &calv1.CalendarEvent{
			Title: "Private delay title", Notes: "Private delay notes", Availability: "busy", Timezone: "UTC",
			AllDay: true, StartDate: today, EndDateExclusive: now.AddDate(0, 0, 1).Format("2006-01-02"),
		},
	}, owner))
	require.NoError(t, err)
	actual, err := focus.RecordManualActual(ctx, workspaceRequest(&fv.RecordManualActualRequest{
		Title: "Private actual", LocalDate: today, WorkItemId: task.Msg.WorkItem.Id, ReportedMinutes: 10,
	}, owner))
	require.NoError(t, err)

	draft := &sv.ShareDraft{
		RecipientCode: viewerCode, ExpiresAtUnixSeconds: expiry.Unix(),
		Fields:  []sv.SharedField{sv.SharedField_SHARED_FIELD_RESULT, sv.SharedField_SHARED_FIELD_PROMISED_BOUNDARY, sv.SharedField_SHARED_FIELD_FORECAST},
		Records: []*sv.ShareSelection{{CommitmentId: privateID, PublicResult: publicResult, PublicNote: "Ignored unselected text"}},
	}
	_, err = shares.CreateGrant(ctx, workspaceRequest(&sv.CreateGrantRequest{Draft: draft}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	firstPreview, err := shares.PreviewProjection(ctx, workspaceRequest(&sv.PreviewProjectionRequest{Draft: draft}, owner))
	require.NoError(t, err)
	revised := now.AddDate(0, 0, 21).Format("2006-01-02")
	_, err = commitments.ReviseCommitment(ctx, workspaceRequest(&cv.ReviseCommitmentRequest{
		Id: privateID, ExpectedRevision: 1, PromisedBoundary: revised, Reason: "Private revision reason",
	}, owner))
	require.NoError(t, err)
	_, err = shares.CreateGrant(ctx, workspaceRequest(&sv.CreateGrantRequest{Draft: draft, PreviewDigest: firstPreview.Msg.PreviewDigest}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%v", err)
	preview, err := shares.PreviewProjection(ctx, workspaceRequest(&sv.PreviewProjectionRequest{Draft: draft}, owner))
	require.NoError(t, err)
	record := preview.Msg.Projection.Commitments[0]
	require.Equal(t, publicResult, record.GetResult())
	require.Equal(t, revised, record.GetPromisedBoundary().GetValue())
	require.Greater(t, record.GetForecastDate(), today, "the recipient forecast must account for the owner's private busy event")
	createRequest := &sv.CreateGrantRequest{Draft: draft, PreviewDigest: preview.Msg.PreviewDigest}
	created, err := shares.CreateGrant(ctx, workspaceRequest(createRequest, owner))
	require.NoError(t, err)
	grantID := created.Msg.Grant.GetGrantId()
	replayed, err := shares.CreateGrant(ctx, workspaceRequest(createRequest, owner))
	require.NoError(t, err)
	require.Equal(t, grantID, replayed.Msg.Grant.GetGrantId())
	require.Empty(t, replayed.Msg.Grant.GetDraft().GetRecords()[0].GetPublicNote())
	issued, err := shares.ListOwnerGrants(ctx, workspaceRequest(&sv.ListOwnerGrantsRequest{}, viewer))
	require.NoError(t, err)
	require.Empty(t, issued.Msg.Grants)
	_, err = shares.RevokeGrant(ctx, workspaceRequest(&sv.RevokeGrantRequest{GrantId: grantID}, viewer))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	createdAfterGrant, err := commitments.CreateCommitment(ctx, workspaceRequest(&cv.CreateCommitmentRequest{
		Result: "Private later commitment", PromisedBoundary: promised, State: "active",
	}, owner))
	require.NoError(t, err)
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "workspaces", ownerCode+".db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.ExecContext(ctx, `UPDATE commitments SET result=? WHERE id=?`, "Private renamed source", privateID)
	require.NoError(t, err)

	viewURL := server.URL + sc.SharedViewerServiceViewGrantedRecordsProcedure
	valid := fmt.Sprintf(`{"ownerCode":%q,"grantId":%q}`, ownerCode, grantID)
	resp, payload := sharingHTTP(t, server.Client(), viewURL, viewer, valid, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, payload)
	require.Equal(t, "private, no-store", resp.Header.Get("Cache-Control"))
	require.Equal(t, "no-referrer", resp.Header.Get("Referrer-Policy"))
	var viewed struct {
		Projection json.RawMessage `json:"projection"`
		Cursor     string          `json:"cursor"`
	}
	require.NoError(t, json.Unmarshal([]byte(payload), &viewed))
	require.NotEmpty(t, viewed.Cursor)
	require.JSONEq(t, fmt.Sprintf(`{"commitments":[{"result":%q,"promisedBoundary":{"value":%q,"timezone":"UTC"},"forecastDate":%q}]}`, publicResult, revised, record.GetForecastDate()), string(viewed.Projection))
	require.NotContains(t, payload, privateID)
	require.NotContains(t, payload, "Private")

	var snapshots int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM forecast_snapshots`).Scan(&snapshots))
	require.Zero(t, snapshots, "viewer requests and previews must not write to owner forecasts")

	missingCode := strings.Repeat("a", 64)
	deniedBodies := []struct{ token, input string }{
		{incorrect, valid},
		{owner, valid},
		{viewer, fmt.Sprintf(`{"ownerCode":%q,"grantId":%q}`, missingCode, grantID)},
		{viewer, fmt.Sprintf(`{"ownerCode":%q,"grantId":%q}`, ownerCode, uuid.NewString())},
	}
	var unavailable string
	for _, input := range deniedBodies {
		resp, body := sharingHTTP(t, server.Client(), viewURL, input.token, input.input, "")
		require.Equal(t, http.StatusNotFound, resp.StatusCode, body)
		if unavailable == "" {
			unavailable = body
		}
		require.Equal(t, unavailable, body)
	}
	_, err = os.Stat(filepath.Join(root, "workspaces", missingCode+".db"))
	require.ErrorIs(t, err, os.ErrNotExist)
	for _, request := range []struct{ token, pin string }{{"", ""}, {viewer, ownerCode}} {
		resp, body := sharingHTTP(t, server.Client(), viewURL, request.token, valid, request.pin)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, body)
		require.NotContains(t, body, "Private")
	}

	for _, path := range []string{
		wc.WorkServiceGetWorkItemProcedure, calconnect.CalendarServiceGetEventProcedure,
		fc.FocusServiceListActualCorrectionsProcedure,
	} {
		var id string
		switch path {
		case wc.WorkServiceGetWorkItemProcedure:
			id = fmt.Sprintf(`{"id":%q}`, task.Msg.WorkItem.Id)
		case calconnect.CalendarServiceGetEventProcedure:
			id = fmt.Sprintf(`{"eventId":%q}`, event.Msg.Event.Id)
		case fc.FocusServiceListActualCorrectionsProcedure:
			id = fmt.Sprintf(`{"actualId":%q}`, actual.Msg.Actual.Id)
		}
		_, body := sharingHTTP(t, server.Client(), server.URL+path, viewer, id, "")
		require.NotContains(t, body, "Private")
	}
	for _, id := range []string{privateID, createdAfterGrant.Msg.Commitment.Id} {
		_, err := commitments.UpdateCommitmentState(ctx, workspaceRequest(&cv.UpdateCommitmentStateRequest{Id: id, ExpectedRevision: 1, State: "fulfilled"}, viewer))
		require.Error(t, err)
	}
	for _, token := range []string{viewer, owner} {
		resp, backup := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath+"?owner="+ownerCode, token, nil, "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		require.NotContains(t, string(backup), grantID)
		require.NotContains(t, string(backup), viewerCode)
		require.NotContains(t, string(backup), publicResult)
		if token == viewer {
			require.NotContains(t, string(backup), "Private")
		}
	}

	revoked, err := shares.RevokeGrant(ctx, workspaceRequest(&sv.RevokeGrantRequest{GrantId: grantID}, owner))
	require.NoError(t, err)
	require.NotNil(t, revoked.Msg.Grant.RevokedAtUnixSeconds)
	require.EqualValues(t, 2, revoked.Msg.Grant.Version)
	replayAfterRevoke, err := shares.CreateGrant(ctx, workspaceRequest(createRequest, owner))
	require.NoError(t, err)
	require.NotNil(t, replayAfterRevoke.Msg.Grant.RevokedAtUnixSeconds)
	_, err = sharedViewer.ViewGrantedRecords(ctx, workspaceRequest(&sv.ViewGrantedRecordsRequest{OwnerCode: ownerCode, GrantId: grantID}, viewer))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	resp, payload = sharingHTTP(t, server.Client(), viewURL, viewer, valid, "")
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	require.Equal(t, unavailable, payload)

	// A deliberate new preview can grant the same field set again. Retrying
	// the previous preview always returns the old, revoked grant.
	freshPreview, err := shares.PreviewProjection(ctx, workspaceRequest(&sv.PreviewProjectionRequest{Draft: draft}, owner))
	require.NoError(t, err)
	reissued, err := shares.CreateGrant(ctx, workspaceRequest(&sv.CreateGrantRequest{Draft: draft, PreviewDigest: freshPreview.Msg.PreviewDigest}, owner))
	require.NoError(t, err)
	require.NotEqual(t, grantID, reissued.Msg.Grant.GetGrantId())
	require.Nil(t, reissued.Msg.Grant.RevokedAtUnixSeconds)

	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		assertSharingCLI(t, cli, server.URL, owner, viewer, incorrect, ownerCode, publicResult, draft)
	}
}

func TestSharingHTTPExpiryAndPersistenceT24(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	expires := time.Now().Add(time.Hour)
	owner := workspaceJWT(t, key, "expiry-owner-fixture", testAudience, expires)
	viewer := workspaceJWT(t, key, "expiry-viewer-fixture", testAudience, expires)
	ownerCode := shareFixtureRecipientCode("expiry-owner-fixture")
	viewerCode := shareFixtureRecipientCode("expiry-viewer-fixture")
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	c := cc.NewCommitmentsServiceClient(server.Client(), server.URL)
	promise, err := c.CreateCommitment(ctx, workspaceRequest(&cv.CreateCommitmentRequest{
		Result: "Only show the deadline", PromisedBoundary: "2036-05-12", Timezone: "UTC", State: "active",
	}, owner))
	require.NoError(t, err)
	shares := sc.NewSharingServiceClient(server.Client(), server.URL)
	draft := &sv.ShareDraft{
		RecipientCode: viewerCode, ExpiresAtUnixSeconds: time.Now().Add(3 * time.Second).Unix(),
		Fields:  []sv.SharedField{sv.SharedField_SHARED_FIELD_PROMISED_BOUNDARY, sv.SharedField_SHARED_FIELD_HISTORY},
		Records: []*sv.ShareSelection{{CommitmentId: promise.Msg.Commitment.Id}},
	}
	preview, err := shares.PreviewProjection(ctx, workspaceRequest(&sv.PreviewProjectionRequest{Draft: draft}, owner))
	require.NoError(t, err)
	created, err := shares.CreateGrant(ctx, workspaceRequest(&sv.CreateGrantRequest{Draft: draft, PreviewDigest: preview.Msg.PreviewDigest}, owner))
	require.NoError(t, err)
	stop()
	next, closeNext := openWorkspaceRuntime(t, root, config)
	t.Cleanup(closeNext)
	viewURL := next.URL + sc.SharedViewerServiceViewGrantedRecordsProcedure
	valid := fmt.Sprintf(`{"ownerCode":%q,"grantId":%q}`, ownerCode, created.Msg.Grant.GrantId)
	resp, payload := sharingHTTP(t, next.Client(), viewURL, viewer, valid, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, payload)
	require.NotContains(t, payload, "Only show the deadline")
	require.NotContains(t, payload, "initial promise")
	require.Contains(t, payload, "history")
	require.Eventually(t, func() bool {
		response, _ := sharingHTTP(t, next.Client(), viewURL, viewer, valid, "")
		return response.StatusCode == http.StatusNotFound
	}, 5*time.Second, 100*time.Millisecond)
}

func shareFixtureRecipientCode(subject string) string {
	return workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", subject)
}

func sharingHTTP(t *testing.T, client *http.Client, url, token, payload, workspace string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewBufferString(payload))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if workspace != "" {
		req.Header.Set(workspaceaccess.WorkspaceHeader, workspace)
	}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, string(data)
}

func assertSharingCLI(t *testing.T, cli, apiURL, owner, recipient, outsider, ownerCode, publicResult string, draft *sv.ShareDraft) {
	t.Helper()
	t.Run("CLIParity", func(t *testing.T) {
		configDir := t.TempDir()
		invoke := func(token string, args ...string) (string, error) {
			cmd := exec.CommandContext(t.Context(), cli, append([]string{"--api-base", apiURL, "sharing"}, args...)...)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + configDir, "PERSONAL_PLANNER_API_TOKEN=" + token}
			body, err := cmd.CombinedOutput()
			return string(body), err
		}
		draftPath := filepath.Join(t.TempDir(), "share.json")
		content, err := protojson.Marshal(draft)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(draftPath, content, 0600))
		body, err := invoke(owner, "preview", "--draft", draftPath)
		require.NoError(t, err, "%s", body)
		require.Contains(t, body, publicResult)
		proof := regexp.MustCompile(`[0-9a-f-]{36}\.[0-9a-f]{64}`).FindString(body)
		require.NotEmpty(t, proof, "%s", body)
		body, err = invoke(owner, "create", "--draft", draftPath, "--preview-digest", proof)
		require.NoError(t, err, "%s", body)
		grantID := regexp.MustCompile(`[0-9a-f-]{36}`).FindString(body)
		require.NotEmpty(t, grantID, "%s", body)
		body, err = invoke(owner, "list")
		require.NoError(t, err, "%s", body)
		require.Contains(t, body, grantID)
		body, err = invoke(recipient, "view", ownerCode, grantID)
		require.NoError(t, err, "%s", body)
		require.Contains(t, body, publicResult)
		require.NotContains(t, body, "Private")
		body, err = invoke(outsider, "view", ownerCode, grantID)
		require.Error(t, err)
		require.NotContains(t, body, publicResult)
		body, err = invoke(owner, "revoke", grantID)
		require.NoError(t, err, "%s", body)
		body, err = invoke(recipient, "view", ownerCode, grantID)
		require.Error(t, err)
		require.NotContains(t, body, publicResult)
	})
}
