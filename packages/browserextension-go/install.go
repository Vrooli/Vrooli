package browserextension

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// InstallDescriptor describes a local unpacked extension source directory.
type InstallDescriptor struct {
	Folder           string   `json:"folder"`
	ExtensionID      string   `json:"extension_id"`
	Name             string   `json:"name"`
	Version          string   `json:"version"`
	Channel          string   `json:"channel"`
	ProtocolVersions []string `json:"protocol_versions"`
	Capabilities     []string `json:"capabilities"`
}

// DescribeDirectory validates a local extension source directory and returns
// its manifest and Vrooli metadata contract.
func DescribeDirectory(dir string) (InstallDescriptor, error) {
	if strings.TrimSpace(dir) == "" {
		return InstallDescriptor{}, errors.New("extension directory is required")
	}
	absolute, err := filepath.Abs(dir)
	if err != nil || !filepath.IsAbs(absolute) {
		return InstallDescriptor{}, errors.New("extension directory is not absolute")
	}
	rawManifest, err := os.ReadFile(filepath.Join(absolute, "manifest.json"))
	if err != nil {
		return InstallDescriptor{}, fmt.Errorf("read extension manifest: %w", err)
	}
	manifest, err := ParseManifest(rawManifest)
	if err != nil {
		return InstallDescriptor{}, err
	}
	extensionID, err := ExtensionIDFromManifest(manifest)
	if err != nil {
		return InstallDescriptor{}, err
	}
	metadata := DefaultSourceMetadata()
	if raw, err := os.ReadFile(filepath.Join(absolute, MetadataFileName)); err == nil {
		metadata, err = ParseSourceMetadata(raw)
		if err != nil {
			return InstallDescriptor{}, err
		}
	} else if !os.IsNotExist(err) {
		return InstallDescriptor{}, fmt.Errorf("read %s: %w", MetadataFileName, err)
	}
	return InstallDescriptor{
		Folder:           absolute,
		ExtensionID:      extensionID,
		Name:             manifest.Name,
		Version:          manifest.Version,
		Channel:          metadata.Channel,
		ProtocolVersions: metadata.ProtocolVersions,
		Capabilities:     metadata.Capabilities,
	}, nil
}

// FindInstallDirectory returns the first candidate directory containing a
// valid manifest.json. Empty or invalid candidates are skipped.
func FindInstallDirectory(candidates ...string) (string, error) {
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		absolute, err := filepath.Abs(candidate)
		if err != nil || !filepath.IsAbs(absolute) {
			continue
		}
		info, err := os.Stat(filepath.Join(absolute, "manifest.json"))
		if err == nil && info.Mode().IsRegular() {
			return absolute, nil
		}
	}
	return "", errors.New("browser extension source is unavailable")
}

// DeviceControlInstallCandidates lists local source locations that may hold
// the bundled Device Control extension in a checkout or packaged desktop app.
func DeviceControlInstallCandidates(repoRoot, executable string) []string {
	candidates := make([]string, 0, 5)
	if strings.TrimSpace(repoRoot) != "" {
		candidates = append(candidates, filepath.Join(repoRoot, "scenarios", "device-control", "extension"))
	}
	if strings.TrimSpace(executable) != "" {
		dir := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(dir, "extensions", "device-control"),
			filepath.Join(dir, "resources", "device-control", "extension"),
			filepath.Join(dir, "..", "resources", "device-control", "extension"),
		)
	}
	return candidates
}

// InstallStatus is the common install descriptor returned by local APIs to
// Device Control and Web Console UI. Store installation is preferred when a
// valid store URL is configured; the local folder remains available as an
// advanced development fallback.
type InstallStatus struct {
	Available        bool     `json:"available"`
	Folder           string   `json:"folder,omitempty"`
	ExtensionID      string   `json:"extension_id,omitempty"`
	Name             string   `json:"name,omitempty"`
	Version          string   `json:"version,omitempty"`
	Channel          string   `json:"channel,omitempty"`
	ProtocolVersions []string `json:"protocol_versions,omitempty"`
	Capabilities     []string `json:"capabilities,omitempty"`
	InstallMode      string   `json:"install_mode,omitempty"`
	StoreURL         string   `json:"store_url,omitempty"`
}

// BuildInstallStatus resolves a local extension source and optional store URL
// into the common install descriptor. Invalid candidates and invalid store
// URLs are ignored rather than making the local API fail.
func BuildInstallStatus(candidates []string, storeURL string) InstallStatus {
	status := InstallStatus{}
	for _, candidate := range candidates {
		descriptor, err := DescribeDirectory(candidate)
		if err != nil {
			continue
		}
		status.Folder = descriptor.Folder
		status.ExtensionID = descriptor.ExtensionID
		status.Name = descriptor.Name
		status.Version = descriptor.Version
		status.Channel = descriptor.Channel
		status.ProtocolVersions = descriptor.ProtocolVersions
		status.Capabilities = descriptor.Capabilities
		break
	}
	if trimmed := strings.TrimSpace(storeURL); trimmed != "" && ValidateStoreURL(trimmed) == nil {
		status.StoreURL = trimmed
	}
	switch {
	case status.StoreURL != "":
		status.Available = true
		status.InstallMode = "store"
	case status.Folder != "":
		status.Available = true
		status.InstallMode = "unpacked"
	}
	return status
}
