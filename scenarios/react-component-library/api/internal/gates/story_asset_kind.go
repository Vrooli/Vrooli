package gates

import (
	"encoding/json"
	"os"
	"strings"
)

// storyManifest is what the story gates read of an asset's component.json to
// decide whether and how to measure it.
type storyManifest struct {
	releasePointers
	CatalogID    string `json:"catalogId"`
	AssetKind    string `json:"assetKind"`
	Supplemental bool   `json:"supplemental"`
}

// readStoryManifest reads a manifest; ok is false when it is unreadable or
// malformed, which the manifest gates report and no story gate measures through.
func readStoryManifest(path string) (storyManifest, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return storyManifest{}, false
	}
	var manifest storyManifest
	return manifest, json.Unmarshal(data, &manifest) == nil
}

// storyAssetKinds answers what kind an asset is, from the one authority the
// catalog gates agree on: the catalog's declaration of the asset, then the
// manifest's own assetKind for an asset the catalog does not list. Every story
// gate asks here, so "is it renderable" has one answer.
type storyAssetKinds map[string]string

func loadStoryAssetKinds(root string) (storyAssetKinds, error) {
	assets, err := loadAssets(Scope{Root: root})
	if err != nil {
		return nil, err
	}
	kinds := make(storyAssetKinds, len(assets))
	for _, asset := range assets {
		kinds[asset.Asset.ID] = asset.Asset.Kind
	}
	return kinds, nil
}

// kindOf is the catalog's kind for the asset, else the manifest's; empty when
// neither says.
func (k storyAssetKinds) kindOf(manifest storyManifest) string {
	if kind, listed := k[manifest.CatalogID]; listed && strings.TrimSpace(kind) != "" {
		return kind
	}
	return strings.TrimSpace(manifest.AssetKind)
}

// renderableStoryAssetKind reports the kinds that draw something and so owe a
// story contract measured against their props.
func renderableStoryAssetKind(assetKind string) bool {
	switch strings.ToLower(strings.TrimSpace(assetKind)) {
	case "primitive", "component", "pattern", "page-template", "navigation":
		return true
	default:
		return false
	}
}

// unclassifiedAssetFindings reports an asset that has a story contract but whose
// kind neither the catalog nor its manifest states. Without a kind no gate can
// say whether the asset draws something, so it would be silently unmeasured.
func unclassifiedAssetFindings(root, storyPath, assetID string) []Finding {
	return []Finding{{
		Code: "catalog.story_asset_unclassified", AssetID: assetID, File: repoRel(root, storyPath),
		Message:     "the asset has a story contract but no kind: it is not in the catalog and its manifest has no assetKind, so the story gates cannot tell whether to measure it",
		Remediation: "Declare the asset in the catalog, or set its manifest assetKind (`react-component-library components manifest-update`), so the story gates measure it.",
		DocsRef:     "docs/concepts/STORY-CONTRACT.md#coverage",
	}}
}
