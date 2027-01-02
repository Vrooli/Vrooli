package library

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

func (f *galleryFixture) foreignPhoto() Asset {
	f.t.Helper()
	other, err := f.repo.CreateLibrary(f.ctx, "another-owner", "Photos", "UTC")
	f.must(err)
	folder, err := f.repo.CreateSourceFolder(f.ctx, "another-owner", other.ID, "Scanner", FolderSettings{})
	f.must(err)
	photo, _, err := f.repo.ImportAsset(f.ctx, "another-owner", testAsset(other.ID, folder.ID, "other.jpg", "other"))
	f.must(err)
	return photo
}

func TestCatalogRejectsMixedOwnershipBeforeFirstChange(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("local.png", solid(t, 19), 201, nil)
	b := f.foreignPhoto()
	var album Album
	var subject Subject
	f.call("POST", "/albums", `{"label":"Walk"}`, 201, &album)
	f.call("POST", "/subjects", `{"label":"Scout","kind":"pet"}`, 201, &subject)
	body := fmt.Sprintf(`{"asset_ids":[%q,%q],"label":"Park","categories":["nature"],"rating":5,"favorite":true,"review_state":"keep"}`, a.ID, b.ID)
	for _, request := range []struct{ method, path string }{
		{"POST", "/albums/" + album.ID + "/assets"},
		{"POST", "/subjects/" + subject.ID + "/assets/batch"},
		{"POST", "/subjects/" + subject.ID + "/split"},
		{"POST", "/tags/batch"},
		{"POST", "/assets/review/batch"}, {"PATCH", "/assets/review/batch"},
		{"POST", "/assets/trash/batch"},
		{"PUT", "/assets/categories/override/batch"},
	} {
		f.call(request.method, request.path, body, 404, nil)
	}
	f.audit("subject_created", subject.ID, "", 0, "pet")
	f.list("", 1)
	f.expectNoMemberships()
	if count, err := f.repo.BatchAssignUserTag(f.ctx, f.owner, b.LibraryID, []string{b.ID}, "No access"); count != 0 || !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign library count=%d err=%v", count, err)
	}
	if err := f.repo.DeleteAlbum(f.ctx, "another-owner", f.library, album.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func (f *galleryFixture) expectNoMemberships() {
	f.t.Helper()
	for _, table := range []string{"photo_album_asset", "photo_asset_subject", "photo_asset_review", "photo_asset_tag", "photo_tag", "photo_asset_category_override"} {
		var count int
		if err := f.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count > 0 {
			f.t.Fatalf("%s contains %d rows, error %v", table, count, err)
		}
	}
}

func TestCatalogAssignmentRollsBackWithAuditFailure(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("local.png", solid(t, 20), 201, nil)
	ids := []string{a.ID}
	for _, bad := range [][]string{nil, {a.ID, a.ID}, {a.ID + " "}, {""}, {"\xff"}, make([]string, maxBatchAssetCount+1)} {
		if _, err := f.repo.BatchAssignUserTag(f.ctx, f.owner, f.library, bad, "Tree"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad selection %q: %v", bad, err)
		}
	}
	valid := fmt.Sprintf(`{"asset_ids":[%q],"label":"Tree"}`, a.ID)
	f.call("POST", "/tags/batch", valid+" {}", 400, nil)
	_, err := f.db.Exec(`CREATE TRIGGER fail_catalog_history BEFORE INSERT ON photo_library_audit_event
 WHEN NEW.event_type='user_tags_assigned' BEGIN SELECT RAISE(ABORT,'audit offline'); END`)
	f.must(err)
	n, err := f.repo.BatchAssignUserTag(f.ctx, f.owner, f.library, ids, "Tree")
	if n != 0 || err == nil {
		t.Fatalf("reported success despite failed audit %d %v", n, err)
	}
	f.expectNoMemberships()
	if _, err = f.db.Exec("DROP TRIGGER fail_catalog_history"); err != nil {
		t.Fatal(err)
	}
	f.changed("POST", "/tags/batch", valid, "assigned_count", 1)
	f.list("q=Tree", 1)
}

func TestCatalogAlbumCoverAndDuplicateMembership(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("a.png", solid(t, 80), 201, nil)
	b := f.upload("b.png", solid(t, 81), 201, nil)
	var album Album
	f.call("POST", "/albums", `{"label":" Cafe\u0301 "}`, 201, &album)
	if album.Label != "Café" {
		t.Fatal(album)
	}
	path := "/albums/" + album.ID + "/assets"
	ids := fmt.Sprintf(`{"asset_ids":[%q,%q]}`, a.ID, b.ID)
	f.changed("POST", path, ids, "added_count", 2)
	f.changed("POST", path, ids, "added_count", 0)
	f.expectAlbumCover(b.ID, 2)
	f.call("GET", path+"?limit=-1", "", 400, nil)
	var page struct {
		Assets []Asset
		Next   string `json:"next_cursor"`
	}
	f.call("GET", path+"?limit=1", "", 200, &page)
	if len(page.Assets) != 1 || page.Next == "" {
		t.Fatal(page)
	}
	f.changed("DELETE", path, fmt.Sprintf(`{"asset_ids":[%q]}`, b.ID), "removed_count", 1)
	f.expectAlbumCover(a.ID, 1)
	f.changed("DELETE", path, ids, "removed_count", 1)
	f.changed("DELETE", path, ids, "removed_count", 0)
	f.expectAlbumCover("", 0)
	f.call("DELETE", "/albums/"+album.ID, "", 204, nil)
	f.call("DELETE", "/albums/"+album.ID, "", 404, nil)
	f.list("", 2)
}

func (f *galleryFixture) expectAlbumCover(id string, n int) {
	f.t.Helper()
	var result struct{ Albums []Album }
	f.call("GET", "/albums", "", 200, &result)
	if len(result.Albums) != 1 || result.Albums[0].AssetCount != n || result.Albums[0].CoverAssetID != id {
		f.t.Fatalf("albums %+v, expected %s (%d)", result, id, n)
	}
}

func TestCatalogSavedSearchAndFolderConfigurationRoundTrip(t *testing.T) {
	f := newGalleryFixture(t)
	f.call("PUT", "", `{"name":"Walks","timezone":"UTC","default_metadata_policy":"basic"}`, 200, nil)
	folderPath := "/folders/" + f.folder
	f.call("PUT", folderPath, `{"label":"Weekends","settings":{"recursive":true,"max_depth":3,"default_tags":["walk"]}}`, 200, nil)
	f.call("DELETE", folderPath, "", 204, nil)
	f.call("GET", "/folders?state=invalid", "", 400, nil)
	var removed struct{ Folders []SourceFolder }
	f.call("GET", "/folders?state=removed", "", 200, &removed)
	if len(removed.Folders) != 1 || removed.Folders[0].ID != f.folder {
		t.Fatal(removed)
	}
	f.call("POST", folderPath+"/restore", "", 204, nil)
	var active struct{ Folders []SourceFolder }
	f.call("GET", "/folders?state=active", "", 200, &active)
	if len(active.Folders) != 1 || active.Folders[0].Settings.MaxDepth != 3 {
		t.Fatal(active)
	}
	f.call("POST", "/saved-searches", `{"label":"Invalid","query":"bad\u0000query"}`, 400, nil)
	var view SavedSearch
	f.call("POST", "/saved-searches", `{"label":"Keepers","query":"park","review_filters":{"min_rating":4},"structural_filters":{"format":"png"}}`, 201, &view)
	var config PortableConfiguration
	file := f.call("GET", "/configuration/export", "", 200, &config)
	if config.Collection.Name != "Walks" || len(config.SavedViews) != 1 || file.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(config)
	}
	f.call("DELETE", "/saved-searches/"+view.ID, "", 204, nil)
	f.call("DELETE", "/saved-searches/"+view.ID, "", 404, nil)
	f.mergeConfiguration(file.Body.String())
}

