package binaryfetch

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sha256hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestDownloadExactEnforcesSizeChecksumAndNoOverwrite(t *testing.T) {
	ctx := context.Background()
	body := []byte("pinned data")
	for _, tc := range []struct {
		name string
		size int64
		sum  string
		want string
	}{
		{"exact", int64(len(body)), sha256hex(body), ""},
		{"short", int64(len(body)) + 1, sha256hex(body), "of 12 bytes"},
		{"oversized", int64(len(body)) - 1, sha256hex(body), "exceeds 10 bytes"},
		{"checksum", int64(len(body)), sha256hex([]byte("other")), "checksum mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.(http.Flusher).Flush() // Force streamed, unknown content length.
				_, _ = w.Write(body)
			}))
			defer server.Close()
			dir := t.TempDir()
			path := filepath.Join(dir, "input")
			target := Target{URL: server.URL, SHA256: tc.sum}
			err := DownloadExact(ctx, target, path, tc.size)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("DownloadExact error = %v, want %q", err, tc.want)
				}
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 0 {
					t.Fatalf("failed download left files: %v, %v", entries, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := DownloadExact(ctx, target, path, tc.size); !errors.Is(err, os.ErrExist) {
				t.Fatalf("second download error = %v, want destination conflict", err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != "original" {
				t.Fatalf("existing data = %q, err = %v", got, err)
			}
		})
	}
}

func TestFetchTreeUsesExactCompressedAndExpandedBounds(t *testing.T) {
	// Bounded extraction must work without access to the host temp directory.
	scratch := t.TempDir()
	archivePath := writeTarGz(t, []tarEntry{{hdr: tar.Header{Name: "payload.txt"}, body: strings.Repeat("x", 128)}, {hdr: tar.Header{Name: "meta.txt"}, body: "y"}})
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(raw) }))
	defer server.Close()
	t.Setenv("TMPDIR", filepath.Join(scratch, "absent"))
	t.Setenv("TEMP", filepath.Join(scratch, "absent"))
	t.Setenv("TMP", filepath.Join(scratch, "absent"))
	for _, tc := range []struct {
		name                    string
		size, expanded, entries int64
		want                    string
	}{
		{name: "exact", size: int64(len(raw)), expanded: 129, entries: 2},
		{name: "compressed_mismatch", size: int64(len(raw)) + 1, expanded: 129, entries: 2, want: "expected"},
		{name: "expanded_limit", size: int64(len(raw)), expanded: 128, entries: 2, want: "expanded size exceeds"},
		{name: "entry_limit", size: int64(len(raw)), expanded: 129, entries: 1, want: "exceeds 1 entries"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := filepath.Join(scratch, tc.name, "tree")
			if err := os.MkdirAll(dest, 0755); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(dest, "kept")
			if err := os.WriteFile(marker, []byte("old"), 0644); err != nil {
				t.Fatal(err)
			}
			err := FetchTree(context.Background(), Target{URL: server.URL, SHA256: sha256hex(raw), Archive: "tar.gz", DownloadBytes: tc.size, MaxExpandedBytes: tc.expanded, MaxEntries: tc.entries}, dest, nil)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(dest, "payload.txt")); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v want %q", err, tc.want)
			}
			if got, err := os.ReadFile(marker); err != nil || string(got) != "old" {
				t.Fatalf("failed archive changed destination: %q, %v", got, err)
			}
		})
	}
}

