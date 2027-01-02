package installation

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// closureResult is everything that the chosen apps and parts cannot work without,
// with the choices themselves. What an app can do without is not in it: the
// library says what an app can do less, and a person adds that by its name.
type Closure struct {
	Scenarios []Member
	Resources []Member
}

type Member struct {
	Name string
	// Direct: a person chose it. Required: something in the closure needs it.
	Direct   bool
	Required bool
	// NeededBy are the apps that need it, by name.
	NeededBy []string
	// MissingManifest prevents an old observation from certifying a resource
	// that is no longer in this catalog.
	MissingManifest bool
}

type Dependency struct {
	Enabled       *bool  `json:"enabled"`
	Required      bool   `json:"required"`
	StartupPolicy string `json:"startup_policy"`
}

// needed is the same rule as in the library.
func (d Dependency) needed() bool {
	return d.Required && (d.Enabled == nil || *d.Enabled) && d.StartupPolicy != "ignore"
}

// policy says when a dependency starts.
func (d Dependency) Policy() string {
	if policy := strings.ToLower(strings.TrimSpace(d.StartupPolicy)); policy != "" {
		return policy
	}
	if d.Required {
		return "must_start"
	}
	return "try_start"
}

type closureManifest struct {
	Dependencies struct {
		Scenarios map[string]Dependency `json:"scenarios"`
		Resources map[string]Dependency `json:"resources"`
	} `json:"dependencies"`
}

// closureWalk follows the files from what was chosen to what that needs.
type closureWalk struct {
	root                 string
	scenarios, resources map[string]*Member
}

func ClosureOfChosen(root string, models []App) (Closure, error) {
	return ClosureOf(root, models, Settings{})
}

func ClosureOf(root string, models []App, state Settings) (Closure, error) {
	walk := closureWalk{root: root, scenarios: map[string]*Member{}, resources: map[string]*Member{}}
	for _, model := range models {
		if model.Selected() {
			if err := walk.scenario(model.Name, ""); err != nil {
				return Closure{}, err
			}
		}
	}
	for name, choice := range state.Resources {
		if choice.Enabled != nil && *choice.Enabled {
			if err := walk.resource(name, "", false); err != nil {
				return Closure{}, err
			}
		}
	}
	return Closure{Scenarios: closureMembers(walk.scenarios), Resources: closureMembers(walk.resources)}, nil
}

// scenario adds an app and what it needs. Without a user, a person chose it.
func (w *closureWalk) scenario(name, user string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if !reach(w.scenarios, name, user, user != "") {
		return nil
	}
	var manifest closureManifest
	if err := ReadManifest(filepath.Join(w.root, "scenarios", name, ".vrooli", "service.json"), &manifest); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("scenario dependency %q has no manifest", name)
		}
		return err
	}
	for other, spec := range manifest.Dependencies.Scenarios {
		if spec.needed() {
			if err := w.scenario(other, name); err != nil {
				return err
			}
		}
	}
	for part, spec := range manifest.Dependencies.Resources {
		if spec.needed() {
			if err := w.resource(part, name, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// resource adds a part and the parts that it needs. The app is empty when no app
// needs it by itself.
func (w *closureWalk) resource(name, app string, required bool) error {
	name = strings.ToLower(strings.TrimSpace(name))
	var manifest struct {
		Dependencies []string `json:"dependencies"`
	}
	err := ReadManifest(filepath.Join(w.root, "resources", name, "resource.json"), &manifest)
	if errors.Is(err, fs.ErrNotExist) {
		// A chosen part that is gone is nothing to set up. One that is needed is
		// named, and fails by itself.
		if required {
			reach(w.resources, name, app, true)
			w.resources[name].MissingManifest = true
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !reach(w.resources, name, app, required) {
		return nil
	}
	for _, other := range manifest.Dependencies {
		if strings.TrimSpace(other) == "" {
			continue
		}
		if err := w.resource(other, "", true); err != nil {
			return err
		}
	}
	return nil
}

// reach notes one use and reports whether it is the first time here.
func reach(members map[string]*Member, name, user string, required bool) bool {
	member, known := members[name]
	if !known {
		member = &Member{Name: name}
		members[name] = member
	}
	member.Required = member.Required || required
	member.Direct = member.Direct || !required
	if user != "" && !slices.Contains(member.NeededBy, user) {
		member.NeededBy = append(member.NeededBy, user)
	}
	return !known
}

func ReadManifest(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func closureMembers(members map[string]*Member) []Member {
	all := make([]Member, 0, len(members))
	for _, member := range members {
		slices.Sort(member.NeededBy)
		all = append(all, *member)
	}
	slices.SortFunc(all, func(a, b Member) int { return strings.Compare(a.Name, b.Name) })
	return all
}
