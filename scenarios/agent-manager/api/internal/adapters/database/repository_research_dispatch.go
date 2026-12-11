package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
)

const researchDispatchEntity = "ResearchDispatch"

var _ repository.ResearchDispatchReservationRepository = (*idempotencyRepository)(nil)

func (r *idempotencyRepository) ReserveResearchDispatch(ctx context.Context, key string, taskID uuid.UUID, binding []byte, acceptedAt time.Time) (*domain.IdempotencyRecord, bool, error) {
	if !strings.HasPrefix(key, repository.ResearchDispatchReservationPrefix) || taskID == uuid.Nil || len(binding) == 0 || acceptedAt.IsZero() {
		return nil, false, fmt.Errorf("invalid research dispatch reservation")
	}
	accepted := SQLiteTime(acceptedAt.UTC())
	query := `INSERT INTO idempotency_records (key, status, entity_id, entity_type, created_at, expires_at, response)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(key) DO NOTHING`
	result, err := r.db.ExecContext(ctx, query, key, string(domain.IdempotencyStatusPending), taskID, researchDispatchEntity, accepted, accepted, binding)
	if err != nil {
		return nil, false, wrapDBError("reserve_research_dispatch", "IdempotencyRecord", key, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("inspect research dispatch reservation: %w", err)
	}
	// An elapsed approval never makes a commission available for reassignment.
	// The caller must recheck approval even when it only needs recovery.
	query = fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ?", idempotencyColumns)
	var row idempotencyRow
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		return nil, false, wrapDBError("read_research_dispatch", "IdempotencyRecord", key, err)
	}
	record := row.toDomain()
	if record.EntityType != researchDispatchEntity || record.Status != domain.IdempotencyStatusPending ||
		record.EntityID == nil || *record.EntityID == uuid.Nil || !bytes.Equal(record.Response, binding) {
		return nil, false, fmt.Errorf("research dispatch %q is reserved for a different or unrecognized admission", key)
	}
	return record, affected == 1, nil
}

// GetResearchDispatchByCommission reads the retained admission independently
// of ordinary idempotency receipt expiry. Only the exact reserved namespace
// is queried, and the decoded binding is checked against its key and row.
func (r *idempotencyRepository) GetResearchDispatchByCommission(ctx context.Context, commissionID string) (*domain.IdempotencyRecord, error) {
	if strings.TrimSpace(commissionID) != commissionID || commissionID == "" || strings.Contains(commissionID, "/") {
		return nil, fmt.Errorf("invalid research dispatch commission ID")
	}
	key := repository.ResearchDispatchReservationPrefix + commissionID
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ?", idempotencyColumns)
	var row idempotencyRow
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, wrapDBError("read_research_dispatch", "IdempotencyRecord", key, err)
	}
	return validateResearchDispatchRecord(&row, key, uuid.Nil)
}

// GetResearchDispatchByTaskID supports owner lookup from a run's persisted
// task identity. More than one match is corruption, never a reason to choose.
func (r *idempotencyRepository) GetResearchDispatchByTaskID(ctx context.Context, taskID uuid.UUID) (*domain.IdempotencyRecord, error) {
	if taskID == uuid.Nil {
		return nil, fmt.Errorf("invalid research dispatch task ID")
	}
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE entity_type = ? AND entity_id = ? AND substr(key, 1, ?) = ? ORDER BY key LIMIT 2", idempotencyColumns)
	rows := make([]idempotencyRow, 0, 2)
	if err := r.db.SelectContext(ctx, &rows, query, researchDispatchEntity, taskID, len(repository.ResearchDispatchReservationPrefix), repository.ResearchDispatchReservationPrefix); err != nil {
		return nil, wrapDBError("read_research_dispatch_by_task", "IdempotencyRecord", taskID.String(), err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if len(rows) != 1 {
		return nil, fmt.Errorf("research dispatch task %s has multiple retained reservations", taskID)
	}
	return validateResearchDispatchRecord(&rows[0], "", taskID)
}

// validateResearchDispatchRecord is the trust boundary for durable owner
// reads. Reservation rows are intentionally excluded from ordinary receipt
// APIs, so their type, status, key, identity, timestamp, and digest fields are
// verified here before another subsystem can rely on them.
func validateResearchDispatchRecord(row *idempotencyRow, expectedKey string, expectedTask uuid.UUID) (*domain.IdempotencyRecord, error) {
	if row == nil {
		return nil, fmt.Errorf("research dispatch reservation row is missing")
	}
	record := row.toDomain()
	if !strings.HasPrefix(record.Key, repository.ResearchDispatchReservationPrefix) ||
		record.Status != domain.IdempotencyStatusPending || record.EntityType != researchDispatchEntity ||
		record.EntityID == nil || *record.EntityID == uuid.Nil ||
		(record.CreatedAt.IsZero() || !record.ExpiresAt.Equal(record.CreatedAt)) || len(record.Response) == 0 ||
		(expectedKey != "" && record.Key != expectedKey) ||
		(expectedTask != uuid.Nil && *record.EntityID != expectedTask) {
		return nil, fmt.Errorf("research dispatch reservation %q has inconsistent owner fields", record.Key)
	}
	var binding struct {
		CommissionID string `json:"commission_id"`
		Revision     string `json:"packet_revision"`
		Source       string
		ActorKind    string
		ActorID      string
		OwnerSubject string
		GrantID      string
		ProfileID    uuid.UUID
		// These names match the durable JSON written by researchDispatchBinding.
		InputDigest string `json:"InputDigest"`
	}
	decoder := json.NewDecoder(bytes.NewReader(record.Response))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&binding); err != nil {
		return nil, fmt.Errorf("decode research dispatch reservation %q: %w", record.Key, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("research dispatch reservation %q contains trailing JSON", record.Key)
	}
	keyCommission := strings.TrimPrefix(record.Key, repository.ResearchDispatchReservationPrefix)
	if binding.CommissionID == "" || binding.CommissionID != keyCommission ||
		binding.Source == "" || binding.ActorKind == "" || binding.ActorID == "" || binding.OwnerSubject == "" || binding.ProfileID == uuid.Nil ||
		!validResearchDispatchDigest(binding.Revision) || !validResearchDispatchDigest(binding.InputDigest) {
		return nil, fmt.Errorf("research dispatch reservation %q has an invalid owner binding or checksum", record.Key)
	}
	return record, nil
}

func validResearchDispatchDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}
