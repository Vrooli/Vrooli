package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
)

func recordingAssetHandler() *Handler {
	return &Handler{log: logrus.New()}
}

func TestServeRecordingAsset_StorageUnavailable(t *testing.T) {
	handler := recordingAssetHandler()
	handler.recordingsRoot = nil // Make storage unavailable

	executionID := uuid.New()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/screenshot.png", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", executionID.String())
	rctx.URLParams.Add("*", "screenshot.png")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()

	handler.ServeRecordingAsset(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503 when storage unavailable, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestServeRecordingAsset_InvalidExecutionID(t *testing.T) {
	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot("/tmp/recordings")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/invalid-uuid/screenshot.png", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", "invalid-uuid")
	rctx.URLParams.Add("*", "screenshot.png")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()

	handler.ServeRecordingAsset(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for invalid UUID, got %d", rr.Code)
	}
}

func TestServeRecordingAsset_MissingAssetPath(t *testing.T) {
	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot("/tmp/recordings")

	executionID := uuid.New()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", executionID.String())
	rctx.URLParams.Add("*", "")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()

	handler.ServeRecordingAsset(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for missing asset path, got %d", rr.Code)
	}
}

func TestServeRecordingAsset_PathTraversalAttempt(t *testing.T) {
	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot("/tmp/recordings")

	executionID := uuid.New()
	tests := []struct {
		name string
		path string
	}{
		{"parent directory", "../etc/passwd"},
		{"double parent", "../../etc/passwd"},
		{"embedded traversal", "subdir/../../../etc/passwd"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/"+tt.path, nil)
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("executionID", executionID.String())
			rctx.URLParams.Add("*", tt.path)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
			rr := httptest.NewRecorder()

			handler.ServeRecordingAsset(rr, req)

			if rr.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400 for path traversal attempt, got %d", rr.Code)
			}
		})
	}
}

func TestServeRecordingAsset_RejectsSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	recordingsRoot := filepath.Join(parent, "recordings")
	executionID := uuid.New()
	executionDir := filepath.Join(recordingsRoot, executionID.String())
	if err := os.MkdirAll(executionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(parent, "outside-secret.txt")
	if err := os.WriteFile(secretPath, []byte("must-not-be-served"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(executionDir, "linked.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot(recordingsRoot)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/linked.txt", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", executionID.String())
	rctx.URLParams.Add("*", "linked.txt")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	response := httptest.NewRecorder()

	handler.ServeRecordingAsset(response, req)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected escaped symlink denial, got %d: %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "must-not-be-served") {
		t.Fatal("outside file contents were served through recording symlink")
	}
}

func TestServeRecordingAsset_Success(t *testing.T) {
	// Create temporary directory for test
	tmpDir, err := os.MkdirTemp("", "recordings-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot(tmpDir)

	executionID := uuid.New()

	// Create execution directory and test file
	execDir := filepath.Join(tmpDir, executionID.String())
	if err := os.MkdirAll(execDir, 0o755); err != nil {
		t.Fatalf("failed to create exec dir: %v", err)
	}

	testContent := []byte("fake-png-content")
	testFile := filepath.Join(execDir, "screenshot.png")
	if err := os.WriteFile(testFile, testContent, 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/screenshot.png", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", executionID.String())
	rctx.URLParams.Add("*", "screenshot.png")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()

	handler.ServeRecordingAsset(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rr.Code, rr.Body.String())
	}

	// Verify content was served
	if rr.Body.Len() == 0 {
		t.Fatal("expected response body to contain file content")
	}
}

func TestServeRecordingAsset_NotFound(t *testing.T) {
	// Create temporary directory for test
	tmpDir, err := os.MkdirTemp("", "recordings-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot(tmpDir)

	executionID := uuid.New()

	// Create execution directory but no file
	execDir := filepath.Join(tmpDir, executionID.String())
	if err := os.MkdirAll(execDir, 0o755); err != nil {
		t.Fatalf("failed to create exec dir: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/nonexistent.png", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", executionID.String())
	rctx.URLParams.Add("*", "nonexistent.png")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()

	handler.ServeRecordingAsset(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected status 404 for nonexistent file, got %d", rr.Code)
	}
}

func TestServeRecordingAsset_CacheHeaders(t *testing.T) {
	// Create temporary directory for test
	tmpDir, err := os.MkdirTemp("", "recordings-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot(tmpDir)

	executionID := uuid.New()

	// Create execution directory and test file
	execDir := filepath.Join(tmpDir, executionID.String())
	if err := os.MkdirAll(execDir, 0o755); err != nil {
		t.Fatalf("failed to create exec dir: %v", err)
	}

	testFile := filepath.Join(execDir, "cached.png")
	if err := os.WriteFile(testFile, []byte("data"), 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/cached.png", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", executionID.String())
	rctx.URLParams.Add("*", "cached.png")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()

	handler.ServeRecordingAsset(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	cacheControl := rr.Header().Get("Cache-Control")
	if cacheControl == "" {
		t.Fatal("expected Cache-Control header to be set")
	}
	if cacheControl != "private, no-store" {
		t.Fatalf("expected Cache-Control to prevent retention, got %s", cacheControl)
	}
}

func TestServeRecordingAssetRejectsProtectedHar(t *testing.T) {
	handler := recordingAssetHandler()
	root := t.TempDir()
	handler.recordingsRoot = executionwriter.NewStaticRoot(root)
	executionID := uuid.New()
	harDir := filepath.Join(root, executionID.String(), "artifacts", "har")
	if err := os.MkdirAll(harDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(harDir, "capture.har"), []byte(`{"log":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/recordings/assets/"+executionID.String()+"/artifacts/har/capture.har", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", executionID.String())
	rctx.URLParams.Add("*", "artifacts/har/capture.har")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()

	handler.ServeRecordingAsset(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", rr.Code, http.StatusForbidden, rr.Body.String())
	}
}

func TestPrivateEvidenceNeverRunsActiveContent(t *testing.T) {
	for _, media := range []string{"text/html", "image/svg+xml", "application/javascript", "application/zip", ""} {
		w := httptest.NewRecorder()
		privateEvidence(w, media)
		if w.Header().Get("Content-Disposition") != "attachment" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("%s served without protection", media)
		}
	}
}

func TestVideoRangeStaysPrivate(t *testing.T) {
	root := t.TempDir()
	id := uuid.New()
	dir := filepath.Join(root, id.String(), "artifacts", "videos")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "check.mp4"), []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := recordingAssetHandler()
	handler.recordingsRoot = executionwriter.NewStaticRoot(root)
	req := httptest.NewRequest(http.MethodGet, "/assets/"+id.String()+"/artifacts/videos/check.mp4", nil)
	req.Header.Set("Range", "bytes=3-5")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("executionID", id.String())
	rctx.URLParams.Add("*", "artifacts/videos/check.mp4")
	rr := httptest.NewRecorder()
	handler.ServeRecordingAsset(rr, req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	if rr.Code != http.StatusPartialContent || rr.Body.String() != "345" || rr.Header().Get("Cache-Control") != "private, no-store" || rr.Header().Get("Content-Disposition") != "" {
		t.Fatalf("video seek: status=%d headers=%v", rr.Code, rr.Header())
	}
}
