// Package hostcheck works out which tools and settings of this computer the chosen
// apps need, and looks whether they are there.
package hostcheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

type Requirement struct {
	Name         string   `json:"name"`
	Required     bool     `json:"required"`
	Reason       string   `json:"reason"`
	Notes        string   `json:"notes,omitempty"`
	When         []string `json:"when,omitempty"`
	Environments []string `json:"environments,omitempty"`
}

// plainWords is a safeguard file's `plain` object.
type plainWords struct {
	Name string `json:"name"`
	Line string `json:"line"`
}
type Item struct {
	Requirement
	Plain        plainWords     `json:"plain"`
	Description  string         `json:"description,omitempty"`
	Risk         string         `json:"risk,omitempty"`
	Privilege    string         `json:"privilege,omitempty"`
	Bundling     string         `json:"bundling,omitempty"`
	Platforms    []string       `json:"platforms,omitempty"`
	Commands     []string       `json:"commands,omitempty"`
	ConfigSchema map[string]any `json:"config_schema,omitempty"`
	Config       map[string]any `json:"config,omitempty"`
	Status       string         `json:"status"`
	// NotKnown says why this item's own file could not be used. The item keeps
	// its row; every other item is unaffected.
	NotKnown string `json:"not_known,omitempty"`
}
type Requirements struct {
	Tools      []Item `json:"tools"`
	Safeguards []Item `json:"safeguards"`
}

// NotKnown marks an item whose state no check could establish. Only
// a required item in this state keeps the computer from being ready.
const NotKnown = "not_known"

// hostManifestCatalog holds the manifests that were found, and for the ones
// that were not, the reason why.
type hostManifestCatalog struct {
	found    map[string][]byte
	notKnown map[string]string
}

