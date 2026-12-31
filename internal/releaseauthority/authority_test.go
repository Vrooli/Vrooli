package releaseauthority

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func newTestAuthority(t *testing.T) (*Authority, string) {
	t.Helper()
	credentials, err := credentialauthority.NewAuthority(testenv.NewCredentialStore(securestore.ErrNotFound))
	if err != nil {
		t.Fatal(err)
	}
	authority, err := New(credentials)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for path, contents := range map[string]string{
		"install/install.sh":  "-----BEGIN PUBLIC KEY-----\nold\n-----END PUBLIC KEY-----\n",
		"install/install.ps1": "$releasePublicModulus = 'old'\n",
	} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return authority, root
}

func TestInitializeRetainsPrivateKeyAndProtectsExistingAnchor(t *testing.T) {
	authority, root := newTestAuthority(t)
	first, err := authority.Initialize(root, false)
	if err != nil || !first.Configured || !first.TrustAnchorMatch || first.KeyID == "" {
		t.Fatalf("first initialization = %#v, %v", first, err)
	}
	anchor, err := os.ReadFile(filepath.Join(root, publicPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"install/install.sh", "install/install.ps1"} {
		contents, readErr := os.ReadFile(filepath.Join(root, path))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(contents) == "" || strings.Contains(string(contents), "old") || (path == "install/install.sh" && !strings.Contains(string(contents), string(anchor))) {
			t.Fatalf("trust anchor was not synchronized into %s", path)
		}
	}
	second, err := authority.Initialize(root, false)
	if err != nil || second.KeyID != first.KeyID || !second.TrustAnchorMatch {
		t.Fatalf("second initialization = %#v, %v", second, err)
	}
	if err := os.WriteFile(filepath.Join(root, publicPath), []byte("different"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := authority.Initialize(root, false); err == nil {
		t.Fatal("Initialize replaced a mismatched trust anchor without explicit authorization")
	}
	if _, err := authority.Initialize(root, true); err != nil {
		t.Fatalf("Initialize with explicit replacement: %v", err)
	}
}

func TestSignStageProducesProductionVerifiableEnvelope(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	artifact := []byte("desktop evidence")
	if err := os.WriteFile(filepath.Join(stage, "evidence.bin"), artifact, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(artifact)
	manifest := resourcedeployment.ReleaseManifest{SchemaVersion: "v1", Artifacts: []resourcedeployment.ReleaseArtifact{{Name: "evidence.bin", SHA256: hex.EncodeToString(sum[:]), Role: "desktop-recording", UpstreamProvenance: "test"}}}
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "release-manifest.json"), append(canonical, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := authority.SignStage(root, stage, false); err != nil {
		t.Fatalf("SignStage: %v", err)
	}
	if _, _, err := resourcedeployment.VerifyReleaseDirectory(stage, resourcedeployment.ArtifactTrustProduction, filepath.Join(root, publicPath)); err != nil {
		t.Fatalf("VerifyReleaseDirectory: %v", err)
	}
	if _, err := authority.SignStage(root, stage, false); err == nil {
		t.Fatal("SignStage overwrote an existing envelope")
	}
}

// TestSignChecksumsProducesInstallerVerifiableSignature signs a staged release
// directory the way the controller serves it and proves the signature with the
// installer's own verifier against the public anchor, so a Windows machine can
// authenticate SHA256SUMS without the GitHub-CI signing key.
func TestSignChecksumsProducesInstallerVerifiableSignature(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	stageChecksums := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		artifact := []byte("windows node bundle")
		if err := os.WriteFile(filepath.Join(dir, "vrooli_windows_amd64.exe"), artifact, 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(artifact)
		line := hex.EncodeToString(sum[:]) + "  vrooli_windows_amd64.exe\n"
		if err := os.WriteFile(filepath.Join(dir, ChecksumManifestFile), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	verify := func(t *testing.T, dir string) {
		t.Helper()
		if err := releaseinstall.VerifyManifestSignature(filepath.Join(dir, ChecksumManifestFile), filepath.Join(dir, ChecksumSignatureFile), filepath.Join(root, publicPath)); err != nil {
			t.Fatalf("installer refused the signed checksum manifest: %v", err)
		}
	}

	stage := stageChecksums(t)
	keyID, err := authority.SignChecksums(root, stage, false)
	if err != nil {
		t.Fatalf("SignChecksums: %v", err)
	}
	if keyID == "" {
		t.Fatal("SignChecksums returned no key id")
	}
	verify(t, stage)

	if _, err := authority.SignChecksums(root, stage, false); err == nil {
		t.Fatal("SignChecksums replaced an existing signature without being asked")
	}
	if _, err := authority.SignChecksums(root, stage, true); err != nil {
		t.Fatalf("SignChecksums overwrite: %v", err)
	}
	verify(t, stage)

	t.Run("a missing manifest is refused and leaves no signature", func(t *testing.T) {
		empty := t.TempDir()
		if _, err := authority.SignChecksums(root, empty, false); err == nil {
			t.Fatal("SignChecksums signed a directory without SHA256SUMS")
		}
		if _, err := os.Stat(filepath.Join(empty, ChecksumSignatureFile)); !os.IsNotExist(err) {
			t.Fatal("a signature was written for a stage with no manifest")
		}
	})

	t.Run("a malformed manifest is refused", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ChecksumManifestFile), []byte("not a checksum manifest\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := authority.SignChecksums(root, dir, false); err == nil {
			t.Fatal("SignChecksums signed a malformed manifest")
		}
	})

	t.Run("a key the anchor does not trust is refused", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(root, publicPath), []byte("other"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := authority.SignChecksums(root, stageChecksums(t), false); err == nil {
			t.Fatal("signed with a key that computers do not trust")
		}
	})
}

func TestSignComponentVerifiesArchiveBeforeSigningEntry(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	tree := t.TempDir()
	content := []byte("component payload")
	if err := os.WriteFile(filepath.Join(tree, "server.bin"), content, 0o755); err != nil {
		t.Fatal(err)
	}
	treeDigest, err := binaryfetch.TreeDigest(tree)
	if err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(stage, "component.tar.gz")
	archive, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(archive, hash))
	tarWriter := tar.NewWriter(gz)
	if err = tarWriter.WriteHeader(&tar.Header{Name: "server.bin", Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err == nil {
		_, err = tarWriter.Write(content)
	}
	if closeErr := tarWriter.Close(); err == nil {
		err = closeErr
	}
	if closeErr := gz.Close(); err == nil {
		err = closeErr
	}
	if closeErr := archive.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	archiveInfo, err := os.Stat(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	entry := component.Entry{
		SchemaVersion: 1, ID: "audio-tools", Owner: "audio-tools", Version: "0.0.1", OS: "linux", Arch: "amd64",
		HostRange: ">=0.0.1 <1.0.0", Provides: []component.Feature{{ID: "audio.processing", Service: "audio-tools--api", Port: "api"}},
		StateClass: "stateless", License: "Vrooli source license", ArtifactURL: "https://example.invalid/audio-tools.tar.gz",
		SHA256: hex.EncodeToString(hash.Sum(nil)), TreeSHA256: treeDigest, Size: archiveInfo.Size(),
		Manifest: json.RawMessage(`{"app":{"scenario":"audio-tools","version":"0.0.1"},"services":[{"id":"audio-tools--api","ports":{"requested":[{"name":"api"}]},"health":{"type":"http","port_name":"api"},"readiness":{"type":"health_success"},"log_dir":"logs"}]}`),
	}
	entryBytes, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "entry.json"), entryBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	signed, err := authority.SignComponent(root, stage, false)
	if err != nil {
		t.Fatalf("SignComponent: %v", err)
	}
	anchor, err := os.ReadFile(filepath.Join(root, publicPath))
	if err != nil || signed.Verify(string(anchor)) != nil {
		t.Fatalf("component entry did not verify against production trust anchor: %v", err)
	}
	if _, err := authority.SignComponent(root, stage, false); err == nil {
		t.Fatal("SignComponent overwrote an existing signature")
	}

	t.Run("changed archive is refused before writing a signature", func(t *testing.T) {
		stage := t.TempDir()
		_ = os.WriteFile(filepath.Join(stage, "entry.json"), entryBytes, 0o600)
		archiveBytes, _ := os.ReadFile(archivePath)
		archiveBytes[len(archiveBytes)-1] ^= 0x01
		_ = os.WriteFile(filepath.Join(stage, "component.tar.gz"), archiveBytes, 0o600)
		if _, err := authority.SignComponent(root, stage, false); err == nil {
			t.Fatal("modified component archive was signed")
		}
		if _, err := os.Stat(filepath.Join(stage, "entry.signed.json")); !os.IsNotExist(err) {
			t.Fatal("signature was written for a mismatched archive")
		}
	})
	t.Run("mismatched extracted tree is refused", func(t *testing.T) {
		stage := t.TempDir()
		changed := entry
		changed.TreeSHA256 = strings.Repeat("a", 64)
		changedBytes, _ := json.Marshal(changed)
		_ = os.WriteFile(filepath.Join(stage, "entry.json"), changedBytes, 0o600)
		archiveBytes, _ := os.ReadFile(archivePath)
		_ = os.WriteFile(filepath.Join(stage, "component.tar.gz"), archiveBytes, 0o600)
		if _, err := authority.SignComponent(root, stage, false); err == nil {
			t.Fatal("component with a mismatched extracted tree was signed")
		}
		if _, err := os.Stat(filepath.Join(stage, "entry.signed.json")); !os.IsNotExist(err) {
			t.Fatal("signature was written for a mismatched tree")
		}
	})

	if _, err := authority.Regenerate(root); err != nil {
		t.Fatal(err)
	}
	newAnchor, err := os.ReadFile(filepath.Join(root, publicPath))
	if err != nil || signed.Verify(string(newAnchor)) == nil {
		t.Fatal("entry signed by rotated key verified against the new trust anchor")
	}
}

func TestSignAppListSignsOnlyAValidListAndNothingElse(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	stage := func(t *testing.T, list *listv1.AppList) string {
		t.Helper()
		dir := t.TempDir()
		encoded, err := proto.Marshal(list)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, AppListFile), encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	good := &listv1.AppList{Sequence: 4, PublishedAt: timestamppb.New(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)),
		Apps: []*listv1.ListedApp{{Id: "tide-notes", Name: "Tide Notes", Publisher: component.VrooliPublisher, Price: listv1.AppPrice_APP_PRICE_INCLUDED}}}
	dir := stage(t, good)
	if _, err := authority.SignAppList(root, dir, false); err != nil {
		t.Fatal(err)
	}
	encoded, err := os.ReadFile(filepath.Join(dir, AppListSignedFile))
	if err != nil {
		t.Fatal(err)
	}
	signed := &listv1.SignedAppList{}
	if err := protojson.Unmarshal(encoded, signed); err != nil {
		t.Fatal(err)
	}
	anchor, err := os.ReadFile(filepath.Join(root, publicPath))
	if err != nil {
		t.Fatal(err)
	}
	if list, err := offers.Verify(signed, anchor); err != nil || !proto.Equal(list, good) {
		t.Fatalf("a computer refuses the signed list: %v", err)
	}
	if _, err := authority.SignAppList(root, dir, false); err == nil {
		t.Fatal("an existing signature was replaced without being asked")
	}
	if _, err := authority.SignAppList(root, dir, true); err != nil {
		t.Fatal(err)
	}

	bad := proto.CloneOf(good)
	bad.Apps[0].Price = listv1.AppPrice_APP_PRICE_UNSPECIFIED
	dir = stage(t, bad)
	if _, err := authority.SignAppList(root, dir, false); err == nil {
		t.Fatal("a list that computers would refuse was signed")
	}
	if _, err := os.Stat(filepath.Join(dir, AppListSignedFile)); !os.IsNotExist(err) {
		t.Fatal("a signature was written for a list that is not valid")
	}
	if err := os.WriteFile(filepath.Join(root, publicPath), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := authority.SignAppList(root, stage(t, good), false); err == nil {
		t.Fatal("signed with a key that computers do not trust")
	}
}

func TestSignComponentSignsAWholeApp(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	tree, stage := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(tree, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, ".vrooli", "service.json"), []byte(`{"service":{"name":"tide-notes"},"components":{"api":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	entry, err := component.PackApp(tree, filepath.Join(stage, ComponentArchiveFile), component.Entry{Version: "1.2.0", Publisher: component.VrooliPublisher,
		OS: "linux", Arch: "amd64", License: "MIT", ReleasedAt: "2026-12-24T00:00:00Z", ArtifactURL: "https://example.invalid/tide-notes"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, ComponentEntryFile), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	signed, err := authority.SignComponent(root, stage, false)
	if err != nil {
		t.Fatal(err)
	}
	anchor, err := os.ReadFile(filepath.Join(root, publicPath))
	if err != nil {
		t.Fatal(err)
	}
	if err := signed.Verify(string(anchor)); err != nil {
		t.Fatal(err)
	}
}

func TestSignStageAuthenticatesManagedServiceDirectoryTree(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	artifactRoot := filepath.Join(stage, "sherpa-onnx-server_linux_amd64")
	if err := os.MkdirAll(filepath.Join(artifactRoot, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactRoot, "server", "sherpa-onnx-server"), []byte("native server"), 0o755); err != nil {
		t.Fatal(err)
	}
	treeDigest, err := binaryfetch.TreeDigest(artifactRoot)
	if err != nil {
		t.Fatal(err)
	}
	manifest := resourcedeployment.ReleaseManifest{SchemaVersion: "v1", Artifacts: []resourcedeployment.ReleaseArtifact{{Name: "sherpa-onnx-server_linux_amd64", SHA256: treeDigest, Role: "managed-service", OS: "linux", Arch: "amd64", UpstreamProvenance: "release-signed-vrooli-adapter"}}}
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "release-manifest.json"), append(canonical, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := authority.SignStage(root, stage, false); err != nil {
		t.Fatalf("SignStage directory artifact: %v", err)
	}
	if _, _, err := resourcedeployment.VerifyReleaseDirectory(stage, resourcedeployment.ArtifactTrustProduction, filepath.Join(root, publicPath)); err != nil {
		t.Fatalf("VerifyReleaseDirectory directory artifact: %v", err)
	}
}

func TestAddEvidenceUpdatesManifestAndInvalidatesPriorSignature(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	initial := []byte("initial evidence")
	if err := os.WriteFile(filepath.Join(stage, "initial.bin"), initial, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(initial)
	manifest := resourcedeployment.ReleaseManifest{SchemaVersion: "v1", Artifacts: []resourcedeployment.ReleaseArtifact{{Name: "initial.bin", SHA256: hex.EncodeToString(sum[:]), Role: "smoke-report", UpstreamProvenance: "test"}}}
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "release-manifest.json"), append(canonical, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := authority.SignStage(root, stage, false); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "timeline.json")
	if err := os.WriteFile(source, []byte("{\"timeline\":true}"), 0o644); err != nil {
		t.Fatal(err)
	}
	artifact, err := authority.AddEvidence(stage, source, "console-timeline.json", "bas-run", "linux", "amd64", "BAS run test")
	if err != nil {
		t.Fatal(err)
	}
	if artifact.Role != "bas-run" || artifact.Name != "console-timeline.json" {
		t.Fatalf("unexpected evidence artifact: %#v", artifact)
	}
	if _, err := os.Stat(filepath.Join(stage, "release-manifest.sig.json")); !os.IsNotExist(err) {
		t.Fatalf("stale signature should be removed, stat error = %v", err)
	}
	updated, err := resourcedeployment.LoadReleaseManifest(stage)
	if err != nil || len(updated.Artifacts) != 2 {
		t.Fatalf("updated manifest = %#v, %v", updated, err)
	}
	if _, err := authority.SignStage(root, stage, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resourcedeployment.VerifyReleaseDirectory(stage, resourcedeployment.ArtifactTrustProduction, filepath.Join(root, publicPath)); err != nil {
		t.Fatal(err)
	}
}

func TestRegenerateReplacesTheTrustRoot(t *testing.T) {
	authority, root := newTestAuthority(t)
	first, err := authority.Initialize(root, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := authority.Regenerate(root)
	if err != nil || second.KeyID == first.KeyID || !second.TrustAnchorMatch {
		t.Fatalf("Regenerate = %#v, %v", second, err)
	}
}

func TestRegenerateRevokesArtifactsSignedByThePreviousAnchor(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	oldAnchor := filepath.Join(t.TempDir(), "old.pub")
	anchor, err := os.ReadFile(filepath.Join(root, publicPath))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldAnchor, anchor, 0o644); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	artifact := []byte("signed before rotation")
	if err := os.WriteFile(filepath.Join(stage, "artifact.bin"), artifact, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(artifact)
	manifest := resourcedeployment.ReleaseManifest{SchemaVersion: "v1", Artifacts: []resourcedeployment.ReleaseArtifact{{Name: "artifact.bin", SHA256: hex.EncodeToString(sum[:]), Role: "desktop", UpstreamProvenance: "test"}}}
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "release-manifest.json"), append(canonical, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := authority.SignStage(root, stage, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resourcedeployment.VerifyReleaseDirectory(stage, resourcedeployment.ArtifactTrustProduction, oldAnchor); err != nil {
		t.Fatalf("old anchor rejected its own artifact: %v", err)
	}
	if _, err := authority.Regenerate(root); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resourcedeployment.VerifyReleaseDirectory(stage, resourcedeployment.ArtifactTrustProduction, filepath.Join(root, publicPath)); err == nil {
		t.Fatal("artifact signed by the previous authority remained trusted after rotation")
	}
}
