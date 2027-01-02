package library

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGalleryPairedPhoneRedemption(t *testing.T) {
	f := newGalleryFixture(t)
	var pair struct{ Token string }
	f.call("POST", "/pair", "{}", 201, &pair)
	if pair.Token == "" {
		t.Fatal("missing token")
	}
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	form.WriteField("token", pair.Token)
	for i, name := range []string{"blue.png", "green.png"} {
		part, err := form.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(solid(t, uint8(i))); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	var result struct{ Imported int }
	f.req("POST", "/pair/import", bytes.NewReader(b.Bytes()), form.FormDataContentType(), 200, &result)
	if result.Imported != 2 {
		t.Fatal(result)
	}
	f.req("POST", "/pair/import", bytes.NewReader(b.Bytes()), form.FormDataContentType(), 403, nil)
	f.list("", 2)
}
func TestGalleryPermittedSourcesOnly(t *testing.T) {
	f := newGalleryFixture(t)
	t.Setenv("IMAGE_TOOLS_LIBRARY_SOURCES", `{"Photos":"`+t.TempDir()+`"}`)
	var available struct{ Sources []struct{ ID, Label string } }
	f.call("GET", "/sources", "", 200, &available)
	if len(available.Sources) != 1 || available.Sources[0].ID == "" {
		t.Fatal(available)
	}
	f.call("POST", "/sources", `{"id":"/tmp","kind":"folder"}`, 400, nil)
	f.call("POST", "/sources", `{"id":"`+available.Sources[0].ID+`","kind":"immich","keep_copy":false}`, 202, nil)
}

func TestGalleryRestartsJobAndChecksLinkedOriginal(t *testing.T) {
	f := newGalleryFixture(t)
	root := t.TempDir()
	t.Setenv("IMAGE_TOOLS_LIBRARY_SOURCES", `{"Photos":"`+root+`"}`)
	write := func(name string, raw []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("one.png", solid(t, 1))
	write("metadata.json", []byte(`{"title":"Coral"}`))
	write("one.png.json", []byte(`{"photoTakenTime":{"timestamp":"1672531200"}}`))
	if err := os.Symlink(filepath.Join(t.TempDir(), "escape"), filepath.Join(root, "evil.png")); err != nil {
		t.Fatal(err)
	}
	var available struct{ Sources []mediaSource }
	f.call("GET", "/sources", "", 200, &available)
	var job libraryJob
	f.call("POST", "/sources", `{"id":"`+available.Sources[0].ID+`","kind":"takeout","keep_copy":false}`, 202, &job)
	// Stop after enumeration and resume from the same durable checkpoint.
	dir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.h.discoverSource(f.ctx, dir, job.ID, "takeout"); err != nil {
		t.Fatal(err)
	}
	dir.Close()
	if err = f.h.finishSource(f.ctx, job.ID, "running"); err != nil {
		t.Fatal(err)
	}
	if ran, err := f.h.runSource(f.ctx); err != nil || !ran {
		t.Fatalf("ran %t: %v", ran, err)
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Status != "complete" || job.Imported != 1 || job.Failed != 0 {
		t.Fatal(job)
	}
	a := f.list("q=coral&year=2023&month=1", 1)[0]
	if a.BlobRef != "linked/"+available.Sources[0].ID+"/"+digestOf(solid(t, 1)) {
		t.Fatal(a.BlobRef)
	}
	f.call("GET", "/assets/"+a.ID, "", 200, nil)
	write("one.png", solid(t, 2))
	f.call("GET", "/assets/"+a.ID, "", 410, nil)
	// Supplying the exact bytes again as an owned copy repairs the link.
	f.upload("other.png", solid(t, 1), 200, nil)
	f.call("GET", "/assets/"+a.ID, "", 200, nil)
}
func TestGalleryVideoClipPlaybackAndPreview(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	f := newGalleryFixture(t)
	f.call("PUT", "/folders/"+f.folder, `{"label":"Camera","settings":{"accepted_formats":["mp4","mov","webm"]}}`, 200, nil)
	path := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.CommandContext(f.ctx, "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=blue:s=48x32:d=0.5", "-c:v", "libx264", "-threads:v", "1", "-pix_fmt", "yuv420p", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a := f.upload("clip.mp4", raw, 201, nil)
	if got := f.list("media_kind=video", 1)[0]; got.ID != a.ID || got.Width != 48 || got.Height != 32 || got.MediaType != "video/mp4" {
		t.Fatal(got)
	}
	r := httptest.NewRequestWithContext(f.ctx, "GET", f.base+"/assets/"+a.ID, nil)
	r.Header.Set("Range", "bytes=0-15")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 206 || !bytes.Equal(w.Body.Bytes(), raw[:16]) {
		t.Fatalf("Range returned %d and %d bytes", w.Code, w.Body.Len())
	}
	if _, err := f.h.thumbnail(f.ctx, a); err != nil {
		t.Fatalf("first frame extraction: %v", err)
	}
	f.call("GET", "/assets/"+a.ID+"/thumbnail", "", 200, nil)
}

func TestGallerySourceCheckpointRollsBackPhoto(t *testing.T) {
	f := newGalleryFixture(t)
	root := t.TempDir()
	t.Setenv("IMAGE_TOOLS_LIBRARY_SOURCES", `{"Camera":"`+filepath.ToSlash(root)+`"}`)
	if err := os.WriteFile(filepath.Join(root, "one.png"), solid(t, 1), 0600); err != nil {
		t.Fatal(err)
	}
	var sources struct{ Sources []mediaSource }
	f.call("GET", "/sources", "", 200, &sources)
	var job libraryJob
	f.call("POST", "/sources", `{"id":"`+sources.Sources[0].ID+`","kind":"folder"}`, 202, &job)
	if _, err := f.db.Exec(`CREATE TRIGGER lose_checkpoint BEFORE UPDATE OF state ON photo_ingest_item
WHEN NEW.state='imported' BEGIN SELECT RAISE(ABORT,'interrupted before progress commit'); END;`); err != nil {
		t.Fatal(err)
	}
	_, _ = f.h.runSource(f.ctx)
	f.list("", 0)
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Imported != 0 || job.Failed+job.Pending != 1 {
		t.Fatal(job)
	}
}

func TestConfiguredFolderKeepsSettingsAcrossRestart(t *testing.T) {
	f := newGalleryFixture(t)
	root := t.TempDir()
	t.Setenv("IMAGE_TOOLS_LIBRARY_SOURCES", `{"Camera":"`+filepath.ToSlash(root)+`"}`)
	if err := os.Mkdir(filepath.Join(root, "day"), 0700); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"day/first.png", "day/other.png", "day/blocked.png"} {
		if err := os.WriteFile(filepath.Join(root, name), solid(t, uint8(i)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.call("PUT", "/folders/"+f.folder, `{"label":"Camera","settings":{"recursive":true,"include_patterns":["**/*.png"],"exclude_patterns":["**/blocked.png","**/other.???"],"accepted_formats":["png"],"default_tags":["holiday"],"preserve_hierarchy":false}}`, 200, nil)
	var list struct{ Sources []mediaSource }
	f.call("GET", "/sources", "", 200, &list)
	var job libraryJob
	f.call("POST", "/sources", `{"kind":"folder","id":"`+list.Sources[0].ID+`","keep_copy":false}`, 202, &job)
	f.call("PUT", "/folders/"+f.folder, `{"label":"Camera","settings":{"recursive":false,"accepted_formats":["jpeg"]}}`, 200, nil)
	if worked, err := f.h.runSource(f.ctx); err != nil || !worked {
		t.Fatalf("did work: %v, err=%v", worked, err)
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Imported != 1 || job.Failed != 0 || job.Skipped != 2 {
		t.Fatalf("expected one selected file: %+v", job)
	}
	a := f.list("q=holiday", 1)[0]
	if strings.Contains(a.RelativePath, "/") || !strings.HasSuffix(a.RelativePath, ".png") {
		t.Fatal("unexpected flattened name", a.RelativePath)
	}
	f.call("GET", "/assets/"+a.ID, "", 200, nil)
}

func TestPairedPhoneSeparatesDuplicatesAndUnusableFiles(t *testing.T) {
	f := newGalleryFixture(t)
	var pair struct{ Token string }
	f.call("POST", "/pair", "{}", 201, &pair)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("token", pair.Token); err != nil {
		t.Fatal(err)
	}
	photo := solid(t, 35)
	for _, file := range []struct {
		name  string
		bytes []byte
	}{
		{"bay.png", photo}, {"copy.png", photo}, {"torn.png", []byte("broken")},
	} {
		part, err := form.CreateFormFile("file", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(file.bytes); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Imported, Skipped, Failed int
		Missed                    []string
	}
	f.req("POST", "/pair/import", bytes.NewReader(body.Bytes()), form.FormDataContentType(), 200, &result)
	if result.Imported != 1 || result.Skipped != 1 || result.Failed != 1 || strings.Join(result.Missed, ",") != "torn.png" {
		t.Fatalf("wrong phone receipt: %+v", result)
	}
	f.list("", 1)
	f.req("POST", "/pair/import", bytes.NewReader(body.Bytes()), form.FormDataContentType(), 403, nil)
}

func TestConfiguredFolderReceiptDistinguishesRulesAndDuplicates(t *testing.T) {
	f := newGalleryFixture(t)
	root := t.TempDir()
	t.Setenv("IMAGE_TOOLS_LIBRARY_SOURCES", `{"Camera":"`+filepath.ToSlash(root)+`"}`)
	photo := solid(t, 8)
	for name, raw := range map[string][]byte{"bay.png": photo, "copy.png": photo, "ignore.png": photo, "missed.png": []byte("broken")} {
		if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.call("PUT", "/folders/"+f.folder, `{"label":"Camera","settings":{"exclude_patterns":["ignore.png"]}}`, 200, nil)
	var list struct{ Sources []mediaSource }
	f.call("GET", "/sources", "", 200, &list)
	var job struct {
		ID, Status                                   string
		Imported, Skipped, Failed, Pending, Excluded int
	}
	f.call("POST", "/sources", `{"kind":"folder","id":"`+list.Sources[0].ID+`"}`, 202, &job)
	if worked, err := f.h.runSource(f.ctx); err != nil || !worked {
		t.Fatalf("did work: %v, err=%v", worked, err)
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Imported != 1 || job.Skipped != 2 || job.Excluded != 1 || job.Failed != 1 || job.Pending != 0 || job.Status != "complete" {
		t.Fatalf("wrong folder receipt: %+v", job)
	}
}