func (f *galleryFixture) mergeConfiguration(raw string) {
	f.t.Helper()
	body := `{"configuration":` + raw + `}`
	f.call("POST", "/configuration/import", body+" {}", 400, nil)
	f.call("POST", "/configuration/import", `{"unknown":true}`, 400, nil)
	f.call("POST", "/configuration/import", `{"configuration":{}}`, 400, nil)
	f.changed("POST", "/configuration/import", body, "saved_views", 1)
	f.changed("POST", "/configuration/import", body, "saved_views", 1)
	var result struct {
		Views []SavedSearch `json:"saved_searches"`
	}
	f.call("GET", "/saved-searches", "", 200, &result)
	if len(result.Views) != 1 {
		f.t.Fatal(result)
	}
	v := result.Views[0]
	if v.Label != "Keepers" || v.Query != "park" || v.SubjectID != "" || v.ReviewFilters.MinRating != 4 || v.StructuralFilters.Format != "png" {
		f.t.Fatal(v)
	}
}

func TestCatalogBoundariesAuthorizeBeforeReadingContent(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("owner.png", solid(t, 23), 201, nil)
	// A malformed command must not reveal whether a particular item exists to
	// an unauthenticated visitor or a reader who cannot write to the library.
	path := "/assets/" + a.ID
	f.ctx = t.Context()
	for _, read := range []string{"/configuration/export", "/category-review-aggregates", "/albums", "/albums/missing/assets", "/saved-searches", "/folders", "/tags", path + "/tags", path + "/review", path + "/categories/override", path + "/categories/suggestions"} {
		f.call("GET", read, "", 401, nil)
	}
	reader := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceCloudflareAccess, Issuer: "example", Subject: "guest", Verified: true, Scopes: []string{ReadCapability}, ExpiresAt: time.Now().Add(time.Hour)}
	f.ctx = identity.WithPrincipal(t.Context(), reader)
	for _, write := range []struct{ method, path string }{
		{"POST", "/configuration/import"}, {"POST", "/albums"}, {"POST", "/albums/missing/assets"}, {"DELETE", "/albums/missing"},
		{"POST", "/folders"}, {"DELETE", "/folders/missing"}, {"POST", "/folders/missing/restore"},
		{"POST", "/saved-searches"}, {"DELETE", "/saved-searches/missing"},
		{"PUT", path + "/review"}, {"POST", "/assets/review/batch"}, {"PATCH", "/assets/review/batch"}, {"POST", path + "/trash"}, {"POST", "/assets/trash/batch"},
		{"POST", path + "/tags"}, {"DELETE", path + "/tags/missing"}, {"POST", path + "/tags/missing/restore"},
		{"POST", "/tags/rename"}, {"POST", "/tags/batch"}, {"POST", "/tags/remove-all"},
		{"POST", path + "/categories/suggestions"}, {"PATCH", path + "/categories/suggestions/missing"},
		{"POST", path + "/categories/suggestions/jobs"}, {"PUT", path + "/categories/override"}, {"DELETE", path + "/categories/override"},
		{"PUT", "/assets/categories/override/batch"}, {"POST", "/assets/categories/override/batch-clear"},
	} {
		f.call(write.method, write.path, "{", 403, nil)
	}
}

