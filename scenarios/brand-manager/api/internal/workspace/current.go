package workspace

import (
	"io/fs"
	"path/filepath"
)

// Current reads the committed document for policy checks without loading
// any other brand or projecting a draft into the app.
func Current(id string) (map[string]any, error) {
	if !validID.MatchString(id) {
		return nil, fs.ErrInvalid
	}
	root, err := Root()
	if err != nil {
		return nil, err
	}
	return read(filepath.Join(root, "brands", id, "brand.json"))
}
