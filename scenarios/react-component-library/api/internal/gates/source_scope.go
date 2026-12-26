// Package gates contains deterministic, browser-free catalog gate runners.
// Runners return findings for authored/implementation defects; they only return
// an error when their inputs cannot be read.
package gates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"react-component-library/internal/librarywalk"
)

func libraryAssetForPath(libraryRoot, file string) string {
	relative, err := filepath.Rel(libraryRoot, filepath.Clean(file))
	if err != nil || strings.HasPrefix(relative, "..") {
		return ""
	}
	segments := strings.Split(filepath.ToSlash(relative), "/")
	if len(segments) < 2 {
		return ""
	}
	return segments[1]
}

func countCatalogSources(scope Scope) int {
	sources, _ := activeLibrarySources(scope)
	return len(sources)
}

// activeLibrarySources returns the files represented by each manifest's
// latest and draft pointers. Historical versions remain available to callers
// that pin them explicitly, but corpus-wide quality gates should measure the
// active catalog surface consistently with indexing, coverage, and the type
// gate rather than double-counting retired implementations.
func activeLibrarySources(scope Scope) ([]string, error) {
	if scope.Set.Files != nil {
		sources := make([]string, 0, len(scope.Set.Files))
		for _, path := range scope.Set.Files {
			if (strings.ToLower(filepath.Ext(path)) == ".ts" || strings.ToLower(filepath.Ext(path)) == ".tsx") && sourceInScope(scope.Root, path, scope) {
				sources = append(sources, path)
			}
		}
		sort.Strings(sources)
		return sources, nil
	}
	root := scope.Root
	var sources []string
	for _, kind := range librarywalk.AssetKinds {
		manifests, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", kind, "*", "component.json"))
		if err != nil {
			return nil, err
		}
		for _, manifest := range manifests {
			data, err := os.ReadFile(manifest)
			if err != nil {
				return nil, err
			}
			var pointers releasePointers
			if err := json.Unmarshal(data, &pointers); err != nil {
				return nil, err
			}
			for _, version := range pointers.authoredVersions() {
				for _, extension := range []string{"*.ts", "*.tsx"} {
					matches, err := librarywalk.Glob(filepath.Join(filepath.Dir(manifest), "versions", version, extension))
					if err != nil {
						return nil, err
					}
					for _, path := range matches {
						if sourceInScope(root, path, scope) {
							sources = append(sources, path)
						}
					}
				}
			}
		}
	}
	if len(sources) > 0 {
		sort.Strings(sources)
		return sources, nil
	}

	// Keep the unit-level gate contract useful for isolated fixtures that do
	// not need a full component manifest. Real repositories always take the
	// manifest-backed path above.
	for _, kind := range librarywalk.AssetKinds {
		for _, extension := range []string{"*.ts", "*.tsx"} {
			matches, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", kind, "*", "versions", "*", extension))
			if err != nil {
				return nil, err
			}
			for _, path := range matches {
				if sourceInScope(root, path, scope) {
					sources = append(sources, path)
				}
			}
		}
	}
	sort.Strings(sources)
	return sources, nil
}

