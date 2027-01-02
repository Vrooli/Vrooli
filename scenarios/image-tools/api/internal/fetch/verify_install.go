package fetch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A newly published catalog digest takes precedence over an older receipt.
func (s Source) pin(fallback string) string {
	if strings.TrimSpace(s.Checksum.Value) != "" {
		return s.Checksum.Value
	}
	return fallback
}

func validAssetName(name string) bool {
	return filepath.IsLocal(name) && filepath.Clean(name) != "." && !strings.Contains(name, "\\")
}

// Even a pre-existing file in a resumed stage must be a managed regular file.
func managedAsset(root, file string) error {
	if err := EnsureInsideRoot(root, file); err != nil {
		return err
	}
	info, err := os.Lstat(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("fetch: %s is not a regular file", file)
	}
	return nil
}

// Reuse the transfer digest whenever available.
func (a Asset) check(ctx context.Context, file, digest string, size int64) (string, int64, error) {
	if err := ValidateArtifact(file, a); err != nil {
		return "", 0, fmt.Errorf("fetch: artifact %q failed validation: %w", a.Filename, err)
	}
	if digest == "" {
		var err error
		if digest, size, err = hashFileContext(ctx, file); err != nil {
			return "", 0, err
		}
	}
	if err := verifyChecksum(a.SHA256, digest); err != nil {
		return "", 0, fmt.Errorf("fetch: artifact %q failed checksum validation: %w", a.Filename, err)
	}
	return digest, size, nil
}

func acquireLocal(ctx context.Context, s Source, pinned string) (Acquisition, error) {
	out := Acquisition{Path: s.LocalPath}
	info, err := os.Stat(out.Path)
	if err != nil {
		return Acquisition{}, fmt.Errorf("%w: %s: %w", ErrLocalPathMissing, out.Path, err)
	}
	if info.IsDir() {
		m, err := s.checkedTree(ctx, out.Path, pinned, s.Assets)
		if err != nil {
			return Acquisition{}, err
		}
		out.Checksum, out.SizeBytes = m.checksum, m.size
	} else {
		out.Checksum, out.SizeBytes, err = hashFileContext(ctx, out.Path)
		if err != nil {
			return Acquisition{}, err
		}
		if err = verifyChecksum(s.pin(pinned), out.Checksum); err != nil {
			return Acquisition{}, err
		}
	}
	return out, nil
}

// ValidateInstalled checks only the requested assets unless a tree receipt
// also binds every file in the installation.
func (a Acquirer) ValidateInstalled(source Source, installed, pinned string) error {
	ctx := context.Background()
	if source.LocalPath != "" {
		_, err := acquireLocal(ctx, source, pinned)
		return err
	}
	if source.TreeSHA256 != "" {
		_, _, err := a.ValidateInstalledTree(ctx, source, installed)
		return err
	}
	assets, err := source.installAssets("")
	if err != nil {
		return err
	}
	if source.HasRepo() {
		_, err = source.checkedTree(ctx, installed, pinned, assets)
		return err
	}
	// Without a catalog pin, the first acquisition binds the primary
	// file, while adoption binds every file in the tree. Check both forms
	// against a single pass over the current files before considering a
	// replacement. A catalog pin always takes precedence over either form.
	if pinned != "" && len(assets) > 0 && strings.TrimSpace(assets[0].SHA256) == "" {
		manifest, err := source.checkedTree(ctx, installed, "", assets)
		if err != nil {
			return err
		}
		if strings.EqualFold(manifest.checksum, pinned) {
			return nil
		}
		return verifyChecksum(pinned, manifest.files[filepath.ToSlash(filepath.Clean(assets[0].Filename))])
	}
	for _, asset := range assets {
		file := filepath.Join(installed, asset.Filename)
		if err := managedAsset(installed, file); err != nil {
			return err
		}
		if _, _, err := asset.check(ctx, file, "", 0); err != nil {
			return err
		}
	}
	return nil
}

