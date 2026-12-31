//go:build image_tools_browser

package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/blobstore"

	"image-tools/internal/jobs"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
)

// Run a real folder worker in a separate process. It has only this test's
// roots, can die during any write, and does not get a graceful shutdown.
func TestLibraryFolderWorker(t *testing.T) {
	root := os.Getenv("IMAGE_TOOLS_RECOVERY_FIXTURE")
	if root == "" {
		t.Skip("child of TestLibraryFolderRecovery")
	}
	if _, err := os.Stat(filepath.Join(root, "gallery.db")); err != nil {
		t.Fatal(err)
	}
	db := recoveryDatabase(t, root)
	store := filepath.Join(root, "blobs")
	h := NewHTTPHandler(NewSQLRepository(db), storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(store), store), nil, nil, nil, nil, nil)
	if work, err := h.runSource(t.Context()); err != nil || !work {
		t.Fatalf("work=%v error=%v", work, err)
	}
}

func recoveryDatabase(t *testing.T, root string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(root, "gallery.db")+"?_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func recoveryFixture(t *testing.T, root string) *galleryFixture {
	t.Helper()
	db := recoveryDatabase(t, root)
	if _, err := db.Exec(jobs.Schema() + steps.Schema() + Schema()); err != nil {
		t.Fatal(err)
	}
	return galleryAt(t, NewSQLRepository(db), db, filepath.Join(root, "blobs"))
}

