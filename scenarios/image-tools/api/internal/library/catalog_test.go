package library

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func (f *galleryFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func catalogWant[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, expected %v", got, want)
	}
}

// Foreign keys also tie saved searches and owner-chosen portraits to their
// subjects. Exercise those relationships in the same database as the gallery.
func TestCatalogSearchWithoutSubject(t *testing.T) {
	f := newGalleryFixture(t)
	search, err := f.repo.CreateSavedSearch(f.ctx, f.owner, f.library, "   Café  ", "  bridge  ", "", "", AssetReviewFilter{}, StructuralAssetFilter{})
	f.must(err)
	if search.Label != "Café" || search.Query != "bridge" || search.SubjectID != "" {
		t.Fatalf("saved search %#v", search)
	}
	_, err = f.repo.CreateSavedSearch(f.ctx, f.owner, f.library, "CAFE\u0301", "new", "", "", AssetReviewFilter{}, StructuralAssetFilter{})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("duplicate %v", err)
	}
	_, err = f.repo.CreateSavedSearch(f.ctx, f.owner, f.library, "Other", "", "", "missing", AssetReviewFilter{}, StructuralAssetFilter{})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing subject %v", err)
	}
	list, err := f.repo.ListSavedSearches(f.ctx, f.owner, f.library)
	f.must(err)
	if len(list) != 1 || list[0].ID != search.ID || list[0].SubjectID != "" {
		t.Fatalf("list %+v %v", list, err)
	}
}

func TestCatalogSplitWithPinnedCover(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("one.png", solid(t, 11), 201, nil)
	b := f.upload("two.png", solid(t, 22), 201, nil)
	s, err := f.repo.CreateSubject(f.ctx, f.owner, f.library, "person", "River")
	f.must(err)
	n, err := f.repo.BatchAssignSubject(f.ctx, f.owner, f.library, s.ID, []string{a.ID, b.ID})
	f.must(err)
	catalogWant(t, n, 2)
	crop := &PortraitRegion{Width: .4, Height: .5}
	_, err = f.repo.SetCover(f.ctx, f.owner, f.library, s.ID, a.ID, crop)
	f.must(err)
	split, err := f.repo.SplitSubject(f.ctx, f.owner, f.library, s.ID, "Sky", []string{a.ID})
	f.must(err)
	catalogWant(t, split.MovedPhotoCount, 1)
	items, err := f.repo.ListSubjects(f.ctx, f.owner, f.library)
	f.must(err)
	catalogWant(t, len(items), 2)
	catalogWant(t, items[0].CoverAssetID, b.ID)
	catalogWant(t, items[1].CoverAssetID, a.ID)
	catalogWant(t, items[0].CoverRegion, nil)
	catalogWant(t, items[1].CoverRegion, nil)
}

func (f *galleryFixture) changed(method, path, body, field string, want int) {
	f.t.Helper()
	var result map[string]any
	f.call(method, path, body, 200, &result)
	if result[field] != float64(want) {
		f.t.Fatalf("%s %s returned %v, want %s=%d", method, path, result, field, want)
	}
}

func (f *galleryFixture) audit(kind, target, related string, count int, outcome string) {
	f.t.Helper()
	events, _, err := f.repo.ListAuditEvents(f.ctx, f.owner, f.library, 1, "")
	if err != nil || len(events) != 1 {
		f.t.Fatalf("missing history: %v, %v", events, err)
	}
	e := events[0]
	if e.EventType != kind || e.TargetID != target || e.RelatedID != related || e.Quantity != count || e.Outcome != outcome {
		f.t.Fatalf("unexpected history entry %+v", e)
	}
}

