package library

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"image-tools/internal/access"
	"image-tools/internal/safety"

	"github.com/vrooli/api-core/database/sqlite"
)

// Apply the same display decision to the selected item and to SQL
// predicates. Guests cannot learn about a covered asset by counting albums,
// requesting a known thumbnail or changing a page boundary.
func init() {
	sqlite.MustRegisterDeterministicScalar("photo_cover", 2, func(args []driver.Value) (driver.Value, error) {
		raw, _ := args[0].(string)
		var facts map[string]string
		if json.Unmarshal([]byte(raw), &facts) != nil || facts == nil || facts["picture.sexual"] == "" {
			return int64(1), nil
		}
		if args[1] == int64(1) {
			facts["picture.private"] = "yes"
		} else if facts["picture.private"] == "yes" {
			return int64(1), nil
		} else {
			facts["picture.private"] = "no"
		}
		if safety.ShowCover(facts) {
			return int64(1), nil
		}
		return int64(0), nil
	})
}

const captureSQL = "COALESCE(NULLIF(json_extract(a.metadata_json,'$.capture_time_utc'),''),a.imported_at)"
const pathSQL = "COALESCE((SELECT MIN(relative_path) FROM photo_asset_location WHERE library_id=a.library_id AND asset_id=a.id),NULLIF(a.original_path,''),a.id || '.' || a.format)"
const mediaPrefix = `SELECT a.id,a.library_id,a.sha256,a.media_kind,a.media_type,a.format,a.width,a.height,a.exif_orientation,a.size_bytes,a.blob_ref,a.metadata_json,a.imported_at,
` + captureSQL + "," + pathSQL + `,
(SELECT COUNT(*) FROM photo_asset_location WHERE library_id=a.library_id AND asset_id=a.id),
a.private,photo_cover(a.facts_json,a.private),a.lifecycle_state,COALESCE(a.trashed_at,''),a.replaces_asset_id,COALESCE(rv.favorite,0),
COALESCE(json_extract(a.facts_json,'$."picture.made"'),'unknown'),a.words,`
const mediaSuffix = `,a.visual_hash,a.sharpness,
COALESCE((SELECT result_ref FROM step_current_result WHERE owner_key=l.owner_key AND photo_id=a.id),'')
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
LEFT JOIN photo_asset_review rv ON rv.library_id=a.library_id AND rv.asset_id=a.id
WHERE l.owner_key=? AND l.id=?`

const selectMedia = mediaPrefix + "a.things_json" + mediaSuffix

// Only a text search needs the refinements. Use the same active assignments
// as the search index. The outer page already scopes the photo to its owner.
const searchMedia = mediaPrefix + `(
 SELECT json_group_array(label) FROM (
     SELECT value AS label FROM json_each(a.things_json)
     UNION
     SELECT t.label FROM photo_asset_tag x JOIN photo_tag t
         ON t.library_id=x.library_id AND t.id=x.tag_id
     WHERE x.library_id=a.library_id AND x.asset_id=a.id AND x.removed_at IS NULL AND x.review_state<>'rejected'
     ORDER BY label LIMIT 24
 )
)` + mediaSuffix

type rowScanner interface{ Scan(...any) error }

func scanAsset(row rowScanner) (Asset, error) {
	var a Asset
	var imported, things string
	err := row.Scan(&a.ID, &a.LibraryID, &a.SHA256, &a.MediaKind, &a.MediaType, &a.Format, &a.Width, &a.Height, &a.Orientation, &a.SizeBytes, &a.BlobRef, &a.MetadataJSON, &imported, &a.CaptureTimeUTC, &a.RelativePath, &a.LocationCount, &a.Private, &a.Cover, &a.LifecycleState, &a.TrashedAt, &a.ReplacesAssetID, &a.Favorite, &a.Origin, &a.Words, &things, &a.VisualHash, &a.Sharpness, &a.ResultRef)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, err
	}
	if err = json.Unmarshal([]byte(things), &a.Things); err != nil {
		return Asset{}, err
	}
	a.ImportedAt, err = time.Parse(timestampFormat, imported)
	return a, err
}

func guest(ctx context.Context) bool { return access.Guest(ctx) }

func (r *SQLRepository) GetAsset(ctx context.Context, owner, library, id string) (Asset, error) {
	if owner == "" || library == "" || id == "" {
		return Asset{}, ErrInvalid
	}
	query := selectMedia + " AND a.id=?"
	if guest(ctx) {
		query += " AND " + guestVisible
	}
	return scanAsset(r.read.QueryRowContext(ctx, query, owner, library, id))
}

// Guest pages apply the same SQL visibility predicate as original and thumbnail
// reads. Project only display fields before exposing a page or its cursor.
const guestVisible = "a.lifecycle_state='active' AND a.private=0 AND photo_cover(a.facts_json,a.private)=0"

