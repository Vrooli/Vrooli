package browserclosure

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	exe := "chromium-1169/chrome-linux/chrome"
	_ = os.MkdirAll(filepath.Join(root, filepath.Dir(exe)), 0755)
	data := []byte("fixture browser executable; never launched")
	_ = os.WriteFile(filepath.Join(root, exe), data, 0755)
	h := sha256.Sum256(data)
	_ = os.MkdirAll(filepath.Join(root, "chromium-1169", "chrome-linux"), 0755)
	_ = os.WriteFile(filepath.Join(root, "chromium-1169", "chrome-linux", "headless_shell"), []byte("shell fixture"), 0755)
	digest, err := ComputeRuntimeDigest(root)
	if err != nil {
		panic(err)
	}
	closure := Closure{SchemaVersion: "v3", Platform: CurrentPlatform(), HostPlatform: "ubuntu24.04-x64", Identity: NewRuntimeIdentity("chromium", "1169", "rebrowser-playwright-core", "1.52.0", digest), HeadlessRev: "1169", FFmpegRev: "1011", Executable: exe, ExecutableSHA: hex.EncodeToString(h[:]), OnlineAcquisitionStatus: "unsupported-no-governed-browser-source", OfflineTransferStatus: "source-fixture-tested-linux-x64", OfflineTransferScope: "Deterministic archive and install fixtures run on linux-x64 only.", OfflineArtifactStatus: "unqualified-no-provisioned-artifact", OfflineCleanHostStatus: "unqualified-no-receipt"}
	b, _ := json.Marshal(closure)
	_ = os.WriteFile(filepath.Join(root, "browser-closure.json"), b, 0644)
	return root
}
func expected() Expected {
	return Expected{Platform: CurrentPlatform(), HostPlatform: "ubuntu24.04-x64", Package: "rebrowser-playwright-core", Version: "1.52.0", ChromiumRev: "1169", HeadlessRev: "1169", FFmpegRev: "1011"}
}

func TestCreateOfflineAndInstallPreservesClosure(t *testing.T) {
	source := fixture(t)
	dir := t.TempDir()
	archive, sidecar := filepath.Join(dir, "closure.tar.gz"), filepath.Join(dir, "closure.json")
	m, err := Create(source, archive, sidecar, expected())
	if err != nil {
		t.Fatal(err)
	}
	second, err := Create(source, filepath.Join(dir, "second.tar.gz"), filepath.Join(dir, "second.json"), expected())
	if err != nil {
		t.Fatal(err)
	}
	if m.ArchiveSHA256 != second.ArchiveSHA256 {
		t.Fatal("offline archive is not deterministic")
	}
	if len(m.Files) != 3 || m.Executable != "chromium-1169/chrome-linux/chrome" {
		t.Fatalf("incomplete offline manifest: %+v", m)
	}
	if m.Identity != NewRuntimeIdentity("chromium", "1169", "rebrowser-playwright-core", "1.52.0", m.Identity.SHA256) {
		t.Fatalf("offline manifest lost canonical runtime identity: %+v", m.Identity)
	}
	if m.OnlineAcquisitionStatus != "unsupported-no-governed-browser-source" || m.OfflineTransferStatus != "source-fixture-tested-linux-x64" || m.OfflineArtifactStatus != "unqualified-no-provisioned-artifact" || m.OfflineCleanHostStatus != "unqualified-no-receipt" {
		t.Fatalf("offline manifest lost delivery qualification limits: %+v", m)
	}
	destination := filepath.Join(t.TempDir(), "resources", "playwright")
	if err = Install(archive, sidecar, destination, expected()); err != nil {
		t.Fatal(err)
	}
	for _, file := range m.Files {
		want, _ := os.ReadFile(filepath.Join(source, filepath.FromSlash(file.Path)))
		got, e := os.ReadFile(filepath.Join(destination, filepath.FromSlash(file.Path)))
		if e != nil || !bytes.Equal(want, got) {
			t.Fatalf("installed file %q differs: %v", file.Path, e)
		}
	}
	receiptPath := filepath.Join(destination, ".offline-install-receipt.json")
	if _, err = os.Stat(receiptPath); err != nil {
		t.Fatal("install receipt missing")
	}
	receiptBytes, err := os.ReadFile(receiptPath)
	if err != nil || !bytes.Contains(receiptBytes, []byte(`"offline_transfer_status":"source-fixture-tested-linux-x64"`)) || !bytes.Contains(receiptBytes, []byte(`"online_acquisition_status":"unsupported-no-governed-browser-source"`)) || !bytes.Contains(receiptBytes, []byte(`"runtime_identity"`)) || !bytes.Contains(receiptBytes, []byte(m.Identity.BundleVersion)) || !bytes.Contains(receiptBytes, []byte(m.Identity.SHA256)) {
		t.Fatalf("offline install receipt lost delivery status: %s (%v)", receiptBytes, err)
	}
	var receipt struct {
		SchemaVersion string          `json:"schema_version"`
		ArchiveSHA256 string          `json:"archive_sha256"`
		Identity      RuntimeIdentity `json:"runtime_identity"`
	}
	if err := json.Unmarshal(receiptBytes, &receipt); err != nil || receipt.SchemaVersion != "v3" || receipt.Identity != m.Identity || receipt.ArchiveSHA256 != m.ArchiveSHA256 {
		t.Fatalf("offline install receipt identity differs from archive manifest: %+v (%v)", receipt, err)
	}
	if err = Install(archive, sidecar, destination, expected()); err == nil {
		t.Fatal("replayed artifact accepted")
	}
}

