package principalsync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/vrooli/api-core/serviceprincipal"
)

// Declared is a principal a scenario asked for, and who asked.
type Declared struct {
	serviceprincipal.Declaration
	// Sources are the scenarios that declare it, sorted.
	Sources []string
}

// Discover reads the control-plane declaration and every scenario's declaration
// file under root/scenarios. A
// scenario with no file declares nothing; an invalid file is an error naming it,
// and so is one principal declared differently by two scenarios.
func Discover(root string) ([]Declared, error) {
	entries, err := os.ReadDir(filepath.Join(root, "scenarios"))
	if err != nil {
		return nil, fmt.Errorf("read scenarios: %w", err)
	}
	byName := map[string]*Declared{}
	add := func(path, source string) error {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		declarations, err := serviceprincipal.ParseDeclarations(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for _, d := range declarations {
			if known, ok := byName[d.Name]; ok {
				if !sameDeclaration(known.Declaration, d) {
					return fmt.Errorf("principal %q is declared differently by %s and %s; a principal name is unique", d.Name, known.Sources[0], source)
				}
				known.Sources = append(known.Sources, source)
				continue
			}
			byName[d.Name] = &Declared{Declaration: d, Sources: []string{source}}
		}
		return nil
	}
	if err := add(filepath.Join(root, filepath.FromSlash(serviceprincipal.DeclarationFile)), "control-plane"); err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, "scenarios", entry.Name(), filepath.FromSlash(serviceprincipal.DeclarationFile))
		if err := add(path, entry.Name()); err != nil {
			return nil, err
		}
	}
	out := make([]Declared, 0, len(byName))
	for _, d := range byName {
		sort.Strings(d.Sources)
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func sameDeclaration(a, b serviceprincipal.Declaration) bool {
	return a.Name == b.Name && a.Resource == b.Resource && a.Audience == b.Audience && sameScopes(a.Scopes, b.Scopes)
}

func sameScopes(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
