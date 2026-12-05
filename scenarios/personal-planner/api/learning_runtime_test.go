package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	reviewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	portabilityH "personal-planner/handlers/portability"
)

// [REQ:PLAN-P1-006]
func TestLearningEvidenceOnProductionWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-learning-owner", testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "synthetic-learning-other", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	recorded, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Weekly errands", RemainingMinutes: 40}, owner))
	require.NoError(t, err)
	id := recorded.Msg.WorkItem.Id
	complete, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/v1/work/"+id+"/complete", nil)
	require.NoError(t, err)
	complete.Header.Set("Authorization", "Bearer "+owner)
	response, err := server.Client().Do(complete)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	focus := focusconnect.NewFocusServiceClient(server.Client(), server.URL)
	actual, err := focus.RecordManualActual(ctx, workspaceRequest(&focusv1.RecordManualActualRequest{
		Title: "Whole effort", WorkItemId: id, LocalDate: time.Now().UTC().Format("2006-01-02"), ReportedMinutes: 60,
	}, owner))
	require.NoError(t, err)
	actualID := actual.Msg.Actual.Id
	learning := reviewconnect.NewReviewServiceClient(server.Client(), server.URL)
	before, err := learning.GetLearningReview(ctx, workspaceRequest(&reviewv1.GetLearningReviewRequest{}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 1, before.Msg.MissingCoverage)
	require.Len(t, before.Msg.Candidates, 1)
	require.Equal(t, actualID, before.Msg.Candidates[0].Actuals[0].Id)
	require.Empty(t, before.Msg.Groups)
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		cmd := exec.CommandContext(ctx, cli, "--api-base", server.URL, "review", "confirm-learning", "--work-item-id", id, "--actual-id", actualID,
			"--cohort", "Errands", "--expected-actual-revision", "1")
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "confirmation revision 1")
	}
	confirmation := &reviewv1.RecordLearningEvidenceRequest{WorkItemId: id, ActualId: actualID, Cohort: "Errands", ExpectedActualRevision: 1}
	confirmed, err := learning.RecordLearningEvidence(ctx, workspaceRequest(confirmation, owner))
	require.NoError(t, err)
	require.EqualValues(t, 1, confirmed.Msg.Revision)
	_, err = learning.RecordLearningEvidence(ctx, workspaceRequest(confirmation, other))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	after, err := learning.GetLearningReview(ctx, workspaceRequest(&reviewv1.GetLearningReviewRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, after.Msg.Groups, 1)
	require.Equal(t, 1.5, after.Msg.Groups[0].MedianRatio)
	require.False(t, after.Msg.Groups[0].EnoughEvidence)
	require.Nil(t, after.Msg.Offer)

	backedUp, bundle := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, owner, nil, "")
	require.Equal(t, http.StatusOK, backedUp.StatusCode, string(bundle))
	require.Contains(t, string(bundle), "review_learning_evidence")
	require.NotContains(t, string(bundle), "review_learning_decision_receipts")
	previewed, body := portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, other, bundle, "")
	require.Equal(t, http.StatusOK, previewed.StatusCode, string(body))

	// A coherent-looking reserve step must still fit in one planning day.
	var native map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(bundle, &native))
	var collections map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(native["collections"], &collections))
	collections["review_learning_decisions"], err = json.Marshal([]map[string]any{{
		"offer_id": strings.Repeat("a", 64), "evidence_key": strings.Repeat("b", 64), "cohort": "Errands",
		"choice": "accept", "previous_reserve": 4294967356, "offered_reserve": 4294967371,
		"profile_revision": 2, "sample_count": 8, "covered_days": 3, "decided_at": time.Now().Unix(),
	}})
	require.NoError(t, err)
	native["collections"], err = json.Marshal(collections)
	require.NoError(t, err)
	oversized, err := json.Marshal(native)
	require.NoError(t, err)
	previewed, body = portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, other, oversized, "")
	require.Equal(t, http.StatusBadRequest, previewed.StatusCode, string(body))
	require.Contains(t, string(body), "review_learning_decisions record 1")
}
