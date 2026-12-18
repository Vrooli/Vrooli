package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

func TestBackgroundSchedulePreviewRejectsInvalidStoredInput(t *testing.T) {
	for _, test := range []struct {
		name    string
		horizon string
	}{
		{"past admitted horizon", "91"},
		{"unrepresentable horizon", "9223372036854775808"},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace, private, queue, logger := previewJobsFixture(t)
			ctx := t.Context()
			_, err := queue.ExecContext(ctx, schedulePreviewJobsSchema)
			require.NoError(t, err)
			id, key := uuid.NewString(), uuid.NewString()
			now := time.Now()
			input := fmt.Sprintf(`{"LocalDate":%q,"StartMinutes":0,"WorkItemIDs":["work-1"],"HorizonDays":%s}`, tuesday, test.horizon)
			_, err = queue.ExecContext(ctx, `INSERT INTO calendar_schedule_preview_jobs
				(id,owner_key,owner_subject,request_key,input_json,state,created_at,expires_at)
				VALUES(?,?,?,?,?,'queued',?,?)`, id, "owner", "owner", key, input, now.Unix(), now.Add(time.Hour).Unix())
			require.NoError(t, err)

			jobs, err := NewSchedulePreviewJobs(ctx, queue, previewWorkspaceFixture{db: private}, schedule.System(), logger)
			require.NoError(t, err)
			t.Cleanup(jobs.Close)
			var state string
			require.Eventually(t, func() bool {
				err := queue.QueryRowContext(ctx, `SELECT state FROM calendar_schedule_preview_jobs WHERE id=?`, id).Scan(&state)
				return err == nil && (state == "ready" || state == "failed")
			}, 5*time.Second, 10*time.Millisecond)
			require.Equal(t, "failed", state)
			var count int
			require.NoError(t, workspace.QueryRow(`SELECT COUNT(*) FROM schedule_proposals`).Scan(&count))
			require.Zero(t, count)

			started, err := jobs.Start(ctx, "owner", "owner", uuid.NewString(),
				SchedulePreviewInput{LocalDate: tuesday, WorkItemIDs: []string{"work-1"}})
			require.NoError(t, err)
			var ready SchedulePreviewJob
			require.Eventually(t, func() bool {
				ready, err = jobs.Get(ctx, "owner", started.ID)
				return err == nil && ready.State == "ready"
			}, 5*time.Second, 10*time.Millisecond)
			require.NotNil(t, ready.Proposal)
			require.Equal(t, tuesday, ready.Proposal.HorizonEnd)
		})
	}
}

func TestBackgroundSchedulePreviewRejectsInvalidStoredProgress(t *testing.T) {
	_, private, queue, logger := previewJobsFixture(t)
	ctx := t.Context()
	jobs, err := NewSchedulePreviewJobs(ctx, queue, previewWorkspaceFixture{db: private}, schedule.System(), logger)
	require.NoError(t, err)
	t.Cleanup(jobs.Close)
	input := SchedulePreviewInput{LocalDate: tuesday, WorkItemIDs: []string{"work-1"}}
	payload, err := json.Marshal(input)
	require.NoError(t, err)
	id, key := uuid.NewString(), uuid.NewString()
	now := time.Now()
	_, err = queue.ExecContext(ctx, `INSERT INTO calendar_schedule_preview_jobs
		(id,owner_key,owner_subject,request_key,input_json,state,completed,created_at,expires_at)
		VALUES(?,?,?,?,?,'canceled',4294967297,?,?)`, id, "owner", "owner", key, string(payload), now.Unix(), now.Add(time.Hour).Unix())
	require.NoError(t, err)
	_, getErr := jobs.Get(ctx, "owner", id)
	_, replayErr := jobs.Start(ctx, "owner", "owner", key, input)
	require.ErrorIs(t, getErr, ErrInvalidCalendarData{Field: "schedule preview progress"})
	require.ErrorIs(t, replayErr, ErrInvalidCalendarData{Field: "schedule preview progress"})
}