func TestCatalogMalformedCommandsKeepEarlierState(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("a.png", solid(t, 88), 201, nil)
	path := "/assets/" + a.ID
	f.call("PUT", path+"/review", `{"review_state":"keep","rating":5}`, 200, nil)
	f.call("PUT", path+"/review", `{"review_state":"keep","rating":9}`, 400, nil)
	f.call("PUT", path+"/review", `{"review_state":"unknown"}`, 400, nil)
	var state struct{ Review AssetReview }
	f.call("GET", path+"/review", "", 200, &state)
	if state.Review.Rating != 5 || state.Review.ReviewState != "keep" {
		t.Fatal(state)
	}
	for _, payload := range []string{`{}`, `{"categories":null}`, `{"categories":["unknown"]}`, `{"categories":["travel","travel"]}`} {
		f.call("PUT", path+"/categories/override", payload, 400, nil)
	}
	f.call("PUT", "/assets/categories/override/batch", `{}`, 400, nil)
	f.call("POST", "/albums", `{"label":"Cover"}`, 201, nil)
	f.call("POST", "/albums", `{"label":"cover"}`, 409, nil)
	f.call("POST", "/albums", `{"label":" "}`, 400, nil)
	f.call("POST", "/albums/missing/assets", `{"asset_ids":[]}`, 400, nil)
	f.call("POST", "/albums/missing/assets", fmt.Sprintf(`{"asset_ids":[%q]}`, a.ID), 404, nil)
	f.call("POST", "/tags/rename", `{"old_label":"walk","new_label":"Walk"}`, 400, nil)
	f.call("POST", "/tags/rename", `{"old_label":"","new_label":"Walk"}`, 400, nil)
	f.call("POST", "/tags/rename", `{"old_label":"trees","new_label":"Walk"}`, 404, nil)
	f.call("POST", "/tags/restore-all", `{"label":"missing"}`, 404, nil)
	f.call("POST", "/tags/remove-all", `{}`, 400, nil)
	f.call("POST", "/tags/batch-remove", `{}`, 400, nil)
	f.changed("POST", "/tags/batch-remove", fmt.Sprintf(`{"label":"missing","asset_ids":[%q]}`, a.ID), "removed_count", 0)
	f.expectAlbumCover("", 0)
}

