package recordingjobs

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"audio-tools/internal/recordinguploads"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

func openRetryDB(t *testing.T, busyTimeout int) *database.RoutedDB {
	t.Helper()
	path := filepath.ToSlash(filepath.Join(t.TempDir(), "retry.db"))
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(%d)", path, busyTimeout)
	ctx := t.Context()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 4})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(),
		database.SchemaProviderFunc(Schema), database.SchemaProviderFunc(recordinguploads.Schema)))
	return db
}

func TestExactSubmissionReturnsCurrentDetailsWhileAnotherWriterHoldsSQLite(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1_000, 0)
	db := openRetryDB(t, 0)
	store, err := NewSQLite(db, make([]byte, 32))
	require.NoError(t, err)
	input := Submission{ID: "original", Owner: "buyer", RequestKey: "request", ModelID: "small",
		Checkpointed: true, Request: []byte("fixture recording")}
	created, err := store.Submit(ctx, input, now)
	require.NoError(t, err)
	work, err := store.Claim(ctx, now, time.Minute)
	require.NoError(t, err)
	checkpoint := Checkpoint{Samples: 16_000, Result: []byte("partial fixture")}
	require.NoError(t, store.SaveCheckpoint(ctx, work, checkpoint, now))

	writer, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer writer.Rollback()
	_, err = writer.ExecContext(ctx, `UPDATE stt_recording_jobs SET updated_at_ms = 1 WHERE id = ?`, created.ID)
	require.NoError(t, err)
	retry := input
	retry.ID = "discarded-id"
	retry.ModelID = "" // The original automatic model is currently unavailable.
	reply, err := store.Submit(ctx, retry, now)
	require.NoError(t, err)
	require.Equal(t, created.ID, reply.ID)
	require.Equal(t, input.ModelID, reply.ModelID)
	require.Equal(t, Running, reply.Status)
	require.Equal(t, now.UTC(), reply.UpdatedAt)
	require.Equal(t, &checkpoint, reply.Checkpoint)

	for _, mutate := range []func(*Submission){
		func(s *Submission) { s.Request = []byte("changed recording") },
		func(s *Submission) { s.RequestedModelID = "other" },
		func(s *Submission) { s.Checkpointed = false },
		func(s *Submission) { s.UploadID = "different-source" },
	} {
		changed := retry
		mutate(&changed)
		_, err := store.Submit(ctx, changed, now)
		require.ErrorIs(t, err, ErrConflict)
	}
	require.NoError(t, writer.Rollback())
	require.NoError(t, store.Finish(ctx, work, []byte("final fixture"), "", now))
	reply, err = store.Submit(ctx, retry, now)
	require.NoError(t, err)
	require.Equal(t, Completed, reply.Status)
	require.Equal(t, []byte("final fixture"), reply.Result)

	other := input
	other.ID, other.Owner, other.Request = "independent-id", "other-buyer", []byte("different owner")
	reply, err = store.Submit(ctx, other, now)
	require.NoError(t, err)
	require.Equal(t, other.ID, reply.ID)
	_, err = store.Get(ctx, other.Owner, created.ID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestConcurrentFirstSubmissionsHaveOneWinnerPerOwnerRequestKey(t *testing.T) {
	for _, allowConflicts := range []bool{false, true} {
		t.Run(fmt.Sprintf("different inputs=%t", allowConflicts), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			db := openRetryDB(t, 5_000)
			store, err := NewSQLite(db, make([]byte, 32))
			require.NoError(t, err)
			now := time.Unix(1_000, 0)
			const workers = 12
			type result struct {
				job Job
				err error
			}
			start := make(chan struct{})
			results := make(chan result, workers)
			for index := range workers {
				go func() {
					input := Submission{ID: fmt.Sprintf("candidate-%d", index), Owner: "buyer", RequestKey: "shared",
						ModelID: "small", Request: []byte("same bytes"), Checkpointed: true}
					if allowConflicts && index%2 == 0 {
						input.Request = []byte("other bytes")
					}
					<-start
					job, err := store.Submit(ctx, input, now)
					results <- result{job, err}
				}()
			}
			close(start)
			var winnerID string
			var conflicts int
			for range workers {
				outcome := <-results
				if errors.Is(outcome.err, ErrConflict) {
					conflicts++
					continue
				}
				require.NoError(t, outcome.err)
				if winnerID == "" {
					winnerID = outcome.job.ID
				}
				require.Equal(t, winnerID, outcome.job.ID)
				require.NotNil(t, outcome.job.Checkpoint)
			}
			require.NotEmpty(t, winnerID)
			if allowConflicts {
				require.Equal(t, workers/2, conflicts)
			} else {
				require.Zero(t, conflicts)
			}
			jobs, err := store.List(ctx, "buyer")
			require.NoError(t, err)
			require.Len(t, jobs, 1)
			require.Equal(t, winnerID, jobs[0].ID)
		})
	}
}

func TestExactStagedSubmissionPreservesHoldAndReturnsConsumedJob(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1_000, 0)
	db := openRetryDB(t, 0)
	key := make([]byte, 32)
	store, err := NewSQLite(db, key)
	require.NoError(t, err)
	uploadStore, err := recordinguploads.NewSQLite(db, key)
	require.NoError(t, err)
	uploads := recordinguploads.New(uploadStore, schedule.NewFake(now))
	audio := []byte("private staged audio fixture")
	digest := sha256.Sum256(audio)
	const owner = "buyer"
	upload, err := uploads.Begin(ctx, owner, uuid.NewString(), int64(len(audio)), digest[:])
	require.NoError(t, err)
	_, err = uploads.Append(ctx, owner, upload.ID, 0, audio, digest[:])
	require.NoError(t, err)
	_, err = uploads.Seal(ctx, owner, upload.ID)
	require.NoError(t, err)
	input := Submission{ID: "original", Owner: owner, RequestKey: "job-request", ModelID: "small",
		Request: []byte("transcription options"), Checkpointed: true, UploadID: upload.ID}
	first, err := store.Submit(ctx, input, now)
	require.NoError(t, err)
	require.ErrorIs(t, uploads.Delete(ctx, owner, upload.ID), recordinguploads.ErrHeldByJob)

	input.ID = "new-proposed-id"
	retry, err := store.Submit(ctx, input, now)
	require.NoError(t, err)
	require.Equal(t, first, retry)
	require.ErrorIs(t, uploads.Delete(ctx, owner, upload.ID), recordinguploads.ErrHeldByJob)
	work, err := store.Claim(ctx, now, time.Minute)
	require.NoError(t, err)
	require.Equal(t, upload.ID, work.UploadID)
	require.NoError(t, store.Finish(ctx, work, []byte("completed staged fixture"), "", now))
	receipt, err := uploads.Get(ctx, owner, upload.ID)
	require.NoError(t, err)
	require.True(t, receipt.Consumed)

	retry, err = store.Submit(ctx, input, now)
	require.NoError(t, err)
	require.Equal(t, first.ID, retry.ID)
	require.Equal(t, Completed, retry.Status)
	require.Equal(t, []byte("completed staged fixture"), retry.Result)
	jobs, err := store.List(ctx, owner)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
}
