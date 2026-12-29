package hostreq

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/safeguards"
	"github.com/vrooli/vrooli/internal/tools"
)

// EmbeddedSafeguard is the catalog-facing safeguard manifest. It keeps the
// plain risk label declared in the file, which the execution manifest does not
// need.
type EmbeddedSafeguard struct {
	Name        string
	Description string
	PlainName   string
	PlainLine   string
	Risk        string
	RiskClass   string
	Privilege   string
	Bundling    string
	Platforms   []string
	Notes       string
	Config      map[string]any
}

// CatalogTool is the catalog-facing projection of one embedded tool manifest.
// It carries only declared, public fields and avoids re-decoding the manifest
// in consumers.
type CatalogTool struct {
	Name        string
	Description string
	Notes       string
	Privilege   string
	Bundling    string
	Platforms   []string
}

// EmbeddedTools lists the catalog projection of every tool manifest compiled
// into the binary. The embedded files are the owner of tool metadata, so a
// packaged install with no checkout still has a truthful catalog.
func EmbeddedTools() ([]CatalogTool, error) {
	items := make([]CatalogTool, 0)
	err := readCatalog(tools.Manifests, "tool.json", func(data []byte) error {
		var manifest hostreqkit.ToolManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			return err
		}
		if manifest.Name == "" {
			return fmt.Errorf("tool manifest has no name")
		}
		items = append(items, CatalogTool{
			Name: manifest.Name, Description: manifest.Description, Notes: manifest.Notes,
			Privilege: string(manifest.Privilege), Bundling: string(manifest.Bundling),
			Platforms: append([]string(nil), manifest.Platforms...),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load embedded tool catalog: %w", err)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

// EmbeddedSafeguards lists every safeguard manifest compiled into the binary.
func EmbeddedSafeguards() ([]EmbeddedSafeguard, error) {
	items := make([]EmbeddedSafeguard, 0)
	err := readCatalog(safeguards.Manifests, "safeguard.json", func(data []byte) error {
		var raw struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Plain       struct {
				Name string `json:"name"`
				Line string `json:"line"`
			} `json:"plain"`
			Risk      string         `json:"risk"`
			RiskClass string         `json:"risk_class"`
			Privilege string         `json:"privilege"`
			Bundling  string         `json:"bundling"`
			Platforms []string       `json:"platforms"`
			Notes     string         `json:"notes"`
			Config    map[string]any `json:"config"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		if raw.Name == "" {
			return fmt.Errorf("safeguard manifest has no name")
		}
		items = append(items, EmbeddedSafeguard{
			Name: raw.Name, Description: raw.Description,
			PlainName: raw.Plain.Name, PlainLine: raw.Plain.Line,
			Risk: raw.Risk, RiskClass: raw.RiskClass,
			Privilege: raw.Privilege, Bundling: raw.Bundling,
			Platforms: raw.Platforms, Notes: raw.Notes, Config: raw.Config,
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load embedded safeguard catalog: %w", err)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}
