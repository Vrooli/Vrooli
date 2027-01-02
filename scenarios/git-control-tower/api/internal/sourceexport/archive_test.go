package sourceexport

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestExtractVerifiedArchiveMatchesOwnerManifest(t *testing.T) {
	files := []testArchiveFile{{path: "api/main.go", sourcePath: "scenarios/demo/api/main.go", data: []byte("package main\n"), mode: 0o644}, {path: "README.md", sourcePath: "scenarios/demo/README.md", data: []byte("demo\n"), mode: 0o644}}
	archive := buildTestArchive(t, files, false)
	destination := filepath.Join(t.TempDir(), "private-export")
	got, err := ExtractVerifiedArchive(bytes.NewReader(archive), destination, expectedFiles(files))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(files) || got[0].Path != "README.md" || got[1].Path != "api/main.go" {
		t.Fatalf("extracted manifest = %+v", got)
	}
	content, err := os.ReadFile(filepath.Join(destination, "api", "main.go"))
	if err != nil || string(content) != "package main\n" {
		t.Fatalf("extracted content = %q, %v", content, err)
	}
	info, err := os.Stat(filepath.Join(destination, "api", "main.go"))
	if err != nil || uint32(info.Mode().Perm()) != 0o644 {
		t.Fatalf("extracted mode = %v, %v", info, err)
	}
}

func TestExtractVerifiedArchiveRejectsUnsafeAndUnexpectedEntries(t *testing.T) {
	tests := []struct {
		name    string
		files   []testArchiveFile
		wantErr string
	}{
		{name: "parent traversal", files: []testArchiveFile{{path: "../outside", data: []byte("x"), mode: 0o644}}, wantErr: "unsafe source archive path"},
		{name: "windows traversal", files: []testArchiveFile{{path: `..\\outside`, data: []byte("x"), mode: 0o644}}, wantErr: "unsafe source archive path"},
		{name: "unexpected file", files: []testArchiveFile{{path: "extra.txt", data: []byte("x"), mode: 0o644}}, wantErr: "unexpected file"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archive := buildTestArchive(t, test.files, false)
			destination := filepath.Join(t.TempDir(), "private-export")
			_, err := ExtractVerifiedArchive(bytes.NewReader(archive), destination, nil)
			if err == nil || !contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want %q", err, test.wantErr)
			}
			if _, statErr := os.Stat(destination); !os.IsNotExist(statErr) {
				t.Fatalf("partial extraction remains: %v", statErr)
			}
		})
	}
}

func TestExtractVerifiedArchiveRejectsLinksAndDigestMismatch(t *testing.T) {
	files := []testArchiveFile{{path: "main.go", sourcePath: "main.go", data: []byte("expected"), mode: 0o644}}
	linkArchive := buildTestArchive(t, files, true)
	if _, err := ExtractVerifiedArchive(bytes.NewReader(linkArchive), filepath.Join(t.TempDir(), "link"), expectedFiles(files)); err == nil || !contains(err.Error(), "unsupported archive entry type") {
		t.Fatalf("link entry accepted: %v", err)
	}

	changed := []testArchiveFile{{path: "main.go", sourcePath: "main.go", data: []byte("changed"), mode: 0o644}}
	archive := buildTestArchive(t, changed, false)
	if _, err := ExtractVerifiedArchive(bytes.NewReader(archive), filepath.Join(t.TempDir(), "changed"), expectedFiles(files)); err == nil || !contains(err.Error(), "owner manifest") {
		t.Fatalf("changed file accepted: %v", err)
	}
}

type testArchiveFile struct {
	path       string
	sourcePath string
	data       []byte
	mode       uint32
}

func expectedFiles(files []testArchiveFile) []ExpectedFile {
	out := make([]ExpectedFile, 0, len(files))
	for _, file := range files {
		sum := sha256.Sum256(file.data)
		out = append(out, ExpectedFile{Path: file.path, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(file.data))})
	}
	return out
}

func buildTestArchive(t *testing.T, files []testArchiveFile, firstIsLink bool) []byte {
	t.Helper()
	manifest := sourceManifest{SchemaVersion: 1}
	for _, file := range files {
		sum := sha256.Sum256(file.data)
		manifest.Files = append(manifest.Files, manifestEntry{Path: file.path, SHA256: hex.EncodeToString(sum[:]), Mode: file.mode, SourcePath: file.sourcePath, SizeBytes: int64(len(file.data))})
	}
	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Path < manifest.Files[j].Path })
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	gz := gzip.NewWriter(&output)
	writer := tar.NewWriter(gz)
	for i, file := range files {
		typeFlag := byte(tar.TypeReg)
		size := int64(len(file.data))
		linkName := ""
		if firstIsLink && i == 0 {
			typeFlag = tar.TypeSymlink
			size = 0
			linkName = "outside"
		}
		header := &tar.Header{Name: file.path, Mode: int64(file.mode), Size: size, Typeflag: typeFlag, Linkname: linkName}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if size > 0 {
			if _, err := writer.Write(file.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.WriteHeader(&tar.Header{Name: "SOURCE-MANIFEST.json", Mode: 0o644, Size: int64(len(manifestBytes)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(manifestBytes); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func contains(value, part string) bool {
	return bytes.Contains([]byte(value), []byte(part))
}
