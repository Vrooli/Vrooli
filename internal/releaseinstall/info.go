package releaseinstall

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

const (
	// InfoAsset is the signed release provenance document describing the exact
	// version, revision, build timestamp, source digest, and target matrix.
	InfoAsset = "release-info.json"
	// ReceiptFileName is the durable, non-secret local record of the release
	// most recently installed into the runtime home.
	ReceiptFileName = repocontract.ReleaseReceiptFile

	ReceiptSchemaVersion = repocontract.ReleaseReceiptSchemaVersion

	ChannelRelease = repocontract.ChannelRelease
	ChannelEdge    = repocontract.ChannelEdge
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

// Receipt is the installer's view of the shared release record.
type Receipt repocontract.ReleaseReceipt

// ReceiptPath returns the canonical durable release receipt path.
func ReceiptPath(home string) string {
	return repocontract.ReleaseReceiptPath(home)
}

// follow takes over what only the receipt that is about to be replaced knows:
// the release folder in use and the one the apps' data was left in.
func (r *Receipt) follow(home string) error {
	r.DataOutside, r.RunsFrom = true, r.SourceRoot
	last, found, err := ReadReceipt(home)
	if err != nil {
		return fmt.Errorf("read where the last release kept its data: %w", err)
	}
	if r.RunsFrom == "" {
		r.RunsFrom = cmp.Or(last.RunsFrom, last.SourceRoot)
	}
	switch {
	case !found:
	case last.DataOutside:
		r.DataLeftIn = last.DataLeftIn
	default:
		r.DataLeftIn = last.SourceRoot
	}
	return nil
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
		return discoveryError(ErrReleaseMalformed, fmt.Errorf("unsupported release provenance schema %d", info.SchemaVersion))
	}
	if strings.TrimSpace(info.Version) == "" {
		return discoveryError(ErrReleaseMalformed, errors.New("release provenance has no version"))
	}
	if info.Channel != ChannelRelease && info.Channel != ChannelEdge {
		return discoveryError(ErrReleaseMalformed, fmt.Errorf("release provenance has invalid channel %q", info.Channel))
	}
	if !isHexRevision(info.Revision) {
		return discoveryError(ErrReleaseMalformed, fmt.Errorf("release provenance has invalid revision %q", info.Revision))
	}
	sourceDigest, hasSource := manifest[SourceAsset]
	if hasSource && !strings.EqualFold(info.SourceSHA256, sourceDigest) {
		return discoveryError(ErrReleaseIncomplete, fmt.Errorf("release provenance source digest %q does not match authenticated source archive %q", info.SourceSHA256, sourceDigest))
	}
	if !hasSource && info.SourceSHA256 != "" {
		return discoveryError(ErrReleaseIncomplete, errors.New("release provenance names a source digest but the manifest has no source archive"))
	}
	targetName := target.OS + "/" + target.Arch
	if len(info.Targets) == 0 {
		return discoveryError(ErrReleaseUnsupported, errors.New("release provenance has no target matrix"))
	}
	found := false
	for _, candidate := range info.Targets {
		if strings.TrimSpace(candidate) == targetName {
			found = true
			break
		}
	}
	if !found {
		return discoveryError(ErrReleaseUnsupported, fmt.Errorf("release provenance does not include target %s", targetName))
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
	if err := config.EnsurePrivateDirectory(filepath.Dir(path), config.PrivatePathPolicy{}); err != nil {
		return "", fmt.Errorf("create private release receipt directory: %w", err)
	}
	encoded, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode release receipt: %w", err)
	}
	if err := config.WritePrivateFileDurable(path, append(encoded, '\n'), 0o600, config.PrivatePathPolicy{}); err != nil {
		return "", fmt.Errorf("write release receipt: %w", err)
	}
	return path, nil
}

// ReadReceipt reads the same versioned record used by other consumers.
func ReadReceipt(home string) (Receipt, bool, error) {
	receipt, found, err := repocontract.ReadReleaseReceipt(home)
	return Receipt(receipt), found, err
}
