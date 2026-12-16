package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// ============================================================================
// CheckpointRepository Implementation
// ============================================================================

type checkpointRepository struct {
	db  *DB
	log *logrus.Logger
}

var _ repository.CheckpointRepository = (*checkpointRepository)(nil)

// checkpointRow is the database row representation for run_checkpoints.
type checkpointRow struct {
	RunID             uuid.UUID    `db:"run_id"`
	Phase             string       `db:"phase"`
	StepWithinPhase   int          `db:"step_within_phase"`
	SandboxID         NullableUUID `db:"sandbox_id"`
	WorkDir           string       `db:"work_dir"`
	LockID            NullableUUID `db:"lock_id"`
	LastEventSequence int64        `db:"last_event_sequence"`
	LastHeartbeat     SQLiteTime   `db:"last_heartbeat"`
	RetryCount        int          `db:"retry_count"`
	SavedAt           SQLiteTime   `db:"saved_at"`
	Metadata          MetadataMap  `db:"metadata"`
}

func (c *checkpointRow) toDomain() *domain.RunCheckpoint {
	return &domain.RunCheckpoint{
		RunID:             c.RunID,
		Phase:             domain.RunPhase(c.Phase),
		StepWithinPhase:   c.StepWithinPhase,
		SandboxID:         c.SandboxID.ToPtr(),
		WorkDir:           c.WorkDir,
		LockID:            c.LockID.ToPtr(),
		LastEventSequence: c.LastEventSequence,
		LastHeartbeat:     c.LastHeartbeat.Time(),
		RetryCount:        c.RetryCount,
		SavedAt:           c.SavedAt.Time(),
		Metadata:          c.Metadata,
	}
}

func checkpointFromDomain(c *domain.RunCheckpoint) *checkpointRow {
	return &checkpointRow{
		RunID:             c.RunID,
		Phase:             string(c.Phase),
		StepWithinPhase:   c.StepWithinPhase,
		SandboxID:         NewNullableUUID(c.SandboxID),
		WorkDir:           c.WorkDir,
		LockID:            NewNullableUUID(c.LockID),
		LastEventSequence: c.LastEventSequence,
		LastHeartbeat:     SQLiteTime(c.LastHeartbeat),
		RetryCount:        c.RetryCount,
		SavedAt:           SQLiteTime(c.SavedAt),
		Metadata:          c.Metadata,
	}
}

const checkpointColumns = `run_id, phase, step_within_phase, sandbox_id, work_dir,
	lock_id, last_event_sequence, last_heartbeat, retry_count, saved_at, metadata`

func (r *checkpointRepository) Save(ctx context.Context, checkpoint *domain.RunCheckpoint) error {
	checkpoint.SavedAt = time.Now()
	row := checkpointFromDomain(checkpoint)

	// Phase snapshots do not share mutable state with the heartbeat goroutine.
	// Preserve a newer owner heartbeat when saving an older phase snapshot.
	// Compare UTC text without T/Z so legacy defaults and RFC3339Nano values
	// sort alike, including an exact second versus its fractional successors.
	query := `INSERT INTO run_checkpoints (run_id, phase, step_within_phase, sandbox_id, work_dir,
		lock_id, last_event_sequence, last_heartbeat, retry_count, saved_at, metadata)
		VALUES (:run_id, :phase, :step_within_phase, :sandbox_id, :work_dir,
		:lock_id, :last_event_sequence, :last_heartbeat, :retry_count, :saved_at, :metadata)
		ON CONFLICT (run_id) DO UPDATE SET
		phase = EXCLUDED.phase, step_within_phase = EXCLUDED.step_within_phase,
		sandbox_id = EXCLUDED.sandbox_id, work_dir = EXCLUDED.work_dir,
		lock_id = EXCLUDED.lock_id, last_event_sequence = EXCLUDED.last_event_sequence,
		last_heartbeat = CASE WHEN run_checkpoints.last_heartbeat IS NULL OR
			REPLACE(REPLACE(run_checkpoints.last_heartbeat, 'T', ' '), 'Z', '') < REPLACE(REPLACE(EXCLUDED.last_heartbeat, 'T', ' '), 'Z', '')
			THEN EXCLUDED.last_heartbeat ELSE run_checkpoints.last_heartbeat END,
		retry_count = EXCLUDED.retry_count,
		saved_at = EXCLUDED.saved_at, metadata = EXCLUDED.metadata`

	_, err := r.db.NamedExecContext(ctx, query, row)
	if err != nil {
		return wrapDBError("save_checkpoint", "RunCheckpoint", checkpoint.RunID.String(), err)
	}
	return nil
}

