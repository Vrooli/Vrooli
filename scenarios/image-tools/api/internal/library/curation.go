package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

func withCaptureDate(metadata, override string, modified time.Time) (string, error) {
	var fields map[string]any
	if err := json.Unmarshal([]byte(metadata), &fields); err != nil {
		return "", ErrInvalid
	}
	if override != "" {
		t, err := time.Parse(time.RFC3339Nano, override)
		if err != nil {
			return "", ErrInvalid
		}
		fields["capture_time_utc"] = t.UTC().Format(timestampFormat)
		fields["date_source"] = "provided"
	} else if fields["capture_time_utc"] == nil && !modified.IsZero() {
		fields["capture_time_utc"] = modified.UTC().Format(timestampFormat)
		fields["date_source"] = "modified"
	} else {
		return metadata, nil
	}
	encoded, err := json.Marshal(fields)
	return string(encoded), err
}

// A user may add a date or album. Only server-held provenance can mark a made
// image or impose an automatic restriction on it.
func recordImportDetails(ctx context.Context, tx *sql.Tx, in AssetInput, a Asset, now string) error {
	if len(in.Facts) > 0 {
		facts, err := json.Marshal(in.Facts)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE photo_asset SET facts_json=json_patch(facts_json,?), private=MAX(private,?) WHERE id=?", string(facts), requiresPrivate(in.Facts), a.ID); err != nil {
			return err
		}
	}
	if album := norm.NFC.String(strings.TrimSpace(in.Album)); album != "" {
		if !utf8.ValidString(album) || utf8.RuneCountInString(album) > 64 {
			return ErrInvalid
		}
		key := norm.NFC.String(strings.ToLower(album))
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_album(id,library_id,label,label_key,created_at,updated_at)
VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,label_key) DO NOTHING`, uuid.NewString(), a.LibraryID, album, key, now, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_album_asset(album_id,library_id,asset_id,added_at)
SELECT id,library_id,?,? FROM photo_album WHERE library_id=? AND label_key=? ON CONFLICT DO NOTHING`, a.ID, now, a.LibraryID, key)
		return err
	}
	return nil
}
func requiresPrivate(facts map[string]string) bool {
	return facts["picture.private"] == "yes" || facts["picture.sexual"] == "yes"
}

const realPersonSQL = `(EXISTS(SELECT 1 FROM photo_asset_subject x JOIN photo_subject s ON s.id=x.subject_id WHERE x.asset_id=a.id AND s.kind='person')
OR (json_extract(a.facts_json,'$."picture.made"')='taken' AND EXISTS(SELECT 1 FROM photo_face_detection d WHERE d.asset_id=a.id)))`

func (r *SQLRepository) PhotoFacts(ctx context.Context, owner, id string) (string, map[string]string, error) {
	var blob, raw string
	var private, named bool
	err := r.read.QueryRowContext(ctx, `SELECT a.blob_ref,a.facts_json,a.private,
`+realPersonSQL+`
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.id=? AND l.owner_key=?`, id, owner).Scan(&blob, &raw, &private, &named)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, err
	}
	var facts map[string]string
	if err = json.Unmarshal([]byte(raw), &facts); err != nil || facts == nil {
		return "", nil, ErrInvalid
	}
	if private {
		facts["picture.private"] = "yes"
	} else {
		facts["picture.private"] = "no"
	}
	if named {
		facts["person.real"] = "yes"
	}
	return blob, facts, nil
}

