package sessions

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

const DelegationLaunchKeyPrefix = "program-runtime/launch/"

// DelegationLaunch binds one caller intent to a private owner idempotency key
// before dispatch. The originating lease may be reclaimed before either the
// launch acknowledgement or the terminal usage receipt is delivered.
type DelegationLaunch struct {
	RequestKey      string
	Authority       string
	IntentDigest    string
	OwnerKey        string
	OriginSessionID string
	RemainingMicros int64 // -1 means the originating session had no ceiling.
}

func (m *Manager) ReserveDelegationLaunch(ctx context.Context, sessionID, requestKey, authority, intentDigest string) (DelegationLaunch, error) {
	launch, err := m.repo.ReserveDelegationLaunch(ctx, DelegationLaunch{
		RequestKey: requestKey, Authority: authority, IntentDigest: intentDigest,
		OwnerKey: DelegationLaunchKeyPrefix + uuid.NewString(), OriginSessionID: sessionID,
	})
	if err != nil {
		return DelegationLaunch{}, err
	}
	if launch.Authority != authority || launch.IntentDigest != intentDigest {
		return DelegationLaunch{}, ErrDelegationNotOwned
	}
	return launch, nil
}

// EnsureDelegationLaunchAvailable runs only before a new owner dispatch.
// Existing owner executions skip this check and settle through the receipt path.
func (m *Manager) EnsureDelegationLaunchAvailable(ctx context.Context, launch DelegationLaunch, sessionID string) error {
	current, err := m.repo.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	if err := checkDelegationCeiling(current); err != nil {
		return err
	}
	if sessionID != launch.OriginSessionID {
		origin, err := m.repo.Get(ctx, launch.OriginSessionID)
		if err == nil {
			return checkDelegationCeiling(origin)
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	if launch.RemainingMicros == 0 {
		return &SpendExceededError{Kind: "delegated_run"}
	}
	return nil
}

func checkDelegationCeiling(session *Session) error {
	if session.DelegationCeilingMicros > 0 && session.DelegationCostMicros >= session.DelegationCeilingMicros {
		return &SpendExceededError{Kind: "delegated_run", Ceiling: session.DelegationCeilingMicros, Accumulated: session.DelegationCostMicros}
	}
	return nil
}

func (m *Manager) GetDelegationLaunch(ctx context.Context, requestKey, authority string) (DelegationLaunch, error) {
	launch, err := m.repo.GetDelegationLaunch(ctx, requestKey)
	if err != nil {
		return DelegationLaunch{}, err
	}
	if launch.Authority != authority {
		return DelegationLaunch{}, ErrDelegationNotOwned
	}
	return launch, nil
}

func (m *Manager) GetLaunchedDelegation(ctx context.Context, launch DelegationLaunch) (*Delegation, error) {
	return m.repo.GetLaunchedDelegation(ctx, launch.OwnerKey)
}

func (m *Manager) RecordLaunchedDelegation(ctx context.Context, launch DelegationLaunch, executionID, owner, workflowKey, status string) error {
	return m.repo.SaveDelegation(ctx, &Delegation{
		SessionID: launch.OriginSessionID, ExecutionID: executionID, Owner: owner,
		WorkflowKey: workflowKey, IdempotencyKey: launch.OwnerKey,
		CreatedAt: m.options.Clock.Now().UTC(), LastStatus: normalizeDelegationStatus(status),
	})
}

func (m *Manager) SettleRecoveredDelegation(ctx context.Context, launch DelegationLaunch, sessionID, executionID, status string, costMicros int64, measured bool, note string) (bool, error) {
	if !IsTerminalDelegationStatus(status) {
		return false, errors.New("delegation usage requires a terminal status")
	}
	applied, err := m.repo.SettleRecoveredDelegation(ctx, launch, sessionID, executionID, normalizeDelegationStatus(status), costMicros, measured, note)
	if err != nil {
		accountingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		return applied, errors.Join(err, m.MarkAccountingUnknown(accountingCtx, sessionID))
	}
	return applied, nil
}

func (r *sqliteRepository) ReserveDelegationLaunch(ctx context.Context, candidate DelegationLaunch) (DelegationLaunch, error) {
	_, err := r.db.ExecContext(ctx, `INSERT INTO delegation_launches
		(request_key, authority, intent_digest, owner_key, origin_session_id, remaining_micros)
		SELECT ?, ?, ?, ?, id, CASE WHEN delegation_ceiling_micros > 0 THEN MAX(0, delegation_ceiling_micros - delegation_cost_micros) ELSE -1 END
		FROM sessions WHERE id = ? ON CONFLICT(request_key) DO NOTHING`,
		candidate.RequestKey, candidate.Authority, candidate.IntentDigest, candidate.OwnerKey, candidate.OriginSessionID)
	if err != nil {
		return DelegationLaunch{}, err
	}
	launch, err := r.GetDelegationLaunch(ctx, candidate.RequestKey)
	if errors.Is(err, ErrDelegationNotFound) {
		return DelegationLaunch{}, ErrNotFound
	}
	return launch, err
}

func (r *sqliteRepository) GetDelegationLaunch(ctx context.Context, requestKey string) (DelegationLaunch, error) {
	var launch DelegationLaunch
	err := r.db.QueryRowContext(ctx, `SELECT request_key, authority, intent_digest, owner_key, origin_session_id, remaining_micros
		FROM delegation_launches WHERE request_key = ?`, requestKey).
		Scan(&launch.RequestKey, &launch.Authority, &launch.IntentDigest, &launch.OwnerKey, &launch.OriginSessionID, &launch.RemainingMicros)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrDelegationNotFound
	}
	return launch, err
}

func (r *sqliteRepository) GetLaunchedDelegation(ctx context.Context, key string) (*Delegation, error) {
	var d Delegation
	var created string
	var settled int
	err := r.db.QueryRowContext(ctx, `SELECT session_id, execution_id, owner, workflow_key, idempotency_key, created_at, last_status, usage_settled
		FROM session_delegations WHERE idempotency_key = ? AND idempotency_key GLOB 'program-runtime/launch/*'`, key).
		Scan(&d.SessionID, &d.ExecutionID, &d.Owner, &d.WorkflowKey, &d.IdempotencyKey, &created, &d.LastStatus, &settled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDelegationNotFound
	}
	if err != nil {
		return nil, err
	}
	d.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return nil, err
	}
	d.UsageSettled = settled != 0
	return &d, nil
}

