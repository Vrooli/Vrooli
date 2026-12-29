package repocontract

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	ReleaseReceiptSchemaVersion = 1
	ChannelRelease              = "release"
	ChannelEdge                 = "edge"
)

// ReleaseReceipt records what the installer actually placed in this runtime home. It
// lets `vrooli node status` report the installed release identity without
// inferring it from cache paths or sidecars.
type ReleaseReceipt struct {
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
	// Runtime identifies a verified, source-independent node installation.
	// Its artifact digest and owner are rechecked before command dispatch.
	Runtime *InstalledRuntime `json:"runtime,omitempty"`
	// RunsFrom is the release folder in use, also after an install that only
	// replaced the command.
	RunsFrom string `json:"runs_from,omitempty"`
	// DataOutside is true from the first release whose apps keep their data
	// outside the release folder.
	DataOutside bool `json:"data_outside,omitempty"`
	// DataLeftIn is the release folder that the apps wrote into before that.
	// internal/appdata brings each app's data out of it once.
	DataLeftIn string `json:"data_left_in,omitempty"`
}

type InstalledRuntime struct {
	ManifestSHA256 string `json:"manifest_sha256"`
	PreviousSHA256 string `json:"previous_sha256,omitempty"`
	Binding        string `json:"binding"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
}

// ReadReleaseReceipt loads the durable release receipt for home. A missing receipt is
// not an error; ok is false. Corrupt or unsupported receipts are errors so
// operators see the fault instead of a silently blank authority.
func ReadReleaseReceipt(home string) (ReleaseReceipt, bool, error) {
	path := ReleaseReceiptPath(home)
	if path == "" {
		return ReleaseReceipt{}, false, nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ReleaseReceipt{}, false, nil
		}
		return ReleaseReceipt{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	if !info.Mode().IsRegular() || info.Size() > releaseReceiptMaxBytes {
		return ReleaseReceipt{}, false, fmt.Errorf("invalid release receipt type or size at %s", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return ReleaseReceipt{}, false, fmt.Errorf("open %s: %w", path, err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, info) {
		return ReleaseReceipt{}, false, fmt.Errorf("release receipt changed while opening %s", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, releaseReceiptMaxBytes+1))
	if err != nil || int64(len(data)) != info.Size() {
		return ReleaseReceipt{}, false, fmt.Errorf("incomplete or changed release receipt at %s", path)
	}
	var receipt ReleaseReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return ReleaseReceipt{}, false, fmt.Errorf("decode %s: %w", path, err)
	}
	if receipt.SchemaVersion != ReleaseReceiptSchemaVersion {
		return ReleaseReceipt{}, false, fmt.Errorf("decode %s: unsupported receipt schema %d (expected %d)", path, receipt.SchemaVersion, ReleaseReceiptSchemaVersion)
	}
	if strings.TrimSpace(receipt.Version) == "" {
		return ReleaseReceipt{}, false, fmt.Errorf("decode %s: receipt has no release version", path)
	}
	return receipt, true, nil
}