func TestCatalogPartialReviewPreservesOtherFieldsInOneCommit(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("first.png", solid(t, 11), 201, nil)
	b := f.upload("second.png", solid(t, 12), 201, nil)
	f.call("PUT", "/assets/"+a.ID+"/review", `{"rating":4,"review_state":"keep","note":"Initial"}`, 200, nil)
	read := func(id string) AssetReview {
		t.Helper()
		var response struct{ Review AssetReview }
		f.call("GET", "/assets/"+id+"/review", "", 200, &response)
		return response.Review
	}
	const path = "/assets/review/batch"
	both := fmt.Sprintf(`{"asset_ids":[%q,%q],`, a.ID, b.ID)
	first := fmt.Sprintf(`{"asset_ids":[%q],`, a.ID)
	f.changed("PATCH", path, both+`"favorite":true}`, "updated_count", 2)
	f.audit("asset_reviews_changed", "", "", 2, "")
	if r := read(b.ID); !r.Favorite || r.Rating != 0 || r.ReviewState != "unreviewed" || r.Note != "" {
		t.Fatalf("new review has the wrong defaults: %+v", r)
	}
	f.changed("PATCH", path, first+`"note":"Water"}`, "updated_count", 1)
	f.changed("PATCH", path, first+`"rating":5}`, "updated_count", 1)
	for _, bad := range []string{`"rating":7}`, `"favorite":null}`, `"note":8}`, `"review_state":"unknown"}`} {
		f.call("PATCH", path, both+bad, 400, nil)
	}
	if r := read(a.ID); !r.Favorite || r.Rating != 5 || r.ReviewState != "keep" || r.Note != "Water" {
		t.Fatalf("partial review lost an independent change: %+v", r)
	}
	f.list("q=Water&favorite=true&min_rating=5", 1)
	f.changed("PATCH", path, both+`"favorite":false,"note":"","rating":0}`, "updated_count", 2)
	if r := read(a.ID); r.Favorite || r.Rating != 0 || r.Note != "" || r.ReviewState != "keep" {
		t.Fatalf("zero values were not applied: %+v", r)
	}
	f.list("q=Water", 0)
}
