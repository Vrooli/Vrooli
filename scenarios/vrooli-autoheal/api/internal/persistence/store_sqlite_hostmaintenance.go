package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/hostmaintenance"
)

// The scenario store is the only durable implementation of the feature.
var _ hostmaintenance.Store = (*Store)(nil)

// GetMaintenanceBaseline returns the first unreclaimable reading of a boot, or
// nil when that boot has not been observed yet.
func (s *Store) GetMaintenanceBaseline(ctx context.Context, bootID, fingerprint string) (*hostmaintenance.Baseline, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT boot_id, fingerprint, unreclaimable_bytes, observed_at, generation
		FROM host_maintenance_baselines
		WHERE boot_id = ? AND fingerprint = ?
	`, bootID, fingerprint)
	return scanMaintenanceBaseline(row)
}

// EnsureMaintenanceBaseline writes the first observation of a boot and returns
// the row that is actually stored. A repeated call within the same boot returns
// the original baseline untouched; refreshing it would hide a slow leak.
func (s *Store) EnsureMaintenanceBaseline(ctx context.Context, baseline hostmaintenance.Baseline) (*hostmaintenance.Baseline, error) {
	if baseline.BootID == "" || baseline.Fingerprint == "" {
		return nil, fmt.Errorf("host maintenance baseline requires boot_id and fingerprint")
	}
	if baseline.ObservedAt.IsZero() {
		baseline.ObservedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO host_maintenance_baselines (boot_id, fingerprint, unreclaimable_bytes, observed_at, generation, updated_at)
		VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT(boot_id, fingerprint) DO NOTHING
	`, baseline.BootID, baseline.Fingerprint, int64(baseline.Bytes), baseline.ObservedAt.UTC().Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, fmt.Errorf("insert host maintenance baseline: %w", err)
	}
	stored, err := s.GetMaintenanceBaseline(ctx, baseline.BootID, baseline.Fingerprint)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return nil, fmt.Errorf("host maintenance baseline %s/%s was not stored", baseline.BootID, baseline.Fingerprint)
	}
	return stored, nil
}

// AdvanceMaintenanceGeneration starts a new episode for a boot. A cleared
// condition advances the generation so a late answer to the old ask cannot
// authorize the new one.
func (s *Store) AdvanceMaintenanceGeneration(ctx context.Context, bootID, fingerprint string) (int, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE host_maintenance_baselines
		SET generation = generation + 1, updated_at = ?
		WHERE boot_id = ? AND fingerprint = ?
	`, time.Now().UTC().Format(time.RFC3339Nano), bootID, fingerprint)
	if err != nil {
		return 0, fmt.Errorf("advance host maintenance generation: %w", err)
	}
	if affected, rowsErr := result.RowsAffected(); rowsErr == nil && affected == 0 {
		return 0, nil
	}
	baseline, err := s.GetMaintenanceBaseline(ctx, bootID, fingerprint)
	if err != nil || baseline == nil {
		return 0, err
	}
	return baseline.Generation, nil
}

func scanMaintenanceBaseline(row rowScanner) (*hostmaintenance.Baseline, error) {
	var baseline hostmaintenance.Baseline
	var observedAt any
	var bytes int64
	if err := row.Scan(&baseline.BootID, &baseline.Fingerprint, &bytes, &observedAt, &baseline.Generation); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan host maintenance baseline: %w", err)
	}
	parsed, err := parseDBTime(observedAt)
	if err != nil {
		return nil, fmt.Errorf("parse host maintenance baseline time: %w", err)
	}
	baseline.Bytes = uint64(bytes)
	baseline.ObservedAt = parsed.UTC()
	return &baseline, nil
}

// GetMaintenanceAsk returns one durable maintenance ask, or nil.
func (s *Store) GetMaintenanceAsk(ctx context.Context, id string) (*operatordecision.PendingAsk, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, subject, state, raised_at, expires_at, event_id, published, resolved_at, resolved_by, extra_json
		FROM host_maintenance_asks WHERE id = ?
	`, id)
	return scanMaintenanceAsk(row)
}

