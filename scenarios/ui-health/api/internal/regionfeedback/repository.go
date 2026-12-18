// Package regionfeedback owns the private, local intake queue for UX
// correction events. The queue is a durable handoff boundary: this scenario
// does not pretend to synchronously invoke another scenario or EX1.
package regionfeedback

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var ErrIdempotencyConflict = errors.New("correction_id already exists with different event content")
var ErrOwnerCorrectionNotFound = errors.New("owner correction not found")
var ErrOwnerDigestConflict = errors.New("owner correction digest does not match")
var ErrOwnerReadRequired = errors.New("owner must read this correction before acknowledging it")
var ErrOwnerAlreadyAcknowledged = errors.New("owner correction was already acknowledged by another actor")
var ErrInvalidOwnerCursor = errors.New("invalid owner correction cursor")

type Receipt struct {
	Schema        string          `json:"schema"`
	CorrectionID  string          `json:"correction_id"`
	OwnerScenario string          `json:"owner_scenario"`
	Corpus        string          `json:"corpus"`
	Status        string          `json:"status"`
	ReceivedAt    string          `json:"received_at"`
	EventSHA256   string          `json:"event_sha256"`
	Correction    json.RawMessage `json:"correction"`
}

// OwnerReceipt records that one verified owner principal opened and explicitly
// acknowledged the exact queued event. Its fields are all local/private.
type OwnerReceipt struct {
	Schema         string          `json:"schema"`
	CorrectionID   string          `json:"correction_id"`
	OwnerScenario  string          `json:"owner_scenario"`
	EventSHA256    string          `json:"event_sha256"`
	Correction     json.RawMessage `json:"correction"`
	QueuedAt       string          `json:"queued_at"`
	AgeSeconds     int64           `json:"age_seconds"`
	ReadBy         string          `json:"read_by"`
	ReadAt         string          `json:"read_at"`
	Status         string          `json:"status"`
	AcknowledgedBy string          `json:"acknowledged_by,omitempty"`
	AcknowledgedAt string          `json:"acknowledged_at,omitempty"`
}

type OwnerCorrectionPage struct {
	Corrections []OwnerCorrection `json:"corrections"`
	NextCursor  string            `json:"next_cursor,omitempty"`
}

type OwnerCorrection struct {
	CorrectionID  string          `json:"correction_id"`
	OwnerScenario string          `json:"owner_scenario"`
	EventSHA256   string          `json:"event_sha256"`
	Correction    json.RawMessage `json:"correction"`
	QueuedAt      string          `json:"queued_at"`
	AgeSeconds    int64           `json:"age_seconds"`
}

type ownerCursor struct {
	QueuedAt string `json:"queued_at"`
	ID       string `json:"correction_id"`
}

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

// Schema is owned by this domain and creates two durable consumers' queues
// and one idempotency receipt in the same local database transaction.
func Schema() string {
	return `
CREATE TABLE IF NOT EXISTS ux_region_feedback_receipts (
 correction_id TEXT PRIMARY KEY,
 event_sha256 TEXT NOT NULL,
 owner_scenario TEXT NOT NULL,
 corpus TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status = 'queued'),
 received_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS ux_region_feedback_owner_queue (
 correction_id TEXT PRIMARY KEY REFERENCES ux_region_feedback_receipts(correction_id),
 owner_scenario TEXT NOT NULL,
 event_json TEXT NOT NULL,
 queued_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ux_region_feedback_owner_queue_owner
 ON ux_region_feedback_owner_queue(owner_scenario, queued_at);
CREATE TABLE IF NOT EXISTS ux_region_feedback_ex1_queue (
 correction_id TEXT PRIMARY KEY REFERENCES ux_region_feedback_receipts(correction_id),
 corpus TEXT NOT NULL,
 event_json TEXT NOT NULL,
 queued_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ux_region_feedback_ex1_queue_corpus
 ON ux_region_feedback_ex1_queue(corpus, queued_at);
CREATE TABLE IF NOT EXISTS ux_region_feedback_owner_receipts (
 correction_id TEXT NOT NULL REFERENCES ux_region_feedback_receipts(correction_id),
 owner_scenario TEXT NOT NULL,
 actor_subject TEXT NOT NULL,
 event_sha256 TEXT NOT NULL,
 read_at TEXT NOT NULL,
 acknowledged_at TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(correction_id, actor_subject)
);
CREATE INDEX IF NOT EXISTS ux_region_feedback_owner_receipts_owner
 ON ux_region_feedback_owner_receipts(owner_scenario, read_at);
CREATE UNIQUE INDEX IF NOT EXISTS ux_region_feedback_owner_receipts_one_ack
 ON ux_region_feedback_owner_receipts(correction_id) WHERE acknowledged_at<>'';
`
}

