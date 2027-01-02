package capability

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCardsHaveCompleteSettings(t *testing.T) {
	c := Default().Catalog()
	if len(c.Tools) != len(All()) || len(c.Retired) != 2 {
		t.Fatalf("published %d tools and %d retirement notices", len(c.Tools), len(c.Retired))
	}
	for _, card := range c.Tools {
		if !Has(card.ID) || card.Name == "" || card.Line == "" || c.Groups[card.Group] == "" || card.Settings == nil || len(card.Takes) == 0 || card.Gives == "" || card.Act == "" || card.Likeness == "" || card.Made == "" {
			t.Fatalf("incomplete card: %+v", card)
		}
		for _, s := range card.Settings {
			if s.Name == "" || s.Name == s.ID || !json.Valid(s.Default) {
				t.Fatalf("%s: %s has no usable control", card.ID, s.ID)
			}
		}
	}
	for id, reason := range c.Retired {
		if reason == "" || Has(id) {
			t.Errorf("%s is still public or unexplained", id)
		}
	}
}

func TestNewToolReachesEveryView(t *testing.T) {
	var seed seedDoc
	if err := json.Unmarshal(seedBytes, &seed); err != nil {
		t.Fatal(err)
	}
	m, _ := Get("adjust")
	m.ID = "test_fixture_lift"
	m.Name = "Test lift"
	m.Ideas = nil
	m.CLI = nil
	m.Settings = m.Settings[:1]
	seed.Manifests = append(seed.Manifests, m)
	b, _ := json.Marshal(seed)
	r, err := load(b)
	if err != nil {
		t.Fatal(err)
	}
	var schema string
	for _, op := range r.Published("") {
		if op.Id == m.ID {
			schema = op.Id + op.ParamsSchemaJson
		}
	}
	base, err := os.ReadFile("../../../cli/commands.json")
	if err != nil {
		t.Fatal(err)
	}
	commands, err := r.CLIManifest(base)
	if err != nil {
		t.Fatal(err)
	}
	for label, body := range map[string]string{"card": r.RenderTS(), "docs": r.Reference(), "agent": schema, "cli": commands} {
		if !strings.Contains(body, m.ID) || !strings.Contains(body, m.Settings[0].ID) {
			t.Errorf("%s lost the new tool or setting", label)
		}
	}
	if c, ok := r.Get(m.ID); !ok || c.CLI.Verb != "test-fixture-lift" || c.CLI.Group != "ops" {
		t.Errorf("CLI cannot find the new tool: %+v", c.CLI)
	}
}

func TestPublishedControlsAcceptTheirDefaults(t *testing.T) {
	for _, m := range All() {
		for _, s := range m.Settings {
			if strings.HasSuffix(s.Wire, "List") || s.Type == "draw" {
				continue
			}
			var value any
			if err := json.Unmarshal(s.Default, &value); err != nil {
				t.Fatal(err)
			}
			if err := Default().ValidateSettings(m.ID, map[string]any{s.ID: value}); err != nil {
				t.Errorf("%s.%s rejected its default %s: %v", m.ID, s.ID, s.Default, err)
			}
		}
	}
}

func TestPresetCardSeparatesOptionalAdapter(t *testing.T) {
	for _, tool := range Default().Catalog().Tools {
		if tool.ID != "pose_generate" {
			continue
		}
		if tool.Runs != "text_to_image" || tool.Model == "" || len(tool.Adapters) != 1 || tool.Adapters[0] != "controlnet-openpose-sdxl" ||
			len(tool.OptionalAdapters["reference"]) != 1 || tool.OptionalAdapters["reference"][0] != "ip-adapter-plus-sdxl-vit-h" {
			t.Fatalf("pose readiness does not match its actual inputs: %+v", tool)
		}
		return
	}
	t.Fatal("missing pose card")
}