func TestFailedUpdatePreservesCurrentAndPreviousVerifiedGenerations(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "installed")
	makeArtifact := func(name, payload string) (string, string) {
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
		var staged Closure
		if err = json.Unmarshal(closureBytes, &staged); err != nil {
			t.Fatal(err)
		}
		staged.Identity.SHA256 = digest
		closureBytes, err = json.Marshal(staged)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(closurePath, closureBytes, 0644); err != nil {
			t.Fatal(err)
		}
		archive := filepath.Join(root, name+".tar.gz")
		manifest := filepath.Join(root, name+".json")
		if _, err = Create(source, archive, manifest, expected()); err != nil {
			t.Fatal(err)
		}
		return archive, manifest
	}
	firstSource := fixture(t)
	firstArchive, firstManifest := filepath.Join(root, "first.tar.gz"), filepath.Join(root, "first.json")
	if _, err := Create(firstSource, firstArchive, firstManifest, expected()); err != nil {
		t.Fatal(err)
	}
	secondArchive, secondManifest := makeArtifact("second", "second generation")
	thirdArchive, thirdManifest := makeArtifact("third", "third generation")
	if err := Install(firstArchive, firstManifest, destination, expected()); err != nil {
		t.Fatal(err)
	}
	if err := Install(secondArchive, secondManifest, destination, expected()); err != nil {
		t.Fatal(err)
	}

	err := installWithReplacement(thirdArchive, thirdManifest, destination, expected(), func(string, string, string) error {
		return errors.New("injected directory replacement failure")
	})
	if err == nil {
		t.Fatal("injected failed update unexpectedly succeeded")
	}
	for path, want := range map[string]string{
		filepath.Join(destination, "chromium-1169", "chrome-linux", "headless_shell"):                     "second generation",
		filepath.Join(destination+".offline-rollback", "chromium-1169", "chrome-linux", "headless_shell"): "shell fixture",
	} {
		if got, readErr := os.ReadFile(path); readErr != nil || string(got) != want {
			t.Fatalf("failed update changed preserved generation %s: %q (%v)", path, got, readErr)
		}
	}
	if err := validateInstalledGeneration(destination, expected()); err != nil {
		t.Fatalf("active generation receipt invalid after failed update: %v", err)
	}
	if err := validateInstalledGeneration(destination+".offline-rollback", expected()); err != nil {
		t.Fatalf("rollback generation receipt invalid after failed update: %v", err)
	}
	if _, err := os.Lstat(destination + ".offline-rollback.install-prior"); !os.IsNotExist(err) {
		t.Fatalf("pending rollback staging path remains after cleanup: %v", err)
	}
}

