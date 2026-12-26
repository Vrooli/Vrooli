package instance

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/provider"
)

var ErrReleaseNotFound = errors.New("release operation not found")

type Release struct {
	Key, Owner, InstanceID, Provider, ProviderInstanceID, Action, State, Reason string
	CreatedAt, UpdatedAt                                                        time.Time
}

// BeginRelease atomically claims a key. Reusing the key for changed immutable
// facts is rejected; an exact duplicate returns the existing durable receipt.
func (r Repository) BeginRelease(ctx context.Context, want Release, reservation string) (Release, bool, error) {
	return r.beginRelease(ctx, want, "", reservation, nil)
}

// BeginExpiry checks the original lease and claims its target in one database write.
func (r Repository) BeginExpiry(ctx context.Context, want Release, expiry, reservation string) (Release, bool, error) {
	if expiry == "" {
		return Release{}, false, errors.New("expiry required")
	}
	return r.beginRelease(ctx, want, expiry, reservation, nil)
}

// BeginReviewedRelease checks mutable review facts in the same write as
// the claim. A background renewal or relink can race the handler's read.
func (r Repository) BeginReviewedRelease(ctx context.Context, want Release, target Record) (Release, bool, error) {
	return r.beginRelease(ctx, want, "", target.ReservationID, &target)
}