func (r *sqliteRepository) SettleRecoveredDelegation(ctx context.Context, launch DelegationLaunch, sessionID, executionID, status string, costMicros int64, measured bool, note string) (bool, error) {
	return r.settleDelegation(ctx, launch.OriginSessionID, sessionID, executionID, status, costMicros, measured, note, launch.RemainingMicros)
}

func (r *memoryRepository) ReserveDelegationLaunch(_ context.Context, candidate DelegationLaunch) (DelegationLaunch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.launches[candidate.RequestKey]; ok {
		return existing, nil
	}
	session := r.sessions[candidate.OriginSessionID]
	if session == nil {
		return DelegationLaunch{}, ErrNotFound
	}
	candidate.RemainingMicros = -1
	if session.DelegationCeilingMicros > 0 {
		candidate.RemainingMicros = max(0, session.DelegationCeilingMicros-session.DelegationCostMicros)
	}
	r.launches[candidate.RequestKey] = candidate
	return candidate, nil
}

func (r *memoryRepository) GetDelegationLaunch(_ context.Context, requestKey string) (DelegationLaunch, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if launch, ok := r.launches[requestKey]; ok {
		return launch, nil
	}
	return DelegationLaunch{}, ErrDelegationNotFound
}

func (r *memoryRepository) GetLaunchedDelegation(_ context.Context, key string) (*Delegation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if delegation := r.findLaunchedDelegation(key); delegation != nil {
		return cloneDelegation(delegation), nil
	}
	return nil, ErrDelegationNotFound
}

// Caller holds the repository lock.
func (r *memoryRepository) findLaunchedDelegation(key string) *Delegation {
	for _, d := range r.delegations {
		if d.IdempotencyKey == key {
			return d
		}
	}
	return nil
}

func (r *memoryRepository) SettleRecoveredDelegation(_ context.Context, launch DelegationLaunch, sessionID, executionID, status string, costMicros int64, measured bool, note string) (bool, error) {
	return r.settleDelegation(launch.OriginSessionID, sessionID, executionID, status, costMicros, measured, note, launch.RemainingMicros)
}
