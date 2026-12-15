package gates

import "strings"

type axObservation struct {
	DOM           axDOM             `json:"dom"`
	ComputedStyle map[string]string `json:"computedStyle"`
	Children      []axObservation   `json:"children"`
}

type axDOM struct {
	Tag        string            `json:"tag"`
	Attributes map[string]string `json:"attributes"`
}

func catalogStamp(attributes map[string]string) string {
	if sourceSlot := strings.TrimSpace(attributes["data-rcl-source-slot"]); sourceSlot != "" {
		return sourceSlot
	}
	return strings.TrimSpace(attributes["data-rcl-asset"])
}

func stampedAsset(root axObservation) string {
	if stamp := catalogStamp(root.DOM.Attributes); stamp != "" {
		return stamp
	}
	for _, child := range root.Children {
		if stamp := stampedAsset(child); stamp != "" {
			return stamp
		}
	}
	return ""
}