// PutMaintenanceAsk inserts or replaces one maintenance ask. It round-trips the
// event id and publication flag so a failed publish can retry the same event.
func (s *Store) PutMaintenanceAsk(ctx context.Context, ask *operatordecision.PendingAsk) error {
	if ask == nil || ask.ID == "" {
		return fmt.Errorf("host maintenance ask requires an id")
	}
	extra := ask.Extra
	if extra == nil {
		extra = map[string]string{}
	}
	extraJSON, err := json.Marshal(extra)
	if err != nil {
		return fmt.Errorf("marshal host maintenance ask extra: %w", err)
	}
	var resolvedAt any
	if ask.ResolvedAt != nil {
		resolvedAt = ask.ResolvedAt.UTC().Format(time.RFC3339Nano)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO host_maintenance_asks (id, subject, state, raised_at, expires_at, event_id, published, resolved_at, resolved_by, extra_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			subject=excluded.subject, state=excluded.state, raised_at=excluded.raised_at, expires_at=excluded.expires_at,
			event_id=excluded.event_id, published=excluded.published, resolved_at=excluded.resolved_at,
			resolved_by=excluded.resolved_by, extra_json=excluded.extra_json
	`, ask.ID, ask.Subject, ask.State, ask.RaisedAt.UTC().Format(time.RFC3339Nano), ask.ExpiresAt.UTC().Format(time.RFC3339Nano),
		ask.EventID, boolInt(ask.Published), resolvedAt, ask.ResolvedBy, extraJSON)
	if err != nil {
		return fmt.Errorf("upsert host maintenance ask: %w", err)
	}
	return nil
}

// CountOutstandingMaintenanceAsks counts un-decided, un-expired asks for the
// subject, for the substrate's anti-flood cap.
func (s *Store) CountOutstandingMaintenanceAsks(ctx context.Context, subject string, now time.Time) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM host_maintenance_asks
		WHERE subject = ? AND state = ? AND expires_at > ?
	`, subject, operatordecision.PendingStatePending, now.UTC().Format(time.RFC3339Nano)).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count host maintenance asks: %w", err)
	}
	return count, nil
}

func scanMaintenanceAsk(row rowScanner) (*operatordecision.PendingAsk, error) {
	var ask operatordecision.PendingAsk
	var raisedAt, expiresAt any
	var resolvedAt any
	var published int
	var extraJSON []byte
	if err := row.Scan(&ask.ID, &ask.Subject, &ask.State, &raisedAt, &expiresAt, &ask.EventID, &published, &resolvedAt, &ask.ResolvedBy, &extraJSON); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan host maintenance ask: %w", err)
	}
	var err error
	if ask.RaisedAt, err = parseDBTime(raisedAt); err != nil {
		return nil, fmt.Errorf("parse host maintenance ask raised_at: %w", err)
	}
	if ask.ExpiresAt, err = parseDBTime(expiresAt); err != nil {
		return nil, fmt.Errorf("parse host maintenance ask expires_at: %w", err)
	}
	if resolvedAt != nil {
		parsed, parseErr := parseDBTime(resolvedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("parse host maintenance ask resolved_at: %w", parseErr)
		}
		ask.ResolvedAt = &parsed
	}
	ask.Published = published != 0
	if len(extraJSON) > 0 {
		if err := json.Unmarshal(extraJSON, &ask.Extra); err != nil {
			return nil, fmt.Errorf("unmarshal host maintenance ask extra: %w", err)
		}
	}
	return &ask, nil
}

// ActiveMaintenanceSuppression returns the suppression currently keeping the ask
// closed for this fingerprint and boot, or nil.
func (s *Store) ActiveMaintenanceSuppression(ctx context.Context, fingerprint, bootID string, now time.Time) (*hostmaintenance.Suppression, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT fingerprint, boot_id, kind, until, reason, decision_id, created_at
		FROM host_maintenance_suppressions
		WHERE fingerprint = ? AND (boot_id = '' OR boot_id = ?) AND until > ?
		ORDER BY until DESC
		LIMIT 1
	`, fingerprint, bootID, now.UTC().Format(time.RFC3339Nano))
	var suppression hostmaintenance.Suppression
	var until, createdAt any
	if err := row.Scan(&suppression.Fingerprint, &suppression.BootID, &suppression.Kind, &until, &suppression.Reason, &suppression.DecisionID, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan host maintenance suppression: %w", err)
	}
	var err error
	if suppression.Until, err = parseDBTime(until); err != nil {
		return nil, fmt.Errorf("parse host maintenance suppression until: %w", err)
	}
	if suppression.CreatedAt, err = parseDBTime(createdAt); err != nil {
		return nil, fmt.Errorf("parse host maintenance suppression created_at: %w", err)
	}
	return &suppression, nil
}

// RecordMaintenanceSuppression appends one operator suppression. Rows are kept
// rather than replaced: the history of who deferred the ask is forensic.
func (s *Store) RecordMaintenanceSuppression(ctx context.Context, suppression hostmaintenance.Suppression) error {
	if suppression.Fingerprint == "" || suppression.Kind == "" || suppression.Until.IsZero() {
		return fmt.Errorf("host maintenance suppression requires fingerprint, kind and until")
	}
	createdAt := suppression.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO host_maintenance_suppressions (fingerprint, boot_id, kind, until, reason, decision_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, suppression.Fingerprint, suppression.BootID, suppression.Kind, suppression.Until.UTC().Format(time.RFC3339Nano),
		suppression.Reason, suppression.DecisionID, createdAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("insert host maintenance suppression: %w", err)
	}
	return nil
}

// ConsumeMaintenanceGrant marks a still-pending grant as executed. The WHERE
// clause is the guard: a retry after a successful schedule finds nothing to
// update and reports the grant as already consumed, never as a second reboot.
func (s *Store) ConsumeMaintenanceGrant(ctx context.Context, grantID string, at time.Time) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE host_maintenance_grants SET state = ? WHERE grant_id = ? AND state = ?`,
		hostmaintenance.GrantStateConsumed, grantID, hostmaintenance.GrantStatePendingExecution)
	if err != nil {
		return fmt.Errorf("consume host maintenance grant: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return fmt.Errorf("host maintenance grant %s is not pending execution", grantID)
	}
	return nil
}