func TestCreateRejectsMismatchedOrLinkedSources(t *testing.T) {
	source := fixture(t)
	dir := t.TempDir()
	if _, err := Create(source, filepath.Join(dir, "x.tar.gz"), filepath.Join(dir, "x.json"), Expected{Platform: expected().Platform, Package: expected().Package, Version: "other", ChromiumRev: expected().ChromiumRev}); err == nil {
		t.Fatal("mismatched driver version accepted")
	}
	linked := filepath.Join(dir, "linked")
	if err := os.Symlink(source, linked); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(linked, filepath.Join(dir, "y.tar.gz"), filepath.Join(dir, "y.json"), expected()); err == nil {
		t.Fatal("symlinked artifact root accepted")
	}
	closurePath := filepath.Join(source, "browser-closure.json")
	original, err := os.ReadFile(closurePath)
	if err != nil {
		t.Fatal(err)
	}
	var closure Closure
	if err := json.Unmarshal(original, &closure); err != nil {
		t.Fatal(err)
	}
	closure.Identity = NewRuntimeIdentity("chromium", "latest", "rebrowser-playwright-core", "1.52.0", closure.Identity.SHA256)
	forged, _ := json.Marshal(closure)
	if err := os.WriteFile(closurePath, forged, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(source, filepath.Join(dir, "floating.tar.gz"), filepath.Join(dir, "floating.json"), expected()); err == nil {
		t.Fatal("floating browser identity accepted")
	}
	if err := os.WriteFile(closurePath, original, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "chromium-1169", "chrome-linux", "headless_shell"), []byte("changed after stage"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(source, filepath.Join(dir, "stale.tar.gz"), filepath.Join(dir, "stale.json"), expected()); err == nil {
		t.Fatal("stale staged payload digest accepted")
	}
}

func TestOfflineRejectsBeforeReplacingExistingClosure(t *testing.T) {
	source := fixture(t)
	dir := t.TempDir()
	archive, sidecar := filepath.Join(dir, "closure.tar.gz"), filepath.Join(dir, "closure.json")
	if _, err := Create(source, archive, sidecar, expected()); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(sidecar)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "playwright")
	_ = os.MkdirAll(dest, 0755)
	marker := filepath.Join(dest, "working")
	_ = os.WriteFile(marker, []byte("keep"), 0644)
	assertPreserved := func() {
		t.Helper()
		b, e := os.ReadFile(marker)
		if e != nil || string(b) != "keep" {
			t.Fatalf("working install overwritten: %q %v", b, e)
		}
	}
	if err := Install(archive, sidecar, dest, Expected{Platform: expected().Platform, Package: expected().Package, Version: "wrong", ChromiumRev: expected().ChromiumRev}); err == nil {
		t.Fatal("metadata mismatch accepted")
	}
	assertPreserved()
	var forged Manifest
	if err := json.Unmarshal(manifestBytes, &forged); err != nil {
		t.Fatal(err)
	}
	forged.OfflineCleanHostStatus = "supported"
	forgedBytes, _ := json.Marshal(forged)
	if err := os.WriteFile(sidecar, forgedBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if err := Install(archive, sidecar, dest, expected()); err == nil {
		t.Fatal("offline manifest overclaim accepted")
	}
	assertPreserved()
	if err := os.WriteFile(sidecar, manifestBytes, 0644); err != nil {
		t.Fatal(err)
	}
	forged = Manifest{}
	if err := json.Unmarshal(manifestBytes, &forged); err != nil {
		t.Fatal(err)
	}
	forged.Identity = NewRuntimeIdentity("chromium", "1170", "rebrowser-playwright-core", "1.52.0", forged.Identity.SHA256)
	forgedBytes, _ = json.Marshal(forged)
	if err := os.WriteFile(sidecar, forgedBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if err := Install(archive, sidecar, dest, expected()); err == nil {
		t.Fatal("mismatched browser runtime identity accepted")
	}
	assertPreserved()
	if err := os.WriteFile(sidecar, manifestBytes, 0644); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(archive)
	b[len(b)/2] ^= 0xff
	_ = os.WriteFile(archive, b, 0644)
	if err := Install(archive, sidecar, dest, expected()); err == nil {
		t.Fatal("corrupt archive accepted")
	}
	assertPreserved()
}

func TestInstallRefusesUnverifiedDestinationWithoutChangingIt(t *testing.T) {
	source := fixture(t)
	root := t.TempDir()
	archive, sidecar := filepath.Join(root, "closure.tar.gz"), filepath.Join(root, "closure.json")
	if _, err := Create(source, archive, sidecar, expected()); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "installed")
	if err := os.MkdirAll(destination, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(destination, "operator-data.txt")
	if err := os.WriteFile(marker, []byte("preserve unknown generation"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Install(archive, sidecar, destination, expected()); err == nil {
		t.Fatal("unverified destination was replaced")
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "preserve unknown generation" {
		t.Fatalf("unverified destination changed: %q %v", got, err)
	}
	if _, err := os.Lstat(destination + ".offline-rollback"); !os.IsNotExist(err) {
		t.Fatalf("unexpected rollback mutation: %v", err)
	}
}

func TestInstallRefusesUnverifiedRollbackSlotWithoutChangingGenerations(t *testing.T) {
	source := fixture(t)
	root := t.TempDir()
	archive, sidecar := filepath.Join(root, "closure.tar.gz"), filepath.Join(root, "closure.json")
	if _, err := Create(source, archive, sidecar, expected()); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "installed")
	if err := Install(archive, sidecar, destination, expected()); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(destination, "chromium-1169", "chrome-linux", "headless_shell")
	activeBefore, err := os.ReadFile(active)
	if err != nil {
		t.Fatal(err)
	}
	second := fixture(t)
	if err := os.WriteFile(filepath.Join(second, "chromium-1169", "chrome-linux", "headless_shell"), []byte("next generation"), 0755); err != nil {
		t.Fatal(err)
	}
	digest, err := ComputeRuntimeDigest(second)
	if err != nil {
		t.Fatal(err)
	}
	closurePath := filepath.Join(second, "browser-closure.json")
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
	nextArchive, nextSidecar := filepath.Join(root, "next.tar.gz"), filepath.Join(root, "next.json")
	if _, err := Create(second, nextArchive, nextSidecar, expected()); err != nil {
		t.Fatal(err)
	}
	backup := destination + ".offline-rollback"
	if err := os.MkdirAll(backup, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(backup, "operator-data.txt")
	if err := os.WriteFile(marker, []byte("preserve unknown rollback"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Install(nextArchive, nextSidecar, destination, expected()); err == nil {
		t.Fatal("unverified rollback slot was removed")
	}
	if got, err := os.ReadFile(active); err != nil || string(got) != string(activeBefore) {
		t.Fatalf("active generation changed: %q %v", got, err)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "preserve unknown rollback" {
		t.Fatalf("unverified rollback slot changed: %q %v", got, err)
	}
}

func TestOfflineInstallReplacesValidatedGeneration(t *testing.T) {
	first := fixture(t)
	root := t.TempDir()
	destination := filepath.Join(root, "resources", "playwright")
	archive1, manifest1 := filepath.Join(root, "one.tar.gz"), filepath.Join(root, "one.json")
	if _, err := Create(first, archive1, manifest1, expected()); err != nil {
		t.Fatal(err)
	}
	if err := Install(archive1, manifest1, destination, expected()); err != nil {
		t.Fatal(err)
	}
	second := fixture(t)
	if err := os.WriteFile(filepath.Join(second, "chromium-1169", "chrome-linux", "headless_shell"), []byte("new headless shell"), 0755); err != nil {
		t.Fatal(err)
	}
	digest, err := ComputeRuntimeDigest(second)
	if err != nil {
		t.Fatal(err)
	}
	closureBytes, err := os.ReadFile(filepath.Join(second, "browser-closure.json"))
	if err != nil {
		t.Fatal(err)
	}
	var changed Closure
	if err := json.Unmarshal(closureBytes, &changed); err != nil {
		t.Fatal(err)
	}
	changed.Identity.SHA256 = digest
	closureBytes, _ = json.Marshal(changed)
	if err := os.WriteFile(filepath.Join(second, "browser-closure.json"), closureBytes, 0644); err != nil {
		t.Fatal(err)
	}
	archive2, manifest2 := filepath.Join(root, "two.tar.gz"), filepath.Join(root, "two.json")
	if _, err := Create(second, archive2, manifest2, expected()); err != nil {
		t.Fatal(err)
	}
	if err := Install(archive2, manifest2, destination, expected()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(destination, "chromium-1169", "chrome-linux", "headless_shell"))
	if err != nil || string(got) != "new headless shell" {
		t.Fatalf("replacement not active: %q %v", got, err)
	}
	backup := destination + ".offline-rollback"
	if err := validateInstalledGeneration(backup, expected()); err != nil {
		t.Fatalf("previous verified generation was not retained: %v", err)
	}
	if err := Rollback(destination, expected()); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	old, err := os.ReadFile(filepath.Join(destination, "chromium-1169", "chrome-linux", "headless_shell"))
	if err != nil || string(old) != "shell fixture" {
		t.Fatalf("rollback did not restore prior payload: %q %v", old, err)
	}
	if err := Rollback(destination, expected()); err != nil {
		t.Fatalf("repeat rollback toggle failed: %v", err)
	}
	if err := Remove(destination, expected()); err != nil {
		t.Fatalf("verified removal failed: %v", err)
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		t.Fatalf("active closure remains after removal: %v", err)
	}
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		t.Fatalf("rollback closure remains after removal: %v", err)
	}
}

func TestRemoveRejectsModifiedInstalledClosureWithoutMutation(t *testing.T) {
	source := fixture(t)
	root := t.TempDir()
	archive := filepath.Join(root, "closure.tar.gz")
	manifest := filepath.Join(root, "closure.json")
	if _, err := Create(source, archive, manifest, expected()); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "installed")
	if err := Install(archive, manifest, destination, expected()); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(destination, "chromium-1169", "chrome-linux", "headless_shell")
	if err := os.WriteFile(marker, []byte("locally changed"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := Remove(destination, expected()); err == nil {
		t.Fatal("modified installed closure was removed")
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "locally changed" {
		t.Fatalf("refusal mutated closure: %q %v", got, err)
	}
}

func TestOfflineRejectsTraversalAndLinksBeforeExtraction(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(t.TempDir(), "playwright")
	_ = os.MkdirAll(dest, 0755)
	marker := filepath.Join(dest, "working")
	_ = os.WriteFile(marker, []byte("keep"), 0644)
	for _, tc := range []struct {
		name, path string
		kind       byte
	}{{"traversal", "../escape", tar.TypeReg}, {"symlink", "safe/link", tar.TypeSymlink}} {
		t.Run(tc.name, func(t *testing.T) {
			archive, sidecar := filepath.Join(dir, tc.name+".tar.gz"), filepath.Join(dir, tc.name+".json")
			raw := makeArchive(t, tc.path, tc.kind)
			sum := sha256.Sum256(raw)
			f, _ := os.Create(archive)
			_, _ = f.Write(raw)
			_ = f.Close()
			m := Manifest{SchemaVersion: "v3", ArchiveSHA256: hex.EncodeToString(sum[:]), ArchiveSize: int64(len(raw)), Platform: expected().Platform, HostPlatform: expected().HostPlatform, Identity: NewRuntimeIdentity("chromium", "1169", "rebrowser-playwright-core", "1.52.0", stringsDigest("closure")), HeadlessRev: expected().ChromiumRev, FFmpegRev: expected().FFmpegRev, Executable: "chromium-1169/chrome-linux/chrome", ExecutableSHA: stringsDigest("x"), OnlineAcquisitionStatus: "unsupported-no-governed-browser-source", OfflineTransferStatus: "source-fixture-tested-linux-x64", OfflineTransferScope: "Deterministic archive and install fixtures run on linux-x64 only.", OfflineArtifactStatus: "unqualified-no-provisioned-artifact", OfflineCleanHostStatus: "unqualified-no-receipt", Files: []File{{Path: tc.path, Size: 1, Mode: 0644, SHA256: stringsDigest("x")}}}
			b, _ := json.Marshal(m)
			_ = os.WriteFile(sidecar, b, 0644)
			if err := Install(archive, sidecar, dest, expected()); err == nil {
				t.Fatal("unsafe archive accepted")
			}
			got, e := os.ReadFile(marker)
			if e != nil || string(got) != "keep" {
				t.Fatal("existing destination changed")
			}
		})
	}
}

func makeArchive(t *testing.T, name string, kind byte) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	h := &tar.Header{Name: name, Mode: 0644, Size: 1, Typeflag: kind}
	if kind == tar.TypeSymlink {
		h.Linkname = "../../outside"
		h.Size = 0
	}
	if err := tw.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	if kind == tar.TypeReg {
		_, _ = tw.Write([]byte("x"))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
func stringsDigest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func TestOfflineManifestMissingFileRejected(t *testing.T) {
	source := fixture(t)
	dir := t.TempDir()
	archive, sidecar := filepath.Join(dir, "c.tar.gz"), filepath.Join(dir, "c.json")
	m, err := Create(source, archive, sidecar, expected())
	if err != nil {
		t.Fatal(err)
	}
	// A valid container digest cannot excuse a missing manifested member.
	var out bytes.Buffer
	f, _ := os.Open(archive)
	gz, _ := gzip.NewReader(f)
	tr := tar.NewReader(gz)
	tw := tar.NewWriter(&out)
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		if h.Name == m.Files[0].Path {
			_, _ = io.Copy(io.Discard, tr)
			continue
		}
		b, _ := io.ReadAll(tr)
		_ = tw.WriteHeader(h)
		_, _ = tw.Write(b)
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	_ = os.WriteFile(archive, out.Bytes(), 0644)
	sum := sha256.Sum256(out.Bytes())
	m.ArchiveSHA256 = hex.EncodeToString(sum[:])
	m.ArchiveSize = int64(out.Len())
	b, _ := json.Marshal(m)
	_ = os.WriteFile(sidecar, b, 0644)
	if err = Install(archive, sidecar, filepath.Join(t.TempDir(), "closure"), expected()); err == nil {
		t.Fatal("partial archive accepted")
	}
}
