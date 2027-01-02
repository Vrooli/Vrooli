package intake

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"brand-manager/internal/workspace"
	"github.com/stretchr/testify/require"
)

func serveStorage(t *testing.T, request *http.Request, status int) map[string]any {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	require.Equal(t, status, response.Code, response.Body.String())
	var data map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &data))
	if status >= 400 {
		require.NotEmpty(t, data["message"])
		require.Equal(t, data["error"], data["message"])
		require.NotEmpty(t, data["code"])
	}
	return data
}

const storageURL = "/api/v1/intake/storage"
const backupsURL = "/api/v1/intake/backups"

func TestMoveRequiresACompleteConfirmedDocument(t *testing.T) {
	m := fixture(t)
	dest := filepath.Join(t.TempDir(), "new")
	body := fmt.Sprintf(`{"kind":"move","destination":%q,"confirmed":true}`, dest)
	for _, tt := range []struct {
		name   string
		body   io.Reader
		status int
		code   string
	}{
		{"second object", strings.NewReader(body + "{}"), 400, "invalid_document"},
		{"oversized suffix", strings.NewReader(body + strings.Repeat(" ", 8192)), 413, "payload_too_large"},
		{"partial read", io.MultiReader(strings.NewReader(body), iotest.ErrReader(io.ErrUnexpectedEOF)), 400, "invalid_document"},
		{"unconfirmed", strings.NewReader(`{"kind":"move"}`), 400, "confirmation_required"},
		{"conflicting instructions", strings.NewReader(`{"kind":"move","destination":"/data","backup":"a","confirmed":true}`), 400, "invalid_destination"},
		{"invalid kind", strings.NewReader(`{"kind":"copy","confirmed":true}`), 400, "invalid_operation"},
		{"unknown saved backup", strings.NewReader(`{"kind":"restore","backup":"manual-20260101T010101.000000000Z.zip","confirmed":true}`), 404, "backup_not_found"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := serveStorage(t, httptest.NewRequest("POST", storageURL, tt.body), tt.status)
			require.Equal(t, tt.code, data["code"])
			require.NoFileExists(t, m.requestFile())
			require.NoDirExists(t, dest)
		})
	}
}

func TestInterruptedUploadsAreClassifiedAndCleanedUp(t *testing.T) {
	m := fixture(t)
	for _, tt := range []struct {
		name   string
		size   int64
		status int
		code   string
	}{
		{"too large", uploadLimit + 1, 413, "payload_too_large"},
		{"interrupted", 100, 400, "upload_interrupted"},
		{"invalid ZIP", 3, 422, "invalid_archive"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", storageURL, strings.NewReader("bad"))
			r.ContentLength = tt.size
			r.Header.Set("Content-Type", "application/zip; charset=binary")
			r.Header.Set("X-Confirm-Restore", "true")
			response := serveStorage(t, r, tt.status)
			require.Equal(t, tt.code, response["code"])
			require.NotContains(t, response["message"], m.root)
			entries, err := os.ReadDir(m.control())
			if !errors.Is(err, os.ErrNotExist) {
				require.NoError(t, err)
			}
			require.Empty(t, entries)
		})
	}
}

func TestStaleCancellationProtectsReplacement(t *testing.T) {
	m := fixture(t)
	dir := t.TempDir()
	first, err := m.queue(t.Context(), "move", filepath.Join(dir, "first"), "")
	require.NoError(t, err)
	cancel := func(id string, status int) map[string]any {
		r := httptest.NewRequest("DELETE", storageURL, nil)
		r.Header.Set("If-Match", fmt.Sprintf("%q", id))
		return serveStorage(t, r, status)
	}
	require.Equal(t, true, cancel(first.ID, 200)["cancelled"])
	second, err := m.queue(t.Context(), "move", filepath.Join(dir, "second"), "")
	require.NoError(t, err)
	require.Equal(t, "change_conflict", cancel(first.ID, 412)["code"])
	body := strings.NewReader(`{"kind":"move","destination":"/library","confirmed":true}`)
	require.Equal(t, "change_pending", serveStorage(t, httptest.NewRequest("POST", storageURL, body), 409)["code"])
	pending, err := m.pending()
	require.NoError(t, err)
	require.Equal(t, second, pending)
}

