package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

// attachmentLedger fakes the quality worker over a real attachments directory so
// the routes are exercised against files on disk.
type attachmentLedger struct {
	dir    string
	calls  []string
	stdin  [][]byte
	meta   map[string]map[string]any
	failed map[string]*qualityWorkerError
}

func newAttachmentLedger(t *testing.T) *attachmentLedger {
	t.Helper()
	return &attachmentLedger{dir: t.TempDir(), meta: map[string]map[string]any{}, failed: map[string]*qualityWorkerError{}}
}

// store writes content under attachments/<id>/content and records its worker metadata.
func (l *attachmentLedger) store(t *testing.T, id, name, media, disposition string, content []byte) {
	t.Helper()
	dir := filepath.Join(l.dir, "attachments", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "content"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	l.meta[id] = map[string]any{"id": id, "name": name, "media_type": media, "disposition": disposition,
		"path": filepath.Join(dir, "content"), "size": len(content)}
}

func (l *attachmentLedger) worker(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
	l.calls = append(l.calls, strings.Join(args, " "))
	if input != nil {
		raw, _ := io.ReadAll(input)
		l.stdin = append(l.stdin, raw)
	}
	if failure := l.failed[args[0]]; failure != nil {
		return nil, failure
	}
	switch args[0] {
	case "attach":
		return []byte(`{"id":"` + strings.Repeat("a", 32) + `","media_type":"image/png"}`), nil
	case "attachment":
		if meta, ok := l.meta[args[1]]; ok {
			return json.Marshal(meta)
		}
		return nil, &qualityWorkerError{Code: qualityExitNotFound, Message: "attachment not found"}
	case "detach":
		return []byte(`{"deleted":true}`), nil
	case "create":
		return []byte(`{"id":"` + strings.Repeat("b", 32) + `"}`), nil
	}
	return nil, &qualityWorkerError{Code: qualityExitInvalid, Message: "unexpected " + args[0]}
}

func (l *attachmentLedger) handler() http.Handler {
	return reviewHandlerWithQuality(l.worker, rendererConfig{}, &qualitySupport{worker: l.worker, dir: l.dir}, nil)
}

type uploadPart struct {
	field, filename, contentType string
	body                         []byte
}

func multipartUpload(t *testing.T, parts ...uploadPart) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, part := range parts {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", `form-data; name="`+part.field+`"; filename="`+part.filename+`"`)
		if part.contentType != "" {
			header.Set("Content-Type", part.contentType)
		}
		w, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(part.body)
	}
	_ = writer.Close()
	return &body, writer.FormDataContentType()
}

func serve(handler http.Handler, method, path, contentType string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://localhost"+path, body)
	req.RemoteAddr = "127.0.0.1:12345"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

func TestAttachmentUploadSpoolsOneFilePartToTheWorker(t *testing.T) {
	ledger := newAttachmentLedger(t)
	edition := strings.Repeat("e", 64)
	body, contentType := multipartUpload(t, uploadPart{"file", "../shots/du\u202eck.png", "image/png", pngBytes})
	res := serve(ledger.handler(), "POST", "/api/quality/attachments?edition="+edition, contentType, body)
	if res.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", res.Code, res.Body)
	}
	sum := sha256.Sum256(pngBytes)
	want := "attach --edition " + edition + " --name=duck.png --media-type=image/png --sha256 " +
		hex.EncodeToString(sum[:]) + " --actor " + localActor
	if len(ledger.calls) != 1 || ledger.calls[0] != want {
		t.Fatalf("worker calls %q want %q", ledger.calls, want)
	}
	if !bytes.Equal(ledger.stdin[0], pngBytes) {
		t.Fatalf("worker received %d bytes, want the uploaded file", len(ledger.stdin[0]))
	}
}

