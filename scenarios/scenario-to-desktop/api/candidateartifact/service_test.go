package candidateartifact

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"scenario-to-desktop-api/artifactcustody"
)

type fakeSource struct {
	metadata        ReleaseMetadata
	archive         []byte
	gets, downloads int
}

func (f *fakeSource) GetRelease(context.Context, string) (ReleaseMetadata, error) {
	f.gets++
	return f.metadata, nil
}
func (f *fakeSource) DownloadBundle(_ context.Context, _ string, _ ReleaseMetadata, path string) error {
	f.downloads++
	return os.WriteFile(path, f.archive, 0600)
}

type fakeUI struct{ calls int }

func (f *fakeUI) Build(_ context.Context, root string) error {
	f.calls++
	return verifyLPBSSourceTree(root)
}

type fakeBuilder struct {
	path  string
	calls int
}

func (f *fakeBuilder) Build(_ context.Context, _, _, _ string) (BuildResult, error) {
	f.calls++
	return BuildResult{ArtifactPath: f.path, SignatureDigest: "sha512:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", SignerRef: "gpg:test-key"}, nil
}

func TestMaterializeUsesPinnedSourceAndReturnsDurableReplay(t *testing.T) {
	root := t.TempDir()
	archive := sourceArchive(t)
	archiveHash := sha256.Sum256(archive)
	archiveDigest := hex.EncodeToString(archiveHash[:])
	releaseDigest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	source := &fakeSource{archive: archive, metadata: ReleaseMetadata{ReleaseDigest: releaseDigest, Complete: true, SourceCommit: "commit-123", SourceSnapshot: "pinned-git-commit", SourceContentManifestSHA: releaseDigest, BundleSHA256: archiveDigest, BundleSize: int64(len(archive))}}
	artifactPath := filepath.Join(root, "candidate.AppImage")
	if err := os.WriteFile(artifactPath, []byte("signed-candidate-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	ui, builder := &fakeUI{}, &fakeBuilder{path: artifactPath}
	custody, err := artifactcustody.New(filepath.Join(root, "custody"))
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(source, ui, builder, custody, filepath.Join(root, "work"))
	if err != nil {
		t.Fatal(err)
	}
	intent := CandidateIntent{CandidateIntentID: "intent-1", Scenario: LPBSScenario, ProfileID: "profile", CandidateCommit: "commit-123", Targets: []TargetIdentity{{ID: TargetLinuxX64, Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 1, DestinationRevisionID: "dest-1", AuthorizationEpoch: 1, SourceReleaseDigest: releaseDigest, ProfileRevision: "profile-r1", ExpectedLinuxSignerRef: "gpg:test-key", PolicyDigest: "sha256:policy"}
	first, err := service.Materialize(context.Background(), intent)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Materialize(context.Background(), intent)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Artifacts) != 1 || len(second.Artifacts) != 1 || first.Artifacts[0].ObjectID != second.Artifacts[0].ObjectID {
		t.Fatalf("retry did not return stable custody ref: %#v %#v", first.Artifacts, second.Artifacts)
	}
	if first.SourceBuildIdentity.DependencyLockDigest == "" || first.SourceBuildIdentity.BuildInputs["linux_signer_ref"] != intent.ExpectedLinuxSignerRef || !reflect.DeepEqual(first.SourceBuildIdentity, second.SourceBuildIdentity) {
		t.Fatalf("source-derived build identity missing or unstable: %#v / %#v", first.SourceBuildIdentity, second.SourceBuildIdentity)
	}
	if source.gets != 1 || source.downloads != 1 || ui.calls != 1 || builder.calls != 1 {
		t.Fatalf("retry rebuilt or refetched source: source=%+v ui=%d builds=%d", source, ui.calls, builder.calls)
	}
}

func sourceArchive(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	files := map[string]string{
		"scenarios/landing-page-business-suite/cloud-manifest.json":                  "{}",
		"scenarios/landing-page-business-suite/ui/package.json":                      "{\"packageManager\":\"pnpm@10.34.9+sha512.test\"}",
		"scenarios/landing-page-business-suite/ui/pnpm-lock.yaml":                    "lockfileVersion: '9.0'",
		"scenarios/landing-page-business-suite/ui/src/main.ts":                       "export {}",
		"scenarios/landing-page-business-suite/platforms/electron/package.json":      "{\"devDependencies\":{\"electron\":\"44.7.2\",\"electron-builder\":\"^26.0.12\"},\"engines\":{\"node\":\">=18.0.0\"}}",
		"scenarios/landing-page-business-suite/platforms/electron/package-lock.json": "{}",
		"scenarios/landing-page-business-suite/platforms/electron/src/main.js":       "",
	}
	for name, content := range files {
		data := []byte(content)
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
