package blobstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestFilesystemBlobStoreRoundTrip(t *testing.T) {
	store := NewFilesystemBlobStore(t.TempDir())
	ctx := context.Background()
	if err := store.Put(ctx, "notes/a.txt", strings.NewReader("hello"), "text/plain"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	rc, mime, err := store.Get(ctx, "notes/a.txt")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(data) != "hello" || mime != "text/plain" {
		t.Fatalf("got data=%q mime=%q", data, mime)
	}
	if err := store.Delete(ctx, "notes/a.txt"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, _, err := store.Get(ctx, "notes/a.txt"); err == nil {
		t.Fatal("expected missing blob after delete")
	}
}

func TestFilesystemBlobStoreRejectsEscapingKeys(t *testing.T) {
	store := NewFilesystemBlobStore(t.TempDir())
	for _, key := range []string{"", "../x", "/absolute", "a/../../x"} {
		if err := store.Put(context.Background(), key, strings.NewReader("x"), "text/plain"); err == nil {
			t.Fatalf("expected key %q to fail", key)
		}
	}
}

func TestFilesystemBlobStoreRejectsInvalidInputs(t *testing.T) {
	t.Run("empty root", func(t *testing.T) {
		store := NewFilesystemBlobStore("")
		if err := store.Put(context.Background(), "notes/a.txt", strings.NewReader("x"), "text/plain"); err == nil {
			t.Fatal("expected empty root error")
		}
	})

	t.Run("nil reader", func(t *testing.T) {
		store := NewFilesystemBlobStore(t.TempDir())
		if err := store.Put(context.Background(), "notes/a.txt", nil, "text/plain"); err == nil {
			t.Fatal("expected nil reader error")
		}
	})

	t.Run("canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		store := NewFilesystemBlobStore(t.TempDir())
		if err := store.Put(ctx, "notes/a.txt", strings.NewReader("x"), "text/plain"); !errors.Is(err, context.Canceled) {
			t.Fatalf("Put error = %v, want context.Canceled", err)
		}
		if _, _, err := store.Get(ctx, "notes/a.txt"); !errors.Is(err, context.Canceled) {
			t.Fatalf("Get error = %v, want context.Canceled", err)
		}
		if err := store.Delete(ctx, "notes/a.txt"); !errors.Is(err, context.Canceled) {
			t.Fatalf("Delete error = %v, want context.Canceled", err)
		}
	})
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, fmt.Errorf("read failed")
}

func TestFilesystemBlobStorePutFailures(t *testing.T) {
	t.Run("parent path is file", func(t *testing.T) {
		root := t.TempDir()
		blocker := filepath.Join(root, "notes")
		if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		store := NewFilesystemBlobStore(root)
		if err := store.Put(context.Background(), "notes/a.txt", strings.NewReader("x"), "text/plain"); err == nil {
			t.Fatal("expected parent directory error")
		}
	})

	t.Run("reader fails", func(t *testing.T) {
		store := NewFilesystemBlobStore(t.TempDir())
		if err := store.Put(context.Background(), "notes/a.txt", failingReader{}, "text/plain"); err == nil {
			t.Fatal("expected reader error")
		}
	})

	t.Run("destination is directory", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "notes", "a.txt"), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		store := NewFilesystemBlobStore(root)
		if err := store.Put(context.Background(), "notes/a.txt", strings.NewReader("x"), "text/plain"); err == nil {
			t.Fatal("expected commit error")
		}
	})
}

func TestFilesystemBlobStoreMetadataProviderLossRetainsPreviousBlobAndRecovers(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	key := "operator/draft.bin"
	initial := NewFilesystemBlobStore(root)
	if err := initial.Put(ctx, key, strings.NewReader("saved draft"), "application/octet-stream"); err != nil {
		t.Fatalf("seed saved draft: %v", err)
	}

	failure := errors.New("metadata provider unavailable")
	failOnce := true
	store := &filesystemBlobStore{root: root, renameFile: func(source, destination string) error {
		if strings.HasSuffix(destination, ".meta") && failOnce {
			failOnce = false
			return failure
		}
		return os.Rename(source, destination)
	}}
	if err := store.Put(ctx, key, strings.NewReader("replacement draft"), "text/plain"); !errors.Is(err, failure) {
		t.Fatalf("injected metadata failure = %v, want provider error", err)
	}
	read := func(store BlobStore) (string, string) {
		t.Helper()
		rc, mime, err := store.Get(ctx, key)
		if err != nil {
			t.Fatalf("read retained draft: %v", err)
		}
		defer rc.Close()
		data, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("read draft bytes: %v", err)
		}
		return string(data), mime
	}
	if data, mime := read(store); data != "saved draft" || mime != "application/octet-stream" {
		t.Fatalf("failed replacement changed saved work: data=%q mime=%q", data, mime)
	}

	// Recover the same filesystem provider and retry the write. The previous
	// bytes remain readable until this successful replacement commits.
	if err := initial.Put(ctx, key, strings.NewReader("replacement draft"), "text/plain"); err != nil {
		t.Fatalf("retry after provider recovery: %v", err)
	}
	if data, mime := read(initial); data != "replacement draft" || mime != "text/plain" {
		t.Fatalf("recovered write mismatch: data=%q mime=%q", data, mime)
	}
}

