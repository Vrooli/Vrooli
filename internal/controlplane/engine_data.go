package controlplane

import (
	"fmt"

	"github.com/vrooli/vrooli/internal/resources/runtime/storage"
)

// EngineData is the folder where an engine keeps what it stored, as its own
// start resolves it. Nothing is made or read there.
func (d *Door) EngineData(id string) (string, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{UserHomeDir: func() (string, error) { return d.home, nil }})
	if err != nil {
		return "", err
	}
	paths, err := resolver.Resolve(storage.Options{ResourceID: id})
	if err != nil {
		return "", fmt.Errorf("where %s keeps its data is not known: %w", id, err)
	}
	return paths.DataDir, nil
}