func TestApplyScheduleRejectsInvalidStoredProposalSetup(t *testing.T) {
	db, service, _ := setupScheduleTest(t)
	ctx := t.Context()
	proposal, err := service.PreviewSchedule(ctx, SchedulePreviewInput{LocalDate: tuesday, WorkItemIDs: []string{"work-1"}})
	require.NoError(t, err)
	require.Equal(t, "feasible", proposal.State)
	_, err = db.ExecContext(ctx, `INSERT INTO schedule_proposal_setup(placement_id,setup_minutes)
		SELECT id,9223372036854775807 FROM schedule_proposal_placements WHERE proposal_id=?`, proposal.ID)
	require.NoError(t, err)
	_, err = service.ApplyScheduleProposal(ctx, ApplyScheduleProposalInput{ProposalID: proposal.ID, ExpectedRevision: proposal.BaseRevision, IdempotencyKey: "apply-invalid"})
	require.ErrorIs(t, err, ErrInvalidCalendarData{Field: "proposal placement interval"})
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM calendar_allocations`).Scan(&count))
	require.Zero(t, count)
}

type previewWorkspaceFixture struct {
	db          *database.RoutedDB
	before      func(context.Context) error
	beforeWrite func(*database.RoutedDB) error
	after       func(error) error
}

func (f previewWorkspaceFixture) WithExistingWorkspace(ctx context.Context, owner string, fn func(*database.RoutedDB) error) error {
	if owner != "owner" {
		return errors.New("unexpected workspace")
	}
	if f.before != nil {
		if err := f.before(ctx); err != nil {
			return err
		}
	}
	return fn(f.db)
}

func (f previewWorkspaceFixture) WithBackgroundWorkspace(_ context.Context, owner string, fn func(*database.RoutedDB) error) error {
	if owner != "owner" {
		return errors.New("unexpected workspace")
	}
	if f.beforeWrite != nil {
		if err := f.beforeWrite(f.db); err != nil {
			return err
		}
	}
	err := fn(f.db)
	if f.after != nil {
		return f.after(err)
	}
	return err
}

func previewJobsFixture(t *testing.T) (*sql.DB, *database.RoutedDB, *sql.DB, *log.Logger) {
	t.Helper()
	workspace, _, _ := setupScheduleTest(t)
	var index int
	var table, filename string
	require.NoError(t, workspace.QueryRow(`PRAGMA database_list`).Scan(&index, &table, &filename))
	private, err := database.Open(t.Context(), database.Config{Driver: database.DriverSQLite, DSN: filename})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, private.Close()) })
	queue, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "queue.db"))
	require.NoError(t, err)
	queue.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, queue.Close()) })
	return workspace, private, queue, log.New(io.Discard, "", 0)
}

func TestBackgroundScheduleProposalRestartsAfterCommitAndAcceptsExplicitSelection(t *testing.T) {
	workspace, private, queue, logger := previewJobsFixture(t)
	ctx := eventOwnerContext("owner")
	// Stage the process loss after the exact proposal is in private storage,
	// before the job can publish its ready state in the routing database.
	boot, stop := context.WithCancel(t.Context())
	defer stop()
	computed := make(chan struct{})
	worker := previewWorkspaceFixture{db: private, after: func(err error) error {
		if err == nil {
			close(computed)
			<-boot.Done()
		}
		return err
	}}
	first, err := NewSchedulePreviewJobs(boot, queue, worker, schedule.System(), logger)
	require.NoError(t, err)
	t.Cleanup(first.Close)

	require.NoError(t, seedProposalJobWork(workspace, 210))
	request := SchedulePreviewInput{LocalDate: tuesday, StartMinutes: 540, HorizonDays: 30, WorkItemIDs: make([]string, 210)}
	for i := range request.WorkItemIDs {
		request.WorkItemIDs[i] = fmt.Sprintf("job-%03d", i)
	}
	key := uuid.NewString()
	started, err := first.Start(ctx, "owner", "owner", key, request)
	require.NoError(t, err)
	require.Equal(t, "queued", started.State)
	select {
	case <-computed:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not persist the proposal")
	}
	running, err := first.Get(ctx, "owner", started.ID)
	require.NoError(t, err)
	require.Equal(t, "running", running.State)
	require.Equal(t, 210, running.Completed)
	original, applied, err := readSchedulePreviewReceipt(ctx, workspace, started.ID)
	require.NoError(t, err)
	require.False(t, applied)
	require.Len(t, original.Placements, 210)
	require.Equal(t, "2026-12-30", original.HorizonEnd)
	stop()
	first.Close()

	replacement, err := NewSchedulePreviewJobs(t.Context(), queue, previewWorkspaceFixture{db: private}, schedule.System(), logger)
	require.NoError(t, err)
	t.Cleanup(replacement.Close)
	require.Eventually(t, func() bool {
		j, err := replacement.Get(ctx, "owner", started.ID)
		return err == nil && j.State == "ready"
	}, 5*time.Second, 10*time.Millisecond)
	replay, err := replacement.Start(ctx, "owner", "owner", key, request)
	require.NoError(t, err)
	require.Equal(t, started.ID, replay.ID)
	require.Equal(t, original, *replay.Proposal)
	for i, row := range replay.Proposal.Placements {
		require.Equal(t, request.WorkItemIDs[i], row.WorkItemID)
	}
	var count int
	require.NoError(t, workspace.QueryRow(`SELECT COUNT(*) FROM schedule_proposals`).Scan(&count))
	require.Equal(t, 1, count)
	_, err = replacement.Get(ctx, "other", started.ID)
	require.ErrorIs(t, err, ErrSchedulePreviewJobMissing)
	changed := request
	changed.StartMinutes++
	_, err = replacement.Start(ctx, "owner", "owner", key, changed)
	require.ErrorAs(t, err, new(ErrScheduleCommandConflict))

	service := NewService(NewSQLiteRepository(workspace, schedule.System()))
	before, err := service.ListRange(ctx, request.LocalDate, original.HorizonEnd)
	require.NoError(t, err)
	require.Empty(t, before.Allocations)
	body := ApplyScheduleProposalInput{ProposalID: original.ID, ExpectedRevision: original.BaseRevision,
		IdempotencyKey: "accept-two", SelectedWorkItemIDs: []string{request.WorkItemIDs[0], request.WorkItemIDs[209]}}
	allocations, err := service.ApplyScheduleProposal(ctx, body)
	require.NoError(t, err)
	require.Len(t, allocations, 2)
	require.NotEqual(t, allocations[0].LocalDate, allocations[1].LocalDate)
	_, err = replacement.Cancel(ctx, "owner", started.ID)
	require.ErrorAs(t, err, new(ErrProposalAlreadyApplied))
	replayedAllocations, err := service.ApplyScheduleProposal(ctx, body)
	require.NoError(t, err)
	require.Equal(t, allocations, replayedAllocations)
	_, err = replacement.Get(ctx, "owner", "")
	require.ErrorIs(t, err, ErrSchedulePreviewJobMissing)
	_, err = service.UndoProposal(ctx, UndoProposalInput{ProposalID: original.ID, IdempotencyKey: "undo-two"})
	require.NoError(t, err)
	after, err := service.ListRange(ctx, request.LocalDate, original.HorizonEnd)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

// [REQ:PLAN-P0-007] T08 discard revokes a ready draft without accepting its allocations.
func TestBackgroundScheduleProposalDiscardRevokesReadyDraftAndSurvivesPublicationLoss(t *testing.T) {
	workspace, private, queue, logger := previewJobsFixture(t)
	ctx := t.Context()
	jobWorker, err := NewSchedulePreviewJobs(ctx, queue, previewWorkspaceFixture{db: private}, schedule.System(), logger)
	require.NoError(t, err)
	t.Cleanup(jobWorker.Close)
	request := SchedulePreviewInput{LocalDate: tuesday, StartMinutes: 540, HorizonDays: 30, WorkItemIDs: []string{"work-1"},
		WorkPolicies: []ScheduleWorkPolicy{{WorkItemID: "work-1", MinimumChunkMinutes: 15, SetupMinutes: 5}}}
	key := uuid.NewString()
	started, err := jobWorker.Start(ctx, "owner", "owner", key, request)
	require.NoError(t, err)
	var ready SchedulePreviewJob
	require.Eventually(t, func() bool {
		ready, err = jobWorker.Get(ctx, "owner", started.ID)
		return err == nil && ready.State == "ready"
	}, 5*time.Second, 10*time.Millisecond)
	require.NotNil(t, ready.Proposal)
	require.Equal(t, 5, ready.Proposal.Placements[0].SetupMinutes)
	_, err = jobWorker.Cancel(ctx, "other", started.ID)
	require.ErrorIs(t, err, ErrSchedulePreviewJobMissing)

	// Interrupt publication after the private discard commits.
	require.NoError(t, discardSchedulePreviewReceipt(ctx, private, started.ID))
	for _, id := range []string{"", started.ID} {
		canceled, err := jobWorker.Get(ctx, "owner", id)
		require.NoError(t, err)
		require.Equal(t, "canceled", canceled.State)
		require.Nil(t, canceled.Proposal)
	}
	service := NewService(NewSQLiteRepository(workspace, schedule.System()))
	_, err = service.ApplyScheduleProposal(ctx, ApplyScheduleProposalInput{ProposalID: ready.Proposal.ID,
		ExpectedRevision: ready.Proposal.BaseRevision, IdempotencyKey: "late-accept"})
	require.ErrorAs(t, err, new(ErrProposalNotFound))
	canceled, err := jobWorker.Cancel(ctx, "owner", started.ID)
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.State)
	replayed, err := jobWorker.Start(ctx, "owner", "owner", key, request)
	require.NoError(t, err)
	require.Equal(t, canceled, replayed)
	for _, table := range []string{"schedule_proposals", "schedule_proposal_placements", "schedule_proposal_setup",
		"calendar_schedule_proposal_days", "calendar_proposal_days", "calendar_proposal_inputs", "calendar_proposal_policy_revisions"} {
		var count int
		require.NoError(t, workspace.QueryRow(`SELECT COUNT(*) FROM `+table).Scan(&count))
		require.Zero(t, count, table)
	}
}

func seedProposalJobWork(db *sql.DB, count int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range count {
		id := fmt.Sprintf("job-%03d", i)
		if _, err := tx.Exec(`INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
			VALUES(?,?,15,15,'2026-11-30T09:00:00Z','2026-11-30T09:00:00Z')`, id, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func TestBackgroundScheduleProposalCancelsRunningAndQueuedJobs(t *testing.T) {
	workspace, private, queue, logger := previewJobsFixture(t)
	entered, interrupted := make(chan struct{}), make(chan struct{})
	worker := previewWorkspaceFixture{db: private, before: func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		close(interrupted)
		return ctx.Err()
	}}
	jobs, err := NewSchedulePreviewJobs(t.Context(), queue, worker, schedule.System(), logger)
	require.NoError(t, err)
	t.Cleanup(jobs.Close)
	ctx := t.Context()
	request := SchedulePreviewInput{LocalDate: tuesday, HorizonDays: 29, WorkItemIDs: []string{"work-1"}}
	idempotency := uuid.NewString()
	active, err := jobs.Start(ctx, "owner", "owner", idempotency, request)
	require.NoError(t, err)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	_, err = jobs.Start(ctx, "owner", "owner", uuid.NewString(), request)
	require.ErrorIs(t, err, ErrSchedulePreviewJobsBusy)
	waiting, err := jobs.Start(ctx, "other", "other", uuid.NewString(), request)
	require.NoError(t, err)
	require.Equal(t, "queued", waiting.State)
	_, err = jobs.Cancel(ctx, "owner", waiting.ID)
	require.ErrorIs(t, err, ErrSchedulePreviewJobMissing)
	canceled, err := jobs.Cancel(ctx, "other", waiting.ID)
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.State)
	canceled, err = jobs.Cancel(ctx, "owner", active.ID)
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.State)
	select {
	case <-interrupted:
	case <-time.After(5 * time.Second):
		t.Fatal("running solver was not interrupted")
	}
	replay, err := jobs.Start(ctx, "owner", "owner", idempotency, request)
	require.NoError(t, err)
	require.Equal(t, canceled, replay)
	var count int
	require.NoError(t, workspace.QueryRow(`SELECT COUNT(*) FROM schedule_proposals`).Scan(&count))
	require.Zero(t, count)
}

func TestBackgroundSchedulePreviewRejectsChangeDuringSnapshot(t *testing.T) {
	workspace, private, queue, logger := previewJobsFixture(t)
	ctx := t.Context()
	worker := previewWorkspaceFixture{db: private, beforeWrite: func(db *database.RoutedDB) error {
		_, err := db.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision+1 WHERE id='default'`)
		return err
	}}
	jobs, err := NewSchedulePreviewJobs(ctx, queue, worker, schedule.System(), logger)
	require.NoError(t, err)
	t.Cleanup(jobs.Close)
	started, err := jobs.Start(ctx, "owner", "owner", uuid.NewString(),
		SchedulePreviewInput{LocalDate: tuesday, HorizonDays: 29, WorkItemIDs: []string{"work-1"}})
	require.NoError(t, err)
	var result SchedulePreviewJob
	require.Eventually(t, func() bool {
		result, err = jobs.Get(ctx, "owner", started.ID)
		return err == nil && result.State == "failed"
	}, 5*time.Second, 10*time.Millisecond)
	require.Contains(t, result.Failure, "schedule changed")
	require.Nil(t, result.Proposal)
	var count int
	require.NoError(t, workspace.QueryRow(`SELECT COUNT(*) FROM schedule_proposals`).Scan(&count))
	require.Zero(t, count)
}
