package recordingjobs

import (
	"audio-tools/internal/recordinguploads"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
)

func openRecordingDB(t *testing.T, file string) *database.RoutedDB {
	t.Helper()
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: file, MaxOpenConns: 1})
	require.NoError(t, err)
	require.NoError(t, database.EnsureSchemas(context.Background(), db.Primary(), database.SchemaProviderFunc(Schema), database.SchemaProviderFunc(recordinguploads.Schema)))
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestRepositoryReclaimsAnInterruptedJobAndFencesOldWorker(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_000, 0)
	file := filepath.Join(t.TempDir(), "recordings.db")
	first := openRecordingDB(t, file)
	r, err := NewSQLite(first, make([]byte, 32))
	require.NoError(t, err)
	input := Submission{ID: "original", Owner: "buyer", RequestKey: "op", ModelID: "small", Request: []byte("PCM")}
	job, err := r.Submit(ctx, input, now)
	require.NoError(t, err)
	require.Equal(t, Queued, job.Status)
	var stored []byte
	require.NoError(t, first.QueryRowContext(ctx, `SELECT request FROM stt_recording_jobs WHERE id = ?`, job.ID).Scan(&stored))
	require.NotContains(t, string(stored), "PCM")
	_, err = r.codec.OpenWithAAD(stored, payloadBinding("other-job", "input"))
	require.Error(t, err)
	input.ID = "retry"
	input.ModelID = "new-default"
	repeated, err := r.Submit(ctx, input, now)
	require.NoError(t, err)
	require.Equal(t, job.ID, repeated.ID)
	require.Equal(t, "small", repeated.ModelID)
	input.Request = []byte("changed")
	_, err = r.Submit(ctx, input, now)
	require.ErrorIs(t, err, ErrConflict)
	_, err = r.Get(ctx, "other", job.ID)
	require.ErrorIs(t, err, ErrNotFound)
	claim, err := r.Claim(ctx, now, time.Second)
	require.NoError(t, err)
	require.EqualValues(t, 1, claim.Attempt)
	require.NoError(t, first.Close())

	reopened := openRecordingDB(t, file)
	r, err = NewSQLite(reopened, make([]byte, 32))
	require.NoError(t, err)
	_, err = r.Claim(ctx, now.Add(time.Millisecond), time.Second)
	require.ErrorIs(t, err, ErrNotFound)
	second, err := r.Claim(ctx, now.Add(time.Second), time.Second)
	require.NoError(t, err)
	require.EqualValues(t, 2, second.Attempt)
	require.Equal(t, []byte("PCM"), second.Request)
	require.Equal(t, "small", second.ModelID)
	require.ErrorIs(t, r.Finish(ctx, claim, []byte("stale"), "", now.Add(time.Second)), ErrLeaseLost)
	require.NoError(t, r.Finish(ctx, second, []byte("timed transcript"), "", now.Add(time.Second)))
	done, err := r.Get(ctx, "buyer", job.ID)
	require.NoError(t, err)
	require.Equal(t, Completed, done.Status)
	require.Equal(t, []byte("timed transcript"), done.Result)
	require.NoError(t, reopened.QueryRowContext(ctx, `SELECT result FROM stt_recording_jobs WHERE id = ?`, job.ID).Scan(&stored))
	require.NotContains(t, string(stored), "timed transcript")
	listed, err := r.List(ctx, "buyer")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Empty(t, listed[0].Result)
}

func TestRepositoryRetryAndCancelKeepTheSelectedModelAndFenceCompletion(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_000, 0)
	r, err := NewSQLite(openRecordingDB(t, filepath.Join(t.TempDir(), "recordings.db")), make([]byte, 32))
	require.NoError(t, err)
	input := Submission{ID: "first", Owner: "buyer", RequestKey: "op", ModelID: "small", Request: []byte("PCM")}
	_, err = r.Submit(ctx, input, now)
	require.NoError(t, err)
	claim, err := r.Claim(ctx, now, time.Second)
	require.NoError(t, err)
	require.NoError(t, r.Finish(ctx, claim, nil, "local_transcription_failed", now))
	queued, err := r.Retry(ctx, input.Owner, claim.ID, now)
	require.NoError(t, err)
	require.Equal(t, Queued, queued.Status)
	claim, err = r.Claim(ctx, now, time.Second)
	require.NoError(t, err)
	require.Equal(t, input.ModelID, claim.ModelID)
	require.Equal(t, input.Request, claim.Request)
	_, err = r.Cancel(ctx, "other", claim.ID, now)
	require.ErrorIs(t, err, ErrNotFound)
	canceled, err := r.Cancel(ctx, input.Owner, claim.ID, now)
	require.NoError(t, err)
	require.Equal(t, Canceled, canceled.Status)
	require.ErrorIs(t, r.Finish(ctx, claim, []byte("stale"), "", now), ErrLeaseLost)
	_, err = r.Claim(ctx, now.Add(time.Hour), time.Second)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestWorkerStopsCanceledInferenceAndReleasesAnAttemptOnShutdown(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	r, err := NewSQLite(openRecordingDB(t, filepath.Join(t.TempDir(), "recordings.db")), make([]byte, 32))
	require.NoError(t, err)
	started := make(chan Work, 2)
	stopped := make(chan error, 2)
	// This test covers cancellation and release, not lease expiry. A short
	// lease makes the result depend on scheduler delays while the test runs
	// under the full-repository coverage instrumentation.
	worker := Worker{Repository: r, Lease: 5 * time.Second, Poll: 10 * time.Millisecond, Timeout: 2 * time.Second,
		Transcribe: func(ctx context.Context, work Work) ([]byte, string) {
			started <- work
			<-ctx.Done()
			stopped <- ctx.Err()
			return nil, "interrupted"
		}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-done
	})
	for _, id := range []string{"cancel", "resume"} {
		_, err := r.Submit(ctx, Submission{ID: id, Owner: "buyer", RequestKey: id, ModelID: "small", Request: []byte("PCM")}, time.Now())
		require.NoError(t, err)
		select {
		case work := <-started:
			require.Equal(t, id, work.ID)
		case <-time.After(time.Second):
			t.Fatal("worker did not start the queued job")
		}
		if id == "cancel" {
			_, err := r.Cancel(ctx, "buyer", id, time.Now())
			require.NoError(t, err)
		} else {
			stop()
		}
		select {
		case err := <-stopped:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(3 * time.Second):
			t.Fatal("inference did not stop")
		}
	}
	<-done
	resumed, err := r.Claim(context.Background(), time.Now(), time.Second)
	require.NoError(t, err)
	require.Equal(t, "resume", resumed.ID)
	require.EqualValues(t, 2, resumed.Attempt)
}
