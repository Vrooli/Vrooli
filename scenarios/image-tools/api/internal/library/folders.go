package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

const folderColumns = `id,library_id,label,settings_json,created_at,updated_at,removed_at`

func (r *SQLRepository) CreateSourceFolder(ctx context.Context, owner, lib, label string, settings FolderSettings) (SourceFolder, error) {
	return r.saveFolder(ctx, owner, lib, "", label, settings)
}

func (r *SQLRepository) UpdateSourceFolder(ctx context.Context, owner, lib, folder, label string, settings FolderSettings) (SourceFolder, error) {
	if folder == "" {
		return SourceFolder{}, ErrInvalid
	}
	return r.saveFolder(ctx, owner, lib, folder, label, settings)
}

func (r *SQLRepository) saveFolder(ctx context.Context, owner, lib, folder, label string, settings FolderSettings) (SourceFolder, error) {
	label = strings.TrimSpace(label)
	if label == "" || utf8.RuneCountInString(label) > 200 {
		return SourceFolder{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, strings.TrimSpace(owner), lib, func(tx *sql.Tx) (SourceFolder, error) {
		if folder == "" && settings.MetadataPolicy == "" {
			if err := tx.QueryRowContext(ctx, `SELECT default_metadata_policy FROM photo_library WHERE id=?`, lib).Scan(&settings.MetadataPolicy); err != nil {
				return SourceFolder{}, err
			}
		}
		normalized, ok := normalizeFolderSettings(settings)
		if !ok {
			return SourceFolder{}, ErrInvalid
		}
		encoded, err := json.Marshal(normalized)
		if err != nil {
			return SourceFolder{}, err
		}
		return storeFolder(ctx, tx, lib, folder, label, string(encoded))
	})
}

func storeFolder(ctx context.Context, tx *sql.Tx, lib, folder, label, settings string) (SourceFolder, error) {
	stamp := folderTimestamp(time.Now())
	if folder == "" {
		created, err := scanSourceFolder(tx.QueryRowContext(ctx, `INSERT INTO photo_source_folder(id,library_id,label,settings_json,created_at,updated_at)
VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,label) DO NOTHING RETURNING `+folderColumns, uuid.NewString(), lib, label, settings, stamp, stamp))
		if errors.Is(err, ErrNotFound) {
			return SourceFolder{}, ErrAlreadyExists
		}
		return created, err
	}
	updated, err := scanSourceFolder(tx.QueryRowContext(ctx, `UPDATE OR IGNORE photo_source_folder SET label=?,settings_json=?,updated_at=?
WHERE id=? AND library_id=? AND removed_at IS NULL RETURNING `+folderColumns, label, settings, stamp, folder, lib))
	if errors.Is(err, ErrNotFound) {
		var exists bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM photo_source_folder WHERE id=? AND library_id=? AND removed_at IS NULL)`, folder, lib).Scan(&exists)
		if err != nil {
			return SourceFolder{}, err
		}
		if exists {
			return SourceFolder{}, ErrAlreadyExists
		}
		return SourceFolder{}, ErrNotFound
	}
	return updated, err
}

func validFolderPatterns(patterns []string) bool {
	if len(patterns) > 64 {
		return false
	}
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" || len(p) > 256 || strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") || slices.Contains(strings.Split(p, "/"), "..") {
			return false
		}
	}
	return true
}

func defaultFolderTags(tags []string) ([]string, bool) {
	if len(tags) > maxFolderDefaultTags {
		return nil, false
	}
	labels := make([]string, 0, len(tags))
	seen := make(map[string]bool, len(tags))
	for _, value := range tags {
		label := norm.NFC.String(strings.TrimSpace(value))
		if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 {
			return nil, false
		}
		key := norm.NFC.String(strings.ToLower(label))
		if !seen[key] {
			labels = append(labels, label)
			seen[key] = true
		}
	}
	return labels, true
}

func folderFormats(raw []string) ([]string, bool) {
	formats := make([]string, len(raw))
	for i, value := range raw {
		format := strings.ToLower(strings.TrimSpace(value))
		if format == "jpg" {
			format = "jpeg"
		}
		if photoMediaType(format) == "" {
			return nil, false
		}
		formats[i] = format
	}
	slices.Sort(formats)
	return slices.Compact(formats), true
}

func normalizeFolderSettings(s FolderSettings) (FolderSettings, bool) {
	switch s.DuplicateHandling {
	case "", "deduplicate", "merge":
		s.DuplicateHandling = "merge"
	case "link_only":
	default:
		return FolderSettings{}, false
	}
	if s.MaxDepth < 0 || s.MaxDepth > 64 || (s.MetadataPolicy != "" && !validPhotoMetadataPolicy(s.MetadataPolicy)) {
		return FolderSettings{}, false
	}
	if !validFolderPatterns(s.IncludePatterns) || !validFolderPatterns(s.ExcludePatterns) {
		return FolderSettings{}, false
	}
	var tagsOK, formatsOK bool
	s.DefaultTags, tagsOK = defaultFolderTags(s.DefaultTags)
	s.AcceptedFormats, formatsOK = folderFormats(s.AcceptedFormats)
	return s, tagsOK && formatsOK
}

func decodeFolderSettings(raw string) (FolderSettings, error) {
	var settings FolderSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return FolderSettings{}, err
	}
	settings, valid := normalizeFolderSettings(settings)
	if !valid {
		return FolderSettings{}, errors.New("invalid saved photo folder settings")
	}
	return settings, nil
}

func (r *SQLRepository) ListSourceFolders(ctx context.Context, ownerKey, libraryID string) ([]SourceFolder, error) {
	return r.listSourceFolders(ctx, ownerKey, libraryID, false)
}

func (r *SQLRepository) ListRemovedSourceFolders(ctx context.Context, ownerKey, libraryID string) ([]SourceFolder, error) {
	return r.listSourceFolders(ctx, ownerKey, libraryID, true)
}

const selectSourceFolders = `SELECT ` + folderColumns + ` FROM photo_source_folder WHERE library_id=?
AND EXISTS (SELECT 1 FROM photo_library l WHERE l.id=photo_source_folder.library_id AND l.owner_key=?)`

func (r *SQLRepository) listSourceFolders(ctx context.Context, owner, lib string, removed bool) ([]SourceFolder, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(lib) == "" {
		return nil, ErrInvalid
	}
	return libraryRows(ctx, r.db, scanSourceFolder, selectSourceFolders+` AND (removed_at IS NOT NULL)=? ORDER BY created_at DESC,id DESC`, lib, owner, removed)
}

func (r *SQLRepository) GetSourceFolder(ctx context.Context, owner, lib, folder string) (SourceFolder, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(lib) == "" || strings.TrimSpace(folder) == "" {
		return SourceFolder{}, ErrInvalid
	}
	return scanSourceFolder(r.db.QueryRowContext(ctx, selectSourceFolders+` AND id=? AND removed_at IS NULL`, lib, owner, folder))
}

func scanSourceFolder(row rowScanner) (item SourceFolder, err error) {
	var settings, created, updated string
	var removed sql.NullString
	err = row.Scan(&item.ID, &item.LibraryID, &item.Label, &settings, &created, &updated, &removed)
	if errors.Is(err, sql.ErrNoRows) {
		return SourceFolder{}, ErrNotFound
	}
	if err == nil {
		item.Settings, err = decodeFolderSettings(settings)
	}
	if err == nil {
		item.CreatedAt, err = time.Parse(timestampFormat, created)
	}
	if err == nil {
		item.UpdatedAt, err = time.Parse(timestampFormat, updated)
	}
	if err == nil && removed.Valid {
		var stamp time.Time
		stamp, err = time.Parse(timestampFormat, removed.String)
		item.RemovedAt = &stamp
	}
	return
}

func (r *SQLRepository) RemoveSourceFolder(ctx context.Context, owner, lib, folder string) error {
	return r.setFolderRemoved(ctx, owner, lib, folder, true)
}
func (r *SQLRepository) RestoreSourceFolder(ctx context.Context, owner, lib, folder string) error {
	return r.setFolderRemoved(ctx, owner, lib, folder, false)
}
func (r *SQLRepository) setFolderRemoved(ctx context.Context, owner, lib, folder string, removed bool) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(lib) == "" || strings.TrimSpace(folder) == "" {
		return ErrInvalid
	}
	stamp := folderTimestamp(time.Now())
	return requireChange(r.db.ExecContext(ctx, `UPDATE photo_source_folder SET removed_at=CASE WHEN ? THEN ? END,updated_at=?
WHERE id=? AND library_id=? AND (removed_at IS NULL)=? AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`,
		removed, stamp, stamp, folder, lib, removed, lib, owner))
}
