package recordinguploads

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

type sealChunkBarrier struct {
	chunkCodec
	ctx     context.Context
	binding []byte
	entered chan chan struct{}
}

func (b *sealChunkBarrier) OpenWithAAD(ciphertext, associatedData []byte) ([]byte, error) {
	if bytes.Equal(b.binding, associatedData) {
		release := make(chan struct{})
		select {
		case b.entered <- release:
		case <-b.ctx.Done():
			return nil, b.ctx.Err()
		}
		select {
		case <-release:
		case <-b.ctx.Done():
			return nil, b.ctx.Err()
		}
	}
	return b.chunkCodec.OpenWithAAD(ciphertext, associatedData)
}

func barrierAtChunk(ctx context.Context, service *Service, owner string, meta Metadata, sequence int32) *sealChunkBarrier {
	repo := service.repo.(*SQLite)
	codec := &sealChunkBarrier{chunkCodec: repo.codec, ctx: ctx, binding: binding(owner, meta.ID, sequence), entered: make(chan chan struct{})}
	repo.codec = codec
	return codec
}

func (b *sealChunkBarrier) reached(t *testing.T) chan struct{} {
	t.Helper()
	select {
	case release := <-b.entered:
		return release
	case <-b.ctx.Done():
		t.Fatal("seal did not reach the requested authenticated chunk")
		return nil
	}
}

type sealOutcome struct {
	metadata Metadata
	err      error
}

func startSeal(ctx context.Context, service *Service, owner, id string) <-chan sealOutcome {
	outcome := make(chan sealOutcome, 1)
	go func() {
		metadata, err := service.Seal(ctx, owner, id)
		outcome <- sealOutcome{metadata: metadata, err: err}
	}()
	return outcome
}

func stageCompleteUpload(t *testing.T, ctx context.Context, service *Service, owner, key string) Metadata {
	t.Helper()
	chunks := [][]byte{bytes.Repeat([]byte{17}, ChunkBytes), []byte("last frame")}
	total, checksum := fileDigest(t, chunks)
	meta, err := service.Begin(ctx, owner, key, total, checksum)
	require.NoError(t, err)
	for index, chunk := range chunks {
		meta, err = service.Append(ctx, owner, meta.ID, int32(index), chunk, digest(chunk))
		require.NoError(t, err)
	}
	return meta
}

func TestSealVerificationReleasesConnectionAndKeepsFirstPublication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
	db, service := openFixture(t, filepath.Join(t.TempDir(), "recordings.db"), clock)
	const owner = "owner"
	meta := stageCompleteUpload(t, ctx, service, owner, uuid.NewString())
	barrier := barrierAtChunk(ctx, service, owner, meta, 1)

	first := startSeal(ctx, service, owner, meta.ID)
	releaseFirst := barrier.reached(t)
	require.Zero(t, db.Primary().Stats().InUse, "the only connection must be free during authenticated verification")
	waitCtx, stopWait := context.WithTimeout(ctx, 25*time.Millisecond)
	defer stopWait()
	waiting := startSeal(waitCtx, service, owner, meta.ID)
	select {
	case release := <-barrier.entered:
		close(release)
		t.Fatal("one repository ran simultaneous full-upload verification")
	case result := <-waiting:
		require.ErrorIs(t, result.err, context.DeadlineExceeded)
	}
	// A different owner's durable upload write completes before the seal
	// returns. An unsealed upload still cannot be attached to any job.
	other, err := service.Begin(ctx, "other", uuid.NewString(), 1, digest([]byte{0}))
	require.NoError(t, err)
	_, err = service.Append(ctx, "other", other.ID, 0, []byte{0}, digest([]byte{0}))
	require.NoError(t, err)
	_, err = service.Seal(ctx, "other", meta.ID)
	require.ErrorIs(t, err, ErrNotFound)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	err = HoldForJob(ctx, tx, owner, meta.ID, uuid.NewString(), clock.Now())
	require.ErrorIs(t, err, ErrUnsealed)
	require.NoError(t, tx.Rollback())

	// An independently constructed repository can verify the same upload.
	// Only the first SQLite publication can establish the sealed expiry.
	siblingRepo, err := NewSQLite(db, bytes.Repeat([]byte{23}, 32))
	require.NoError(t, err)
	sibling := New(siblingRepo, clock)
	siblingBarrier := barrierAtChunk(ctx, sibling, owner, meta, 1)
	second := startSeal(ctx, sibling, owner, meta.ID)
	releaseSecond := siblingBarrier.reached(t)
	clock.Advance(time.Minute)
	close(releaseFirst)
	winner := <-first
	require.NoError(t, winner.err)
	require.True(t, winner.metadata.Sealed)
	require.Equal(t, clock.Now().Add(sealedTTL), winner.metadata.ExpiresAt)
	clock.Advance(time.Hour)
	close(releaseSecond)
	repeated := <-second
	require.NoError(t, repeated.err)
	require.Equal(t, winner.metadata, repeated.metadata)
	current, err := service.Seal(ctx, owner, meta.ID)
	require.NoError(t, err)
	require.Equal(t, winner.metadata, current)

	jobID := uuid.NewString()
	tx, err = db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	require.NoError(t, HoldForJob(ctx, tx, owner, meta.ID, jobID, clock.Now()))
	require.NoError(t, tx.Commit())
	clock.Advance(sealedTTL)
	require.NoError(t, service.SweepExpired(ctx))
	require.ErrorIs(t, service.Delete(ctx, owner, meta.ID), ErrHeldByJob)
	current, err = service.Get(ctx, owner, meta.ID)
	require.NoError(t, err)
	require.Equal(t, winner.metadata, current)
	_, err = service.Seal(ctx, owner, meta.ID)
	require.ErrorIs(t, err, ErrNotFound, "an active job hold must not renew the upload seal")
	tx, err = db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	require.NoError(t, FinishJobHold(ctx, tx, owner, meta.ID, jobID, true, clock.Now()))
	require.NoError(t, tx.Commit())
	current, err = service.Get(ctx, owner, meta.ID)
	require.NoError(t, err)
	require.True(t, current.Consumed)
	_, err = service.Seal(ctx, owner, meta.ID)
	require.ErrorIs(t, err, ErrNotFound, "a consumed receipt must not become a raw upload")
}

