package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"

	filePreviewH "web-console/handlers/file_preview"
	"web-console/internal/filepreview"
)

// newFilePreviewTestServer builds a fake-PTY server wired with a filepreview
// resolver rooted at root and an in-memory preview store.
func newFilePreviewTestServer(t *testing.T, root string) *Server {
	t.Helper()
	srv := newFakeTestServer()
	srv.filePreviewResolver = &filepreview.Resolver{ProjectRoot: root}
	srv.filePreviews = filepreview.NewStore(time.Minute)
	return srv
}

func newPreviewSession(t *testing.T, srv *Server) string {
	t.Helper()
	sess, err := srv.sessions.Create(context.Background(), "", 80, 24, "", nil)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	t.Cleanup(func() { _ = srv.sessions.Delete(context.Background(), sess.ID) })
	return sess.ID
}

func resolvePreview(t *testing.T, srv *Server, sessionID, path string) filePreviewH.ResolveResult {
	t.Helper()
	res, err := newFilePreviewAdapter(srv).Resolve(context.Background(), filePreviewH.ResolveInput{
		SessionID: sessionID,
		Path:      path,
	})
	if err != nil {
		t.Fatalf("resolve %q: %v", path, err)
	}
	return res
}

func blobRequest(t *testing.T, srv *Server, method, sessionID, previewID string, rangeHeader string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/sessions/"+sessionID+"/file-previews/"+previewID+"/blob", nil)
	req = mux.SetURLVars(req, map[string]string{"id": sessionID, "previewId": previewID})
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	rec := httptest.NewRecorder()
	srv.handleFilePreviewBlob(rec, req)
	return rec
}

func runtimeRequest(t *testing.T, srv *Server, method, sessionID, previewID, resource string, ranges ...string) *httptest.ResponseRecorder {
	t.Helper()
	requestPath := "/api/v1/sessions/" + sessionID + "/file-previews/" + previewID + "/runtime/" + resource
	if resource == "" {
		requestPath += "/"
	}
	req := httptest.NewRequest(method, requestPath, nil)
	req = mux.SetURLVars(req, map[string]string{"id": sessionID, "previewId": previewID, "resource": resource})
	if len(ranges) > 0 {
		req.Header.Set("Range", ranges[0])
	}
	rec := httptest.NewRecorder()
	srv.handleFilePreviewRuntime(rec, req)
	return rec
}

func TestFilePreview_ResolveTextAndGetContent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "plan.md"), []byte("# Plan\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)

	res := resolvePreview(t, srv, sessionID, "docs/plan.md:2")
	if res.Kind != "markdown" || !res.TextContentAvailable {
		t.Fatalf("kind=%q textAvail=%v", res.Kind, res.TextContentAvailable)
	}
	if res.PreviewID == "" || res.BlobURL == "" {
		t.Fatalf("missing preview id/url: %+v", res)
	}
	if res.Line != 2 || !res.HasLine {
		t.Fatalf("line=%d hasLine=%v", res.Line, res.HasLine)
	}

	text, err := newFilePreviewAdapter(srv).GetTextContent(context.Background(), sessionID, res.PreviewID)
	if err != nil {
		t.Fatalf("get text: %v", err)
	}
	if text.Content != "# Plan\nbody\n" {
		t.Fatalf("content=%q", text.Content)
	}
}

