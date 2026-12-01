package recordinguploads

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"audio-tools/internal/byokstore"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

const (
	maxOwnerBytes  = 2 * MaxBytes
	maxGlobalBytes = 4 * MaxBytes
	maxOwnerCount  = 4
	maxGlobalCount = 16
	uploadColumns  = "id, total_bytes, received_bytes, next_sequence, sha256, expires_at_ms, sealed, 0"
	receiptColumns = "id, total_bytes, total_bytes, next_sequence, sha256, expires_at_ms, 1, 1"
)

type chunkCodec interface {
	SealWithAAD(plaintext, associatedData []byte) ([]byte, error)
	OpenWithAAD(ciphertext, associatedData []byte) ([]byte, error)
}

type SQLite struct {
	db             *database.RoutedDB
	codec          chunkCodec
	sealVerifySlot chan struct{}
	scope          OwnerScopeKey
}

func NewSQLite(db *database.RoutedDB, localRootKey []byte) (*SQLite, error) {
	if len(localRootKey) != 32 {
		return nil, errors.New("recording uploads need a 32-byte local root key")
	}
	mac := hmac.New(sha256.New, localRootKey)
	_, _ = io.WriteString(mac, "audio-tools/recording-uploads/v1/payload")
	codec, err := byokstore.NewEncryptor(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return &SQLite{db: db, codec: codec, sealVerifySlot: make(chan struct{}, 1), scope: NewOwnerScopeKey(localRootKey)}, nil
}

func (r *SQLite) ownerScope(owner string) string { return r.scope.For(owner) }

func (r *SQLite) begin(ctx context.Context, owner, key string, total int64, digest []byte, now time.Time) (Metadata, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	// Sweep starts with a write and serializes admission across repository
	// instances before checking the aggregate reservations.
	if err := sweep(ctx, tx, now); err != nil {
		return Metadata{}, err
	}
	meta, err := readUpload(tx.QueryRowContext(ctx, `SELECT `+receiptColumns+`
		FROM stt_recording_upload_receipts WHERE owner = ? AND request_key = ?`, owner, key))
	if !errors.Is(err, ErrNotFound) {
		return commitUpload(tx, meta, matchUpload(meta, total, digest, err))
	}
	meta, err = readUpload(tx.QueryRowContext(ctx, `INSERT INTO stt_recording_uploads
		(id, owner, request_key, total_bytes, sha256, expires_at_ms)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE (SELECT count(*) FROM stt_recording_uploads) < ?
		  AND (SELECT count(*) FROM stt_recording_uploads WHERE owner = ?) < ?
		  AND (SELECT coalesce(sum(total_bytes), 0) FROM stt_recording_uploads) <= ?
		  AND (SELECT coalesce(sum(total_bytes), 0) FROM stt_recording_uploads WHERE owner = ?) <= ?
		ON CONFLICT (owner, request_key) DO NOTHING RETURNING `+uploadColumns,
		uuid.NewString(), owner, key, total, digest, now.Add(openTTL).UnixMilli(),
		maxGlobalCount, owner, maxOwnerCount, maxGlobalBytes-total, owner, maxOwnerBytes-total))
	if errors.Is(err, ErrNotFound) {
		meta, err = readUpload(tx.QueryRowContext(ctx, `SELECT `+uploadColumns+`
			FROM stt_recording_uploads WHERE owner = ? AND request_key = ?`, owner, key))
		if errors.Is(err, ErrNotFound) {
			return Metadata{}, ErrCapacity
		}
		err = matchUpload(meta, total, digest, err)
	}
	return commitUpload(tx, meta, err)
}

func matchUpload(meta Metadata, total int64, digest []byte, err error) error {
	if err == nil && (meta.TotalBytes != total || !bytes.Equal(meta.SHA256, digest)) {
		return ErrConflict
	}
	return err
}

func (r *SQLite) get(ctx context.Context, owner, id string, now time.Time) (Metadata, error) {
	meta, err := readUpload(r.db.QueryRowContext(ctx, `SELECT `+uploadColumns+`
		FROM stt_recording_uploads WHERE owner = ? AND id = ? AND (expires_at_ms > ?
		OR EXISTS (SELECT 1 FROM stt_recording_upload_job_holds WHERE upload_id = id AND active = 1))`, owner, id, now.UnixMilli()))
	if !errors.Is(err, ErrNotFound) {
		return meta, err
	}
	return readUpload(r.db.QueryRowContext(ctx, `SELECT `+receiptColumns+`
		FROM stt_recording_upload_receipts WHERE owner = ? AND id = ? AND expires_at_ms > ?`, owner, id, now.UnixMilli()))
}

func (r *SQLite) appendChunk(ctx context.Context, owner, id string, seq int32, data []byte, now time.Time) (Metadata, error) {
	tx, meta, err := r.lock(ctx, owner, id, now)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()

	if seq < meta.NextSequence {
		var stored []byte
		err := tx.QueryRowContext(ctx, `SELECT ciphertext FROM stt_recording_upload_chunks
			WHERE upload_id = ? AND sequence = ?`, id, seq).Scan(&stored)
		if err != nil {
			return Metadata{}, err
		}
		original, err := r.codec.OpenWithAAD(stored, binding(owner, id, seq))
		if err != nil {
			return Metadata{}, err
		}
		if !bytes.Equal(original, data) {
			return Metadata{}, ErrConflict
		}
		return commitUpload(tx, meta, nil)
	}
	if meta.Sealed || seq != meta.NextSequence || int64(len(data)) != chunkSize(meta.TotalBytes-meta.Received) {
		return Metadata{}, ErrSequence
	}

	ciphertext, err := r.codec.SealWithAAD(data, binding(owner, id, seq))
	if err != nil {
		return Metadata{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stt_recording_upload_chunks (upload_id, sequence, ciphertext)
		VALUES (?, ?, ?)`, id, seq, ciphertext); err != nil {
		return Metadata{}, err
	}
	meta, err = readUpload(tx.QueryRowContext(ctx, `UPDATE stt_recording_uploads
		SET received_bytes = received_bytes + ?, next_sequence = next_sequence + 1 WHERE id = ?
		RETURNING `+uploadColumns, len(data), id))
	return commitUpload(tx, meta, err)
}

func liveUpload(ctx context.Context, query queryRower, owner, id string, now time.Time) (Metadata, error) {
	return readUpload(query.QueryRowContext(ctx, `SELECT `+uploadColumns+`
		FROM stt_recording_uploads WHERE owner = ? AND id = ? AND expires_at_ms > ?`, owner, id, now.UnixMilli()))
}

func (r *SQLite) seal(ctx context.Context, owner, id string, now func() time.Time) (Metadata, error) {
	meta, err := liveUpload(ctx, r.db, owner, id, now())
	if err != nil || meta.Sealed {
		return meta, err
	}
	if meta.Received != meta.TotalBytes {
		return Metadata{}, ErrIncomplete
	}

	// Keep one scan per repository without making unrelated SQLite writers
	// queue behind the decrypt and hash work.
	select {
	case r.sealVerifySlot <- struct{}{}:
		defer func() { <-r.sealVerifySlot }()
	case <-ctx.Done():
		return Metadata{}, ctx.Err()
	}
	meta, err = liveUpload(ctx, r.db, owner, id, now())
	if err != nil || meta.Sealed {
		return meta, err
	}
	if meta.Received != meta.TotalBytes {
		return Metadata{}, ErrIncomplete
	}

	// A complete upload's chunks can only disappear. Transactional append
	// cannot replace an existing chunk or add bytes after the declared total.
	// The owner-bound reader gives the connection back after each chunk query.
	digest := sha256.New()
	if _, err := io.Copy(digest, r.reader(ctx, owner, meta)); err != nil {
		if errors.Is(err, errCorrupt) {
			_, lookupErr := liveUpload(ctx, r.db, owner, id, now())
			if errors.Is(lookupErr, ErrNotFound) {
				return Metadata{}, ErrNotFound
			}
		}
		return Metadata{}, err
	}
	if !bytes.Equal(meta.SHA256, digest.Sum(nil)) {
		return Metadata{}, ErrDigest
	}
	return r.publishSeal(ctx, owner, meta, now)
}

func (r *SQLite) publishSeal(ctx context.Context, owner string, verified Metadata, now func() time.Time) (Metadata, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Metadata{}, err
	}
	defer tx.Rollback()
	publishedAt := now()
	// Acquire the writer only for publication. Keep deletion, expiry and
	// another successful seal authoritative if they won before this update.
	meta, err := readUpload(tx.QueryRowContext(ctx, `UPDATE stt_recording_uploads
		SET sealed = 1, expires_at_ms = ?
		WHERE owner = ? AND id = ? AND sealed = 0 AND expires_at_ms > ?
		AND total_bytes = ? AND received_bytes = ? AND next_sequence = ? AND sha256 = ?
		RETURNING `+uploadColumns, publishedAt.Add(sealedTTL).UnixMilli(),
		owner, verified.ID, publishedAt.UnixMilli(), verified.TotalBytes, verified.Received, verified.NextSequence, verified.SHA256))
	if errors.Is(err, ErrNotFound) {
		meta, err = liveUpload(ctx, tx, owner, verified.ID, publishedAt)
		if err == nil && (!meta.Sealed || meta.Received != verified.Received || meta.NextSequence != verified.NextSequence) {
			err = ErrConflict
		}
		err = matchUpload(meta, verified.TotalBytes, verified.SHA256, err)
	}
	return commitUpload(tx, meta, err)
}

func (r *SQLite) lock(ctx context.Context, owner, id string, now time.Time) (*sql.Tx, Metadata, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, Metadata{}, err
	}
	// Begin with a write so another writer cannot advance the sequence after
	// it is read. A plain SELECT here would require a lock upgrade in SQLite.
	meta, err := readUpload(tx.QueryRowContext(ctx, `UPDATE stt_recording_uploads
		SET received_bytes = received_bytes WHERE id = ? AND owner = ? AND expires_at_ms > ?
		RETURNING `+uploadColumns, id, owner, now.UnixMilli()))
	if err != nil {
		_ = tx.Rollback()
		return nil, Metadata{}, err
	}
	return tx, meta, nil
}

func (r *SQLite) remove(ctx context.Context, owner, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Check the hold under a write lock so deletion and job admission cannot
	// observe inconsistent ownership or retention.
	var held bool
	err = tx.QueryRowContext(ctx, `UPDATE stt_recording_uploads SET sealed = sealed
		WHERE owner = ? AND id = ? RETURNING EXISTS
		(SELECT 1 FROM stt_recording_upload_job_holds WHERE upload_id = ? AND active = 1)`, owner, id, id).Scan(&held)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM stt_recording_upload_receipts WHERE owner = ? AND id = ?`, owner, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if held {
		return ErrHeldByJob
	}
	if err := removeUpload(ctx, tx, owner, id); err != nil {
		return err
	}
	return tx.Commit()
}

func removeUpload(ctx context.Context, tx *sql.Tx, owner, id string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM stt_recording_upload_chunks WHERE upload_id IN
		(SELECT id FROM stt_recording_uploads WHERE owner = ? AND id = ?)`, owner, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM stt_recording_uploads WHERE owner = ? AND id = ?`, owner, id)
	return err
}

func (r *SQLite) sweepExpired(ctx context.Context, now time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := sweep(ctx, tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

func sweep(ctx context.Context, tx *sql.Tx, now time.Time) error {
	expires := now.UnixMilli()
	if _, err := tx.ExecContext(ctx, `DELETE FROM stt_recording_upload_chunks WHERE upload_id IN
		(SELECT id FROM stt_recording_uploads WHERE expires_at_ms <= ?
		AND NOT EXISTS (SELECT 1 FROM stt_recording_upload_job_holds WHERE upload_id = id AND active = 1))`, expires); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM stt_recording_uploads WHERE expires_at_ms <= ?
		AND NOT EXISTS (SELECT 1 FROM stt_recording_upload_job_holds WHERE upload_id = id AND active = 1)`, expires); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM stt_recording_upload_receipts WHERE expires_at_ms <= ?`, expires)
	return err
}

func (r *SQLite) withSealed(ctx context.Context, owner, id string, now time.Time, consume func(Metadata, io.Reader) error) error {
	meta, err := r.get(ctx, owner, id, now)
	if err != nil {
		return err
	}
	if meta.Consumed {
		return ErrNotFound
	}
	if !meta.Sealed {
		return ErrUnsealed
	}
	return consume(meta, r.reader(ctx, owner, meta))
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (r *SQLite) reader(ctx context.Context, owner string, meta Metadata) *io.SectionReader {
	reader := &chunkReader{
		ctx: ctx, db: r.db, codec: r.codec, owner: owner, id: meta.ID, size: meta.TotalBytes,
		sequence: -1,
	}
	return io.NewSectionReader(reader, 0, meta.TotalBytes)
}

type chunkReader struct {
	ctx      context.Context
	db       *database.RoutedDB
	codec    chunkCodec
	owner    string
	id       string
	size     int64
	mu       sync.Mutex
	sequence int32
	buffer   []byte
}

func (r *chunkReader) ReadAt(p []byte, offset int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var read int
	for len(p) != 0 {
		if err := r.ctx.Err(); err != nil {
			return read, err
		}
		if offset >= r.size {
			return read, io.EOF
		}
		sequence := int32(offset / ChunkBytes)
		if sequence != r.sequence {
			if err := r.loadChunk(sequence); err != nil {
				return read, err
			}
		}
		n := copy(p, r.buffer[offset%ChunkBytes:])
		p = p[n:]
		offset += int64(n)
		read += n
	}
	return read, nil
}

func (r *chunkReader) loadChunk(sequence int32) error {
	r.buffer = nil
	r.sequence = -1
	var ciphertext []byte
	err := r.db.QueryRowContext(r.ctx, `SELECT ciphertext FROM stt_recording_upload_chunks
		WHERE upload_id = ? AND sequence = ?`, r.id, sequence).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return errCorrupt
	}
	if err != nil {
		return err
	}
	data, err := r.codec.OpenWithAAD(ciphertext, binding(r.owner, r.id, sequence))
	if err != nil {
		return err
	}
	if int64(len(data)) != chunkSize(r.size-int64(sequence)*ChunkBytes) {
		return errCorrupt
	}
	r.buffer = data
	r.sequence = sequence
	return nil
}

func chunkSize(remaining int64) int64 { return min(remaining, ChunkBytes) }

func binding(owner, id string, seq int32) []byte {
	return fmt.Appendf(nil, "%s:%d:%s", id, seq, owner)
}

func readUpload(row *sql.Row) (Metadata, error) {
	var m Metadata
	var expires int64
	err := row.Scan(&m.ID, &m.TotalBytes, &m.Received, &m.NextSequence, &m.SHA256, &expires, &m.Sealed, &m.Consumed)
	if errors.Is(err, sql.ErrNoRows) {
		return Metadata{}, ErrNotFound
	}
	m.ExpiresAt = time.UnixMilli(expires).UTC()
	return m, err
}

func commitUpload(tx *sql.Tx, meta Metadata, err error) (Metadata, error) {
	if err != nil {
		return Metadata{}, err
	}
	return meta, tx.Commit()
}