func (r *checkpointRepository) Get(ctx context.Context, runID uuid.UUID) (*domain.RunCheckpoint, error) {
	query := fmt.Sprintf("SELECT %s FROM run_checkpoints WHERE run_id = ?", checkpointColumns)
	var row checkpointRow
	if err := r.db.GetContext(ctx, &row, query, runID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("get_checkpoint", "RunCheckpoint", runID.String(), err)
	}
	return row.toDomain(), nil
}

func (r *checkpointRepository) Delete(ctx context.Context, runID uuid.UUID) error {
	query := `DELETE FROM run_checkpoints WHERE run_id = ?`
	_, err := r.db.ExecContext(ctx, query, runID)
	if err != nil {
		return wrapDBError("delete_checkpoint", "RunCheckpoint", runID.String(), err)
	}
	return nil
}

func (r *checkpointRepository) ListStale(ctx context.Context, olderThan time.Duration) ([]*domain.RunCheckpoint, error) {
	cutoff := SQLiteTime(time.Now().Add(-olderThan))
	query := fmt.Sprintf("SELECT %s FROM run_checkpoints WHERE last_heartbeat < ?", checkpointColumns)

	var rows []checkpointRow
	if err := r.db.SelectContext(ctx, &rows, query, cutoff); err != nil {
		return nil, wrapDBError("list_stale_checkpoints", "RunCheckpoint", "", err)
	}

	result := make([]*domain.RunCheckpoint, len(rows))
	for i, row := range rows {
		result[i] = row.toDomain()
	}
	return result, nil
}

func (r *checkpointRepository) Heartbeat(ctx context.Context, runID uuid.UUID) error {
	query := `UPDATE run_checkpoints SET last_heartbeat = ? WHERE run_id = ?`
	_, err := r.db.ExecContext(ctx, query, SQLiteTime(time.Now()), runID)
	if err != nil {
		return wrapDBError("update_checkpoint", "RunCheckpoint", runID.String(), err)
	}
	return nil
}

// ============================================================================
// IdempotencyRepository Implementation
// ============================================================================

type idempotencyRepository struct {
	db  *DB
	log *logrus.Logger
}

var (
	_ repository.IdempotencyRepository             = (*idempotencyRepository)(nil)
	_ repository.ContinuationIdempotencyRepository = (*idempotencyRepository)(nil)
)

// idempotencyRow is the database row representation for idempotency_records.
type idempotencyRow struct {
	Key        string         `db:"key"`
	Status     string         `db:"status"`
	EntityID   NullableUUID   `db:"entity_id"`
	EntityType sql.NullString `db:"entity_type"`
	CreatedAt  SQLiteTime     `db:"created_at"`
	ExpiresAt  SQLiteTime     `db:"expires_at"`
	Response   []byte         `db:"response"`
}

func (i *idempotencyRow) toDomain() *domain.IdempotencyRecord {
	entityType := ""
	if i.EntityType.Valid {
		entityType = i.EntityType.String
	}
	return &domain.IdempotencyRecord{
		Key:        i.Key,
		Status:     domain.IdempotencyStatus(i.Status),
		EntityID:   i.EntityID.ToPtr(),
		EntityType: entityType,
		CreatedAt:  i.CreatedAt.Time(),
		ExpiresAt:  i.ExpiresAt.Time(),
		Response:   i.Response,
	}
}

const idempotencyColumns = `key, status, entity_id, entity_type, created_at, expires_at, response`

func reservedOwnerIdempotencyKey(key string) bool {
	return strings.HasPrefix(key, repository.ResearchDispatchReservationPrefix) ||
		strings.HasPrefix(key, repository.ManagedReviewTimerIntentPrefix)
}

