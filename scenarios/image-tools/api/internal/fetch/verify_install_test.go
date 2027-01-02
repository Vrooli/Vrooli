package fetch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCombinedReceiptBindsTreeAndRepoPinsAfterAssembly(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "m")
	original := []byte(strings.Repeat("a", 2048))
	a := Acquirer{Root: root, RepoFetch: repoFetcherFunc(func(_ context.Context, _ RepoSpec, dir string, _ func(int64, int64)) error {
		return os.WriteFile(filepath.Join(dir, "primary"), original, 0o600)
	}), Download: acquireDownloader(func(_ context.Context, _, p string, _ func(int64, int64)) error {
		return os.WriteFile(p, []byte(strings.Repeat("b", 2048)), 0o600)
	})}
	s := Source{Repo: RepoSpec{RepoID: "org/model", Revision: companionSHA, FileSHA256: map[string]string{"primary": hashBytes(original)}}, Assets: []Asset{{URL: "https://models.example/secondary"}}}
	receipt, err := a.Acquire(t.Context(), s, dest, "", 1, nil)
	require.NoError(t, err)
	require.NoError(t, a.ValidateInstalled(s, dest, receipt.Checksum))
	require.ErrorIs(t, a.ValidateInstalled(s, dest, hashBytes(original)), ErrChecksumMismatch)
	s.Assets[0].Filename = "primary"
	_, err = a.Acquire(t.Context(), s, dest, "", 1, nil)
	require.Error(t, err)
	digest, _, err := TreeManifestHash(dest)
	require.NoError(t, err)
	require.Equal(t, receipt.Checksum, digest)
}

func TestAssetNamesApplyToReadbackAsWellAsInstall(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "model")
	require.NoError(t, os.Mkdir(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "outside"), []byte(strings.Repeat("a", 2048)), 0o600))
	a := Acquirer{Root: root}
	s := Source{Assets: []Asset{{URL: "https://models.example/weights", Filename: "../outside"}}}
	require.Error(t, a.ValidateInstalled(s, dir, ""))
	s.Assets[0].Filename = "model"
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(dir, "model")); err == nil {
		require.Error(t, a.ValidateInstalled(s, dir, ""))
	}
	s.Assets = append(s.Assets, Asset{URL: "https://models.example/mirror", Filename: "./model"})
	_, err := s.ResolvedAssets()
	require.Error(t, err)
}

func TestBlankArtifactPinNeverDisplacesAStoredReceipt(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "model"), []byte(strings.Repeat("X", 2048)), 0o600))
	s := Source{Assets: []Asset{{URL: "https://models.example/model", SHA256: " "}}}
	require.ErrorIs(t, (Acquirer{}).ValidateInstalled(s, dir, hashBytes(nil)), ErrChecksumMismatch)
}

func TestPinnedBundleCanDeclareItsWeightsAfterConfig(t *testing.T) {
	root := t.TempDir()
	data := map[string][]byte{
		"https://fixture.invalid/config.bin": []byte(strings.Repeat("a", 2048)),
		"https://fixture.invalid/model.bin":  []byte(strings.Repeat("b", 2048)),
	}
	acquirer := Acquirer{Root: root, Download: acquireDownloader(func(_ context.Context, url, path string, _ func(int64, int64)) error {
		return os.WriteFile(path, data[url], 0o600)
	})}
	s := Source{}
	for _, file := range []string{"config.bin", "model.bin"} {
		url := "https://fixture.invalid/" + file
		s.Assets = append(s.Assets, Asset{URL: url, Filename: file, SHA256: hashBytes(data[url])})
	}
	s.Checksum = Checksum{Algo: "sha256", Value: s.Assets[1].SHA256, Status: "pinned"}
	dir := filepath.Join(root, "model")
	rec, err := acquirer.Acquire(t.Context(), s, dir, "", 1, nil)
	require.NoError(t, err)
	require.Equal(t, s.Checksum.Value, rec.Checksum, "the catalog pin identifies the weights, even after metadata")
	tree, _, err := acquirer.ValidateInstalledTree(t.Context(), s, dir)
	require.NoError(t, err)
	require.True(t, s.MatchesCatalogPin(rec.Checksum))
	require.True(t, s.MatchesCatalogPin(tree))
	require.False(t, s.MatchesCatalogPin(s.Assets[0].SHA256), "config alone is not evidence for the weights")
	s.Assets[0].SHA256 = hashBytes(nil)
	require.False(t, s.MatchesCatalogPin(tree), "adoption also binds the earlier config")
	require.ErrorIs(t, acquirer.ValidateInstalled(s, dir, tree), ErrChecksumMismatch)
}

func TestUnpinnedAdoptionBindsTheSecondFile(t *testing.T) {
	root := t.TempDir()
	s := Source{}
	for _, file := range []string{"weights.bin", "aux.bin"} {
		s.Assets = append(s.Assets, Asset{URL: "https://fixture.invalid/" + file})
		require.NoError(t, os.WriteFile(filepath.Join(root, file), []byte(strings.Repeat(file, 300)), 0o600))
	}
	a := Acquirer{}
	tree, _, err := a.ValidateInstalledTree(t.Context(), s, root)
	require.NoError(t, err)
	require.NoError(t, a.ValidateInstalled(s, root, tree))
	require.NoError(t, os.WriteFile(filepath.Join(root, "aux.bin"), []byte(strings.Repeat("x", 3000)), 0o600))
	require.ErrorIs(t, a.ValidateInstalled(s, root, tree), ErrChecksumMismatch)
}
