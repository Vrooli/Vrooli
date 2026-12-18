package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type acquireDownloader func(context.Context, string, string, func(int64, int64)) error

func (f acquireDownloader) Download(ctx context.Context, url, path string, progress func(int64, int64)) error {
	return f(ctx, url, path, progress)
}

type repoFetcherFunc func(context.Context, RepoSpec, string, func(int64, int64)) error

func (f repoFetcherFunc) Snapshot(ctx context.Context, repo RepoSpec, dir string, progress func(int64, int64)) error {
	return f(ctx, repo, dir, progress)
}

func TestCombinedRepoAndAuxiliaryAssetsPublishOnePinnedTree(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "adapter")
	license := []byte(strings.Repeat("CreativeML Open RAIL-M pinned license text\n", 5))
	licenseHash := hashBytes(license)
	acquirer := Acquirer{
		Root: root,
		RepoFetch: repoFetcherFunc(func(_ context.Context, repo RepoSpec, dir string, _ func(int64, int64)) error {
			if repo.Revision != "immutable-commit" || len(repo.AllowPatterns) != 2 {
				t.Fatalf("repo spec = %+v", repo)
			}
			return os.WriteFile(filepath.Join(dir, "diffusion_pytorch_model.safetensors"), append(make([]byte, 8), '{', '}', '\n'), 0o600)
		}),
		Download: acquireDownloader(func(_ context.Context, url, path string, _ func(int64, int64)) error {
			switch url {
			case "https://models.example/license.txt":
				return os.WriteFile(path, license, 0o600)
			case "https://models.example/pose.task":
				return os.WriteFile(path, bytes.Repeat([]byte{0x2a}, 2048), 0o600)
			default:
				t.Fatalf("unexpected asset URL %q", url)
				return nil
			}
		}),
	}
	source := Source{
		Repo: RepoSpec{RepoID: "org/model", Revision: "immutable-commit", AllowPatterns: []string{"config.json", "diffusion_pytorch_model.safetensors"}},
		Assets: []Asset{
			{URL: "https://models.example/license.txt", Filename: "LICENSE.OpenRAIL-M.txt", Kind: ArtifactConfig, SHA256: licenseHash},
			{URL: "https://models.example/pose.task", Filename: "pose/pose.task", MinBytes: 1024},
		},
	}
	result, err := acquirer.Acquire(context.Background(), source, dest, "", 1400, nil)
	if err != nil {
		t.Fatalf("combined acquisition: %v", err)
	}
	if result.Path != dest || result.Checksum == "" || result.SizeBytes == 0 {
		t.Fatalf("combined receipt = %+v", result)
	}
	if err := acquirer.ValidateInstalled(source, dest, result.Checksum); err != nil {
		t.Fatalf("validate combined installed tree: %v", err)
	}
	sum, size, err := acquirer.ValidateInstalledTree(context.Background(), source, dest)
	if err != nil || sum != result.Checksum || size != result.SizeBytes {
		t.Fatalf("adoption tree sum=%s size=%d err=%v, want sum=%s size=%d", sum, size, err, result.Checksum, result.SizeBytes)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := acquirer.ValidateInstalledTree(canceled, source, dest); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled adoption: %v", err)
	}
	for _, name := range []string{"diffusion_pytorch_model.safetensors", "LICENSE.OpenRAIL-M.txt", "pose/pose.task"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Fatalf("combined install omitted %s: %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dest, "LICENSE.OpenRAIL-M.txt"), bytes.Repeat([]byte("tampered license\n"), 10), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := acquirer.ValidateInstalledTree(context.Background(), source, dest); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("tampered adoption: %v", err)
	}
}