func (r *idempotencyRepository) Check(ctx context.Context, key string) (*domain.IdempotencyRecord, error) {
	if reservedOwnerIdempotencyKey(key) {
		return nil, fmt.Errorf("idempotency key uses a reserved owner namespace")
	}
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ? AND expires_at > ?", idempotencyColumns)
	var row idempotencyRow
	if err := r.db.GetContext(ctx, &row, query, key, SQLiteTime(time.Now().UTC())); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("check_idempotency", "IdempotencyRecord", key, err)
	}
	return row.toDomain(), nil
}

// CheckContinuation deliberately ignores expires_at. Continuation requests
// may have reached a runner before their caller lost the response, so timeout
// is not proof that it is safe to submit the same input again.
func (r *idempotencyRepository) CheckContinuation(ctx context.Context, key string) (*domain.IdempotencyRecord, error) {
	if reservedOwnerIdempotencyKey(key) {
		return nil, fmt.Errorf("idempotency key uses a reserved owner namespace")
	}
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ?", idempotencyColumns)
	var row idempotencyRow
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("check_continuation_idempotency", "IdempotencyRecord", key, err)
	}
	return row.toDomain(), nil
}

func (r *idempotencyRepository) ReserveContinuation(ctx context.Context, key string, runID uuid.UUID, requestHash []byte, ttl time.Duration) (*domain.IdempotencyRecord, bool, error) {
	if reservedOwnerIdempotencyKey(key) {
		return nil, false, fmt.Errorf("idempotency key uses a reserved owner namespace")
	}
	now := time.Now().UTC()
	row := struct {
		Key        string     `db:"key"`
		Status     string     `db:"status"`
		EntityID   uuid.UUID  `db:"entity_id"`
		EntityType string     `db:"entity_type"`
		CreatedAt  SQLiteTime `db:"created_at"`
		ExpiresAt  SQLiteTime `db:"expires_at"`
		Response   []byte     `db:"response"`
	}{key, string(domain.IdempotencyStatusPending), runID, "Continuation", SQLiteTime(now), SQLiteTime(now.Add(ttl)), requestHash}
	query := `INSERT INTO idempotency_records (key, status, entity_id, entity_type, created_at, expires_at, response)
		VALUES (:key, :status, :entity_id, :entity_type, :created_at, :expires_at, :response)
		ON CONFLICT(key) DO NOTHING`
	result, err := r.db.NamedExecContext(ctx, query, row)
	if err != nil {
		return nil, false, wrapDBError("reserve_continuation_idempotency", "IdempotencyRecord", key, err)
	}
	if affected, rowsErr := result.RowsAffected(); rowsErr != nil {
		return nil, false, fmt.Errorf("reserve_continuation_idempotency: inspect reservation result for %q: %w", key, rowsErr)
	} else if affected == 1 {
		return (&idempotencyRow{Key: key, Status: string(domain.IdempotencyStatusPending), EntityID: NewNullableUUID(&runID), EntityType: sql.NullString{String: "Continuation", Valid: true}, CreatedAt: SQLiteTime(now), ExpiresAt: SQLiteTime(now.Add(ttl)), Response: requestHash}).toDomain(), true, nil
	}

	existing, err := r.CheckContinuation(ctx, key)
	if err != nil {
		return nil, false, err
	}
	if existing == nil {
		return nil, false, fmt.Errorf("reserve_continuation_idempotency: key %q changed during reservation", key)
	}
	if existing.EntityType != "Continuation" || existing.EntityID == nil || *existing.EntityID != runID || string(existing.Response) != string(requestHash) {
		return existing, false, fmt.Errorf("reserve_continuation_idempotency: key %q belongs to a different or ambiguous operation", key)
	}
	if existing.Status != domain.IdempotencyStatusFailed {
		return existing, false, nil
	}
	update := `UPDATE idempotency_records SET status = ?, created_at = ?, expires_at = ?
		WHERE key = ? AND status = ? AND entity_type = ? AND entity_id = ? AND response = ?`
	updated, err := r.db.ExecContext(ctx, update, string(domain.IdempotencyStatusPending), SQLiteTime(now), SQLiteTime(now.Add(ttl)), key, string(domain.IdempotencyStatusFailed), "Continuation", runID, requestHash)
	if err != nil {
		return nil, false, wrapDBError("reserve_continuation_idempotency", "IdempotencyRecord", key, err)
	}
	if affected, rowsErr := updated.RowsAffected(); rowsErr != nil {
		return nil, false, fmt.Errorf("reserve_continuation_idempotency: inspect retry result for %q: %w", key, rowsErr)
	} else if affected == 1 {
		existing.Status = domain.IdempotencyStatusPending
		existing.CreatedAt = now
		existing.ExpiresAt = now.Add(ttl)
		return existing, true, nil
	}
	existing, err = r.CheckContinuation(ctx, key)
	if err != nil {
		return nil, false, err
	}
	return existing, false, fmt.Errorf("reserve_continuation_idempotency: key %q was concurrently claimed", key)
}