func Load(path string) ([]Requirement, []Requirement, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var manifest struct {
		HostTools      []Requirement `json:"hostTools"`
		HostSafeguards []Requirement `json:"hostSafeguards"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, nil, err
	}
	return manifest.HostTools, manifest.HostSafeguards, nil
}

func setupEnvironment(root string) string {
	home, _ := config.HomeDir()
	return projectstate.SetupEnvironment(home, root, installation.Environment.Getenv(projectstate.SetupEnvironmentVariable))
}

type scope struct {
	environment string
	readiness   bool
}

// Setup and its completion check share the same obligations. A check also
// includes safeguards explicitly declared for readiness alone.
func (s scope) applies(item Requirement) bool {
	if len(item.Environments) > 0 && !slices.ContainsFunc(item.Environments, func(env string) bool {
		return strings.EqualFold(strings.TrimSpace(env), s.environment)
	}) {
		return false
	}
	return len(item.When) == 0 || slices.ContainsFunc(item.When, func(when string) bool {
		when = strings.TrimSpace(when)
		return strings.EqualFold(when, "setup") || (s.readiness && strings.EqualFold(when, "readiness"))
	})
}

func (s scope) merge(target map[string]Requirement, source []Requirement) {
	for _, item := range source {
		if item.Name == "" || !s.applies(item) {
			continue
		}
		old, exists := target[item.Name]
		if !exists || item.Required {
			target[item.Name] = item
		} else if !old.Required && old.Reason == "" {
			target[item.Name] = item
		}
	}
}

func readHostManifestDirectory(root, kind string, readDir func(string) ([]os.DirEntry, error)) (string, []os.DirEntry, error) {
	directory := filepath.Join(root, "internal", kind)
	entries, err := readDir(directory)
	if err != nil {
		return "", nil, installation.MissingCatalog("catalog/internal/" + kind)
	}
	return directory, entries, nil
}

func hostManifestIdentity(data []byte) (string, bool) {
	var identity struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &identity); err != nil || identity.Name == "" {
		return "", false
	}
	return identity.Name, true
}

func scanHostManifestCatalog(root, kind string, wanted map[string]struct{}, readDir func(string) ([]os.DirEntry, error), readFile func(string) ([]byte, error)) (hostManifestCatalog, error) {
	directory, entries, err := readHostManifestDirectory(root, kind, readDir)
	if err != nil {
		return hostManifestCatalog{}, err
	}
	fileName := strings.TrimSuffix(kind, "s") + ".json"
	catalog := hostManifestCatalog{found: make(map[string][]byte, len(wanted)), notKnown: map[string]string{}}
	remaining := len(wanted)
	for _, entry := range entries {
		if remaining == 0 {
			break
		}
		if !entry.IsDir() {
			continue
		}
		data, readErr := readFile(filepath.Join(directory, entry.Name(), fileName))
		if readErr != nil {
			// The file's own name field is out of reach, so its folder is the
			// only thing that can say whose it was.
			catalog.notKnown[hostManifestFolderKey(entry.Name())] = "its file could not be read: " + readErr.Error()
			continue
		}
		name, valid := hostManifestIdentity(data)
		if !valid {
			catalog.notKnown[hostManifestFolderKey(entry.Name())] = "its file is not valid"
			continue
		}
		// os.ReadDir sorts entries by name. The first manifest with a name wins.
		if _, requested := wanted[name]; !requested {
			continue
		}
		if _, seen := catalog.found[name]; !seen {
			catalog.found[name] = data
			remaining--
		}
	}
	return catalog, nil
}

// hostManifestFolderKey joins an item's name to its folder: names use
// underscores where folders use hyphens.
func hostManifestFolderKey(name string) string { return strings.ReplaceAll(name, "_", "-") }

// lookup returns an item's manifest, or the reason it has none.
func (c hostManifestCatalog) lookup(name string) ([]byte, string) {
	if data, ok := c.found[name]; ok {
		return data, ""
	}
	if reason, ok := c.notKnown[hostManifestFolderKey(name)]; ok {
		return nil, reason
	}
	return nil, "Vrooli has no file that describes it"
}

func hostManifest(root, kind, name string) ([]byte, error) {
	catalog, err := scanHostManifestCatalog(root, kind, map[string]struct{}{name: {}}, os.ReadDir, os.ReadFile)
	if err != nil {
		return nil, err
	}
	data, reason := catalog.lookup(name)
	if reason != "" {
		return nil, fmt.Errorf("%s %q: %s", strings.TrimSuffix(kind, "s"), name, reason)
	}
	return data, nil
}

func hostItems(root, kind string, requirements map[string]Requirement, choices map[string]installation.OptInChoice) ([]Item, error) {
	return hostItemsWithIO(root, kind, requirements, choices, os.ReadDir, os.ReadFile)
}

func hostItemsWithIO(root, kind string, requirements map[string]Requirement, choices map[string]installation.OptInChoice, readDir func(string) ([]os.DirEntry, error), readFile func(string) ([]byte, error)) ([]Item, error) {
	if len(requirements) == 0 {
		return []Item{}, nil
	}
	wanted := make(map[string]struct{}, len(requirements))
	for name := range requirements {
		wanted[name] = struct{}{}
	}
	catalog, err := scanHostManifestCatalog(root, kind, wanted, readDir, readFile)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(requirements))
	for name, requirement := range requirements {
		notKnown := func(reason string) {
			items = append(items, Item{Requirement: requirement, Config: choices[name].Config, Status: NotKnown, NotKnown: reason})
		}
		data, reason := catalog.lookup(name)
		if reason != "" {
			notKnown(reason)
			continue
		}
		var meta struct {
			Description string         `json:"description"`
			Plain       plainWords     `json:"plain"`
			Risk        string         `json:"risk"`
			Privilege   string         `json:"privilege"`
			Bundling    string         `json:"bundling"`
			Platforms   []string       `json:"platforms"`
			Commands    []string       `json:"commands"`
			Config      map[string]any `json:"config"`
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			notKnown("its file is not valid: " + err.Error())
			continue
		}
		status := "optional"
		if requirement.Required {
			status = "required"
		} else if choice, ok := choices[name]; ok && choice.OptedIn != nil && *choice.OptedIn {
			status = "opted_in"
		}
		items = append(items, Item{Requirement: requirement, Plain: meta.Plain, Description: meta.Description, Risk: meta.Risk, Privilege: meta.Privilege, Bundling: meta.Bundling, Platforms: meta.Platforms, Commands: meta.Commands, ConfigSchema: meta.Config, Config: choices[name].Config, Status: status})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

// For resolves only the apps and resources in the apply plan. Reading every
// resource named in a manifest would include disabled and ignored dependencies
// and miss shared parts required by another resource.
func For(root string, state installation.Settings, closure installation.Closure) (Requirements, error) {
	return scope{environment: setupEnvironment(root)}.forClosure(root, state, closure)
}

func ForReadiness(root string, state installation.Settings, closure installation.Closure) (Requirements, error) {
	return scope{environment: setupEnvironment(root), readiness: true}.forClosure(root, state, closure)
}

func (s scope) forClosure(root string, state installation.Settings, closure installation.Closure) (Requirements, error) {
	files := make([]string, 0, 1+len(closure.Scenarios)+len(closure.Resources))
	// A desktop bundle has no project manifest, matching hostreq.ExcludeRoot.
	if installation.IsRepository() {
		project := filepath.Join(root, ".vrooli", "service.json")
		if _, err := os.Stat(project); !os.IsNotExist(err) {
			files = append(files, project)
		}
	}
	for _, member := range closure.Scenarios {
		files = append(files, filepath.Join(root, "scenarios", member.Name, ".vrooli", "service.json"))
	}
	for _, member := range closure.Resources {
		// An absent required resource has its own blocking readiness row.
		if !member.MissingManifest {
			files = append(files, filepath.Join(root, "resources", member.Name, "resource.json"))
		}
	}
	return s.in(root, state, files)
}

// In merges what these files ask of this computer during setup.
func In(root string, state installation.Settings, files []string) (Requirements, error) {
	return scope{environment: setupEnvironment(root)}.in(root, state, files)
}

func (s scope) in(root string, state installation.Settings, files []string) (Requirements, error) {
	tools, safeguards := map[string]Requirement{}, map[string]Requirement{}
	for _, file := range files {
		a, b, err := Load(file)
		if err != nil {
			return Requirements{}, fmt.Errorf("read host requirements: %w", err)
		}
		s.merge(tools, a)
		s.merge(safeguards, b)
	}
	toolItems, err := hostItems(root, "tools", tools, state.HostTools)
	if err != nil {
		return Requirements{}, err
	}
	safeguardItems, err := hostItems(root, "safeguards", safeguards, state.HostSafeguards)
	if err != nil {
		return Requirements{}, err
	}
	return Requirements{Tools: toolItems, Safeguards: safeguardItems}, nil
}

func RunsHere(platforms []string) bool {
	if len(platforms) == 0 {
		return true
	}
	for _, platform := range platforms {
		if platform == runtime.GOOS || (platform == "macos" && runtime.GOOS == "darwin") {
			return true
		}
	}
	return false
}
