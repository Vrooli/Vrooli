package components

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
)

// IndexFindingPropSurface reports that a version's public prop surface could
// not be derived, so its story args fields are empty rather than read.
const IndexFindingPropSurface IndexFindingKind = "prop_surface_unavailable"

// propSurfaceDeriver returns the compiler-backed deriver for an indexer rooted
// on disk, or nil for an in-memory tree the compiler cannot read.
func (idx *Indexer) propSurfaceDeriver() (*PropSurfaceDeriver, error) {
	if idx.diskMutationRoot == "" {
		return nil, nil
	}
	return NewPropSurfaceDeriver(RepositoryRootFromLibrary(idx.root), idx.root)
}

// propSurface derives the public props of one version directory (a path inside
// the indexer's tree). An in-memory tree has no compiler-readable sources and
// yields an empty surface; a derivation failure yields an empty surface and a
// finding, never a silent empty one.
func (idx *Indexer) propSurface(versionPath string) (PropSurface, *IndexFinding) {
	deriver, err := idx.propSurfaceDeriver()
	if err == nil && deriver != nil {
		var surfaces map[string]PropSurface
		dir := filepath.Join(idx.root, filepath.FromSlash(versionPath))
		if surfaces, err = deriver.Derive(context.Background(), dir); err == nil {
			return surfaces[dir], nil
		}
	}
	if err == nil {
		return PropSurface{}, nil
	}
	return PropSurface{}, &IndexFinding{Kind: IndexFindingPropSurface, SourcePath: versionPath, Field: "/args/fields", Detail: err.Error()}
}

// prefetchPropSurfaces derives every version directory of the tree in one
// compiler run, so a full index does not start the compiler once per version.
// A failure here is not reported: each version asks again and reports its own.
func (idx *Indexer) prefetchPropSurfaces(ctx context.Context) {
	deriver, err := idx.propSurfaceDeriver()
	if err != nil || deriver == nil {
		return
	}
	matches, err := fs.Glob(idx.fs, "*/*/versions/*")
	if err != nil {
		return
	}
	dirs := make([]string, 0, len(matches))
	for _, match := range matches {
		if strings.Contains(match, "/.") || strings.HasPrefix(match, ".") {
			continue
		}
		if info, statErr := fs.Stat(idx.fs, match); statErr == nil && info.IsDir() {
			dirs = append(dirs, filepath.Join(idx.root, filepath.FromSlash(match)))
		}
	}
	_, _ = deriver.Derive(ctx, dirs...)
}