// RecordMaintenanceGrant writes the one grant an approved ask may own. It
// returns false when the decision id already has a grant, so a replayed
// resolution cannot mint a second authorisation.
func (s *Store) RecordMaintenanceGrant(ctx context.Context, grant hostmaintenance.Grant) (bool, error) {
	if grant.GrantID == "" || grant.DecisionID == "" || grant.BootID == "" || grant.Fingerprint == "" || grant.Generation < 1 {
		return false, fmt.Errorf("host maintenance grant requires grant_id, decision_id, boot_id, fingerprint and generation")
	}
	if grant.State == "" {
		grant.State = hostmaintenance.GrantStatePendingExecution
	}
	createdAt := grant.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO host_maintenance_grants (grant_id, boot_id, fingerprint, generation, decision_id, not_before, expires_at, state, approved_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING
	`, grant.GrantID, grant.BootID, grant.Fingerprint, grant.Generation, grant.DecisionID,
		grant.NotBefore.UTC().Format(time.RFC3339Nano), grant.ExpiresAt.UTC().Format(time.RFC3339Nano),
		grant.State, grant.ApprovedBy, createdAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, fmt.Errorf("insert host maintenance grant: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("host maintenance grant insert result: %w", err)
	}
	return affected == 1, nil
}

// ActiveMaintenanceGrant returns the live authorisation for this episode, or nil.
func (s *Store) ActiveMaintenanceGrant(ctx context.Context, fingerprint, bootID string, generation int, now time.Time) (*hostmaintenance.Grant, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT grant_id, boot_id, fingerprint, generation, decision_id, not_before, expires_at, state, approved_by, created_at
		FROM host_maintenance_grants
		WHERE fingerprint = ? AND boot_id = ? AND generation = ? AND state = ? AND expires_at > ?
		ORDER BY created_at DESC
		LIMIT 1
	`, fingerprint, bootID, generation, hostmaintenance.GrantStatePendingExecution, now.UTC().Format(time.RFC3339Nano))
	return scanMaintenanceGrant(row)
}

// GetMaintenanceGrant returns one grant by id, for a later executor and for
// operators auditing an authorisation.
func (s *Store) GetMaintenanceGrant(ctx context.Context, grantID string) (*hostmaintenance.Grant, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT grant_id, boot_id, fingerprint, generation, decision_id, not_before, expires_at, state, approved_by, created_at
		FROM host_maintenance_grants WHERE grant_id = ?
	`, grantID)
	return scanMaintenanceGrant(row)
}

func scanMaintenanceGrant(row rowScanner) (*hostmaintenance.Grant, error) {
	var grant hostmaintenance.Grant
	var notBefore, expiresAt, createdAt any
	if err := row.Scan(&grant.GrantID, &grant.BootID, &grant.Fingerprint, &grant.Generation, &grant.DecisionID,
		&notBefore, &expiresAt, &grant.State, &grant.ApprovedBy, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan host maintenance grant: %w", err)
	}
	var err error
	if grant.NotBefore, err = parseDBTime(notBefore); err != nil {
		return nil, fmt.Errorf("parse host maintenance grant not_before: %w", err)
	}
	if grant.ExpiresAt, err = parseDBTime(expiresAt); err != nil {
		return nil, fmt.Errorf("parse host maintenance grant expires_at: %w", err)
	}
	if grant.CreatedAt, err = parseDBTime(createdAt); err != nil {
		return nil, fmt.Errorf("parse host maintenance grant created_at: %w", err)
	}
	return &grant, nil
}

// RevokeMaintenanceGrants closes any live authorisation for an episode whose
// condition cleared. A pending grant from that episode must not reboot a host
// that no longer needs it.
func (s *Store) RevokeMaintenanceGrants(ctx context.Context, fingerprint, bootID string, generation int, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE host_maintenance_grants
		SET state = ?
		WHERE fingerprint = ? AND boot_id = ? AND generation = ? AND state = ?
	`, hostmaintenance.GrantStateRevoked, fingerprint, bootID, generation, hostmaintenance.GrantStatePendingExecution)
	if err != nil {
		return fmt.Errorf("revoke host maintenance grants: %w", err)
	}
	return nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
