package intake

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brand-manager/internal/assets"
	"brand-manager/internal/modules/schema"
	"brand-manager/internal/workspace"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/storage/storagetest"
)

func putFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
}
func fixture(t *testing.T) maintenance {
	t.Helper()
	storagetest.IsolateStorage(t)
	t.Setenv("ASSETS_PATH", "")
	m, err := current()
	require.NoError(t, err)
	putFile(t, filepath.Join(m.root, "studies.json"), "{}")
	putFile(t, filepath.Join(m.root, "brands/sample/brand.json"), `{"id":"sample","name":"A","ver":1}`)
	putFile(t, filepath.Join(m.root, "brands/sample/versions/1/brand.json"), `{"ver":1}`)
	putFile(t, filepath.Join(m.root, "assets/sample/file.png"), "image")
	db, err := sql.Open("sqlite", filepath.Join(m.root, "index.db"))
	require.NoError(t, err)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, schema.Library()...))
	_, err = db.Exec("INSERT INTO assets VALUES (?,?,?,?,?,?,?)", "file", "sample", "file.png", "image/png", filepath.Join(m.root, "assets/sample/file.png"), 5, "2026-12-31T00:00:00Z")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return m
}

func TestVerifiedRelocationSwitchesOnlyOnStartup(t *testing.T) {
	m := fixture(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "new-library")
	_, err := m.queue(t.Context(), "move", dir, "")
	require.Error(t, err)
	_, err = m.queue(t.Context(), "move", filepath.Join(m.root, "inside"), "")
	require.Error(t, err)
	_, err = m.queue(t.Context(), "move", target, "")
	require.NoError(t, err)
	root, err := workspace.Root()
	require.NoError(t, err)
	require.Equal(t, m.root, root)
	putFile(t, filepath.Join(root, "settings.json"), `{"theme":"dark"}`)
	require.NoError(t, ApplyPending())
	require.NoError(t, ApplyPending())
	root, err = workspace.Root()
	require.NoError(t, err)
	require.Equal(t, target, root)
	verifyAssetPaths(t, root)
	verifyAssetPaths(t, m.root)
	for _, path := range []string{root, m.root} {
		require.FileExists(t, filepath.Join(path, "index.db"))
		require.FileExists(t, filepath.Join(path, "brands/sample/versions/1/brand.json"))
		data, err := os.ReadFile(filepath.Join(path, "settings.json"))
		require.NoError(t, err)
		require.JSONEq(t, `{"theme":"dark"}`, string(data))
	}
}

func TestNightlyRetentionAndBin(t *testing.T) {
	m := fixture(t)
	now := time.Now().In(time.UTC).AddDate(0, 0, -1)
	today := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return today }
	old := today.AddDate(0, 0, -91)
	for _, kind := range []string{"nightly", "manual"} {
		file := filepath.Join(m.folder(), kind+"-20250101T010101.000000000Z.zip")
		putFile(t, file, "old")
		require.NoError(t, os.Chtimes(file, old, old))
	}
	draft := filepath.Join(m.root, "brands/draft/brand.json")
	putFile(t, draft, `{"id":"draft","name":"D","ver":0,"archived":true,"archivedAt":"`+old.Format(time.RFC3339)+`"}`)
	approved := filepath.Join(m.root, "brands/sample/brand.json")
	putFile(t, approved, `{"id":"sample","name":"A","ver":1,"archived":true,"archivedAt":"`+old.Format(time.RFC3339)+`"}`)
	p := retention{Enabled: true, Days: "30", Bin: "90"}
	saved, err := m.nightly(retention{})
	require.NoError(t, err)
	require.False(t, saved)
	require.FileExists(t, draft)
	m.now = func() time.Time { return today.Add(-time.Hour) }
	saved, err = m.nightly(p)
	require.NoError(t, err)
	require.False(t, saved)
	require.FileExists(t, draft)
	m.now = func() time.Time { return today }
	saved, err = m.nightly(p)
	require.NoError(t, err)
	require.True(t, saved)
	saved, err = m.nightly(p)
	require.NoError(t, err)
	require.False(t, saved)
	require.NoFileExists(t, draft)
	require.FileExists(t, approved)
	copies, err := m.list()
	require.NoError(t, err)
	require.Len(t, copies, 2)
	require.Contains(t, copies[0].Name, "nightly-")
	require.Contains(t, copies[1].Name, "manual-")
}

