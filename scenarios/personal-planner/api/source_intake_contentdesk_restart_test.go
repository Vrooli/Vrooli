package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/sourceintake"
)

// This covers the Content Desk adapter's durable boundary: the accepted
// Planner estimate and allocation remain local Planner facts across a
// workspace runtime restart, and a later source withdrawal requests review
// without releasing accepted time.
func TestContentDeskIntentAndAcceptedAllocationSurviveRuntimeRestart(t *testing.T) {
	now := time.Now().UTC()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "content-desk-restart-fixture-owner", testAudience, now.Add(time.Hour))
	workspaceRoot := t.TempDir()
	server, stop := openWorkspaceRuntime(t, workspaceRoot, config)
	date := now.AddDate(0, 0, 2).Format(time.DateOnly)
	item := sourceintake.ContentDeskWorkIntent{
		ID: "content-work-restart", Revision: 1, SourceRevisionID: "draft-rev-1",
		SemanticType: "review", Status: "open", WantedByDate: date, TimeZone: "UTC",
		ObservedAt: now, OwnerRoute: "/content?workIntentId=content-work-restart",
		CompletionMeaning: "reviewed",
	}
	root := sourceintakeH.Root
	var pending sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "observation-1", "intent": item}, http.StatusOK, &pending)
	intentPath := root + "/intents/" + pending.ID

	var ready sourceintake.Entry
	sourceCall(t, server, http.MethodPost, intentPath+"/planner-estimate", owner,
		sourceintake.PlannerEstimate{Minutes: 30, CommandKey: "estimate-1"}, http.StatusOK, &ready)
	placement := sourceintake.Placement{Date: date, Start: 600}
	var preview sourceintake.Preview
	sourceCall(t, server, http.MethodPost, intentPath+"/preview", owner, placement, http.StatusOK, &preview)
	var accepted sourceintake.Entry
	sourceCall(t, server, http.MethodPost, intentPath+"/apply", owner,
		sourceintake.Apply{Placement: placement, CommandKey: "accept-1", Digest: preview.Digest}, http.StatusOK, &accepted)
	require.Equal(t, "scheduled", accepted.State)
	require.NotEmpty(t, accepted.AllocationID)
	require.Equal(t, 30, *accepted.Intent.PlannerEstimateMinutes)

	stop()
	reopened, closeReopened := openWorkspaceRuntime(t, workspaceRoot, config)
	t.Cleanup(closeReopened)
	var recovered sourceintake.Entry
	sourceCall(t, reopened, http.MethodGet, intentPath+"?source=content-desk", owner, nil, http.StatusOK, &recovered)
	require.Equal(t, accepted.ID, recovered.ID)
	require.Equal(t, "scheduled", recovered.State)
	require.Equal(t, accepted.WorkItemID, recovered.WorkItemID)
	require.Equal(t, accepted.AllocationID, recovered.AllocationID)
	require.Equal(t, accepted.AllocationRevision, recovered.AllocationRevision)
	require.Equal(t, item.ID, recovered.Intent.Source.ObjectID)
	require.EqualValues(t, item.Revision, recovered.Intent.Source.SourceItemRevision)
	require.Equal(t, item.SourceRevisionID, recovered.Intent.Source.SourceRevision)
	require.Equal(t, 30, *recovered.Intent.PlannerEstimateMinutes)
	require.Equal(t, date, recovered.Intent.Timing.WantedByDate)
	require.Empty(t, recovered.Intent.Timing.PreferredDate)

	withdrawn := item
	withdrawn.Revision, withdrawn.SourceRevisionID = 2, "draft-rev-2"
	withdrawn.Status, withdrawn.Tombstone = "withdrawn", true
	var review sourceintake.Entry
	sourceCall(t, reopened, http.MethodPost, root+"/content-desk", owner,
		map[string]any{"idempotencyKey": "withdrawal-2", "intent": withdrawn}, http.StatusOK, &review)
	require.Equal(t, "needs_review", review.State)
	require.True(t, review.Intent.Removed)
	require.Equal(t, accepted.AllocationID, review.AllocationID,
		"source withdrawal cannot release Planner-accepted time")
	require.Empty(t, review.Intent.Outcome, "Planner does not claim source completion")
}

