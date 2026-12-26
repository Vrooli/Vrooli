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