func TestSealCannotPublishAcrossRemovalOrExpiry(t *testing.T) {
	tests := []struct {
		name     string
		sequence int32
		remove   bool
		sweep    bool
	}{
		{name: "delete before reading remaining chunks", remove: true},
		{name: "delete after reading final ciphertext", sequence: 1, remove: true},
		{name: "expiry without physical sweep", sequence: 1},
		{name: "expiry and sweep between chunks", sweep: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			clock := schedule.NewFake(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
			db, service := openFixture(t, filepath.Join(t.TempDir(), "recordings.db"), clock)
			const owner = "owner"
			key := uuid.NewString()
			meta := stageCompleteUpload(t, ctx, service, owner, key)
			barrier := barrierAtChunk(ctx, service, owner, meta, test.sequence)
			outcome := startSeal(ctx, service, owner, meta.ID)
			release := barrier.reached(t)

			if test.remove {
				require.NoError(t, service.Delete(ctx, owner, meta.ID))
			} else {
				clock.Advance(openTTL)
				if test.sweep {
					require.NoError(t, service.SweepExpired(ctx))
				}
			}
			close(release)
			require.ErrorIs(t, (<-outcome).err, ErrNotFound)
			_, err := service.Get(ctx, owner, meta.ID)
			require.ErrorIs(t, err, ErrNotFound)
			if !test.remove && !test.sweep {
				var sealed bool
				require.NoError(t, db.QueryRowContext(ctx, `SELECT sealed FROM stt_recording_uploads WHERE id=?`, meta.ID).Scan(&sealed))
				require.False(t, sealed)
			}
			renewed, err := service.Begin(ctx, owner, key, meta.TotalBytes, meta.SHA256)
			require.NoError(t, err)
			require.NotEqual(t, meta.ID, renewed.ID)
			require.Zero(t, renewed.Received)
			require.False(t, renewed.Sealed)
		})
	}
}

func TestSealDistinguishesCorruptLiveUploadFromDisappearance(t *testing.T) {
	ctx := context.Background()
	db, service := openFixture(t, filepath.Join(t.TempDir(), "recordings.db"), schedule.System())
	const owner = "owner"
	meta := stageCompleteUpload(t, ctx, service, owner, uuid.NewString())
	_, err := db.ExecContext(ctx, `DELETE FROM stt_recording_upload_chunks WHERE upload_id=? AND sequence=1`, meta.ID)
	require.NoError(t, err)
	_, err = service.Seal(ctx, owner, meta.ID)
	require.ErrorIs(t, err, errCorrupt)
}
