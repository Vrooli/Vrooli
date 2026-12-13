package assets

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func readManifest(path string) (ImageManifest, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ImageManifest{SchemaVersion: imageManifestSchemaVersion}, nil
	}
	if err != nil {
		return ImageManifest{}, err
	}
	var manifest ImageManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return ImageManifest{}, err
	}
	if manifest.SchemaVersion != imageManifestSchemaVersion {
		return ImageManifest{}, fmt.Errorf("unsupported manifest schema version %d", manifest.SchemaVersion)
	}
	return manifest, nil
}

func readManifestSafely(path string) (ImageManifest, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return ImageManifest{SchemaVersion: imageManifestSchemaVersion}, nil
	}
	if err != nil {
		return ImageManifest{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return ImageManifest{}, fmt.Errorf("manifest is not a regular file")
	}
	return readManifest(path)
}

func readReceipt(path string) (Receipt, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Receipt{}, err
	}
	var receipt Receipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return Receipt{}, err
	}
	if receipt.Version != imageReceiptVersion {
		return Receipt{}, fmt.Errorf("unsupported image receipt version %d", receipt.Version)
	}
	return receipt, nil
}

func readReceiptSafely(path string) (Receipt, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Receipt{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return Receipt{}, fmt.Errorf("receipt is not a regular file")
	}
	return readReceipt(path)
}

func receiptMatches(plan Plan, receipt Receipt) bool {
	fingerprint := strings.TrimPrefix(receipt.ChecksumSignature, "gpgv-validsig:")
	if receipt.Version != imageReceiptVersion || receipt.ChecksumURL != plan.ChecksumURL || !validFingerprint(fingerprint) || !validSHA256(receipt.ChecksumFileSHA256) || !validSHA256(receipt.SignatureFileSHA256) || receipt.GrowthLimitBytes > plan.MaximumGrowthBytes || receipt.ReserveBytes < plan.MinimumFreeBytes {
		return false
	}
	manifest := ImageManifest{SchemaVersion: imageManifestSchemaVersion, Images: receipt.Images}
	return manifestMatches(plan, manifest)
}

func manifestMatches(plan Plan, manifest ImageManifest) bool {
	if len(manifest.Images) != len(plan.Images) {
		return false
	}
	for _, image := range plan.Images {
		found := false
		for _, record := range manifest.Images {
			if filepath.Clean(record.Path) == filepath.Join(plan.OutputDirectory, image.FileName) && strings.EqualFold(record.SHA256, image.SHA256) && record.OS == image.OS && record.Arch == image.Arch && record.SourceURL == image.SourceURL {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
