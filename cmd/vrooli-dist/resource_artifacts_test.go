package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	rendererprofile "github.com/vrooli/vrooli/packages/resource-deployment/rendererprofile"
)

func TestFinalizeReleaseArtifactStagingReportsStageCauseBeforeChecksumError(t *testing.T) {
	out := filepath.Join(t.TempDir(), "empty")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	stageFailure := fmt.Errorf("stage Kokoro Linux artifact: wheel-only resolver failed")
	err := finalizeReleaseArtifactStaging(out, []error{stageFailure})
	if !errors.Is(err, stageFailure) || !strings.Contains(err.Error(), "wheel-only resolver failed") {
		t.Fatalf("stage cause was hidden: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(out, "SHA256SUMS")); !os.IsNotExist(statErr) {
		t.Fatalf("failed staging wrote a checksum manifest: %v", statErr)
	}
}

func TestManagedRendererTreeStagesVerifiedReleaseV1AndRefusesOverwrite(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	source := filepath.Join(root, "managed")
	if err := os.MkdirAll(filepath.Join(source, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "bin", "renderer"), []byte("pinned renderer"), 0o755); err != nil {
		t.Fatal(err)
	}
	digest, err := binaryfetch.TreeDigest(source)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "release")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := rendererprofile.ManagedTree{Selector: "blender", SourceRoot: source, ArtifactName: "tool_blender-renderer_linux_amd64", TreeSHA256: digest, Role: "renderer-profile:blender", Provenance: "verified-managed-tree; development-local; non-promotable"}
	if err := stageVerifiedRendererTree(ctx, spec, out); err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseChecksumManifest(out); err != nil {
		t.Fatal(err)
	}
	manifest, _, err := resourcedeployment.VerifyReleaseDirectory(out, resourcedeployment.ArtifactTrustDevelopmentLocal, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, artifact := range manifest.Artifacts {
		if artifact.Name == spec.ArtifactName {
			found = true
			if artifact.Role != spec.Role || artifact.UpstreamProvenance != spec.Provenance || artifact.SHA256 != digest || artifact.OS != "linux" || artifact.Arch != "amd64" {
				t.Fatalf("release artifact metadata = %+v", artifact)
			}
		}
	}
	if !found {
		t.Fatal("verified renderer package missing from release-v1 manifest")
	}
	if err := os.WriteFile(filepath.Join(source, "bin", "renderer"), []byte("changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := stageVerifiedRendererTree(ctx, spec, out); err == nil {
		t.Fatal("staging overwrote an existing renderer package")
	}
	staged, err := os.ReadFile(filepath.Join(out, spec.ArtifactName, "bin", "renderer"))
	if err != nil || string(staged) != "pinned renderer" {
		t.Fatalf("existing staged bytes changed: %q, %v", staged, err)
	}
	candidate := filepath.Join(root, "candidate")
	if err := os.Mkdir(candidate, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(candidate, "new"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publishRendererDirectory(candidate, filepath.Join(out, spec.ArtifactName)); err == nil {
		t.Fatal("atomic directory publication replaced existing package")
	}
}

func TestManagedRendererSelectorRejectsUnknownBeforeStaging(t *testing.T) {
	out := t.TempDir()
	err := stageManagedRendererProfiles(context.Background(), []string{"arbitrary"}, out)
	if err == nil || !strings.Contains(err.Error(), "unsupported renderer profile") {
		t.Fatalf("unknown selector error = %v", err)
	}
	entries, readErr := os.ReadDir(out)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("unknown selector staged files: %+v", entries)
	}
}

func TestManagedRendererStageRejectsExistingDeclarationWithoutChangingIt(t *testing.T) {
	out := t.TempDir()
	path := filepath.Join(out, rendererProfilesFile)
	before := []byte(`[{"tool_id":"future-tool","profile_id":"","os":"","architecture":"","tree_sha256":"bad"}]\n`)
	if err := os.WriteFile(path, before, 0o644); err != nil {
		t.Fatal(err)
	}
	err := stageManagedRendererProfiles(context.Background(), []string{"blender"}, out)
	if err == nil || !strings.Contains(err.Error(), "declaration already exists") {
		t.Fatalf("existing declaration error = %v", err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(after, before) {
		t.Fatalf("existing declaration changed: %q, %v", after, readErr)
	}
	if _, err := os.Stat(filepath.Join(out, "tool_blender-renderer_linux_amd64")); !os.IsNotExist(err) {
		t.Fatalf("package was staged before declaration collision: %v", err)
	}
}

func TestRendererProfileIndexExclusiveWritePreservesConcurrentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), rendererProfilesFile)
	winner := []byte("concurrent publisher\n")
	if err := os.WriteFile(path, winner, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileExclusive(path, []byte("renderer profiles\n"), 0o644); err == nil {
		t.Fatal("exclusive declaration write replaced a concurrent file")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, winner) {
		t.Fatalf("concurrent declaration changed: %q, %v", after, err)
	}
}

func TestComposedAcquisitionIsDeterministicAndNamesUnavailableStep(t *testing.T) {
	// Use a real tar.gz fixture so this test covers the same extraction path as
	// runtime/source composition without downloading a platform artifact.
	buildArchive := func(name, contents string) []byte {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tarWriter := tar.NewWriter(gz)
		_ = tarWriter.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(contents))})
		_, _ = tarWriter.Write([]byte(contents))
		_ = tarWriter.Close()
		_ = gz.Close()
		return b.Bytes()
	}
	archiveBytesA := buildArchive("bin/a", "alpha")
	archiveBytesB := buildArchive("lib/b", "beta")
	resourceRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(resourceRoot, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	localContents := []byte("gamma")
	if err := os.WriteFile(filepath.Join(resourceRoot, "server", "server.py"), localContents, 0o644); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := archiveBytesA
		if r.URL.Path == "/b" {
			value = archiveBytesB
		}
		_, _ = w.Write(value)
	}))
	defer server.Close()
	digest := func(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
	target := binaryfetch.AcquisitionTarget{Layout: "dir", ArtifactSHA256: strings.Repeat("0", 64), Compose: []binaryfetch.ComposeStep{
		{Role: "first", Kind: "url", Dest: "one", URL: server.URL + "/a", SHA256: digest(archiveBytesA), Archive: "tar.gz"},
		{Role: "second", Kind: "url", Dest: "two", URL: server.URL + "/b", SHA256: digest(archiveBytesB), Archive: "tar.gz"},
		{Role: "application", Kind: "local", Dest: "source/server.py", Source: "server/server.py"},
	}}
	wantLocalDigest := sha256.Sum256(localContents)
	wantLocalDigestHex := hex.EncodeToString(wantLocalDigest[:])
	first, second := t.TempDir(), t.TempDir()
	requireCompose := func(root string) string {
		t.Helper()
		if err := composeAcquisitionTarget(context.Background(), target, resourceRoot, root, resourcedeployment.Platform{OS: "linux", Arch: "amd64"}); err != nil {
			t.Fatal(err)
		}
		composeManifest, err := os.ReadFile(filepath.Join(root, ".vrooli-compose-manifest.json"))
		if err != nil || !strings.Contains(string(composeManifest), wantLocalDigestHex) {
			t.Fatalf("compose manifest omitted local source digest %s: %s (%v)", wantLocalDigestHex, composeManifest, err)
		}
		digest, err := binaryfetch.TreeDigest(root)
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	firstDigest, secondDigest := requireCompose(first), requireCompose(second)
	if firstDigest != secondDigest {
		t.Fatalf("composed tree digest changed across runs: %s != %s", firstDigest, secondDigest)
	}
	platform := resourcedeployment.Platform{OS: "linux", Arch: "amd64"}
	bounded := target.Compose[0]
	bounded.DownloadBytes = int64(len(archiveBytesA))
	bounded.MaxExpandedBytes = int64(len("alpha"))
	bounded.MaxEntries = 1
	if err := runComposeStep(context.Background(), bounded, resourceRoot, t.TempDir(), platform); err != nil {
		t.Fatalf("exact archive bounds rejected: %v", err)
	}
	shortDownload := bounded
	shortDownload.DownloadBytes--
	shortExpansion := bounded
	shortExpansion.MaxExpandedBytes--
	for name, step := range map[string]binaryfetch.ComposeStep{"download": shortDownload, "expansion": shortExpansion} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := runComposeStep(context.Background(), step, resourceRoot, root, platform); err == nil {
				t.Fatal("over-limit archive was accepted")
			}
			if _, err := os.Stat(filepath.Join(root, step.Dest)); !os.IsNotExist(err) {
				t.Fatalf("over-limit archive published the destination: %v", err)
			}
		})
	}
	bad := target
	bad.Compose = []binaryfetch.ComposeStep{{Role: "missing", Kind: "url", Dest: ".", URL: server.URL + "/missing", SHA256: strings.Repeat("f", 64), Archive: "tar.gz"}}
	err := composeAcquisitionTarget(context.Background(), bad, t.TempDir(), t.TempDir(), resourcedeployment.Platform{OS: "windows", Arch: "amd64"})
	var stepErr *ComposeStepError
	if !errors.As(err, &stepErr) || stepErr.Role != "missing" {
		t.Fatalf("compose error = %v", err)
	}
}

