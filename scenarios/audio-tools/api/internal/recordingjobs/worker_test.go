package recordingjobs

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWorkerKeepsCheckpointAcrossRenewalFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		recover bool
		attempt int64
	}{
		{name: "renewal recovers before lease expiry", recover: true, attempt: 1},
		{name: "lease expires and another attempt resumes", attempt: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openRecordingDB(t, filepath.Join(t.TempDir(), "recordings.db"))
			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
				defer stop()
				repository, err := NewSQLite(db, make([]byte, 32))
				require.NoError(t, err)
				_, err = db.ExecContext(ctx, `CREATE TRIGGER interrupt_recording_renewal
				BEFORE UPDATE OF lease_until_ms ON stt_recording_jobs
				WHEN OLD.status = 'running' AND NEW.status = 'running' AND OLD.attempt = 1
				AND NEW.attempt = OLD.attempt
				BEGIN SELECT RAISE(FAIL, 'test renewal interrupted'); END`)
				require.NoError(t, err)
				job, err := repository.Submit(ctx, Submission{
					ID: "recording", Owner: "owner", RequestKey: "recording",
					ModelID: "local", Request: []byte("recording"), Checkpointed: true,
				}, time.Now())
				require.NoError(t, err)

				prefix := Checkpoint{Samples: 960000, Result: []byte("saved transcript prefix")}
				complete := []byte("saved transcript prefix and remaining speech")
				continueFirst := make(chan struct{})
				firstLease := make(chan int64, 1)
				checkpointError := make(chan error, 1)
				firstInterrupted := make(chan time.Time, 1)
				renewalFailure := make(chan error, 1)
				worker := Worker{
					Repository: repository, Lease: 600 * time.Millisecond, Poll: 20 * time.Millisecond, Timeout: 4 * time.Second,
					OnError: func(err error) {
						select {
						case renewalFailure <- err:
						default:
						}
					},
					Transcribe: func(ctx context.Context, work Work) ([]byte, string) {
						if work.Attempt != 1 {
							if work.Checkpoint == nil || work.Checkpoint.Samples != prefix.Samples || !bytes.Equal(work.Checkpoint.Result, prefix.Result) {
								return nil, "checkpoint_changed"
							}
							return complete, ""
						}
						if err := repository.SaveCheckpoint(ctx, work, prefix, time.Now()); err != nil {
							checkpointError <- err
							return nil, "checkpoint_write_failed"
						}
						var expiry int64
						if err := db.QueryRowContext(ctx, "SELECT lease_until_ms FROM stt_recording_jobs WHERE id = ?", work.ID).Scan(&expiry); err != nil {
							checkpointError <- err
							return nil, "lease_read_failed"
						}
						firstLease <- expiry
						select {
						case <-ctx.Done():
							firstInterrupted <- time.Now()
							return nil, "interrupted"
						case <-continueFirst:
							return complete, ""
						}
					},
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					worker.Run(ctx)
				}()
				defer func() { stop(); <-done }()

				var expiry int64
				select {
				case expiry = <-firstLease:
				case err := <-checkpointError:
					t.Fatalf("attempt could not establish its initial checkpoint and lease: %v", err)
				case <-ctx.Done():
					t.Fatal("attempt did not save the initial checkpoint")
				}
				select {
				case err := <-renewalFailure:
					require.ErrorContains(t, err, "test renewal interrupted")
				case <-ctx.Done():
					t.Fatal("renewal fault was not exercised")
				}
				require.Less(t, time.Now().UnixMilli(), expiry, "injected renewal fault must precede expiry")
				_, err = repository.Claim(ctx, time.Now(), 600*time.Millisecond)
				require.ErrorIs(t, err, ErrNotFound, "the active attempt must still exclude another claim")
				if tc.recover {
					_, err := db.ExecContext(ctx, "DROP TRIGGER interrupt_recording_renewal")
					require.NoError(t, err)
					var renewedExpiry int64
					require.Eventually(t, func() bool {
						if db.QueryRowContext(ctx, "SELECT lease_until_ms FROM stt_recording_jobs WHERE id = ?", job.ID).Scan(&renewedExpiry) != nil {
							return false
						}
						return renewedExpiry > expiry
					}, time.Second, 10*time.Millisecond)
					require.Greater(t, renewedExpiry, expiry, "the original attempt should renew its lease")
					close(continueFirst)
				} else {
					select {
					case interruptedAt := <-firstInterrupted:
						require.GreaterOrEqual(t, interruptedAt.UnixMilli(), expiry, "failed renewal must preserve work until the lease expires")
					case <-ctx.Done():
						t.Fatal("the expired attempt was not interrupted")
					}
				}

				var final Job
				require.Eventually(t, func() bool {
					var err error
					final, err = repository.Get(ctx, "owner", job.ID)
					return err == nil && (final.Status == Completed || final.Status == Failed)
				}, 2*time.Second, 10*time.Millisecond)
				require.Equal(t, Completed, final.Status, "terminal failure: %s", final.FailureCode)
				require.Equal(t, tc.attempt, final.Attempt)
				require.Equal(t, complete, final.Result)
				t.Logf("completed on attempt %d with the transcript following the %d-sample checkpoint", final.Attempt, prefix.Samples)
			})
		})
	}
}

func TestWorkerReportsTimeoutWithAnActiveLease(t *testing.T) {
	ctx := t.Context()
	repository, err := NewSQLite(openRecordingDB(t, filepath.Join(t.TempDir(), "recordings.db")), make([]byte, 32))
	require.NoError(t, err)
	now := time.Now()
	job, err := repository.Submit(ctx, Submission{
		ID: "timeout", Owner: "owner", RequestKey: "timeout", ModelID: "local", Request: []byte("audio"),
	}, now)
	require.NoError(t, err)
	lease := 3 * time.Second
	work, err := repository.Claim(ctx, now, lease)
	require.NoError(t, err)
	worker := Worker{
		Repository: repository, Lease: lease, Poll: 10 * time.Millisecond, Timeout: 30 * time.Millisecond,
		Transcribe: func(ctx context.Context, _ Work) ([]byte, string) {
			<-ctx.Done()
			return nil, "interrupted"
		},
	}
	worker.runAttempt(ctx, work, now.Add(lease))

	final, err := repository.Get(ctx, "owner", job.ID)
	require.NoError(t, err)
	require.Equal(t, Failed, final.Status)
	require.Equal(t, "transcription_timeout", final.FailureCode)
}
