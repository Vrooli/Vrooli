package components

import (
	"fmt"

	"react-component-library/internal/catalogbuild"
)

// deriveCatalog re-derives the catalog artifacts one asset owns (its manifest
// projection, missing story contracts and dependency locks) with the same
// generator the whole-library build runs, so an authoring operation never
// leaves the catalog stale for the asset it just changed. Callers hold the
// library mutation lock, which is also what serializes this with other
// authoring writes. Isolated fixture libraries have no generator and nothing
// to derive. A publication passes releases so the asset's package exports are
// derived with it; a draft operation does not touch them.
func (s *service) deriveCatalog(c Component, releases bool) error {
	if s.source == nil {
		return nil
	}
	repoRoot := RepositoryRootFromLibrary(s.source.Root())
	if repoRoot == "" || !catalogbuild.Available(repoRoot) {
		return nil
	}
	if _, err := catalogbuild.Build(repoRoot, catalogbuild.Options{Assets: []string{c.Slug}, Releases: releases}); err != nil {
		return fmt.Errorf("derive catalog artifacts for %s: %w", c.LibraryID, err)
	}
	return nil
}
