package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"
	cv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
	f "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts"
	fv "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts/forecasts_v1connect"
)

// [REQ:PLAN-P1-001]
func TestPrivateCommitmentPromiseHistoryF15(t *testing.T) {
	const original = "2031-03-14T17:00:00-04:00"
	const revised = "2031-03-17T12:00:00-04:00"
	const timezone = "America/New_York"
	const definition = "Send the ready-for-review draft"
	const reason = "Owner explicitly renegotiated delivery"
	ctx := t.Context()
	key, config := workspaceJWTConfiguration(t)
	validUntil := time.Now().Add(time.Hour)
	alice := workspaceJWT(t, key, "synthetic-promises-owner", testAudience, validUntil)
	bob := workspaceJWT(t, key, "synthetic-promises-other", testAudience, validUntil)
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	commitments := cv.NewCommitmentsServiceClient(server.Client(), server.URL)

	created, err := commitments.CreateCommitment(ctx, workspaceRequest(&v.CreateCommitmentRequest{
		Result: "Synthetic promise for F15", DefinitionOfDone: definition, PromisedBoundary: original, Timezone: timezone,
		State: "active", Assumptions: "Use the reviewed scope",
	}, alice))
	require.NoError(t, err)
	first := created.Msg.GetCommitment()
	require.Equal(t, "unknown", first.GetAcknowledgmentStatus())
	filter := &v.ListCommitmentRevisionsRequest{CommitmentId: first.GetId()}
	history, err := commitments.ListCommitmentRevisions(ctx, workspaceRequest(filter, alice))
	require.NoError(t, err)
	require.Len(t, history.Msg.GetRevisions(), 1)
	require.Equal(t, original, history.Msg.GetRevisions()[0].GetPromisedBoundary())

	forecast := fv.NewForecastsServiceClient(server.Client(), server.URL)
	_, err = forecast.GetForecast(ctx, workspaceRequest(&f.GetForecastRequest{
		LocalDate: "2031-03-17", Timezone: timezone, HorizonDays: 7,
	}, alice))
	require.NoError(t, err)
	history, err = commitments.ListCommitmentRevisions(ctx, workspaceRequest(filter, alice))
	require.NoError(t, err)
	require.Len(t, history.Msg.GetRevisions(), 1, "running a forecast cannot accept a promise")
	require.Equal(t, original, history.Msg.GetRevisions()[0].GetPromisedBoundary())

	update := &v.ReviseCommitmentRequest{
		Id: first.GetId(), ExpectedRevision: first.GetRevision(), PromisedBoundary: revised,
		Assumptions: "Use the reduced approved scope", ScopeExclusions: "Optional appendix", Reason: reason,
	}
	applied, err := commitments.ReviseCommitment(ctx, workspaceRequest(update, alice))
	require.NoError(t, err)
	current := applied.Msg.GetCommitment()
	require.Equal(t, revised, current.GetPromisedBoundary())
	require.Equal(t, definition, current.GetDefinitionOfDone())
	require.Equal(t, "unknown", current.GetAcknowledgmentStatus())
	require.Equal(t, int64(2), current.GetRevision())

	_, err = commitments.ReviseCommitment(ctx, workspaceRequest(&v.ReviseCommitmentRequest{
		Id: first.GetId(), ExpectedRevision: first.GetRevision(), PromisedBoundary: "2031-03-18T12:00:00-04:00",
		AcknowledgmentStatus: "acknowledged",
	}, alice))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	history, err = commitments.ListCommitmentRevisions(ctx, workspaceRequest(filter, alice))
	require.NoError(t, err)
	rows := history.Msg.GetRevisions()
	require.Len(t, rows, 2)
	require.Equal(t, original, rows[0].GetPromisedBoundary())
	require.Equal(t, "Use the reviewed scope", rows[0].GetAssumptions())
	require.Equal(t, int64(1), rows[0].GetRevision())
	require.Equal(t, revised, rows[1].GetPromisedBoundary())
	require.Equal(t, reason, rows[1].GetReason())
	require.Equal(t, "Optional appendix", rows[1].GetScopeExclusions())
	require.Equal(t, "unknown", rows[1].GetAcknowledgmentStatus())
	require.Equal(t, int64(2), rows[1].GetRevision())

	_, err = commitments.ListCommitmentRevisions(ctx, workspaceRequest(filter, bob))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = commitments.ListCommitmentRevisions(ctx, workspaceRequest(filter, ""))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = commitments.ListCommitmentRevisions(ctx, workspaceRequest(&v.ListCommitmentRevisionsRequest{}, alice))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	t.Run("competing writes keep exactly one accepted revision", func(t *testing.T) {
		created, err := commitments.CreateCommitment(t.Context(), workspaceRequest(&v.CreateCommitmentRequest{
			Result: "Synthetic competing promise", PromisedBoundary: original, Timezone: timezone, State: "active",
		}, alice))
		require.NoError(t, err)
		promise := created.Msg.GetCommitment()
		goNow := make(chan struct{})
		outcomes := make(chan error, 2)
		for _, boundary := range []string{revised, "2031-03-18T12:00:00-04:00"} {
			go func() {
				<-goNow
				_, err := commitments.ReviseCommitment(t.Context(), workspaceRequest(&v.ReviseCommitmentRequest{
					Id: promise.GetId(), ExpectedRevision: promise.GetRevision(), PromisedBoundary: boundary,
				}, alice))
				outcomes <- err
			}()
		}
		close(goNow)
		one, two := <-outcomes, <-outcomes
		if one != nil {
			one, two = two, one
		}
		require.NoError(t, one)
		require.Equal(t, connect.CodeAborted, connect.CodeOf(two))
		after, err := commitments.ListCommitmentRevisions(t.Context(), workspaceRequest(
			&v.ListCommitmentRevisionsRequest{CommitmentId: promise.GetId()}, alice))
		require.NoError(t, err)
		require.Len(t, after.Msg.GetRevisions(), 2)
		require.Equal(t, int64(2), after.Msg.GetRevisions()[1].GetRevision())
	})

	t.Run("CLI reads the same owner history", func(t *testing.T) {
		cli := filepath.Join(t.TempDir(), "personal-planner")
		build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, ".")
		build.Dir = "../cli"
		body, err := build.CombinedOutput()
		require.NoError(t, err, "%s", body)
		configDir := t.TempDir()
		invoke := func(ctx context.Context, token string) (string, error) {
			cmd := exec.CommandContext(ctx, cli, "--api-base", server.URL, "commitments", "revisions", first.GetId())
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + configDir, "PERSONAL_PLANNER_API_TOKEN=" + token}
			body, err := cmd.CombinedOutput()
			return string(body), err
		}
		text, err := invoke(t.Context(), alice)
		require.NoError(t, err, "%s", text)
		require.Contains(t, text, original)
		require.Contains(t, text, revised)
		require.Contains(t, text, "acknowledgment unknown")
		text, err = invoke(t.Context(), bob)
		require.Error(t, err)
		require.NotContains(t, text, original)
		require.NotContains(t, text, reason)
	})
}