func (r *SQLRepository) SearchAssetsSorted(ctx context.Context, owner, library, search, order string, review AssetReviewFilter, filters StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error) {
	if owner == "" || library == "" {
		return nil, "", ErrInvalid
	}
	view := galleryView{search: search, order: order, state: state, review: review, filters: filters}
	if err := view.normalize(); err != nil {
		return nil, "", err
	}
	isGuest := guest(ctx)
	if isGuest && !view.guestAllowed() {
		return nil, "", ErrPermissionDenied
	}
	page := galleryPage{view.order, view.scope(library)}
	query := view.query(owner, library, isGuest)
	if err := page.seek(query, cursor); err != nil {
		return nil, "", err
	}
	scan := scanAsset
	if isGuest {
		scan = func(row rowScanner) (Asset, error) {
			a, err := scanAsset(row)
			return guestAsset(a), err
		}
	}
	return libraryPage(ctx, r.read, limit, 50, scan, page.cursor, query.String(), query.args...)
}

func (v galleryView) guestAllowed() bool {
	f := v.filters
	allowed := StructuralAssetFilter{AlbumID: f.AlbumID, Year: f.Year, Month: f.Month, MediaKind: f.MediaKind}
	return v.state == "active" && v.search == "" && f == allowed && v.review == (AssetReviewFilter{}) && galleryOrders[v.order].column != pathSQL
}

func (v galleryView) query(owner, library string, isGuest bool) *galleryQuery {
	q := &galleryQuery{args: []any{owner, library}}
	if v.search == "" {
		q.WriteString(selectMedia)
	} else {
		q.WriteString(searchMedia)
	}
	switch {
	case isGuest:
		q.where(guestVisible)
	case v.state == "trash":
		q.where("a.lifecycle_state='trashed'")
	default:
		q.where("a.lifecycle_state='active' AND a.private=?", v.state == "private")
	}
	if id := v.filters.AlbumID; id != "" {
		q.where("a.id IN (SELECT asset_id FROM photo_album_asset WHERE library_id=? AND album_id=?)", library, id)
	}
	if id := v.filters.SubjectID; id != "" {
		q.where("a.id IN (SELECT asset_id FROM photo_asset_subject WHERE library_id=? AND subject_id=?)", library, id)
	}
	if v.search != "" {
		q.search(v.search, &v.filters, time.Now().UTC())
	}
	q.calendar(v.filters.Year, v.filters.Month)
	q.matchMedia(v.filters)
	q.matchReview(v.review)
	return q
}

type Summary struct {
	Active    int64 `json:"active"`
	Private   int64 `json:"private"`
	Trash     int64 `json:"trash"`
	Videos    int64 `json:"videos"`
	Favorites int64 `json:"favorites"`
	Bytes     int64 `json:"bytes"`
}

func (r *SQLRepository) Summary(ctx context.Context, owner, library string) (Summary, error) {
	var s Summary
	if err := r.requireOwnedLibrary(ctx, owner, library); err != nil {
		return s, err
	}
	// One SQLite snapshot, with each count free to use its own index. In
	// particular, don't visit every original and join every review to count
	// the few favorites. Storage includes private and trashed assets too.
	err := r.read.QueryRowContext(ctx, `SELECT
  (SELECT COUNT(*) FROM photo_asset WHERE library_id=?1 AND lifecycle_state='active' AND private=0),
  (SELECT COUNT(*) FROM photo_asset WHERE library_id=?1 AND lifecycle_state='active' AND private=1),
  (SELECT COUNT(*) FROM photo_asset WHERE library_id=?1 AND lifecycle_state='trashed'),
  (SELECT COUNT(*) FROM photo_asset WHERE library_id=?1 AND media_kind='video' AND lifecycle_state='active' AND private=0),
  (SELECT COUNT(*) FROM photo_asset_review rv WHERE rv.library_id=?1 AND rv.favorite=1 AND EXISTS (
    SELECT 1 FROM photo_asset a WHERE a.id=rv.asset_id AND a.library_id=rv.library_id AND a.lifecycle_state='active' AND a.private=0)),
  (SELECT COALESCE(SUM(size_bytes),0) FROM photo_asset WHERE library_id=?1)`, library).Scan(&s.Active, &s.Private, &s.Trash, &s.Videos, &s.Favorites, &s.Bytes)
	return s, err
}

// Serving a grid does not hydrate each album, edit stack, tag or OCR result.
// Always authorize before looking at the cache, including conditional reads.
func (r *SQLRepository) previewSource(ctx context.Context, owner, library, id string) (Asset, error) {
	query := `SELECT a.id,a.sha256,a.media_kind,a.blob_ref FROM photo_asset a JOIN photo_library l ON a.library_id=l.id WHERE l.owner_key=? AND l.id=? AND a.id=?`
	if guest(ctx) {
		query += " AND " + guestVisible
	}
	var a Asset
	err := r.read.QueryRowContext(ctx, query, owner, library, id).Scan(&a.ID, &a.SHA256, &a.MediaKind, &a.BlobRef)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	return a, err
}

func (r *SQLRepository) confirmPreviewSource(ctx context.Context, asset Asset) error {
	var exists bool
	if err := r.read.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM photo_asset WHERE id=? AND sha256=?)", asset.ID, asset.SHA256).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}
