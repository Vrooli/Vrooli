package browserextension

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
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

// SourceMetadata is the Vrooli-owned extension metadata read from
// vrooli-extension.json. It never replaces the browser manifest.
type SourceMetadata struct {
	SchemaVersion    int               `json:"schema_version,omitempty"`
	Channel          string            `json:"channel,omitempty"`
	ProtocolVersions []string          `json:"protocol_versions,omitempty"`
	Capabilities     []string          `json:"capabilities,omitempty"`
	StoreURLs        map[string]string `json:"store_urls,omitempty"`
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
	return nil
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
