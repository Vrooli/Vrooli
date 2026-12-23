package studio

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPreviewFileRanges(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "cut.mp4", "0123456789")
	for _, tc := range []struct {
		method, request string
		code            int
		span, body      string
	}{
		{"GET", "bytes=3-6", 206, "bytes 3-6/10", "3456"},
		{"GET", "bytes=-2", 206, "bytes 8-9/10", "89"},
		{"GET", "bytes=20-", 416, "bytes */10", ""},
		{"GET", "", 200, "", "0123456789"},
		{"HEAD", "", 200, "", ""},
	} {
		r := httptest.NewRequest(tc.method, "/preview/film/cut.mp4", nil)
		if tc.request != "" {
			r.Header.Set("Range", tc.request)
		}
		w := httptest.NewRecorder()
		writeFileResponse(w, r, filepath.Join(dir, "cut.mp4"))
		if w.Code != tc.code || w.Header().Get("Content-Range") != tc.span || (tc.code != http.StatusRequestedRangeNotSatisfiable && w.Body.String() != tc.body) {
			t.Errorf("%s %s returned %d, %v, %q", tc.method, tc.request, w.Code, w.Header(), w.Body.String())
		}
	}
}
