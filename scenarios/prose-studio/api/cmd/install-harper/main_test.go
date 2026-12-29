package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"prose-studio/internal/harper"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func makeArchive(t *testing.T, name, data string, kind byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	if err := w.WriteHeader(&tar.Header{Name: name, Typeflag: kind, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallVerifiesBeforeReplacingAndReusesOffline(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	release, dest, err := harper.Managed()
	if err != nil {
		t.Skip(err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		t.Fatal(err)
	}
	checker := func(version string) string {
		return "#!/bin/sh\n[ \"$1\" = --version ] || exit 2\necho harper-cli " + version + "\n"
	}
	old := checker("1.0")
	if err := os.WriteFile(dest, []byte(old), 0700); err != nil {
		t.Fatal(err)
	}
	var body []byte
	calls := 0
	client := &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "github.com" || !strings.HasSuffix(r.URL.Path, "/v"+harper.Version+"/harper-cli-"+release.Target+".tar.gz") {
			t.Fatalf("unexpected release URL %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}
	valid := makeArchive(t, harper.Name, checker(harper.Version), tar.TypeReg)
	for _, tt := range []struct {
		name     string
		data     []byte
		expected string
	}{
		{"checksum", valid, "SHA-256"},
		{"different version", makeArchive(t, harper.Name, checker("4.5.6"), tar.TypeReg), "did not report"},
		{"symlink", makeArchive(t, harper.Name, "", tar.TypeSymlink), "regular"},
		{"traversal", makeArchive(t, "../"+harper.Name, checker(harper.Version), tar.TypeReg), "missing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body = tt.data
			if tt.name != "checksum" {
				release.SHA256 = fmt.Sprintf("%x", sha256.Sum256(body))
			}
			if err := install(context.Background(), client, release, dest); err == nil || !strings.Contains(err.Error(), tt.expected) {
				t.Fatalf("install returned %v", err)
			}
			if got, err := os.ReadFile(dest); err != nil || string(got) != old {
				t.Fatalf("old version changed on failure: %q, %v", got, err)
			}
		})
	}
	body = valid
	release.SHA256 = fmt.Sprintf("%x", sha256.Sum256(body))
	for range 2 {
		if err := install(context.Background(), client, release, dest); err != nil {
			t.Fatal(err)
		}
		if got := harper.Binary(); got != dest || !hasVersion(context.Background(), got) {
			t.Fatal("installed checker was not selected")
		}
	}
	if calls != 5 {
		t.Fatalf("unexpected download count %d, offline repeat should reuse existing file", calls)
	}
	files, err := os.ReadDir(filepath.Dir(dest))
	if err != nil || len(files) != 1 {
		t.Fatalf("staging debris %v, %v", files, err)
	}
}
