package prose

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type stagedSubmissionGateway struct{ *novelGateway }

func (g *stagedSubmissionGateway) Generate(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	candidates, err := g.novelGateway.Generate(ctx, req)
	if err != nil || req.SchemaJSON == "" {
		return candidates, err
	}
	wrapped, err := json.Marshal(map[string]string{"completeDraft": candidates[0].Text})
	if err != nil {
		return nil, err
	}
	candidates[0].Text = string(wrapped)
	return candidates, nil
}

func runStagedNovelSubmission(t *testing.T, message string, replies []string) (Run, *novelGateway) {
	t.Helper()
	service, _ := newTestService(t)
	g := &novelGateway{replies: replies}
	service.gateway = &stagedSubmissionGateway{novelGateway: g}
	s := NewStudio(service)
	submitted, err := s.Submit(t.Context(), Brief{Message: message, Situation: "novel-chapter", Count: 1, LocalOnly: true}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(t.Context()))
	run, err := s.Run(t.Context(), submitted.ID)
	require.NoError(t, err)
	return run, g
}

func TestNovelStagedMiddleBeatFailureStopsAndPreservesAcceptedProse(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	beatOne := novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra")
	replies := []string{
		beatOne,
		novelStagingProse("badone", 430),
		novelStagingProse("badtwo", 430),
		novelStagingProse("badthree", 430),
		// Later beats would pass, but must never run after beat two fails.
		novelStagingProse("three", 430, "N-14"),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390) + "\n\n" + ending,
	}
	run, g := runStagedNovelSubmission(t, message, replies)
	require.Equal(t, "failed", run.Status)
	require.Contains(t, run.Error, "chapter incomplete")
	require.Contains(t, run.Error, "beat 2 of 5")
	require.Contains(t, run.Error, "missed required exact term: N-14")
	require.Empty(t, run.Drafts, "an incomplete staged chapter must not be exposed as a completed draft")
	require.Contains(t, run.AcceptedProse, "oneword0")
	require.NotContains(t, run.AcceptedProse, "badone")
	require.NotContains(t, run.AcceptedProse, "threeword0")
	require.NotContains(t, run.AcceptedProse, ending)
	require.Len(t, g.requests, 4, "later beats must not run after a failed middle beat")
	require.NotNil(t, run.LengthRepair)
	require.Equal(t, 1, run.LengthRepair.StageAccepted)
	require.Equal(t, 3, run.LengthRepair.RejectedInsertReasons["missed required exact term: N-14"])
}

func TestNovelStagedFinalBeatFailureDoesNotAppendEnding(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	replies := []string{
		novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra"),
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("badlastone", 100),
		novelStagingProse("badlasttwo", 100),
		novelStagingProse("badlastthree", 100),
		// A closing repair reply that the old path would use to mask the failure.
		novelStagingProse("repair", 390) + "\n\n" + ending,
	}
	run, g := runStagedNovelSubmission(t, message, replies)
	require.Equal(t, "failed", run.Status)
	require.Contains(t, run.Error, "beat 5 of 5")
	require.Contains(t, run.Error, "too short")
	require.Empty(t, run.Drafts, "a failed final beat must not be completed by appending the ending")
	require.NotContains(t, run.AcceptedProse, ending)
	require.NotContains(t, run.AcceptedProse, "badlastone")
	require.NotContains(t, run.AcceptedProse, "repair")
	require.Contains(t, run.AcceptedProse, "fourword0")
	require.Len(t, g.requests, 7, "the failed final beat must not trigger closing repair or extra generation")
	require.NotNil(t, run.LengthRepair)
	require.Equal(t, 4, run.LengthRepair.StageAccepted)
	require.NotEmpty(t, run.LengthRepair.RejectedInsertReasons)
}

func TestNovelStagedMiddleBeatRetriesWithPreciseFeedbackThenSucceeds(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelStagingMessage(1950, 2450, ending)
	replies := []string{
		novelStagingProse("one", 430, "Halloway Swing Bridge", "Nate Ibarra"),
		novelStagingProse("missing", 430),
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390) + "\n\n" + ending,
	}
	run, g := runStagedNovelSubmission(t, message, replies)
	require.Equal(t, "done", run.Status, run.Error)
	require.Empty(t, run.Error)
	require.Empty(t, run.AcceptedProse)
	require.Len(t, run.Drafts, 1)
	got := run.Drafts[0]
	require.Contains(t, got, "oneword0")
	require.Contains(t, got, "twoword0")
	require.NotContains(t, got, "missingword0")
	require.True(t, strings.HasSuffix(got, ending))
	require.Equal(t, 1, strings.Count(got, ending))
	require.Len(t, g.requests, 6)
	require.Contains(t, g.requests[2].Instruction, "previous beat attempt was rejected")
	require.Contains(t, g.requests[2].Instruction, "missed required exact term: N-14")
	require.NotNil(t, run.LengthRepair)
	require.Equal(t, 5, run.LengthRepair.StageAccepted)
}