func TestAttachmentUploadRejectsMalformedRequests(t *testing.T) {
	edition := strings.Repeat("e", 64)
	oversized := make([]byte, maxAttachmentBytes+1)
	for _, tc := range []struct {
		name, query string
		parts       []uploadPart
		contentType string
		want        int
	}{
		{"missing edition", "", []uploadPart{{"file", "a.png", "image/png", pngBytes}}, "", http.StatusBadRequest},
		{"extra query", "?edition=" + edition + "&actor=x", []uploadPart{{"file", "a.png", "", pngBytes}}, "", http.StatusBadRequest},
		{"json body", "?edition=" + edition, nil, "application/json", http.StatusUnsupportedMediaType},
		{"no file part", "?edition=" + edition, []uploadPart{{"note", "", "", []byte("hi")}}, "", http.StatusBadRequest},
		{"two file parts", "?edition=" + edition, []uploadPart{{"file", "a.png", "", pngBytes}, {"file", "b.png", "", pngBytes}}, "", http.StatusBadRequest},
		{"empty file", "?edition=" + edition, []uploadPart{{"file", "a.png", "", nil}}, "", http.StatusBadRequest},
		{"over 25 MB", "?edition=" + edition, []uploadPart{{"file", "a.bin", "", oversized}}, "", http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger := newAttachmentLedger(t)
			body, contentType := multipartUpload(t, tc.parts...)
			if tc.contentType != "" {
				contentType = tc.contentType
			}
			res := serve(ledger.handler(), "POST", "/api/quality/attachments"+tc.query, contentType, body)
			if res.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", res.Code, tc.want, res.Body)
			}
			if len(ledger.calls) != 0 {
				t.Fatalf("worker must not run for a rejected upload: %q", ledger.calls)
			}
		})
	}
}

func TestAttachmentUploadReportsTheWorkerReason(t *testing.T) {
	ledger := newAttachmentLedger(t)
	ledger.failed["attach"] = &qualityWorkerError{Code: qualityExitInvalid, Message: "attachment exceeds 26214400 bytes"}
	body, contentType := multipartUpload(t, uploadPart{"file", "a.png", "", pngBytes})
	res := serve(ledger.handler(), "POST", "/api/quality/attachments?edition="+strings.Repeat("e", 64), contentType, body)
	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "attachment exceeds 26214400 bytes") {
		t.Fatalf("status=%d body=%s", res.Code, res.Body)
	}
}

func TestAttachmentServingHeaders(t *testing.T) {
	ledger := newAttachmentLedger(t)
	image, page, svg, text := strings.Repeat("1", 32), strings.Repeat("2", 32), strings.Repeat("3", 32), strings.Repeat("4", 32)
	ledger.store(t, image, "duck crop.png", "image/png", "inline", pngBytes)
	// The ledger policy never marks these inline; the HTTP floor refuses even if it did.
	ledger.store(t, page, "page.html", "text/html", "inline", []byte("<script>alert(1)</script>"))
	ledger.store(t, svg, "a.svg", "image/svg+xml", "inline", []byte("<svg/>"))
	ledger.store(t, text, "notes.txt", "text/plain", "inline", []byte("plain words"))
	for _, tc := range []struct {
		id, contentType, disposition string
	}{
		{image, "image/png", `inline; filename="duck crop.png"`},
		{page, "text/html; charset=utf-8", `attachment; filename=page.html`},
		{svg, "image/svg+xml", `attachment; filename=a.svg`},
		{text, "text/plain; charset=utf-8", `inline; filename=notes.txt`},
	} {
		res := serve(ledger.handler(), "GET", "/api/quality/attachments/"+tc.id, "", nil)
		if res.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", tc.id, res.Code, res.Body)
		}
		for header, want := range map[string]string{
			"Content-Type":            tc.contentType,
			"Content-Disposition":     tc.disposition,
			"X-Content-Type-Options":  "nosniff",
			"Content-Security-Policy": "sandbox; default-src 'none'",
		} {
			if got := res.Header().Get(header); got != want {
				t.Fatalf("%s %s=%q want %q", tc.id, header, got, want)
			}
		}
	}
	res := serve(ledger.handler(), "GET", "/api/quality/attachments/"+image, "", nil)
	if !bytes.Equal(res.Body.Bytes(), pngBytes) {
		t.Fatalf("served %d bytes, want the stored file", res.Body.Len())
	}
}