func (r *idempotencyRepository) CompleteContinuation(ctx context.Context, key string, runID uuid.UUID, requestHash []byte) error {
	query := `UPDATE idempotency_records SET status = ?
		WHERE key = ? AND status = ? AND entity_type = ? AND entity_id = ? AND response = ?`
	result, err := r.db.ExecContext(ctx, query, string(domain.IdempotencyStatusComplete), key, string(domain.IdempotencyStatusPending), "Continuation", runID, requestHash)
	if err != nil {
		return wrapDBError("complete_continuation_idempotency", "IdempotencyRecord", key, err)
	}
	if affected, rowsErr := result.RowsAffected(); rowsErr == nil && affected == 1 {
		return nil
	}
	existing, err := r.CheckContinuation(ctx, key)
	if err != nil {
		return err
	}
	if existing != nil && existing.Status == domain.IdempotencyStatusComplete && existing.EntityType == "Continuation" && existing.EntityID != nil && *existing.EntityID == runID && string(existing.Response) == string(requestHash) {
		return nil // Idempotent completion after a lost acknowledgement.
	}
	return fmt.Errorf("complete_continuation_idempotency: receipt %q is missing or no longer matches the continuation", key)
}

func (r *idempotencyRepository) FailContinuation(ctx context.Context, key string, runID uuid.UUID, requestHash []byte) error {
	query := `UPDATE idempotency_records SET status = ?
		WHERE key = ? AND status = ? AND entity_type = ? AND entity_id = ? AND response = ?`
	result, err := r.db.ExecContext(ctx, query, string(domain.IdempotencyStatusFailed), key, string(domain.IdempotencyStatusPending), "Continuation", runID, requestHash)
	if err != nil {
		return wrapDBError("fail_continuation_idempotency", "IdempotencyRecord", key, err)
	}
	if affected, rowsErr := result.RowsAffected(); rowsErr == nil && affected == 1 {
		return nil
	}
	return fmt.Errorf("fail_continuation_idempotency: receipt %q is missing or no longer matches the continuation", key)
}

