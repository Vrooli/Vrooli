package reconcile

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type collectionExperienceContract struct {
	Version                        string
	MinimumVisiblePixels           float64
	NarrowViewportMaximumWidth     float64
	MaximumInitialViewportFraction float64
	ReviewTrailingForms            bool
	ReviewTrailingActionSections   bool
}

func loadCollectionExperienceContract(repoRoot string) (collectionExperienceContract, error) {
	contractPath := filepath.Join(repoRoot, "scenarios", "react-component-library", "experience", "components", "collection-page.json")
	data, err := os.ReadFile(contractPath)
	if err != nil {
		return collectionExperienceContract{}, fmt.Errorf("read CollectionPage experience contract: %w", err)
	}
	var document struct {
		Component struct {
			ID       string `json:"id"`
			StoryRef string `json:"storyRef"`
		} `json:"component"`
		Claims []struct {
			ID     string          `json:"id"`
			Tier   string          `json:"tier"`
			Params json.RawMessage `json:"params"`
		} `json:"claims"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return collectionExperienceContract{}, fmt.Errorf("decode CollectionPage experience contract: %w", err)
	}
	const prefix = "../../library/components/CollectionPage/versions/"
	ref := document.Component.StoryRef
	if document.Component.ID != "collection-page" || !strings.HasPrefix(ref, prefix) || path.Base(ref) != "story.json" {
		return collectionExperienceContract{}, fmt.Errorf("CollectionPage contract has no exact story version")
	}
	version := strings.TrimSuffix(strings.TrimPrefix(ref, prefix), "/story.json")
	if version == "" || strings.ContainsAny(version, "/\\") {
		return collectionExperienceContract{}, fmt.Errorf("invalid CollectionPage contract version")
	}
	contract := collectionExperienceContract{Version: version}
	seenReachable, seenContinuation := false, false
	for _, claim := range document.Claims {
		if claim.Tier != "manual" {
			continue
		}
		switch claim.ID {
		case "collection-reachable":
			var params struct {
				MinimumVisiblePixels           float64 `json:"minimumVisiblePixels"`
				NarrowViewportMaximumWidth     float64 `json:"narrowViewportMaximumWidth"`
				MaximumInitialViewportFraction float64 `json:"maximumInitialViewportFraction"`
			}
			if err := json.Unmarshal(claim.Params, &params); err != nil {
				return collectionExperienceContract{}, fmt.Errorf("decode collection visibility parameters: %w", err)
			}
			contract.MinimumVisiblePixels = params.MinimumVisiblePixels
			contract.NarrowViewportMaximumWidth = params.NarrowViewportMaximumWidth
			contract.MaximumInitialViewportFraction = params.MaximumInitialViewportFraction
			seenReachable = true
		case "collection-continuation":
			var params struct {
				ReviewTrailingForms          *bool `json:"reviewTrailingForms"`
				ReviewTrailingActionSections *bool `json:"reviewTrailingActionSections"`
			}
			if err := json.Unmarshal(claim.Params, &params); err != nil || params.ReviewTrailingForms == nil || params.ReviewTrailingActionSections == nil {
				return collectionExperienceContract{}, fmt.Errorf("invalid collection continuation parameters")
			}
			contract.ReviewTrailingForms = *params.ReviewTrailingForms
			contract.ReviewTrailingActionSections = *params.ReviewTrailingActionSections
			seenContinuation = true
		}
	}
	if !seenReachable || !seenContinuation || contract.MinimumVisiblePixels <= 0 || contract.NarrowViewportMaximumWidth <= 0 || contract.MaximumInitialViewportFraction <= 0 || contract.MaximumInitialViewportFraction > 1 {
		return collectionExperienceContract{}, fmt.Errorf("CollectionPage experience parameters are missing or invalid")
	}
	return contract, nil
}
