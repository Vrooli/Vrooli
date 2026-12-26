package library

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The main gallery, album and subject views use the same validated filter and
// pagination rules. A collection route supplies its own membership constraint.
func (r *SQLRepository) ListAssets(ctx context.Context, owner, lib string, limit int, cursor string) ([]Asset, string, error) {
	return r.SearchAssets(ctx, owner, lib, "", limit, cursor)
}

func (r *SQLRepository) SearchAssets(ctx context.Context, owner, lib, search string, limit int, cursor string) ([]Asset, string, error) {
	return r.SearchAssetsSorted(ctx, owner, lib, search, "newest", AssetReviewFilter{}, StructuralAssetFilter{}, "active", limit, cursor)
}

func (r *SQLRepository) ListAlbumAssetsSorted(ctx context.Context, owner, lib, album, search, order string, review AssetReviewFilter, filters StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error) {
	if strings.TrimSpace(owner) == "" || lib == "" || album == "" {
		return nil, "", ErrInvalid
	}
	if err := r.requireOwnedAlbum(ctx, owner, lib, album); err != nil {
		return nil, "", err
	}
	filters.AlbumID = album
	return r.SearchAssetsSorted(ctx, owner, lib, search, order, review, filters, state, limit, cursor)
}

func (r *SQLRepository) ListSubjectAssets(ctx context.Context, owner, lib, subject, search string, limit int, cursor string) ([]Asset, string, error) {
	return r.ListSubjectAssetsSorted(ctx, owner, lib, subject, search, "newest", AssetReviewFilter{}, StructuralAssetFilter{}, "active", limit, cursor)
}

func (r *SQLRepository) ListSubjectAssetsSorted(ctx context.Context, owner, lib, subject, search, order string, review AssetReviewFilter, filters StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error) {
	if err := r.requireOwnedSubject(ctx, owner, lib, subject); err != nil {
		return nil, "", err
	}
	filters.SubjectID = subject
	return r.SearchAssetsSorted(ctx, owner, lib, search, order, review, filters, state, limit, cursor)
}

type galleryView struct {
	search, order, state string
	review               AssetReviewFilter
	filters              StructuralAssetFilter
}

func (v *galleryView) normalize() error {
	v.search = norm.NFC.String(strings.TrimSpace(v.search))
	if !utf8.ValidString(v.search) || strings.ContainsRune(v.search, 0) || utf8.RuneCountInString(v.search) > maxSearchQueryRunes {
		return ErrInvalid
	}
	var err error
	if v.order, err = normalizeAssetSort(v.order); err != nil {
		return err
	}
	if v.state, err = normalizeAssetViewState(v.state); err != nil {
		return err
	}
	if v.filters, err = normalizeStructuralAssetFilter(v.filters); err != nil {
		return err
	}
	return validateAssetReviewFilter(v.review)
}

// Preserve the persisted cursor scope, including the difference between an
// absent favorite filter and an explicit request for non-favorites.
func (v galleryView) scope(library string) string {
	filters, _ := json.Marshal(v.filters)
	review, _ := json.Marshal(v.review)
	return digestOf([]byte(library + "\x00state:" + v.state + "\x00struct:" + string(filters) + "\x00review:" + string(review) + "\x00" + v.search))
}

func normalizeAssetViewState(state string) (string, error) {
	state = strings.ToLower(strings.TrimSpace(state))
	switch state {
	case "":
		return "active", nil
	case "active", "private", "trash":
		return state, nil
	}
	return "", ErrInvalid
}

func validReviewState(state string) bool {
	return state == "unreviewed" || state == "keep" || state == "reject"
}

func validateAssetReviewFilter(f AssetReviewFilter) error {
	if f.MinRating < 0 || f.MinRating > 5 || f.ReviewState != "" && !validReviewState(f.ReviewState) {
		return ErrInvalid
	}
	return nil
}

func validDimensionRange(low, high int) bool {
	return low >= 0 && low <= 30000 && high <= 30000 && (high == 0 || high >= low)
}

const mediaTypePartPattern = `[a-z0-9.+-]+`

var (
	imageFormatToken = regexp.MustCompile("^" + mediaTypePartPattern + "$")
	mediaTypeToken   = regexp.MustCompile("^" + mediaTypePartPattern + "/" + mediaTypePartPattern + "$")
)

func validStructuralFilterToken(value string, pattern *regexp.Regexp) bool {
	return value == "" || value == "unknown" || len(value) <= 128 && pattern.MatchString(value)
}

func normalizeStructuralAssetFilter(f StructuralAssetFilter) (StructuralAssetFilter, error) {
	if f.Month < 0 || f.Month > 12 || f.Year < 0 || f.Year > 9999 || !validDimensionRange(f.MinWidth, f.MaxWidth) || !validDimensionRange(f.MinHeight, f.MaxHeight) {
		return StructuralAssetFilter{}, ErrInvalid
	}
	f.Format = strings.ToLower(strings.TrimSpace(f.Format))
	f.MediaType = strings.ToLower(strings.TrimSpace(f.MediaType))
	f.OrientationState = strings.ToLower(strings.TrimSpace(f.OrientationState))
	if !f.validMediaFilters() {
		return StructuralAssetFilter{}, ErrInvalid
	}
	return f, nil
}

func (f StructuralAssetFilter) validMediaFilters() bool {
	return slices.Contains([]string{"", "image", "video"}, f.MediaKind) &&
		slices.Contains([]string{"", "known", "unknown"}, f.OrientationState) &&
		validStructuralFilterToken(f.Format, imageFormatToken) && validStructuralFilterToken(f.MediaType, mediaTypeToken)
}

// Column and predicate strings come from fixed program text. User values are
// bound as parameters, including labels, search terms and cursor positions.
type galleryQuery struct {
	strings.Builder
	args []any
}

func (q *galleryQuery) where(predicate string, values ...any) {
	q.WriteString(" AND ")
	q.WriteString(predicate)
	q.args = append(q.args, values...)
}

func (q *galleryQuery) matchMedia(f StructuralAssetFilter) {
	if f.MediaKind != "" {
		q.where("a.media_kind=?", f.MediaKind)
	}
	for _, bound := range []struct {
		sql   string
		value int
	}{
		{"a.width>=?", f.MinWidth}, {"a.width<=?", f.MaxWidth}, {"a.height>=?", f.MinHeight}, {"a.height<=?", f.MaxHeight},
	} {
		if bound.value > 0 {
			q.where(bound.sql, bound.value)
		}
	}
	q.metadata("a.format", f.Format)
	q.metadata("a.media_type", f.MediaType)
	switch f.OrientationState {
	case "known":
		q.where("a.exif_orientation BETWEEN 1 AND 8")
	case "unknown":
		q.where("a.exif_orientation=0")
	}
}

func (q *galleryQuery) metadata(column, value string) {
	switch value {
	case "":
	case "unknown":
		q.where("TRIM(" + column + ")=''")
	default:
		q.where("LOWER("+column+")=?", value)
	}
}

func (q *galleryQuery) matchReview(f AssetReviewFilter) {
	if f.Favorite != nil {
		q.where("COALESCE(rv.favorite,0)=?", *f.Favorite)
	}
	if f.ReviewState != "" {
		q.where("COALESCE(rv.review_state,'unreviewed')=?", f.ReviewState)
	}
	if f.MinRating > 0 {
		q.where("rv.rating>=?", f.MinRating)
	}
}