// TestSourceOccurrenceReplayKeepsAcceptedAllocationsAfterWorkspaceReopen
// qualifies the synthetic PP6 occurrence-key join: replaying a newer source
// revision for one occurrence keeps its accepted time, while a sibling
// occurrence of the same source object remains a separate Planner intent.
func TestSourceOccurrenceReplayKeepsAcceptedAllocationsAfterWorkspaceReopen(t *testing.T) {
	now := time.Now().UTC()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "occurrence-replay-fixture-owner", testAudience, now.Add(time.Hour))
	workspaceRoot := t.TempDir()
	server, stop := openWorkspaceRuntime(t, workspaceRoot, config)
	root := sourceintakeH.Root

	makeIntent := func(date, occurrence, revision string, sequence int64) sourceintake.Intent {
		minutes, original := 30, 45
		dateTime, err := time.Parse(time.DateOnly, date)
		require.NoError(t, err)
		windowStart := time.Date(dateTime.Year(), dateTime.Month(), dateTime.Day(), 9, 0, 0, 0, time.UTC)
		windowEnd := time.Date(dateTime.Year(), dateTime.Month(), dateTime.Day(), 17, 0, 0, 0, time.UTC)
		return sourceintake.Intent{
			SchemaVersion: 1,
			Source: sourceintake.Reference{
				AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: "synthetic-weekly-review",
				OccurrenceKey: occurrence, SourceRevision: revision, Sequence: sequence,
			},
			Title: "Synthetic weekly review", Kind: "human_work", Attention: "exclusive",
			Effort: &sourceintake.Effort{Basis: "source", Original: &original, Remaining: sourceintake.Remaining{Central: &minutes}},
			Timing: &sourceintake.Timing{Zone: "UTC", PreferredDate: date,
				EligibleWindows: []sourceintake.Window{{Start: windowStart, End: windowEnd}}},
			Constraints: &sourceintake.Constraints{Version: "fixture-constraints-1", ValidatedAt: now,
				ValidUntil: now.Add(48 * time.Hour), AllowedActions: []string{"reserve_review"}},
		}
	}

	acceptOccurrence := func(intent sourceintake.Intent, command string) sourceintake.Entry {
		t.Helper()
		var pending sourceintake.Entry
		sourceCall(t, server, http.MethodPost, root+"/intents", owner,
			map[string]any{"idempotencyKey": "observation-" + command, "intent": intent}, http.StatusOK, &pending)
		placement := sourceintake.Placement{Date: intent.Timing.PreferredDate, Start: 600}
		var preview sourceintake.Preview
		sourceCall(t, server, http.MethodPost, root+"/intents/"+pending.ID+"/preview", owner, placement, http.StatusOK, &preview)
		var accepted sourceintake.Entry
		sourceCall(t, server, http.MethodPost, root+"/intents/"+pending.ID+"/apply", owner,
			sourceintake.Apply{Placement: placement, CommandKey: "accept-" + command, Digest: preview.Digest}, http.StatusOK, &accepted)
		require.Equal(t, "scheduled", accepted.State)
		require.NotEmpty(t, accepted.AllocationID)
		return accepted
	}

	firstDate := now.AddDate(0, 0, 2).Format(time.DateOnly)
	secondDate := now.AddDate(0, 0, 9).Format(time.DateOnly)
	firstKey, secondKey := "weekly-"+firstDate, "weekly-"+secondDate
	first := acceptOccurrence(makeIntent(firstDate, firstKey, "source-rev-1", 1), "first")
	second := acceptOccurrence(makeIntent(secondDate, secondKey, "source-rev-1", 1), "second")
	require.NotEqual(t, first.ID, second.ID, "distinct occurrence keys create distinct Planner intents")
	require.NotEqual(t, first.AllocationID, second.AllocationID)
	firstAllocationDate, secondAllocationDate := firstDate, secondDate

	stop()
	reopened, closeReopened := openWorkspaceRuntime(t, workspaceRoot, config)
	t.Cleanup(closeReopened)
	calendar := calconnect.NewCalendarServiceClient(reopened.Client(), reopened.URL)
	assertAllocations := func() {
		t.Helper()
		allocations, err := calendar.ListAllocations(t.Context(), workspaceRequest(&calv1.ListAllocationsRequest{
			StartLocalDate: firstAllocationDate, EndLocalDate: secondAllocationDate,
		}, owner))
		require.NoError(t, err)
		byID := make(map[string]*calv1.Allocation, len(allocations.Msg.GetAllocations()))
		for _, allocation := range allocations.Msg.GetAllocations() {
			byID[allocation.GetId()] = allocation
		}
		for _, expected := range []struct {
			id, date string
		}{
			{first.AllocationID, firstAllocationDate},
			{second.AllocationID, secondAllocationDate},
		} {
			allocation := byID[expected.id]
			require.NotNil(t, allocation, "accepted allocation %s remains in Calendar storage", expected.id)
			require.Equal(t, expected.date, allocation.GetLocalDate())
			require.EqualValues(t, 600, allocation.GetStartMinutes())
			require.EqualValues(t, 30, allocation.GetDurationMinutes())
			require.Equal(t, "accepted", allocation.GetState())
		}
	}
	assertAllocations()

	var recoveredFirst, recoveredSecond sourceintake.Entry
	sourceCall(t, reopened, http.MethodGet, root+"/intents/"+first.ID+"?source=agent-work", owner, nil, http.StatusOK, &recoveredFirst)
	sourceCall(t, reopened, http.MethodGet, root+"/intents/"+second.ID+"?source=agent-work", owner, nil, http.StatusOK, &recoveredSecond)
	require.Equal(t, first.AllocationID, recoveredFirst.AllocationID)
	require.Equal(t, second.AllocationID, recoveredSecond.AllocationID)
	require.Equal(t, firstKey, recoveredFirst.Intent.Source.OccurrenceKey)
	require.Equal(t, secondKey, recoveredSecond.Intent.Source.OccurrenceKey)

	updated := makeIntent(firstDate, firstKey, "source-rev-2", 2)
	updated.Title = "Synthetic weekly review, revised"
	var review sourceintake.Entry
	sourceCall(t, reopened, http.MethodPost, root+"/intents", owner,
		map[string]any{"idempotencyKey": "observation-first-revision-2", "intent": updated}, http.StatusOK, &review)
	require.Equal(t, first.ID, review.ID)
	require.Equal(t, "needs_review", review.State)
	require.Equal(t, first.AllocationID, review.AllocationID, "source revision cannot replace accepted Planner time")
	require.Equal(t, second.AllocationID, recoveredSecond.AllocationID, "revising one occurrence leaves its sibling allocation intact")
	require.EqualValues(t, 1, review.AppliedSequence)
	require.EqualValues(t, 2, review.Intent.Source.Sequence)
	assertAllocations()

	var replay sourceintake.Entry
	sourceCall(t, reopened, http.MethodPost, root+"/intents", owner,
		map[string]any{"idempotencyKey": "observation-first-revision-2-replay", "intent": updated}, http.StatusOK, &replay)
	require.Equal(t, review.ID, replay.ID)
	require.Equal(t, review.AllocationID, replay.AllocationID)
	require.Equal(t, review.State, replay.State)
	assertAllocations()
}

