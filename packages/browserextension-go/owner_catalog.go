package browserextension

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// OwnerCatalogEntry is the single owner-facing extension record consumed by
// Device Control and Web Console. It carries only catalog facts plus the
// resolved, current entry point for the extension's real owner interface.
type OwnerCatalogEntry struct {
	Popup           bool     `json:"popup"`
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description,omitempty"`
	Version         string   `json:"version,omitempty"`
	Scenario        string   `json:"scenario,omitempty"`
	Permissions     []string `json:"permissions"`
	HostPermissions []string `json:"host_permissions"`
	Icon            string   `json:"icon,omitempty"`
	InterfaceURL    string   `json:"interface_url,omitempty"`
	InterfaceLabel  string   `json:"interface_label,omitempty"`
	Connected       bool     `json:"connected"`
}

// OwnerCatalog builds the live catalog from the generated first-party
// extensions. resolveUI resolves a scenario UI base URL; when it cannot, the
// extension is still listed but marked disconnected and has no interface URL.
func OwnerCatalog(ctx context.Context, repoRoot string, resolveUI func(context.Context, string) (string, error)) []OwnerCatalogEntry {
	entries := make([]OwnerCatalogEntry, 0, len(InHouseExtensions))
	for _, extension := range InHouseExtensions {
		entry := OwnerCatalogEntry{
			Popup:           extension.Popup,
			ID:              extension.ID,
			Name:            extension.Name,
			Description:     extension.Description,
			Version:         extension.Version,
			Scenario:        extension.Scenario,
			Permissions:     append([]string(nil), extension.Permissions...),
			HostPermissions: append([]string(nil), extension.HostPermissions...),
			Icon:            ownerIconDataURL(repoRoot, extension),
		}
		if extension.Interface != nil {
			entry.InterfaceLabel = extension.Interface.Label
			if resolveUI != nil && extension.Scenario != "" {
				if origin, err := resolveUI(ctx, extension.Scenario); err == nil {
					if interfaceURL, joinErr := joinOwnerInterfaceURL(origin, extension.Interface.Path); joinErr == nil {
						entry.InterfaceURL = interfaceURL
						entry.Connected = true
					}
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func joinOwnerInterfaceURL(origin, interfacePath string) (string, error) {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return "", errors.New("scenario UI origin is empty")
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", errors.New("scenario UI origin is invalid")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/" + strings.TrimLeft(interfacePath, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func ownerIconDataURL(repoRoot string, extension BuiltInExtension) string {
	if extension.Icon == "" || extension.Scenario == "" || repoRoot == "" {
		return ""
	}
	relative := filepath.FromSlash(extension.Icon)
	if filepath.IsAbs(relative) || strings.Contains(relative, "..") {
		return ""
	}
	path := filepath.Join(repoRoot, "scenarios", extension.Scenario, "extension", relative)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 256<<10 {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	mediaType := map[string]string{
		".svg":  "image/svg+xml",
		".png":  "image/png",
		".jpg":  "image/jpeg",
		".jpeg": "image/jpeg",
		".webp": "image/webp",
	}[strings.ToLower(filepath.Ext(path))]
	if mediaType == "" {
		return ""
	}
	return fmt.Sprintf("data:%s;base64,%s", mediaType, base64.StdEncoding.EncodeToString(raw))
}