func TestLibraryFolderRecovery(t *testing.T) {
	total := 256
	if os.Getenv("IMAGE_TOOLS_SCALE") == "1" {
		total = 30000
	}
	started := time.Now()
	root, source := t.TempDir(), t.TempDir()
	images, err := fixtureJPEGs()
	if err != nil {
		t.Fatal(err)
	}
	want := make(map[string]bool, total)
	for i := range total {
		raw := images[i%len(images)]
		binary.BigEndian.PutUint32(raw[6:10], uint32(i))
		name := fmt.Sprintf("photo-%06d.jpg", i)
		if i == total-1 {
			name = "Kofi at the beach.jpg"
		}
		if err = os.WriteFile(filepath.Join(source, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
		want[digestOf(raw)] = true
	}
	newest := time.Now().Add(24 * time.Hour)
	if err = os.Chtimes(filepath.Join(source, "Kofi at the beach.jpg"), newest, newest); err != nil {
		t.Fatal(err)
	}
	roots, _ := json.Marshal(map[string]string{"Camera": source})
	t.Setenv("IMAGE_TOOLS_LIBRARY_SOURCES", string(roots))
	f := recoveryFixture(t, root)
	var sources struct{ Sources []mediaSource }
	f.call("GET", "/sources", "", 200, &sources)
	var job libraryJob
	f.call("POST", "/sources", `{"id":"`+sources.Sources[0].ID+`","kind":"folder","keep_copy":true}`, 202, &job)
	t.Logf("Queued %d distinct on-disk JPEG files in %s", len(want), time.Since(started))
	// Bound both workers to the test budget. A hard test timeout skips
	// deferred cleanup and otherwise leaves a writer importing the fixture.
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline.Add(-min(45*time.Second, time.Until(deadline)/8)))
		defer cancel()
	}
	worker := func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLibraryFolderWorker$")
		cmd.Env = append(os.Environ(), "IMAGE_TOOLS_RECOVERY_FIXTURE="+root)
		cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
		return cmd
	}
	cmd := worker()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
		close(done)
	}()
	defer func() {
		_ = cmd.Process.Kill()
		<-done // A failed assertion must not race the writer against t.TempDir cleanup.
	}()
	var hit Asset
	for {
		select {
		case err = <-done:
			t.Fatalf("worker exited before interruption: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
		var n int
		if err = f.db.QueryRow("SELECT COUNT(*) FROM photo_ingest_item WHERE run_id=? AND state='imported'", job.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 && hit.ID == "" {
			hit = f.list("q=Kofi+at+the+beach", 1)[0]
			original := f.call("GET", "/assets/"+hit.ID, "", 200, nil)
			if !want[digestOf(original.Body.Bytes())] {
				t.Fatal("search returned an unrelated photo")
			}
			t.Logf("Search and original read succeeded at %d/%d, %s elapsed", n, total, time.Since(started))
		}
		if n >= total/2 {
			break
		}
	}
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err == nil {
		t.Fatal("worker did not die")
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Status != "running" || job.Pending == 0 || job.Imported < total/2 || job.Imported+job.Pending != total {
		t.Fatalf("bad interrupted state: %+v", job)
	}
	var count int
	if err = f.db.QueryRow("SELECT COUNT(*) FROM photo_asset").Scan(&count); err != nil || count != job.Imported {
		t.Fatalf("committed=%d progress=%d err=%v", count, job.Imported, err)
	}
	t.Logf("Killed worker. Progress and committed photos agree at %d/%d, %s elapsed", count, total, time.Since(started))
	if err = worker().Run(); err != nil {
		t.Fatal(err)
	}
	f.call("GET", "/sources/"+job.ID, "", 200, &job)
	if job.Status != "complete" || job.Imported != total || job.Skipped+job.Failed+job.Pending != 0 {
		t.Fatalf("resume failed: %+v", job)
	}
	t.Logf("Second process resumed without another submission. %d imported, zero failures, skips or pending, %s elapsed", job.Imported, time.Since(started))
	var subject Subject
	f.call("POST", "/subjects", `{"kind":"person","label":"Kofi"}`, 201, &subject)
	f.call("PUT", "/assets/"+hit.ID+"/subjects/"+subject.ID, "", 204, nil)
	var album Album
	f.call("POST", "/albums", `{"label":"Holiday"}`, 201, &album)
	f.call("POST", "/albums/"+album.ID+"/assets", `{"asset_ids":["`+hit.ID+`"]}`, 200, nil)
	f.seedEditHistory(hit, solid(t, 2))
	archive := f.call("GET", "/backup", "", 200, nil)
	t.Logf("Saved %d bytes in a portable backup, %s elapsed", archive.Body.Len(), time.Since(started))
	fresh := recoveryFixture(t, t.TempDir())
	var restored restoreCount
	fresh.req("POST", "/restore", bytes.NewReader(archive.Body.Bytes()), "application/zip", 200, &restored)
	if restored.Assets != total || restored.Albums != 1 || restored.Subjects != 1 || restored.Steps != 2 {
		t.Fatalf("restore counts: %+v", restored)
	}
	got := fresh.list("album_id="+album.ID+"&subject_id="+subject.ID+"&q=Kofi+at+the+beach", 1)[0]
	if got.ID != hit.ID || got.ResultRef == "" {
		t.Fatalf("lost selected edit: %+v", got)
	}
	var people struct{ Subjects []Subject }
	fresh.call("GET", "/subjects", "", 200, &people)
	if len(people.Subjects) != 1 || people.Subjects[0].Label != "Kofi" {
		t.Fatal("lost person", people)
	}
	rows, err := fresh.db.Query("SELECT sha256,blob_ref FROM photo_asset")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var sha, key string
		if err = rows.Scan(&sha, &key); err != nil {
			t.Fatal(err)
		}
		file, _, err := fresh.h.blobs.Get(fresh.ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(file)
		file.Close()
		if err != nil || !want[sha] || sha != digestOf(raw) {
			t.Fatalf("unexpected original %s: %v", sha, err)
		}
		delete(want, sha)
	}
	if err = rows.Err(); err != nil || len(want) > 0 {
		t.Fatalf("missing %d originals: %v", len(want), err)
	}
	t.Logf("Fresh catalog verified %d original hashes, one album membership, one name, two revisions and the selected edit, %s elapsed", total, time.Since(started))
}

// Storage Manager uses this generated frame to distinguish interrupted scale
// catalogs from model qualification runs with the same top-level test name.
func TestSyntheticCatalogRetentionFrame(t *testing.T) {
	images, err := fixtureJPEGs()
	if err != nil {
		t.Fatal(err)
	}
	const ordinal = 29613
	raw := images[ordinal%len(images)]
	binary.BigEndian.PutUint32(raw[6:10], ordinal)
	if len(raw) != 1146 || digestOf(raw) != "000253b3a51fab5c3271e272357ce936335cc278d192109df5ad4308de3a7af8" {
		t.Fatalf("unexpected synthetic frame %s (%d bytes)", digestOf(raw), len(raw))
	}
}
