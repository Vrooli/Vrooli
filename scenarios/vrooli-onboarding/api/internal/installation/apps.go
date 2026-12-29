package installation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

type CatalogMissing struct {
	Missing     string
	Remediation string
}

func (e *CatalogMissing) Error() string {
	return fmt.Sprintf("catalog %q is unavailable: %s", e.Missing, e.Remediation)
}

// MissingCatalog keeps the failing section for diagnostics. Never include the
// local file name in a response to the caller.
func MissingCatalog(section string) *CatalogMissing {
	return &CatalogMissing{Missing: section, Remediation: "restore the installation files and retry"}
}

// ScenarioReadModel is derived from scenario manifests plus operator state.
// It is intentionally a read model: onboarding never authors service.json.
type App struct {
	Name           string `json:"name"`
	Description    string `json:"description,omitempty"`
	SystemRequired bool   `json:"system_required"`
	// Mode is how the app runs here. Empty: it was never set up on this computer.
	Mode      operatorstate.Mode `json:"mode,omitempty"`
	Resources []string           `json:"resources"`
}

// Selected reports whether the app is set up here and not put away.
func (m App) Selected() bool {
	return m.Mode == operatorstate.ModeAlwaysOn || m.Mode == operatorstate.ModeWhenNeeded
}

// manifestRoot resolves the immutable manifest catalog. Normal development
// uses the repository; a desktop bundle uses its explicitly staged catalog.
func Catalog() (string, error) {
	roots, err := ResolveRoots()
	if err != nil || roots.CatalogRoot == "" {
		return "", &CatalogMissing{Missing: "manifest root", Remediation: "set VROOLI_ROOT for a repository install or stage BUNDLE_ROOT/catalog for a bundle"}
	}
	catalog := roots.CatalogRoot
	if info, err := os.Stat(catalog); err != nil || !info.IsDir() {
		return "", MissingCatalog("catalog")
	}
	return catalog, nil
}

func Apps() ([]App, error) {
	root, err := Catalog()
	if err != nil {
		return nil, err
	}
	state, err := LoadSettings(context.Background())
	if err != nil {
		return nil, err
	}
	return AppsFor(root, state)
}

// AppsFor projects one settings revision onto the catalog. A plan or check
// that already has its settings must not mix in a later selection.
func AppsFor(root string, state Settings) ([]App, error) {
	entries, err := os.ReadDir(filepath.Join(root, "scenarios"))
	if err != nil {
		return nil, MissingCatalog("catalog/scenarios")
	}
	models := make([]App, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		model, err := readApp(root, entry.Name())
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		model.Mode = state.AppMode(model.Name)
		if model.SystemRequired {
			model.Mode = operatorstate.ModeAlwaysOn
		}
		models = append(models, model)
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Name < models[j].Name })
	return models, nil
}

// readScenarioModel reads what one scenario says about itself.
func readApp(root, folder string) (App, error) {
	path := filepath.Join(root, "scenarios", folder, ".vrooli", "service.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return App{}, err
	}
	var manifest struct {
		Service struct {
			Name           string `json:"name"`
			Description    string `json:"description"`
			SystemRequired bool   `json:"system_required"`
		} `json:"service"`
		Dependencies struct {
			Resources map[string]json.RawMessage `json:"resources"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return App{}, fmt.Errorf("decode %s: %w", path, err)
	}
	model := App{Name: strings.TrimSpace(manifest.Service.Name), Description: manifest.Service.Description, SystemRequired: manifest.Service.SystemRequired, Resources: make([]string, 0, len(manifest.Dependencies.Resources))}
	if model.Name == "" {
		model.Name = folder
	}
	for resource := range manifest.Dependencies.Resources {
		model.Resources = append(model.Resources, resource)
	}
	sort.Strings(model.Resources)
	return model, nil
}

// SelectedApps keeps the catalog order and the modes read for this request.
func SelectedApps(models []App) []App {
	selected := make([]App, 0, len(models))
	for _, model := range models {
		if model.Selected() {
			selected = append(selected, model)
		}
	}
	return selected
}
