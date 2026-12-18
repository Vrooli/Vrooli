package releaseinstall

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	platformgo "github.com/vrooli/platform-go"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

const (
	// InfoAsset is the signed release provenance document describing the exact
	// version, revision, build timestamp, source digest, and target matrix.
	InfoAsset = "release-info.json"
	// ReceiptFileName is the durable, non-secret local record of the release
	// most recently installed into the runtime home.
	ReceiptFileName = "release-receipt.json"

	ReceiptSchemaVersion = 1

	ChannelRelease = "release"
	ChannelEdge    = "edge"
)

// ReleaseInfo is the authenticated provenance document packaged beside every
// release manifest. ReleaseInfo is covered by SHA256SUMS, so the manifest
// signature authenticates it along with the binaries and source archive.
type ReleaseInfo struct {
	SchemaVersion int      `json:"schema_version"`
	Version       string   `json:"version"`
	Channel       string   `json:"channel"`
	Revision      string   `json:"revision"`
	Dirty         bool     `json:"dirty,omitempty"`
	BuiltAt       string   `json:"built_at,omitempty"`
	SourceSHA256  string   `json:"source_sha256"`
	Targets       []string `json:"targets"`
}

// Receipt records what the installer actually placed in this runtime home. It
// lets `vrooli node status` report the installed release identity without
// inferring it from cache paths or sidecars.
type Receipt struct {
	SchemaVersion int    `json:"schema_version"`
	Version       string `json:"version"`
	Channel       string `json:"channel"`
	Revision      string `json:"revision"`
	Dirty         bool   `json:"dirty,omitempty"`
	BuiltAt       string `json:"built_at,omitempty"`
	SourceDigest  string `json:"source_digest,omitempty"`
	InstalledAt   string `json:"installed_at"`
	InstallDir    string `json:"install_dir"`
	BinaryPath    string `json:"binary_path"`
	SourceRoot    string `json:"source_root,omitempty"`
	SetupProfile  string `json:"setup_profile,omitempty"`
	CLIOnly       bool   `json:"cli_only,omitempty"`
}

// ReceiptPath returns the canonical durable release receipt path.
func ReceiptPath(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".vrooli", ReceiptFileName)
}

func loadReleaseInfo(data []byte) (ReleaseInfo, error) {
	var info ReleaseInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return ReleaseInfo{}, fmt.Errorf("decode release provenance: %w", err)
	}
	return info, nil
}

func validateReleaseInfo(info ReleaseInfo, manifest Manifest, target publicbundle.Target) error {
	if info.SchemaVersion != 1 {
		return fmt.Errorf("unsupported release provenance schema %d", info.SchemaVersion)
	}
	if strings.TrimSpace(info.Version) == "" {
		return errors.New("release provenance has no version")
	}
	if info.Channel != ChannelRelease && info.Channel != ChannelEdge {
		return fmt.Errorf("release provenance has invalid channel %q", info.Channel)
	}
	if !isHexRevision(info.Revision) {
		return fmt.Errorf("release provenance has invalid revision %q", info.Revision)
	}
	sourceDigest, hasSource := manifest[SourceAsset]
	if hasSource && !strings.EqualFold(info.SourceSHA256, sourceDigest) {
		return fmt.Errorf("release provenance source digest %q does not match authenticated source archive %q", info.SourceSHA256, sourceDigest)
	}
	if !hasSource && info.SourceSHA256 != "" {
		return errors.New("release provenance names a source digest but the manifest has no source archive")
	}
	targetName := target.OS + "/" + target.Arch
	if len(info.Targets) == 0 {
		return errors.New("release provenance has no target matrix")
	}
	found := false
	for _, candidate := range info.Targets {
		if strings.TrimSpace(candidate) == targetName {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("release provenance does not include target %s", targetName)
	}
	return nil
}

func isHexRevision(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func writeReceipt(home string, receipt Receipt) (string, error) {
	path := ReceiptPath(home)
	if path == "" {
		return "", errors.New("home directory is required to record the release receipt")
	}
	receipt.SchemaVersion = ReceiptSchemaVersion
	if receipt.InstalledAt == "" {
		receipt.InstalledAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create release receipt directory: %w", err)
	}
	encoded, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode release receipt: %w", err)
	}
	if err := platformgo.WriteFileAtomic(path, append(encoded, '\n'), 0o644); err != nil {
		return "", fmt.Errorf("write release receipt: %w", err)
	}
	return path, nil
}

// ReadReceipt loads the durable release receipt for home. A missing receipt is
// not an error; ok is false. Corrupt or unsupported receipts are errors so
// operators see the fault instead of a silently blank authority.
func ReadReceipt(home string) (Receipt, bool, error) {
	path := ReceiptPath(home)
	if path == "" {
		return Receipt{}, false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Receipt{}, false, nil
		}
		return Receipt{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	var receipt Receipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return Receipt{}, false, fmt.Errorf("decode %s: %w", path, err)
	}
	if receipt.SchemaVersion != ReceiptSchemaVersion {
		return Receipt{}, false, fmt.Errorf("decode %s: unsupported receipt schema %d (expected %d)", path, receipt.SchemaVersion, ReceiptSchemaVersion)
	}
	if strings.TrimSpace(receipt.Version) == "" {
		return Receipt{}, false, fmt.Errorf("decode %s: receipt has no release version", path)
	}
	return receipt, true, nil
}
