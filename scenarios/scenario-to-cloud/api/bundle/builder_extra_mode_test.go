package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestExtraFileModeIsPreservedInDeterministicArchive(t *testing.T) {
	root := t.TempDir()
	spec := MiniBundleSpec{
		IncludeRoots:   []string{},
		ExtraFiles:     map[string][]byte{"scenarios/demo/api/demo-api": []byte("binary")},
		ExtraFileModes: map[string]int64{"scenarios/demo/api/demo-api": 0o755},
	}
	var archive bytes.Buffer
	if _, err := WriteDeterministicTarGz(&archive, root, spec); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := false
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == "scenarios/demo/api/demo-api" {
			found = true
			if header.Mode&0o111 == 0 {
				t.Fatalf("extra binary mode = %o, want executable bits preserved", header.Mode)
			}
			body, _ := io.ReadAll(tr)
			if !bytes.Equal(body, []byte("binary")) {
				t.Fatalf("extra binary body = %q", body)
			}
		}
	}
	if !found {
		t.Fatal("archive did not contain the injected scenario binary")
	}
}

func TestBuildMiniVrooliBundleSpecAllowsGeneratedExecutable(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "readme.md"), []byte("docs"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := MiniBundleSpec{
		IncludeRoots:   []string{"docs"},
		ExtraFiles:     map[string][]byte{"scenarios/demo/api/demo-api": []byte("built")},
		ExtraFileModes: map[string]int64{"scenarios/demo/api/demo-api": 0o755},
	}
	artifact, err := BuildMiniVrooliBundleSpec(repo, t.TempDir(), "demo", spec)
	if err != nil {
		t.Fatal(err)
	}
	if artifact.Sha256 == "" || artifact.SizeBytes == 0 {
		t.Fatalf("artifact = %+v", artifact)
	}
	f, err := os.Open(artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := false
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == "scenarios/demo/api/demo-api" {
			found = true
			if header.Mode&0o111 == 0 {
				t.Fatalf("injected binary mode = %o, want executable", header.Mode)
			}
		}
	}
	if !found {
		t.Fatal("bundle is missing the injected scenario binary")
	}
}

func TestExcludedProtoSchemaDirectoriesAreCarriedInBundle(t *testing.T) {
	repo := t.TempDir()
	schema := filepath.Join(repo, "packages", "proto", "schemas", "infrastructure-manager", "v1", "coverage", "coverage.proto")
	if err := os.MkdirAll(filepath.Dir(schema), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(schema, []byte("syntax = \"proto3\";"), 0o644); err != nil {
		t.Fatal(err)
	}
	extra := map[string][]byte{}
	if err := addExcludedProtoSchemaFiles(repo, []string{"**/coverage/**", "**/data/**"}, extra); err != nil {
		t.Fatal(err)
	}
	rel := "packages/proto/schemas/infrastructure-manager/v1/coverage/coverage.proto"
	if _, ok := extra[rel]; !ok {
		t.Fatalf("excluded proto schema was not re-carried: %v", extra)
	}
}
