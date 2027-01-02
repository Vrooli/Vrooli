//go:build image_tools_browser

package library

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/blobstore"
	"image-tools/internal/access"
	"image-tools/internal/storage"
)

func TestInterruptedRestore(t *testing.T) {
	const stopped = 27
	if root := os.Getenv("IMAGE_TOOLS_RESTORE_FIXTURE"); root != "" {
		if _, err := os.Stat(filepath.Join(root, "gallery.db")); err != nil {
			t.Fatal(err)
		}
		db := recoveryDatabase(t, root)
		store := filepath.Join(root, "blobs")
		h := NewHTTPHandler(NewSQLRepository(db), storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(store), store), nil, nil, nil, nil, nil)
		owner := os.Getenv("IMAGE_TOOLS_RESTORE_OWNER")
		writes := 0
		h.blobs.BeforeWrite = func(context.Context, string) error {
			writes++
			if writes == 2 {
				// Abandon SQLite, the spool and all deferred cleanup.
				os.Exit(stopped)
			}
			return nil
		}
		_, err := h.restoreBackup(access.WithOwner(t.Context(), owner), owner, os.Getenv("IMAGE_TOOLS_RESTORE_LIB"), os.Stdin)
		t.Fatalf("worker missed interruption: %v", err)
	}
	source := newGalleryFixture(t)
	var assets []Asset
	for i, name := range []string{"one.png", "two.png", "three.png"} {
		assets = append(assets, source.upload(name, solid(t, byte(i+1)), 201, nil))
	}
	archive := source.call("GET", "/backup", "", 200, nil).Body.Bytes()
	root := t.TempDir()
	dest := recoveryFixture(t, root)
	if err := dest.db.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInterruptedRestore$")
	cmd.Env = append(os.Environ(), "IMAGE_TOOLS_RESTORE_FIXTURE="+root, "IMAGE_TOOLS_RESTORE_OWNER="+dest.owner, "IMAGE_TOOLS_RESTORE_LIB="+dest.library, "TMPDIR="+root)
	cmd.Stdin = bytes.NewReader(archive)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != stopped {
		t.Fatalf("restore exited with %v: %s", err, out)
	}

	dest.db = recoveryDatabase(t, root)
	dest.repo = NewSQLRepository(dest.db)
	dest.h.repository = dest.repo
	check := func(wantPending, wantFiles int) {
		t.Helper()
		var pending int
		if err := dest.db.QueryRow("SELECT COUNT(*) FROM photo_erasure").Scan(&pending); err != nil || pending != wantPending {
			t.Fatalf("pending %d, want %d: %v", pending, wantPending, err)
		}
		count := 0
		for _, a := range assets {
			f, _, err := dest.h.blobs.Get(dest.ctx, a.BlobRef)
			if err == nil {
				f.Close()
				count++
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
		if count != wantFiles {
			t.Fatalf("kept %d originals, want %d", count, wantFiles)
		}
	}
	dest.list("", 0)
	check(3, 1)
	for range 2 {
		if err := dest.h.retryErasure(dest.ctx); err != nil {
			t.Fatal(err)
		}
		check(0, 0)
	}
	dest.req("POST", "/restore", bytes.NewReader(archive), "application/zip", 200, nil)
	dest.list("", 3)
	check(0, 3)
	if spools, err := filepath.Glob(filepath.Join(root, "image-tools-restore-*")); err != nil || len(spools) != 0 {
		t.Fatalf("unpublished archive left on disk: %v %v", spools, err)
	}
}
