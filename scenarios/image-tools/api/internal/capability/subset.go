package capability

import (
	"encoding/json"
	"slices"
)

// Subset compiles one distribution's declarations with the ordinary loader.
// Use the same validated registry for the renderer and the executable runners.
func Subset(include func(Manifest) bool) ([]byte, *Registry, error) {
	var doc seedDoc
	if err := json.Unmarshal(seedBytes, &doc); err != nil {
		return nil, nil, err
	}
	doc.Manifests = slices.DeleteFunc(doc.Manifests, func(m Manifest) bool { return !include(m) })
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, err
	}
	r, err := load(b)
	return b, r, err
}
