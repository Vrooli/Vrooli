package measures

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/browserdbtest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

func TestExecutionObservationsFromFinalReceipts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	home := t.TempDir()
	log := logrus.New()
	db, err := browserdbtest.Open(filepath.Join(home, "journal.db"), log)
	require.NoError(t, err)
	defer db.Routed.Close()
	owner := database.NewRepository(db, log)
	writer := executionwriter.NewFileWriter(owner, storage.NewMemoryStorage(), nil, executionwriter.NewStaticRoot(home))
	metrics := NewSQLRepository(db.Routed)
	workflow := uuid.New()
	require.NoError(t, owner.CreateWorkflow(ctx, &database.WorkflowIndex{ID: workflow, Name: "Counts", FolderPath: home, Version: 1}))

	now := time.Now().UTC()
	start := func(parent *uuid.UUID) contracts.ExecutionPlan {
		id := uuid.New()
		require.NoError(t, owner.CreateExecution(ctx, &database.ExecutionIndex{
			ID: id, WorkflowID: workflow, Status: database.ExecutionStatusRunning, StartedAt: now, ResumedFromID: parent,
		}))
		return contracts.ExecutionPlan{ExecutionID: id, WorkflowID: workflow}
	}
	finish := func(plan contracts.ExecutionPlan, status string) {
		require.NoError(t, owner.UpdateExecutionStatus(ctx, plan.ExecutionID, status, nil, &now, now))
	}
	read := func() Aggregate {
		value, err := metrics.Aggregate(ctx, now.Add(-time.Minute), now.Add(time.Minute))
		require.NoError(t, err)
		return value
	}
	visit := func(plan contracts.ExecutionPlan, index, attempt int, kind string, selector bool, failure *contracts.StepFailure) {
		_, err := writer.RecordStepOutcome(ctx, plan, contracts.StepOutcome{
			ExecutionID: plan.ExecutionID, NodeID: "node", StepIndex: index, StepType: kind, Attempt: attempt,
			StartedAt: now, CompletedAt: &now, Success: failure == nil, Failure: failure, SelectorAttempted: selector,
		})
		require.NoError(t, err)
	}

	first := start(nil)
	visit(first, 0, 1, "navigate", false, nil)
	// A failed locator without a match was a real step and selector attempt.
	failed := &contracts.StepFailure{Kind: contracts.FailureKindTimeout, Code: "TIMEOUT", Message: "timed out"}
	visit(first, 1, 1, "wait", true, failed)
	require.Zero(t, read().StepCount, "running snapshots are provisional")
	firstIndex, err := owner.GetExecution(ctx, first.ExecutionID)
	require.NoError(t, err)
	require.NotEmpty(t, firstIndex.ResultPath)
	// A partial tuple cannot replace a committed snapshot. Republishing
	// an owner path without new evidence also leaves the old counts intact.
	require.Error(t, owner.UpdateExecutionResult(ctx, first.ExecutionID, "invalid", database.ExecutionCounts{Steps: 1, FailedSelectors: 1}, now))
	require.NoError(t, owner.UpdateExecutionResult(ctx, first.ExecutionID, firstIndex.ResultPath, database.ExecutionCounts{}, now))
	finish(first, database.ExecutionStatusFailed)
	require.Equal(t, int64(2), read().StepCount)

	resumed := start(&first.ExecutionID)
	// Retries and their telemetry produce one final step receipt per visit.
	require.NoError(t, writer.RecordTelemetry(ctx, resumed, contracts.StepTelemetry{
		ExecutionID: resumed.ExecutionID, Kind: contracts.TelemetryKindRetry, StepIndex: 1,
		Attempt: 1, Sequence: 1, Timestamp: now, Retry: &contracts.RetryTelemetry{Reason: failed, Attempt: 1, MaxAttempts: 2},
	}))
	visit(resumed, 1, 2, "wait", true, nil)
	finish(resumed, database.ExecutionStatusCompleted)
	unknown := start(nil)
	visit(unknown, 0, 1, "click", true, &contracts.StepFailure{Kind: contracts.FailureKindInfra, Code: contracts.FailureCodeInstructionOutcomeUncertain})
	finish(unknown, database.ExecutionStatusFailed)
	cancelled := start(nil)
	visit(cancelled, 0, 1, "click", true, nil)
	finish(cancelled, database.ExecutionStatusCancelled)

	observed := read()
	require.Equal(t, int64(3), observed.TerminalExecutions)
	require.Equal(t, int64(1), observed.SuccessfulExecutions)
	require.Equal(t, int64(3), observed.StepCount)
	require.Equal(t, int64(1), observed.FailedSteps)
	require.Equal(t, int64(2), observed.SelectorAttempts)
	require.Equal(t, int64(1), observed.FailedSelectors)
}

func TestSQLRepositoryExecutionWindowHonorsEvidenceBoundaries(t *testing.T) {
	db := newMeasuresSQLTestDB(t)
	from := time.Date(2026, 9, 3, 0, 0, 0, 500_000_000, time.UTC)
	to := from.Add(time.Hour)
	insert := func(status string, created time.Time, steps, failed, selectors, failedSelectors any) {
		_, err := db.Exec(`INSERT INTO executions(status,created_at,observed_steps,failed_steps,selector_attempts,failed_selectors) VALUES(?,?,?,?,?,?)`, status, created.Format(time.RFC3339Nano), steps, failed, selectors, failedSelectors)
		require.NoError(t, err)
	}
	insert("completed", from, 3, 0, 0, 0)
	insert("failed", to.Add(-time.Millisecond), 1, 1, 1, 1)
	insert("failed", to, 100, 100, 100, 100)
	insert("completed", from.Add(-time.Millisecond), 50, 0, 50, 0)
	insert("running", from, 10, 2, 7, 1)
	insert("unknown", from, 10, 2, 7, 1)
	insert("failed", from, nil, nil, nil, nil)
	insert("completed", from, 10, nil, 1, 0)
	insert("failed", from, 1, 1, 1, -1)
	insert("completed", from, 1, 0, 4, 1)
	metrics := NewSQLRepository(coredb.NewFromPrimary(db))
	observed, err := metrics.Aggregate(t.Context(), from, to)
	require.NoError(t, err)
	require.Equal(t, int64(6), observed.TerminalExecutions)
	require.Equal(t, int64(4), observed.StepCount)
	require.Equal(t, int64(1), observed.FailedSteps)
	require.Equal(t, int64(1), observed.SelectorAttempts)
	require.Equal(t, int64(1), observed.FailedSelectors)
	adjacent, err := metrics.Aggregate(t.Context(), to, to.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(100), adjacent.StepCount)
}
