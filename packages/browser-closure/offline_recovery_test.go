package browserclosure

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallRecoversVerifiedPriorRollbackAfterInterruptedUpdate(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "installed")
	makeArchive := func(name, payload string) (string, string) {
		t.Helper()
		source := fixture(t)
		if err := os.WriteFile(filepath.Join(source, "chromium-1169", "chrome-linux", "headless_shell"), []byte(payload), 0755); err != nil {
			t.Fatal(err)
		}
		digest, err := ComputeRuntimeDigest(source)
		if err != nil {
			t.Fatal(err)
		}
		closurePath := filepath.Join(source, "browser-closure.json")
		closureBytes, err := os.ReadFile(closurePath)
		if err != nil {
			t.Fatal(err)
		}
		var closure Closure
		if err := json.Unmarshal(closureBytes, &closure); err != nil {
			t.Fatal(err)
		}
		closure.Identity.SHA256 = digest
		closureBytes, err = json.Marshal(closure)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(closurePath, closureBytes, 0644); err != nil {
			t.Fatal(err)
		}
		archive, manifest := filepath.Join(root, name+".tar.gz"), filepath.Join(root, name+".json")
		if _, err := Create(source, archive, manifest, expected()); err != nil {
			t.Fatal(err)
		}
		return archive, manifest
	}
	firstArchive, firstManifest := makeArchive("first", "generation one")
	secondArchive, secondManifest := makeArchive("second", "generation two")
	thirdArchive, thirdManifest := makeArchive("third", "generation three")
	if err := Install(firstArchive, firstManifest, destination, expected()); err != nil {
		t.Fatal(err)
	}
	if err := Install(secondArchive, secondManifest, destination, expected()); err != nil {
		t.Fatal(err)
	}
	backup := destination + ".offline-rollback"
	pending := backup + ".install-prior"
	if err := os.Rename(backup, pending); err != nil {
		t.Fatalf("simulate interrupted update after preserving rollback: %v", err)
	}

	if err := Install(thirdArchive, thirdManifest, destination, expected()); err != nil {
		t.Fatalf("verified pending generation blocked the next update: %v", err)
	}
	for path, want := range map[string]string{
		filepath.Join(destination, "chromium-1169", "chrome-linux", "headless_shell"): "generation three",
		filepath.Join(backup, "chromium-1169", "chrome-linux", "headless_shell"):      "generation two",
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("recovered install generation %s = %q, want %q (err=%v)", path, got, want, err)
		}
	}
	if _, err := os.Lstat(pending); !os.IsNotExist(err) {
		t.Fatalf("verified stale transaction copy remains after recovery: %v", err)
	}
	if err := validateInstalledGeneration(destination, expected()); err != nil {
		t.Fatalf("new active generation is not verified: %v", err)
	}
	if err := validateInstalledGeneration(backup, expected()); err != nil {
		t.Fatalf("previous generation is not verified: %v", err)
	}
}

func TestInstallPreservesUnverifiedPriorRollbackAfterInterruptedUpdate(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "installed")
	archive, manifest := func() (string, string) {
		source := fixture(t)
		archive, manifest := filepath.Join(root, "next.tar.gz"), filepath.Join(root, "next.json")
		if _, err := Create(source, archive, manifest, expected()); err != nil {
			t.Fatal(err)
		}
		return archive, manifest
	}()
	prior := destination + ".offline-rollback.install-prior"
	if err := os.MkdirAll(prior, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(prior, "operator-data")
	if err := os.WriteFile(marker, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Install(archive, manifest, destination, expected()); err == nil {
		t.Fatal("unverified pending generation was accepted")
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "preserve" {
		t.Fatalf("unverified pending generation was changed: %q (%v)", got, err)
	}
}
