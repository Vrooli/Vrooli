package control

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

func TestEvidenceDoesNotInterpretActiveContentOrDisclosePaths(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "evidence"), 0700))
	for id, raw := range map[string]string{"markup": "<html><title>untrusted</title></html>", "picture": "\x89PNG\r\n\x1a\n"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "evidence", id+".bin"), []byte(raw), 0600))
	}
	svc, err := internal.NewWithDB(nil, nil, filerouting.New(storage.Paths{DataDir: dir}))
	require.NoError(t, err)
	h := handler{service: svc}
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/evidence/{id}", h.artifact)
	fetch := func(id string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/evidence/"+id, nil))
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
		return w
	}
	w := fetch("markup")
	require.Equal(t, 200, w.Code)
	require.Equal(t, "attachment", w.Header().Get("Content-Disposition"))
	require.Equal(t, "application/octet-stream", w.Header().Get("Content-Type"))
	require.Equal(t, "image/png", fetch("picture").Header().Get("Content-Type"))
	missing := fetch("private")
	require.Equal(t, 404, missing.Code)
	require.NotContains(t, missing.Body.String(), dir)
}

// A short seek should not allocate a copy of the whole recording. The
// benchmark includes receipt verification. The capture lives only in TempDir.
func recordedFixture(t testing.TB) http.Handler {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "evidence"), 0700))
	body := bytes.Repeat([]byte("12345678"), 1<<20)
	path := filepath.Join(dir, "evidence", "clip.bin")
	require.NoError(t, os.WriteFile(path, body, 0600))
	require.NoError(t, os.WriteFile(path+".provenance", fmt.Appendf(nil, `{"kind":"video","device_id":"device","lease_id":"lease","sha256":"%x"}`, sha256.Sum256(body)), 0600))
	svc, err := internal.NewWithDB(nil, nil, filerouting.New(storage.Paths{DataDir: dir}))
	require.NoError(t, err)
	router := mux.NewRouter()
	h := &handler{service: svc}
	router.HandleFunc("/api/v1/evidence/{id}", h.artifact)
	return router
}

func TestEvidenceVideoSupportsSeeking(t *testing.T) {
	router := recordedFixture(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/evidence/clip", nil)
	req.Header.Set("Range", "bytes=10-13")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusPartialContent, w.Code)
	require.Equal(t, "video/mp4", w.Header().Get("Content-Type"))
	require.Equal(t, "bytes 10-13/8388608", w.Header().Get("Content-Range"))
	require.Equal(t, "3456", w.Body.String())
}

type discardedEvidenceResponse struct{ headers http.Header }

func (w discardedEvidenceResponse) Header() http.Header       { return w.headers }
func (discardedEvidenceResponse) WriteHeader(int)             {}
func (discardedEvidenceResponse) Write(p []byte) (int, error) { return len(p), nil }

func BenchmarkEvidenceVideoSeek(b *testing.B) {
	router := recordedFixture(b)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/evidence/clip", nil)
	req.Header.Set("Range", "bytes=1024-2047")
	b.ReportAllocs()
	for b.Loop() {
		router.ServeHTTP(discardedEvidenceResponse{http.Header{}}, req)
	}
}