func TestCatalogTagMergeRetainsModelAttribution(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("a.png", solid(t, 33), 201, nil)
	b := f.upload("b.png", solid(t, 34), 201, nil)
	path := "/assets/" + a.ID + "/tags"
	var source, target Tag
	f.call("POST", path, `{"label":"  Cafe\u0301  "}`, 201, &source)
	if source.Label != "Café" {
		t.Fatalf("canonical label %q", source.Label)
	}
	f.audit("user_tag_assigned", a.ID, source.ID, 1, "")
	f.call("POST", path, `{"label":"Trip"}`, 201, &target)
	// This suggestion belongs to the model, even though the owner used the
	// same label. A user rename must neither move nor accept it.
	_, err := f.db.Exec(`INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at)
 VALUES(?,?,?,'model',0.6,'wildlife','rejected',?)`, f.library, a.ID, source.ID, time.Now().UTC().Format(timestampFormat))
	f.must(err)
	f.call("DELETE", path+"/"+target.ID, "", 204, nil)
	f.call("DELETE", path+"/"+target.ID, "", 404, nil)
	f.call("POST", path+"/"+target.ID+"/restore", "", 200, nil)
	f.call("DELETE", path+"/"+target.ID, "", 204, nil)
	body := fmt.Sprintf(`{"asset_ids":[%q,%q],"label":"CAFÉ"}`, a.ID, b.ID)
	f.changed("POST", "/tags/batch", body, "assigned_count", 2)
	f.changed("POST", "/tags/batch-remove", body, "removed_count", 2)
	f.changed("POST", "/tags/batch-remove", body, "removed_count", 0)
	f.changed("POST", "/tags/batch-restore", body, "restored_count", 2)
	f.audit("user_tags_restored", "", source.ID, 2, "")
	f.call("DELETE", "/assets/"+b.ID+"/tags/"+source.ID, "", 204, nil)
	f.changed("POST", "/tags/rename", `{"old_label":"café","new_label":"TRIP"}`, "moved_count", 2)
	f.audit("user_tag_renamed", source.ID, target.ID, 2, "")
	f.call("POST", "/tags/rename", `{"old_label":"café","new_label":"Untouched"}`, 404, nil)
	var listed struct{ Tags []Tag }
	f.call("GET", path, "", 200, &listed)
	if len(listed.Tags) != 2 {
		t.Fatalf("tags %+v", listed.Tags)
	}
	model, user := listed.Tags[0], listed.Tags[1]
	if model.ID != source.ID || model.ReviewState != "rejected" || model.AssignmentSource != "model" || model.Confidence != .6 {
		t.Fatalf("attribution lost %+v", model)
	}
	if user.ID != target.ID || user.AssignmentSource != "user" || user.RemovedAt != nil {
		t.Fatalf("active assignment lost %+v", user)
	}
	f.changed("POST", "/tags/remove-all", `{"label":"trip"}`, "removed_count", 1)
	f.call("POST", "/tags/remove-all", `{"label":"trip"}`, 404, nil)
	f.changed("POST", "/tags/restore-all", `{"label":"trip"}`, "restored_count", 2)
	f.audit("user_tags_restored", "", target.ID, 2, "collection")
}

func TestCatalogTagPagesStayBoundToSearch(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("one.png", solid(t, 12), 201, nil)
	for _, label := range []string{"autumn", "summer", "sun", "a+b"} {
		f.call("POST", "/assets/"+a.ID+"/tags", fmt.Sprintf(`{"label":%q}`, label), 201, nil)
	}
	var first, second struct {
		Tags []UserTagSummary
		Next string `json:"next_cursor"`
	}
	f.call("GET", "/tags?limit=1&q=SU", "", 200, &first)
	catalogWant(t, len(first.Tags), 1)
	if first.Next == "" || first.Tags[0].Label != "summer" {
		t.Fatalf("first page %+v", first)
	}
	cursor := "&cursor=" + url.QueryEscape(first.Next)
	f.call("GET", "/tags?limit=1&q=su"+cursor, "", 200, &second)
	catalogWant(t, len(second.Tags), 1)
	if second.Next != "" || second.Tags[0].Label != "sun" {
		t.Fatalf("last page %+v", second)
	}
	for _, q := range []string{"?q=autumn" + cursor, "?limit=0", "?limit=no", "?cursor=bad", "?cursor=" + strings.Repeat("a", 2049), "?q=bad%00label"} {
		f.call("GET", "/tags"+q, "", 400, nil)
	}
	f.call("POST", "/assets/"+a.ID+"/tags", `{"label":"bad\u0000name"}`, 400, nil)
	if _, _, err := f.repo.ListUserTagCatalog(f.ctx, f.owner, "different", "su", 1, first.Next); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cross-library cursor accepted: %v", err)
	}
	if items, _, err := f.repo.ListUserTagCatalog(f.ctx, "another-owner", f.library, "", 0, ""); err != nil || len(items) != 0 {
		t.Fatalf("foreign tags %+v %v", items, err)
	}
}

