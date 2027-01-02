package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"image-tools/internal/access"
	"image-tools/internal/storage"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/identity"
)

// Exercise the browser boundary with real SQLite constraints and disk-backed
// originals. No model, network connection or personal media is involved.
type galleryFixture struct {
	t                            *testing.T
	repo                         *SQLRepository
	db                           *sql.DB
	h                            *HTTPHandler
	ctx                          context.Context
	base, owner, library, folder string
}

func newGalleryFixture(t *testing.T) *galleryFixture {
	t.Helper()
	repo, db := newLibraryRepository(t)
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	return galleryAt(t, repo, db, t.TempDir())
}

func galleryAt(t *testing.T, repo *SQLRepository, db *sql.DB, root string) *galleryFixture {
	t.Helper()
	blobs := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourceUIFailOpen, Subject: "owner", CanonicalSubject: "test:owner", Scopes: []string{ReadCapability, WriteCapability}, ExpiresAt: time.Now().Add(time.Hour)})
	owner, err := OwnerKey(ctx, WriteCapability)
	if err != nil {
		t.Fatal(err)
	}
	f := &galleryFixture{t: t, ctx: ctx, repo: repo, db: db, h: NewHTTPHandler(repo, blobs, nil, nil, nil, nil, nil), base: "/api/v1/library/libraries", owner: owner}
	f.h.blobs.OpenLinked = f.h.OpenLinked
	var lib Library
	f.call("POST", "", `{"name":"Photos","timezone":"UTC"}`, 201, &lib)
	f.library = lib.ID
	f.base += "/" + lib.ID
	var folder SourceFolder
	f.call("POST", "/folders", `{"label":"Camera"}`, 201, &folder)
	f.folder = folder.ID
	return f
}
func (f *galleryFixture) req(method, path string, body io.Reader, ct string, status int, dest any) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequestWithContext(f.ctx, method, f.base+path, body)
	r.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != status {
		f.t.Fatalf("%s %s got %d, want %d: %.400s", method, path, w.Code, status, w.Body.Bytes())
	}
	if dest != nil {
		if err := json.Unmarshal(w.Body.Bytes(), dest); err != nil {
			f.t.Fatal(err)
		}
	}
	return w
}
func (f *galleryFixture) call(method, path, s string, status int, dest any) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.req(method, path, strings.NewReader(s), "application/json", status, dest)
}
func solid(t *testing.T, shade uint8) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for i := range 16 {
		for j := range 12 {
			im.Set(i, j, color.RGBA{shade, uint8(i), uint8(j), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func (f *galleryFixture) upload(path string, data []byte, status int, fields map[string]string) Asset {
	f.t.Helper()
	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	for key, value := range map[string]string{"source_folder_id": f.folder, "relative_path": path} {
		if err := writer.WriteField(key, value); err != nil {
			f.t.Fatal(err)
		}
	}
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			f.t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", path)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		f.t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		f.t.Fatal(err)
	}
	var result struct{ Asset Asset }
	if status >= 400 {
		f.req("POST", "/import", &b, writer.FormDataContentType(), status, nil)
	} else {
		f.req("POST", "/import", &b, writer.FormDataContentType(), status, &result)
	}
	return result.Asset
}
func (f *galleryFixture) list(query string, count int) []Asset {
	f.t.Helper()
	var result struct{ Assets []Asset }
	f.call("GET", "/assets?"+query, "", 200, &result)
	if len(result.Assets) != count {
		f.t.Fatalf("query %q: got %d, want %d: %+v", query, len(result.Assets), count, result.Assets)
	}
	return result.Assets
}
func TestGalleryRetainsEveryVersionEvenAfterExternalChange(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("trip/beach.png", solid(t, 1), 201, nil)
	b := f.upload("trip/beach.png", solid(t, 2), 201, nil)
	if a.ID == b.ID {
		t.Fatal("old identity was reused")
	}
	f.list("sort=capture_desc", 2)
	f.list("q=beach", 2)
	for i, v := range []Asset{a, b} {
		w := f.call("GET", "/assets/"+v.ID, "", 200, nil)
		if !bytes.Equal(w.Body.Bytes(), solid(t, uint8(i+1))) {
			t.Fatal("original mutated")
		}
	}
	f.upload("trip/beach.png", solid(t, 2), 200, nil)
	f.list("", 2)
}
func TestGalleryDefaultDatesAndSearch(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("trip/blue_beach.png", solid(t, 1), 201, map[string]string{"capture_time_utc": "2023-07-01T10:00:00Z", "album": "August"})
	f.upload("trip/forest.png", solid(t, 2), 201, map[string]string{"source_modified_at": "2022-02-04T10:00:00Z"})
	if items := f.list("sort=capture_desc", 2); items[0].ID != a.ID || !strings.HasPrefix(items[0].CaptureTimeUTC, "2023-07-01") {
		t.Fatalf("timeline order or capture dates: %+v", items)
	}
	f.list("year=2023&month=7", 1)
	var subject Subject
	f.call("POST", "/subjects", `{"label":"Kofi","kind":"person"}`, 201, &subject)
	f.call("POST", "/subjects/"+subject.ID+"/assets/batch", `{"asset_ids":["`+a.ID+`"]}`, 200, nil)
	f.list("q=Kofi+at+the+beach", 1)
	f.list("subject_id="+subject.ID, 1)
	f.call("PUT", "/subjects/"+subject.ID, `{"label":"Wave"}`, 200, nil)
	f.list("q=Kofi", 0)
	f.list("q=Wave", 1)
	f.call("DELETE", "/subjects/"+subject.ID, "", 204, nil)
	f.list("q=Wave", 0)
	var albums struct{ Albums []Album }
	f.call("GET", "/albums", "", 200, &albums)
	if len(albums.Albums) != 1 || albums.Albums[0].AssetCount != 1 {
		t.Fatal(albums)
	}
	f.list("album_id="+albums.Albums[0].ID, 1)
}
func TestGalleryPrivateAndTrash(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("dusk.png", solid(t, 1), 201, nil)
	path := "/assets/" + a.ID
	f.call("PUT", path+"/private", `{"private":true}`, 200, nil)
	f.list("", 0)
	f.list("state=private", 1)
	f.call("POST", path+"/trash", "", 200, nil)
	if f.list("state=trash", 1)[0].TrashedAt == "" {
		t.Fatal("trash must report when an item was moved")
	}
	f.call("POST", path+"/restore", "", 200, nil)
	if f.list("state=private", 1)[0].TrashedAt != "" {
		t.Fatal("restored item kept its trash date")
	}
	f.call("PUT", path+"/private", `{"private":false}`, 200, nil)
	f.list("", 1)
	f.call("POST", path+"/trash", "", 200, nil)
	f.call("GET", path, "", 200, nil)
	var result struct {
		Count int `json:"deleted_count"`
	}
	f.call("DELETE", "/trash", "", 200, &result)
	if result.Count != 1 {
		t.Fatal(result)
	}
	f.list("state=trash", 0)
	f.call("GET", path, "", 404, nil)
	if r, _, err := f.h.blobs.Get(f.ctx, a.BlobRef); err == nil {
		r.Close()
		t.Fatal("original still on disk")
	}
}
func TestGalleryThumbnailFirstRequest(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("tree.png", solid(t, 1), 201, nil)
	w := f.call("GET", "/assets/"+a.ID+"/thumbnail", "", 200, nil)
	if w.Header().Get("Content-Type") != "image/jpeg" || !validPhotoThumbnail(w.Body.Bytes()) {
		t.Fatal("expected a usable preview")
	}
}

var _ http.Handler = (*HTTPHandler)(nil)

func TestGalleryGuestCannotSeeNamesOrHiddenContent(t *testing.T) {
	f := newGalleryFixture(t)
	public := f.upload("named-Kofi.png", solid(t, 1), 201, nil)
	hidden := f.upload("secret.png", solid(t, 2), 201, nil)
	f.call("PUT", "/assets/"+hidden.ID+"/private", `{"private":true}`, 200, nil)
	var album Album
	f.call("POST", "/albums", `{"label":"Trips"}`, 201, &album)
	f.call("POST", "/albums/"+album.ID+"/assets", `{"asset_ids":["`+public.ID+`","`+hidden.ID+`"]}`, 200, nil)
	f.ctx = access.WithGuest(f.ctx)
	for _, path := range []string{"/assets", "/assets/" + public.ID + "/details", "/albums", "/albums/" + album.ID + "/assets"} {
		resp := f.call("GET", path, "", 200, nil).Body.String()
		if strings.Contains(resp, hidden.ID) || strings.Contains(resp, "Kofi") || strings.Contains(resp, public.BlobRef) {
			t.Fatalf("guest leaked data at %s: %s", path, resp)
		}
	}
	for _, path := range []string{"/assets?state=private", "/assets?q=Kofi", "/assets?state=trash", "/subjects", "/assets/" + hidden.ID, "/assets/" + hidden.ID + "/thumbnail", "/assets/" + hidden.ID + "/details", "/backup", "/analysis", "/audit-events", "/configuration/export"} {
		f.call("GET", path, "", 404, nil)
	}
	f.call("POST", "/albums", `{"label":"New"}`, 404, nil)
}

func TestGalleryAssigningNewTagToPhoto(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("tree.png", solid(t, 1), 201, nil)
	for range 2 {
		var tag Tag
		f.call("POST", "/assets/"+a.ID+"/tags", `{"label":"beach"}`, 201, &tag)
		if tag.Label != "beach" || tag.ID == "" {
			t.Fatal(tag)
		}
		match := f.list("q=beach", 1)[0]
		if len(match.Things) != 1 || match.Things[0] != "beach" {
			t.Fatalf("expected one live tag for a search hint, got %q", match.Things)
		}
		if match.ID != a.ID {
			t.Fatal("wrong match")
		}
	}
}

func TestGalleryDefaultsUseSameTagsAsManualAssignments(t *testing.T) {
	f := newGalleryFixture(t)
	if _, err := f.repo.UpdateSourceFolder(f.ctx, f.owner, f.library, f.folder, "Camera", FolderSettings{DefaultTags: []string{"beach"}}); err != nil {
		t.Fatal(err)
	}
	a := f.upload("tree.png", solid(t, 1), 201, nil)
	match := f.list("q=beach", 1)[0]
	if len(match.Things) != 1 || match.Things[0] != "beach" {
		t.Fatalf("expected one live tag for a search hint, got %q", match.Things)
	}
	if match.ID != a.ID {
		t.Fatal("default missing")
	}
	if _, err := f.repo.AssignUserTag(f.ctx, "another-owner", f.library, a.ID, "beach"); err != ErrNotFound {
		t.Fatalf("foreign tag assignment: %v", err)
	}
}

func TestGalleryCoverUsesStoredFactsAndHidesAllGuestPaths(t *testing.T) {
	f := newGalleryFixture(t)
	cover := f.upload("a.png", solid(t, 2), 201, map[string]string{"album": "One"})
	clear := f.upload("b.png", solid(t, 3), 201, map[string]string{"album": "One"})
	_, err := f.db.Exec(`UPDATE photo_asset SET facts_json=json_set(facts_json,'$."model.adult"','yes') WHERE id=?`, cover.ID)
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]any
	f.call("GET", "/assets/"+cover.ID+"/details", "", 200, &row)
	if row["cover"] != true {
		t.Fatal("missing cover", row["cover"])
	}
	f.ctx = access.WithGuest(f.ctx)
	if f.list("", 1)[0].ID != clear.ID {
		t.Fatal("covered photo in guest timeline")
	}
	for _, suffix := range []string{"", "/details", "/thumbnail"} {
		f.call("GET", "/assets/"+cover.ID+suffix, "", 404, nil)
	}
	var albums struct{ Albums []Album }
	f.call("GET", "/albums", "", 200, &albums)
	if len(albums.Albums) != 1 || albums.Albums[0].AssetCount != 1 || albums.Albums[0].CoverAssetID != clear.ID {
		t.Fatal(albums)
	}
	for _, facts := range []string{`{}`, `{"picture.sexual":"maybe"}`, `{"picture.private":"yes","picture.sexual":"no"}`} {
		if _, err = f.db.Exec("UPDATE photo_asset SET facts_json=? WHERE id=?", facts, cover.ID); err != nil {
			t.Fatal(err)
		}
		f.list("", 1)
	}
}

func TestGalleryInlinePreviewOnlyForEligibleIndexedRows(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("tree.png", solid(t, 8), 201, nil)
	read := func(query string) string {
		var result struct {
			Assets []struct {
				Preview string `json:"preview"`
			}
		}
		f.call("GET", "/assets?"+query, "", 200, &result)
		if len(result.Assets) != 1 {
			t.Fatal("wrong page")
		}
		return result.Assets[0].Preview
	}
	if read("preview=true") != "" {
		t.Fatal("a list request decoded an original")
	}
	if _, err := f.h.thumbnail(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	link := read("preview=true")
	if !strings.HasPrefix(link, "data:image/jpeg;base64,") || len(link) > 1392 {
		t.Fatalf("expected small JPEG URL, got %d bytes", len(link))
	}
	if read("") != "" {
		t.Fatal("unrequested preview")
	}
	f.call("PUT", "/assets/"+a.ID+"/private", `{"private":true}`, 200, nil)
	if read("preview=true&state=private") != "" {
		t.Fatal("inline private image")
	}
}

func TestSummarySeparatesVisibleItemsFromStorage(t *testing.T) {
	f := newGalleryFixture(t)
	if got, err := f.repo.Summary(f.ctx, f.owner, f.library); err != nil || got != (Summary{}) {
		t.Fatalf("empty library %+v: %v", got, err)
	}
	_, err := f.db.Exec(`INSERT INTO photo_asset
(id,library_id,sha256,media_kind,media_type,format,width,height,size_bytes,blob_ref,imported_at,lifecycle_state,private)
VALUES ('plain',?1,'one','image','image/png','png',2,2,10,'plain','','active',0),
       ('clip',?1,'two','video','video/mp4','mp4',2,2,20,'clip','','active',0),
       ('personal',?1,'three','video','video/mp4','mp4',2,2,30,'personal','','active',1),
       ('removed',?1,'four','video','video/mp4','mp4',2,2,40,'removed','','trashed',1)`, f.library)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.db.Exec(`INSERT INTO photo_asset_review(library_id,asset_id,favorite,updated_at)
SELECT library_id,id,1,'' FROM photo_asset WHERE media_kind='video'`)
	if err != nil {
		t.Fatal(err)
	}
	want := Summary{Active: 2, Private: 1, Trash: 1, Videos: 1, Favorites: 1, Bytes: 100}
	if got, err := f.repo.Summary(f.ctx, f.owner, f.library); err != nil || got != want {
		t.Fatalf("got %+v, want %+v: %v", got, want, err)
	}
	if _, err := f.repo.Summary(f.ctx, "another owner", f.library); err == nil {
		t.Fatal("summary crossed library ownership")
	}
}
