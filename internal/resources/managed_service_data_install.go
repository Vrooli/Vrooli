package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/binaryfetch"

	"github.com/vrooli/vrooli/internal/config"
)

type managedServiceDataTreeReceipt struct {
	SourceSHA256 string `json:"source_sha256"`
	TreeSHA256   string `json:"tree_sha256"`
}

// A URL archive's SHA authenticates the downloaded archive, not its extracted
// tree. For data trees, retain both identities so later acquisition requests
// can detect accidental post-extraction changes without redownloading the
// model. An explicit artifact_sha256 remains the stronger manifest-pinned tree
// identity; otherwise the tree identity is derived only after FetchDir has
// verified the source archive.
func verifyManagedServiceDataArtifact(ctx context.Context, path, layout string, target binaryfetch.AcquisitionTarget) error {
	if layout != managedServiceAcquisitionDir {
		digest := target.SHA256
		if target.ArtifactSHA256 != "" {
			digest = target.ArtifactSHA256
		}
		return binaryfetch.VerifyArtifactContext(ctx, path, layout, digest)
	}
	treePath, err := managedServiceDataArtifactTreePath(path, target.BinPath)
	if err != nil {
		return err
	}
	treeSHA256 := strings.TrimSpace(target.ArtifactSHA256)
	if treeSHA256 == "" {
		data, err := os.ReadFile(managedServiceDataTreeReceiptPath(path, target.SHA256))
		if err != nil {
			return err
		}
		var receipt managedServiceDataTreeReceipt
		if err := json.Unmarshal(data, &receipt); err != nil {
			return fmt.Errorf("decode extracted data tree checksum receipt: %w", err)
		}
		if !strings.EqualFold(receipt.SourceSHA256, target.SHA256) || receipt.TreeSHA256 == "" {
			return fmt.Errorf("extracted data tree checksum receipt does not match declared source")
		}
		treeSHA256 = receipt.TreeSHA256
	}
	return binaryfetch.VerifyArtifactContext(ctx, treePath, managedServiceAcquisitionDir, treeSHA256)
}

func acquiredDataTreeReceipt(ctx context.Context, stagedPath string, target binaryfetch.AcquisitionTarget) ([]byte, error) {
	treePath, err := managedServiceDataArtifactTreePath(stagedPath, target.BinPath)
	if err != nil {
		return nil, err
	}
	treeSHA256, err := binaryfetch.TreeDigestContext(ctx, treePath)
	if err != nil {
		return nil, err
	}
	if expected := strings.TrimSpace(target.ArtifactSHA256); expected != "" && !strings.EqualFold(treeSHA256, expected) {
		return nil, fmt.Errorf("extracted tree checksum mismatch: got %s, want %s", treeSHA256, expected)
	}
	receipt, err := json.Marshal(managedServiceDataTreeReceipt{SourceSHA256: target.SHA256, TreeSHA256: treeSHA256})
	if err != nil {
		return nil, err
	}
	return append(receipt, '\n'), nil
}

func managedServiceDataTreeReceiptPath(path, sourceSHA256 string) string {
	return path + "." + strings.ToLower(strings.TrimSpace(sourceSHA256)) + ".sha256"
}

// managedServiceDataArtifactTreePath scopes integrity to the archive's model
// subtree when its declared bin_path begins with a directory. Several model
// archives intentionally share a RESOURCE_DATA_DIR parent so they can be
// acquired independently without deleting one another.
func managedServiceDataArtifactTreePath(path, binPath string) (string, error) {
	cleanBinPath := filepath.Clean(filepath.FromSlash(strings.TrimSpace(binPath)))
	if cleanBinPath == "." || filepath.IsAbs(cleanBinPath) || cleanBinPath == ".." || strings.HasPrefix(cleanBinPath, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("data artifact bin_path must be a safe relative path")
	}
	first := strings.Split(cleanBinPath, string(filepath.Separator))[0]
	if filepath.Base(cleanBinPath) == first {
		return path, nil
	}
	child := filepath.Join(path, first)
	info, err := os.Lstat(child)
	if err != nil {
		return "", fmt.Errorf("data artifact subtree %q is unavailable: %w", first, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return path, nil
	}
	return child, nil
}

func installManagedServiceDataTree(destinationRoot, stageRoot, binPath string) error {
	cleanBinPath := filepath.Clean(filepath.FromSlash(strings.TrimSpace(binPath)))
	if cleanBinPath == "." || filepath.IsAbs(cleanBinPath) || cleanBinPath == ".." || strings.HasPrefix(cleanBinPath, ".."+string(filepath.Separator)) {
		return fmt.Errorf("data artifact bin_path must be a safe relative path")
	}
	first := strings.Split(cleanBinPath, string(filepath.Separator))[0]
	stagedChild := filepath.Join(stageRoot, first)
	info, err := os.Lstat(stagedChild)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		// Flat archives own the complete destination path.
		return replaceManagedServiceDataPath(stageRoot, destinationRoot)
	}
	if err := os.MkdirAll(destinationRoot, tuning.PermDir); err != nil {
		return err
	}
	return replaceManagedServiceDataPath(stagedChild, filepath.Join(destinationRoot, first))
}

func replaceManagedServiceDataPath(stagedPath, destinationPath string) error {
	if _, err := os.Lstat(destinationPath); err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		return os.Rename(stagedPath, destinationPath)
	}
	backup, err := os.MkdirTemp(filepath.Dir(destinationPath), ".data-artifact-backup-*")
	if err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := os.Rename(destinationPath, backup); err != nil {
		return err
	}
	if err := os.Rename(stagedPath, destinationPath); err != nil {
		if restoreErr := os.Rename(backup, destinationPath); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("%w: restore original data from %s: %w", errManagedDataCleanup, backup, restoreErr))
		}
		return err
	}
	if err := os.RemoveAll(backup); err != nil {
		return fmt.Errorf("%w at %s: %w", errManagedDataCleanup, backup, err)
	}
	return nil
}

func writeDataArtifactTreeReceipt(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".data-tree-checksum-*")
	if err != nil {
		return err
	}
	temporaryPath := file.Name()
	defer os.Remove(temporaryPath)
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Chmod(tuning.PermFile); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return config.CommitOwnedPathAtomic(temporaryPath, path)
}

func copyDataArtifact(ctx context.Context, sourcePath, destinationPath string, bytes int64) error {
	if err := os.MkdirAll(filepath.Dir(destinationPath), tuning.PermDir); err != nil {
		return err
	}
	input, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != bytes {
		return errors.New("vendored data artifact size or file type changed")
	}
	temporary, err := os.CreateTemp(filepath.Dir(destinationPath), ".data-artifact-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := io.CopyN(temporary, &managedUpdateContextReader{ctx: ctx, reader: input}, bytes); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(tuning.PermFile); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	// Commit the streamed file directly: model weights can be many GiB, so
	// materializing another complete copy in memory can exhaust the host.
	return config.CommitOwnedPathAtomic(temporaryPath, destinationPath)
}

func writeDataArtifactChecksum(path, layout, checksum string) error {
	if strings.ToLower(strings.TrimSpace(layout)) != managedServiceAcquisitionFile || strings.TrimSpace(checksum) == "" {
		return nil
	}
	data := strings.TrimSpace(checksum) + "\n"
	receiptPath := path + ".sha256"
	if info, err := os.Lstat(receiptPath); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
		if existing, err := os.ReadFile(receiptPath); err == nil && string(existing) == data {
			return nil
		}
	}
	return writeDataArtifactTreeReceipt(receiptPath, []byte(data))
}
