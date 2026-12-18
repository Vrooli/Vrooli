package capability

import "testing"

func TestPresetTargetNamesTheRunsOperationModelAndAdapters(t *testing.T) {
	runs, model, adapters, ok := PresetTarget("pose_generate")
	if !ok {
		t.Fatal("pose_generate must be recognized as a preset")
	}
	if runs != "text_to_image" || model != "juggernaut-xl-v9" {
		t.Fatalf("pose_generate target = %q/%q, want text_to_image/juggernaut-xl-v9", runs, model)
	}
	if len(adapters) != 2 {
		t.Fatalf("pose_generate adapters = %d, want 2 (OpenPose + IP-Adapter)", len(adapters))
	}
	if runs, _, _, ok := PresetTarget("text_to_image"); ok || runs != "" {
		t.Fatal("a plain operation must not be reported as a preset")
	}
}

func TestBookArtPresetsUseAutoModelSelection(t *testing.T) {
	for _, m := range All() {
		if len(m.ID) < len("book_art_") || m.ID[:len("book_art_")] != "book_art_" {
			continue
		}
		if m.Preset == nil {
			t.Fatalf("%s is not a preset", m.ID)
		}
		if m.Preset.Model != "" && m.Preset.Model != "auto" {
			t.Errorf("%s hardcodes model %q; book-art presets must auto-select the installed best-fit model", m.ID, m.Preset.Model)
		}
		if runs, model, _, ok := PresetTarget(m.ID); !ok || runs != "text_to_image" || model != "" {
			t.Errorf("%s PresetTarget = %q/%q/%v, want text_to_image/''/true", m.ID, runs, model, ok)
		}
	}
}
