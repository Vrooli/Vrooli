package windowsevidence

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/storage"

	"scenario-to-desktop-api/captures"
)

func newTestCaptureService(t *testing.T) *captures.Service {
	t.Helper()
	tmpDir := t.TempDir()
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:         "vrooli",
		Profile:       storage.ProfileDesktop,
		UserHomeDir:   func() (string, error) { return tmpDir, nil },
		UserConfigDir: func() (string, error) { return filepath.Join(tmpDir, ".config"), nil },
		UserCacheDir:  func() (string, error) { return filepath.Join(tmpDir, ".cache"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := storage.Options{ScenarioID: "scenario-to-desktop-windows-evidence-test"}
	metaPath, err := resolver.Path(opts, storage.ClassData, "captures_meta.json")
	if err != nil {
		t.Fatal(err)
	}
	filesDir, err := resolver.Path(opts, storage.ClassData, "captures")
	if err != nil {
		t.Fatal(err)
	}
	store, err := captures.NewFileStore(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	return captures.NewService(resolver, opts, filesDir, store)
}

func newTestRouter(t *testing.T, service *captures.Service) *mux.Router {
	t.Helper()
	router := mux.NewRouter()
	NewHandler(service).RegisterRoutes(router)
	return router
}

func zipPackDir(t *testing.T, dir string, windowsSeparators bool) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	add := func(name string, data []byte, dirEntry bool) {
		t.Helper()
		if windowsSeparators {
			name = strings.ReplaceAll(name, "/", "\\")
		}
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if dirEntry {
			header.Method = zip.Store
			header.SetMode(os.ModeDir | 0o700)
		} else {
			header.SetMode(0o600)
		}
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if !dirEntry {
			if _, err := entry.Write(data); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("recordings/", nil, true)
	manifest, err := os.ReadFile(filepath.Join(dir, "evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	add("evidence.json", manifest, false)
	entries, err := os.ReadDir(filepath.Join(dir, "recordings"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "recordings", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		add("recordings/"+entry.Name(), data, false)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func uploadPack(t *testing.T, router *mux.Router, scenario string, archive []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("scenario", scenario); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("file", "windows-evidence.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(archive); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/windows-evidence/import", &body)
	request.RemoteAddr = "127.0.0.1:54321"
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestImportPackPersistsRecordingsAndSummary(t *testing.T) {
	packDir := t.TempDir()
	pack := newValidPack(t, packDir, KindInstall, KindExpansion)
	writeTestPack(t, packDir, pack)
	archive := zipPackDir(t, packDir, false)
	service := newTestCaptureService(t)
	router := newTestRouter(t, service)

	response := uploadPack(t, router, "hello-desktop", archive)
	if response.Code != http.StatusCreated {
		t.Fatalf("import status = %d: %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), packDir) || strings.Contains(response.Body.String(), `C:\`) {
		t.Fatalf("import response leaked a local path: %s", response.Body.String())
	}
	var result ImportResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.RunID != pack.RunID || result.Scenario != "hello-desktop" || result.SummaryCaptureID == "" || len(result.Recordings) != 2 {
		t.Fatalf("result = %#v", result)
	}
	if result.Authority != ImportAuthority || result.ProofAuthority {
		t.Fatalf("result authority = %q/%t", result.Authority, result.ProofAuthority)
	}
	stored, err := service.Store().List("hello-desktop")
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 3 {
		t.Fatalf("stored captures = %d, want 2 recordings + 1 summary", len(stored))
	}
	summaryStored := false
	for _, item := range stored {
		if item.SourceSession != SessionPrefix+pack.RunID {
			t.Fatalf("capture source session = %q", item.SourceSession)
		}
		if item.Type == captures.CaptureJourney {
			t.Fatalf("imported summary was persisted as a validation journey capture")
		}
		if item.ID == result.SummaryCaptureID {
			summaryStored = item.Type == captures.CaptureWindowsEvidence
		}
		storedPath, pathErr := service.CaptureFilePath("hello-desktop", item.ID)
		if pathErr != nil {
			t.Fatal(pathErr)
		}
		fileInfo, statErr := os.Stat(storedPath)
		if statErr != nil {
			t.Fatalf("stat stored capture %q: %v", item.ID, statErr)
		}
		if fileInfo.Mode().Perm() != 0o600 {
			t.Fatalf("stored capture %q mode = %v", item.ID, fileInfo.Mode().Perm())
		}
	}
	if !summaryStored {
		t.Fatalf("summary capture was not stored as %q", captures.CaptureWindowsEvidence)
	}
	// The portable source pack remains intact after capture persistence.
	if _, err := os.Stat(filepath.Join(packDir, "evidence.json")); err != nil {
		t.Fatalf("source manifest was moved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(packDir, "recordings", "install.mp4")); err != nil {
		t.Fatalf("source recording was moved: %v", err)
	}

	summaryPath, err := service.CaptureFilePath("hello-desktop", result.SummaryCaptureID)
	if err != nil {
		t.Fatal(err)
	}
	summaryBytes, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(summaryBytes), packDir) || strings.Contains(string(summaryBytes), `C:\`) {
		t.Fatalf("stored summary leaked a local path")
	}
	var summary ImportSummary
	if err := json.Unmarshal(summaryBytes, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.PackSHA256 != result.PackSHA256 || len(summary.Recordings) != 2 {
		t.Fatalf("summary = %#v", summary)
	}
	if summary.Authority != ImportAuthority || summary.ProofAuthority {
		t.Fatalf("summary authority = %q/%t", summary.Authority, summary.ProofAuthority)
	}

	// The dedicated read endpoint was removed; query via existing evidence APIs.
	listRequest := httptest.NewRequest(http.MethodGet, "/api/v1/windows-evidence/hello-desktop", nil)
	listRequest.RemoteAddr = "127.0.0.1:54321"
	listResponse := httptest.NewRecorder()
	router.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusNotFound {
		t.Fatalf("removed list route status = %d: %s", listResponse.Code, listResponse.Body.String())
	}

	duplicate := uploadPack(t, router, "hello-desktop", archive)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d: %s", duplicate.Code, duplicate.Body.String())
	}
	if items, err := service.Store().List("hello-desktop"); err != nil || len(items) != 3 {
		t.Fatalf("duplicate changed stored captures: len=%d err=%v", len(items), err)
	}
}

func TestImportAcceptsWindowsZipSeparators(t *testing.T) {
	packDir := t.TempDir()
	writeTestPack(t, packDir, newValidPack(t, packDir, KindInstall))
	archive := zipPackDir(t, packDir, true)
	service := newTestCaptureService(t)
	response := uploadPack(t, newTestRouter(t, service), "hello-desktop", archive)
	if response.Code != http.StatusCreated {
		t.Fatalf("windows zip import status = %d: %s", response.Code, response.Body.String())
	}
}

func TestImportRejectsScenarioMismatchAndUnsafePacks(t *testing.T) {
	packDir := t.TempDir()
	pack := newValidPack(t, packDir, KindInstall)
	writeTestPack(t, packDir, pack)
	archive := zipPackDir(t, packDir, false)

	t.Run("scenario mismatch", func(t *testing.T) {
		service := newTestCaptureService(t)
		response := uploadPack(t, newTestRouter(t, service), "other-app", archive)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "another scenario") {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if items, _ := service.Store().List("other-app"); len(items) != 0 {
			t.Fatalf("mismatch persisted %d captures", len(items))
		}
	})

	t.Run("path traversal archive", func(t *testing.T) {
		var buffer bytes.Buffer
		writer := zip.NewWriter(&buffer)
		entry, err := writer.Create("../evil.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = entry.Write([]byte("escape"))
		_ = writer.Close()
		response := uploadPack(t, newTestRouter(t, newTestCaptureService(t)), "hello-desktop", buffer.Bytes())
		if response.Code != http.StatusBadRequest {
			t.Fatalf("traversal status = %d: %s", response.Code, response.Body.String())
		}
	})

	t.Run("unexpected member", func(t *testing.T) {
		var buffer bytes.Buffer
		writer := zip.NewWriter(&buffer)
		entry, err := writer.Create("notes.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = entry.Write([]byte("unexpected"))
		_ = writer.Close()
		response := uploadPack(t, newTestRouter(t, newTestCaptureService(t)), "hello-desktop", buffer.Bytes())
		if response.Code != http.StatusBadRequest {
			t.Fatalf("unexpected member status = %d: %s", response.Code, response.Body.String())
		}
	})

	t.Run("invalid archive", func(t *testing.T) {
		response := uploadPack(t, newTestRouter(t, newTestCaptureService(t)), "hello-desktop", []byte("not a zip"))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid archive status = %d: %s", response.Code, response.Body.String())
		}
	})

	t.Run("manifest fails verification", func(t *testing.T) {
		badDir := t.TempDir()
		bad := newValidPack(t, badDir, KindInstall)
		bad.Recordings[0].SHA256 = "sha256:" + strings.Repeat("0", 64)
		writeTestPack(t, badDir, bad)
		response := uploadPack(t, newTestRouter(t, newTestCaptureService(t)), "hello-desktop", zipPackDir(t, badDir, false))
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("verification status = %d: %s", response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), os.TempDir()) || strings.Contains(response.Body.String(), "windows-evidence-upload-") {
			t.Fatalf("verification response leaked a controller path: %s", response.Body.String())
		}
	})
}

func TestImportRejectsRemoteAndProxiedCallers(t *testing.T) {
	packDir := t.TempDir()
	writeTestPack(t, packDir, newValidPack(t, packDir, KindInstall))
	archive := zipPackDir(t, packDir, false)
	service := newTestCaptureService(t)
	router := newTestRouter(t, service)
	for _, test := range []struct {
		name      string
		remote    string
		forwarded string
	}{
		{name: "remote address", remote: "192.0.2.10:1234"},
		{name: "proxied forward", remote: "127.0.0.1:1234", forwarded: "203.0.113.9"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			if err := writer.WriteField("scenario", "hello-desktop"); err != nil {
				t.Fatal(err)
			}
			part, err := writer.CreateFormFile("file", "windows-evidence.zip")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(archive); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/windows-evidence/import", &body)
			request.RemoteAddr = test.remote
			request.Header.Set("Content-Type", writer.FormDataContentType())
			if test.forwarded != "" {
				request.Header.Set("X-Forwarded-For", test.forwarded)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}
			if items, _ := service.Store().List("hello-desktop"); len(items) != 0 {
				t.Fatalf("rejected upload persisted %d captures", len(items))
			}
		})
	}
}

func TestImporterRejectsDuplicateRunBeforeWriting(t *testing.T) {
	packDir := t.TempDir()
	writeTestPack(t, packDir, newValidPack(t, packDir, KindInstall))
	service := newTestCaptureService(t)
	importer := NewImporter(service)
	if _, err := importer.Import(context.Background(), packDir, "hello-desktop"); err != nil {
		t.Fatal(err)
	}
	_, err := importer.Import(context.Background(), packDir, "hello-desktop")
	if err == nil || !strings.Contains(err.Error(), "already imported") {
		t.Fatalf("second import error = %v", err)
	}
	items, listErr := service.Store().List("hello-desktop")
	if listErr != nil || len(items) != 2 {
		t.Fatalf("duplicate changed captures: len=%d err=%v", len(items), listErr)
	}
}
