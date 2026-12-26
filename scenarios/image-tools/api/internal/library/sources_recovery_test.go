package library

import (
	"errors"
	"image-tools/internal/access"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func cameraSource(t *testing.T, f *galleryFixture) (string, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("IMAGE_TOOLS_LIBRARY_SOURCES", folderPayload(t, map[string]string{"Camera": root}))
	var list struct{ Sources []mediaSource }
	f.call("GET", "/sources", "", 200, &list)
	if len(list.Sources) != 1 {
		t.Fatal(list)
	}
	return root, `{"id":"` + list.Sources[0].ID + `","kind":"folder"`
}

func TestSourceCommandValidatesEnvelopeAndStorageChoice(t *testing.T) {
	f := newGalleryFixture(t)
	_, body := cameraSource(t, f)
	f.call("POST", "/sources", body+`} {}`, 400, nil)
	f.call("POST", "/sources", body+`,"extra":true}`, 400, nil)
	f.call("POST", "/sources", body+`,"keep_copy":null}`, 400, nil)
	var job, again libraryJob
	f.call("POST", "/sources", body+`,"keep_copy":false}`, 202, &job)
	f.call("POST", "/sources", body+`,"keep_copy":false}`, 202, &again)
	if job.ID == "" || job.ID != again.ID {
		t.Fatal(job, again)
	}
	f.call("POST", "/sources", body+`,"keep_copy":true}`, 409, nil)
}

func TestSourceRestartsPartialEnumerationWithoutStalePaths(t *testing.T) {
	f := newGalleryFixture(t)
	root, body := cameraSource(t, f)
	path := filepath.Join(root, "old.png")
	if err := os.WriteFile(path, solid(t, 1), 0600); err != nil {
		t.Fatal(err)
	}
	var job libraryJob
	f.call("POST", "/sources", body+"}", 202, &job)
	scanCamera(t, f, root, job.ID)
	var err error
	// The worker stopped after persisting one batch, before sealing the scan.
	if err = os.Rename(path, filepath.Join(root, "new.png")); err != nil {
		t.Fatal(err)
	}
	if _, err = f.h.runSource(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Status != "complete" || job.Imported != 1 || job.Failed != 0 || job.Pending != 0 {
		t.Fatal(job)
	}
	f.list("", 1)
}

func TestSourceDoesNotAttributeReplacementToOldScan(t *testing.T) {
	f := newGalleryFixture(t)
	root, body := cameraSource(t, f)
	path := filepath.Join(root, "one.png")
	if err := os.WriteFile(path, solid(t, 1), 0600); err != nil {
		t.Fatal(err)
	}
	var job libraryJob
	f.call("POST", "/sources", body+"}", 202, &job)
	scanCamera(t, f, root, job.ID)
	var err error
	if err = f.h.finishSource(f.ctx, job.ID, "running"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, solid(t, 2), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.h.runSource(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Imported != 0 || job.Failed != 1 {
		t.Fatal(job)
	}
	f.list("", 0)
	f.call("POST", "/sources", body+"}", 202, &job)
	if _, err = f.h.runSource(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.list("", 1)
}

func scanCamera(t *testing.T, f *galleryFixture, root, id string) {
	t.Helper()
	dir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err = f.h.discoverSource(f.ctx, dir, id, "folder"); err != nil {
		t.Fatal(err)
	}
}

func TestSourceCheckpointFailureCanRetryWithoutResubmission(t *testing.T) {
	f := newGalleryFixture(t)
	root, body := cameraSource(t, f)
	if err := os.WriteFile(filepath.Join(root, "day.png"), solid(t, 1), 0600); err != nil {
		t.Fatal(err)
	}
	var job libraryJob
	f.call("POST", "/sources", body+"}", 202, &job)
	if ran, err := f.h.runSource(access.WithOwner(f.ctx, "other")); ran || err != nil {
		t.Fatal("another owner could run the queued source", err)
	}
	if _, err := f.db.Exec(`CREATE TRIGGER stop_checkpoint BEFORE UPDATE OF state ON photo_ingest_item
WHEN NEW.state='imported' BEGIN SELECT RAISE(ABORT,'lost progress'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.runSource(f.ctx); !errors.Is(err, errSourceCheckpoint) {
		t.Fatal(err)
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Status != "running" || job.Pending != 1 {
		t.Fatal(job)
	}
	f.list("", 0)
	if _, err := f.db.Exec("DROP TRIGGER stop_checkpoint"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.runSource(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.list("", 1)
}

func TestSourceRelinkRestoresMovedLinkedOriginal(t *testing.T) {
	f := newGalleryFixture(t)
	root, body := cameraSource(t, f)
	f.call("PUT", "/folders/"+f.folder, `{"label":"Camera","settings":{"preserve_hierarchy":true}}`, 200, nil)
	from, to := filepath.Join(root, "old.png"), filepath.Join(root, "new.png")
	raw := solid(t, 7)
	if err := os.WriteFile(from, raw, 0600); err != nil {
		t.Fatal(err)
	}
	f.call("POST", "/sources", body+`,"keep_copy":false}`, 202, nil)
	if _, err := f.h.runSource(f.ctx); err != nil {
		t.Fatal(err)
	}
	asset := f.list("", 1)[0]
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	f.call("GET", "/assets/"+asset.ID, "", 410, nil)
	info, err := os.Stat(to)
	if err != nil {
		t.Fatal(err)
	}
	destination := RelinkSourceFolderLocationRequest{
		FromRelativePath: "old.png", ToRelativePath: "new.png", SHA256: digestOf(raw), SizeBytes: info.Size(), SourceModifiedAt: info.ModTime(),
	}
	f.call("POST", "/folders/"+f.folder+"/relink", folderPayload(t, destination), 204, nil)
	if digestOf(f.call("GET", "/assets/"+asset.ID, "", 200, nil).Body.Bytes()) != asset.SHA256 {
		t.Fatal("relinked bytes differ")
	}
	if err := os.WriteFile(to, solid(t, 8), 0600); err != nil {
		t.Fatal(err)
	}
	f.call("GET", "/assets/"+asset.ID, "", 410, nil)
}