func TestFilePreview_GetTextContentRejectsSamePathReplacement(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "report.txt")
	if err := os.WriteFile(path, []byte("original text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	preview := resolvePreview(t, srv, sessionID, path)

	replacement := filepath.Join(root, "replacement.txt")
	if err := os.WriteFile(replacement, []byte("tampered text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, original.ModTime(), original.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}

	_, err = newFilePreviewAdapter(srv).GetTextContent(context.Background(), sessionID, preview.PreviewID)
	if !errors.Is(err, filePreviewH.ErrStale) {
		t.Fatalf("GetTextContent after same-path replacement = %v, want stale-preview error", err)
	}
}

func TestFilePreview_Runtime_ServesHTMLAndConfinedPresentationResources(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	html := filepath.Join(root, "index.html")
	if err := os.WriteFile(html, []byte(`<!doctype html><link rel="stylesheet" href="design.css"><script defer src="render.js"></script><img src="assets/logo.png">`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"child.html":      []byte("<script src='render.js'></script>"),
		"design.css":      []byte("body { color: red }"),
		"render.js":       []byte("document.body.dataset.ready = 'yes';"),
		"assets/logo.png": {0x89, 'P', 'N', 'G'},
	} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, html)

	doc := runtimeRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "")
	if doc.Code != http.StatusOK || !strings.Contains(doc.Body.String(), "render.js") {
		t.Fatalf("document status=%d body=%q", doc.Code, doc.Body.String())
	}
	if got := doc.Header().Get("Content-Security-Policy"); !strings.Contains(got, "connect-src 'none'") || !strings.Contains(got, "script-src 'unsafe-inline' 'wasm-unsafe-eval' 'self'") || !strings.Contains(got, "frame-src 'self'") || !strings.Contains(got, "navigate-to 'self'") {
		t.Fatalf("unexpected runtime CSP: %q", got)
	}
	if got := doc.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("runtime CORS origin=%q, want wildcard for opaque iframe origin", got)
	}
	if got := doc.Header().Get("X-Frame-Options"); got != "" {
		t.Fatalf("runtime X-Frame-Options=%q, want absent in favor of CSP frame-ancestors", got)
	}
	if got := doc.Header().Get("Content-Security-Policy"); strings.Contains(got, "frame-ancestors") || !strings.Contains(got, "frame-src 'self'") || !strings.Contains(got, "navigate-to 'self'") {
		t.Fatalf("runtime CSP does not support same-capability child documents: %q", got)
	}

	css := runtimeRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "design.css")
	if css.Code != http.StatusOK || css.Header().Get("Content-Type") != "text/css; charset=utf-8" || css.Body.String() != "body { color: red }" {
		t.Fatalf("css response: status=%d type=%q body=%q", css.Code, css.Header().Get("Content-Type"), css.Body.String())
	}
	asset := runtimeRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "assets/logo.png")
	if asset.Code != http.StatusOK || asset.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("asset response: status=%d type=%q", asset.Code, asset.Header().Get("Content-Type"))
	}
	child := runtimeRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "child.html")
	if child.Code != http.StatusOK || child.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(child.Header().Get("Content-Security-Policy"), "connect-src 'none'") {
		t.Fatalf("child html response: status=%d type=%q csp=%q", child.Code, child.Header().Get("Content-Type"), child.Header().Get("Content-Security-Policy"))
	}
}

// Sparse media exercises 64-bit lengths and offsets without allocating or
// transferring gigabytes. Both preview transports must use native byte ranges.
func TestFilePreview_LargeMediaStreamsThroughRuntimeAndBlob(t *testing.T) {
	root := t.TempDir()
	html := filepath.Join(root, "index.html")
	if err := os.WriteFile(html, []byte(`<video src="film.mp4" controls></video>`), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	doc := resolvePreview(t, srv, sessionID, html)
	const size int64 = (5 << 30) + 123
	payload := "media bytes beyond 4 GiB"
	offset := size - int64(len(payload))
	for _, name := range []string{"film.mp4", "film.webm", "film.ogv", "film.mov", "film.m4v", "sound.mp3", "sound.wav", "sound.ogg", "sound.oga", "sound.m4a", "sound.M4A", "sound.aac", "sound.flac", "sound.opus"} {
		t.Run(name, func(t *testing.T) {
			file, err := os.Create(filepath.Join(root, name))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := file.Truncate(size); err != nil {
				t.Fatal(err)
			}
			if _, err := file.WriteAt([]byte(payload), offset); err != nil {
				t.Fatal(err)
			}
			media := resolvePreview(t, srv, sessionID, filepath.Join(root, name))
			for _, transport := range []string{"runtime", "blob"} {
				t.Run(transport, func(t *testing.T) {
					request := func(method, ranges string) *httptest.ResponseRecorder {
						if transport == "runtime" {
							return runtimeRequest(t, srv, method, sessionID, doc.PreviewID, name, ranges)
						}
						return blobRequest(t, srv, method, sessionID, media.PreviewID, ranges)
					}
					head := request(http.MethodHead, "")
					if head.Code != http.StatusOK || head.Header().Get("Content-Length") != fmt.Sprint(size) || head.Body.Len() != 0 || head.Header().Get("Accept-Ranges") != "bytes" {
						t.Fatalf("HEAD status=%d headers=%v body=%d", head.Code, head.Header(), head.Body.Len())
					}
					if got := head.Header().Get("Content-Type"); !strings.HasPrefix(got, "video/") && !strings.HasPrefix(got, "audio/") {
						t.Fatalf("media Content-Type=%q", got)
					}
					for _, ranges := range []string{fmt.Sprintf("bytes=%d-%d", offset, size-1), fmt.Sprintf("bytes=-%d", len(payload))} {
						rec := request(http.MethodGet, ranges)
						wantRange := fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size)
						if rec.Code != http.StatusPartialContent || rec.Header().Get("Content-Range") != wantRange || rec.Header().Get("Content-Length") != fmt.Sprint(len(payload)) || rec.Body.String() != payload {
							t.Fatalf("%s status=%d headers=%v body=%q", ranges, rec.Code, rec.Header(), rec.Body.String())
						}
					}
					if rec := request(http.MethodGet, fmt.Sprintf("bytes=%d-", size)); rec.Code != http.StatusRequestedRangeNotSatisfiable || rec.Header().Get("Content-Range") != fmt.Sprintf("bytes */%d", size) {
						t.Fatalf("out-of-bounds range status=%d headers=%v", rec.Code, rec.Header())
					}
				})
			}
		})
	}
}

