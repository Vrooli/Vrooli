package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// LibraryReference links a durable work/version to a library item (format,
// style, kit, capability, caption) as reference evidence that can be reviewed
// like any exact version.
type LibraryReference struct {
	ID        string `json:"id"`
	ItemKind  string `json:"item_kind"`
	ItemID    string `json:"item_id"`
	WorkID    string `json:"work_id"`
	VersionID string `json:"version_id,omitempty"`
	Role      string `json:"role"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"created_at"`
}

// WorkScore is per-work evidence/rating summary used for library coverage.
type WorkScore struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Status        string  `json:"status"`
	Purpose       string  `json:"purpose"`
	FormatKey     string  `json:"format_key"`
	Campaign      string  `json:"campaign"`
	Versions      int     `json:"versions"`
	RatedVersions int     `json:"rated_versions"`
	BestRating    float64 `json:"best_rating"`
}

func (s *Store) initLibraryRefs(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS styles (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS library_references (
			id TEXT PRIMARY KEY,
			item_kind TEXT NOT NULL,
			item_id TEXT NOT NULL,
			work_id TEXT NOT NULL,
			version_id TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT 'reference',
			note TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS caption_kits (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_library_refs_item ON library_references(item_kind, item_id);`,
		`CREATE INDEX IF NOT EXISTS idx_library_refs_work ON library_references(work_id);`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// --- styles registry (generic record table) ---

// UpsertStyle stores a code-drawn style record.
func (s *Store) UpsertStyle(ctx context.Context, rec map[string]any) error {
	return s.upsertRecordJSON(ctx, "styles", rec)
}

// ListStyles returns all style records ordered by category then name.
func (s *Store) ListStyles(ctx context.Context) ([]map[string]any, error) {
	return s.listRecordJSON(ctx, "styles", "kind, name")
}

// GetStyle returns one style record.
func (s *Store) GetStyle(ctx context.Context, id string) (map[string]any, error) {
	return s.getRecordJSON(ctx, "styles", id)
}

// --- caption kits (text/caption craft kits) ---

// UpsertCaptionKit stores a caption/text-kit record.
func (s *Store) UpsertCaptionKit(ctx context.Context, rec map[string]any) error {
	return s.upsertRecordJSON(ctx, "caption_kits", rec)
}

// ListCaptionKits returns all caption-kit records ordered by id.
func (s *Store) ListCaptionKits(ctx context.Context) ([]map[string]any, error) {
	return s.listRecordJSON(ctx, "caption_kits", "id")
}

// GetCaptionKit returns one caption-kit record.
func (s *Store) GetCaptionKit(ctx context.Context, id string) (map[string]any, error) {
	return s.getRecordJSON(ctx, "caption_kits", id)
}

// --- library references ---

func referenceID(itemKind, itemID, workID string) string {
	return itemKind + ":" + itemID + ":" + workID
}

// UpsertLibraryReference links a work to a library item.
func (s *Store) UpsertLibraryReference(ctx context.Context, ref LibraryReference) (LibraryReference, error) {
	ref.ItemKind = strings.TrimSpace(ref.ItemKind)
	ref.ItemID = strings.TrimSpace(ref.ItemID)
	ref.WorkID = strings.TrimSpace(ref.WorkID)
	if ref.ItemKind == "" || ref.ItemID == "" || ref.WorkID == "" {
		return LibraryReference{}, errors.New("item_kind, item_id and work_id are required")
	}
	if ref.Role == "" {
		ref.Role = "reference"
	}
	ref.ID = referenceID(ref.ItemKind, ref.ItemID, ref.WorkID)
	_, err := s.db.ExecContext(ctx, `INSERT INTO library_references(id,item_kind,item_id,work_id,version_id,role,note,created_at)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET version_id=excluded.version_id, role=excluded.role, note=excluded.note`,
		ref.ID, ref.ItemKind, ref.ItemID, ref.WorkID, ref.VersionID, ref.Role, ref.Note, now())
	if err != nil {
		return LibraryReference{}, err
	}
	return s.GetLibraryReference(ctx, ref.ID)
}

// GetLibraryReference returns one reference by id.
func (s *Store) GetLibraryReference(ctx context.Context, id string) (LibraryReference, error) {
	var ref LibraryReference
	err := s.db.QueryRowContext(ctx, `SELECT id,item_kind,item_id,work_id,version_id,role,note,created_at
		FROM library_references WHERE id=?`, id).
		Scan(&ref.ID, &ref.ItemKind, &ref.ItemID, &ref.WorkID, &ref.VersionID, &ref.Role, &ref.Note, &ref.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return LibraryReference{}, ErrNotFound
	}
	return ref, err
}

// ListLibraryReferences returns references for one item (kind+id) or every reference when id is empty.
func (s *Store) ListLibraryReferences(ctx context.Context, itemKind, itemID string) ([]LibraryReference, error) {
	query := `SELECT id,item_kind,item_id,work_id,version_id,role,note,created_at FROM library_references`
	args := []any{}
	where := []string{}
	if itemKind != "" {
		where = append(where, "item_kind=?")
		args = append(args, itemKind)
	}
	if itemID != "" {
		where = append(where, "item_id=?")
		args = append(args, itemID)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY item_kind, item_id, created_at"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LibraryReference{}
	for rows.Next() {
		var ref LibraryReference
		if err := rows.Scan(&ref.ID, &ref.ItemKind, &ref.ItemID, &ref.WorkID, &ref.VersionID, &ref.Role, &ref.Note, &ref.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// DeleteLibraryReference removes a reference by id.
func (s *Store) DeleteLibraryReference(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM library_references WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// WorkScores returns evidence/rating summaries for every work.
func (s *Store) WorkScores(ctx context.Context) ([]WorkScore, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT w.id, w.title, w.status, w.purpose, w.format_key, w.campaign,
			(SELECT COUNT(*) FROM versions v WHERE v.work_id=w.id),
			(SELECT COUNT(*) FROM versions v JOIN reviews r ON r.version_id=v.id
				WHERE v.work_id=w.id AND r.rating IS NOT NULL),
			COALESCE((SELECT MAX(r.rating) FROM versions v JOIN reviews r ON r.version_id=v.id
				WHERE v.work_id=w.id AND r.rating IS NOT NULL), 0)
		FROM works w`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkScore{}
	for rows.Next() {
		var w WorkScore
		if err := rows.Scan(&w.ID, &w.Title, &w.Status, &w.Purpose, &w.FormatKey, &w.Campaign,
			&w.Versions, &w.RatedVersions, &w.BestRating); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
