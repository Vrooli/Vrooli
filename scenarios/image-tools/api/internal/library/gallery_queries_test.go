package library

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"image-tools/internal/access"
)

type galleryPageResult struct {
	Assets []Asset
	Next   string `json:"next_cursor"`
}

func (f *galleryFixture) galleryPage(query string) galleryPageResult {
	f.t.Helper()
	var page galleryPageResult
	f.call("GET", "/assets?"+query, "", 200, &page)
	return page
}

func (f *galleryFixture) catalogEntry(path, content, date string) Asset {
	f.t.Helper()
	in := testAsset(f.library, f.folder, path, content)
	in.MetadataJSON = fmt.Sprintf(`{"capture_time_utc":%q}`, date)
	a, _, err := f.repo.ImportAsset(f.ctx, f.owner, in)
	f.must(err)
	return a
}

func TestGallerySortPagesRespectEqualValues(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.catalogEntry("z.jpg", "a", "2024-07-01T10:00:00.000000000Z")
	b := f.catalogEntry("a.jpg", "bb", "2023-04-01T10:00:00.000000000Z")
	c := f.catalogEntry("b.jpg", "cc", "2024-07-01T10:00:00.000000000Z")
	_, err := f.db.Exec("UPDATE photo_asset SET imported_at=? WHERE id IN (?,?)", "2020-01-01T00:00:00.000000000Z", a.ID, b.ID)
	f.must(err)
	for _, order := range []struct {
		asc, desc string
		ids       []string
	}{
		{"oldest", "newest", []string{min(a.ID, b.ID), max(a.ID, b.ID), c.ID}},
		{"smallest", "largest", []string{a.ID, min(b.ID, c.ID), max(b.ID, c.ID)}},
		{"path_asc", "path_desc", []string{b.ID, c.ID, a.ID}},
		{"capture_asc", "capture_desc", []string{b.ID, min(a.ID, c.ID), max(a.ID, c.ID)}},
	} {
		f.expectGalleryOrder(order.asc, order.ids)
		slices.Reverse(order.ids)
		f.expectGalleryOrder(order.desc, order.ids)
	}
}

func (f *galleryFixture) expectGalleryOrder(sort string, expected []string) {
	f.t.Helper()
	for _, pageSize := range []int{1, 2, 200} {
		var got []string
		cursor := ""
		for {
			page := f.galleryPage(fmt.Sprintf("sort=%s&limit=%d&cursor=%s", sort, pageSize, cursor))
			for _, a := range page.Assets {
				got = append(got, a.ID)
			}
			if page.Next == "" {
				break
			}
			if len(page.Assets) != pageSize || len(got) >= len(expected) {
				f.t.Fatalf("invalid %s page after %v", sort, got)
			}
			cursor = page.Next
		}
		if !slices.Equal(got, expected) {
			f.t.Fatalf("%s, page size %d: got %v, expected %v", sort, pageSize, got, expected)
		}
	}
}

func TestGalleryCursorBindsSortFilterAndDate(t *testing.T) {
	f := newGalleryFixture(t)
	for _, name := range []string{"one", "two"} {
		f.catalogEntry(name+".jpg", name, "2024-07-01T10:00:00.000000000Z")
	}
	next := f.galleryPage("limit=1&sort=capture_desc").Next
	for _, change := range []string{"sort=capture_asc", "sort=oldest", "sort=capture_desc&year=2024", "sort=capture_desc&favorite=false", "sort=capture_desc&q=one", "sort=capture_desc&state=private", "sort=capture_desc&album_id=trip", "sort=capture_desc&subject_id=person"} {
		f.call("GET", "/assets?"+change+"&cursor="+next, "", 400, nil)
	}
	var anchor assetCursor
	data, err := base64.RawURLEncoding.DecodeString(next)
	f.must(err)
	f.must(json.Unmarshal(data, &anchor))
	anchor.CaptureTimeUTC = ""
	data, err = json.Marshal(anchor)
	f.must(err)
	for _, bad := range []string{"invalid", strings.Repeat("0", 8193), base64.RawURLEncoding.EncodeToString(data)} {
		f.call("GET", "/assets?sort=capture_desc&cursor="+bad, "", 400, nil)
	}
}

func TestGalleryCaptureLastSupportedYear(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.catalogEntry("distant.jpg", "distant", "9999-12-01T10:00:00.000000000Z")
	f.catalogEntry("other.jpg", "other", "9998-11-01T10:00:00.000000000Z")
	for _, filter := range []string{"year=9999", "year=9999&month=12", "month=12"} {
		catalogWant(t, f.list(filter, 1)[0].ID, a.ID)
	}
}