func TestFilePreview_Runtime_KeepsNonMediaResourceLimit(t *testing.T) {
	root := t.TempDir()
	html := filepath.Join(root, "index.html")
	if err := os.WriteFile(html, []byte("<h1>preview</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	doc := resolvePreview(t, srv, sessionID, html)
	for _, name := range []string{"large.js", "large.css", "large.png"} {
		file, err := os.Create(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		err = file.Truncate(previewRuntimeMaxResourceBytes + 1)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if rec := runtimeRequest(t, srv, http.MethodHead, sessionID, doc.PreviewID, name); rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s status=%d, want 413", name, rec.Code)
		}
	}
}

type pacedPreviewReader struct{ *strings.Reader }

func (r pacedPreviewReader) Read(p []byte) (int, error) {
	// A real connection must remain writable over many deadline intervals.
	time.Sleep(20 * time.Millisecond)
	if len(p) > 512 {
		p = p[:512]
	}
	return r.Reader.Read(p)
}

func TestFilePreview_ActiveStreamOutlastsResponseDeadline(t *testing.T) {
	body := strings.Repeat("media", 7000)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		stream := &previewStreamWriter{ResponseWriter: w, idleTimeout: 500 * time.Millisecond}
		http.ServeContent(stream, r, "film.mp4", time.Time{}, pacedPreviewReader{strings.NewReader(body)})
	}))
	srv.Config.WriteTimeout = 50 * time.Millisecond
	srv.Start()
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 10 * time.Second
	res, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || string(got) != body {
		t.Fatalf("stream cut off: status=%d bytes=%d/%d error=%v", res.StatusCode, len(got), len(body), err)
	}
}

