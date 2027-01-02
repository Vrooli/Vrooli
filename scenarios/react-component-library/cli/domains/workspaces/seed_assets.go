package workspaces

import (
	"encoding/json"
	"fmt"
	"strings"

	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
)

type nonportableImage struct {
	Location string
	NodeID   string
}

// firstNonportableImage refuses authored image sources until curated seed
// packages can carry their bytes and a reviewed reuse-rights record. Workspace
// assets live outside the Workspace aggregate, and TemplateNode image sources
// may also be inline data or remote URLs, so copying the aggregate alone cannot
// prove that an image is portable or authorized for reuse.
func firstNonportableImage(workspace *workspacev1.Workspace) (nonportableImage, bool, error) {
	for _, page := range workspace.GetPages() {
		pageName := strings.TrimSpace(page.GetName())
		if pageName == "" {
			pageName = page.GetId()
		}
		if image, ok, err := findImageInJSON(page.GetSpecJson(), "page "+pageName); err != nil || ok {
			return image, ok, err
		}
		for _, display := range page.GetDisplays() {
			for _, state := range display.GetStates() {
				stateName := strings.TrimSpace(state.GetName())
				if stateName == "" {
					stateName = state.GetId()
				}
				location := fmt.Sprintf("page %s / display %s / state %s", pageName, display.GetId(), stateName)
				if image, ok, err := findImageInJSON(state.GetArgsJson(), location); err != nil || ok {
					return image, ok, err
				}
			}
		}
	}
	return nonportableImage{}, false, nil
}

func findImageInJSON(raw, location string) (nonportableImage, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return nonportableImage{}, false, nil
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nonportableImage{}, false, fmt.Errorf("%s has unreadable JSON: %w", location, err)
	}
	var found nonportableImage
	var walk func(any) bool
	walk = func(value any) bool {
		switch item := value.(type) {
		case map[string]any:
			if item["type"] == "image" {
				if props, ok := item["props"].(map[string]any); ok {
					if src, ok := props["src"].(string); ok && strings.TrimSpace(src) != "" {
						nodeID, _ := item["id"].(string)
						found = nonportableImage{Location: location, NodeID: nodeID}
						return true
					}
				}
			}
			for _, child := range item {
				if walk(child) {
					return true
				}
			}
		case []any:
			for _, child := range item {
				if walk(child) {
					return true
				}
			}
		}
		return false
	}
	ok := walk(value)
	return found, ok, nil
}