func (r *SQLRepository) SetPrivate(ctx context.Context, owner, library, id string, private bool) (Asset, error) {
	tx, err := r.db.(sqlTransactor).BeginTx(ctx, nil)
	if err != nil {
		return Asset{}, err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT facts_json FROM photo_asset WHERE id=? AND library_id=? AND EXISTS(SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, id, library, library, owner).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, err
	}
	var facts map[string]string
	if json.Unmarshal([]byte(raw), &facts) != nil || (!private && requiresPrivate(facts)) {
		return Asset{}, ErrPermissionDenied
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_asset SET private=? WHERE id=?`, private, id); err != nil {
		return Asset{}, err
	}
	if err = recordLibraryAudit(ctx, tx, library, "privacy_changed", id, "", 1, fmt.Sprint(private)); err != nil {
		return Asset{}, err
	}
	if err = tx.Commit(); err != nil {
		return Asset{}, err
	}
	return r.GetAsset(ctx, owner, library, id)
}

func (r *SQLRepository) RenameSubject(ctx context.Context, owner, library, id, label string) (Subject, error) {
	label = norm.NFC.String(strings.TrimSpace(label))
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 {
		return Subject{}, ErrInvalid
	}
	tx, err := r.db.(sqlTransactor).BeginTx(ctx, nil)
	if err != nil {
		return Subject{}, err
	}
	defer tx.Rollback()
	s, err := scanSubject(tx.QueryRowContext(ctx, `UPDATE photo_subject SET label=?,normalized_label=? WHERE id=? AND library_id=? AND EXISTS(SELECT 1 FROM photo_library WHERE id=? AND owner_key=?) RETURNING id,library_id,kind,label,created_at`, label, norm.NFC.String(strings.ToLower(label)), id, library, library, owner))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return Subject{}, ErrAlreadyExists
		}
		return Subject{}, err
	}
	if err = recordLibraryAudit(ctx, tx, library, "subject_renamed", id, "", 1, ""); err != nil {
		return Subject{}, err
	}
	return s, tx.Commit()
}

// Deleting an assignment alone leaves a detection with the person's geometry
// and allows a late worker to recreate it. Remove associated regions and retire
// that policy revision in the same transaction as the subject and snapshots.
func eraseSubjectData(ctx context.Context, tx *sql.Tx, owner, library, id string) error {
	var kind, label string
	err := tx.QueryRowContext(ctx, "SELECT s.kind,s.normalized_label FROM photo_subject s JOIN photo_library l ON s.library_id=l.id WHERE s.id=? AND s.library_id=? AND l.owner_key=?", id, library, owner).Scan(&kind, &label)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind == "person" {
		if _, err = tx.ExecContext(ctx, `UPDATE photo_analysis SET state='off',failure='forgotten' WHERE looker='faces' AND library_id=? AND asset_id IN
 (SELECT asset_id FROM photo_asset_subject WHERE subject_id=? UNION SELECT asset_id FROM photo_face_subject WHERE subject_id=?)`, library, id, id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM photo_face_detection WHERE library_id=? AND
(id IN (SELECT face_id FROM photo_face_subject WHERE subject_id=?) OR
 (asset_id IN (SELECT asset_id FROM photo_asset_subject WHERE subject_id=?) AND NOT EXISTS(SELECT 1 FROM photo_face_subject WHERE face_id=photo_face_detection.id)))`, library, id, id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE photo_library_face_policy SET revision=revision+1 WHERE library_id=?", library); err != nil {
			return err
		}
	} else {
		if _, err = tx.ExecContext(ctx, `DELETE FROM photo_pet_detection WHERE library_id=? AND id IN (SELECT detection_id FROM photo_pet_detection_subject WHERE subject_id=?)`, library, id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM photo_imported_region_evidence WHERE library_id=? AND source_subject_kind=? AND source_subject_normalized_label=?`, library, kind, label); err != nil {
		return err
	}
	// Export snapshots contain labels and associations in frozen JSON. They
	// must not remain accessible after a request to forget someone.
	_, err = tx.ExecContext(ctx, "DELETE FROM photo_data_export_run WHERE library_id=?", library)
	return err
}

// SubjectLinked binds any owner-held agreement to an explicit association
// with a person. Removing this association also erases dependent agreements.
func (r *SQLRepository) SubjectLinked(ctx context.Context, owner, assetID, subjectID string) (bool, error) {
	var linked bool
	err := r.read.QueryRowContext(ctx, `SELECT EXISTS(
SELECT 1 FROM photo_asset_subject x JOIN photo_subject s ON s.id=x.subject_id JOIN photo_library l ON l.id=x.library_id
WHERE l.owner_key=? AND x.asset_id=? AND x.subject_id=? AND s.kind='person')`, owner, assetID, subjectID).Scan(&linked)
	return linked, err
}