func (r *idempotencyRepository) Reserve(ctx context.Context, key string, ttl time.Duration) (*domain.IdempotencyRecord, error) {
	if reservedOwnerIdempotencyKey(key) {
		return nil, fmt.Errorf("idempotency key uses a reserved owner namespace")
	}
	now := time.Now()
	record := &domain.IdempotencyRecord{
		Key:       key,
		Status:    domain.IdempotencyStatusPending,
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
	}

	// A reservation row must be reclaimable once it expires or its request
	// failed — a crash between Reserve and Complete/Failed must not wedge the
	// key forever (workflow dispatch keys are deterministic, so a permanently
	// held key permanently blocks that node). Live pending or completed rows
	// win the conflict and the reserve fails.
	query := `INSERT INTO idempotency_records (key, status, created_at, expires_at)
		VALUES (:key, :status, :created_at, :expires_at)
		ON CONFLICT(key) DO UPDATE SET
			status = excluded.status,
			created_at = excluded.created_at,
			expires_at = excluded.expires_at,
			entity_id = NULL,
			entity_type = NULL,
			response = NULL
		WHERE (idempotency_records.expires_at <= excluded.created_at
		   OR idempotency_records.status = 'failed')
			AND COALESCE(idempotency_records.entity_type, '') NOT IN ('Continuation', 'ResearchDispatch', 'ManagedReviewTimerIntent')`

	row := struct {
		Key       string     `db:"key"`
		Status    string     `db:"status"`
		CreatedAt SQLiteTime `db:"created_at"`
		ExpiresAt SQLiteTime `db:"expires_at"`
	}{
		Key:       record.Key,
		Status:    string(record.Status),
		CreatedAt: SQLiteTime(record.CreatedAt),
		ExpiresAt: SQLiteTime(record.ExpiresAt),
	}

	res, err := r.db.NamedExecContext(ctx, query, row)
	if err != nil {
		return nil, wrapDBError("reserve_idempotency", "IdempotencyRecord", key, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, wrapDBError("reserve_idempotency_result", "IdempotencyRecord", key, err)
	}
	if affected == 0 {
		return nil, domain.ErrReservationHeld
	}
	return record, nil
}

func (r *idempotencyRepository) Complete(ctx context.Context, key string, entityID uuid.UUID, entityType string, response []byte) error {
	query := `UPDATE idempotency_records SET status = ?, entity_id = ?, entity_type = ?, response = ? WHERE key = ? AND COALESCE(entity_type, '') NOT IN ('Continuation', 'ResearchDispatch', 'ManagedReviewTimerIntent')`
	result, err := r.db.ExecContext(ctx, query, string(domain.IdempotencyStatusComplete), entityID, entityType, response, key)
	if err != nil {
		return wrapDBError("complete_idempotency", "IdempotencyRecord", key, err)
	}
	if affected, rowsErr := result.RowsAffected(); rowsErr != nil {
		return fmt.Errorf("complete_idempotency: inspect receipt update for %q: %w", key, rowsErr)
	} else if affected == 0 {
		return fmt.Errorf("complete_idempotency: receipt %q is missing or owned by another operation", key)
	}
	return nil
}

func (r *idempotencyRepository) Fail(ctx context.Context, key string) error {
	query := `UPDATE idempotency_records SET status = ? WHERE key = ? AND COALESCE(entity_type, '') NOT IN ('Continuation', 'ResearchDispatch', 'ManagedReviewTimerIntent')`
	_, err := r.db.ExecContext(ctx, query, string(domain.IdempotencyStatusFailed), key)
	if err != nil {
		return wrapDBError("fail_idempotency", "IdempotencyRecord", key, err)
	}
	return nil
}

func (r *idempotencyRepository) CleanupExpired(ctx context.Context) (int, error) {
	query := `DELETE FROM idempotency_records WHERE expires_at < ?
		AND COALESCE(entity_type, '') NOT IN ('Continuation', 'ResearchDispatch', 'ManagedReviewTimerIntent')`
	result, err := r.db.ExecContext(ctx, query, SQLiteTime(time.Now().UTC()))
	if err != nil {
		return 0, wrapDBError("cleanup_idempotency", "IdempotencyRecord", "", err)
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

// ============================================================================
// PolicyRepository Implementation
// ============================================================================

type policyRepository struct {
	db  *DB
	log *logrus.Logger
}

var _ repository.PolicyRepository = (*policyRepository)(nil)

// policyRow is the database row representation for policies.
type policyRow struct {
	ID           uuid.UUID       `db:"id"`
	Name         string          `db:"name"`
	Description  string          `db:"description"`
	Priority     int             `db:"priority"`
	ScopePattern string          `db:"scope_pattern"`
	Rules        PolicyRulesJSON `db:"rules"`
	Enabled      bool            `db:"enabled"`
	CreatedBy    string          `db:"created_by"`
	CreatedAt    SQLiteTime      `db:"created_at"`
	UpdatedAt    SQLiteTime      `db:"updated_at"`
}

func (p *policyRow) toDomain() *domain.Policy {
	return &domain.Policy{
		ID:           p.ID,
		Name:         p.Name,
		Description:  p.Description,
		Priority:     p.Priority,
		ScopePattern: p.ScopePattern,
		Rules:        p.Rules.V,
		Enabled:      p.Enabled,
		CreatedBy:    p.CreatedBy,
		CreatedAt:    p.CreatedAt.Time(),
		UpdatedAt:    p.UpdatedAt.Time(),
	}
}

func policyFromDomain(p *domain.Policy) *policyRow {
	return &policyRow{
		ID:           p.ID,
		Name:         p.Name,
		Description:  p.Description,
		Priority:     p.Priority,
		ScopePattern: p.ScopePattern,
		Rules:        PolicyRulesJSON{V: p.Rules},
		Enabled:      p.Enabled,
		CreatedBy:    p.CreatedBy,
		CreatedAt:    SQLiteTime(p.CreatedAt),
		UpdatedAt:    SQLiteTime(p.UpdatedAt),
	}
}

const policyColumns = `id, name, description, priority, scope_pattern, rules, enabled, created_by, created_at, updated_at`

func (r *policyRepository) Create(ctx context.Context, policy *domain.Policy) error {
	if policy.ID == uuid.Nil {
		policy.ID = uuid.New()
	}
	now := time.Now()
	policy.CreatedAt = now
	policy.UpdatedAt = now

	row := policyFromDomain(policy)
	query := `INSERT INTO policies (id, name, description, priority, scope_pattern, rules, enabled, created_by, created_at, updated_at)
		VALUES (:id, :name, :description, :priority, :scope_pattern, :rules, :enabled, :created_by, :created_at, :updated_at)`

	_, err := r.db.NamedExecContext(ctx, query, row)
	if err != nil {
		return wrapDBError("create", "Policy", policy.ID.String(), err)
	}
	return nil
}

func (r *policyRepository) Get(ctx context.Context, id uuid.UUID) (*domain.Policy, error) {
	query := fmt.Sprintf("SELECT %s FROM policies WHERE id = ?", policyColumns)
	var row policyRow
	if err := r.db.GetContext(ctx, &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("get", "Policy", id.String(), err)
	}
	return row.toDomain(), nil
}

func (r *policyRepository) List(ctx context.Context, filter repository.ListFilter) ([]*domain.Policy, error) {
	base := fmt.Sprintf("SELECT %s FROM policies ORDER BY priority DESC, updated_at DESC", policyColumns)
	queryWithPaging, args := appendLimitOffset(base, filter.Limit, filter.Offset)
	query := queryWithPaging

	var rows []policyRow
	if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, wrapDBError("list", "Policy", "", err)
	}

	result := make([]*domain.Policy, len(rows))
	for i, row := range rows {
		result[i] = row.toDomain()
	}
	return result, nil
}

func (r *policyRepository) ListEnabled(ctx context.Context) ([]*domain.Policy, error) {
	query := fmt.Sprintf("SELECT %s FROM policies WHERE enabled = true ORDER BY priority DESC", policyColumns)

	var rows []policyRow
	if err := r.db.SelectContext(ctx, &rows, query); err != nil {
		return nil, wrapDBError("list_enabled", "Policy", "", err)
	}

	result := make([]*domain.Policy, len(rows))
	for i, row := range rows {
		result[i] = row.toDomain()
	}
	return result, nil
}

func (r *policyRepository) Update(ctx context.Context, policy *domain.Policy) error {
	policy.UpdatedAt = time.Now()
	row := policyFromDomain(policy)

	query := `UPDATE policies SET name = :name, description = :description,
		priority = :priority, scope_pattern = :scope_pattern, rules = :rules,
		enabled = :enabled, created_by = :created_by, updated_at = :updated_at
		WHERE id = :id`

	_, err := r.db.NamedExecContext(ctx, query, row)
	if err != nil {
		return wrapDBError("update", "Policy", policy.ID.String(), err)
	}
	return nil
}

func (r *policyRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM policies WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return wrapDBError("delete", "Policy", id.String(), err)
	}
	return nil
}

func (r *policyRepository) FindByScope(ctx context.Context, scopePath string) ([]*domain.Policy, error) {
	// Simple LIKE-based pattern matching for now
	// In production, you might want more sophisticated glob matching
	query := fmt.Sprintf("SELECT %s FROM policies WHERE enabled = true AND (scope_pattern = '' OR ? LIKE REPLACE(REPLACE(scope_pattern, '*', '%%'), '?', '_')) ORDER BY priority DESC", policyColumns)

	var rows []policyRow
	if err := r.db.SelectContext(ctx, &rows, query, scopePath); err != nil {
		return nil, wrapDBError("find_by_scope", "Policy", scopePath, err)
	}

	result := make([]*domain.Policy, len(rows))
	for i, row := range rows {
		result[i] = row.toDomain()
	}
	return result, nil
}

// ============================================================================