func (r Repository) beginRelease(ctx context.Context, want Release, expiry, reservation string, reviewed *Record) (Release, bool, error) {
	var target Record
	if reviewed != nil {
		target = *reviewed
	}
	stamp := format(want.CreatedAt)
	res, err := r.DB.ExecContext(ctx, `INSERT INTO release_operations(idempotency_key,owner,instance_id,provider,provider_instance_id,action,state,reason,created_at,updated_at) SELECT ?,?,?,?,?,?,'pending','',?,?
 WHERE NOT EXISTS (SELECT 1 FROM release_operations WHERE instance_id=? AND provider=? AND provider_instance_id=? AND state<>'refused')
 AND EXISTS(SELECT 1 FROM instances WHERE id=? AND provider=? AND provider_instance_id=? AND tenant=? AND state NOT IN ('destroyed','INSTANCE_STATE_DESTROYED')
 AND (? OR (bridge_machine_id=? AND expires_at=? AND created_at=? AND state=?))
 AND reservation_id=? AND (?='' OR (expires_at=? AND state IN ('running','INSTANCE_STATE_RUNNING'))))
 ON CONFLICT(idempotency_key) DO NOTHING`, want.Key, want.Owner, want.InstanceID, want.Provider, want.ProviderInstanceID, want.Action, stamp, stamp, want.InstanceID, want.Provider, want.ProviderInstanceID, want.InstanceID, want.Provider, want.ProviderInstanceID, want.Owner, reviewed == nil, target.BridgeMachineID, format(target.ExpiresAt), format(target.CreatedAt), target.State, reservation, expiry, expiry)
	if err != nil {
		return Release{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Release{}, false, err
	}
	got, err := r.GetRelease(ctx, want.Key)
	if errors.Is(err, ErrReleaseNotFound) {
		return Release{}, false, errors.New("release target has changed or already has a receipt")
	}
	if err != nil {
		return Release{}, false, err
	}
	if got.Owner != want.Owner || got.InstanceID != want.InstanceID || got.Provider != want.Provider || got.ProviderInstanceID != want.ProviderInstanceID || got.Action != want.Action {
		return Release{}, false, errors.New("release idempotency key is already bound to different immutable facts")
	}
	return got, n == 1, nil
}

func (r Repository) GetRelease(ctx context.Context, key string) (Release, error) {
	return scanRelease(r.DB.QueryRowContext(ctx, releaseSelect+" WHERE idempotency_key=?", key))
}

const releaseSelect = `SELECT idempotency_key,owner,instance_id,provider,provider_instance_id,action,state,reason,created_at,updated_at FROM release_operations`

// TargetRelease recovers an operation after a lost reply, expiry or restart.
// Refusals allow another attempt. Any accepted claim supersedes those refusals.
func (r Repository) TargetRelease(ctx context.Context, target Record) (Release, error) {
	return scanRelease(r.DB.QueryRowContext(ctx, releaseSelect+`
 WHERE instance_id=? AND owner=? AND provider=? AND provider_instance_id=?
 ORDER BY state='refused', created_at DESC, rowid DESC LIMIT 1`,
		target.ID, target.Tenant, target.Provider, target.ProviderInstanceID))
}

func scanRelease(row *sql.Row) (Release, error) {
	var v Release
	var created, updated string
	err := row.Scan(&v.Key, &v.Owner, &v.InstanceID, &v.Provider, &v.ProviderInstanceID, &v.Action, &v.State, &v.Reason, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Release{}, ErrReleaseNotFound
	}
	if err != nil {
		return Release{}, fmt.Errorf("read release receipt: %w", err)
	}
	v.CreatedAt = parse(created)
	v.UpdatedAt = parse(updated)
	return v, nil
}

func (r Repository) SetReleaseState(ctx context.Context, key, state, reason string, now time.Time) (Release, error) {
	_, err := r.DB.ExecContext(ctx, `UPDATE release_operations SET state=?,reason=?,updated_at=? WHERE idempotency_key=? AND state IN ('pending','ambiguous')`, state, reason, format(now), key)
	if err != nil {
		return Release{}, err
	}
	return r.GetRelease(ctx, key)
}

// ReleaseRental executes only a newly claimed release. Both expiry and
// interactive release persist the verified end before closing usage.
func (r Repository) ReleaseRental(ctx context.Context, claim Release, p provider.AbsenceVerifier, reservation string, created time.Time, now func() time.Time, finalize func(context.Context, string, float64) error) (Release, error) {
	if p.Name() != claim.Provider || claim.State != "pending" || claim.ProviderInstanceID == "" {
		return Release{}, errors.New("invalid rental release claim")
	}
	// Consume the dispatch right before contacting the provider. A crash
	// after this write can only be recovered through readback.
	dispatch, err := r.DB.ExecContext(ctx, `UPDATE release_operations SET reason='awaiting provider readback'
 WHERE idempotency_key=? AND instance_id=? AND owner=? AND provider=? AND provider_instance_id=? AND action=? AND state='pending' AND reason=''
 AND EXISTS (SELECT 1 FROM instances i WHERE i.id=release_operations.instance_id
  AND i.tenant=release_operations.owner AND i.provider=release_operations.provider
  AND i.provider_instance_id=release_operations.provider_instance_id
  AND i.reservation_id=? AND i.created_at=? AND i.destroyed_at IN ('','1970-01-01T00:00:00Z')
  AND i.state NOT IN ('destroyed','INSTANCE_STATE_DESTROYED')
  AND (release_operations.action='release' OR (release_operations.action='expire'
    AND i.state IN ('running','INSTANCE_STATE_RUNNING') AND julianday(i.expires_at)<=julianday(?))))`,
		claim.Key, claim.InstanceID, claim.Owner, claim.Provider, claim.ProviderInstanceID, claim.Action,
		reservation, format(created), format(now().UTC()))
	if err != nil {
		return Release{}, err
	}
	if n, err := dispatch.RowsAffected(); err != nil || n != 1 {
		return Release{}, errors.New("release dispatch already claimed or unavailable")
	}
	readErr := provider.DestroyAndVerify(ctx, p, claim.ProviderInstanceID)
	return r.recordOutcome(ctx, claim, reservation, created, now().UTC(), finalize, readErr)
}

// ReconcileAbsent records an exact provider absence without issuing a second
// delete. A machine removed outside Compute Manager may have no release key.
func (r Repository) ReconcileAbsent(ctx context.Context, target Record, end time.Time, finalize func(context.Context, string, float64) error) error {
	claim := Release{InstanceID: target.ID, Owner: target.Tenant, Provider: target.Provider, ProviderInstanceID: target.ProviderInstanceID}
	err := r.DB.QueryRowContext(ctx, `SELECT idempotency_key FROM release_operations
 WHERE instance_id=? AND owner=? AND provider=? AND provider_instance_id=? AND state IN ('pending','ambiguous')`,
		target.ID, target.Tenant, target.Provider, target.ProviderInstanceID).Scan(&claim.Key)
	if errors.Is(err, sql.ErrNoRows) {
		// Keep settlement failure discoverable even for an out-of-band deletion.
		claim.Key = fmt.Sprintf("reconcile-%x", sha256.Sum256([]byte(target.ID)))
		claim.Action = "reconcile"
		claim.CreatedAt = end
		claim, _, err = r.BeginRelease(ctx, claim, target.ReservationID)
	}
	if err != nil {
		return err
	}
	receipt, err := r.recordOutcome(ctx, claim, target.ReservationID, target.CreatedAt, end, finalize, nil)
	if err != nil {
		return err
	}
	if receipt.State != "released" {
		return errors.New(receipt.Reason)
	}
	return nil
}

// UnconfirmedRelease keeps the reservation open and invalidates the last
// running observation when no exact provider readback is available.
func (r Repository) UnconfirmedRelease(ctx context.Context, claim Release, target Record, end time.Time) (Release, error) {
	return r.recordOutcome(ctx, claim, target.ReservationID, target.CreatedAt, end, nil, errors.New("provider absence unconfirmed"))
}

func (r Repository) recordOutcome(ctx context.Context, claim Release, reservation string, created, end time.Time, finalize func(context.Context, string, float64) error, readErr error) (Release, error) {
	finish := func(state, reason string) (Release, error) {
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return r.SetReleaseState(persist, claim.Key, state, reason, end)
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	state, stamp := "destroyed", format(end)
	if readErr != nil {
		state, stamp = "unknown", ""
	}
	result, err := r.DB.ExecContext(persist, `UPDATE instances SET state=?,destroyed_at=? WHERE id=? AND provider=? AND provider_instance_id=? AND tenant=? AND reservation_id=? AND state NOT IN ('destroyed','INSTANCE_STATE_DESTROYED')`, state, stamp, claim.InstanceID, claim.Provider, claim.ProviderInstanceID, claim.Owner, reservation)
	if err != nil {
		return finish("ambiguous", "could not persist release outcome; usage may continue")
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return Release{}, errors.New("rental already closed or changed during release")
	}
	if readErr != nil {
		return finish("ambiguous", "provider absence unconfirmed; usage remains open")
	}
	if reservation != "" && (created.IsZero() || created.After(end) || finalize == nil || finalize(ctx, reservation, rentalMinutes(created, end)) != nil) {
		return finish("failed", "provider absence verified; settlement unresolved")
	}
	return finish("released", "provider absence verified and usage closed")
}

// FinishLocalRelease commits the local target and its receipt together. A
// failed write must leave a recoverable claim, never a false released receipt.
func (r Repository) FinishLocalRelease(ctx context.Context, target Record, claim Release, end time.Time) (Release, error) {
	db, ok := r.DB.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return Release{}, errors.New("transactional release storage unavailable")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Release{}, err
	}
	defer tx.Rollback()
	update := func(query string, args ...any) error {
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.New("release target or receipt changed")
		}
		return nil
	}
	stamp := format(end)
	if err := update(`UPDATE instances SET state='destroyed',destroyed_at=?
 WHERE id=? AND provider=? AND provider_instance_id=? AND tenant=? AND bridge_machine_id=? AND reservation_id=?
 AND state NOT IN ('destroyed','INSTANCE_STATE_DESTROYED')`, stamp, claim.InstanceID, claim.Provider, claim.ProviderInstanceID, claim.Owner, target.BridgeMachineID, target.ReservationID); err != nil {
		return Release{}, err
	}
	reason := "local release completed"
	if claim.Provider == "adopted-vps" {
		if err := update(`UPDATE adopted_vps_instances SET adoption_state='released',credential_step_ref='',evidence_verified=FALSE,updated_at=? WHERE instance_id=?`, stamp, claim.InstanceID); err != nil {
			return Release{}, err
		}
		reason = "attachment released; the external provider may continue billing"
	}
	if err := update(`UPDATE release_operations SET state='released',reason=?,updated_at=?
 WHERE idempotency_key=? AND instance_id=? AND owner=? AND provider=? AND provider_instance_id=? AND action='release' AND state IN ('pending','ambiguous')`,
		reason, stamp, claim.Key, claim.InstanceID, claim.Owner, claim.Provider, claim.ProviderInstanceID); err != nil {
		return Release{}, err
	}
	if err := tx.Commit(); err != nil {
		return Release{}, err
	}
	return r.GetRelease(ctx, claim.Key)
}
