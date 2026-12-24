package browserextension

import (
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// DeviceControlExtensionID is the pinned public identity of the Device
// Control Chrome extension. Product identities live here once so APIs, UI
// clients and policy tooling cannot drift from the extension manifest key.
const DeviceControlExtensionID = "offokopcpedbcbhcpgfclbhgnibkjeem"

// Origin returns the Chromium extension origin for a validated extension ID.
func Origin(extensionID string) string {
	return "chrome-extension://" + extensionID
}

// ValidateExtensionID checks Chromium's 32-character a-p extension ID format.
func ValidateExtensionID(extensionID string) error {
	if len(extensionID) != 32 {
		return errors.New("extension id must be 32 characters")
	}
	for _, value := range extensionID {
		if value < 'a' || value > 'p' {
			return errors.New("extension id must use letters a-p")
		}
	}
	return nil
}

// Manifest is the subset of a Chromium MV3 manifest that the Vrooli
// extension contract reads. Unknown fields remain owned by the browser.
type Manifest struct {
	ManifestVersion         int            `json:"manifest_version"`
	Name                    string         `json:"name"`
	Version                 string         `json:"version"`
	Description             string         `json:"description,omitempty"`
	Key                     string         `json:"key,omitempty"`
	Permissions             []string       `json:"permissions,omitempty"`
	OptionalPermissions     []string       `json:"optional_permissions,omitempty"`
	HostPermissions         []string       `json:"host_permissions,omitempty"`
	OptionalHostPermissions []string       `json:"optional_host_permissions,omitempty"`
	Action                  ManifestAction `json:"action,omitempty"`
}

// ManifestAction is the browser action entry point declared by the manifest.
type ManifestAction struct {
	DefaultTitle string `json:"default_title,omitempty"`
	DefaultPopup string `json:"default_popup,omitempty"`
}

// ParseManifest validates the common MV3 identity fields.
func ParseManifest(raw []byte) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("manifest.json is invalid JSON: %w", err)
	}
	if manifest.ManifestVersion != 3 {
		return Manifest{}, errors.New("manifest_version must be 3")
	}
	if strings.TrimSpace(manifest.Name) == "" {
		return Manifest{}, errors.New("manifest name is required")
	}
	if err := ValidateVersion(manifest.Version); err != nil {
		return Manifest{}, fmt.Errorf("manifest version: %w", err)
	}
	return manifest, nil
}

// ExtensionIDFromKey derives Chromium's 32-character a-p ID from a base64 DER
// SubjectPublicKeyInfo RSA public key.
func ExtensionIDFromKey(encodedPublicKey string) (string, error) {
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encodedPublicKey))
	if err != nil || len(der) == 0 {
		return "", errors.New("manifest key is not valid base64")
	}
	publicKey, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", fmt.Errorf("parse manifest public key: %w", err)
	}
	rsaKey, ok := publicKey.(*rsa.PublicKey)
	if !ok || rsaKey.N == nil || rsaKey.N.BitLen() < 2048 {
		return "", errors.New("manifest public key must be RSA with at least 2048 bits")
	}
	digest := sha256.Sum256(der)
	const alphabet = "abcdefghijklmnop"
	var id strings.Builder
	for _, value := range digest[:16] {
		id.WriteByte(alphabet[value>>4])
		id.WriteByte(alphabet[value&0x0f])
	}
	return id.String(), nil
}

// ExtensionIDFromManifest derives the extension ID from a manifest key.
func ExtensionIDFromManifest(manifest Manifest) (string, error) {
	if strings.TrimSpace(manifest.Key) == "" {
		return "", errors.New("manifest key is required for a stable extension identity")
	}
	return ExtensionIDFromKey(manifest.Key)
}

// ValidateVersion checks Chromium's 1-4 component numeric version syntax.
func ValidateVersion(version string) error {
	parts := strings.Split(strings.TrimSpace(version), ".")
	if len(parts) < 1 || len(parts) > 4 {
		return errors.New("version must have 1 to 4 numeric components")
	}
	for _, part := range parts {
		if part == "" {
			return errors.New("version components cannot be empty")
		}
		value := 0
		for _, digit := range part {
			if digit < '0' || digit > '9' {
				return errors.New("version components must be numeric")
			}
			value = value*10 + int(digit-'0')
			if value > 65535 {
				return errors.New("version components must be at most 65535")
			}
		}
	}
	return nil
}

// CompareVersions compares two validated Chromium versions.
func CompareVersions(left, right string) (int, error) {
	if err := ValidateVersion(left); err != nil {
		return 0, fmt.Errorf("left version: %w", err)
	}
	if err := ValidateVersion(right); err != nil {
		return 0, fmt.Errorf("right version: %w", err)
	}
	a := versionParts(left)
	b := versionParts(right)
	for i := 0; i < 4; i++ {
		if a[i] < b[i] {
			return -1, nil
		}
		if a[i] > b[i] {
			return 1, nil
		}
	}
	return 0, nil
}

func versionParts(version string) [4]int {
	var result [4]int
	for i, part := range strings.Split(strings.TrimSpace(version), ".") {
		if i >= len(result) {
			break
		}
		value := 0
		for _, digit := range part {
			value = value*10 + int(digit-'0')
		}
		result[i] = value
	}
	return result
}