func TestBadSeedCannotRegisterATool(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		modify   func(*Manifest)
	}{
		{"fractional pixel default", "resize", func(m *Manifest) { m.Settings[0].Default = json.RawMessage("1.5") }},
		{"default beyond editor range", "face_swap", func(m *Manifest) {
			for i, s := range m.Settings {
				if s.ID == "seed" {
					m.Settings[i].Default = json.RawMessage("4294967296")
				}
			}
		}},
		{"integer choices cannot include text", "upscale", func(m *Manifest) { m.Settings[0].Options = append(m.Settings[0].Options, "oops") }},
		{"unlisted value", "upscale", func(m *Manifest) { m.Settings[0].Options = nil }},
		{"unknown setting type", "resize", func(m *Manifest) { m.Settings[0].Type = "freeform" }},
		{"missing input kind", "inpaint", func(m *Manifest) { m.IO.Inputs[0].Kind = "" }},
		{"missing output kind", "inpaint", func(m *Manifest) { m.IO.Output.Kind = "" }},
		{"missing model provider", "inpaint", func(m *Manifest) { m.Backends = nil }},
		{"empty flag", "inpaint", func(m *Manifest) { m.CLI.Flags = append(m.CLI.Flags, "") }},
		{"repeated flag", "inpaint", func(m *Manifest) { m.CLI.Flags = append(m.CLI.Flags, "other", "other") }},
		{"negative size", "book_art_cover", func(m *Manifest) { m.Preset.Width = -1 }},
		{"negative guidance", "book_art_cover", func(m *Manifest) { m.Preset.CfgScale = -1 }},
		{"bad prompt", "book_art_cover", func(m *Manifest) { m.Preset.Prompt = "no insertion point" }},
		{"recursive preset", "book_art_cover", func(m *Manifest) { m.Preset.Runs = m.ID }},
		{"unknown preset engine", "book_art_cover", func(m *Manifest) { m.Preset.Runs = "absent" }},
		{"nested preset", "book_art_cover", func(m *Manifest) { m.Preset.Runs = "book_art_cover_art" }},
		{"compute as AI", "book_art_cover", func(m *Manifest) { m.Preset.Runs = "adjust" }},
		{"unsupported next operation", "book_art_cover", func(m *Manifest) { m.Preset.PostSteps[0].Operation = "absent" }},
		{"bad next control", "book_art_cover", func(m *Manifest) { m.Preset.PostSteps[0].Params = json.RawMessage(`{"scale":3}`) }},
		{"invalid next payload", "book_art_cover", func(m *Manifest) { m.Preset.PostSteps[0].Params = json.RawMessage(`[]`) }},
		{"unbound adapter", "pose_generate", func(m *Manifest) { m.Preset.Adapters[0].Input = "absent" }},
		{"bad adapter", "pose_generate", func(m *Manifest) { m.Preset.Adapters[0].ID = "" }},
		{"negative adapter", "pose_generate", func(m *Manifest) { m.Preset.Adapters[0].Scale = -1 }},
		{"bad scale", "pose_generate", func(m *Manifest) { m.Preset.Adapters[0].ScaleParam = "absent" }},
		{"retired id", "adjust", func(m *Manifest) { m.ID = "age_estimate" }},
		{"missing name", "adjust", func(m *Manifest) { m.Name = "" }},
		{"unknown engine", "adjust", func(m *Manifest) { m.Engine = "unspecified" }},
		{"unknown family", "adjust", func(m *Manifest) { m.Family = "unspecified" }},
		{"external compute", "adjust", func(m *Manifest) { m.Requires.Network = true }},
		{"lost lower bound", "adjust", func(m *Manifest) { m.Settings[0].Min = nil }},
		{"unbound wire type", "adjust", func(m *Manifest) { m.Settings[0].Wire = "int128" }},
		{"duplicate control", "adjust", func(m *Manifest) { m.Settings = append(m.Settings, m.Settings[0]) }},
		{"missing decision", "adjust", func(m *Manifest) { m.Act = "" }},
		{"unrecognised context", "adjust", func(m *Manifest) { m.Ideas[0].When = "unspecified" }},
		{"out of range idea", "adjust", func(m *Manifest) { m.Ideas[0].Settings["brightness"] = float64(10000) }},
		{"unknown cloud route", "inpaint", func(m *Manifest) { m.Cloud = "unspecified" }},
		{"lost consent", "inpaint", func(m *Manifest) { m.ConsentWeight = "" }},
		{"invalid consent", "inpaint", func(m *Manifest) { m.ConsentWeight = "unspecified" }},
		{"unknown mechanism", "inpaint", func(m *Manifest) { m.Mechanism = "unspecified" }},
		{"lost command", "inpaint", func(m *Manifest) { m.CLI.Verb = "" }},
		{"malformed command", "inpaint", func(m *Manifest) { m.CLI.Verb = "Bad verb" }},
		{"duplicate port", "inpaint", func(m *Manifest) { m.IO.Inputs = append(m.IO.Inputs, m.IO.Inputs[0]) }},
		{"incomplete suggestion", "adjust", func(m *Manifest) { m.Suggestions = append(m.Suggestions, Suggestion{Class: "sky"}) }},
		{"incomplete technique", "inpaint", func(m *Manifest) { m.Techniques = append(m.Techniques, Technique{Provider: "unknown"}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seed seedDoc
			if err := json.Unmarshal(seedBytes, &seed); err != nil {
				t.Fatal(err)
			}
			for i, m := range seed.Manifests {
				if m.ID == tc.id {
					tc.modify(&seed.Manifests[i])
					break
				}
			}
			raw, err := json.Marshal(seed)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := load(raw); err == nil {
				t.Fatal("invalid tool was registered")
			}
		})
	}
}

