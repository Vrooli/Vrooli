package browserextension

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	ChromeStoreUpdateURL = "https://clients2.google.com/service/update2/crx"
	EdgeStoreUpdateURL   = "https://edge.microsoft.com/extensionwebstorebase/v1/crx"
)

// ExtensionSetting is one Chromium ExtensionSettings policy entry.
type ExtensionSetting struct {
	InstallationMode string `json:"installation_mode"`
	UpdateURL        string `json:"update_url"`
}

// PolicyDocument is the Chromium ExtensionSettings policy shape shared by
// Chrome and Edge managed browsers.
type PolicyDocument struct {
	ExtensionSettings map[string]ExtensionSetting `json:"ExtensionSettings"`
}

// DefaultStoreUpdateURL returns the managed-browser update endpoint for a
// published store extension.
func DefaultStoreUpdateURL(browser string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(browser)) {
	case "", "chrome", "chromium":
		return ChromeStoreUpdateURL, nil
	case "edge":
		return EdgeStoreUpdateURL, nil
	default:
		return "", fmt.Errorf("browser %q is not a Chromium policy target", browser)
	}
}

// ForceInstallPolicy builds a deterministic ExtensionSettings policy document
// that force-installs and updates one extension.
func ForceInstallPolicy(extensionID, updateURL string) ([]byte, error) {
	if err := ValidateExtensionID(extensionID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(updateURL) == "" {
		return nil, errors.New("update URL is required")
	}
	if err := validateUpdateURL(updateURL); err != nil {
		return nil, err
	}
	document := PolicyDocument{
		ExtensionSettings: map[string]ExtensionSetting{
			extensionID: {
				InstallationMode: "force_installed",
				UpdateURL:        updateURL,
			},
		},
	}
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

func validateUpdateURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return errors.New("update URL must be absolute without credentials or a fragment")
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
	return errors.New("update URL must use https")
}
