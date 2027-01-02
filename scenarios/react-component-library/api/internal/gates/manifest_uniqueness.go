package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"react-component-library/internal/librarywalk"
)

// ValidateManifestUniqueness fails every manifest whose catalogId or
// displayName another manifest also declares. An identity two assets share
// resolves to whichever the catalog reads first, so the other can never be
// tested, checked or published under its own name (DrawerShell was copied from
// FullPageDrawer with its catalogId and became untestable). Uniqueness is a
// property of the whole library, so the gate reads every manifest and only the
// findings are narrowed to the caller's asset selection.
func ValidateManifestUniqueness(scope Scope) (Result, error) {
	type declared struct{ path, library, catalogID, displayName string }
	var manifests []declared
	for _, kind := range librarywalk.AssetKinds {
		paths, err := librarywalk.Glob(filepath.Join(scope.Root, "scenarios", "react-component-library", "library", kind, "*", "component.json"))
		if err != nil {
			return Result{}, err
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				return Result{}, err
			}
			var doc struct {
				CatalogID    string `json:"catalogId"`
				LibraryID    string `json:"libraryId"`
				DisplayName  string `json:"displayName"`
				Supplemental bool   `json:"supplemental"`
			}
			if err := json.Unmarshal(data, &doc); err != nil {
				return Result{}, err
			}
			if doc.Supplemental {
				continue
			}
			manifests = append(manifests, declared{path: path, library: doc.LibraryID, catalogID: doc.CatalogID, displayName: doc.DisplayName})
		}
	}
	byIdentity := map[string][]declared{}
	for _, manifest := range manifests {
		if manifest.catalogID != "" {
			key := "catalogId\x00" + manifest.catalogID
			byIdentity[key] = append(byIdentity[key], manifest)
		}
		if manifest.displayName != "" {
			key := "displayName\x00" + manifest.displayName
			byIdentity[key] = append(byIdentity[key], manifest)
		}
	}
	keys := make([]string, 0, len(byIdentity))
	for key, owners := range byIdentity {
		if len(owners) > 1 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	result := Result{}
	for _, manifest := range manifests {
		if !scopeReportsAsset(scope, implementationName(manifest.path)) {
			continue
		}
		result.Inspected++
	}
	for _, key := range keys {
		field, value, _ := strings.Cut(key, "\x00")
		owners := byIdentity[key]
		libraries := make([]string, 0, len(owners))
		for _, owner := range owners {
			libraries = append(libraries, owner.library)
		}
		for _, owner := range owners {
			if !scopeReportsAsset(scope, implementationName(owner.path)) {
				continue
			}
			result.Findings = append(result.Findings, Finding{
				Code: "catalog.manifest_identity_duplicate", AssetID: implementationName(owner.path), File: repoRel(scope.Root, owner.path),
				Message:     fmt.Sprintf("%s %q is declared by %d manifests (%s)", field, value, len(owners), strings.Join(libraries, ", ")),
				Remediation: fmt.Sprintf("Give each asset its own %s; a copied manifest keeps the source asset's identity until it is renamed.", field),
				DocsRef:     "docs/concepts/ARCHITECTURE.md#catalog-graph-projection",
			})
		}
	}
	return nonEmpty(result, "manifest-uniqueness"), nil
}
