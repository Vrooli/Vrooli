package browserextension

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

// MetadataFileName is the optional source file that describes the Vrooli
// contract of an extension without adding non-standard manifest fields.
const MetadataFileName = "vrooli-extension.json"

const (
	ChannelDev    = "dev"
	ChannelBeta   = "beta"
	ChannelStable = "stable"

	// ProtocolVersion1 is the first selected-tab bridge protocol. Older
	// protocol-v1 copies do not report protocol_versions in their handshake
	// and are still treated as protocol 1 for compatibility.
	ProtocolVersion1 = "1"
)

var tokenPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// OwnerInterface describes the owner-facing entry point for an extension's
// real application interface. The path is joined to the owning scenario's UI
// origin; this package never stores a loopback port.
type OwnerInterface struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// OwnerPresentation is optional catalog presentation metadata supplied by an
// extension source. Name, version, permissions and popup assets still come
// from manifest.json; this only supplies the owner UI entry point and the
// short catalog copy that should not be coupled to Chrome's manifest limits.
type OwnerPresentation struct {
	Description string          `json:"description,omitempty"`
	Icon        string          `json:"icon,omitempty"`
	Interface   *OwnerInterface `json:"interface,omitempty"`
}

// SourceMetadata is the Vrooli-owned extension metadata read from
// vrooli-extension.json. It never replaces the browser manifest.
type SourceMetadata struct {
	SchemaVersion    int                `json:"schema_version,omitempty"`
	Channel          string             `json:"channel,omitempty"`
	ProtocolVersions []string           `json:"protocol_versions,omitempty"`
	Capabilities     []string           `json:"capabilities,omitempty"`
	StoreURLs        map[string]string  `json:"store_urls,omitempty"`
	Owner            *OwnerPresentation `json:"owner,omitempty"`
}

// DefaultSourceMetadata is used when an extension source has no metadata file.
func DefaultSourceMetadata() SourceMetadata {
	return SourceMetadata{
		SchemaVersion:    1,
		Channel:          ChannelDev,
		ProtocolVersions: []string{ProtocolVersion1},
		Capabilities:     []string{},
		StoreURLs:        map[string]string{},
	}
}

// ParseSourceMetadata parses and validates vrooli-extension.json.
func ParseSourceMetadata(raw []byte) (SourceMetadata, error) {
	var metadata SourceMetadata
	if err := json.Unmarshal(raw, &metadata); err != nil {
		return SourceMetadata{}, fmt.Errorf("%s is invalid JSON: %w", MetadataFileName, err)
	}
	if metadata.SchemaVersion == 0 {
		metadata.SchemaVersion = 1
	}
	if err := ValidateSourceMetadata(metadata); err != nil {
		return SourceMetadata{}, fmt.Errorf("%s: %w", MetadataFileName, err)
	}
	return normalizeSourceMetadata(metadata), nil
}

// ValidateSourceMetadata checks the supported metadata contract.
func ValidateSourceMetadata(metadata SourceMetadata) error {
	if metadata.SchemaVersion != 0 && metadata.SchemaVersion != 1 {
		return fmt.Errorf("schema_version %d is not supported", metadata.SchemaVersion)
	}
	if metadata.Channel != "" && metadata.Channel != ChannelDev && metadata.Channel != ChannelBeta && metadata.Channel != ChannelStable {
		return fmt.Errorf("channel %q is not supported", metadata.Channel)
	}
	if len(metadata.ProtocolVersions) == 0 {
		return errors.New("protocol_versions is required")
	}
	for _, version := range metadata.ProtocolVersions {
		if !tokenPattern.MatchString(version) {
			return fmt.Errorf("protocol version %q is invalid", version)
		}
	}
	for _, capability := range metadata.Capabilities {
		if !tokenPattern.MatchString(capability) {
			return fmt.Errorf("capability %q is invalid", capability)
		}
	}
	for browser, storeURL := range metadata.StoreURLs {
		if !tokenPattern.MatchString(browser) {
			return fmt.Errorf("store browser %q is invalid", browser)
		}
		if err := ValidateStoreURL(storeURL); err != nil {
			return fmt.Errorf("%s store URL: %w", browser, err)
		}
	}
	if metadata.Owner != nil {
		if err := ValidateOwnerPresentation(*metadata.Owner); err != nil {
			return fmt.Errorf("owner: %w", err)
		}
	}
	return nil
}

// ValidateOwnerPresentation checks the bounded owner catalog metadata.
func ValidateOwnerPresentation(owner OwnerPresentation) error {
	if len(strings.TrimSpace(owner.Description)) > 280 {
		return errors.New("description must be at most 280 characters")
	}
	if owner.Icon != "" {
		icon := strings.TrimSpace(owner.Icon)
		if icon == "" || strings.HasPrefix(icon, "/") || strings.Contains(icon, "\\") || strings.Contains(icon, "..") {
			return errors.New("icon must be a relative path inside the extension")
		}
		cleaned := path.Clean(icon)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned != icon {
			return errors.New("icon must be a clean relative path inside the extension")
		}
	}
	if owner.Interface != nil {
		iface := owner.Interface
		pathValue := strings.TrimSpace(iface.Path)
		if pathValue == "" || !strings.HasPrefix(pathValue, "/") || strings.HasPrefix(pathValue, "//") ||
			strings.ContainsAny(pathValue, "?#\\") || strings.ContainsAny(pathValue, "\r\n") || len(pathValue) > 200 {
			return errors.New("interface.path must be a relative scenario UI path beginning with /")
		}
		label := strings.TrimSpace(iface.Label)
		if label == "" || len(label) > 120 {
			return errors.New("interface.label must be between 1 and 120 characters")
		}
	}
	return nil
}

func normalizeOwnerPresentation(owner *OwnerPresentation) *OwnerPresentation {
	if owner == nil {
		return nil
	}
	normalized := &OwnerPresentation{
		Description: strings.TrimSpace(owner.Description),
		Icon:        strings.TrimSpace(owner.Icon),
	}
	if owner.Interface != nil {
		normalized.Interface = &OwnerInterface{
			Path:  strings.TrimSpace(owner.Interface.Path),
			Label: strings.TrimSpace(owner.Interface.Label),
		}
	}
	return normalized
}

func normalizeSourceMetadata(metadata SourceMetadata) SourceMetadata {
	if metadata.SchemaVersion == 0 {
		metadata.SchemaVersion = 1
	}
	if metadata.Channel == "" {
		metadata.Channel = ChannelDev
	}
	if len(metadata.ProtocolVersions) == 0 {
		metadata.ProtocolVersions = []string{ProtocolVersion1}
	}
	metadata.ProtocolVersions = sortedUnique(metadata.ProtocolVersions)
	metadata.Capabilities = sortedUnique(metadata.Capabilities)
	metadata.StoreURLs = cleanStoreURLs(metadata.StoreURLs)
	metadata.Owner = normalizeOwnerPresentation(metadata.Owner)
	return metadata
}

// ValidateStoreURL accepts an ordinary HTTPS store URL. HTTP is permitted
// only for loopback development fixtures.
func ValidateStoreURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return errors.New("store URL must be an absolute URL without credentials or a fragment")
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		host := parsed.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return nil
		}
	}
	return errors.New("store URL must use https")
}

func cleanStoreURLs(values map[string]string) map[string]string {
	if len(values) == 0 {
		return map[string]string{}
	}
	cleaned := make(map[string]string, len(values))
	for browser, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			cleaned[browser] = trimmed
		}
	}
	return cleaned
}

func sortedUnique(values []string) []string {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			set[trimmed] = struct{}{}
		}
	}
	result := make([]string, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
