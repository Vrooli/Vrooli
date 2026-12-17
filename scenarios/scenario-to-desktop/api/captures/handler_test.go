package captures

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vrooli/api-core/storage"
)

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	tmpDir := t.TempDir()
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileDesktop,
		// Override home dir to use temp
		UserHomeDir:   func() (string, error) { return tmpDir, nil },
		UserConfigDir: func() (string, error) { return filepath.Join(tmpDir, ".config"), nil },
		UserCacheDir:  func() (string, error) { return filepath.Join(tmpDir, ".cache"), nil },
	})
	require.NoError(t, err)

	opts := storage.Options{ScenarioID: "scenario-to-desktop-captures"}
	metaPath, err := resolver.Path(opts, storage.ClassData, "captures_meta.json")
	require.NoError(t, err)
	filesDir, err := resolver.Path(opts, storage.ClassData, "captures")
	require.NoError(t, err)

	store, err := NewFileStore(metaPath)
	require.NoError(t, err)

	svc := NewService(resolver, opts, filesDir, store)
	return svc, tmpDir
}

func newTestHandler(t *testing.T) (*Handler, *Service) {
	t.Helper()
	svc, _ := newTestService(t)
	return NewHandler(svc), svc
}

func newTestRouter(h *Handler) *mux.Router {
	r := mux.NewRouter()
	h.RegisterRoutes(r)
	return r
}

func seedCapture(t *testing.T, svc *Service, scenario, sessionID string) *Capture {
	t.Helper()
	// Create a temp source file
	tmpFile := filepath.Join(t.TempDir(), "test-screenshot.png")
	require.NoError(t, os.WriteFile(tmpFile, []byte("PNG fake data"), 0o644))

	cap, err := svc.SaveCapture(scenario, CaptureScreenshot, sessionID, tmpFile, 1280, 720, 0)
	require.NoError(t, err)
	return cap
}

func TestListCaptures_Empty(t *testing.T) {
	h, _ := newTestHandler(t)
	r := newTestRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	var caps []Capture
	require.NoError(t, json.NewDecoder(rr.Body).Decode(&caps))
	assert.Empty(t, caps)
}

func TestListCaptures_WithData(t *testing.T) {
	h, svc := newTestHandler(t)
	r := newTestRouter(h)

	seedCapture(t, svc, "my-app", "session-1")
	seedCapture(t, svc, "my-app", "session-1")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	var caps []Capture
	require.NoError(t, json.NewDecoder(rr.Body).Decode(&caps))
	assert.Len(t, caps, 2)
}

