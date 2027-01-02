package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browsercapture"
	uxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/uxcapture"
	visualv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	visualconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth/visualhealth_v1connect"
)

// One owner session supplies every lens. Fetch only the artifacts actually
// consumed by the analyzer, keyed by their declared kind rather than filename.
func (h *handlers) captureUXBundle(ctx context.Context, scenario, route, theme, viewport string, strictTokens bool) (*uxv1.Bundle, map[string][]byte, error) {
	width, height := dimensionsForBundle(viewport)
	manifest, err := h.browser.ScenarioBundle(ctx, browsercapture.ScenarioRequest{
		Scenario: scenario, Route: route, Width: width, Height: height, Theme: theme, StrictTokens: strictTokens,
	})
	if err != nil {
		return nil, nil, err
	}
	if manifest.GetViewport() == nil || manifest.GetTheme() != theme {
		return nil, nil, errors.New("capture requires the exact viewport and theme")
	}
	if len(manifest.Lenses) != 7 {
		return nil, nil, errors.New("capture must report all L0-L6 lens states")
	}
	for _, name := range []string{"L0", "L1", "L2", "L3", "L4", "L5", "L6"} {
		lens := manifest.Lenses[name]
		switch lens.GetStatus() {
		case "present":
		case "partial", "absent":
			if strings.TrimSpace(lens.GetReason()) == "" {
				return nil, nil, fmt.Errorf("capture omits the %s lens reason", name)
			}
		default:
			return nil, nil, fmt.Errorf("capture has invalid %s lens status", name)
		}
	}
	limits := map[string]int64{"pixels": 20 << 20, "frozen-page": 5 << 20, "outline": 1 << 20, "style-census": 1 << 20}
	if strictTokens {
		limits["strict-token-diagnostic"] = 1 << 20
	}
	files := make(map[string][]byte, len(limits))
	for _, entry := range manifest.Artifacts {
		kind := entry.GetKind()
		limit, needed := limits[kind]
		if !needed {
			continue
		}
		content, err := h.browser.Artifact(ctx, manifest, kind, limit)
		if err != nil {
			return nil, nil, err
		}
		files[kind] = content
	}
	return manifest, files, nil
}

func dimensionsForBundle(viewport string) (int, int) {
	switch viewport {
	case "mobile":
		return 390, 844
	case "tablet":
		return 820, 1180
	default:
		return 1280, 800
	}
}

// ex9Layout adapts the privacy-safe outline and style census to the subset of
// UI Health's historic layout contract used by its visual analyzer.
func ex9Layout(man *uxv1.Bundle, outlineRaw, styleRaw []byte) string {
	var outline struct {
		Nodes []struct {
			Kind, Tag, Name, Text, Selector string
			Role                            *string
			Rect                            struct{ X, Y, Width, Height float64 }
			Disabled                        bool   `json:"disabled"`
			ActionType                      string `json:"actionType"`
		} `json:"nodes"`
	}
	_ = json.Unmarshal(outlineRaw, &outline)
	var style struct {
		Clusters []struct {
			Category, Property, Value string
			Sources                   []struct{ Selector, Tag string }
		} `json:"clusters"`
	}
	_ = json.Unmarshal(styleRaw, &style)
	elements := make([]map[string]any, 0, len(outline.Nodes))
	for _, n := range outline.Nodes {
		role := ""
		if n.Role != nil {
			role = *n.Role
		}
		text := n.Text
		if text == "" {
			text = n.Name
		}
		nodeType := "element"
		if n.Kind == "action" {
			nodeType = "action"
		}
		elements = append(elements, map[string]any{"selector": n.Selector, "tag": n.Tag, "role": role, "text": text, "type": n.ActionType, "x": n.Rect.X, "y": n.Rect.Y, "width": n.Rect.Width, "height": n.Rect.Height, "disabled": n.Disabled, "interactive": n.Kind == "action", "nodeType": nodeType})
	}
	tokens := make([]string, 0)
	for _, c := range style.Clusters {
		tokens = append(tokens, c.Property+":"+c.Value)
	}
	data, _ := json.Marshal(map[string]any{"viewport": map[string]any{"width": man.Viewport.Width, "height": man.Viewport.Height}, "document": map[string]any{"width": man.Viewport.Width, "height": man.Viewport.Height}, "capture": map[string]any{"kind": "browser_viewport"}, "elements": elements, "tokens": tokens})
	return string(data)
}

func analyzeUXBundle(ctx context.Context, visual visualconnect.VisualHealthServiceClient, scenario, route, viewport, theme string, man *uxv1.Bundle, files map[string][]byte) ([]finding, error) {
	layout := ex9Layout(man, files["outline"], files["style-census"])
	resp, err := visual.AnalyzeArtifacts(ctx, connect.NewRequest(&visualv1.AnalyzeArtifactsRequest{
		Scenario: scenario, RunId: man.GetId(),
		Steps: []*visualv1.VisualStepArtifact{{
			StepId: "capture", Label: viewport + " " + theme, Url: route,
			Viewport:   &visualv1.Viewport{DeviceProfile: viewport, Width: man.Viewport.Width, Height: man.Viewport.Height},
			LayoutJson: layout, ScreenshotPng: files["pixels"], DomHtml: string(files["frozen-page"]),
		}},
	}))
	if err != nil {
		return nil, err
	}
	out := []finding{}
	for _, s := range resp.Msg.GetSteps() {
		for _, f := range s.GetFindings() {
			out = append(out, finding{Rule: f.GetCode(), Severity: f.GetSeverity().String(), Selector: f.GetLocation(), Message: f.GetMessage(), Viewport: viewport, Theme: theme})
		}
	}
	return out, nil
}
