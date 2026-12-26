package gates

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"react-component-library/internal/components"
	"react-component-library/internal/librarywalk"
)

// storyVersion is one authored version directory a story gate measures.
type storyVersion struct {
	AssetID    string
	VersionDir string
}

// authoredStoryVersions lists the version directories story gates measure: the
// latest release and the open draft of every in-scope renderable asset, where
// renderable comes from the catalog's kind for the asset (see storyAssetKinds).
// Earlier releases are immutable, so a finding there could only be fixed by a
// new version.
func authoredStoryVersions(scope Scope) ([]storyVersion, error) {
	kinds, err := loadStoryAssetKinds(scope.Root)
	if err != nil {
		return nil, err
	}
	paths, err := librarywalk.Glob(filepath.Join(scope.Root, "scenarios", "react-component-library", "library", "*", "*", "component.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var versions []storyVersion
	for _, manifestPath := range paths {
		if strings.Contains(filepath.ToSlash(manifestPath), "/library/.retired/") {
			continue
		}
		assetID := implementationName(manifestPath)
		if !scopeReportsAsset(scope, assetID) {
			continue
		}
		// A malformed manifest is the manifest gates' finding to report; there is
		// no version to measure through it.
		manifest, ok := readStoryManifest(manifestPath)
		if !ok || !renderableStoryAssetKind(kinds.kindOf(manifest)) {
			continue
		}
		for _, version := range manifest.authoredVersions() {
			versionDir := filepath.Join(filepath.Dir(manifestPath), "versions", version)
			if !versionInScope(scope, versionDir) {
				continue
			}
			if _, err := os.Stat(versionDir); err != nil {
				continue
			}
			versions = append(versions, storyVersion{AssetID: assetID, VersionDir: versionDir})
		}
	}
	return versions, nil
}

// derivePropSurfaces reads the public prop surface of every version directory
// with the TypeScript compiler, in one compiler run, keyed by version directory.
// A failure to run the compiler is an error, never an empty surface: a gate that
// cannot read the props must not report "nothing to cover".
func derivePropSurfaces(scope Scope, targets []storyVersion) (map[string]components.PropSurface, error) {
	if len(targets) == 0 {
		return map[string]components.PropSurface{}, nil
	}
	libraryRoot := filepath.Join(scope.Root, "scenarios", "react-component-library", "library")
	deriver, err := components.NewPropSurfaceDeriver(scope.Root, libraryRoot)
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(targets))
	for _, target := range targets {
		dirs = append(dirs, target.VersionDir)
	}
	ctx := scope.Context
	if ctx == nil {
		ctx = context.Background()
	}
	byAbsolute, err := deriver.Derive(ctx, dirs...)
	if err != nil {
		return nil, err
	}
	surfaces := make(map[string]components.PropSurface, len(targets))
	for _, target := range targets {
		absolute, err := filepath.Abs(target.VersionDir)
		if err != nil {
			return nil, err
		}
		surfaces[target.VersionDir] = byAbsolute[absolute]
	}
	return surfaces, nil
}

// propSurfaceFindings reports what the compiler could not read, so a story gate
// that derives its requirements from the props never silently reasons about an
// empty surface. A component whose props type cannot be found, and every prop
// whose type does not resolve (an unresolved import) or whose props are an open
// record, is a finding; a prop deliberately typed any or unknown is an opaque
// structured value, not a finding.
func propSurfaceFindings(root, storyPath, assetID, version string, surface components.PropSurface) []Finding {
	var findings []Finding
	add := func(message string) {
		findings = append(findings, Finding{
			Code: "catalog.story_props_underived", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("%s: %s", version, message),
			Remediation: "Give the exported component an explicit props type the compiler can read: export the component named for the asset, fix the import the props type comes from, or replace an open record (`Record<string, unknown>`) with the props it takes. A prop deliberately typed any or unknown is an opaque value and is not a finding.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#derived-requirements",
		})
	}
	if surface.Status == components.PropSurfaceUnderived {
		add(fmt.Sprintf("the component's props cannot be derived (%s)", surface.Reason))
	}
	for _, prop := range surface.Underived {
		add(fmt.Sprintf("prop %q cannot be derived (%s)", prop.Path, prop.Reason))
	}
	return findings
}

// storyRenderAnalysis is the one render analysis every story gate uses: specimens
// identified by what they render, absent args filled from the component's code
// defaults, so coverage and distinctness always agree on which stories are
// the same render.
func storyRenderAnalysis(storyPath string, contract *components.StoryContract, surface components.PropSurface) (*components.StoryRenders, error) {
	return components.AnalyzeStoryRenders(contract, components.RenderBasis{Identify: components.SpecimenIdentityOf(filepath.Dir(storyPath)), Surface: &surface})
}