func TestMalformedPendingRecordKeepsRecoveryCopiesVisible(t *testing.T) {
	m := fixture(t)
	require.NoError(t, m.backup("manual"))
	putFile(t, m.requestFile(), `{"id":"eb4685bc-f46d-4b23-a5c4-dc430ae1ff99","kind":"restore"}`)
	require.ErrorIs(t, ApplyPending(), errInvalidPlan)
	status := serveStorage(t, httptest.NewRequest("GET", backupsURL, nil), 200)
	require.Len(t, status["copies"], 1)
	require.NotEmpty(t, status["pendingError"])
	require.Nil(t, status["pending"])
	require.Equal(t, "pending_unreadable", serveStorage(t, httptest.NewRequest("DELETE", storageURL, nil), 500)["code"])
	require.FileExists(t, m.requestFile())
}

func TestBackupVerificationPrecedesRetention(t *testing.T) {
	for _, tt := range []struct {
		name   string
		damage func(*testing.T, maintenance)
	}{
		{"missing indexed image", func(t *testing.T, m maintenance) {
			require.NoError(t, os.Remove(filepath.Join(m.root, "assets/sample/file.png")))
		}},
		{"malformed preferences", func(t *testing.T, m maintenance) {
			putFile(t, filepath.Join(m.root, "settings.json"), `{"families":[]}`)
		}},
		{"nonportable filename", func(t *testing.T, m maintenance) { putFile(t, filepath.Join(m.root, "assets/sample/a:b"), "x") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := fixture(t)
			m.now = func() time.Time { return time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC) }
			draft := filepath.Join(m.root, "brands/draft/brand.json")
			putFile(t, draft, `{"id":"draft","name":"D","archived":true,"ver":0,"archivedAt":"2024-01-01T04:00:00Z"}`)
			tt.damage(t, m)
			saved, err := m.nightly(retention{Enabled: true, Bin: "30"})
			require.Error(t, err)
			require.False(t, saved)
			require.FileExists(t, draft)
			files, err := os.ReadDir(m.folder())
			require.NoError(t, err)
			require.Empty(t, files)
			response := serveStorage(t, httptest.NewRequest("POST", backupsURL, nil), 500)
			require.Equal(t, "backup_failed", response["code"])
			require.NotContains(t, response["message"], m.root)
		})
	}
}

func TestRestoreInterruptionPreservesOriginalAndUnclaimedDestination(t *testing.T) {
	m := fixture(t)
	archive, err := m.build(t.TempDir())
	require.NoError(t, err)
	p, err := m.queue(t.Context(), "restore", "", archive)
	require.NoError(t, err)
	marker := filepath.Join(p.Destination, "existing")
	putFile(t, marker, "keep")
	require.Error(t, ApplyPending())
	pending, err := m.pending()
	require.NoError(t, err)
	require.NotEmpty(t, pending.LastError)
	require.NoError(t, ApplyPending())
	root, err := workspace.Root()
	require.NoError(t, err)
	require.Equal(t, m.root, root)
	serveStorage(t, httptest.NewRequest("DELETE", storageURL, nil), 200)
	require.NoDirExists(t, m.staging(p))
	require.FileExists(t, marker)
	verifyAssetPaths(t, m.root)
}

func TestRestartAfterPlacementCommitOnlyRetiresRequest(t *testing.T) {
	m := fixture(t)
	p, err := m.queue(t.Context(), "move", filepath.Join(t.TempDir(), "new"), "")
	require.NoError(t, err)
	require.NoError(t, m.activate(p))
	putFile(t, filepath.Join(p.Destination, "settings.json"), `{"theme":"dark"}`)
	status := serveStorage(t, httptest.NewRequest("GET", backupsURL, nil), 200)
	require.NotEmpty(t, status["pendingError"])
	require.Nil(t, status["pending"])
	require.NoError(t, ApplyPending())
	require.NoFileExists(t, m.requestFile())
	data, err := workspace.Settings()
	require.NoError(t, err)
	require.JSONEq(t, `{"theme":"dark"}`, string(data))
}

func TestRestoreChecksCurrentExternalAssetPlacement(t *testing.T) {
	m := fixture(t)
	archive, err := m.build(t.TempDir())
	require.NoError(t, err)
	p, err := m.queue(t.Context(), "restore", "", archive)
	require.NoError(t, err)
	t.Setenv("ASSETS_PATH", t.TempDir())
	require.ErrorIs(t, ApplyPending(), errExternal)
	require.NoDirExists(t, p.Destination)
	root, err := workspace.Root()
	require.NoError(t, err)
	require.Equal(t, m.root, root)
}

