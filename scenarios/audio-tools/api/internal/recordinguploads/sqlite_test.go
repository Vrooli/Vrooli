package recordinguploads

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

func TestResumedUploadSealsAndStreamsBetweenCheckpointWrites(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
	dsn := filepath.Join(t.TempDir(), "recordings.db")
	db, service := openFixture(t, dsn, clock)
	owner, other := "verified-owner", "different-owner"
	key := uuid.NewString()
	chunks := [][]byte{
		bytes.Repeat([]byte("a"), ChunkBytes),
		bytes.Repeat([]byte("b"), ChunkBytes),
		bytes.Repeat([]byte("c"), 2*1024*1024+157),
	}
	total, sum := fileDigest(t, chunks)
	m, err := service.Begin(ctx, owner, key, total, sum)
	require.NoError(t, err)
	id := m.ID
	require.Equal(t, clock.Now().Add(openTTL), m.ExpiresAt)
	_, err = service.Begin(ctx, owner, key, total-1, sum)
	require.ErrorIs(t, err, ErrConflict)
	_, err = service.Get(ctx, other, id)
	require.ErrorIs(t, err, ErrNotFound)
	err = service.WithSealed(ctx, owner, id, func(Metadata, io.Reader) error {
		t.Fatal("unsealed recording reached consumer")
		return nil
	})
	require.ErrorIs(t, err, ErrUnsealed)
	_, err = service.Seal(ctx, owner, id)
	require.ErrorIs(t, err, ErrIncomplete)
	_, err = service.Append(ctx, owner, id, 0, chunks[0], sum)
	require.ErrorIs(t, err, ErrDigest)
	_, err = service.Append(ctx, owner, id, 1, chunks[1], digest(chunks[1]))
	require.ErrorIs(t, err, ErrSequence)
	_, err = service.Append(ctx, owner, id, 0, chunks[0][:10], digest(chunks[0][:10]))
	require.ErrorIs(t, err, ErrSequence)
	_, err = service.Append(ctx, other, id, 0, chunks[0], digest(chunks[0]))
	require.ErrorIs(t, err, ErrNotFound)
	_, err = service.Append(ctx, owner, id, 0, chunks[0], digest(chunks[0]))
	require.NoError(t, err)
	var ciphertext []byte
	require.NoError(t, db.QueryRowContext(ctx, `SELECT ciphertext FROM stt_recording_upload_chunks WHERE upload_id = ? AND sequence = 0`, id).Scan(&ciphertext))
	require.Greater(t, len(ciphertext), len(chunks[0]))
	require.False(t, bytes.Contains(ciphertext, chunks[0][:64]))
	require.NoError(t, db.Close())

	db, service = openFixture(t, dsn, clock)
	clock.Advance(time.Minute)
	m, err = service.Begin(ctx, owner, key, total, sum)
	require.NoError(t, err)
	require.Equal(t, id, m.ID)
	require.EqualValues(t, ChunkBytes, m.Received)
	require.EqualValues(t, 1, m.NextSequence)
	require.Equal(t, clock.Now().Add(openTTL-time.Minute), m.ExpiresAt)
	_, err = service.Append(ctx, owner, id, 0, chunks[1], digest(chunks[1]))
	require.ErrorIs(t, err, ErrConflict)
	retried, err := service.Append(ctx, owner, id, 0, chunks[0], digest(chunks[0]))
	require.NoError(t, err)
	require.Equal(t, m, retried)
	for i := 1; i < len(chunks); i++ {
		_, err = service.Append(ctx, owner, id, int32(i), chunks[i], digest(chunks[i]))
		require.NoError(t, err)
	}
	m, err = service.Seal(ctx, owner, id)
	require.NoError(t, err)
	require.True(t, m.Sealed)
	require.Equal(t, total, m.Received)
	require.Equal(t, clock.Now().Add(sealedTTL), m.ExpiresAt)
	clock.Advance(time.Minute)
	retried, err = service.Seal(ctx, owner, id)
	require.NoError(t, err)
	require.Equal(t, m, retried)
	retried, err = service.Append(ctx, owner, id, 2, chunks[2], digest(chunks[2]))
	require.NoError(t, err)
	require.Equal(t, m, retried)
	_, err = service.Append(ctx, owner, id, 3, chunks[2], digest(chunks[2]))
	require.ErrorIs(t, err, ErrSequence)
	err = service.WithSealed(ctx, other, id, func(Metadata, io.Reader) error {
		t.Fatal("another owner's recording reached consumer")
		return nil
	})
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, db.Close())
	db, service = openFixture(t, dsn, clock)
	_, err = db.ExecContext(ctx, `CREATE TABLE checkpoints (position INTEGER NOT NULL)`)
	require.NoError(t, err)
	readBack := sha256.New()
	err = service.WithSealed(ctx, owner, id, func(got Metadata, reader io.Reader) error {
		require.Equal(t, m, got)
		var position int64
		for _, chunk := range chunks {
			n, err := io.CopyN(readBack, reader, int64(len(chunk)))
			if err != nil {
				return err
			}
			position += n
			// This runs against the same single-connection database as reads.
			if _, err := db.ExecContext(ctx, `INSERT INTO checkpoints (position) VALUES (?)`, position); err != nil {
				return err
			}
		}
		_, err := io.Copy(readBack, reader)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, sum, readBack.Sum(nil))
	var checkpoint int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT max(position) FROM checkpoints`).Scan(&checkpoint))
	require.Equal(t, total, checkpoint)
	require.NoError(t, service.Delete(ctx, other, id))
	_, err = service.Get(ctx, owner, id)
	require.NoError(t, err)
	require.NoError(t, service.Delete(ctx, owner, id))
	require.NoError(t, service.Delete(ctx, owner, id))
	assertRows(t, db, 0, 0)
}

func TestDigestFailureAndEncryptedChunkBinding(t *testing.T) {
	ctx := context.Background()
	db, service := openFixture(t, filepath.Join(t.TempDir(), "recordings.db"), schedule.System())
	payload := []byte("local audio")
	otherPayload := []byte("other audio")
	m, err := service.Begin(ctx, "owner", uuid.NewString(), int64(len(payload)), digest(otherPayload))
	require.NoError(t, err)
	_, err = service.Append(ctx, "owner", m.ID, 0, payload, digest(payload))
	require.NoError(t, err)
	_, err = service.Seal(ctx, "owner", m.ID)
	require.ErrorIs(t, err, ErrDigest)
	unsealed, err := service.Get(ctx, "owner", m.ID)
	require.NoError(t, err)
	require.False(t, unsealed.Sealed)

	sealed, err := service.Begin(ctx, "owner", uuid.NewString(), int64(len(payload)), digest(payload))
	require.NoError(t, err)
	_, err = service.Append(ctx, "owner", sealed.ID, 0, payload, digest(payload))
	require.NoError(t, err)
	_, err = service.Seal(ctx, "owner", sealed.ID)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `UPDATE stt_recording_upload_chunks SET ciphertext =
		(SELECT ciphertext FROM stt_recording_upload_chunks WHERE upload_id = ?)
		WHERE upload_id = ?`, m.ID, sealed.ID)
	require.NoError(t, err)
	err = service.WithSealed(ctx, "owner", sealed.ID, func(_ Metadata, r io.Reader) error {
		n, err := io.Copy(io.Discard, r)
		require.Zero(t, n, "a ciphertext substituted from another upload escaped authentication")
		return err
	})
	require.Error(t, err)
}

func TestConcurrentReservationAndExpiry(t *testing.T) {
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
	db, service := openFixture(t, filepath.Join(t.TempDir(), "recordings.db"), clock)

	var group sync.WaitGroup
	results := make(chan error, 8)
	for range cap(results) {
		group.Go(func() {
			_, err := service.Begin(ctx, "owner", uuid.NewString(), MaxBytes, make([]byte, 32))
			results <- err
		})
	}
	group.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrCapacity)
		}
	}
	require.Equal(t, 2, successes)
	for _, owner := range []string{"owner-2", "owner-3"} {
		_, err := service.Begin(ctx, owner, uuid.NewString(), MaxBytes, make([]byte, 32))
		require.NoError(t, err)
	}
	_, err := service.Begin(ctx, "owner-4", uuid.NewString(), 1, make([]byte, 32))
	require.ErrorIs(t, err, ErrCapacity)
	clock.Advance(openTTL)
	payload := []byte("one")
	m, err := service.Begin(ctx, "owner", uuid.NewString(), int64(len(payload)), digest(payload))
	require.NoError(t, err)
	assertRows(t, db, 1, 0)
	_, err = service.Append(ctx, "owner", m.ID, 0, payload, digest(payload))
	require.NoError(t, err)
	_, err = service.Seal(ctx, "owner", m.ID)
	require.NoError(t, err)
	clock.Advance(sealedTTL)
	_, err = service.Get(ctx, "owner", m.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, service.SweepExpired(ctx))
	assertRows(t, db, 0, 0)
}

func TestCountLimitAndInterruptedRead(t *testing.T) {
	ctx := context.Background()
	db, service := openFixture(t, filepath.Join(t.TempDir(), "recordings.db"), schedule.System())
	owner := "buyer"
	for range maxOwnerCount - 1 {
		_, err := service.Begin(ctx, owner, uuid.NewString(), 1, make([]byte, 32))
		require.NoError(t, err)
	}
	chunks := [][]byte{make([]byte, ChunkBytes), []byte("final")}
	total, sum := fileDigest(t, chunks)
	m, err := service.Begin(ctx, owner, uuid.NewString(), total, sum)
	require.NoError(t, err)
	_, err = service.Begin(ctx, owner, uuid.NewString(), 1, make([]byte, 32))
	require.ErrorIs(t, err, ErrCapacity)
	for i, chunk := range chunks {
		_, err := service.Append(ctx, owner, m.ID, int32(i), chunk, digest(chunk))
		require.NoError(t, err)
	}
	_, err = service.Seal(ctx, owner, m.ID)
	require.NoError(t, err)
	err = service.WithSealed(ctx, owner, m.ID, func(_ Metadata, reader io.Reader) error {
		_, err := io.CopyN(io.Discard, reader, ChunkBytes)
		require.NoError(t, err)
		require.NoError(t, service.Delete(ctx, owner, m.ID))
		_, err = io.Copy(io.Discard, reader)
		return err
	})
	require.ErrorIs(t, err, errCorrupt)
	assertRows(t, db, maxOwnerCount-1, 0)
}

func openFixture(t *testing.T, dsn string, clock schedule.Clock) (*database.RoutedDB, *Service) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(Schema)))
	repository, err := NewSQLite(db, bytes.Repeat([]byte{23}, 32))
	require.NoError(t, err)
	return db, New(repository, clock)
}

func fileDigest(t *testing.T, chunks [][]byte) (int64, []byte) {
	t.Helper()
	h := sha256.New()
	var total int64
	for _, chunk := range chunks {
		n, err := h.Write(chunk)
		require.NoError(t, err)
		total += int64(n)
	}
	return total, h.Sum(nil)
}

func digest(payload []byte) []byte {
	sum := sha256.Sum256(payload)
	return sum[:]
}

func assertRows(t *testing.T, db *database.RoutedDB, uploads, chunks int) {
	t.Helper()
	var gotUploads, gotChunks int
	err := db.QueryRowContext(context.Background(), `SELECT
		(SELECT count(*) FROM stt_recording_uploads),
		(SELECT count(*) FROM stt_recording_upload_chunks)`).Scan(&gotUploads, &gotChunks)
	require.NoError(t, err)
	require.Equal(t, uploads, gotUploads)
	require.Equal(t, chunks, gotChunks)
}

func TestExpiryWorkerReclaimsAfterRestart(t *testing.T) {
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
	dsn := filepath.Join(t.TempDir(), "recordings.db")
	db, service := openFixture(t, dsn, clock)
	payload := []byte("interrupted upload")
	m, err := service.Begin(ctx, "owner", uuid.NewString(), int64(len(payload)), digest(payload))
	require.NoError(t, err)
	_, err = service.Append(ctx, "owner", m.ID, 0, payload, digest(payload))
	require.NoError(t, err)
	require.NoError(t, db.Close())
	clock.Advance(openTTL)
	db, service = openFixture(t, dsn, clock)
	failures := make(chan error, 1)
	stop := service.StartExpirySweep(ctx, func(err error) {
		select {
		case failures <- err:
		default:
		}
	})
	defer stop()
	require.Eventually(t, func() bool {
		var count int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM stt_recording_upload_chunks`).Scan(&count)
		return err == nil && count == 0
	}, time.Second, 10*time.Millisecond)
	require.Empty(t, failures)
	assertRows(t, db, 0, 0)
}
