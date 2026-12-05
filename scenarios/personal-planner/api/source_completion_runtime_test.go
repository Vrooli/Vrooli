package main

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/sourceintake"
)

func TestAgentManagerObservedCompletionKeepsAcceptedPlannerHold(t *testing.T) {
	now := time.Now().UTC()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "completion-fixture-owner", testAudience, now.Add(time.Hour))
	other := workspaceJWT(t, key, "completion-fixture-other", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	monday := now.AddDate(0, 0, 1)
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, 1)
	}
	minutes := 30
	review := sourceintake.Delivery{CommandKey: "review-pending", Intent: sourceintake.Intent{
		SchemaVersion: 1, Source: sourceintake.Reference{
			AppID: sourceintake.AgentManagerSource, ObjectType: "run_review", ObjectID: "disposable-managed-task",
			SourceRevision: "pending-r1", Sequence: 1,
		},
		Title: "Review completed fixture", Kind: "human_work", Attention: "exclusive",
		Effort: &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &minutes}},
		Timing: &sourceintake.Timing{Zone: "UTC"},
		Constraints: &sourceintake.Constraints{
			Version: "pending-c1", ValidatedAt: now, ValidUntil: now.Add(14 * 24 * time.Hour), AllowedActions: []string{"reserve_review"},
		},
	}}
	completed := sourceintake.Delivery{CommandKey: "review-completed", Intent: sourceintake.Intent{
		SchemaVersion: 1, Removed: true, Outcome: "completed", Source: review.Intent.Source,
	}}
	completed.Intent.Source.SourceRevision = "completed-r2"
	completed.Intent.Source.Sequence = 2
	var reviewBytes, completedBytes json.RawMessage
	if before, after := os.Getenv("PLANNER_AGENT_MANAGER_REVIEW_BEFORE"), os.Getenv("PLANNER_AGENT_MANAGER_REVIEW_COMPLETED"); before != "" || after != "" {
		for _, load := range []struct {
			path   string
			target *sourceintake.Delivery
			raw    *json.RawMessage
		}{{before, &review, &reviewBytes}, {after, &completed, &completedBytes}} {
			payload, err := os.ReadFile(load.path)
			require.NoError(t, err)
			*load.target = sourceintake.Delivery{}
			require.NoError(t, json.Unmarshal(payload, load.target))
			*load.raw = payload
		}
	} else {
		var err error
		reviewBytes, err = json.Marshal(review)
		require.NoError(t, err)
		completedBytes, err = json.Marshal(completed)
		require.NoError(t, err)
	}
	require.Equal(t, sourceintake.AgentManagerSource, review.Intent.Source.AppID)
	require.Equal(t, sourceintake.AgentManagerSource, completed.Intent.Source.AppID)
	require.Equal(t, review.Intent.Source.ObjectID, completed.Intent.Source.ObjectID)
	require.Greater(t, completed.Intent.Source.Sequence, review.Intent.Source.Sequence)
	require.Empty(t, review.Intent.Outcome)
	require.Equal(t, "completed", completed.Intent.Outcome)

	root := sourceintakeH.Root + "/intents"
	invalid := review
	invalid.Intent.Outcome = "completed"
	sourceCall(t, server, http.MethodPost, root, owner, invalid, http.StatusBadRequest, nil)
	invalidSource := completed
	invalidSource.Intent.Source.AppID = sourceintake.AgentWorkSource
	sourceCall(t, server, http.MethodPost, root, owner, invalidSource, http.StatusBadRequest, nil)

	var entry sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root, owner, reviewBytes, http.StatusOK, &entry)
	require.Equal(t, "pending", entry.State)
	require.Empty(t, entry.Intent.Outcome)
	path := root + "/" + entry.ID
	placement := sourceintake.Placement{Date: monday.Format(time.DateOnly), Start: 660}
	var preview sourceintake.Preview
	sourceCall(t, server, http.MethodPost, path+"/preview", owner, placement, http.StatusOK, &preview)
	apply := sourceintake.Apply{Placement: placement, CommandKey: "accept-review-before-completion", Digest: preview.Digest}
	sourceCall(t, server, http.MethodPost, path+"/apply", owner, apply, http.StatusOK, &entry)
	require.Equal(t, "scheduled", entry.State)
	require.Empty(t, entry.Intent.Outcome)
	accepted := entry.AllocationID
	require.NotEmpty(t, accepted)

	entry = sourceintake.Entry{}
	sourceCall(t, server, http.MethodPost, root, owner, completedBytes, http.StatusOK, &entry)
	require.Equal(t, "needs_review", entry.State)
	require.Equal(t, accepted, entry.AllocationID)
	require.Equal(t, "completed", entry.Intent.Outcome)
	require.Empty(t, entry.Intent.Title)
	require.Equal(t, review.Intent.Source.SourceRevision, entry.Reservation.SourceRevision)
	sourceCall(t, server, http.MethodGet, path+"?source="+sourceintake.AgentManagerSource, other, nil, http.StatusNotFound, nil)
	sourceCall(t, server, http.MethodPost, path+"/preview", owner, placement, http.StatusConflict, nil)
	var replay sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root, owner, reviewBytes, http.StatusOK, &replay)
	require.Equal(t, entry, replay, "out-of-order pending data cannot undo completion")
	sourceCall(t, server, http.MethodPost, root, owner, completedBytes, http.StatusOK, &replay)
	require.Equal(t, entry, replay, "exact completion replay returns the same hold")

	release := sourceintake.Release{CommandKey: "release-after-source-completion", AllocationRevision: entry.AllocationRevision}
	var released sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path+"/release", owner, release, http.StatusOK, &released)
	require.Equal(t, "withdrawn", released.State)
	require.Empty(t, released.AllocationID)
	require.Equal(t, completed.Intent.Source.SourceRevision, released.Intent.Source.SourceRevision)
	require.Equal(t, "completed", released.Intent.Outcome)
	replay = sourceintake.Entry{}
	sourceCall(t, server, http.MethodPost, path+"/release", owner, release, http.StatusOK, &replay)
	require.Equal(t, released, replay)
}