func TestGalleryCaptureWithSecondResolution(t *testing.T) {
	f := newGalleryFixture(t)
	first := f.catalogEntry("dated.jpg", "dated", "2020-05-01T00:00:00Z")
	next := f.catalogEntry("later.jpg", "later", "2023-04-01T00:00:00Z")
	f.expectGalleryOrder("capture_asc", []string{first.ID, next.ID})
}

func TestGalleryGuestSortAndFilterLimits(t *testing.T) {
	f := newGalleryFixture(t)
	f.upload("park.png", solid(t, 11), 201, nil)
	f.upload("rose.png", solid(t, 12), 201, nil)
	f.ctx = access.WithGuest(f.ctx)
	for _, filter := range []string{"sort=path_asc", "sort=path_desc"} {
		f.call("GET", "/assets?"+filter, "", 403, nil)
	}
	for _, sort := range []string{"newest", "oldest", "capture_desc", "capture_asc", "largest", "smallest"} {
		first := f.galleryPage("limit=1&sort=" + sort)
		second := f.galleryPage("limit=1&sort=" + sort + "&cursor=" + url.QueryEscape(first.Next))
		catalogWant(t, len(first.Assets), 1)
		catalogWant(t, len(second.Assets), 1)
		if first.Assets[0].ID == second.Assets[0].ID || second.Next != "" {
			t.Fatalf("bad %s page", sort)
		}
	}
	_, _, err := f.repo.SearchAssets(f.ctx, f.owner, f.library, "rose", 1, "")
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatal(err)
	}
}

func TestGallerySearchDatePhrases(t *testing.T) {
	f := newGalleryFixture(t)
	now := time.Now().UTC()
	winter := time.Date(now.Year()-1, time.December, 1, 0, 0, 0, 0, time.UTC)
	f.catalogEntry("park.jpg", "old", winter.Format(timestampFormat))
	f.catalogEntry("park/trees.jpg", "new", winter.AddDate(0, 4, 0).Format(timestampFormat))
	for _, phrase := range []string{"park last winter", "park in December", "Park DEC", "park at the trees"} {
		f.list("q="+url.QueryEscape(phrase), 1)
	}
	f.list("q=park", 2)
	f.list("q=made+here", 0)
}

func TestGallerySensitiveActionsRequireOneCommand(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("day.png", solid(t, 25), 201, nil)
	path := "/assets/" + a.ID + "/private"
	for _, body := range []string{`{}`, `{"private":true,"other":false}`, `{"private":true} {"private":false}`, `{"private":true}` + strings.Repeat(" ", 8192)} {
		f.call("PUT", path, body, 400, nil)
	}
	f.call("POST", "/analysis", `{"action":"pause"} {"action":"resume"}`, 400, nil)
	f.call("POST", "/analysis", `{"action":""}`, 400, nil)
	f.call("PUT", "/subjects/missing/cover", `{}`, 400, nil)
	f.call("PUT", "/subjects/missing", `{"name":"Unknown"}`, 400, nil)
	var status AnalysisStatus
	f.call("GET", "/analysis", "", 200, &status)
	catalogWant(t, status.Paused, false)
	f.list("", 1)
	f.ctx = access.WithGuest(f.ctx)
	for _, query := range []string{"state=active&state=private", "favorite=false", "review_state=keep", "subject_id=someone", "format=jpeg", "q="} {
		f.call("GET", "/assets?"+query, "", 404, nil)
	}
}

func TestGalleryCombinesReviewAndMetadataFilters(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("oak.png", solid(t, 30), 201, map[string]string{"capture_time_utc": "2021-03-25T10:11:12Z"})
	b := f.upload("fern.png", solid(t, 31), 201, nil)
	f.call("PUT", "/assets/"+a.ID+"/review", `{"review_state":"keep","rating":4,"favorite":true}`, 200, nil)
	catalogWant(t, f.list("favorite=true&review_state=keep&min_rating=4&format=PNG&media_type=image%2FPNG&year=2021&month=3", 1)[0].ID, a.ID)
	catalogWant(t, f.list("favorite=false&review_state=unreviewed", 1)[0].ID, b.ID)
	f.list("min_rating=5", 0)
	f.list("q=March+2021", 1)
	f.list("media_kind=image&min_width=16&max_width=16&min_height=12&max_height=12", 2)
	for _, filter := range []string{"max_width=15", "min_height=13", "media_kind=video", "media_type=unknown", "format=unknown"} {
		f.list(filter, 0)
	}
	_, err := f.db.Exec("UPDATE photo_asset SET exif_orientation=0 WHERE id=?", b.ID)
	f.must(err)
	catalogWant(t, f.list("orientation_state=KNOWN", 1)[0].ID, a.ID)
	catalogWant(t, f.list("orientation_state=unknown", 1)[0].ID, b.ID)
}