func TestFilePreview_Runtime_RejectsTraversalSymlinkAndStaleDocument(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	html := filepath.Join(root, "index.html")
	if err := os.WriteFile(html, []byte("<h1>preview</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.js"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.js"), filepath.Join(root, "escape.js")); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, html)

	for _, resource := range []string{"../secret.js", "..\\secret.js", "escape.js", "secret.txt"} {
		rec := runtimeRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, resource)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
			t.Errorf("resource %q returned %d, want 400 or 403", resource, rec.Code)
		}
	}
	if err := os.WriteFile(html, []byte("<h1>changed</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := runtimeRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, ""); rec.Code != http.StatusConflict {
		t.Fatalf("stale document returned %d, want %d", rec.Code, http.StatusConflict)
	}
}

func TestFilePreview_GetTextContent_RejectsMedia(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.png"), pngBytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "a.png")
	if res.Kind != "image" || !res.SupportsRange {
		t.Fatalf("kind=%q supportsRange=%v", res.Kind, res.SupportsRange)
	}
	if res.TextContentAvailable {
		t.Fatal("image must not offer text content")
	}
	if _, err := newFilePreviewAdapter(srv).GetTextContent(context.Background(), sessionID, res.PreviewID); err == nil {
		t.Fatal("expected GetTextContent to reject an image preview")
	}
}

func TestFilePreview_ListDirectoryProjectsBoundedEntries(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "README.md"), []byte("read me"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	resolved := resolvePreview(t, srv, sessionID, filepath.Join(root, "docs"))

	result, err := newFilePreviewAdapter(srv).ListDirectory(context.Background(), filePreviewH.ListInput{
		SessionID: sessionID,
		PreviewID: resolved.PreviewID,
		Sort:      string(filepreview.SortName),
		PageSize:  20,
	})
	if err != nil {
		t.Fatalf("list directory: %v", err)
	}
	if result.ResolvedPath != filepath.Join(root, "docs") || len(result.Entries) != 1 {
		t.Fatalf("result path=%q entries=%d", result.ResolvedPath, len(result.Entries))
	}
	entry := result.Entries[0]
	if entry.Name != "README.md" || entry.EntryType != string(filepreview.EntryTypeFile) || !entry.CanPreview {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestFilePreview_ListDirectoryRejectsFileAndUnknownPreview(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("read me"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	resolved := resolvePreview(t, srv, sessionID, "README.md")
	adapter := newFilePreviewAdapter(srv)

	if _, err := adapter.ListDirectory(context.Background(), filePreviewH.ListInput{
		SessionID: sessionID,
		PreviewID: resolved.PreviewID,
	}); err == nil {
		t.Fatal("expected file preview to reject directory listing")
	}
	if _, err := adapter.ListDirectory(context.Background(), filePreviewH.ListInput{
		SessionID: sessionID,
		PreviewID: "missing",
	}); err == nil {
		t.Fatal("expected unknown preview to be rejected")
	}
}

func TestMapFilePreviewErrorPreservesStableReasonSentinels(t *testing.T) {
	cases := []struct {
		code   filepreview.Code
		signal error
	}{
		{filepreview.CodeInvalid, filePreviewH.ErrInvalidArgument},
		{filepreview.CodeNotAllowed, filePreviewH.ErrPermissionDenied},
		{filepreview.CodeNotPreviewable, filePreviewH.ErrPreviewUnavailable},
		{filepreview.CodeNotFound, filePreviewH.ErrNotFound},
		{filepreview.CodeUnresolvable, filePreviewH.ErrNotFound},
		{filepreview.CodeStale, filePreviewH.ErrStale},
	}
	for _, tc := range cases {
		mapped := mapFilePreviewError(&filepreview.Error{Code: tc.code, Message: "stable reason"})
		if !errors.Is(mapped, tc.signal) || mapped.Error() != "stable reason: "+tc.signal.Error() {
			t.Fatalf("code=%q mapped=%v", tc.code, mapped)
		}
	}
	plain := errors.New("plain error")
	if got := mapFilePreviewError(plain); !errors.Is(got, plain) {
		t.Fatalf("plain error was not preserved: %v", got)
	}
	if got := mapFilePreviewError(&filepreview.Error{Code: filepreview.CodeInternal, Message: "internal"}); got.Error() != "internal" {
		t.Fatalf("unexpected internal mapping: %v", got)
	}
}

func TestFilePreview_Blob_FullContentAndHeaders(t *testing.T) {
	root := t.TempDir()
	body := pngBytes()
	if err := os.WriteFile(filepath.Join(root, "logo.png"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "logo.png")

	rec := blobRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if got := rec.Body.Bytes(); len(got) != len(body) {
		t.Fatalf("body len=%d want %d", len(got), len(body))
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content-type=%q", ct)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store")
	}
	if rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatal("missing Accept-Ranges")
	}
	if cd := rec.Header().Get("Content-Disposition"); cd == "" {
		t.Fatal("missing Content-Disposition")
	}
}

func TestFilePreview_Blob_Head(t *testing.T) {
	root := t.TempDir()
	body := pngBytes()
	if err := os.WriteFile(filepath.Join(root, "logo.png"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "logo.png")

	rec := blobRequest(t, srv, http.MethodHead, sessionID, res.PreviewID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD should have empty body, got %d bytes", rec.Body.Len())
	}
}

func TestFilePreview_Blob_Range(t *testing.T) {
	root := t.TempDir()
	body := make([]byte, 1000)
	for i := range body {
		body[i] = byte(i % 251)
	}
	if err := os.WriteFile(filepath.Join(root, "clip.mp4"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "clip.mp4")

	rec := blobRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "bytes=100-199")
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status=%d want 206", rec.Code)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes 100-199/1000" {
		t.Fatalf("content-range=%q", cr)
	}
	if rec.Body.Len() != 100 {
		t.Fatalf("partial body len=%d want 100", rec.Body.Len())
	}
}

func TestFilePreview_Blob_InvalidRange(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.bin.mp4"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "a.bin.mp4")

	rec := blobRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "bytes=5000-6000")
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("status=%d want 416", rec.Code)
	}
}

func TestFilePreview_Blob_UnknownID(t *testing.T) {
	srv := newFilePreviewTestServer(t, t.TempDir())
	sessionID := newPreviewSession(t, srv)
	rec := blobRequest(t, srv, http.MethodGet, sessionID, "deadbeefdeadbeef", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d want 404", rec.Code)
	}
}

func TestFilePreview_Blob_SessionMismatch(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.png"), pngBytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "a.png")

	rec := blobRequest(t, srv, http.MethodGet, "some-other-session", res.PreviewID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d want 404 for session mismatch", rec.Code)
	}
}

func TestFilePreview_Blob_FileChanged(t *testing.T) {
	root := t.TempDir()
	fp := filepath.Join(root, "a.png")
	if err := os.WriteFile(fp, pngBytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "a.png")

	// Rewrite with different size + a forced mtime change.
	if err := os.WriteFile(fp, append(pngBytes(), 0xff, 0xfe), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(fp, future, future)

	rec := blobRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("status=%d want 409 for changed file", rec.Code)
	}
}

func TestFilePreview_Blob_DeletedFile(t *testing.T) {
	root := t.TempDir()
	fp := filepath.Join(root, "a.png")
	if err := os.WriteFile(fp, pngBytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	res := resolvePreview(t, srv, sessionID, "a.png")
	if err := os.Remove(fp); err != nil {
		t.Fatal(err)
	}
	rec := blobRequest(t, srv, http.MethodGet, sessionID, res.PreviewID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d want 404 for deleted file", rec.Code)
	}
}

func TestFilePreview_Resolve_SessionNotFound(t *testing.T) {
	srv := newFilePreviewTestServer(t, t.TempDir())
	_, err := newFilePreviewAdapter(srv).Resolve(context.Background(), filePreviewH.ResolveInput{
		SessionID: "nope",
		Path:      "a.txt",
	})
	if err == nil {
		t.Fatal("expected session-not-found error")
	}
}

// pngBytes returns a minimal valid PNG signature + IHDR-ish header so
// classification detects image/png.
func pngBytes() []byte {
	return []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	}
}

func TestFilePreviewArchiveVirtualTransportIsolation(t *testing.T) {
	root := t.TempDir()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.Create("docs/demo.html")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("<h1>Hello archive</h1>"))
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "sample.zip")
	if err = os.WriteFile(p, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sid := newPreviewSession(t, srv)
	resolved := resolvePreview(t, srv, sid, p)
	if resolved.Kind != "archive" {
		t.Fatal(resolved)
	}
	a := newFilePreviewAdapter(srv)
	list, err := a.ListArchive(context.Background(), sid, resolved.PreviewID)
	if err != nil || list.Status != "ready" || len(list.Entries) != 1 {
		t.Fatal(list, err)
	}
	opened, err := a.OpenArchiveEntry(context.Background(), sid, resolved.PreviewID, "0")
	if err != nil || opened.Target == nil || !opened.Target.ArchiveMember {
		t.Fatal(opened, err)
	}
	id := opened.Target.PreviewID
	text, err := a.GetTextContent(context.Background(), sid, id)
	if err != nil || text.Content != "<h1>Hello archive</h1>" {
		t.Fatal(text, err)
	}
	rec := blobRequest(t, srv, "GET", sid, id, "bytes=0-3")
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "<h1>" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal(rec.Code, rec.Body.String(), rec.Header())
	}
	if got := blobRequest(t, srv, "GET", "other", id, ""); got.Code != http.StatusNotFound {
		t.Fatal(got.Code)
	}
	req := mux.SetURLVars(httptest.NewRequest("GET", "/runtime/", nil), map[string]string{"id": sid, "previewId": id})
	runtime := httptest.NewRecorder()
	srv.handleFilePreviewRuntime(runtime, req)
	if runtime.Code != http.StatusNotFound {
		t.Fatal(runtime.Code)
	}
	if err = os.WriteFile(p, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := blobRequest(t, srv, "GET", sid, id, ""); got.Code != http.StatusConflict {
		t.Fatal(got.Code)
	}
}

func TestFilePreview_ReopenSessionLink(t *testing.T) {
	root := t.TempDir()
	srv := newFilePreviewTestServer(t, root)
	id := newPreviewSession(t, srv)
	file := filepath.Join(root, "example.html")
	if err := os.WriteFile(file, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	first := resolvePreview(t, srv, id, file)
	for _, route := range []string{first.BlobURL, strings.TrimSuffix(first.BlobURL, "blob") + "runtime/"} {
		if got := resolvePreview(t, srv, id, route); got.ResolvedPath != file {
			t.Fatal(got.ResolvedPath)
		}
	}
	reject := func(sessionID string) {
		if _, err := newFilePreviewAdapter(srv).Resolve(t.Context(), filePreviewH.ResolveInput{SessionID: sessionID, Path: first.BlobURL}); !errors.Is(err, filePreviewH.ErrNotFound) {
			t.Fatalf("wanted unavailable preview, got %v", err)
		}
	}
	reject(newPreviewSession(t, srv))
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	reject(id)
}

func TestFilePreview_WriteTextContentSavesAndKeepsHandleFresh(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plan.md")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	adapter := newFilePreviewAdapter(srv)
	preview := resolvePreview(t, srv, sessionID, path)
	if !preview.CanEdit {
		t.Fatal("writable markdown was not editable")
	}
	text, err := adapter.GetTextContent(context.Background(), sessionID, preview.PreviewID)
	if err != nil || text.Revision == "" {
		t.Fatalf("GetTextContent revision: %+v %v", text, err)
	}
	written, err := adapter.WriteTextContent(context.Background(), filePreviewH.WriteInput{
		SessionID: sessionID, PreviewID: preview.PreviewID, Content: "two\n", ExpectedRevision: text.Revision,
	})
	if err != nil {
		t.Fatalf("WriteTextContent: %v", err)
	}
	if written.Revision == "" || written.Revision == text.Revision || written.SizeBytes != 4 {
		t.Fatalf("write result = %+v", written)
	}
	disk, _ := os.ReadFile(path)
	if string(disk) != "two\n" {
		t.Fatalf("disk content = %q", disk)
	}
	after, err := adapter.GetTextContent(context.Background(), sessionID, preview.PreviewID)
	if err != nil || after.Content != "two\n" || after.Revision != written.Revision {
		t.Fatalf("GetTextContent after write = %+v %v", after, err)
	}
	if rec := blobRequest(t, srv, http.MethodGet, sessionID, preview.PreviewID, ""); rec.Code != http.StatusOK || rec.Body.String() != "two\n" {
		t.Fatalf("blob after write status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestFilePreview_WriteTextContentRejectsStaleRevision(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	adapter := newFilePreviewAdapter(srv)
	preview := resolvePreview(t, srv, sessionID, path)
	text, err := adapter.GetTextContent(context.Background(), sessionID, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = adapter.WriteTextContent(context.Background(), filePreviewH.WriteInput{
		SessionID: sessionID, PreviewID: preview.PreviewID, Content: "mine\n", ExpectedRevision: text.Revision,
	})
	if !errors.Is(err, filePreviewH.ErrStale) {
		t.Fatalf("stale save error = %v", err)
	}
	disk, _ := os.ReadFile(path)
	if string(disk) != "other\n" {
		t.Fatalf("conflicting save changed disk: %q", disk)
	}
}

func TestFilePreview_WriteTextContentRejectsReadOnlyAndNonText(t *testing.T) {
	root := t.TempDir()
	readOnly := filepath.Join(root, "locked.txt")
	if err := os.WriteFile(readOnly, []byte("locked\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(root, "shot.png")
	if err := os.WriteFile(image, []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newFilePreviewTestServer(t, root)
	sessionID := newPreviewSession(t, srv)
	adapter := newFilePreviewAdapter(srv)

	locked := resolvePreview(t, srv, sessionID, readOnly)
	if locked.CanEdit {
		t.Fatal("read-only file resolved editable")
	}
	if _, err := adapter.WriteTextContent(context.Background(), filePreviewH.WriteInput{SessionID: sessionID, PreviewID: locked.PreviewID, Content: "x", ExpectedRevision: filepreview.ContentRevision("locked\n")}); !errors.Is(err, filePreviewH.ErrPermissionDenied) {
		t.Fatalf("read-only save = %v", err)
	}
	unsupported := resolvePreview(t, srv, sessionID, image)
	if unsupported.CanEdit {
		t.Fatal("image resolved editable")
	}
	if _, err := adapter.WriteTextContent(context.Background(), filePreviewH.WriteInput{SessionID: sessionID, PreviewID: unsupported.PreviewID, Content: "x", ExpectedRevision: "r"}); !errors.Is(err, filePreviewH.ErrPermissionDenied) && !errors.Is(err, filePreviewH.ErrPreviewUnavailable) {
		t.Fatalf("non-text save = %v", err)
	}
}