func TestFilesystemBlobStoreBlobCommitFailureRestoresPreviousMetadata(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	key := "operator/draft.bin"
	initial := NewFilesystemBlobStore(root)
	if err := initial.Put(ctx, key, strings.NewReader("saved draft"), "application/octet-stream"); err != nil {
		t.Fatalf("seed saved draft: %v", err)
	}
	failure := errors.New("blob provider unavailable")
	faulty := &filesystemBlobStore{root: root, renameFile: func(source, destination string) error {
		if destination == filepath.Join(root, filepath.FromSlash(key)) {
			return failure
		}
		return os.Rename(source, destination)
	}}
	if err := faulty.Put(ctx, key, strings.NewReader("replacement draft"), "text/plain"); !errors.Is(err, failure) {
		t.Fatalf("injected blob failure = %v, want provider error", err)
	}
	rc, mime, err := initial.Get(ctx, key)
	if err != nil {
		t.Fatalf("read retained draft: %v", err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "saved draft" || mime != "application/octet-stream" {
		t.Fatalf("blob commit failure changed saved state: data=%q mime=%q", data, mime)
	}
}

func TestFilesystemBlobStoreGetWithoutMetadata(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes", "a.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	store := NewFilesystemBlobStore(root)
	rc, mime, err := store.Get(context.Background(), "notes/a.txt")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(data) != "hello" || mime != "" {
		t.Fatalf("got data=%q mime=%q", data, mime)
	}
}

func TestFilesystemBlobStoreDeleteMissingIsOK(t *testing.T) {
	store := NewFilesystemBlobStore(t.TempDir())
	if err := store.Delete(context.Background(), "missing"); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
}

func TestFilesystemBlobStoreDeleteFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes", "a.txt")
	if err := os.MkdirAll(filepath.Join(path, "child"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	store := NewFilesystemBlobStore(root)
	if err := store.Delete(context.Background(), "notes/a.txt"); err == nil {
		t.Fatal("expected delete error for non-empty directory")
	}
}

func TestFilesystemBlobStoreConcurrentPut(t *testing.T) {
	store := NewFilesystemBlobStore(t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Put(context.Background(), "same-key", strings.NewReader("value"), "text/plain"); err != nil {
				t.Errorf("Put: %v", err)
			}
		}()
	}
	wg.Wait()
	rc, _, err := store.Get(context.Background(), "same-key")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer rc.Close()
	data, _ := io.ReadAll(rc)
	if string(data) != "value" {
		t.Fatalf("data = %q", data)
	}
}

// The data and MIME sidecar must be synced before either rename. A failed
// write barrier must leave the previous, complete pair readable.
func TestFilesystemBlobDurability(t *testing.T) {
	for _, failAt := range []int{0, 1, 2} {
		root := t.TempDir()
		s := &filesystemBlobStore{root: root}
		ctx := context.Background()
		if err := s.Put(ctx, "a", strings.NewReader("old"), "text/plain"); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("disk could not flush")
		var calls int
		s.syncFile = func(file *os.File) error {
			calls++
			if calls == failAt {
				return failure
			}
			return file.Sync()
		}
		s.renameFile = func(from, to string) error {
			if calls < 2 {
				t.Fatal("published before syncing both files")
			}
			return os.Rename(from, to)
		}
		err := s.Put(ctx, "a", strings.NewReader("new"), "text/csv")
		if failAt != 0 && !errors.Is(err, failure) {
			t.Fatalf("sync %d: %v", failAt, err)
		}
		if failAt == 0 && (err != nil || calls < 2) {
			t.Fatalf("sync calls %d: %v", calls, err)
		}
		r, mime, err := s.Get(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if failAt != 0 && (string(body) != "old" || mime != "text/plain") {
			t.Fatal("failed sync lost old pair")
		}
	}
}

func TestRegenerableCacheKeepsAtomicPublicationWithoutBarriers(t *testing.T) {
	cache := NewFilesystemCacheBlobStore(t.TempDir()).(*filesystemBlobStore)
	cache.syncFile = func(*os.File) error { t.Fatal("regenerable data attempted a disk barrier"); return nil }
	ctx := t.Context()
	if err := cache.Put(ctx, "test/a", strings.NewReader("original"), "image/jpeg"); err != nil {
		t.Fatal(err)
	}
	cache.renameFile = func(string, string) error { return errors.New("interrupted") }
	if err := cache.Put(ctx, "test/a", strings.NewReader("broken"), "image/png"); err == nil {
		t.Fatal("interrupted replacement succeeded")
	}
	src, mime, err := cache.Get(ctx, "test/a")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	raw, err := io.ReadAll(src)
	if err != nil || string(raw) != "original" || mime != "image/jpeg" {
		t.Fatal(string(raw), mime, err)
	}
}

func TestOriginalPersistsNewShardDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file handles cannot sync directories")
	}
	s := NewFilesystemBlobStore(t.TempDir()).(*filesystemBlobStore)
	synced := map[string]bool{}
	s.syncFile = func(f *os.File) error {
		if info, err := f.Stat(); err == nil && info.IsDir() {
			synced[f.Name()] = true
		}
		return f.Sync()
	}
	if err := s.Put(t.Context(), "library/13/content", strings.NewReader("bytes"), "image/jpeg"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", "library", "library/13"} {
		if !synced[filepath.Join(s.root, dir)] {
			t.Fatalf("missing parent barrier for %q", dir)
		}
	}
}