// ValidateInstalledTree checks the content and returns its receipt in one pass.
func (a Acquirer) ValidateInstalledTree(ctx context.Context, source Source, installed string) (string, int64, error) {
	var assets []Asset
	if source.LocalPath != "" {
		if _, err := acquireLocal(ctx, source, ""); err != nil {
			return "", 0, err
		}
		source = Source{TreeSHA256: source.TreeSHA256}
	} else {
		var err error
		if assets, err = source.installAssets(""); err != nil {
			return "", 0, err
		}
	}
	m, err := source.checkedTree(ctx, installed, "", assets)
	return m.checksum, m.size, err
}

func (s Source) checkedTree(ctx context.Context, root, pinned string, assets []Asset) (treeManifest, error) {
	m, err := s.Repo.manifest(ctx, root)
	if err != nil {
		return treeManifest{}, err
	}
	if err := verifyChecksum(s.TreeSHA256, m.checksum); err != nil {
		return treeManifest{}, fmt.Errorf("fetch: tree: %w", err)
	}
	if s.HasRepo() || s.LocalPath != "" {
		if err := verifyChecksum(s.pin(pinned), m.checksum); err != nil {
			return treeManifest{}, err
		}
	}
	for _, asset := range assets {
		digest, ok := m.files[filepath.ToSlash(filepath.Clean(asset.Filename))]
		if !ok || !validAssetName(asset.Filename) {
			return treeManifest{}, fmt.Errorf("fetch: artifact %q is not a regular file in the tree", asset.Filename)
		}
		if _, _, err := asset.check(ctx, filepath.Join(root, asset.Filename), digest, 0); err != nil {
			return treeManifest{}, err
		}
	}
	return m, nil
}

func (repo RepoSpec) manifest(ctx context.Context, root string) (treeManifest, error) {
	m, err := readTreeManifestContext(ctx, root)
	if err != nil {
		return treeManifest{}, err
	}
	for name, expected := range repo.FileSHA256 {
		if err := ctx.Err(); err != nil {
			return treeManifest{}, err
		}
		if !validAssetName(name) || filepath.ToSlash(filepath.Clean(name)) != name {
			return treeManifest{}, fmt.Errorf("fetch: invalid pinned repository path %q", name)
		}
		if !ValidSHA256(expected) {
			return treeManifest{}, fmt.Errorf("fetch: invalid SHA-256 pin for repository file %q", name)
		}
		actual, err := m.fileDigest(ctx, root, name)
		if err != nil {
			return treeManifest{}, fmt.Errorf("fetch: verify pinned repository file %q: %w", name, err)
		}
		if err := verifyChecksum(expected, actual); err != nil {
			return treeManifest{}, fmt.Errorf("fetch: repository file %q failed checksum validation: %w", name, err)
		}
	}
	return m, nil
}

// Explicit pins also cover files excluded from the receipt.
func (m treeManifest) fileDigest(ctx context.Context, root, name string) (string, error) {
	if digest, ok := m.files[name]; ok {
		return digest, nil
	}
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := managedAsset(root, file); err != nil {
		return "", err
	}
	digest, _, err := hashFileContext(ctx, file)
	return digest, err
}

// MatchesCatalogPin compares a stored acquisition or adoption receipt without
// rereading the model on every picker request. Acquisition records the primary
// file for standalone bundles. Adoption records the entire tree, so accept that
// digest only when the catalog can account for every path and hash in the tree.
func (s Source) MatchesCatalogPin(receipt string) bool {
	pin := s.Checksum.Value
	if s.Checksum.Status != "pinned" || pin == "" {
		return true
	}
	if s.HasRepo() || s.LocalPath != "" {
		return strings.EqualFold(pin, receipt)
	}
	assets, err := s.installAssets("")
	if err != nil || len(assets) == 0 || !strings.EqualFold(assets[0].SHA256, pin) {
		return false
	}
	if strings.EqualFold(pin, receipt) {
		return true
	}
	manifest := treeManifest{files: make(map[string]string, len(assets))}
	for _, asset := range assets {
		if !ValidSHA256(asset.SHA256) {
			return false
		}
		manifest.files[filepath.ToSlash(filepath.Clean(asset.Filename))] = strings.ToLower(asset.SHA256)
	}
	digest := manifest.digest()
	return strings.EqualFold(receipt, digest) && (s.TreeSHA256 == "" || strings.EqualFold(s.TreeSHA256, digest))
}