func TestAISettingsPreserveExplicitAndCustomOptions(t *testing.T) {
	m, _ := Get("inpaint")
	data, err := m.AISettings(map[string]any{"prompt": "flowers", "negative": "clouds", "inpaint_crop_to_mask": false}, map[string]any{"seed": 0})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	params, ok := got["op_params"].(map[string]any)
	if !ok || params["inpaint_crop_to_mask"] != false || got["prompt"] != "flowers" || got["negative_prompt"] != "clouds" || got["seed"] != float64(0) {
		t.Fatalf("lost options: %s", data)
	}
	if _, ok := ParamsSchemaFor(m.ID); !ok {
		t.Error("missing operation schema")
	}
	if err := ValidateOpParams(m.ID, params); err != nil {
		t.Errorf("valid crop option: %v", err)
	}
	for _, tc := range []struct{ options, fields map[string]any }{
		{map[string]any{"unknown": 1}, nil},
		{map[string]any{"negative": "red"}, map[string]any{"negative_prompt": "blue"}},
		{params, map[string]any{"op_params": params}},
		{params, map[string]any{"op_params": "bad"}},
	} {
		if _, err := m.AISettings(tc.options, tc.fields); err == nil {
			t.Errorf("accepted ambiguous options %v and %v", tc.options, tc.fields)
		}
	}
	if err := ValidateOpParams(m.ID, map[string]any{"inpaint_crop_to_mask": "yes"}); err == nil {
		t.Error("accepted a string as a boolean")
	}
	if err := ValidateOpParams("adjust", params); err == nil {
		t.Error("accepted op_params without a schema")
	}
	if err := ValidateOpParams("adjust", nil); err != nil {
		t.Error(err)
	}
}

func TestAIUploadFlagsMatchNamedPorts(t *testing.T) {
	for _, m := range ByEngine(EngineAI) {
		for _, name := range []string{"mask", "reference", "prompt"} {
			declared := slices.ContainsFunc(m.IO.Inputs, func(p PortSpec) bool { return p.Name == name }) ||
				slices.ContainsFunc(m.Settings, func(s Setting) bool { return s.ID == name })
			if declared != slices.Contains(m.CLI.Flags, name) {
				t.Errorf("%s: --%s disagrees with the exposed inputs", m.ID, name)
			}
		}
	}
}