func TestInvalidZIPLayoutsRejectedBeforeExtraction(t *testing.T) {
	for _, names := range [][]string{
		{"snapshot.db", "studies.json", "assets"},
		{"snapshot.db", "studies.json", "settings.json/"},
		{"snapshot.db", "studies.json", "studies.json"},
		{"studies.json"},
		{"snapshot.db", "studies.json", "reviews/imported"},
	} {
		t.Run(strings.Join(names, ","), func(t *testing.T) {
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			for _, name := range names {
				_, err := z.Create(name)
				require.NoError(t, err)
			}
			require.NoError(t, z.Close())
			file := filepath.Join(t.TempDir(), "library.zip")
			require.NoError(t, os.WriteFile(file, b.Bytes(), 0600))
			dest := filepath.Join(t.TempDir(), "staged")
			require.Error(t, extract(file, dest))
			require.NoDirExists(t, dest)
		})
	}
}

func TestCancelledRequestDoesNotPublishAPlan(t *testing.T) {
	m := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := m.queue(ctx, "move", filepath.Join(t.TempDir(), "new"), "")
	require.ErrorIs(t, err, context.Canceled)
	require.NoFileExists(t, m.requestFile())
}

func TestArchiveVerifiesImportedStudiesAgainstTheirRecordedChecksums(t *testing.T) {
	m := fixture(t)
	putFile(t, filepath.Join(m.root, "studies.json"), `{"Files":1,"Bytes":3}`)
	putFile(t, filepath.Join(m.root, "studies", "checksums.json"), `{"attempt/mark":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}`)
	mark := filepath.Join(m.root, "studies", "attempt", "mark")
	putFile(t, mark, "abc")
	require.NoError(t, m.backup("manual"))
	putFile(t, mark, "bad")
	require.ErrorContains(t, m.backup("manual"), "study checksum mismatch")
	files, err := m.list()
	require.NoError(t, err)
	require.Len(t, files, 1)
}

func TestIncompatibleIndexRejectedBeforeSchedulingOrRetention(t *testing.T) {
	m := fixture(t)
	db, err := sql.Open("sqlite", filepath.Join(m.root, "index.db"))
	require.NoError(t, err)
	_, err = db.Exec("DROP TABLE assignments; CREATE TABLE assignments (id TEXT)")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	// This archive has a valid CRC, passes SQLite quick_check and has all
	// expected tables, but the assignments index cannot be initialized.
	path, err := m.pack(t.TempDir())
	require.NoError(t, err)
	_, err = m.queue(t.Context(), "restore", "", path)
	require.ErrorIs(t, err, errInvalidArchive)
	require.NoFileExists(t, m.requestFile())
	require.Error(t, m.backup("manual"))
	copies, err := m.list()
	require.NoError(t, err)
	require.Empty(t, copies)
}

func TestInterruptedMovePreservesEarlierStagingUntilExplicitCancellation(t *testing.T) {
	m := fixture(t)
	plan, err := m.queue(t.Context(), "move", filepath.Join(t.TempDir(), "new"), "")
	require.NoError(t, err)
	marker := filepath.Join(m.staging(plan), "unfinished")
	putFile(t, marker, "keep")
	require.Error(t, ApplyPending())
	require.FileExists(t, marker)
	require.NoDirExists(t, plan.Destination)
	root, err := workspace.Root()
	require.NoError(t, err)
	require.Equal(t, m.root, root)
	serveStorage(t, httptest.NewRequest("DELETE", storageURL, nil), 200)
	require.NoDirExists(t, m.staging(plan))
	verifyAssetPaths(t, m.root)
}

func TestCopyingAnOldBackupTodayDoesNotSuppressTonightsBackup(t *testing.T) {
	m := fixture(t)
	now := time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	old := filepath.Join(m.folder(), "nightly-20250101T010101.000000000Z.zip")
	putFile(t, old, "previous")
	require.NoError(t, os.Chtimes(old, now, now))
	published, err := m.nightly(retention{Enabled: true})
	require.NoError(t, err)
	require.True(t, published)
	copies, err := m.list()
	require.NoError(t, err)
	require.Len(t, copies, 2)
}
