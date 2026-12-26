package appreports

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotFound = errors.New("application report not found")
	ErrConflict = errors.New("application report id reused with different content")
	ErrClosed   = errors.New("application report request was closed during recovery")
)

type sqlDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type sqliteRepository struct{ db sqlDB }

func NewSQLiteRepository(db sqlDB) Repository { return &sqliteRepository{db: db} }

const reportColumns = `id, owner, payload_hash, scenario, owner_url, variant, severity, title, description, logs_json, inspect_json, screenshot_png, screenshot_cap_hash, screenshot_url, notification_body, status, notification_id, created_at, updated_at`

func (r *sqliteRepository) Reserve(ctx context.Context, input Submission) (Record, error) {
	logs, err := json.Marshal(input.Logs)
	if err != nil {
		return Record{}, fmt.Errorf("encode application report logs: %w", err)
	}
	inspect, err := json.Marshal(input.Inspect)
	if err != nil {
		return Record{}, fmt.Errorf("encode application report inspect context: %w", err)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, fmt.Errorf("begin application report: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var tombstone string
	err = tx.QueryRowContext(ctx, `SELECT id FROM application_report_tombstones WHERE owner = ? AND id = ?`, input.Owner, input.ID).Scan(&tombstone)
	if err == nil {
		return Record{}, ErrClosed
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Record{}, fmt.Errorf("check application report recovery tombstone: %w", err)
	}
	now := input.Now.UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO application_reports (id, owner, payload_hash, scenario, owner_url, variant, severity, title, description, logs_json, inspect_json, screenshot_png, screenshot_cap_hash, screenshot_url, notification_body, status, notification_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', '', ?, ?)`,
		input.ID, input.Owner, input.PayloadHash, input.Scenario, input.OwnerURL, input.Variant, input.Severity, input.Title, input.Description, string(logs), string(inspect), input.ScreenshotPNG, tokenHash(input.ScreenshotCap), input.ScreenshotURL, input.NotificationBody, now, now)
	if err != nil {
		return Record{}, fmt.Errorf("reserve application report: %w", err)
	}
	record, err := scanRecord(tx.QueryRowContext(ctx, `SELECT `+reportColumns+` FROM application_reports WHERE id = ?`, input.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("read application report: %w", err)
	}
	if record.Owner != input.Owner {
		return Record{}, ErrNotFound
	}
	if record.PayloadHash != input.PayloadHash {
		return Record{}, ErrConflict
	}
	if err := tx.Commit(); err != nil {
		return Record{}, fmt.Errorf("commit application report: %w", err)
	}
	return record, nil
}

// Reconcile atomically returns a durable report or closes an absent request ID.
// The tombstone prevents an original delayed Submit from creating side effects
// after recovery has told the actor that no report was reserved.
func (r *sqliteRepository) Reconcile(ctx context.Context, owner, id string, now time.Time) (Record, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, fmt.Errorf("begin application report recovery: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	record, err := scanRecord(tx.QueryRowContext(ctx, `SELECT `+reportColumns+` FROM application_reports WHERE id = ? AND owner = ?`, id, owner))
	if err == nil {
		if err := tx.Commit(); err != nil {
			return Record{}, fmt.Errorf("commit application report recovery read: %w", err)
		}
		return record, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Record{}, fmt.Errorf("read application report during recovery: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO application_report_tombstones (id, owner, created_at) VALUES (?, ?, ?)`, id, owner, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return Record{}, fmt.Errorf("close absent application report request: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Record{}, fmt.Errorf("commit application report recovery tombstone: %w", err)
	}
	return Record{ID: id, Owner: owner, Status: "not_found", UpdatedAt: now.UTC()}, nil
}

func (r *sqliteRepository) Get(ctx context.Context, owner, id string) (Record, error) {
	record, err := scanRecord(r.db.QueryRowContext(ctx, `SELECT `+reportColumns+` FROM application_reports WHERE id = ? AND owner = ?`, id, owner))
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("get application report: %w", err)
	}
	return record, nil
}

func (r *sqliteRepository) SetResult(ctx context.Context, owner, id, status, notificationID string, now time.Time) error {
	result, err := r.db.ExecContext(ctx, `UPDATE application_reports
		SET status = CASE WHEN status = 'submitted' AND ? = 'uncertain' THEN status ELSE ? END,
		    notification_id = CASE WHEN status = 'submitted' AND ? = 'uncertain' THEN notification_id ELSE ? END,
		    updated_at = ? WHERE id = ? AND owner = ?`, status, status, status, notificationID, now.UTC().Format(time.RFC3339Nano), id, owner)
	if err != nil {
		return fmt.Errorf("update application report result: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *sqliteRepository) Screenshot(ctx context.Context, id, capability string) ([]byte, error) {
	var data []byte
	var storedHash string
	err := r.db.QueryRowContext(ctx, `SELECT screenshot_png, screenshot_cap_hash FROM application_reports WHERE id = ?`, id).Scan(&data, &storedHash)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !constantHashEqual(storedHash, tokenHash(capability)) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read application report screenshot: %w", err)
	}
	return data, nil
}

func scanRecord(row *sql.Row) (Record, error) {
	var record Record
	var logsJSON, inspectJSON, created, updated string
	if err := row.Scan(&record.ID, &record.Owner, &record.PayloadHash, &record.Scenario, &record.OwnerURL, &record.Variant, &record.Severity, &record.Title, &record.Description, &logsJSON, &inspectJSON, &record.ScreenshotPNG, &record.ScreenshotCapHash, &record.ScreenshotURL, &record.NotificationBody, &record.Status, &record.NotificationID, &created, &updated); err != nil {
		return Record{}, err
	}
	if err := json.Unmarshal([]byte(logsJSON), &record.Logs); err != nil {
		return Record{}, err
	}
	if err := json.Unmarshal([]byte(inspectJSON), &record.Inspect); err != nil {
		return Record{}, err
	}
	var err error
	if record.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return Record{}, err
	}
	if record.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
		return Record{}, err
	}
	return record, nil
}

func tokenHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func constantHashEqual(left, right string) bool {
	return strings.TrimSpace(left) != "" && len(left) == len(right) && subtleCompare([]byte(left), []byte(right))
}

func subtleCompare(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var diff byte
	for index := range left {
		diff |= left[index] ^ right[index]
	}
	return diff == 0
}