func TestLocalComposeCopiesRegularFilesAndRejectsUnsafePaths(t *testing.T) {
	resourceRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(resourceRoot, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(resourceRoot, "server", "server.py")
	if err := os.WriteFile(sourcePath, []byte("print('ready')\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	// Set the fixture mode explicitly: os.WriteFile applies the ambient umask,
	// so a restrictive umask (for example 0077) would create 0600 instead.
	if err := os.Chmod(sourcePath, 0o640); err != nil {
		t.Fatal(err)
	}
	sourceInfo, err := os.Stat(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	artifactRoot := t.TempDir()
	step := binaryfetch.ComposeStep{Role: "application", Kind: "local", Source: "server/server.py", Dest: "source/server.py"}
	if err := runComposeStep(context.Background(), step, resourceRoot, artifactRoot, resourcedeployment.Platform{OS: "linux", Arch: "amd64"}); err != nil {
		t.Fatal(err)
	}
	stagedPath := filepath.Join(artifactRoot, "source", "server.py")
	contents, err := os.ReadFile(stagedPath)
	if err != nil || string(contents) != "print('ready')\n" {
		t.Fatalf("staged local file = %q, %v", contents, err)
	}
	info, err := os.Stat(stagedPath)
	if err != nil || info.Mode().Perm() != sourceInfo.Mode().Perm() || info.Mode().Perm() != 0o640 {
		t.Fatalf("staged local mode = %v, source mode = %v, %v", info.Mode(), sourceInfo.Mode(), err)
	}
	if err := runComposeStep(context.Background(), step, resourceRoot, artifactRoot, resourcedeployment.Platform{OS: "linux", Arch: "amd64"}); err == nil {
		t.Fatal("local compose overwrote an existing destination")
	}

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(artifactRoot, "escape")); err != nil {
		t.Fatal(err)
	}
	unsafeDestination := step
	unsafeDestination.Dest = "escape/server.py"
	if err := runComposeStep(context.Background(), unsafeDestination, resourceRoot, artifactRoot, resourcedeployment.Platform{OS: "linux", Arch: "amd64"}); err == nil {
		t.Fatal("local compose followed a destination symlink outside the artifact root")
	}
	if _, err := os.Stat(filepath.Join(outside, "server.py")); !os.IsNotExist(err) {
		t.Fatalf("unsafe destination was written: %v", err)
	}

	outsideSource := filepath.Join(t.TempDir(), "outside.py")
	if err := os.WriteFile(outsideSource, []byte("unsafe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSource, filepath.Join(resourceRoot, "server", "outside.py")); err != nil {
		t.Fatal(err)
	}
	unsafeSource := step
	unsafeSource.Source = "server/outside.py"
	unsafeSource.Dest = "source/outside.py"
	if err := runComposeStep(context.Background(), unsafeSource, resourceRoot, artifactRoot, resourcedeployment.Platform{OS: "linux", Arch: "amd64"}); err == nil {
		t.Fatal("local compose accepted a symlink source")
	}
}

func TestLocalComposePreservesRestrictiveSourceMode(t *testing.T) {
	resourceRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(resourceRoot, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(resourceRoot, "server", "server.py")
	if err := os.WriteFile(sourcePath, []byte("print('private')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sourcePath, 0o600); err != nil {
		t.Fatal(err)
	}
	artifactRoot := t.TempDir()
	step := binaryfetch.ComposeStep{Role: "application", Kind: "local", Source: "server/server.py", Dest: "source/server.py"}
	if err := runComposeStep(context.Background(), step, resourceRoot, artifactRoot, resourcedeployment.Platform{OS: "linux", Arch: "amd64"}); err != nil {
		t.Fatal(err)
	}
	stagedPath := filepath.Join(artifactRoot, "source", "server.py")
	info, err := os.Stat(stagedPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("staged restrictive mode = %v, %v", info, err)
	}
}

func TestResourceArtifactCacheIncludesLocalComposeSourceDigest(t *testing.T) {
	resourceRoot := t.TempDir()
	for _, dir := range []string{"cli", "server"} {
		if err := os.MkdirAll(filepath.Join(resourceRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(resourceRoot, "resource.json"), []byte(`{"name":"fixture"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	localSource := filepath.Join(resourceRoot, "server", "server.py")
	if err := os.WriteFile(localSource, []byte("version one"), 0o644); err != nil {
		t.Fatal(err)
	}
	acquisition := &resourcedeployment.ManagedService{Acquisition: &binaryfetch.Acquisition{Kind: "composed", Targets: []binaryfetch.AcquisitionTarget{{When: map[string]string{"os": "linux", "arch": "amd64"}, Compose: []binaryfetch.ComposeStep{{Role: "application", Kind: "local", Source: "server/server.py", Dest: "source/server.py"}}}}}}
	target := resourceBuildTarget{Resource: "fixture", Platform: resourcedeployment.Platform{OS: "linux", Arch: "amd64"}, Module: "cli", Driver: "test", Manifest: resourceArtifactManifest{Name: "fixture", ManagedService: acquisition}}
	cacheRoot, outputRoot := filepath.Join(t.TempDir(), "cache"), t.TempDir()
	builds := 0
	build := func(_ context.Context, _ string, staging string, _ resourceBuildTarget) error {
		builds++
		return os.WriteFile(filepath.Join(staging, "artifact.bin"), []byte("test artifact"), 0o644)
	}
	for range 2 {
		if _, err := stageResourceTargetCachedWithBuilder(context.Background(), resourceRoot, outputRoot, cacheRoot, target, build); err != nil {
			t.Fatal(err)
		}
	}
	if builds != 1 {
		t.Fatalf("unchanged local source caused %d builds, want cache hit", builds)
	}
	if err := os.WriteFile(localSource, []byte("version two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := stageResourceTargetCachedWithBuilder(context.Background(), resourceRoot, outputRoot, cacheRoot, target, build); err != nil {
		t.Fatal(err)
	}
	if builds != 2 {
		t.Fatalf("changed local source reused stale cache; builds=%d", builds)
	}
}

func TestDeferredResourceTargetsRecordsRuntimeFacts(t *testing.T) {
	manifest := resourceArtifactManifest{Name: "whisper"}
	manifest.ManagedService = &resourcedeployment.ManagedService{Acquisition: &binaryfetch.Acquisition{Kind: "oci-image", Targets: []binaryfetch.AcquisitionTarget{
		{When: map[string]string{"os": "linux", "arch": "amd64", "accel.backends": "has:vulkan"}, Kind: "oci-image", Image: "ghcr.io/example/whisper@sha256:" + strings.Repeat("a", 64)},
		{When: map[string]string{"os": "linux", "arch": "amd64"}, Kind: "oci-image", Image: "ghcr.io/example/whisper@sha256:" + strings.Repeat("b", 64)},
	}}}
	got := deferredResourceTargets(manifest, resourcedeployment.Platform{OS: "linux", Arch: "amd64"})
	if len(got) != 1 || got[0].TargetIndex != 0 || len(got[0].AbsentFacts) != 1 || got[0].AbsentFacts[0] != "accel.backends" {
		t.Fatalf("deferred = %#v", got)
	}
}

func TestWriteReleaseChecksumManifestIsDeterministicAndUnsigned(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "controller_linux_amd64"), []byte("controller"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service_linux_amd64"), []byte("server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "deferred-resource-targets-v1.json"), []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := updateReleaseArtifactMetadata(dir, "controller_linux_amd64", releaseArtifactMetadata{Role: "resource-controller", Provenance: "controller-build"}); err != nil {
		t.Fatal(err)
	}
	if err := updateReleaseArtifactMetadata(dir, "service_linux_amd64", releaseArtifactMetadata{Role: "managed-service", Provenance: "upstream-digest"}); err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseChecksumManifest(dir); err != nil {
		t.Fatalf("write checksum manifest: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest) == 0 || !strings.Contains(string(manifest), "controller_linux_amd64") || !strings.Contains(string(manifest), "service_linux_amd64") {
		t.Fatalf("unexpected checksum manifest: %s", manifest)
	}
	if strings.Contains(string(manifest), "deferred-resource-targets-v1.json") {
		t.Fatalf("metadata sidecar must not be signed as an artifact: %s", manifest)
	}
	if _, err := os.Stat(filepath.Join(dir, "SHA256SUMS.sig")); !os.IsNotExist(err) {
		t.Fatalf("source staging must not create a release signature, stat error: %v", err)
	}
	first, err := os.ReadFile(filepath.Join(dir, "release-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := resourcedeployment.LoadReleaseManifest(dir)
	if err != nil || len(parsed.Artifacts) != 2 {
		t.Fatalf("release manifest = %#v, err=%v", parsed, err)
	}
	if parsed.Artifacts[0].Role != "resource-controller" || parsed.Artifacts[1].Role != "managed-service" {
		t.Fatalf("release roles = %#v", parsed.Artifacts)
	}
	if err := writeReleaseChecksumManifest(dir); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(dir, "release-manifest.json"))
	if err != nil || string(first) != string(second) {
		t.Fatalf("release manifest must be deterministic: %v", err)
	}
}

func TestReleaseArtifactPlatformRecognizesControllerSidecars(t *testing.T) {
	for _, name := range []string{"resource-postgres_linux_amd64", "resource-postgres_linux_amd64.build.json", "resource-postgres_linux_amd64.manifest.json"} {
		osName, arch := releaseArtifactPlatform(name)
		if osName != "linux" || arch != "amd64" {
			t.Errorf("releaseArtifactPlatform(%q) = (%q, %q), want linux/amd64", name, osName, arch)
		}
	}
}

func TestWriteReleaseChecksumManifestAuthenticatesDirectoryServiceTree(t *testing.T) {
	dir := t.TempDir()
	service := filepath.Join(dir, "sherpa-onnx-server_linux_amd64")
	if err := os.MkdirAll(filepath.Join(service, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(service, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, contents := range map[string]string{
		filepath.Join(service, "server", "sherpa-onnx-server"):   "adapter",
		filepath.Join(service, "lib", "libsherpa-onnx-c-api.so"): "sherpa",
		filepath.Join(service, "lib", "libonnxruntime.so"):       "onnx",
	} {
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := updateReleaseArtifactMetadata(dir, "sherpa-onnx-server_linux_amd64", releaseArtifactMetadata{
		Role:       "managed-service",
		Provenance: "release-signed-vrooli-adapter",
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseChecksumManifest(dir); err != nil {
		t.Fatalf("write checksum manifest: %v", err)
	}

	digest, err := binaryfetch.TreeDigest(service)
	if err != nil {
		t.Fatal(err)
	}
	checksums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(checksums), digest+"  sherpa-onnx-server_linux_amd64") {
		t.Fatalf("directory tree digest missing from checksums: %s", checksums)
	}
	release, err := resourcedeployment.LoadReleaseManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(release.Artifacts) != 1 || release.Artifacts[0].SHA256 != digest || release.Artifacts[0].Role != "managed-service" {
		t.Fatalf("directory release artifact = %#v", release.Artifacts)
	}
}

func TestStageManagedServiceArtifactAcquiresAndVerifiesDirectoryTree(t *testing.T) {
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(gz)
	entries := map[string]string{
		"server/sherpa-onnx-server":   strings.Repeat("adapter", 256),
		"lib/libsherpa-onnx-c-api.so": strings.Repeat("sherpa", 256),
		"lib/libonnxruntime.so":       strings.Repeat("onnx", 256),
	}
	for name, contents := range entries {
		if err := tarWriter.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(contents))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarWriter.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	var expandedBytes int64
	for _, contents := range entries {
		expandedBytes += int64(len(contents))
	}
	archiveSum := sha256.Sum256(archive.Bytes())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive.Bytes())
	}))
	defer server.Close()

	tree := t.TempDir()
	for name, contents := range entries {
		path := filepath.Join(tree, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	treeDigest, err := binaryfetch.TreeDigest(tree)
	if err != nil {
		t.Fatal(err)
	}

	manifest := resourceArtifactManifest{
		Name:   "sherpa-onnx",
		Driver: "managed-service",
		ManagedService: &resourcedeployment.ManagedService{
			ArtifactRole:    "managed-service",
			ProvenanceClass: "release-signed-vrooli-adapter",
			Artifact: resourcedeployment.ServiceArtifact{
				Path: "server/sherpa-onnx-server", Version: "1.13.2-vrooli.1", Layout: "dir",
				EntryPath: "server/sherpa-onnx-server", BundleArtifact: "sherpa-onnx-server_${os}_${arch}",
				SHA256ByPlatform: map[string]string{"linux-amd64": treeDigest},
			},
			Acquisition: &binaryfetch.Acquisition{
				Kind: "url",
				Targets: []binaryfetch.AcquisitionTarget{{
					When: map[string]string{"os": "linux", "arch": "amd64"}, URL: server.URL,
					SHA256: hex.EncodeToString(archiveSum[:]), ArtifactSHA256: treeDigest,
					Archive: "tar.gz", Layout: "dir", BinPath: "server/sherpa-onnx-server",
					DownloadBytes: int64(archive.Len()), MaxExpandedBytes: expandedBytes, MaxEntries: int64(len(entries)),
				}},
			},
		},
	}
	out := t.TempDir()
	staged, err := stageManagedServiceArtifact(context.Background(), manifest, t.TempDir(), out, resourcedeployment.Platform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("stage managed-service directory: %v", err)
	}
	if staged.File != "sherpa-onnx-server_linux_amd64" || staged.Version != "1.13.2-vrooli.1" {
		t.Fatalf("staged artifact = %#v", staged)
	}
	if _, err := os.Stat(filepath.Join(out, staged.File, "server", "sherpa-onnx-server")); err != nil {
		t.Fatalf("staged server entry missing: %v", err)
	}
	if got, err := binaryfetch.TreeDigest(filepath.Join(out, staged.File)); err != nil || got != treeDigest {
		t.Fatalf("staged tree digest = %q, %v; want %q", got, err, treeDigest)
	}
	manifest.ManagedService.Acquisition.Targets[0].MaxEntries--
	rejected := t.TempDir()
	_, err = stageManagedServiceArtifact(context.Background(), manifest, t.TempDir(), rejected, resourcedeployment.Platform{OS: "linux", Arch: "amd64"})
	var violation *binaryfetch.ArchiveError
	if !errors.As(err, &violation) {
		t.Fatalf("expected archive entry limit error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(rejected, staged.File)); !os.IsNotExist(err) {
		t.Fatalf("over-limit release published an artifact: %v", err)
	}
}

func TestRunVerifiesGenericReleaseManifestInDevelopmentLocalMode(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "controller_linux_amd64"), []byte("controller"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := updateReleaseArtifactMetadata(dir, "controller_linux_amd64", releaseArtifactMetadata{Role: "resource-controller", Provenance: "controller-build"}); err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseChecksumManifest(dir); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"--verify-release-manifest", "--release-artifact-root", dir, "--trust-mode", "development-local"}); got != 0 {
		t.Fatalf("development-local verification exit code = %d, want 0", got)
	}
	if got := run([]string{"--verify-release-manifest", "--root", dir, "--release-artifact-root", dir, "--trust-mode", "production"}); got != 1 {
		t.Fatalf("unsigned production verification exit code = %d, want 1", got)
	}
}

func TestResourceArtifactBuildTargetsIncludeOnlyDeclaredBundledPlatforms(t *testing.T) {
	manifest := resourceArtifactManifest{Name: "fixture", Driver: "managed-service"}
	manifest.CLI.Adapter.ModuleDir = "cli"
	manifest.CLI.Distribution.Kind = "prebuilt_artifact"
	manifest.CLI.Distribution.ArtifactName = "resource-fixture_${os}_${arch}"
	manifest.Deployment.Profiles = map[string]resourcedeployment.Profile{
		"desktop": {
			Linux:   &resourcedeployment.Target{Support: "conditional", Mode: "bundled-service", Architectures: []string{"amd64", "arm64"}},
			MacOS:   &resourcedeployment.Target{Support: "unsupported", Mode: "bundled-service", Architectures: []string{"amd64"}},
			Windows: &resourcedeployment.Target{Support: "conditional", Mode: "remote-service", Architectures: []string{"amd64"}},
		},
	}
	targets, err := resourceArtifactBuildTargets(manifest)
	if err != nil {
		t.Fatalf("resourceArtifactBuildTargets: %v", err)
	}
	if len(targets) != 2 || targets[0].Platform.String() != "linux-amd64" || targets[1].Platform.String() != "linux-arm64" {
		t.Fatalf("targets = %#v", targets)
	}
	if targets[0].Artifact != "resource-fixture_linux_amd64" {
		t.Fatalf("artifact = %q", targets[0].Artifact)
	}
}

func TestResourceArtifactBuildTargetsRejectIncompleteBundledContract(t *testing.T) {
	manifest := resourceArtifactManifest{Name: "fixture"}
	manifest.CLI.Distribution.Kind = "prebuilt_artifact"
	manifest.Deployment.Profiles = map[string]resourcedeployment.Profile{
		"desktop": {Linux: &resourcedeployment.Target{Support: "conditional", Mode: "bundled-client", Architectures: []string{"amd64"}}},
	}
	if _, err := resourceArtifactBuildTargets(manifest); err == nil {
		t.Fatal("expected incomplete bundled contract to be rejected")
	}
}

func TestStageResourceTargetCachedReusesVerifiedSourcePlatformStep(t *testing.T) {
	root := t.TempDir()
	resourceDir := filepath.Join(root, "fixture")
	moduleDir := filepath.Join(resourceDir, "cli")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resourceDir, "resource.json"), []byte(`{"name":"fixture"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	moduleSource := filepath.Join(moduleDir, "main.go")
	if err := os.WriteFile(moduleSource, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module fixture\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := resourceBuildTarget{Resource: "fixture", Platform: resourcedeployment.Platform{OS: "linux", Arch: "amd64"}, Artifact: "resource-fixture_linux_amd64", Module: "cli", Manifest: resourceArtifactManifest{Name: "fixture"}}
	cacheRoot, outputRoot := filepath.Join(root, "cache"), filepath.Join(root, "release")
	builds := 0
	builder := func(_ context.Context, _, staging string, target resourceBuildTarget) error {
		builds++
		for name, contents := range map[string]string{
			target.Artifact:                    "controller",
			target.Artifact + ".manifest.json": "manifest",
			target.Artifact + ".build.json":    "build metadata",
		} {
			if err := os.WriteFile(filepath.Join(staging, name), []byte(contents), 0o644); err != nil {
				return err
			}
		}
		return nil
	}
	stage := func() error {
		_, err := stageResourceTargetCachedWithBuilder(context.Background(), resourceDir, outputRoot, cacheRoot, target, builder)
		return err
	}
	if err := stage(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(outputRoot, target.Artifact)); err != nil {
		t.Fatal(err)
	}
	if err := stage(); err != nil {
		t.Fatal(err)
	}
	if builds != 1 {
		t.Fatalf("build count after cache hit = %d, want one", builds)
	}
	if _, err := os.Stat(filepath.Join(outputRoot, target.Artifact)); err != nil {
		t.Fatalf("cache hit did not restage artifact: %v", err)
	}
	if err := os.WriteFile(moduleSource, []byte("package main\n// changed source identity\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := stage(); err != nil {
		t.Fatal(err)
	}
	if builds != 2 {
		t.Fatalf("build count after source change = %d, want a new source-keyed build", builds)
	}
}

func TestSplitArtifactSelectionRejectsEmptyAndDuplicateEntries(t *testing.T) {
	got, err := splitArtifactSelection("postgres, vault")
	if err != nil || len(got) != 2 || got[0] != "postgres" || got[1] != "vault" {
		t.Fatalf("selection = %#v, err=%v", got, err)
	}
	for _, input := range []string{"postgres,,vault", "postgres,postgres"} {
		if _, err := splitArtifactSelection(input); err == nil {
			t.Errorf("splitArtifactSelection(%q) unexpectedly succeeded", input)
		}
	}
}

func TestStageDocParseWASIStagesAndChecksumsArtifact(t *testing.T) {
	root := t.TempDir()
	artifactDir := filepath.Join(root, "resources", "doc-parse", "artifacts")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "doc-parse.wasm"), []byte("wasi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "doc-parse.wasm.sha256"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "release")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := stageDocParseWASI(root, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "doc-parse.wasm")); err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseChecksumManifest(out); err != nil {
		t.Fatal(err)
	}
	checksums, err := os.ReadFile(filepath.Join(out, "SHA256SUMS"))
	if err != nil || !strings.Contains(string(checksums), "doc-parse.wasm") {
		t.Fatalf("checksums = %s, err = %v", checksums, err)
	}
}

func TestInstalledServiceBinaryRequiresBothPinsAndRegularFile(t *testing.T) {
	store := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", store)
	body := []byte("pinned bytes")
	manifest := resourceArtifactManifest{Name: "fixture", ManagedService: &resourcedeployment.ManagedService{
		Acquisition: &binaryfetch.Acquisition{Kind: "url"},
	}}
	target := binaryfetch.AcquisitionTarget{Layout: "file", Archive: "none", Mode: "0755", SHA256: fmt.Sprintf("%x", sha256.Sum256(body))}
	artifact := resourcedeployment.ServiceArtifact{Path: "server/app", Version: "1", SHA256: target.SHA256}
	path := filepath.Join(store, "fixture", artifact.Version, "app")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o755); err != nil {
		t.Fatal(err)
	}
	find := func() string { return installedServiceBinary(t.Context(), manifest, artifact, target, "app") }
	if find() != path {
		t.Fatal("verified local file not reused")
	}
	target.SHA256 = strings.Repeat("0", 64)
	if find() != "" {
		t.Fatal("acquisition mismatch accepted")
	}
	target.SHA256 = artifact.SHA256
	if err := os.WriteFile(path, []byte("changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if find() != "" {
		t.Fatal("altered file accepted")
	}
}
