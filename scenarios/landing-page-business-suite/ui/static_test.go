package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func staticFixture(t *testing.T) http.Handler {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{
		"index.html":                             "<head></head>",
		"assets/index-Ab12_-9z.js":               strings.Repeat("const a = 1;\n", 400),
		"pieces/vega-28b223766c4efc9e/vega.css":  strings.Repeat(".a{color:red}\n", 400),
		"pieces/vega-28b223766c4efc9e/small.css": ".a{}",
		"public/logo.webp":                       strings.Repeat("x", 4000),
		"llms.txt":                               strings.Repeat("words ", 400),
	} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return newUIHandler(root, http.NotFoundHandler())
}

func TestStaticFilesCacheAndCompress(t *testing.T) {
	handler := staticFixture(t)
	for _, test := range []struct {
		path, accept, rangeHeader, cache, encoding string
	}{
		{"/assets/index-Ab12_-9z.js", "gzip, br", "", "public, max-age=31536000, immutable", "gzip"},
		{"/pieces/vega-28b223766c4efc9e/vega.css", "gzip", "", "public, max-age=31536000, immutable", "gzip"},
		{"/pieces/vega-28b223766c4efc9e/vega.css", "", "", "public, max-age=31536000, immutable", ""},
		{"/pieces/vega-28b223766c4efc9e/vega.css", "gzip;q=0", "", "public, max-age=31536000, immutable", ""},
		{"/pieces/vega-28b223766c4efc9e/vega.css", "gzip", "bytes=0-9", "public, max-age=31536000, immutable", ""},
		{"/pieces/vega-28b223766c4efc9e/small.css", "gzip", "", "public, max-age=31536000, immutable", ""},
		{"/public/logo.webp", "gzip", "", "no-cache", ""},
		{"/llms.txt", "gzip", "", "no-cache", "gzip"},
	} {
		request := httptest.NewRequest(http.MethodGet, test.path, nil)
		request.Header.Set("Accept-Encoding", test.accept)
		if test.rangeHeader != "" {
			request.Header.Set("Range", test.rangeHeader)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK && response.Code != http.StatusPartialContent {
			t.Fatalf("%s: status %d", test.path, response.Code)
		}
		if got := response.Header().Get("Cache-Control"); got != test.cache {
			t.Errorf("%s: cache %q, want %q", test.path, got, test.cache)
		}
		if got := response.Header().Get("Content-Encoding"); got != test.encoding {
			t.Errorf("%s (%q): encoding %q, want %q", test.path, test.accept, got, test.encoding)
		}
	}
}

func TestCompressedBodyIsTheFile(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/llms.txt", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	response := httptest.NewRecorder()
	staticFixture(t).ServeHTTP(response, request)
	reader, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(reader)
	if err != nil || string(body) != strings.Repeat("words ", 400) {
		t.Fatalf("unexpected body (%d bytes): %v", len(body), err)
	}
}

func TestEntryDocumentIsNeverStale(t *testing.T) {
	for _, page := range []string{"/", "/download", "/pricing", "/apps/worlds"} {
		response := httptest.NewRecorder()
		staticFixture(t).ServeHTTP(response, httptest.NewRequest(http.MethodGet, page, nil))
		if response.Code != http.StatusOK {
			t.Errorf("%s: status %d", page, response.Code)
		}
		if got := response.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: cache %q, want no-cache", page, got)
		}
	}
}
