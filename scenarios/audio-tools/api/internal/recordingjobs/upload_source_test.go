package recordingjobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"path/filepath"
	"testing"
	"time"

	"audio-tools/internal/recordinguploads"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

func TestStagedSourceHoldProtectsRecoveryAndReleasesOnFailure(t *testing.T) {
	ctx := context.Background()
	db := openRecordingDB(t, filepath.Join(t.TempDir(), "recordings.db"))
	now := time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(now)
	key := make([]byte, 32)
	store, err := NewSQLite(db, key)
	require.NoError(t, err)
	uploadStore, err := recordinguploads.NewSQLite(db, key)
	require.NoError(t, err)
	uploads := recordinguploads.New(uploadStore, clock)
	payload := append(bytes.Repeat([]byte{0x17}, recordinguploads.ChunkBytes), []byte("fixture recording")...)
	hash := sha256.Sum256(payload)
	const owner = "buyer"
	stage := func() recordinguploads.Metadata {
		t.Helper()
		m, err := uploads.Begin(ctx, owner, uuid.NewString(), int64(len(payload)), hash[:])
		require.NoError(t, err)
		for sequence, offset := int32(0), 0; offset < len(payload); sequence, offset = sequence+1, offset+recordinguploads.ChunkBytes {
			chunk := payload[offset:min(offset+recordinguploads.ChunkBytes, len(payload))]
			chunkHash := sha256.Sum256(chunk)
			_, err = uploads.Append(ctx, owner, m.ID, sequence, chunk, chunkHash[:])
			require.NoError(t, err)
		}
		m, err = uploads.Seal(ctx, owner, m.ID)
		require.NoError(t, err)
		return m
	}
	m := stage()
	submit := func() Submission {
		return Submission{ID: uuid.NewString(), Owner: owner, RequestKey: uuid.NewString(),
			ModelID: "whisper-small", Checkpointed: true, UploadID: m.ID, Request: []byte("options")}
	}
	first := submit()
	_, err = store.Submit(ctx, first, now)
	require.NoError(t, err)
	require.ErrorIs(t, uploads.Delete(ctx, owner, m.ID), recordinguploads.ErrHeldByJob)
	clock.Advance(m.ExpiresAt.Sub(clock.Now()) + time.Second)
	require.NoError(t, uploads.SweepExpired(ctx))
	work, err := store.Claim(ctx, clock.Now(), time.Minute)
	require.NoError(t, err)
	require.Equal(t, m.ID, work.UploadID)
	require.Equal(t, owner, work.Owner)
	require.ErrorIs(t, uploads.WithJobSource(ctx, "another-owner", m.ID, work.ID,
		func(recordinguploads.Metadata, recordinguploads.Source) error { return nil }), recordinguploads.ErrNotFound)
	require.ErrorIs(t, uploads.WithJobSource(ctx, owner, m.ID, uuid.NewString(),
		func(recordinguploads.Metadata, recordinguploads.Source) error { return nil }), recordinguploads.ErrNotFound)
	var released recordinguploads.Source
	require.NoError(t, uploads.WithJobSource(ctx, owner, m.ID, work.ID, func(_ recordinguploads.Metadata, source recordinguploads.Source) error {
		released = source
		window := make([]byte, 9)
		n, err := source.ReadAt(window, int64(len(payload)-4))
		require.ErrorIs(t, err, io.EOF)
		require.Equal(t, payload[len(payload)-4:], window[:n])
		n, err = source.ReadAt(window, recordinguploads.ChunkBytes-3)
		require.NoError(t, err)
		require.Equal(t, payload[recordinguploads.ChunkBytes-3:recordinguploads.ChunkBytes+6], window[:n])
		raw, err := io.ReadAll(source)
		require.NoError(t, err)
		require.Equal(t, payload, raw)
		return nil
	}))
	_, err = released.ReadAt(make([]byte, 1), int64(len(payload)-1))
	require.ErrorIs(t, err, context.Canceled)
	require.NoError(t, store.Finish(ctx, work, nil, "local_transcription_failed", clock.Now()))
	_, err = store.Retry(ctx, owner, work.ID, clock.Now())
	require.ErrorIs(t, err, ErrUploadUnavailable)
	stillFailed, err := store.Get(ctx, owner, work.ID)
	require.NoError(t, err)
	require.Equal(t, Failed, stillFailed.Status)
	require.NoError(t, uploads.SweepExpired(ctx))
	_, err = uploads.Get(ctx, owner, m.ID)
	require.ErrorIs(t, err, recordinguploads.ErrNotFound)
	require.NoError(t, uploads.Delete(ctx, owner, m.ID))
	_, err = store.Cancel(ctx, owner, work.ID, clock.Now())
	require.NoError(t, err)

	m = stage()
	_, err = store.Submit(ctx, submit(), clock.Now())
	require.NoError(t, err)
	work, err = store.Claim(ctx, clock.Now(), time.Minute)
	require.NoError(t, err)
	require.NoError(t, store.Finish(ctx, work, nil, "local_transcription_failed", clock.Now()))
	retry, err := store.Retry(ctx, owner, work.ID, clock.Now())
	require.NoError(t, err)
	require.Equal(t, Queued, retry.Status)
	require.ErrorIs(t, uploads.Delete(ctx, owner, m.ID), recordinguploads.ErrHeldByJob)
	_, err = store.Cancel(ctx, "another-owner", retry.ID, clock.Now())
	require.ErrorIs(t, err, ErrNotFound)
	_, err = uploads.Get(ctx, owner, m.ID)
	require.NoError(t, err)
	canceled, err := store.Cancel(ctx, owner, retry.ID, clock.Now())
	require.NoError(t, err)
	require.Equal(t, Canceled, canceled.Status)
	receipt, err := uploads.Get(ctx, owner, m.ID)
	require.NoError(t, err)
	require.True(t, receipt.Consumed)
	require.ErrorIs(t, uploads.WithSealed(ctx, owner, m.ID, func(recordinguploads.Metadata, io.Reader) error {
		return nil
	}), recordinguploads.ErrNotFound)
	clock.Advance(receipt.ExpiresAt.Sub(clock.Now()))
	require.NoError(t, uploads.SweepExpired(ctx))
	_, err = uploads.Get(ctx, owner, m.ID)
	require.ErrorIs(t, err, recordinguploads.ErrNotFound)
}
