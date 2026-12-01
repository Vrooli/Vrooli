package resources

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
)

func TestComposeURLStepForwardsExactAndExpandedLimits(t *testing.T) {
	var archive bytes.Buffer
	zipper := gzip.NewWriter(&archive)
	writer := tar.NewWriter(zipper)
	payload := strings.Repeat("p", 2048)
	if err := writer.WriteHeader(&tar.Header{Name: "payload.txt", Mode: 0o600, Size: int64(len(payload)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipper.Close(); err != nil {
		t.Fatal(err)
	}
	raw := archive.Bytes()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(raw) }))
	defer server.Close()
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))

	for _, tc := range []struct {
		name     string
		expanded int64
		entries  int64
		wantErr  string
	}{
		{name: "accept exact bounded input", expanded: int64(len(payload)), entries: 1},
		{name: "reject expanded overflow", expanded: int64(len(payload) - 1), entries: 1, wantErr: "expanded size exceeds"},
		{name: "reject missing entry bound", expanded: int64(len(payload)), entries: 0, wantErr: "max entries"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "tree")
			if err := os.MkdirAll(dest, 0o700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(dest, "keep")
			if err := os.WriteFile(marker, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			step := binaryfetch.ComposeStep{Role: "runtime", Kind: "url", Dest: "runtime", URL: server.URL, SHA256: digest, Archive: "tar.gz", DownloadBytes: int64(len(raw)), MaxExpandedBytes: tc.expanded, MaxEntries: tc.entries}
			err := composeManagedServiceStep(context.Background(), step, t.TempDir(), dest)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				if data, err := os.ReadFile(filepath.Join(dest, "payload.txt")); err != nil || string(data) != payload {
					t.Fatalf("composed payload=%q err=%v", data, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("compose error=%v want %q", err, tc.wantErr)
			}
			if data, err := os.ReadFile(marker); err != nil || string(data) != "old" {
				t.Fatalf("failed compose changed destination marker: %q %v", data, err)
			}
		})
	}
}