// TestContentDeskIntentAndAcceptedAllocationSurviveProcessRestart runs the
// seed and recovery phases in separate OS processes against the same
// disposable workspace. It force-stops the seed process after the accepted
// response confirms the write, then recovers in a new process. It does not
// simulate a live service outage.
func TestContentDeskIntentAndAcceptedAllocationSurviveProcessRestart(t *testing.T) {
	workspaceRoot := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestContentDeskIntentProcessRestartHelper$")
	cmd.Env = append(os.Environ(),
		"PP9_CONTENTDESK_PROCESS_RESTART=1",
		"PP9_CONTENTDESK_PROCESS_PHASE=seed-kill",
		"PP9_CONTENTDESK_PROCESS_ROOT="+workspaceRoot,
	)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	ready, readErr := bufio.NewReader(stdout).ReadString('\n')
	if readErr != nil || ready != "accepted-committed\n" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("seed process did not confirm accepted state before termination: ready=%q err=%v stderr=%s", ready, readErr, stderr.String())
	}
	require.NoError(t, cmd.Process.Kill())
	if err := cmd.Wait(); err == nil {
		t.Fatal("seed process unexpectedly exited cleanly instead of being force-stopped")
	}

	recoverCtx, cancelRecover := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelRecover()
	cmd = exec.CommandContext(recoverCtx, os.Args[0], "-test.run=^TestContentDeskIntentProcessRestartHelper$")
	cmd.Env = append(os.Environ(),
		"PP9_CONTENTDESK_PROCESS_RESTART=1",
		"PP9_CONTENTDESK_PROCESS_PHASE=recover",
		"PP9_CONTENTDESK_PROCESS_ROOT="+workspaceRoot,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper process phase %q failed: %v\n%s", "recover", err, output)
	}
}