func TestSaveCaptureKeepsRunScopedFilenamesAndCaptureIDs(t *testing.T) {
	svc, _ := newTestService(t)
	first := seedCapture(t, svc, "my-app", "session-1")
	time.Sleep(2 * time.Millisecond) // ensure distinct timestamped filenames
	second := seedCapture(t, svc, "my-app", "session-2")
	assert.NotEqual(t, first.ID, second.ID)
	assert.NotEqual(t, first.Filename, second.Filename)
	entries, err := os.ReadDir(svc.filesDir)
	require.NoError(t, err)
	assert.Len(t, entries, 2)
	require.NoError(t, svc.DeleteCapture("my-app", first.ID))
	_, err = os.Stat(filepath.Join(svc.filesDir, second.Filename))
	require.NoError(t, err)
	require.NoError(t, svc.DeleteCapture("my-app", second.ID))
	_, err = os.Stat(filepath.Join(svc.filesDir, second.Filename))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestOrphanFiles_ReportsUnreferencedRegularFiles(t *testing.T) {
	svc, _ := newTestService(t)
	seedCapture(t, svc, "my-app", "session-1")
	require.NoError(t, os.WriteFile(filepath.Join(svc.filesDir, "orphan.bin"), []byte("orphan"), 0o600))
	orphans, err := svc.OrphanFiles()
	require.NoError(t, err)
	assert.Equal(t, []string{"orphan.bin"}, orphans)
}

func TestSummary_ReturnsCountAndSize(t *testing.T) {
	h, svc := newTestHandler(t)
	r := newTestRouter(h)

	seedCapture(t, svc, "my-app", "session-1")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app/summary", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	var summary CapturesSummary
	require.NoError(t, json.NewDecoder(rr.Body).Decode(&summary))
	assert.Equal(t, 1, summary.Count)
	assert.Greater(t, summary.TotalBytes, int64(0))
}

func TestDeleteCapture_NotFound(t *testing.T) {
	h, _ := newTestHandler(t)
	r := newTestRouter(h)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/captures/my-app/nonexistent", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusNotFound, rr.Code)
}

func TestDeleteCapture_Success(t *testing.T) {
	h, svc := newTestHandler(t)
	r := newTestRouter(h)

	cap := seedCapture(t, svc, "my-app", "session-1")

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/captures/my-app/"+cap.ID, nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)

	// Verify deleted
	caps, err := svc.Store().List("my-app")
	require.NoError(t, err)
	assert.Empty(t, caps)
}

func TestDeleteAll_Success(t *testing.T) {
	h, svc := newTestHandler(t)
	r := newTestRouter(h)

	seedCapture(t, svc, "my-app", "session-1")
	seedCapture(t, svc, "my-app", "session-1")

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/captures/my-app", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)

	caps, err := svc.Store().List("my-app")
	require.NoError(t, err)
	assert.Empty(t, caps)
}

func TestServeFile_NotFound(t *testing.T) {
	h, _ := newTestHandler(t)
	r := newTestRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app/nonexistent/file", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusNotFound, rr.Code)
}

func TestServeFile_Success(t *testing.T) {
	h, svc := newTestHandler(t)
	r := newTestRouter(h)

	cap := seedCapture(t, svc, "my-app", "session-1")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app/"+cap.ID+"/file", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Contains(t, rr.Body.String(), "PNG fake data")
}

func TestDownload_NoIds(t *testing.T) {
	h, _ := newTestHandler(t)
	r := newTestRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app/download", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestDownload_SingleFile(t *testing.T) {
	h, svc := newTestHandler(t)
	r := newTestRouter(h)

	cap := seedCapture(t, svc, "my-app", "session-1")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app/download?ids="+cap.ID, nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestDownload_MultipleFiles(t *testing.T) {
	h, svc := newTestHandler(t)
	r := newTestRouter(h)

	// Need unique timestamps to avoid filename collision
	cap1 := seedCapture(t, svc, "my-app", "session-1")
	time.Sleep(2 * time.Millisecond) // ensure different timestamp
	cap2 := seedCapture(t, svc, "my-app", "session-1")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/captures/my-app/download?ids="+cap1.ID+","+cap2.ID, nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "application/zip", rr.Header().Get("Content-Type"))
}

func TestVoidedCaptureKeepsPrivateHistoryAndWithdrawsBytes(t *testing.T) {
	h, service := newTestHandler(t)
	r := newTestRouter(h)
	c := seedCapture(t, service, "demo", "private-session")
	path, err := service.CaptureFilePath("demo", c.ID)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	paths := []string{"/api/v1/captures/demo/" + c.ID + "/file", "/api/v1/captures/demo/download?ids=" + c.ID}
	for _, url := range paths {
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, url, nil))
		require.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, "private, no-store", rr.Header().Get("Cache-Control"))
	}
	require.NoError(t, service.VoidCapture("demo", c.ID, "private session", ""))
	for _, url := range paths {
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, url, nil))
		assert.Equal(t, http.StatusNotFound, rr.Code)
	}
	assert.FileExists(t, path)
	caps, err := service.Store().List("demo")
	require.NoError(t, err)
	require.Len(t, caps, 1)
	assert.NotNil(t, caps[0].VoidedAt)
}

func TestMetadataFailureKeepsDurableViewAndSource(t *testing.T) {
	svc, dir := newTestService(t)
	c := seedCapture(t, svc, "demo", "s1")
	original, err := svc.CaptureFilePath("demo", c.ID)
	require.NoError(t, err)
	svc.store.(*FileStore).metaPath = dir // Cannot atomically replace a directory.
	require.Error(t, svc.VoidCapture("demo", c.ID, "private", ""))
	require.Error(t, svc.DeleteCapture("demo", c.ID))
	require.FileExists(t, original)
	src := filepath.Join(dir, "new.png")
	require.NoError(t, os.WriteFile(src, []byte("diagnostic"), 0o600))
	_, err = svc.SaveCapture("demo", CaptureScreenshot, "s2", src, 1, 1, 0)
	require.Error(t, err)
	require.FileExists(t, src)
	caps, err := svc.Store().List("demo")
	require.NoError(t, err)
	require.Len(t, caps, 1)
	assert.Nil(t, caps[0].VoidedAt)
	files, err := os.ReadDir(svc.filesDir)
	require.NoError(t, err)
	require.Len(t, files, 1)
}