func sourceInScope(root, sourcePath string, scope Scope) bool {
	if scope.IsFullCorpus() {
		return true
	}
	selected := make(map[string]bool, len(scope.Assets))
	for _, assetID := range scope.Assets {
		selected[assetID] = true
	}
	versionDir := filepath.Dir(sourcePath)
	if requested := strings.TrimSpace(scope.Version); requested != "" && filepath.Base(versionDir) != requested {
		return false
	}
	assetDir := filepath.Dir(filepath.Dir(versionDir))
	manifestPath := filepath.Join(assetDir, "component.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return false
	}
	var manifest struct {
		CatalogID    string `json:"catalogId"`
		LibraryID    string `json:"libraryId"`
		Supplemental bool   `json:"supplemental"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return false
	}
	assetID := manifest.CatalogID
	if assetID == "" && manifest.Supplemental {
		assetID = "supplemental." + strings.ReplaceAll(manifest.LibraryID, ":", ".")
	}
	return selected[assetID]
}

func implementationSource(root, catalogID string) (string, string, bool, error) {
	sources, err := implementationSources(root, catalogID)
	if err != nil || len(sources) == 0 {
		return "", "", false, err
	}
	return sources[0].Manifest, sources[0].Path, true, nil
}

type implementationSourceEntry struct {
	Manifest string
	Path     string
	Version  string
}

// assetManifest is the part of a component manifest the source lookups read.
type assetManifest struct {
	Path       string
	CatalogID  string   `json:"catalogId"`
	LibraryID  string   `json:"libraryId"`
	Latest     string   `json:"latest"`
	Draft      string   `json:"draft"`
	Deprecated []string `json:"deprecatedVersions"`
}

// findAssetManifest locates the manifest an asset id (catalog or library id)
// names, or reports false.
func findAssetManifest(root, assetID string) (assetManifest, bool, error) {
	var paths []string
	for _, kind := range librarywalk.AssetKinds {
		matches, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", kind, "*", "component.json"))
		if err != nil {
			return assetManifest{}, false, err
		}
		paths = append(paths, matches...)
	}
	sort.Strings(paths)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return assetManifest{}, false, err
		}
		manifest := assetManifest{Path: path}
		if err := json.Unmarshal(data, &manifest); err != nil {
			return assetManifest{}, false, err
		}
		if manifest.CatalogID == assetID || manifest.LibraryID == assetID {
			return manifest, true, nil
		}
	}
	return assetManifest{}, false, nil
}

// implementationSources returns the one version of an asset the gates built on
// this lookup judge: its latest release, the version consumers get today (an
// asset that has never been released has only its draft). An earlier release is
// immutable history a finding cannot be fixed in, and the open draft of a released
// asset is reached by pinning it (implementationSourcesForScope), as an edit
// check does. Whether the package exports map has caught up with a release is the
// business of the gates that read the map, not a reason to measure some other
// version in the release's place.
func implementationSources(root, assetID string) ([]implementationSourceEntry, error) {
	manifest, found, err := findAssetManifest(root, assetID)
	if err != nil || !found {
		return nil, err
	}
	version := strings.TrimSpace(manifest.Latest)
	if version == "" {
		version = strings.TrimSpace(manifest.Draft)
	}
	if version == "" || containsString(manifest.Deprecated, version) {
		return nil, nil
	}
	return implementationEntry(manifest, version), nil
}

// implementationSourcesForScope is implementationSources for an explicit
// version: an edit check inspects the version under test even when it is the
// new draft, which is not the latest release yet.
func implementationSourcesForScope(root, assetID, version string) ([]implementationSourceEntry, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return implementationSources(root, assetID)
	}
	manifest, found, err := findAssetManifest(root, assetID)
	if err != nil || !found {
		return nil, err
	}
	return implementationEntry(manifest, version), nil
}

// implementationEntry names the public implementation file of one version, or
// nothing when the version has no directory or no source.
func implementationEntry(manifest assetManifest, version string) []implementationSourceEntry {
	assetDir := filepath.Dir(manifest.Path)
	versionDir := filepath.Join(assetDir, "versions", version)
	if info, err := os.Stat(versionDir); err != nil || !info.IsDir() {
		return nil
	}
	name := filepath.Base(assetDir)
	source := filepath.Join(versionDir, name+".tsx")
	if _, err := os.Stat(source); err != nil {
		// Hooks and services commonly use a .ts entrypoint while their
		// story.tsx is also present. Prefer the named implementation before
		// falling back to any version source; gates must inspect the public
		// implementation, not the preview specimen.
		source = filepath.Join(versionDir, name+".ts")
		if _, err := os.Stat(source); err != nil {
			matches := versionSources(versionDir)
			if len(matches) == 0 {
				return nil
			}
			source = matches[0]
		}
	}
	return []implementationSourceEntry{{Manifest: manifest.Path, Path: source, Version: version}}
}