func TestDownloadExactPreservesGzipArtifactBytes(t *testing.T) {
	plain := bytes.Repeat([]byte("Ubuntu source delta fixture\n"), 256)
	var compressed bytes.Buffer
	encoder := gzip.NewWriter(&compressed)
	if _, err := encoder.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	raw := compressed.Bytes()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantEncoding := "identity"
		if r.URL.Path == "/control" {
			wantEncoding = "gzip"
		}
		if got := r.Header.Get("Accept-Encoding"); got != wantEncoding {
			t.Errorf("Accept-Encoding = %q, want %q", got, wantEncoding)
		}
		// Ubuntu Snapshot labels the .diff.gz itself as HTTP gzip, even when
		// the client requested identity.
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	useAuthClient(t, server.Client())

	ordinary, err := downloadResponse(t.Context(), server.URL+"/control", nil)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(ordinary.Body)
	ordinary.Body.Close()
	if err != nil || !ordinary.Uncompressed || ordinary.ContentLength != -1 || !bytes.Equal(decoded, plain) {
		t.Fatalf("ordinary transport failed to reproduce transparent decoding: bytes=%d uncompressed=%t length=%d error=%v",
			len(decoded), ordinary.Uncompressed, ordinary.ContentLength, err)
	}

	path := filepath.Join(t.TempDir(), "source.diff.gz")
	spec := Target{URL: server.URL + "/exact", SHA256: sha256hex(raw)}
	if err := DownloadExact(t.Context(), spec, path, int64(len(raw))); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("staged bytes do not match upstream gzip: bytes=%d error=%v", len(got), err)
	}
	decodedPath := filepath.Join(t.TempDir(), "decoded.diff")
	spec.SHA256 = sha256hex(plain)
	if err := DownloadExact(t.Context(), spec, decodedPath, int64(len(plain))); err == nil {
		t.Fatal("accepted decoded bytes instead of the exact upstream artifact")
	}
	if _, err := os.Lstat(decodedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("decoded output published: %v", err)
	}
}

// bigBinary returns a payload comfortably above the size floor that does not
// sniff as HTML (leading ELF-ish bytes).
func bigBinary() []byte {
	body := append([]byte{0x7f, 'E', 'L', 'F'}, bytes.Repeat([]byte{0x42}, 4096)...)
	return body
}

func serve(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestVerifyURLChecksResponseBody(t *testing.T) {
	body := bigBinary()
	srv := serve(t, body)
	defer srv.Close()

	old := HTTPClient
	HTTPClient = srv.Client()
	t.Cleanup(func() { HTTPClient = old })
	if err := VerifyURL(context.Background(), srv.URL, sha256hex(body)); err != nil {
		t.Fatalf("VerifyURL() error = %v", err)
	}
	if err := VerifyURL(context.Background(), srv.URL, sha256hex([]byte("different"))); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("VerifyURL() error = %v, want checksum mismatch", err)
	}
}