func TestGalleryValidationMatchesAcrossSurfaces(t *testing.T) {
	f := newGalleryFixture(t)
	var album Album
	var subject Subject
	f.call("POST", "/albums", `{"label":"Ferns"}`, 201, &album)
	f.call("POST", "/subjects", `{"label":"Mica","kind":"pet"}`, 201, &subject)
	for _, path := range []string{"/assets", "/albums/" + album.ID + "/assets", "/subjects/" + subject.ID + "/assets"} {
		for _, query := range []string{"min_width=-1", "max_height=-1", "max_width=30001", "min_width=5&max_width=3", "min_height=100&max_height=50", "month=13", "year=10000", "format=x%2Fy", "format=.jpg%20raw", "media_type=image", "media_type=image%2Fjpeg%2Fmore", "media_kind=text", "orientation_state=right", "review_state=true", "favorite=maybe", "min_rating=6", "sort=unknown", "state=hidden"} {
			f.call("GET", path+"?"+query, "", 400, nil)
		}
	}
	for _, text := range []string{"bad\x00query", strings.Repeat("x", maxSearchQueryRunes+1), "\xff"} {
		_, _, err := f.repo.ListSubjectAssets(f.ctx, f.owner, f.library, subject.ID, text, 10, "")
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("query %q accepted: %v", text, err)
		}
	}
	f.call("GET", "/subjects/nonexistent/assets", "", 404, nil)
	f.call("GET", "/albums/nonexistent/assets", "", 404, nil)
}

func TestGallerySearchTreatsOperatorsAsText(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.catalogEntry("made_hereafter.jpg", "later", "2024-01-01T00:00:00.000000000Z")
	b := f.catalogEntry("rose_or_fern.jpg", "plants", "2024-02-01T00:00:00.000000000Z")
	catalogWant(t, f.list("q=made+hereafter", 1)[0].ID, a.ID)
	catalogWant(t, f.list("q="+url.QueryEscape(`rose " OR fern*`), 1)[0].ID, b.ID)
	f.list("q=rose+OR+made", 0)
}

func TestGalleryLegacyNewestCursorStillSeeksAfterAnchorRemoval(t *testing.T) {
	f := newGalleryFixture(t)
	f.catalogEntry("blue.jpg", "blue", "2020-05-01T00:00:00Z")
	f.catalogEntry("red.jpg", "red", "2021-06-01T00:00:00Z")
	rows := f.list("", 2)
	anchor := rows[0]
	// Pre-sort cursors omitted the sort name. The original empty filters were
	// still scoped by library, view state and both serialized filter objects.
	scope := digestOf([]byte(f.library + "\x00state:active\x00struct:{}\x00review:{}\x00"))
	old := fmt.Sprintf(`{"id":%q,"imported_at":%q,"filter":%q}`, anchor.ID, anchor.ImportedAt.UTC().Format(timestampFormat), scope)
	cursor := base64.RawURLEncoding.EncodeToString([]byte(old))
	f.call("POST", "/assets/"+anchor.ID+"/trash", "", 200, nil)
	f.catalogEntry("green.jpg", "green", "2022-09-01T00:00:00Z")
	next := f.list("limit=1&cursor="+cursor, 1)
	catalogWant(t, next[0].ID, rows[1].ID)
	f.call("GET", "/assets?sort=oldest&cursor="+cursor, "", 400, nil)
	f.call("GET", "/assets?favorite=false&cursor="+cursor, "", 400, nil)
}

func TestGalleryGuestRepositoryProtectsPrivateFilters(t *testing.T) {
	f := newGalleryFixture(t)
	f.upload("green.png", solid(t, 59), 201, nil)
	ctx := access.WithGuest(f.ctx)
	for _, filter := range []StructuralAssetFilter{{SubjectID: "someone"}, {MediaType: "image/png"}, {OrientationState: "known"}, {MinWidth: 1}} {
		_, _, err := f.repo.SearchAssetsSorted(ctx, f.owner, f.library, "", "newest", AssetReviewFilter{}, filter, "active", 1, "")
		if !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("guest filter %+v got %v", filter, err)
		}
	}
	_, _, err := f.repo.SearchAssetsSorted(ctx, f.owner, f.library, "", "newest", AssetReviewFilter{MinRating: 1}, StructuralAssetFilter{}, "active", 1, "")
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("guest rating filter: %v", err)
	}
}