func TestAttachmentServingRefusesPathsOutsideTheAttachmentDirectory(t *testing.T) {
	ledger := newAttachmentLedger(t)
	id, other := strings.Repeat("5", 32), strings.Repeat("6", 32)
	ledger.store(t, id, "a.png", "image/png", "inline", pngBytes)
	ledger.store(t, other, "b.png", "image/png", "inline", pngBytes)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ledger.dir, "attachments", id, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, link, ledger.meta[other]["path"].(string), "relative/content"} {
		ledger.meta[id]["path"] = path
		if res := serve(ledger.handler(), "GET", "/api/quality/attachments/"+id, "", nil); res.Code != http.StatusNotFound {
			t.Fatalf("path %s status=%d want 404", path, res.Code)
		}
	}
	for _, path := range []string{"/api/quality/attachments/not-an-id", "/api/quality/attachments/" + strings.Repeat("7", 32)} {
		if res := serve(ledger.handler(), "GET", path, "", nil); res.Code != http.StatusNotFound {
			t.Fatalf("%s status=%d want 404", path, res.Code)
		}
	}
}

func TestAttachmentDeleteMapsWorkerOutcomes(t *testing.T) {
	id := strings.Repeat("8", 32)
	for _, tc := range []struct {
		name    string
		failure *qualityWorkerError
		want    int
	}{
		{"unreferenced", nil, http.StatusNoContent},
		{"referenced", &qualityWorkerError{Code: qualityExitConflict, Message: "attachment is referenced by finding(s): x"}, http.StatusConflict},
		{"missing", &qualityWorkerError{Code: qualityExitNotFound, Message: "attachment not found"}, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger := newAttachmentLedger(t)
			if tc.failure != nil {
				ledger.failed["detach"] = tc.failure
			}
			res := serve(ledger.handler(), "DELETE", "/api/quality/attachments/"+id, "", nil)
			if res.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", res.Code, tc.want, res.Body)
			}
			if tc.failure != nil && !strings.Contains(res.Body.String(), tc.failure.Message) {
				t.Fatalf("body %q lacks worker reason %q", res.Body, tc.failure.Message)
			}
			if len(ledger.calls) != 1 || ledger.calls[0] != "detach "+id {
				t.Fatalf("worker calls %q", ledger.calls)
			}
		})
	}
}

func TestFindingCreateReportsValidationReason(t *testing.T) {
	ledger := newAttachmentLedger(t)
	ledger.failed["create"] = &qualityWorkerError{Code: qualityExitInvalid, Message: "marks[0].region must stay inside the image"}
	body := `{"edition_id":"` + strings.Repeat("e", 64) + `","marks":[{"type":"cover","cover":"v1"}]}`
	res := serve(ledger.handler(), "POST", "/api/quality/findings", "application/json", strings.NewReader(body))
	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), "marks[0].region must stay inside the image") {
		t.Fatalf("status=%d body=%s", res.Code, res.Body)
	}
}

func TestSanitizeAttachmentName(t *testing.T) {
	long := strings.Repeat("a", 300) + ".png"
	for input, want := range map[string]string{
		`C:\Users\me\photo.jpg`:   "photo.jpg",
		"../../etc/passwd":        "passwd",
		"bad\x00\x1b[31mname.txt": "bad[31mname.txt",
		"rtl\u202egnp.exe":        "rtlgnp.exe",
		"  ..  ":                  "attachment",
		long:                      strings.Repeat("a", 196) + ".png",
	} {
		if got := sanitizeAttachmentName(input); got != want {
			t.Fatalf("sanitizeAttachmentName(%q)=%q want %q", input, got, want)
		}
	}
}
