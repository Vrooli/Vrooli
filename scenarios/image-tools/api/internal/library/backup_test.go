package library

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

// A bad digest must leave neither catalog rows nor an unreadable original.
func TestGalleryRejectsChangedBackupBytesBeforePublication(t *testing.T) {
	source := newGalleryFixture(t)
	first := source.upload("first.png", solid(t, 1), 201, nil)
	second := source.upload("second.png", solid(t, 2), 201, nil)
	archive := source.call("GET", "/backup", "", 200, nil).Body.Bytes()
	in, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	out := zip.NewWriter(&buf)
	for _, file := range in.File {
		src, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		dst, err := out.CreateHeader(&zip.FileHeader{Name: file.Name, Method: file.Method})
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(file.Name, "/"+second.SHA256) {
			_, err = dst.Write(solid(t, 3))
		} else {
			_, err = io.Copy(dst, src)
		}
		if err != nil {
			t.Fatal(err)
		}
		src.Close()
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
	dest := newGalleryFixture(t)
	count := 0
	dest.h.blobs.BeforeWrite = func(context.Context, string) error { count++; return nil }
	dest.req("POST", "/restore", &buf, "application/zip", 400, nil)
	dest.list("", 0)
	if count != 0 {
		t.Fatalf("published %d unverified files", count)
	}
	if src, _, err := dest.h.blobs.Get(dest.ctx, first.BlobRef); err == nil {
		src.Close()
		t.Fatal("first file was already restored")
	}
}

func TestGalleryErasureResumesAfterInterruption(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("first.png", solid(t, 1), 201, nil)
	f.call("GET", "/assets/"+a.ID+"/thumbnail", "", 200, nil)
	_, err := f.db.Exec(`INSERT INTO photo_erasure(owner_key,sha256,blob_ref) VALUES(?,?,?);DELETE FROM photo_asset`, f.owner, a.SHA256, a.BlobRef)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = f.h.retryErasure(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{a.BlobRef, photoThumbnailKey(a.SHA256), tinyKey(a.SHA256)} {
		if r, _, err := f.h.blobs.Get(f.ctx, key); err == nil {
			r.Close()
			t.Fatalf("still on disk: %s", key)
		}
	}
}

func TestGalleryRejectedImportDoesNotLeaveAnOriginal(t *testing.T) {
	f := newGalleryFixture(t)
	raw := solid(t, 7)
	f.upload("bad.png", raw, 400, map[string]string{"album": strings.Repeat("x", 65)})
	f.list("", 0)
	if r, _, err := f.h.blobs.Get(f.ctx, originalKey(digestOf(raw))); err == nil {
		r.Close()
		t.Fatal("uncommitted bytes remained after rejection")
	}
}

func TestGalleryEmptyTrashRetiresRevisionsAndRefusesActiveRenders(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("first.png", solid(t, 1), 201, nil)
	_, err := f.db.Exec(`INSERT INTO step_picture VALUES ('pic',?,?,'picture','rev','now');
INSERT INTO step_revision VALUES ('rev','pic','','{"steps":[]}','now');
INSERT INTO step_run(revision_id,status) VALUES ('rev','running');`, f.owner, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.call("POST", "/assets/"+a.ID+"/trash", "", 200, nil)
	f.call("DELETE", "/trash", "", 409, nil)
	f.list("state=trash", 1)
	if _, err = f.db.Exec("UPDATE step_run SET status='completed'"); err != nil {
		t.Fatal(err)
	}
	f.call("DELETE", "/trash", "", 200, nil)
	f.list("state=trash", 0)
	var revisions int
	if err = f.db.QueryRow("SELECT COUNT(*) FROM step_revision").Scan(&revisions); err != nil || revisions != 0 {
		t.Fatal(revisions, err)
	}
}

// A restored rendition is an owned file. Emptying Trash releases it only
// when no other picture, tool or selected revision still points to it.
func TestEmptyTrashReleasesOnlyUnreferencedRestoredMedia(t *testing.T) {
	f := newGalleryFixture(t)
	first := f.upload("one.png", solid(t, 1), 201, nil)
	second := f.upload("two.png", solid(t, 2), 201, nil)
	f.seedEditHistory(first, solid(t, 3))
	archive := f.call("GET", "/backup", "", 200, nil)
	dest := newGalleryFixture(t)
	dest.req("POST", "/restore", archive.Body, "application/zip", 200, nil)
	var render string
	if err := dest.db.QueryRow("SELECT ref FROM step_result").Scan(&render); err != nil || !strings.HasPrefix(render, "library/steps/") {
		t.Fatal(render, err)
	}
	_, err := dest.db.Exec(`INSERT INTO step_picture VALUES('second',?,?,'picture','other','now');
	INSERT INTO step_revision VALUES('other','second','',?3,'now')`, dest.owner, second.ID, `{"input_ref":"`+first.BlobRef+`","steps":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	empty := func(id string) {
		dest.call("POST", "/assets/"+id+"/trash", "", 200, nil)
		dest.call("DELETE", "/trash", "", 200, nil)
	}
	check := func(key string, want bool) {
		t.Helper()
		src, _, err := dest.h.blobs.Get(dest.ctx, key)
		if src != nil {
			src.Close()
		}
		if (err == nil) != want {
			t.Errorf("%s presence=%t, want=%t", key, err == nil, want)
		}
	}
	empty(first.ID)
	check(render, false)
	check(first.BlobRef, true)
	empty(second.ID)
	check(first.BlobRef, false)
	check(second.BlobRef, false)
}

func TestFailedRestoreDoesNotLeaveCopiesOrRemoveExistingBytes(t *testing.T) {
	src := newGalleryFixture(t)
	keep := src.upload("existing.png", solid(t, 6), 201, nil)
	one := src.upload("one.png", solid(t, 7), 201, nil)
	two := src.upload("two.png", solid(t, 8), 201, nil)
	archive := src.call("GET", "/backup", "", 200, nil).Body.Bytes()
	dest := newGalleryFixture(t)
	if err := dest.h.blobs.Put(dest.ctx, keep.BlobRef, bytes.NewReader(solid(t, 6)), "image/png"); err != nil {
		t.Fatal(err)
	}
	writes := 0
	dest.h.blobs.BeforeWrite = func(ctx context.Context, key string) error {
		if key == keep.BlobRef {
			t.Errorf("overwriting existing original")
			return nil
		}
		writes++
		if writes == 2 {
			return io.ErrShortWrite
		}
		return nil
	}
	if _, err := dest.h.restoreBackup(dest.ctx, dest.owner, dest.library, bytes.NewReader(archive)); err == nil || writes != 2 {
		t.Fatalf("writes=%d err=%v", writes, err)
	}
	dest.list("", 0)
	for _, a := range []Asset{one, two, keep} {
		reader, _, err := dest.h.blobs.Get(dest.ctx, a.BlobRef)
		if reader != nil {
			reader.Close()
		}
		if (err == nil) != (a.ID == keep.ID) {
			t.Errorf("wrong retention for %s: %v", a.RelativePath, err)
		}
	}
	dest.h.blobs.BeforeWrite = nil
	dest.req("POST", "/restore", bytes.NewReader(archive), "application/zip", 200, nil)
	dest.list("", 3)
}

func TestBackupChecksOwnerOnReadAndRestore(t *testing.T) {
	f := newGalleryFixture(t)
	f.upload("first.png", solid(t, 1), 201, nil)
	var raw bytes.Buffer
	if err := f.h.writeBackup(f.ctx, &raw, "stranger", f.library); err == nil {
		t.Error("foreign export succeeded")
	}
	backup := f.call("GET", "/backup", "", 200, nil)
	dest := newGalleryFixture(t)
	if _, err := dest.h.restoreBackup(dest.ctx, "stranger", dest.library, backup.Body); err == nil {
		t.Error("foreign restore succeeded")
	}
	dest.list("", 0)
}

func TestRestoreRequiresHistoryWithinOnePicture(t *testing.T) {
	for _, tt := range []struct {
		name, parent string
		valid        bool
	}{
		{"branch", "v1", true}, {"cycle", "v3", false}, {"loop", "v2", false}, {"foreign", "other", false}, {"missing", "absent", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := restoreState{
				parents:  map[string]string{"v1": "p", "v2": "p", "v3": "p", "branch": "p", "other": "q"},
				previous: map[string]string{"v2": tt.parent, "v3": "v2", "branch": "v1"},
			}
			if err := s.checkRevisions(); (err == nil) != tt.valid {
				t.Fatalf("parent %q: %v", tt.parent, err)
			}
		})
	}
}

func TestBackupDefinitionMustBeOneDocument(t *testing.T) {
	for _, def := range []string{`{"input_ref":"one"}{}`, `{}trailing`, `{"ref":{"ref":"other"}}`, `{"image_ref":42}`} {
		row := archiveRow{Table: "step_revision", Fields: map[string]any{"definition": def}}
		if err := row.references("lib", func(ref string) (string, error) { return ref, nil }); err == nil {
			t.Errorf("accepted %s", def)
		}
	}
}

func TestUploadDoesNotReplaceExistingOriginalOrLoseRollback(t *testing.T) {
	f := newGalleryFixture(t)
	existing := solid(t, 4)
	key := originalKey(digestOf(existing))
	if err := f.h.blobs.Put(f.ctx, key, bytes.NewReader(existing), "image/png"); err != nil {
		t.Fatal(err)
	}
	var puts int
	f.h.blobs.BeforeWrite = func(ctx context.Context, key string) error {
		puts++
		var count int
		if err := f.db.QueryRow("SELECT COUNT(*) FROM photo_erasure WHERE owner_key=? AND blob_ref=?", f.owner, key).Scan(&count); err != nil || count != 1 {
			t.Errorf("missing rollback before write: %v %d", err, count)
		}
		return nil
	}
	f.upload("rejected.png", existing, 400, map[string]string{"album": strings.Repeat("x", 65)})
	if r, _, err := f.h.blobs.Get(f.ctx, key); err != nil {
		t.Error("lost preexisting original", err)
	} else {
		r.Close()
	}
	f.upload("original.png", existing, 201, nil)
	f.upload("again.png", existing, 200, nil)
	f.upload("another.png", solid(t, 5), 201, nil)
	if puts != 1 {
		t.Errorf("wrote %d originals, want only one new file", puts)
	}
	var count int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM photo_erasure").Scan(&count); err != nil || count != 0 {
		t.Fatal("stale erase after commit", err, count)
	}
}

func TestUploadRefusesExpiredLeaseBeforeStorage(t *testing.T) {
	f := newGalleryFixture(t)
	raw := solid(t, 7)
	u := runningUpload(t, f, ImportCandidate{RelativePath: "p.png", SizeBytes: int64(len(raw))})
	if _, err := f.db.Exec("UPDATE photo_ingest SET lease_expires_at='2001-01-01'"); err != nil {
		t.Fatal(err)
	}
	f.h.blobs.BeforeWrite = func(context.Context, string) error { t.Error("stale lease reached storage"); return nil }
	f.upload("p.png", raw, 409, map[string]string{"import_run_id": u.ID, "lease_token": u.LeaseToken})
	f.list("", 0)
}