func TestRepoFileSHA256PinsAreCheckedBeforePublicationAndOnReadback(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "adapter")
	weight := []byte("pinned-model-weights")
	config := []byte("{\"conditioning\":\"openpose\"}\n")
	fileSHA := map[string]string{
		"diffusion_pytorch_model.safetensors": hashBytes(weight),
		"config.json":                         hashBytes(config),
	}
	fetcher := repoFetcherFunc(func(_ context.Context, _ RepoSpec, dir string, _ func(int64, int64)) error {
		if err := os.WriteFile(filepath.Join(dir, "diffusion_pytorch_model.safetensors"), weight, 0o600); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "config.json"), config, 0o600)
	})
	source := Source{Repo: RepoSpec{RepoID: "org/model", Revision: "immutable", FileSHA256: fileSHA}}
	acquirer := Acquirer{Root: root, RepoFetch: fetcher}
	result, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil)
	if err != nil {
		t.Fatalf("acquire pinned repo files: %v", err)
	}
	if err := acquirer.ValidateInstalled(source, dest, result.Checksum); err != nil {
		t.Fatalf("validate pinned repo files: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dest, "config.json"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := acquirer.ValidateInstalled(source, dest, result.Checksum); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("tampered pinned config accepted: %v", err)
	}

	fileSHA["diffusion_pytorch_model.safetensors"] = strings.Repeat("0", 64)
	if _, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("mismatched repo file pin accepted: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "diffusion_pytorch_model.safetensors")); err != nil || string(got) != string(weight) {
		t.Fatalf("failed replacement damaged installed model: %q %v", got, err)
	}
}

func TestAcquisitionPublishesOnlyVerifiedReplacement(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "models", "model")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dest, "old.bin")
	if err := os.WriteFile(old, []byte("preserve installed artifact"), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte{0x40}, 2048)
	acquirer := Acquirer{Root: root, Download: acquireDownloader(func(_ context.Context, _, path string, _ func(int64, int64)) error {
		if filepath.Dir(path) == dest {
			t.Fatal("download overwrote published model before verification")
		}
		return os.WriteFile(path, payload, 0o644)
	})}
	source := Source{Assets: []Asset{{URL: "https://example.test/model.bin", Filename: "model.bin", SHA256: strings.Repeat("0", 64)}}}
	if _, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("error = %v", err)
	}
	if got, err := os.ReadFile(old); err != nil || string(got) != "preserve installed artifact" {
		t.Fatalf("failed download destroyed previous model: %q %v", got, err)
	}
	source.Assets[0].SHA256 = ""
	result, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil)
	if err != nil || result.Path != dest || result.SizeBytes != int64(len(payload)) || result.Checksum == "" {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("obsolete artifact survived replacement: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "models"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "model" {
		t.Fatalf("artifacts beside the published model: %v, %v", entries, err)
	}
	left, err := os.ReadDir(StagingRoot(root, dest))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range left {
		if IsStageName(entry.Name()) {
			t.Fatalf("staging artifact retained: %s", entry.Name())
		}
	}
}

func TestCatalogManifestChecksumOverridesOldLocalPin(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "model")
	oldPayload := bytes.Repeat([]byte{0x40}, 2048)
	newPayload := bytes.Repeat([]byte{0x41}, 2048)
	oldSum, newSum := hashBytes(oldPayload), hashBytes(newPayload)
	acquirer := Acquirer{Root: root, Download: acquireDownloader(func(_ context.Context, _, path string, _ func(int64, int64)) error {
		return os.WriteFile(path, newPayload, 0o644)
	})}
	source := Source{Assets: []Asset{{URL: "https://example.test/model.bin", Filename: "model.bin", SHA256: newSum}}}
	if _, err := acquirer.Acquire(context.Background(), source, dest, oldSum, 1, nil); err != nil {
		t.Fatalf("current catalog checksum should supersede prior pin: %v", err)
	}
	if err := acquirer.ValidateInstalled(source, dest, oldSum); err != nil {
		t.Fatalf("validate current manifest artifact: %v", err)
	}
}

func TestAcquisitionMarksPreviousArtifactCleanupFailureUnverified(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "model")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "old.bin"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanupFailure := errors.New("simulated cleanup failure")
	var previousPath string
	acquirer := Acquirer{
		Root: root,
		Download: acquireDownloader(func(_ context.Context, _, path string, _ func(int64, int64)) error {
			return os.WriteFile(path, bytes.Repeat([]byte("n"), 2048), 0o644)
		}),
		removeAll: func(path string) error {
			if strings.HasSuffix(path, ".previous") {
				previousPath = path
				return cleanupFailure
			}
			return os.RemoveAll(path)
		},
	}
	result, err := acquirer.Acquire(context.Background(), Source{Assets: []Asset{{URL: "https://example.test/model.bin", Filename: "model.bin"}}}, dest, "", 1, nil)
	if !errors.Is(err, ErrCleanupUnverified) || !errors.Is(err, cleanupFailure) {
		t.Fatalf("previous cleanup error=%v, want ErrCleanupUnverified wrapping injected failure", err)
	}
	if result.Path != dest {
		t.Fatalf("verified replacement was not published: %+v", result)
	}
	if _, err := os.Stat(previousPath); err != nil {
		t.Fatalf("old artifact missing despite unverified cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "model.bin")); err != nil {
		t.Fatalf("new verified artifact missing: %v", err)
	}
}