// ReadOwnerCorrection returns one exact event only to a caller that the
// handler has already authorized for this owner. The read receipt is durable
// and binds the actor to the stored event digest; tampering fails closed.
func (r *Repository) ReadOwnerCorrection(ctx context.Context, owner, id, actor string) (OwnerReceipt, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return OwnerReceipt{}, err
	}
	defer tx.Rollback()
	var digest, queuedOwner, queueOwner, queuedAt, eventJSON string
	err = tx.QueryRowContext(ctx, `SELECT r.event_sha256,r.owner_scenario,q.owner_scenario,q.queued_at,q.event_json
FROM ux_region_feedback_receipts r JOIN ux_region_feedback_owner_queue q ON q.correction_id=r.correction_id
WHERE r.correction_id=?`, id).Scan(&digest, &queuedOwner, &queueOwner, &queuedAt, &eventJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnerReceipt{}, ErrOwnerCorrectionNotFound
	}
	if err != nil {
		return OwnerReceipt{}, err
	}
	if queuedOwner != owner || queueOwner != owner {
		return OwnerReceipt{}, ErrOwnerCorrectionNotFound
	}
	if !validStoredEvent(eventJSON, digest) {
		return OwnerReceipt{}, errors.New("owner correction is inconsistent")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT INTO ux_region_feedback_owner_receipts(correction_id,owner_scenario,actor_subject,event_sha256,read_at)
VALUES(?,?,?,?,?) ON CONFLICT(correction_id,actor_subject) DO NOTHING`, id, owner, actor, digest, now)
	if err != nil {
		return OwnerReceipt{}, err
	}
	var readAt string
	if err = tx.QueryRowContext(ctx, `SELECT read_at FROM ux_region_feedback_owner_receipts
WHERE correction_id=? AND actor_subject=? AND owner_scenario=? AND event_sha256=?`, id, actor, owner, digest).Scan(&readAt); err != nil {
		return OwnerReceipt{}, err
	}
	ageSeconds, err := queuedAgeSeconds(queuedAt)
	if err != nil {
		return OwnerReceipt{}, err
	}
	receipt := OwnerReceipt{Schema: "ui-health.region-feedback-owner-receipt/v1", CorrectionID: id, OwnerScenario: owner, EventSHA256: digest, Correction: json.RawMessage(eventJSON), QueuedAt: queuedAt, AgeSeconds: ageSeconds, ReadBy: actor, ReadAt: readAt, Status: "read"}
	var acknowledgedBy, globalAckAt string
	err = tx.QueryRowContext(ctx, `SELECT actor_subject,acknowledged_at FROM ux_region_feedback_owner_receipts WHERE correction_id=? AND acknowledged_at<>''`, id).Scan(&acknowledgedBy, &globalAckAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return OwnerReceipt{}, err
	}
	if globalAckAt != "" {
		receipt.Status = "acknowledged"
		receipt.AcknowledgedBy = acknowledgedBy
		receipt.AcknowledgedAt = globalAckAt
	}
	if err = tx.Commit(); err != nil {
		return OwnerReceipt{}, err
	}
	return receipt, nil
}

// AcknowledgeOwnerCorrection requires the same owner actor to have read the
// same exact digest. Repeating the acknowledgment returns the stable receipt.
func (r *Repository) AcknowledgeOwnerCorrection(ctx context.Context, owner, id, actor, expectedDigest string) (OwnerReceipt, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return OwnerReceipt{}, err
	}
	defer tx.Rollback()
	var digest, queuedOwner, queueOwner, queuedAt, eventJSON string
	err = tx.QueryRowContext(ctx, `SELECT r.event_sha256,r.owner_scenario,q.owner_scenario,q.queued_at,q.event_json
FROM ux_region_feedback_receipts r JOIN ux_region_feedback_owner_queue q ON q.correction_id=r.correction_id
WHERE r.correction_id=? AND q.owner_scenario=?`, id, owner).Scan(&digest, &queuedOwner, &queueOwner, &queuedAt, &eventJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnerReceipt{}, ErrOwnerCorrectionNotFound
	}
	if err != nil {
		return OwnerReceipt{}, err
	}
	if queuedOwner != owner || queueOwner != owner || digest != expectedDigest || !validStoredEvent(eventJSON, digest) {
		return OwnerReceipt{}, ErrOwnerDigestConflict
	}
	var readAt, ackAt string
	err = tx.QueryRowContext(ctx, `SELECT read_at,acknowledged_at FROM ux_region_feedback_owner_receipts
WHERE correction_id=? AND owner_scenario=? AND actor_subject=? AND event_sha256=?`, id, owner, actor, digest).Scan(&readAt, &ackAt)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnerReceipt{}, ErrOwnerReadRequired
	}
	if err != nil {
		return OwnerReceipt{}, err
	}
	var acknowledgedBy, globalAckAt string
	err = tx.QueryRowContext(ctx, `SELECT actor_subject,acknowledged_at FROM ux_region_feedback_owner_receipts WHERE correction_id=? AND acknowledged_at<>''`, id).Scan(&acknowledgedBy, &globalAckAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return OwnerReceipt{}, err
	}
	if globalAckAt != "" && acknowledgedBy != actor {
		return OwnerReceipt{}, ErrOwnerAlreadyAcknowledged
	}
	if globalAckAt != "" {
		ackAt = globalAckAt
	} else if ackAt == "" {
		ackAt = time.Now().UTC().Format(time.RFC3339Nano)
		if _, err = tx.ExecContext(ctx, `UPDATE ux_region_feedback_owner_receipts SET acknowledged_at=? WHERE correction_id=? AND owner_scenario=? AND actor_subject=? AND acknowledged_at=''`, ackAt, id, owner, actor); err != nil {
			return OwnerReceipt{}, err
		}
	}
	ageSeconds, err := queuedAgeSeconds(queuedAt)
	if err != nil {
		return OwnerReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return OwnerReceipt{}, err
	}
	if globalAckAt != "" {
		actor = acknowledgedBy
	}
	return OwnerReceipt{Schema: "ui-health.region-feedback-owner-receipt/v1", CorrectionID: id, OwnerScenario: owner, EventSHA256: digest, Correction: json.RawMessage(eventJSON), QueuedAt: queuedAt, AgeSeconds: ageSeconds, ReadBy: actor, ReadAt: readAt, Status: "acknowledged", AcknowledgedBy: actor, AcknowledgedAt: ackAt}, nil
}

func validStoredEvent(eventJSON, digest string) bool {
	computed := sha256.Sum256([]byte(eventJSON))
	return json.Valid([]byte(eventJSON)) && hex.EncodeToString(computed[:]) == digest
}

func queuedAgeSeconds(queuedAt string) (int64, error) {
	created, err := time.Parse(time.RFC3339Nano, queuedAt)
	if err != nil {
		return 0, errors.New("owner correction queue timestamp is invalid")
	}
	seconds := int64(time.Since(created).Seconds())
	if seconds < 0 {
		return 0, nil
	}
	return seconds, nil
}

// ListOwnerCorrections provides a bounded, keyset-paginated owner inbox. Each
// returned event is verified against its immutable digest. Listing is
// side-effect free; the owner records receipt with ReadOwnerCorrection.
func (r *Repository) ListOwnerCorrections(ctx context.Context, owner, cursor string, limit int) (OwnerCorrectionPage, error) {
	if limit < 1 || limit > 100 {
		return OwnerCorrectionPage{}, errors.New("owner correction page size must be between 1 and 100")
	}
	var after ownerCursor
	if cursor != "" {
		if len(cursor) > 512 {
			return OwnerCorrectionPage{}, ErrInvalidOwnerCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &after) != nil || after.QueuedAt == "" || after.ID == "" {
			return OwnerCorrectionPage{}, ErrInvalidOwnerCursor
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return OwnerCorrectionPage{}, err
	}
	defer tx.Rollback()
	query := `SELECT q.correction_id,q.queued_at,r.event_sha256,r.owner_scenario,q.owner_scenario,q.event_json
FROM ux_region_feedback_owner_queue q JOIN ux_region_feedback_receipts r ON r.correction_id=q.correction_id
WHERE q.owner_scenario=? AND NOT EXISTS (
 SELECT 1 FROM ux_region_feedback_owner_receipts o WHERE o.correction_id=q.correction_id AND o.acknowledged_at<>''
)`
	args := []any{owner}
	if cursor != "" {
		query += ` AND (q.queued_at>? OR (q.queued_at=? AND q.correction_id>?))`
		args = append(args, after.QueuedAt, after.QueuedAt, after.ID)
	}
	query += ` ORDER BY q.queued_at,q.correction_id LIMIT ?`
	args = append(args, limit+1)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return OwnerCorrectionPage{}, err
	}
	type queuedEvent struct{ id, queuedAt, digest, receiptOwner, queueOwner, event string }
	var queued []queuedEvent
	for rows.Next() {
		var item queuedEvent
		if err := rows.Scan(&item.id, &item.queuedAt, &item.digest, &item.receiptOwner, &item.queueOwner, &item.event); err != nil {
			rows.Close()
			return OwnerCorrectionPage{}, err
		}
		queued = append(queued, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return OwnerCorrectionPage{}, err
	}
	if err := rows.Close(); err != nil {
		return OwnerCorrectionPage{}, err
	}
	hasMore := len(queued) > limit
	if hasMore {
		queued = queued[:limit]
	}
	page := OwnerCorrectionPage{Corrections: make([]OwnerCorrection, 0, len(queued))}
	for _, item := range queued {
		if item.receiptOwner != owner || item.queueOwner != owner || !validStoredEvent(item.event, item.digest) {
			return OwnerCorrectionPage{}, errors.New("owner correction is unavailable or inconsistent")
		}
		ageSeconds, err := queuedAgeSeconds(item.queuedAt)
		if err != nil {
			return OwnerCorrectionPage{}, err
		}
		page.Corrections = append(page.Corrections, OwnerCorrection{CorrectionID: item.id, OwnerScenario: owner, EventSHA256: item.digest, Correction: json.RawMessage(item.event), QueuedAt: item.queuedAt, AgeSeconds: ageSeconds})
	}
	if hasMore && len(queued) > 0 {
		last := queued[len(queued)-1]
		encoded, err := json.Marshal(ownerCursor{QueuedAt: last.queuedAt, ID: last.id})
		if err != nil {
			return OwnerCorrectionPage{}, err
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(encoded)
	}
	if err := tx.Commit(); err != nil {
		return OwnerCorrectionPage{}, err
	}
	return page, nil
}

// Accept writes a receipt and exact-owner plus EX1 queue records atomically.
// Replays with the same canonical event return the original receipt; reusing
// an id for different content is rejected.
func (r *Repository) Accept(ctx context.Context, event map[string]any) (Receipt, bool, error) {
	payload, err := json.Marshal(event)
	if err != nil {
		return Receipt{}, false, err
	}
	digest := sha256.Sum256(payload)
	hash := hex.EncodeToString(digest[:])
	id := event["correction_id"].(string)
	owner := event["owner_scenario"].(string)
	corpus := event["corpus"].(string)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Receipt{}, false, err
	}
	defer tx.Rollback()
	var oldHash, oldOwner, oldCorpus, received, storedEvent string
	err = tx.QueryRowContext(ctx, `
SELECT r.event_sha256, r.owner_scenario, r.corpus, r.received_at, COALESCE(q.event_json, '')
FROM ux_region_feedback_receipts r
LEFT JOIN ux_region_feedback_owner_queue q ON q.correction_id = r.correction_id
WHERE r.correction_id = ?`, id).Scan(&oldHash, &oldOwner, &oldCorpus, &received, &storedEvent)
	if err == nil {
		if oldHash != hash {
			return Receipt{}, false, ErrIdempotencyConflict
		}
		storedDigest := sha256.Sum256([]byte(storedEvent))
		if oldOwner != owner || oldCorpus != corpus || hex.EncodeToString(storedDigest[:]) != oldHash || !json.Valid([]byte(storedEvent)) {
			return Receipt{}, false, errors.New("stored owner correction does not match its durable receipt")
		}
		return Receipt{Schema: "ui-health.region-feedback-receipt/v1", CorrectionID: id, OwnerScenario: oldOwner, Corpus: oldCorpus, Status: "queued", ReceivedAt: received, EventSHA256: oldHash, Correction: json.RawMessage(storedEvent)}, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ux_region_feedback_receipts(correction_id,event_sha256,owner_scenario,corpus,status,received_at) VALUES(?,?,?,?,?,?)`, id, hash, owner, corpus, "queued", now); err != nil {
		return Receipt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ux_region_feedback_owner_queue(correction_id,owner_scenario,event_json,queued_at) VALUES(?,?,?,?)`, id, owner, string(payload), now); err != nil {
		return Receipt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ux_region_feedback_ex1_queue(correction_id,corpus,event_json,queued_at) VALUES(?,?,?,?)`, id, corpus, string(payload), now); err != nil {
		return Receipt{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return Receipt{}, false, err
	}
	return Receipt{Schema: "ui-health.region-feedback-receipt/v1", CorrectionID: id, OwnerScenario: owner, Corpus: corpus, Status: "queued", ReceivedAt: now, EventSHA256: hash, Correction: json.RawMessage(payload)}, false, nil
}