func TestRestoreChecksArchiveAndPreservesLaterEdits(t *testing.T) {
	m := fixture(t)
	require.NoError(t, m.backup("manual"))
	copies, err := m.list()
	require.NoError(t, err)
	require.Len(t, copies, 1)
	archive := filepath.Join(m.folder(), copies[0].Name)
	putFile(t, filepath.Join(m.root, "assets/sample/file.png"), "newer")
	putFile(t, filepath.Join(m.root, "drawing/2026-12/00000001.json"), "charge")
	p, err := m.queue(t.Context(), "restore", "", archive)
	require.NoError(t, err)
	require.NoError(t, ApplyPending())
	now, err := workspace.Root()
	require.NoError(t, err)
	require.Equal(t, p.Destination, now)
	verifyAssetPaths(t, now)
	verifyAssetPaths(t, m.root)
	require.FileExists(t, filepath.Join(now, "drawing/2026-12/00000001.json"))
	for location, want := range map[string]string{m.root: "newer", now: "image"} {
		data, err := os.ReadFile(filepath.Join(location, "assets/sample/file.png"))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
}

func TestRejectAlteredStagingAndUnsafeZIP(t *testing.T) {
	m := fixture(t)
	file, err := m.build(t.TempDir())
	require.NoError(t, err)
	p, err := m.queue(t.Context(), "restore", "", file)
	require.NoError(t, err)
	putFile(t, filepath.Join(m.staging(p), "assets/sample/file.png"), "changed")
	require.Error(t, ApplyPending())
	root, err := workspace.Root()
	require.NoError(t, err)
	require.Equal(t, m.root, root)
	unsafe := filepath.Join(t.TempDir(), "unsafe.zip")
	f, err := os.Create(unsafe)
	require.NoError(t, err)
	z := zip.NewWriter(f)
	_, err = z.Create("../outside")
	require.NoError(t, err)
	require.NoError(t, z.Close())
	require.NoError(t, f.Close())
	require.Error(t, extract(unsafe, filepath.Join(t.TempDir(), "extract")))
}

func TestStorageHTTP(t *testing.T) {
	fixture(t)
	mux := http.NewServeMux()
	Register(mux)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/intake/"+path, strings.NewReader(body)))
		return w
	}
	require.Equal(t, 400, call("POST", "storage", `{"kind":"move"}`).Code)
	response := call("GET", "library.zip", "")
	require.Equal(t, 200, response.Code)
	r := httptest.NewRequest("POST", "/api/v1/intake/storage", bytes.NewReader(response.Body.Bytes()))
	r.Header.Set("Content-Type", "application/zip")
	r.Header.Set("X-Confirm-Restore", "true")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	require.Equal(t, 200, w.Code, w.Body.String())
	var plan change
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &plan))
	require.Equal(t, "restore", plan.Kind)
	require.Equal(t, 200, call("DELETE", "storage", "").Code)
	require.NoError(t, ApplyPending())
}

// Rehearse with an explicitly provided library, keeping all writes inside
// test storage. SQLite is copied using its online snapshot operation.
func TestPortableLibraryRehearsal(t *testing.T) {
	source := os.Getenv("BRAND_MANAGER_LIBRARY_REHEARSAL")
	if source == "" {
		t.Skip("provide an existing library for the optional full rehearsal")
	}
	storagetest.IsolateStorage(t)
	t.Setenv("ASSETS_PATH", "")
	m, err := current()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(m.root, 0700))
	for _, dir := range []string{"brands", "studies", "assets"} {
		require.NoError(t, os.CopyFS(filepath.Join(m.root, dir), os.DirFS(filepath.Join(source, dir))))
	}
	for _, file := range []string{"studies.json", "settings.json"} {
		data, err := os.ReadFile(filepath.Join(source, file))
		if os.IsNotExist(err) && file == "settings.json" {
			continue
		}
		require.NoError(t, err)
		putFile(t, filepath.Join(m.root, file), string(data))
	}
	// Temporary files from interrupted writes are outside the library.
	require.NoError(t, filepath.WalkDir(m.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(entry.Name(), ".saving-") && entry.Type().IsRegular() {
			return os.Remove(path)
		}
		return nil
	}))
	require.NoError(t, workspace.SnapshotIndex(source, filepath.Join(m.root, "index.db")))
	require.NoError(t, m.backup("manual"))
	copies, err := m.list()
	require.NoError(t, err)
	require.Len(t, copies, 1)
	_, err = m.queue(t.Context(), "restore", "", filepath.Join(m.folder(), copies[0].Name))
	require.NoError(t, err)
	require.NoError(t, ApplyPending())
	result, err := workspace.Root()
	require.NoError(t, err)
	require.NotEqual(t, m.root, result)
	require.NoError(t, workspace.ValidateSnapshot(result))
	verifyAssetPaths(t, result)
	for _, dir := range []string{"brands", "studies", "assets"} {
		expected, err := storage.TreeDigest(context.Background(), filepath.Join(m.root, dir))
		require.NoError(t, err)
		actual, err := storage.TreeDigest(context.Background(), filepath.Join(result, dir))
		require.NoError(t, err)
		require.Equal(t, expected, actual, dir)
	}
	t.Logf("Verified portable archive and three restored folder digests, ZIP bytes: %d", copies[0].Bytes)
}

