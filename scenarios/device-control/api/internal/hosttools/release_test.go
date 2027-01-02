package hosttools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRelease(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "release.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadStagedReadsTheReleaseManifest(t *testing.T) {
	dir := t.TempDir()
	digest := strings.Repeat("a", 64)
	writeRelease(t, dir, `{"schema":"`+StagedManifestSchema+`","release":true,"platform":{"os":"linux","arch":"amd64"},`+
		`"tools":{"adb":{"files":[{"name":"adb","sha256":"`+digest+`","size_bytes":10}],"executable":"adb","source":"official","license":"Platform-tools license"}}}`)
	bundle, ok := ReadStaged(dir)
	if !ok {
		t.Fatal("expected a manifest")
	}
	if !bundle.Release || bundle.Platform.OS != "linux" || bundle.Platform.Arch != "amd64" {
		t.Fatalf("bundle = %+v", bundle)
	}
	if got := bundle.Tools["adb"].Digest(); got != digest {
		t.Fatalf("digest = %q, want %q", got, digest)
	}
	if bundle.Tools["adb"].License != "Platform-tools license" {
		t.Fatalf("license = %q", bundle.Tools["adb"].License)
	}
}

func TestReadStagedRejectsAbsentAndForeignManifests(t *testing.T) {
	if _, ok := ReadStaged(t.TempDir()); ok {
		t.Fatal("an empty directory must not report a manifest")
	}
	dir := t.TempDir()
	writeRelease(t, dir, `{"schema":"something/else","tools":{"adb":{}}}`)
	if _, ok := ReadStaged(dir); ok {
		t.Fatal("a foreign schema must not be treated as a host-tools manifest")
	}
}
