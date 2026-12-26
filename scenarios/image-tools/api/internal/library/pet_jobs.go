package library

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// A reservation is created before enqueue. The dispatcher may observe the job
// before the submitter sees its ID. Both bind the same pair, irrespective of order.
type petReservation struct {
	library, asset string
	revision       int64
	state, job     string
}

func validReservation(asset string, revision int64, op string) bool {
	return asset != "" && revision > 0 && strings.TrimSpace(op) != ""
}

func (r *SQLRepository) ReservePetDetectionJob(ctx context.Context, owner, lib, asset string, revision int64, op string) error {
	if !validReservation(asset, revision, op) {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		if err := petRegions.check(ctx, tx, lib, revision); err != nil {
			return err
		}
		var state string
		err := tx.QueryRowContext(ctx, `INSERT INTO photo_pet_detection_reservation(operation_id,library_id,asset_id,policy_revision,state,created_at)
SELECT ?,library_id,id,?,'reserved',? FROM photo_asset WHERE library_id=? AND id=?
ON CONFLICT(operation_id) DO UPDATE SET operation_id=excluded.operation_id
 WHERE library_id=excluded.library_id AND asset_id=excluded.asset_id AND policy_revision=excluded.policy_revision
RETURNING state`, op, revision, time.Now().UTC().Format(timestampFormat), lib, asset).Scan(&state)
		if errors.Is(err, sql.ErrNoRows) {
			if err = requireAssetOwner(ctx, tx, owner, lib, asset); err != nil {
				return err
			}
			return ErrInvalid
		}
		if state == "revoked" {
			return ErrPetPolicyDisabled
		}
		return err
	})
}

func reservationFor(ctx context.Context, tx *sql.Tx, op string) (petReservation, error) {
	var p petReservation
	err := tx.QueryRowContext(ctx, `SELECT library_id,asset_id,policy_revision,state,COALESCE(job_id,'')
FROM photo_pet_detection_reservation WHERE operation_id=?`, op).Scan(&p.library, &p.asset, &p.revision, &p.state, &p.job)
	return p, err
}

// Refuse to transfer an existing job to another photo, owner, or revision.
func (p petReservation) track(ctx context.Context, tx *sql.Tx, job string) error {
	var match bool
	err := tx.QueryRowContext(ctx, `INSERT INTO photo_pet_detection_job(job_id,library_id,asset_id,policy_revision,created_at)
SELECT ?,library_id,id,?,? FROM photo_asset WHERE library_id=? AND id=?
ON CONFLICT(job_id) DO UPDATE SET job_id=excluded.job_id
 WHERE library_id=excluded.library_id AND asset_id=excluded.asset_id AND policy_revision=excluded.policy_revision
RETURNING 1`, job, p.revision, time.Now().UTC().Format(timestampFormat), p.library, p.asset).Scan(&match)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (p petReservation) bind(ctx context.Context, tx *sql.Tx, op, job string) (bool, error) {
	if p.job != "" && p.job != job {
		return false, ErrInvalid
	}
	err := petRegions.check(ctx, tx, p.library, p.revision)
	if err != nil && !errors.Is(err, ErrPetPolicyDisabled) {
		return false, err
	}
	state := "claimed"
	if p.state == "revoked" || err != nil {
		state = "revoked"
	}
	if err = p.track(ctx, tx, job); err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE photo_pet_detection_reservation SET job_id=?,state=? WHERE operation_id=?`, job, state, op)
	return state == "revoked", err
}

func (r *SQLRepository) BindPetDetectionJob(ctx context.Context, owner, lib, asset string, revision int64, op, job string) error {
	if !validReservation(asset, revision, op) || strings.TrimSpace(job) == "" {
		return ErrInvalid
	}
	stale, err := withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) (bool, error) {
		p, err := reservationFor(ctx, tx, op)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		if p.library != lib || p.asset != asset || p.revision != revision {
			return false, ErrNotFound
		}
		return p.bind(ctx, tx, op, job)
	})
	// Keep cancellation tracking even if policy changed during submission.
	if stale {
		return ErrPetPolicyDisabled
	}
	return err
}

func claimReservation(ctx context.Context, tx *sql.Tx, op, job string) (petReservation, error) {
	p, err := reservationFor(ctx, tx, op)
	if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	// Recover jobs admitted by versions before reservations existed.
	err = tx.QueryRowContext(ctx, `SELECT library_id,asset_id,policy_revision FROM photo_pet_detection_job WHERE job_id=?`, job).Scan(&p.library, &p.asset, &p.revision)
	p.job = job
	return p, err
}

func (r *SQLRepository) ClaimPetDetectionJob(ctx context.Context, op, job, input string) (bool, error) {
	if strings.TrimSpace(op) == "" {
		return false, nil
	}
	var found, stale bool
	err := r.writeTx(ctx, func(tx *sql.Tx) error {
		p, err := claimReservation(ctx, tx, op, job)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if err = p.verifyInput(ctx, tx, job, input); err != nil {
			return err
		}
		stale, err = p.bind(ctx, tx, op, job)
		return err
	})
	if err == nil && stale {
		return true, ErrPetPolicyDisabled
	}
	return found, err
}

func (p petReservation) verifyInput(ctx context.Context, tx *sql.Tx, job, input string) error {
	var blob string
	err := tx.QueryRowContext(ctx, "SELECT blob_ref FROM photo_asset WHERE library_id=? AND id=?", p.library, p.asset).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPetPolicyDisabled
	}
	if err != nil {
		return err
	}
	if input == "" || input != blob || strings.TrimSpace(job) == "" {
		return ErrInvalid
	}
	return nil
}

func (r *SQLRepository) ReleasePetDetectionJobReservation(ctx context.Context, owner, op string) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(op) == "" {
		return ErrInvalid
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM photo_pet_detection_reservation WHERE operation_id=? AND state='reserved'
AND EXISTS (SELECT 1 FROM photo_library WHERE id=photo_pet_detection_reservation.library_id AND owner_key=?)`, op, owner)
	return err
}

func (r *SQLRepository) CompletePetDetectionJob(ctx context.Context, op, job string) error {
	if strings.TrimSpace(op) == "" || strings.TrimSpace(job) == "" {
		return ErrInvalid
	}
	return r.writeTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM photo_pet_detection_job WHERE job_id=?", job); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM photo_pet_detection_reservation WHERE operation_id=? AND (job_id IS NULL OR job_id=?)", op, job)
		return err
	})
}

func (r *SQLRepository) TrackPetDetectionJobForCancellation(ctx context.Context, owner, lib, asset string, revision int64, job string) error {
	if asset == "" || revision <= 0 || strings.TrimSpace(job) == "" {
		return ErrInvalid
	}
	p := petReservation{library: lib, asset: asset, revision: revision}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error { return p.track(ctx, tx, job) })
}

func (r *SQLRepository) ClearPetDetectionJob(ctx context.Context, owner, lib, job string) error {
	if strings.TrimSpace(job) == "" {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		removed, err := clearTracking(ctx, tx, lib, job, "")
		if err != nil {
			return err
		}
		if removed == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// A completed result clears tracking for its own picture only. A policy
// cancellation is scoped to the whole library and supplies no asset id.
func clearTracking(ctx context.Context, tx *sql.Tx, lib, job, asset string) (int, error) {
	var removed int
	for _, table := range []string{"photo_pet_detection_job", "photo_pet_detection_reservation"} {
		n, err := changedRows(tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE job_id=?1 AND library_id=?2 AND (?3='' OR asset_id=?3)", job, lib, asset))
		if err != nil {
			return 0, err
		}
		removed += n
	}
	return removed, nil
}
