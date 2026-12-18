package components

import (
	"sort"
	"strings"

	"react-component-library/internal/gatedecl"
)

// CatalogKindDirectories reads the gate declarations' vocabulary and returns the
// authored library roots that can contain registry manifests. The catalog's
// semantic kinds intentionally collapse onto the small set of filesystem
// roots used by the library (for example pattern and navigation assets are
// component assets, while runtime-service assets live under services).
func CatalogKindDirectories() ([]string, error) {
	declarations, err := gatedecl.All()
	if err != nil {
		return nil, err
	}
	kinds := map[string]struct{}{}
	for _, gate := range declarations {
		for _, kind := range gate.AppliesTo {
			kinds[strings.TrimSpace(kind)] = struct{}{}
		}
	}
	directories := map[string]struct{}{}
	for kind := range kinds {
		directory := "components"
		switch kind {
		case "foundation":
			directory = "foundations"
		case "primitive":
			directory = "primitives"
		case "runtime-hook":
			directory = "hooks"
		case "runtime-service":
			directory = "services"
		}
		directories[directory] = struct{}{}
	}
	out := make([]string, 0, len(directories))
	for directory := range directories {
		out = append(out, directory)
	}
	sort.Strings(out)
	return out, nil
}