func TestFetchRawHappyPath(t *testing.T) {
	body := bigBinary()
	srv := serve(t, body)
	dest := t.TempDir()

	var stages []Stage
	path, err := Fetch(context.Background(), Target{
		Name:   "mytool",
		URL:    srv.URL,
		SHA256: sha256hex(body),
	}, dest, func(p Progress) { stages = append(stages, p.Stage) })
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if path != filepath.Join(dest, "mytool") {
		t.Fatalf("path = %q", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read installed: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("installed bytes differ")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("installed binary is not executable: %v", info.Mode())
	}
	// Progress should report downloading then installing.
	if len(stages) == 0 || stages[0] != StageDownloading {
		t.Fatalf("expected downloading first, got %v", stages)
	}
}

func TestFetchChecksumMismatch(t *testing.T) {
	body := bigBinary()
	srv := serve(t, body)
	_, err := Fetch(context.Background(), Target{
		Name:   "mytool",
		URL:    srv.URL,
		SHA256: sha256hex([]byte("different")),
	}, t.TempDir(), nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("err = %v, want ErrChecksumMismatch", err)
	}
}

func TestFetchRejectsHTML(t *testing.T) {
	body := []byte("<!DOCTYPE html><html><head><title>Release</title></head><body>page</body></html>" + strings.Repeat(" ", 2000))
	srv := serve(t, body)
	_, err := Fetch(context.Background(), Target{
		Name:   "mytool",
		URL:    srv.URL,
		SHA256: sha256hex(body),
	}, t.TempDir(), nil)
	if !errors.Is(err, ErrLooksLikeHTML) {
		t.Fatalf("err = %v, want ErrLooksLikeHTML", err)
	}
}

func TestFetchRejectsTooSmall(t *testing.T) {
	body := []byte{0x7f, 'E', 'L', 'F', 0x01}
	srv := serve(t, body)
	_, err := Fetch(context.Background(), Target{
		Name:   "mytool",
		URL:    srv.URL,
		SHA256: sha256hex(body),
	}, t.TempDir(), nil)
	if !errors.Is(err, ErrTooSmall) {
		t.Fatalf("err = %v, want ErrTooSmall", err)
	}
}

func TestFetchTarGzExtract(t *testing.T) {
	bin := bigBinary()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "build/bin/sd", Mode: 0o755, Size: int64(len(bin)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write(bin)
	tw.Close()
	gz.Close()
	archive := buf.Bytes()

	srv := serve(t, archive)
	dest := t.TempDir()
	path, err := Fetch(context.Background(), Target{
		Name:    "sd",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "tar.gz",
		BinPath: "build/bin/sd",
	}, dest, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, bin) {
		t.Fatalf("extracted bytes differ")
	}
}

func TestFetchTarBzip2Extract(t *testing.T) {
	// This embedded tar.bz2 fixture contains one executable entry larger than
	// binaryfetch's minimum artifact-size floor. Keeping it embedded tests the
	// archive contract without depending on a host bzip2 command during package
	// tests.
	archiveFixture, fixtureErr := base64.StdEncoding.DecodeString("QlpoOTFBWSZTWXi7EJoAAe7/////////////////////////////////////////////wAL8AAACTAATAAEwAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAASYACYAAmAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAACTAATAAEwAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAACqoiMiaNNNPVPUYg9I0aHqPUbQDTUeieoMmCaZBkD1GT0jTaA0E0DCMRkDDUwmAgNMgyNGRpoGgAGgZMBMTCaDTaJmSelTSzyJAggq5IgEMEFkiWumn5ZaZisR0CBWREVoQxhLitiLMCUFcEyK6JA5ATQ5EckK8K+LAOTHKDlRywmxYRy45gWIcyOaFjHNib5wc6Jwc8OfE6OgHQiyCeFlFmGHtApL9ZxaxhJmdQSIUCjiQKAUMlQwiJahEoRabbGFsiRxHiiPK9EIwtw6QUQ6UdMOnHUC3i4DqRcRchcxdBdR1Quw6sXcXgdYOtHXDrxeReh2A7EdkOzHaCw0YnB2o7YXsXwduKQX0StN3IoKWGfoBSQ90Ib+L/SjA4KiEsMPgxWowlo4wgw0WmFZEnhhJylvEjC1EmIortcxAkos1iZQTUMiG4xBXpcRh3YxQ7wd6O+HfjwBixjBjRjh4I8IY8ZAZEeGPEGSGTHijxh448geSMoMqMsMuKceUMwMyM0M2PLGcGdGeGfGgGhGiHmDzR5w88egPRGjHpDSDSj0x6g9UesNMNOPXHsDUD2R7Q1I1Q9se4NWPdGsHvD3x8A+EfENaPjHyD5R8w+cfQPpH1D6x9g+0fcPvGuH4D8R+Q/MfoNeNgP1GxGyGzG0G1G2G3H7DcDcjdD9xuxvBvRvh/A34/kf0P7H+DgD/RwRT1AyQ4Q4Y/4cQcUVIlEEEFUKocYf+KsccXckU4UJB4uxCa")
	if fixtureErr != nil {
		t.Fatal(fixtureErr)
	}
	archive := archiveFixture
	srv := serve(t, archive)
	path, err := Fetch(context.Background(), Target{
		Name:    "tool",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "tar.bz2",
		BinPath: "bin/tool",
	}, t.TempDir(), nil)
	if err != nil {
		t.Fatalf("Fetch tar.bz2: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2073 || string(got[:25]) != "portable-sherpa-artifact-" {
		t.Fatalf("extracted length/prefix = %d/%q", len(got), string(got[:min(len(got), 25)]))
	}
}

func TestFetchZipExtractSingleFile(t *testing.T) {
	bin := bigBinary()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("realesrgan")
	w.Write(bin)
	zw.Close()
	archive := buf.Bytes()

	srv := serve(t, archive)
	dest := t.TempDir()
	// binPath omitted: single regular file should be selected automatically.
	path, err := Fetch(context.Background(), Target{
		Name:    "realesrgan-ncnn-vulkan",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "zip",
	}, dest, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, bin) {
		t.Fatalf("extracted bytes differ")
	}
}

func TestFetchArchiveMissingBinPath(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"a", "b"} {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: 4, Typeflag: tar.TypeReg})
		tw.Write([]byte("data"))
	}
	tw.Close()
	gz.Close()
	archive := buf.Bytes()

	srv := serve(t, archive)
	_, err := Fetch(context.Background(), Target{
		Name:    "x",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "tar.gz",
		BinPath: "does-not-exist",
	}, t.TempDir(), nil)
	if !errors.Is(err, ErrNoBinaryInArchive) {
		t.Fatalf("err = %v, want ErrNoBinaryInArchive", err)
	}
}