// TestContentDeskIntentProcessRestartHelper is invoked only by the parent
// test. Each invocation constructs and closes its own Planner runtime, so the
// recover phase cannot observe in-memory state from seed.
func TestContentDeskIntentProcessRestartHelper(t *testing.T) {
	if os.Getenv("PP9_CONTENTDESK_PROCESS_RESTART") != "1" {
		t.Skip("subprocess helper")
	}
	root := filepath.Clean(os.Getenv("PP9_CONTENTDESK_PROCESS_ROOT"))
	require.NotEmpty(t, root)
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "content-desk-process-fixture-owner", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	apiRoot := sourceintakeH.Root
	intentPath := ""

	switch os.Getenv("PP9_CONTENTDESK_PROCESS_PHASE") {
	case "seed-kill":
		date := time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly)
		item := sourceintake.ContentDeskWorkIntent{
			ID: "content-work-process", Revision: 1, SourceRevisionID: "draft-process-rev-1",
			SemanticType: "review", Status: "open", WantedByDate: date, TimeZone: "UTC",
			ObservedAt: time.Now().UTC(), OwnerRoute: "/content?workIntentId=content-work-process",
			CompletionMeaning: "reviewed",
		}
		var pending sourceintake.Entry
		sourceCall(t, server, http.MethodPost, apiRoot+"/content-desk", owner,
			map[string]any{"idempotencyKey": "process-observation-1", "intent": item}, http.StatusOK, &pending)
		intentPath = apiRoot + "/intents/" + pending.ID
		require.NoError(t, os.WriteFile(filepath.Join(root, "contentdesk-intent-id"), []byte(pending.ID), 0600))
		var ready sourceintake.Entry
		sourceCall(t, server, http.MethodPost, intentPath+"/planner-estimate", owner,
			sourceintake.PlannerEstimate{Minutes: 30, CommandKey: "process-estimate-1"}, http.StatusOK, &ready)
		placement := sourceintake.Placement{Date: item.WantedByDate, Start: 600}
		var preview sourceintake.Preview
		sourceCall(t, server, http.MethodPost, intentPath+"/preview", owner, placement, http.StatusOK, &preview)
		var accepted sourceintake.Entry
		sourceCall(t, server, http.MethodPost, intentPath+"/apply", owner,
			sourceintake.Apply{Placement: placement, CommandKey: "process-accept-1", Digest: preview.Digest}, http.StatusOK, &accepted)
		require.Equal(t, "scheduled", accepted.State)
		require.NotEmpty(t, accepted.AllocationID)
		require.Equal(t, 30, *accepted.Intent.PlannerEstimateMinutes)
		fmt.Println("accepted-committed")
		select {}
	case "recover":
		intentID, err := os.ReadFile(filepath.Join(root, "contentdesk-intent-id"))
		require.NoError(t, err)
		require.NotEmpty(t, string(intentID))
		intentPath = apiRoot + "/intents/" + string(intentID)
		var recovered sourceintake.Entry
		sourceCall(t, server, http.MethodGet, intentPath+"?source=content-desk", owner, nil, http.StatusOK, &recovered)
		require.Equal(t, "scheduled", recovered.State)
		require.NotEmpty(t, recovered.WorkItemID)
		require.NotEmpty(t, recovered.AllocationID)
		require.NotEmpty(t, recovered.AllocationRevision)
		require.Equal(t, "content-work-process", recovered.Intent.Source.ObjectID)
		require.EqualValues(t, 1, recovered.Intent.Source.SourceItemRevision)
		require.Equal(t, "draft-process-rev-1", recovered.Intent.Source.SourceRevision)
		require.Equal(t, 30, *recovered.Intent.PlannerEstimateMinutes)
		require.NotEmpty(t, recovered.Intent.Timing.WantedByDate)
		require.Empty(t, recovered.Intent.Timing.PreferredDate)

		withdrawn := sourceintake.ContentDeskWorkIntent{
			ID: "content-work-process", Revision: 2, SourceRevisionID: "draft-process-rev-2",
			SemanticType: "review", Status: "withdrawn", Tombstone: true,
			WantedByDate: recovered.Intent.Timing.WantedByDate, TimeZone: "UTC", ObservedAt: time.Now().UTC(),
			OwnerRoute: "/content?workIntentId=content-work-process", CompletionMeaning: "reviewed",
		}
		var review sourceintake.Entry
		sourceCall(t, server, http.MethodPost, apiRoot+"/content-desk", owner,
			map[string]any{"idempotencyKey": "process-withdrawal-2", "intent": withdrawn}, http.StatusOK, &review)
		require.Equal(t, "needs_review", review.State)
		require.True(t, review.Intent.Removed)
		require.Equal(t, recovered.AllocationID, review.AllocationID,
			"source withdrawal cannot clear Planner-accepted time after process recovery")
		require.Empty(t, review.Intent.Outcome, "Planner does not claim source completion")
	default:
		t.Fatalf("unknown process restart phase %q", os.Getenv("PP9_CONTENTDESK_PROCESS_PHASE"))
	}
}
