package credentialgrant

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type SQLiteRepository struct {
	db  SQLExecutor
	now func() time.Time
}

func NewSQLiteRepository(db SQLExecutor, now func() time.Time) *SQLiteRepository {
	if now == nil {
		now = time.Now
	}
	return &SQLiteRepository{db: db, now: now}
}

func (r *SQLiteRepository) Create(ctx context.Context, grant Grant) (Grant, error) {
	if grant.ID == "" {
		grant.ID = uuid.NewString()
	}
	if grant.GrantedAt.IsZero() {
		grant.GrantedAt = r.now().UTC()
	}
	if grant.Revision <= 0 {
		grant.Revision = 1
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO credential_grants (id,node_id,logical_id,field,class,retention,generation,revision,granted_at,revoked_at,acked_generation,receipt_at,receipt_accepted,receipt_reason,purge_state,purge_receipt_at,purge_accepted,purge_reason) VALUES (?,?,?,?,?,?,?,?,?,'',?,'',?,?,?,'',?,?)`, grant.ID, grant.NodeID, grant.LogicalID, grant.Field, grant.Class, grant.Retention, grant.Generation, grant.Revision, grant.GrantedAt.UTC().Format(time.RFC3339Nano), grant.AckedGeneration, grant.ReceiptAccepted, grant.ReceiptReason, grant.PurgeState, grant.PurgeAccepted, grant.PurgeReason)
	if err != nil {
		return Grant{}, fmt.Errorf("create credential grant: %w", err)
	}
	return grant, nil
}

func (r *SQLiteRepository) List(ctx context.Context, nodeID string) ([]Grant, error) {
	query := `SELECT id,node_id,logical_id,field,class,retention,generation,revision,granted_at,revoked_at,acked_generation,receipt_at,receipt_accepted,receipt_reason,purge_state,purge_receipt_at,purge_accepted,purge_reason FROM credential_grants WHERE COALESCE(revoked_at,'')=''`
	args := []any{}
	if nodeID != "" {
		query += ` AND node_id=?`
		args = append(args, nodeID)
	}
	query += ` ORDER BY granted_at,id`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list credential grants: %w", err)
	}
	defer rows.Close()
	var grants []Grant
	for rows.Next() {
		var grant Grant
		var class, retention, grantedAt, revokedAt, receiptAt, purgeReceiptAt string
		if err := rows.Scan(&grant.ID, &grant.NodeID, &grant.LogicalID, &grant.Field, &class, &retention, &grant.Generation, &grant.Revision, &grantedAt, &revokedAt, &grant.AckedGeneration, &receiptAt, &grant.ReceiptAccepted, &grant.ReceiptReason, &grant.PurgeState, &purgeReceiptAt, &grant.PurgeAccepted, &grant.PurgeReason); err != nil {
			return nil, err
		}
		grant.Class, grant.Retention = Class(class), Retention(retention)
		grant.GrantedAt, err = time.Parse(time.RFC3339Nano, grantedAt)
		if err != nil {
			return nil, err
		}
		if revokedAt != "" {
			grant.RevokedAt, err = time.Parse(time.RFC3339Nano, revokedAt)
			if err != nil {
				return nil, err
			}
		}
		if receiptAt != "" {
			grant.ReceiptAt, err = time.Parse(time.RFC3339Nano, receiptAt)
			if err != nil {
				return nil, err
			}
		}
		if purgeReceiptAt != "" {
			grant.PurgeReceiptAt, err = time.Parse(time.RFC3339Nano, purgeReceiptAt)
			if err != nil {
				return nil, err
			}
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

func (r *SQLiteRepository) ListRevoked(ctx context.Context, nodeID string) ([]Grant, error) {
	query := `SELECT id,node_id,logical_id,field,class,retention,generation,revision,granted_at,revoked_at,acked_generation,receipt_at,receipt_accepted,receipt_reason,purge_state,purge_receipt_at,purge_accepted,purge_reason FROM credential_grants WHERE COALESCE(revoked_at,'')<>''`
	args := []any{}
	if nodeID != "" {
		query += ` AND node_id=?`
		args = append(args, nodeID)
	}
	query += ` ORDER BY revoked_at,id`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list revoked credential grants: %w", err)
	}
	defer rows.Close()
	var grants []Grant
	for rows.Next() {
		var grant Grant
		var class, retention, grantedAt, revokedAt, receiptAt, purgeReceiptAt string
		if err := rows.Scan(&grant.ID, &grant.NodeID, &grant.LogicalID, &grant.Field, &class, &retention, &grant.Generation, &grant.Revision, &grantedAt, &revokedAt, &grant.AckedGeneration, &receiptAt, &grant.ReceiptAccepted, &grant.ReceiptReason, &grant.PurgeState, &purgeReceiptAt, &grant.PurgeAccepted, &grant.PurgeReason); err != nil {
			return nil, err
		}
		grant.Class, grant.Retention = Class(class), Retention(retention)
		var parseErr error
		grant.GrantedAt, parseErr = time.Parse(time.RFC3339Nano, grantedAt)
		if parseErr != nil {
			return nil, parseErr
		}
		grant.RevokedAt, parseErr = time.Parse(time.RFC3339Nano, revokedAt)
		if parseErr != nil {
			return nil, parseErr
		}
		if receiptAt != "" {
			grant.ReceiptAt, parseErr = time.Parse(time.RFC3339Nano, receiptAt)
			if parseErr != nil {
				return nil, parseErr
			}
		}
		if purgeReceiptAt != "" {
			grant.PurgeReceiptAt, parseErr = time.Parse(time.RFC3339Nano, purgeReceiptAt)
			if parseErr != nil {
				return nil, parseErr
			}
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

func (r *SQLiteRepository) RecordReceipt(ctx context.Context, id string, generation int64, accepted bool, reason string, at time.Time) error {
	tx, err := r.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE credential_grants SET receipt_at=?, receipt_accepted=?, receipt_reason=?, acked_generation=CASE WHEN ? AND acked_generation<? THEN ? ELSE acked_generation END, revision=revision+1 WHERE id=? AND generation=? AND COALESCE(revoked_at,'')=''`, at.UTC().Format(time.RFC3339Nano), accepted, reason, accepted, generation, generation, id, generation)
	if err != nil {
		return fmt.Errorf("record credential receipt: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		// A key sent again overtakes the receipt for the one before. That
		// receipt is true but says nothing about the value the node gets now.
		var current int64
		if err := tx.QueryRowContext(ctx, `SELECT generation FROM credential_grants WHERE id=? AND COALESCE(revoked_at,'')=''`, id).Scan(&current); err != nil {
			return fmt.Errorf("record credential receipt: %w", err)
		}
		if generation < current {
			return nil
		}
		return fmt.Errorf("credential receipt names generation %d, and generation %d is the newest sent", generation, current)
	}
	state := "refused"
	if accepted {
		state = "confirmed"
	}
	if _, err = tx.ExecContext(ctx, `UPDATE credential_grant_mutation_receipts SET delivery_state=? WHERE grant_id=? AND operation=? AND delivery_state IN ('pending','dispatched','retryable')`, state, id, CreateGrantSubject); err != nil {
		return fmt.Errorf("attach credential receipt to owner mutation: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit credential receipt: %w", err)
	}
	return nil
}

func (r *SQLiteRepository) Revoke(ctx context.Context, id string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE credential_grants SET revoked_at=?, purge_state='pending', revision=revision+1 WHERE id=? AND COALESCE(revoked_at,'')=''`, r.now().UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *SQLiteRepository) RecordPurgeReceipt(ctx context.Context, id, nodeID string, generation int64, accepted bool, reason string, at time.Time) error {
	tx, err := r.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state := "rejected"
	if accepted {
		state = "acknowledged"
	}
	result, err := tx.ExecContext(ctx, `UPDATE credential_grants SET purge_state=?, purge_receipt_at=?, purge_accepted=?, purge_reason=?, revision=revision+1 WHERE id=? AND node_id=? AND COALESCE(revoked_at,'')<>'' AND generation<=?`, state, at.UTC().Format(time.RFC3339Nano), accepted, reason, id, nodeID, generation)
	if err != nil {
		return fmt.Errorf("record credential purge receipt: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	deliveryState := "refused"
	if accepted {
		deliveryState = "confirmed"
	}
	if _, err = tx.ExecContext(ctx, `UPDATE credential_grant_mutation_receipts SET delivery_state=? WHERE grant_id=? AND operation=? AND delivery_state IN ('pending','dispatched','retryable')`, deliveryState, id, RevokeGrantSubject); err != nil {
		return fmt.Errorf("attach purge receipt to owner mutation: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit credential purge receipt: %w", err)
	}
	return nil
}

func (r *SQLiteRepository) Ack(ctx context.Context, id string, generation int64) error {
	result, err := r.db.ExecContext(ctx, `UPDATE credential_grants SET acked_generation=?, revision=revision+1 WHERE id=? AND COALESCE(revoked_at,'')='' AND acked_generation<?`, generation, id, generation)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	_ = count
	return nil
}

func (r *SQLiteRepository) BumpGeneration(ctx context.Context, logicalID, field string) (int64, error) {
	var current int64
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(generation),0) FROM credential_grants WHERE logical_id=? AND field=? AND COALESCE(revoked_at,'')=''`, logicalID, field).Scan(&current); err != nil {
		return 0, fmt.Errorf("read credential grant generation: %w", err)
	}
	initial := current + 1
	if initial < 1 {
		initial = 1
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO credential_generations (logical_id,field,generation,updated_at) VALUES (?,?,?,?) ON CONFLICT(logical_id,field) DO UPDATE SET generation=MAX(credential_generations.generation+1,excluded.generation), updated_at=excluded.updated_at`, logicalID, field, initial, r.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, fmt.Errorf("bump credential generation: %w", err)
	}
	var generation int64
	if err := r.db.QueryRowContext(ctx, `SELECT generation FROM credential_generations WHERE logical_id=? AND field=?`, logicalID, field).Scan(&generation); err != nil {
		return 0, fmt.Errorf("read credential generation: %w", err)
	}
	return generation, nil
}

func (r *SQLiteRepository) SetGrantGeneration(ctx context.Context, id, nodeID string, generation int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE credential_grants SET generation=?, acked_generation=0, receipt_at='', receipt_accepted=0, receipt_reason='', revision=revision+1 WHERE id=? AND node_id=? AND COALESCE(revoked_at,'')=''`, generation, id, nodeID)
	if err != nil {
		return fmt.Errorf("set grant generation: %w", err)
	}
	return nil
}

func (r *SQLiteRepository) ReactivateGrant(ctx context.Context, id, nodeID string, generation int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE credential_grants SET revoked_at='', purge_state='', purge_receipt_at='', purge_accepted=0, purge_reason='', generation=?, acked_generation=0, receipt_at='', receipt_accepted=0, receipt_reason='', revision=revision+1 WHERE id=? AND node_id=? AND COALESCE(revoked_at,'')<>''`, generation, id, nodeID)
	if err != nil {
		return fmt.Errorf("reactivate credential grant: %w", err)
	}
	return nil
}
