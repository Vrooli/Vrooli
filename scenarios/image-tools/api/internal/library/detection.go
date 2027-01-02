package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Only these two internal descriptions select SQL identifiers. Client input is
// always bound as data. Neither region type implies an identity assignment.
type regionStore struct {
	kind, subject, policy, regions, links, key string
	disabled                                   error
}

var (
	faceRegions = regionStore{"face", "person", "photo_library_face_policy", "photo_face_detection", "photo_face_subject", "face_id", ErrPolicyDisabled}
	petRegions  = regionStore{"pet", "pet", "photo_library_pet_policy", "photo_pet_detection", "photo_pet_detection_subject", "detection_id", ErrPetPolicyDisabled}
)

func validSpan(origin, length float64) bool {
	// Tolerate a rounding error at the far edge. Positive range checks also
	// reject a NaN produced by a detector before it can clear existing links.
	return origin >= 0 && origin <= 1 && length > 0 && length <= 1 && origin+length <= 1.000001
}

func validScore(v float64) bool { return v >= 0 && v <= 1 }

type policyState struct {
	enabled  bool
	revision int64
	updated  *time.Time
	pending  int
}

func (s regionStore) read(ctx context.Context, q SQLReader, lib string) (policyState, error) {
	var p policyState
	var stamp string
	pending := "0"
	if s.kind == "pet" {
		pending = "(SELECT COUNT(*) FROM photo_pet_detection_job WHERE library_id=p.library_id)"
	}
	err := q.QueryRowContext(ctx, "SELECT enabled,revision,updated_at,"+pending+" FROM "+s.policy+" p WHERE library_id=?", lib).
		Scan(&p.enabled, &p.revision, &stamp, &p.pending)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return policyState{}, err
	}
	updated, err := time.Parse(timestampFormat, stamp)
	if err != nil {
		return policyState{}, err
	}
	p.updated = &updated
	return p, nil
}

func (s regionStore) check(ctx context.Context, q SQLReader, lib string, revision int64) error {
	var ok bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+s.policy+` WHERE library_id=? AND enabled=1 AND revision=?)`, lib, revision).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return s.disabled
	}
	return nil
}

type policyChange struct {
	policyState
	cancel []string
}

// Owner changes and authorized configuration imports share the same revision
// fence. Replaying a configuration does not revoke work when nothing changed.
func (s regionStore) set(ctx context.Context, tx *sql.Tx, lib string, enabled, merge bool) (policyChange, error) {
	var change policyChange
	if merge {
		before, err := s.read(ctx, tx, lib)
		if err != nil {
			return change, err
		}
		if before.enabled == enabled {
			return policyChange{policyState: before}, nil
		}
	}
	now := time.Now().UTC()
	change.policyState = policyState{enabled: enabled, updated: &now}
	err := tx.QueryRowContext(ctx, `INSERT INTO `+s.policy+`(library_id,enabled,revision,updated_at) VALUES(?,?,1,?)
ON CONFLICT(library_id) DO UPDATE SET enabled=excluded.enabled,revision=revision+1,updated_at=excluded.updated_at
RETURNING revision`, lib, enabled, now.Format(timestampFormat)).Scan(&change.revision)
	if err != nil {
		return change, err
	}
	outcome := "enabled"
	if !enabled {
		outcome = "disabled"
		if change.cancel, err = s.clear(ctx, tx, lib); err != nil {
			return change, err
		}
	}
	return change, recordLibraryAudit(ctx, tx, lib, s.kind+"_policy_changed", "", "", int(change.revision), outcome)
}

func (s regionStore) clear(ctx context.Context, tx *sql.Tx, lib string) ([]string, error) {
	for _, table := range []string{s.links, s.regions} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE library_id=?", lib); err != nil {
			return nil, err
		}
	}
	if s.kind != "pet" {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE photo_pet_detection_reservation SET state='revoked' WHERE library_id=?", lib); err != nil {
		return nil, err
	}
	return libraryRows(ctx, tx, scanString, "SELECT job_id FROM photo_pet_detection_job WHERE library_id=? ORDER BY created_at,job_id", lib)

}

func (s regionStore) replace(ctx context.Context, tx *sql.Tx, lib, asset string, revision int64) error {
	if asset == "" || revision <= 0 {
		return ErrInvalid
	}
	if err := s.check(ctx, tx, lib, revision); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM photo_asset WHERE library_id=? AND id=?)`, lib, asset).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM "+s.regions+" WHERE library_id=? AND asset_id=?", lib, asset)
	return err
}

func (s regionStore) assign(ctx context.Context, r *SQLRepository, owner, lib, asset, id, subject string) error {
	if asset == "" || id == "" || subject == "" {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		query := fmt.Sprintf(`INSERT INTO %[1]s(library_id,asset_id,%[2]s,subject_id,created_at)
SELECT d.library_id,d.asset_id,d.id,s.id,? FROM %[3]s d
JOIN photo_subject s ON s.library_id=d.library_id AND s.id=? AND s.kind=?
JOIN %[4]s p ON p.library_id=d.library_id AND p.enabled=1
WHERE d.id=? AND d.library_id=? AND d.asset_id=?
ON CONFLICT(%[2]s) DO UPDATE SET subject_id=excluded.subject_id,created_at=excluded.created_at`, s.links, s.key, s.regions, s.policy)
		if err := requireChange(tx.ExecContext(ctx, query, folderTimestamp(time.Now()), subject, s.subject, id, lib, asset)); err != nil {
			return err
		}
		return recordLibraryAudit(ctx, tx, lib, s.kind+"_subject_assigned", id, subject, 0, "")
	})
}

func (s regionStore) remove(ctx context.Context, r *SQLRepository, owner, lib, asset, id string) error {
	if asset == "" || id == "" {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		var subject string
		err := tx.QueryRowContext(ctx, "DELETE FROM "+s.links+" WHERE "+s.key+"=? AND library_id=? AND asset_id=? RETURNING subject_id", id, lib, asset).Scan(&subject)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return recordLibraryAudit(ctx, tx, lib, s.kind+"_subject_removed", id, subject, 0, "")
	})
}