func hashBytes(payload []byte) string {
	sum := sha256.Sum256(payload)
	return fmt.Sprintf("%x", sum[:])
}

func TestAcquisitionRefusesEscapingAssetAndLeavesLocalReferenceUntouched(t *testing.T) {
	root := t.TempDir()
	acquirer := Acquirer{Root: root, Download: acquireDownloader(func(context.Context, string, string, func(int64, int64)) error {
		t.Fatal("unsafe download began")
		return nil
	})}
	for _, name := range []string{"../escape.bin", "/escape.bin", `..\escape.bin`} {
		_, err := acquirer.Acquire(context.Background(), Source{Assets: []Asset{{URL: "https://example.test/x", Filename: name}}}, filepath.Join(root, "model"), "", 1, nil)
		if err == nil {
			t.Fatalf("accepted unsafe name %q", name)
		}
	}
	path := filepath.Join(root, "local.bin")
	if err := os.WriteFile(path, []byte("local model"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := acquirer.Acquire(context.Background(), Source{LocalPath: path}, filepath.Join(root, "model"), "", 1, nil)
	if err != nil || result.Path != path || result.SizeBytes != 11 || result.Checksum == "" {
		t.Fatalf("local result = %+v, %v", result, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "local model" {
		t.Fatalf("local reference changed: %q %v", got, err)
	}
}

func TestAcquireAndRevalidatePinnedLocalComponentDirectory(t *testing.T) {
	local := t.TempDir()
	weights := bytes.Repeat([]byte("local weight data"), 256)
	file := filepath.Join(local, "encoder.bin")
	if err := os.WriteFile(file, weights, 0o600); err != nil {
		t.Fatal(err)
	}
	installer := Acquirer{Root: t.TempDir()}
	source := Source{LocalPath: local, Assets: []Asset{{Filename: "encoder.bin", SHA256: hashBytes(weights)}}}
	record, err := installer.Acquire(t.Context(), source, "", "", 0, nil)
	if err != nil || record.Path != local || record.SizeBytes != int64(len(weights)) {
		t.Fatalf("local acquisition = %+v, %v", record, err)
	}
	if err := installer.ValidateInstalled(source, record.Path, record.Checksum); err != nil {
		t.Fatal(err)
	}
	source.Assets[0].SHA256 = hashBytes([]byte("different weights"))
	if _, err := installer.Acquire(t.Context(), source, "", "", 0, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("mismatched local component acquired: %v", err)
	}
	source.Assets[0].SHA256 = hashBytes(weights)
	source.Checksum.Value = hashBytes([]byte("wrong directory"))
	if _, err := installer.Acquire(t.Context(), source, "", "", 0, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("mismatched local tree acquired: %v", err)
	}
}

func TestAcquireRefusesADestinationOutsideTheManagedRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	linked := filepath.Join(root, "escape")
	if err := os.Symlink(outside, linked); err != nil {
		t.Fatal(err)
	}
	wrote := false
	acquirer := Acquirer{Root: root, Download: acquireDownloader(func(context.Context, string, string, func(int64, int64)) error {
		wrote = true
		return nil
	})}
	source := Source{DownloadURL: "https://models.example/model.bin"}
	for name, dest := range map[string]string{
		"sibling directory":       filepath.Join(outside, "model"),
		"parent traversal":        filepath.Join(root, "..", filepath.Base(outside), "model"),
		"symlink out of root":     filepath.Join(linked, "model"),
		"the managed root itself": root,
	} {
		_, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil)
		if !errors.Is(err, ErrOutsideManagedRoot) {
			t.Fatalf("%s: err=%v, want ErrOutsideManagedRoot", name, err)
		}
		if !strings.Contains(err.Error(), "managed root") {
			t.Fatalf("%s: the refusal must say what to do: %v", name, err)
		}
	}
	if wrote {
		t.Fatal("a download started for a destination outside the managed root")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("bytes landed outside the managed root: %v", entries)
	}
}

func TestPinnedGGUFCompositionRejectsProjectorDriftDespiteMatchingPrimary(t *testing.T) {
	root := t.TempDir()
	model := append([]byte("GGUF"), bytes.Repeat([]byte{0x11}, 1024)...)
	projector := append([]byte("GGUF"), bytes.Repeat([]byte{0x22}, 1024)...)
	source := Source{Assets: []Asset{
		{URL: "https://models.example/model.gguf", Filename: "model.gguf", Kind: ArtifactGGUF, SHA256: hashBytes(model)},
		{URL: "https://models.example/mmproj.gguf", Filename: "mmproj.gguf", Kind: ArtifactGGUF, SHA256: hashBytes(projector)},
	}}
	if err := os.WriteFile(filepath.Join(root, "model.gguf"), model, 0o600); err != nil {
		t.Fatal(err)
	}
	projectorPath := filepath.Join(root, "mmproj.gguf")
	if err := os.WriteFile(projectorPath, projector, 0o600); err != nil {
		t.Fatal(err)
	}
	acquirer := Acquirer{}
	first, _, err := acquirer.ValidateInstalledTree(t.Context(), source, root)
	if err != nil || first == hashBytes(model) {
		t.Fatalf("composition identity = %q, error %v", first, err)
	}
	source.TreeSHA256 = first
	if err := acquirer.ValidateInstalled(source, root, hashBytes(model)); err != nil {
		t.Fatalf("expected pinned composition to validate: %v", err)
	}
	extra := filepath.Join(root, "extra.gguf")
	if err := os.WriteFile(extra, model, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := acquirer.ValidateInstalled(source, root, hashBytes(model)); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected undeclared file to invalidate pinned tree, got %v", err)
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	projector[len(projector)-1] ^= 1
	if err := os.WriteFile(projectorPath, projector, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := acquirer.ValidateInstalled(source, root, hashBytes(model)); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected unmodified primary digest to be insufficient, got %v", err)
	}
	if _, _, err := acquirer.ValidateInstalledTree(t.Context(), source, root); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected composition receipt to refuse projector drift, got %v", err)
	}
}

func TestAcquireChecksPinnedTreeBeforeReplacingInstallation(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "caption")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dest, "previous.gguf")
	if err := os.WriteFile(old, []byte("previous install"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := append([]byte("GGUF"), bytes.Repeat([]byte{0x11}, 1024)...)
	projector := append([]byte("GGUF"), bytes.Repeat([]byte{0x22}, 1024)...)
	source := Source{Assets: []Asset{
		{URL: "https://models.example/model.gguf", Filename: "model.gguf", Kind: ArtifactGGUF, SHA256: hashBytes(model)},
		{URL: "https://models.example/mmproj.gguf", Filename: "mmproj.gguf", Kind: ArtifactGGUF, SHA256: hashBytes(projector)},
	}}
	acquirer := Acquirer{Root: root, Download: acquireDownloader(func(_ context.Context, url, path string, _ func(int64, int64)) error {
		switch url {
		case source.Assets[0].URL:
			return os.WriteFile(path, model, 0o600)
		case source.Assets[1].URL:
			return os.WriteFile(path, projector, 0o600)
		default:
			return fmt.Errorf("unexpected URL %q", url)
		}
	})}
	source.TreeSHA256 = hashBytes(model)
	if _, err := acquirer.Acquire(t.Context(), source, dest, "", 1, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected incorrect tree pin to refuse publication, got %v", err)
	}
	if got, err := os.ReadFile(old); err != nil || string(got) != "previous install" {
		t.Fatalf("previous installation = %q, error %v", got, err)
	}
	source.TreeSHA256 = hashBytes([]byte("mmproj.gguf\x00" + hashBytes(projector) + "\nmodel.gguf\x00" + hashBytes(model) + "\n"))
	result, err := acquirer.Acquire(t.Context(), source, dest, "", 1, nil)
	if err != nil || result.Checksum != hashBytes(model) {
		t.Fatalf("acquisition = %+v, error %v", result, err)
	}
	if err := acquirer.ValidateInstalled(source, dest, result.Checksum); err != nil {
		t.Fatalf("read back installed bundle: %v", err)
	}
}
