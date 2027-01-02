package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// PortraitRegion uses normalized display-oriented coordinates.
type PortraitRegion struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Fall back to the earliest eligible assignment while a pin is unavailable.
// A portrait may use an owner's crop or a region explicitly linked to this
// person or pet. Never guess which of the other faces in a group belongs here.
const subjectPortraits = `
WITH picks AS MATERIALIZED (
 SELECT s.id,s.library_id,s.kind,s.label,s.created_at,s.normalized_label,
 (SELECT COUNT(*) FROM photo_asset_subject x JOIN photo_asset a ON a.id=x.asset_id
  WHERE x.subject_id=s.id AND x.library_id=s.library_id AND a.lifecycle_state='active' AND a.private=0) AS member_count,
 COALESCE(
  (SELECT a.id FROM photo_subject_cover c JOIN photo_asset a ON a.id=c.asset_id
   WHERE c.subject_id=s.id AND a.lifecycle_state='active' AND a.private=0 AND photo_cover(a.facts_json,a.private)=0),
  (SELECT a.id FROM photo_asset_subject x JOIN photo_asset a ON a.id=x.asset_id
   WHERE x.library_id=s.library_id AND x.subject_id=s.id AND a.lifecycle_state='active' AND a.private=0 AND photo_cover(a.facts_json,a.private)=0
   ORDER BY x.created_at,x.rowid LIMIT 1),'') AS cover_id
 FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
 WHERE s.library_id=?1 AND l.owner_key=?2 AND (?3='' OR s.id=?3)
)
SELECT p.id,p.library_id,p.kind,p.label,p.created_at,p.member_count,p.cover_id,
 COALESCE(c.region,CASE p.kind WHEN 'person' THEN
  (SELECT json_object('x',d.x,'y',d.y,'width',d.width,'height',d.height)
   FROM photo_face_detection d JOIN photo_face_subject x ON x.face_id=d.id
   WHERE d.library_id=p.library_id AND d.asset_id=p.cover_id AND x.subject_id=p.id ORDER BY d.face_index LIMIT 1)
 ELSE
  (SELECT json_object('x',d.x,'y',d.y,'width',d.width,'height',d.height)
   FROM photo_pet_detection d JOIN photo_pet_detection_subject x ON x.detection_id=d.id
   WHERE d.library_id=p.library_id AND d.asset_id=p.cover_id AND x.subject_id=p.id ORDER BY d.detection_index LIMIT 1)
 END)
FROM picks p LEFT JOIN photo_subject_cover c ON c.subject_id=p.id AND c.asset_id=p.cover_id
ORDER BY p.kind,p.normalized_label,p.id`

func (r *SQLRepository) ListSubjects(ctx context.Context, owner, library string) ([]Subject, error) {
	if err := r.requireOwnedLibrary(ctx, owner, library); err != nil {
		return nil, err
	}
	return libraryRows(ctx, r.read, func(row rowScanner) (Subject, error) { return scanSubject(row, true) }, subjectPortraits, library, owner, "")
}

func (p *PortraitRegion) encode(asset string) (any, error) {
	if p == nil {
		return nil, nil
	}
	if asset == "" || !validSpan(p.X, p.Width) || !validSpan(p.Y, p.Height) || p.X+p.Width > 1 || p.Y+p.Height > 1 {
		return nil, ErrInvalid
	}
	raw, err := json.Marshal(p)
	return string(raw), err
}

func (r *SQLRepository) SetCover(ctx context.Context, owner, library, subject, asset string, region *PortraitRegion) (Subject, error) {
	if subject == "" {
		return Subject{}, ErrInvalid
	}
	crop, err := region.encode(asset)
	if err != nil {
		return Subject{}, err
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (Subject, error) {
		var err error
		if asset == "" {
			_, err = tx.ExecContext(ctx, "DELETE FROM photo_subject_cover WHERE subject_id=? AND library_id=?", subject, library)
		} else {
			err = requireChange(tx.ExecContext(ctx, `INSERT INTO photo_subject_cover(subject_id,library_id,asset_id,region)
		 SELECT x.subject_id,x.library_id,x.asset_id,? FROM photo_asset_subject x JOIN photo_asset a ON a.id=x.asset_id
		 WHERE x.library_id=? AND x.subject_id=? AND x.asset_id=? AND a.lifecycle_state='active' AND a.private=0 AND photo_cover(a.facts_json,a.private)=0
		 ON CONFLICT(subject_id) DO UPDATE SET asset_id=excluded.asset_id,region=excluded.region`, crop, library, subject, asset))
		}
		if err != nil {
			return Subject{}, err
		}
		item, err := scanSubject(tx.QueryRowContext(ctx, subjectPortraits, library, owner, subject), true)
		if err != nil {
			return Subject{}, err
		}
		return item, recordLibraryAudit(ctx, tx, library, "subject_cover_changed", subject, asset, 0, "")
	})
}

func scanSubject(row rowScanner, stats ...bool) (Subject, error) {
	var item Subject
	var createdAt string
	var crop sql.NullString
	targets := []any{&item.ID, &item.LibraryID, &item.Kind, &item.Label, &createdAt}
	if len(stats) > 0 && stats[0] {
		targets = append(targets, &item.AssetCount, &item.CoverAssetID, &crop)
	}
	if err := row.Scan(targets...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Subject{}, ErrNotFound
		}
		return Subject{}, fmt.Errorf("photo library: scan subject: %w", err)
	}
	if crop.Valid {
		if err := json.Unmarshal([]byte(crop.String), &item.CoverRegion); err != nil {
			return Subject{}, err
		}
	}
	var err error
	item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: parse subject time: %w", err)
	}
	return item, nil
}
