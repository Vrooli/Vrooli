package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestLibraryReferencesCoverageAndPrompt(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)

	// A work whose format_key names the format is a derived reference.
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"id": "ref-work-ui", "title": "UI reference", "format_key": "ui-launch-film", "purpose": "showcase",
	}, nil); resp.StatusCode >= 300 {
		t.Fatalf("create work status=%d body=%s", resp.StatusCode, raw)
	}

	// An explicit linked reference for a style (nothing derives styles yet).
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/library/references", map[string]any{
		"item_kind": "style", "item_id": "swiss-motion", "work_id": "ref-work-ui", "role": "reference",
	}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("attach reference status=%d body=%s", resp.StatusCode, raw)
	}

	// Coverage for formats includes the derived reference.
	resp, raw := env.req(t, http.MethodGet, "/api/v1/library/coverage?kind=format", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("coverage status=%d body=%s", resp.StatusCode, raw)
	}
	var coverage struct {
		Items []struct {
			ItemID       string `json:"item_id"`
			References   int    `json:"references"`
			HasReference bool   `json:"has_reference"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &coverage); err != nil {
		t.Fatalf("coverage json: %v", err)
	}
	found := false
	for _, it := range coverage.Items {
		if it.ItemID == "ui-launch-film" {
			found = true
			if it.References < 1 || !it.HasReference {
				t.Fatalf("ui-launch-film expected a derived reference, got %+v", it)
			}
		}
	}
	if !found {
		t.Fatalf("ui-launch-film missing from coverage")
	}

	// The prompt names the item and tells the agent how to attach evidence.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/library/prompt?kind=format&id=ui-launch-film", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("prompt status=%d body=%s", resp.StatusCode, raw)
	}
	var prompt struct {
		OK     bool   `json:"ok"`
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(raw, &prompt); err != nil {
		t.Fatalf("prompt json: %v", err)
	}
	if !prompt.OK || prompt.Prompt == "" || !strings.Contains(prompt.Prompt, "ui-launch-film") || !strings.Contains(prompt.Prompt, "library attach") {
		t.Fatalf("prompt not commissionable: %q", prompt.Prompt)
	}
}

func TestCaptionKitsCarryReferenceEvidence(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)

	// The caption registry is reachable and lists the synced kits.
	resp, raw := env.req(t, http.MethodGet, "/api/v1/caption-kits", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "clean-explainer") {
		t.Fatalf("caption-kits list status=%d body=%s", resp.StatusCode, raw)
	}

	// Coverage includes every caption kit (none referenced yet).
	resp, raw = env.req(t, http.MethodGet, "/api/v1/library/coverage?kind=caption", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("caption coverage status=%d body=%s", resp.StatusCode, raw)
	}
	var coverage struct {
		Items []struct {
			ItemID       string `json:"item_id"`
			Name         string `json:"name"`
			HasReference bool   `json:"has_reference"`
		} `json:"items"`
		Summary struct {
			Items   int `json:"items"`
			Missing int `json:"missing"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(raw, &coverage); err != nil {
		t.Fatalf("caption coverage json: %v", err)
	}
	found := false
	for _, it := range coverage.Items {
		if it.ItemID == "clean-explainer" {
			found = true
			if it.Name == "" {
				t.Fatalf("caption kit should have a display name: %+v", it)
			}
		}
	}
	if !found || coverage.Summary.Items < 2 || coverage.Summary.Missing < 2 {
		t.Fatalf("caption coverage incomplete: %+v", coverage)
	}

	// An explicit reference links a work to a caption kit and shows in coverage.
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/library/references", map[string]any{
		"item_kind": "caption", "item_id": "clean-explainer", "work_id": "ref-work-ui",
	}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("attach caption reference status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/library/item?kind=caption&id=clean-explainer", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "ref-work-ui") {
		t.Fatalf("caption item references status=%d body=%s", resp.StatusCode, raw)
	}

	// The commission brief names the caption family so a producer knows the target.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/library/prompt?kind=caption&id=fast-social", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "fast-chunk-pop") {
		t.Fatalf("caption prompt status=%d body=%s", resp.StatusCode, raw)
	}
}
