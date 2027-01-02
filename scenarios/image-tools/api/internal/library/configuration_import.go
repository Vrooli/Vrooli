package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// A configuration merges names and saved views. Applying detector policy is a
// separate, explicit choice. All changes and their audit events commit together.
func (r *SQLRepository) ImportConfiguration(ctx context.Context, owner, lib string, c PortableConfiguration, policies bool) ([]string, error) {
	c, err := normalizePortableConfiguration(c)
	if err != nil {
		return nil, err
	}
	return withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) ([]string, error) {
		stamp := time.Now().UTC().Format(timestampFormat)
		if err := c.mergeLibrary(ctx, tx, owner, lib, stamp); err != nil {
			return nil, err
		}
		if err := c.mergeLabels(ctx, tx, lib, stamp); err != nil {
			return nil, err
		}
		if err := c.mergeViews(ctx, tx, lib); err != nil {
			return nil, err
		}
		var jobs []string
		if policies {
			if _, err := faceRegions.set(ctx, tx, lib, c.Collection.FaceDetectionEnabled, true); err != nil {
				return nil, err
			}
			change, err := petRegions.set(ctx, tx, lib, c.Collection.PetDetectionEnabled, true)
			if err != nil {
				return nil, err
			}
			jobs = change.cancel
		}
		count := len(c.Folders) + len(c.Tags) + len(c.Albums) + len(c.Subjects) + len(c.SavedViews)
		return jobs, recordLibraryAudit(ctx, tx, lib, "configuration_imported", "", "", count, "merged")
	})
}

func (config PortableConfiguration) mergeLibrary(ctx context.Context, tx *sql.Tx, ownerKey, libraryID, stamp string) error {
	c := config.Collection
	if _, err := updateSettings(ctx, tx, ownerKey, libraryID, c.Name, c.Timezone, c.DefaultMetadataPolicy, stamp); err != nil {
		return err
	}
	for _, folder := range config.Folders {
		settingsJSON, err := json.Marshal(folder.Settings)
		if err != nil {
			return fmt.Errorf("photo library: encode imported folder settings: %w", err)
		}
		removedAt := any(nil)
		if folder.Archived {
			removedAt = stamp
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO photo_source_folder(id,library_id,label,settings_json,created_at,updated_at,removed_at)
VALUES(?,?,?,?,?,?,?) ON CONFLICT(library_id,label) DO UPDATE SET settings_json=excluded.settings_json,updated_at=excluded.updated_at,removed_at=excluded.removed_at`,
			uuid.NewString(), libraryID, folder.Label, string(settingsJSON), stamp, stamp, removedAt)
		if err != nil {
			return fmt.Errorf("photo library: merge imported source folder: %w", err)
		}
	}

	return nil
}
func (config PortableConfiguration) mergeLabels(ctx context.Context, tx *sql.Tx, libraryID, stamp string) error {
	for _, label := range config.Tags {
		normalized := transferLabelKey(label)
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at) VALUES(?,?,?,?,?) ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), libraryID, label, normalized, stamp)
		if err != nil {
			return fmt.Errorf("photo library: merge imported tag label: %w", err)
		}
	}
	for _, label := range config.Albums {
		labelKey := transferLabelKey(label)
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_album(id,library_id,label,label_key,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,label_key) DO NOTHING`, uuid.NewString(), libraryID, label, labelKey, stamp, stamp)
		if err != nil {
			return fmt.Errorf("photo library: merge imported album: %w", err)
		}
	}
	for _, subject := range config.Subjects {
		normalized := transferLabelKey(subject.Label)
		id := uuid.NewString()
		inserted, err := changedRows(tx.ExecContext(ctx, `INSERT INTO photo_subject(id,library_id,kind,label,normalized_label,created_at)
VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,kind,normalized_label) DO NOTHING`, id, libraryID, subject.Kind, subject.Label, normalized, stamp))
		if err != nil {
			return fmt.Errorf("photo library: merge imported subject: %w", err)
		}
		if inserted > 0 {
			if err := recordLibraryAudit(ctx, tx, libraryID, "subject_created", id, "", 0, subject.Kind); err != nil {
				return err
			}
		}
	}

	return nil
}
func (c PortableConfiguration) mergeViews(ctx context.Context, tx *sql.Tx, lib string) error {
	for _, view := range c.SavedViews {
		var id string
		if subject := view.Subject; subject != nil {
			err := tx.QueryRowContext(ctx, `SELECT id FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?`, lib, subject.Kind, transferLabelKey(subject.Label)).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		if _, err := view.save(ctx, tx, lib, id, true); err != nil {
			return err
		}
	}
	return nil
}
