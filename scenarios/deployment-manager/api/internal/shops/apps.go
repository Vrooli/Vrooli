package shops

import (
	"deployment-manager/internal/releasefiles"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// App is a picker's public projection. Never forward manifests, environment
// settings, or credential declarations to a browser.
type App struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Brand       string `json:"brand,omitempty"`
	Cloud       bool   `json:"cloud,omitempty"`
	Plugin      bool   `json:"plugin,omitempty"`
}

func visibleScenario(entry os.DirEntry) bool {
	return entry.IsDir() && !strings.HasPrefix(entry.Name(), ".")
}

func AvailableApps() ([]App, error) {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return nil, err
	}
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return nil, err
	}
	dir, err := contract.TopLevelDir(root, "scenarios")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	return collectApps(root, contract, entries)
}

func collectApps(root string, contract *repocontract.Contract, entries []os.DirEntry) ([]App, error) {
	apps := []App{}
	var issues []error
	for _, entry := range entries {
		if !visibleScenario(entry) {
			continue
		}
		file, err := contract.ScenarioFile(root, entry.Name(), "service")
		if err != nil {
			continue
		}
		raw, err := releasefiles.Read(root, file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			issues = append(issues, fmt.Errorf("cannot read %s", entry.Name()))
			continue
		}
		app, err := parseApp(entry.Name(), raw)
		if err != nil {
			issues = append(issues, err)
			continue
		}
		apps = append(apps, app)
	}
	sort.SliceStable(apps, func(i, j int) bool { return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name) })
	return apps, errors.Join(issues...)
}

func parseApp(id string, raw []byte) (App, error) {
	var doc struct {
		Service    struct{ Name, DisplayName, Description string }
		Branding   struct{ Brand string }
		Deployment struct{ Listeners []json.RawMessage }
		Plugin     map[string]json.RawMessage
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Service.Name == "" {
		return App{}, fmt.Errorf("invalid app manifest for %s", id)
	}
	name := strings.TrimSpace(doc.Service.DisplayName)
	if name == "" {
		name = doc.Service.Name
	}
	return App{ID: id, Name: name, Description: doc.Service.Description, Brand: doc.Branding.Brand, Cloud: len(doc.Deployment.Listeners) > 0, Plugin: len(doc.Plugin) > 0}, nil
}
