package library

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"image-tools/internal/steps"
)

func TestGalleryBackupAndRestore(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("beach.png", solid(t, 1), 201, map[string]string{"album": "Trips"})
	var subject Subject
	f.call("POST", "/subjects", `{"kind":"pet","label":"Sprocket"}`, 201, &subject)
	f.call("PUT", "/assets/"+a.ID+"/subjects/"+subject.ID, "", 204, nil)
	edited := solid(t, 2)
	f.seedEditHistory(a, edited)
	b := f.call("GET", "/backup", "", 200, nil)
	restored := newGalleryFixture(t)
	restored.req("POST", "/restore", bytes.NewReader(b.Body.Bytes()), "application/zip", 200, nil)
	var alias string
	if err := restored.db.QueryRow("SELECT name FROM step_alias").Scan(&alias); err != nil || alias != "Portrait" {
		t.Fatal("missing named tool", alias, err)
	}
	got := restored.list("q=Sprocket+beach", 1)
	var key, jobID string
	if err := restored.db.QueryRow("SELECT ref,job_id FROM step_result").Scan(&key, &jobID); err != nil || jobID != "" || got[0].ResultRef != key {
		t.Fatalf("restored selection %q job %q, %v, asset: %+v", key, jobID, err, got[0])
	}
	engine := steps.Engine{DB: restored.db, Photos: restored.repo}
	picture, err := engine.Get(restored.ctx, "pic", "")
	if err != nil || len(picture.Steps) != 1 || picture.Steps[0].Model != "test" || picture.Steps[0].ResultRef != key || picture.Steps[0].Recipe == "recipe" {
		t.Fatalf("invalid restored edit: %+v %v", picture, err)
	}
	src, _, err := restored.h.blobs.Get(restored.ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if raw, err := io.ReadAll(src); err != nil || !bytes.Equal(raw, edited) {
		t.Fatal("edited bytes missing", err)
	}
	if !bytes.Equal(restored.call("GET", "/assets/"+got[0].ID, "", 200, nil).Body.Bytes(), solid(t, 1)) {
		t.Fatal("restored bytes differ")
	}
	var albums struct{ Albums []Album }
	restored.call("GET", "/albums", "", 200, &albums)
	if len(albums.Albums) != 1 || albums.Albums[0].AssetCount != 1 {
		t.Fatal(albums)
	}
	restored.req("POST", "/restore", bytes.NewReader(b.Body.Bytes()), "application/zip", 409, nil)
}

func TestGalleryGeneratedPictureKeepsOneOriginalAndRestrictsLaterEdits(t *testing.T) {
	f := newGalleryFixture(t)
	raw, edit := solid(t, 1), solid(t, 2)
	for ref, media := range map[string][]byte{"out/first": raw, "out/later": edit} {
		if err := f.h.blobs.Put(f.ctx, ref, bytes.NewReader(media), "image/png"); err != nil {
			t.Fatal(err)
		}
	}
	f.h.lookup = func(_ context.Context, digest string) (map[string]string, error) {
		facts := map[string]string{"picture.made": "made", "model.adult": "yes", "picture.sexual": "no"}
		if digest == digestOf(edit) {
			facts["picture.private"] = "yes"
		}
		return facts, nil
	}
	id, err := f.h.KeepMade(f.ctx, f.owner, "out/first", "personal prompt")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.h.blobs.Delete(f.ctx, "out/first"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.call("GET", "/assets/"+id, "", 200, nil).Body.Bytes(), raw) {
		t.Fatal("original depends on generated cache")
	}
	if a := f.list("q=made+here", 1)[0]; a.ID != id || !a.Cover || a.Private || strings.Contains(a.RelativePath, "personal") {
		t.Fatal(a)
	}
	if err = f.h.ProtectMade(f.ctx, f.owner, id, "out/later"); err != nil {
		t.Fatal(err)
	}
	f.list("", 0)
	a := f.list("state=private", 1)[0]
	if a.ID != id || a.BlobRef != originalKey(digestOf(raw)) {
		t.Fatal(a)
	}
	f.call("PUT", "/assets/"+a.ID+"/private", `{"private":false}`, 403, nil)
	facts, err := f.repo.PhotoFactsByHash(f.ctx, f.owner, digestOf(raw))
	if err != nil || facts["picture.private"] != "yes" || facts["model.adult"] != "yes" {
		t.Fatal(facts, err)
	}
	if foreign, err := f.repo.PhotoFactsByHash(f.ctx, "other", digestOf(raw)); err != nil || foreign != nil {
		t.Fatal(foreign, err)
	}
}

func (f *galleryFixture) seedEditHistory(a Asset, edited []byte) {
	t := f.t
	t.Helper()
	if err := f.h.blobs.Put(f.ctx, "out/edited", bytes.NewReader(edited), "image/png"); err != nil {
		t.Fatal(err)
	}
	_, err := f.db.Exec(`INSERT INTO step_picture VALUES ('pic',?,?,'picture','rev','now');
	INSERT INTO step_revision VALUES ('rev','pic','',?3,'now');
	INSERT INTO step_run (revision_id,status,result_ref,job_id) VALUES ('rev','completed','out/edited','untrusted');
	INSERT INTO step_result(owner_key,recipe,ref,job_id,model,seed,created_at) VALUES (?, 'recipe','out/edited','untrusted','test',999,'now');
	INSERT INTO step_pick VALUES ('rev','abc',?,'recipe');
	INSERT INTO step_binding VALUES ('rev','[{"id":"abc","recipe":"recipe","model":"test"}]');
	INSERT INTO step_annotation VALUES ('rev','{"comment":"Example"}');
	INSERT INTO step_picture VALUES ('tool',?,'','tool','v2','now');
	INSERT INTO step_revision VALUES ('v2','tool','','{"steps":[]}','now');
	INSERT INTO step_alias VALUES ('tool',?,'Portrait',0)`, f.owner, a.ID, `{"id":"pic","revision":"rev","input_ref":"`+a.BlobRef+`","steps":[{"id":"abc","tool":"crop","recipe":"recipe"}]}`)
	if err != nil {
		t.Fatal(err)
	}

}

func TestPortablePackageUsesPortableTrashState(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("day.png", solid(t, 8), 201, nil)
	f.call("POST", "/assets/"+a.ID+"/trash", "", 200, nil)
	var created struct{ Run PhotoDataExportRun }
	f.call("POST", "/data-exports", "{}", 201, &created)
	var page struct{ Records []PhotoDataExportRecord }
	f.call("GET", "/data-exports/"+created.Run.ID+"/records", "", 200, &page)
	for _, r := range page.Records {
		if r.Kind == "asset_state_evidence" {
			if !bytes.Contains(r.Payload, []byte(`"lifecycle_state":"trash"`)) {
				t.Fatalf("portable lifecycle mismatch: %s", r.Payload)
			}
			return
		}
	}
	t.Fatal("missing portable state")
}

// Restoring to a different empty library on this computer must create
// independent catalog identities, including references inside saved edits.
func TestGalleryRestoreWithOriginalLibraryPresent(t *testing.T) {
	source := newGalleryFixture(t)
	a := source.upload("lane.png", solid(t, 1), 201, map[string]string{"album": "Trips"})
	var subject Subject
	source.call("POST", "/subjects", `{"kind":"pet","label":"Scout"}`, 201, &subject)
	source.call("PUT", "/assets/"+a.ID+"/subjects/"+subject.ID, "", 204, nil)
	source.seedEditHistory(a, solid(t, 2))
	if _, err := source.db.Exec(`INSERT INTO step_annotation VALUES ('v2','{"id":"Portrait","description":"Portrait"}')`); err != nil {
		t.Fatal(err)
	}
	var album string
	if err := source.db.QueryRow("SELECT id FROM photo_album").Scan(&album); err != nil {
		t.Fatal(err)
	}
	if _, err := source.repo.CreateSavedSearch(source.ctx, source.owner, source.library, "Travels", "", "newest", subject.ID,
		AssetReviewFilter{}, StructuralAssetFilter{AlbumID: album}); err != nil {
		t.Fatal(err)
	}
	zip := source.call("GET", "/backup", "", 200, nil).Body
	other, err := source.repo.CreateLibrary(source.ctx, source.owner, "Another library", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	dest := *source
	dest.base = strings.TrimSuffix(source.base, source.library) + other.ID
	dest.library = other.ID
	dest.req("POST", "/restore", zip, "application/zip", 200, nil)
	var views struct {
		SavedSearches []SavedSearch `json:"saved_searches"`
	}
	dest.call("GET", "/saved-searches", "", 200, &views)
	if len(views.SavedSearches) != 1 {
		t.Fatalf("missing saved search: %v", views)
	}
	view := views.SavedSearches[0]
	if view.SubjectID == subject.ID || view.StructuralFilters.AlbumID == album {
		t.Fatal("restored view refers to the old library")
	}
	restored := dest.list("subject_id="+view.SubjectID+"&album_id="+view.StructuralFilters.AlbumID, 1)[0]
	if restored.ID == a.ID || restored.ResultRef == "" {
		t.Fatal("missing independent picture", restored)
	}
	var picID, revID string
	if err := dest.db.QueryRow("SELECT id,head FROM step_picture WHERE photo_id=?", restored.ID).Scan(&picID, &revID); err != nil {
		t.Fatal(err)
	}
	engine := steps.Engine{DB: dest.db, Photos: dest.repo}
	picture, err := engine.Get(dest.ctx, picID, "")
	if err != nil || picture.Revision != revID || picture.ID != picID || picture.PhotoID != restored.ID || len(picture.Steps) != 1 || picture.Steps[0].ResultRef != restored.ResultRef {
		t.Fatalf("detached edit after restore: %+v %v", picture, err)
	}
	var alias string
	if err := dest.db.QueryRow("SELECT name FROM step_alias WHERE picture_id<>'tool' AND archived=0").Scan(&alias); err != nil || !strings.HasPrefix(alias, "Portrait-") {
		t.Fatal("missing independent named tool", alias, err)
	}
	var annotationID, description string
	if err := dest.db.QueryRow(`SELECT json_extract(b.value,'$.id'), json_extract(b.value,'$.description')
		 FROM step_alias a JOIN step_picture p ON a.picture_id=p.id JOIN step_annotation b ON b.revision_id=p.head WHERE a.name=?`, alias).Scan(&annotationID, &description); err != nil || annotationID != alias || description != "Portrait" {
		t.Fatal("tool annotation changed or points to the old tool", annotationID, description, err)
	}
	dest.call("POST", "/assets/"+restored.ID+"/trash", "", 200, nil)
	dest.call("DELETE", "/trash", "", 200, nil)
	if !bytes.Equal(source.call("GET", "/assets/"+a.ID, "", 200, nil).Body.Bytes(), solid(t, 1)) || source.list("subject_id="+subject.ID, 1)[0].ResultRef != "out/edited" {
		t.Fatal("changing the restored library affected the original")
	}
}
