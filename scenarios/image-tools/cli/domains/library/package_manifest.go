package library

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func readDataPackageManifest(root *os.Root) (dataPackageManifest, error) {
	file, err := root.Open("manifest.json")
	if err != nil {
		return dataPackageManifest{}, fmt.Errorf("open package manifest: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() <= 0 || info.Size() > 1<<20 {
		return dataPackageManifest{}, fmt.Errorf("package manifest is missing or exceeds 1 MiB")
	}
	var manifest dataPackageManifest
	decoder := json.NewDecoder(io.LimitReader(file, (1<<20)+1))
	if err := decoder.Decode(&manifest); err != nil {
		return dataPackageManifest{}, fmt.Errorf("decode package manifest: %w", err)
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return dataPackageManifest{}, fmt.Errorf("package manifest contains trailing data")
	}
	return manifest, nil
}

func validateDataPackageParts(root *os.Root, manifest dataPackageManifest) (json.RawMessage, error) {
	config, err := root.Open(manifest.ConfigurationFile)
	if err != nil {
		return nil, fmt.Errorf("open package configuration: %w", err)
	}
	configInfo, statErr := config.Stat()
	configBytes, readErr := io.ReadAll(io.LimitReader(config, (8<<20)+1))
	_ = config.Close()
	if statErr != nil || readErr != nil || configInfo.Size() <= 0 || configInfo.Size() > 8<<20 || !json.Valid(configBytes) {
		return nil, fmt.Errorf("package configuration is unreadable or invalid")
	}
	return json.RawMessage(configBytes), nil
}

func scanDataPackageAssets(root *os.Root, manifest dataPackageManifest, visit func(dataPackageAsset) error) error {
	file, err := root.Open(manifest.AssetsFile)
	if err != nil {
		return fmt.Errorf("open package asset inventory: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	line := 0
	for scanner.Scan() {
		line++
		var asset dataPackageAsset
		if err := json.Unmarshal(scanner.Bytes(), &asset); err != nil {
			return fmt.Errorf("decode package asset line %d: %w", line, err)
		}
		if !asset.valid() {
			return fmt.Errorf("package asset line %d has an invalid identity or size", line)
		}
		if err := visit(asset); err != nil {
			return fmt.Errorf("review package asset line %d: %w", line, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read package asset inventory: %w", err)
	}
	return nil
}

// Older snapshots wrote the SQLite lifecycle spelling directly.
func validPortableState(state string) bool {
	return state == "active" || state == "trash" || state == "trashed"
}

func validPackageAssetState(asset dataPackageAsset) bool {
	metadata := bytes.TrimSpace(asset.Metadata)
	var object map[string]json.RawMessage
	if json.Unmarshal(metadata, &object) != nil || object == nil {
		return false
	}
	return asset.MediaKind != "" && len(asset.MediaKind) <= 64 && len(asset.MediaType) <= 128 && asset.Width >= 0 && asset.Height >= 0 && asset.Width <= 100000 && asset.Height <= 100000 && asset.Orientation >= 0 && asset.Orientation <= 8 && validOptionalTimestamp(asset.CaptureTimeUTC) && !asset.ImportedAt.IsZero() && validPortableState(asset.LifecycleState)
}

func verifyPackageOriginal(root *os.Root, asset dataPackageAsset) (string, error) {
	file, status, err := openVerifiedOriginal(root, asset)
	if file != nil {
		file.Close()
	}
	return status, err
}

func openVerifiedOriginal(root *os.Root, asset dataPackageAsset) (verified *os.File, status string, err error) {
	name := asset.filename()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "missing", nil
	}
	if err != nil {
		return nil, "unavailable", nil
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, "unavailable", nil
	}
	if info.Size() != asset.SizeBytes {
		return nil, "size_conflict", nil
	}
	file, err := root.Open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "missing", nil
		}
		return nil, "unavailable", nil
	}
	defer func() {
		if verified == nil {
			file.Close()
		}
	}()
	hash := sha256.New()
	read, err := io.Copy(hash, io.LimitReader(file, asset.SizeBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("hash %s: %w", name, err)
	}
	if read != asset.SizeBytes {
		return nil, "size_conflict", nil
	}
	if hex.EncodeToString(hash.Sum(nil)) != asset.SHA256 {
		return nil, "digest_conflict", nil
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	return file, "verified", nil
}

func (a dataPackageAsset) filename() string {
	return "photos/" + a.SHA256 + "." + photoExportExtension(a.Format)
}
func validPackageDigest(digest string) bool {
	raw, err := hex.DecodeString(digest)
	return err == nil && len(raw) == sha256.Size && digest == strings.ToLower(digest)
}
func (a dataPackageAsset) valid() bool {
	return validPackageDigest(a.SHA256) && a.AssetKey == "sha256:"+a.SHA256 && a.SizeBytes > 0 && a.SizeBytes <= 64<<20 && validPackageAssetState(a)
}
func (r dataPackageRecord) valid() bool {
	digest, ok := strings.CutPrefix(r.AssetKey, "sha256:")
	return ok && validPackageDigest(digest) && r.Kind != "" && len(r.Kind) <= 64 && len(r.Payload) > 0 && len(r.Payload) <= 1<<20 && json.Valid(r.Payload)
}