func TestNamedControlsDoNotHideTheTypedSeed(t *testing.T) {
	m, _ := Get("face_swap")
	data, err := m.AISettings(map[string]any{"seed": float64(0), "prompt": "paper mask", "occlusion": true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["seed"] != float64(0) || got["prompt"] != "paper mask" || got["op_params"].(map[string]any)["occlusion"] != true {
		t.Errorf("typed fields were hidden in op_params: %s", data)
	}
	for _, fields := range []map[string]any{{"seed": "4"}, {"op_params": map[string]any{"seed": 4}}} {
		if _, err := m.AISettings(map[string]any{"seed": 0}, fields); err == nil {
			t.Errorf("ambiguous seed %v", fields)
		}
	}
}

func TestAISettingsDoNotChangeTheSharedEnvelope(t *testing.T) {
	m, _ := Get("inpaint")
	nested := map[string]any{"inpaint_crop_to_mask": true}
	envelope := map[string]any{"op_params": nested}
	first, err := m.AISettings(map[string]any{"prompt": "leaves", "inpaint_context_pixels": 24.0}, envelope)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.AISettings(map[string]any{"prompt": "leaves", "inpaint_context_pixels": 24.0}, envelope)
	if err != nil || string(first) != string(second) || len(envelope) != 1 || len(nested) != 1 {
		t.Fatalf("reusing request envelope changed the result %s / %s (%v), input %v", first, second, err, envelope)
	}
}

func TestPublishedPoseLayoutAcceptsAutoOrDimensions(t *testing.T) {
	for _, grid := range []string{"", "3x2", "10X3", "3 by 2"} {
		params := map[string]any{"pose_grid": grid}
		for _, err := range []error{ValidateOpParams("pose_generate", params), Default().ValidateSettings("pose_generate", params)} {
			if (err != nil) != (grid == "3 by 2") {
				t.Errorf("grid %q: %v", grid, err)
			}
		}
	}
}

func TestCommandProjectionRejectsMissingAndAmbiguousGroups(t *testing.T) {
	for _, raw := range []string{
		`{"groups":[]}`,
		`{"groups":[{"name":"ops","commands":[]},{"name":"ops","commands":[]}]}`,
		`{"groups":[{"name":"ops","commands":{}}]}`,
		`{"groups":[{"name":123,"commands":[]}]}`,
	} {
		if _, err := Default().CLIManifest([]byte(raw)); err == nil {
			t.Errorf("accepted invalid command tree %s", raw)
		}
	}
}

func TestVideoCommandHasOnePositionalFileAndOneOptionalPath(t *testing.T) {
	m := Manifest{ID: "example", Engine: EngineVideo, CLI: &CLISpec{Verb: "extract"}, IO: IO{Inputs: []PortSpec{
		{Name: "clip", Kind: "video", Required: true}, {Name: "hint", Kind: "text"}, {Name: "image", Kind: "image"},
	}}}
	cmd, err := Default().command(m)
	if err != nil {
		t.Fatal(err)
	}
	paths := cmd["positionals"].([]flagArg)
	flags := cmd["flags"].([]flagArg)
	if len(paths) != 1 || paths[0].Name != "input" || !paths[0].Required || !paths[0].LocalOnly || len(flags) != 2 || flags[1].Name != "image" || flags[1].Required || !flags[1].LocalOnly {
		t.Fatalf("bad video paths: %v %v", paths, flags)
	}
	m.IO.Inputs = append(m.IO.Inputs, PortSpec{Name: "extra", Kind: "image"})
	if _, err := Default().command(m); err == nil {
		t.Fatal("accepted unreachable third video upload")
	}
}
