package sourcebundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMaterializeVerifiesFrozenReleaseBeforeExtracting(t *testing.T) {
	archive := sourceArchive(t, false)
	sum := sha256.Sum256(archive)
	release := fmt.Sprintf("%064x", 42)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/releases/"+release+"/bundle" || r.Header.Get("Authorization") != "Bearer injected" {
			t.Errorf("request path/auth = %q/%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("X-Release-Digest", release)
		w.Header().Set("X-Source-Commit", "candidate-commit")
		w.Header().Set("X-Source-Snapshot", "snapshot-1")
		w.Header().Set("X-Source-Content-Manifest-SHA256", fmt.Sprintf("%064x", 9))
		w.Header().Set("X-Source-Dirty", "false")
		w.Header().Set("X-Artifact-Expected-Size-Bytes", fmt.Sprint(len(archive)))
		w.Header().Set("Trailer", "X-Artifact-SHA256, X-Artifact-Size-Bytes, X-Artifact-Verified")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
		w.Header().Set("X-Artifact-SHA256", hex.EncodeToString(sum[:]))
		w.Header().Set("X-Artifact-Size-Bytes", fmt.Sprint(len(archive)))
		w.Header().Set("X-Artifact-Verified", "true")
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, Authorization: func(context.Context) (string, error) { return "Bearer injected", nil }}
	destination := t.TempDir()
	identity, err := client.Materialize(context.Background(), release, "candidate-commit", destination)
	if err != nil {
		t.Fatal(err)
	}
	if identity.ReleaseDigest != release || identity.Commit != "candidate-commit" || identity.Dirty {
		t.Fatalf("source identity = %+v", identity)
	}
	if _, err := os.Stat(filepath.Join(destination, "scenarios", "landing-page-business-suite", "scripts", "qualify-journeys.sh")); err != nil {
		t.Fatal(err)
	}
}

func TestMaterializeFailsClosedOnIdentityOrVerificationMismatch(t *testing.T) {
	archive := sourceArchive(t, false)
	for _, tc := range []struct{ name, commit, verified string }{
		{name: "commit mismatch", commit: "other-commit", verified: "true"},
		{name: "unverified trailer", commit: "candidate-commit", verified: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sum := sha256.Sum256(archive)
			release := fmt.Sprintf("%064x", 42)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Release-Digest", release)
				w.Header().Set("X-Source-Commit", tc.commit)
				w.Header().Set("X-Source-Snapshot", "snapshot")
				w.Header().Set("X-Source-Content-Manifest-SHA256", fmt.Sprintf("%064x", 9))
				w.Header().Set("X-Source-Dirty", "false")
				w.Header().Set("X-Artifact-Expected-Size-Bytes", fmt.Sprint(len(archive)))
				w.Header().Set("Trailer", "X-Artifact-SHA256, X-Artifact-Size-Bytes, X-Artifact-Verified")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(archive)
				w.Header().Set("X-Artifact-SHA256", hex.EncodeToString(sum[:]))
				w.Header().Set("X-Artifact-Size-Bytes", fmt.Sprint(len(archive)))
				w.Header().Set("X-Artifact-Verified", tc.verified)
			}))
			defer server.Close()
			destination := filepath.Join(t.TempDir(), "tree")
			client := &Client{BaseURL: server.URL, Authorization: func(context.Context) (string, error) { return "token", nil }}
			if _, err := client.Materialize(context.Background(), release, "candidate-commit", destination); err == nil {
				t.Fatal("mismatched owner source accepted")
			}
			if _, err := os.Stat(filepath.Join(destination, "scenarios")); !os.IsNotExist(err) {
				t.Fatalf("failed verification extracted source: %v", err)
			}
		})
	}
}

func TestMaterializeRejectsUnsafeArchivePaths(t *testing.T) {
	archive := sourceArchive(t, true)
	sum := sha256.Sum256(archive)
	release := fmt.Sprintf("%064x", 42)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Release-Digest", release)
		w.Header().Set("X-Source-Commit", "candidate-commit")
		w.Header().Set("X-Source-Snapshot", "snapshot")
		w.Header().Set("X-Source-Content-Manifest-SHA256", fmt.Sprintf("%064x", 9))
		w.Header().Set("X-Source-Dirty", "false")
		w.Header().Set("X-Artifact-Expected-Size-Bytes", fmt.Sprint(len(archive)))
		w.Header().Set("Trailer", "X-Artifact-SHA256, X-Artifact-Size-Bytes, X-Artifact-Verified")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
		w.Header().Set("X-Artifact-SHA256", hex.EncodeToString(sum[:]))
		w.Header().Set("X-Artifact-Size-Bytes", fmt.Sprint(len(archive)))
		w.Header().Set("X-Artifact-Verified", "true")
	}))
	defer server.Close()
	parent := t.TempDir()
	destination := filepath.Join(parent, "tree")
	client := &Client{BaseURL: server.URL, Authorization: func(context.Context) (string, error) { return "token", nil }}
	if _, err := client.Materialize(context.Background(), release, "candidate-commit", destination); err == nil {
		t.Fatal("unsafe archive accepted")
	}
	if _, err := os.Stat(filepath.Join(parent, "escape")); !os.IsNotExist(err) {
		t.Fatalf("archive escaped staging tree: %v", err)
	}
}

func sourceArchive(t *testing.T, escape bool) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	entries := []struct{ name, body string }{{"scenarios/landing-page-business-suite/scripts/qualify-journeys.sh", "#!/bin/sh\n"}}
	if escape {
		entries = append(entries, struct{ name, body string }{"../escape", "no"})
	}
	for _, entry := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: entry.name, Mode: 0o644, Size: int64(len(entry.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