// zipTree builds a zip whose entries are the given name->bytes map.
func zipTree(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFetchDirHappyPath(t *testing.T) {
	bin := bigBinary()
	lib := bigBinary()
	archive := zipTree(t, map[string][]byte{
		"sd-cli":                 bin,
		"libstable-diffusion.so": lib,
		"README.txt":             bytes.Repeat([]byte("x"), 64),
	})
	srv := serve(t, archive)
	optDir := filepath.Join(t.TempDir(), "opt", "sd")
	// Seed a stale file to prove optDir is cleaned/replaced on (re)install.
	if err := os.MkdirAll(optDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(optDir, "stale"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	entry, err := FetchDir(context.Background(), Target{
		Name:    "sd",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "zip",
		Layout:  "dir",
		BinPath: "sd-cli",
	}, optDir, nil)
	if err != nil {
		t.Fatalf("FetchDir: %v", err)
	}
	if entry != filepath.Join(optDir, "sd-cli") {
		t.Fatalf("entry = %q", entry)
	}
	// All archive members present; stale file gone.
	for _, name := range []string{"sd-cli", "libstable-diffusion.so", "README.txt"} {
		if _, statErr := os.Stat(filepath.Join(optDir, name)); statErr != nil {
			t.Fatalf("expected %q extracted: %v", name, statErr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(optDir, "stale")); statErr == nil {
		t.Fatalf("stale file should have been removed on reinstall")
	}
	info, _ := os.Stat(entry)
	if info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("entry binary not executable: %v", info.Mode())
	}
}

func TestFetchDirRejectsTraversal(t *testing.T) {
	// A zip entry escaping the extract dir via ../ must be refused.
	archive := zipTree(t, map[string][]byte{
		"sd-cli":        bigBinary(),
		"../escape.txt": []byte("pwned"),
	})
	srv := serve(t, archive)
	optDir := filepath.Join(t.TempDir(), "opt", "sd")
	_, err := FetchDir(context.Background(), Target{
		Name:    "sd",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "zip",
		Layout:  "dir",
		BinPath: "sd-cli",
	}, optDir, nil)
	if err == nil || !strings.Contains(err.Error(), "escapes extract dir") {
		t.Fatalf("err = %v, want traversal rejection", err)
	}
}

func TestExtractTarPreservesHardlinksAndRejectsUnknownEntries(t *testing.T) {
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	entries := []struct {
		name, link string
		typ        byte
		body       string
	}{
		{"bin", "", tar.TypeDir, ""},
		{"bin/tool", "", tar.TypeReg, "portable"},
		{"bin/tool-copy", "bin/tool", tar.TypeLink, ""},
		{"bin/tool-link", "bin/tool", tar.TypeSymlink, ""},
	}
	for _, entry := range entries {
		hdr := &tar.Header{Name: entry.name, Linkname: entry.link, Typeflag: entry.typ, Mode: 0o755, Size: int64(len(entry.body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if entry.body != "" {
			if _, err := tw.Write([]byte(entry.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := extractAllTarReader(tar.NewReader(bytes.NewReader(archive.Bytes())), dest); err != nil {
		t.Fatalf("extract: %v", err)
	}
	original, err := os.Stat(filepath.Join(dest, "bin/tool"))
	if err != nil {
		t.Fatal(err)
	}
	copyInfo, err := os.Stat(filepath.Join(dest, "bin/tool-copy"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(original, copyInfo) {
		t.Fatal("hardlink was extracted as an independent file")
	}
	if target, err := os.Readlink(filepath.Join(dest, "bin/tool-link")); err != nil || target != "bin/tool" {
		t.Fatalf("symlink = %q, %v", target, err)
	}

	var unknown bytes.Buffer
	unknownWriter := tar.NewWriter(&unknown)
	if err := unknownWriter.WriteHeader(&tar.Header{Name: "device", Typeflag: tar.TypeChar, Mode: 0o600}); err != nil {
		t.Fatal(err)
	}
	if err := unknownWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := extractAllTarReader(tar.NewReader(bytes.NewReader(unknown.Bytes())), t.TempDir()); err == nil || !strings.Contains(err.Error(), "unsupported tar entry type") {
		t.Fatalf("unknown entry error = %v", err)
	}
}

func TestFetchDirChecksumMismatch(t *testing.T) {
	archive := zipTree(t, map[string][]byte{"sd-cli": bigBinary()})
	srv := serve(t, archive)
	_, err := FetchDir(context.Background(), Target{
		Name:    "sd",
		URL:     srv.URL,
		SHA256:  sha256hex([]byte("different")),
		Archive: "zip",
		Layout:  "dir",
		BinPath: "sd-cli",
	}, filepath.Join(t.TempDir(), "sd"), nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("err = %v, want ErrChecksumMismatch", err)
	}
}

func TestFetchDirMissingBinPath(t *testing.T) {
	archive := zipTree(t, map[string][]byte{"other-bin": bigBinary()})
	srv := serve(t, archive)
	_, err := FetchDir(context.Background(), Target{
		Name:    "sd",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "zip",
		Layout:  "dir",
		BinPath: "sd-cli",
	}, filepath.Join(t.TempDir(), "sd"), nil)
	if !errors.Is(err, ErrNoBinaryInArchive) {
		t.Fatalf("err = %v, want ErrNoBinaryInArchive", err)
	}
}

func TestFetchDirTarGzPreservesTree(t *testing.T) {
	bin := bigBinary()
	model := bytes.Repeat([]byte("m"), 2048)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range []struct {
		name string
		body []byte
		typ  byte
	}{
		{"realesrgan-ncnn-vulkan", bin, tar.TypeReg},
		{"models/", nil, tar.TypeDir},
		{"models/realesr.bin", model, tar.TypeReg},
	} {
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: e.typ}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if len(e.body) > 0 {
			tw.Write(e.body)
		}
	}
	tw.Close()
	gz.Close()
	archive := buf.Bytes()

	srv := serve(t, archive)
	optDir := filepath.Join(t.TempDir(), "opt", "realesrgan")
	entry, err := FetchDir(context.Background(), Target{
		Name:    "realesrgan-ncnn-vulkan",
		URL:     srv.URL,
		SHA256:  sha256hex(archive),
		Archive: "tar.gz",
		Layout:  "dir",
		BinPath: "realesrgan-ncnn-vulkan",
	}, optDir, nil)
	if err != nil {
		t.Fatalf("FetchDir: %v", err)
	}
	if _, statErr := os.Stat(entry); statErr != nil {
		t.Fatalf("entry missing: %v", statErr)
	}
	got, err := os.ReadFile(filepath.Join(optDir, "models", "realesr.bin"))
	if err != nil {
		t.Fatalf("nested model file missing: %v", err)
	}
	if !bytes.Equal(got, model) {
		t.Fatalf("nested model bytes differ")
	}
}

func TestFetchCancellation(t *testing.T) {
	// A server that blocks lets us prove the context cancels the download.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := Fetch(ctx, Target{Name: "x", URL: srv.URL, SHA256: sha256hex(bigBinary())}, t.TempDir(), nil)
	if err == nil {
		t.Fatalf("expected cancellation error")
	}
}

func TestFetchRequiresChecksum(t *testing.T) {
	_, err := Fetch(context.Background(), Target{Name: "x", URL: "https://e/x"}, t.TempDir(), nil)
	if err == nil || !strings.Contains(err.Error(), "SHA256 is required") {
		t.Fatalf("err = %v, want SHA256 required", err)
	}
}