func TestScheduledFailureKeepsArchiveAndDraft(t *testing.T) {
	m := fixture(t)
	m.now = func() time.Time { return time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC) }
	old := filepath.Join(m.folder(), "nightly-20250101T010101.000000000Z.zip")
	putFile(t, old, "archived")
	at := m.now().AddDate(0, 0, -365)
	require.NoError(t, os.Chtimes(old, at, at))
	draft := filepath.Join(m.root, "brands/draft/brand.json")
	putFile(t, draft, `{"id":"draft","name":"D","ver":0,"archived":true,"archivedAt":"2025-01-01T00:00:00Z"}`)
	require.NoError(t, os.Remove(filepath.Join(m.root, "brands/sample/versions/1/brand.json")))
	saved, err := m.nightly(retention{Enabled: true, Days: "7", Bin: "30"})
	require.Error(t, err)
	require.False(t, saved)
	require.FileExists(t, old)
	require.FileExists(t, draft)
}

func verifyAssetPaths(t *testing.T, root string) {
	t.Helper()
	dsn, err := storage.SQLiteReadOnlyDSNAt(filepath.Join(root, "index.db"))
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	defer db.Close()
	base := filepath.Join(root, "assets")
	blobs := assets.NewFSBlobStore(base)
	rows, err := db.Query("SELECT brand_id,filename,file_path FROM assets")
	require.NoError(t, err)
	defer rows.Close()
	n := 0
	for rows.Next() {
		var brand, name, path string
		require.NoError(t, rows.Scan(&brand, &name, &path))
		require.Equal(t, filepath.Join(base, brand, name), path)
		data, err := blobs.Get(path)
		require.NoError(t, err)
		require.NotEmpty(t, data)
		n++
	}
	require.NoError(t, rows.Err())
	require.Positive(t, n)
	t.Logf("Read %d indexed assets through the destination blob store", n)
}

func TestMissingAssetKeepsOriginalPlacement(t *testing.T) {
	m := fixture(t)
	target := filepath.Join(t.TempDir(), "new")
	_, err := m.queue(t.Context(), "move", target, "")
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(m.root, "assets/sample/file.png")))
	require.ErrorContains(t, ApplyPending(), "locate asset")
	root, err := workspace.Root()
	require.NoError(t, err)
	require.Equal(t, m.root, root)
}

func TestOfflineRecoveryRebasesTheConfiguredAssetVolume(t *testing.T) {
	m := fixture(t)
	dir := t.TempDir()
	t.Setenv("ASSETS_PATH", filepath.Join(dir, "assets"))
	require.NoError(t, os.CopyFS(filepath.Join(dir, "assets"), os.DirFS(filepath.Join(m.root, "assets"))))
	dsn, err := storage.SQLiteSnapshotDSNAt(filepath.Join(m.root, "index.db"))
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec("INSERT INTO brands(id,name,version,created_at,updated_at) VALUES ('sample','A',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')")
	require.NoError(t, err)
	putFile(t, filepath.Join(m.root, "brands/sample/brand.json"), `{"id":"sample","legacyId":"sample","name":"A","ver":1}`)
	require.NoError(t, workspace.Register(http.NewServeMux(), db))
	var path string
	require.NoError(t, db.QueryRow("SELECT file_path FROM assets WHERE id='file'").Scan(&path))
	data, err := assets.NewFSBlobStore(filepath.Join(dir, "assets")).Get(path)
	require.NoError(t, err)
	require.Equal(t, "image", string(data))
}