func TestCatalogReviewsTrashAndOverrides(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("one.png", solid(t, 77), 201, nil)
	b := f.upload("two.png", solid(t, 78), 201, nil)
	path := "/assets/" + a.ID
	ids := fmt.Sprintf(`"asset_ids":[%q,%q]`, a.ID, b.ID)
	var review struct{ Review AssetReview }
	f.call("PUT", path+"/review", `{"asset_id":"forged","library_id":"forged","rating":4,"favorite":true,"review_state":"keep","note":"greenstone"}`, 200, &review)
	catalogWant(t, review.Review.AssetID, a.ID)
	catalogWant(t, review.Review.LibraryID, f.library)
	if !review.Review.Favorite || review.Review.UpdatedAt == nil {
		t.Fatal(review)
	}
	f.audit("asset_review_changed", a.ID, "", 1, "keep")
	f.list("q=greenstone", 1)
	f.changed("POST", "/assets/review/batch", `{`+ids+`,"rating":2,"review_state":"reject","note":"ruststone"}`, "updated_count", 2)
	f.call("GET", path+"/review", "", 200, &review)
	if review.Review.Note != "ruststone" || review.Review.Favorite || review.Review.Rating != 2 {
		t.Fatalf("batch review %+v", review)
	}
	f.audit("asset_reviews_changed", "", "", 2, "reject")
	f.list("q=greenstone", 0)
	f.list("q=ruststone", 2)
	f.call("POST", path+"/trash", "", 200, nil)
	f.audit("asset_trashed", a.ID, "", 1, "")
	both := "{" + ids + "}"
	f.changed("POST", "/assets/trash/batch", both, "updated_count", 1)
	f.changed("POST", "/assets/trash/batch", both, "updated_count", 0)
	f.audit("assets_trashed", "", "", 1, "")
	f.call("POST", path+"/restore", "", 200, nil)
	f.changed("POST", "/assets/restore/batch", both, "updated_count", 1)
	f.list("", 2)

	var state struct{ Override CategoryOverride }
	override := path + "/categories/override"
	f.call("PUT", override, `{"categories":[]}`, 200, &state)
	if !state.Override.OverrideSet || state.Override.Categories == nil {
		t.Fatalf("lost empty override %+v", state)
	}
	f.audit("asset_category_override_set", a.ID, "", 0, "user")
	f.changed("PUT", "/assets/categories/override/batch", `{`+ids+`,"categories":["travel","animals"]}`, "updated_count", 2)
	f.call("GET", override, "", 200, &state)
	if !slices.Equal(state.Override.Categories, []string{"animals", "travel"}) {
		t.Fatalf("categories %+v", state)
	}
	f.call("DELETE", override, "", 204, nil)
	f.audit("asset_category_override_cleared", a.ID, "", 1, "model_suggestions_restored")
	f.changed("POST", "/assets/categories/override/batch-clear", both, "cleared_count", 1)
	f.changed("POST", "/assets/categories/override/batch-clear", both, "cleared_count", 0)
	f.call("GET", override, "", 200, &state)
	if state.Override.OverrideSet {
		t.Fatal("override still set")
	}
}
