package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"video-studio/internal/store"
)

func syncProductionRegistries(t *testing.T, env *testEnv) {
	t.Helper()
	records := []map[string]any{
		{"id": "ui-launch-film", "name": "UI Launch Film", "category": "product-launch", "status": "active",
			"description": "Product-led launch film", "promise": "Show the product doing the thing",
			"design_aesthetics": []string{"surfaces-materials-finishes-felt", "botanical"},
			"technologies":      []string{"remotion", "hyperframes"}, "evidence_grade": "E1",
			"_path": "templates/video/formats/ui-launch-film.json"},
		{"id": "ugc-native-ad", "name": "UGC Native Ad", "category": "social-ads", "status": "active",
			"description": "Creator-native vertical ad", "promise": "One visible result",
			"design_aesthetics": []string{"botanical", "brutalist"},
			"technologies":      []string{"ffmpeg"}, "evidence_grade": "E1",
			"_path": "templates/video/formats/ugc-native-ad.json"},
	}
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/formats/sync", map[string]any{"records": records}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("format sync status=%d body=%s", resp.StatusCode, raw)
	}
	stages := []map[string]any{
		{"id": "brief", "order": 10, "name": "Brief", "description": "Brief", "gate": "brief gate",
			"required": []string{"production.objective", "production.audience", "production.offer", "production.success_metric"}, "outputs": []string{"brief"}},
		{"id": "format", "order": 20, "name": "Format", "description": "Format", "gate": "format gate",
			"required": []string{"style_card.format", "style_card.design_aesthetics"}, "outputs": []string{"style_card"}},
		{"id": "script", "order": 30, "name": "Script", "description": "Script", "gate": "script gate",
			"required": []string{"artifact.script", "artifact.package"}, "outputs": []string{"script"}},
	}
	hooks := []map[string]any{
		{"id": "investigator", "name": "Investigator", "mechanism": "unknown", "template": "This is one of...", "steps": []string{"frame"}, "use_for": []string{"explainer"}, "evidence": "test", "evidence_grade": "A", "source": "test"},
		{"id": "contrarian", "name": "Contrarian", "mechanism": "contrast", "template": "Stop doing X", "steps": []string{"claim"}, "use_for": []string{"explainer"}, "evidence": "test", "evidence_grade": "A", "source": "test"},
	}
	adFormats := []map[string]any{
		{"id": "demo", "name": "Demo", "family": "demo-teaching", "medium": []string{"video"}, "medium_stated": true,
			"funnel": "mid-bottom", "description": "Product doing its job", "use_when": "visible performance",
			"mechanics": []string{"proof-stack"}, "evidence": "8.1% hit rate", "evidence_grade": "primary",
			"hit_rate_pct": 8.1, "leaderboard_rank": 2, "spend_use": 1.0,
			"sample": map[string]any{"analysed": 20, "timed": 20, "median_length_s": 27.0, "spoken_hook_pct": 85, "no_cta_pct": 40},
			"source": "test"},
	}
	axes := []map[string]any{
		{"id": "hook", "name": "Hook", "values": []string{"problem-first", "result-first"}},
		{"id": "length", "name": "Length", "values": []string{"15s", "30s"}},
	}
	adapters := []map[string]any{
		{"id": "ffmpeg", "name": "FFmpeg", "kind": "renderer", "owner_type": "local", "owner": "vrooli",
			"description": "Deterministic mux and encode backend", "capabilities": []string{"mux", "encode"},
			"inputs": []string{"picture-master", "mix"}, "outputs": []string{"mp4", "wav"},
			"aspect_ratios": []string{"any"}, "deterministic_seed": true, "source_project_export": true,
			"render_receipts": true, "cost": "local", "status": "available", "notes": "test"},
	}
	capabilities := []map[string]any{
		{"id": "capture", "skill": "video-capture", "name": "Product Capture and Recording",
			"concern": "capture the recordings and real product proof", "description": "Real capture routes",
			"purpose": "Authentic pixels", "selection": map[string]any{"mode": "all"},
			"routes": []any{map[string]any{"id": "browser-automation-studio", "owner": "browser-automation-studio",
				"when": "browser workflow capture", "strengths": []string{"real browser"}, "limits": []string{"recording settings"}}}},
	}
	styleDimensions := []map[string]any{}
	for _, kind := range []string{"story_device", "palette_system", "type_treatment", "motion_language", "sound_palette"} {
		for i := 1; i <= 4; i++ {
			styleDimensions = append(styleDimensions, map[string]any{
				"kind": kind, "id": kind + "-" + string(rune('a'+i-1)), "name": kind + " option " + string(rune('A'+i-1)),
				"guidance": "guidance " + kind, "mechanism": "mechanism", "suits": []string{"product-launch", "social-ads"},
				"payload": map[string]any{
					"id": kind + "-" + string(rune('a'+i-1)), "name": kind + " option " + string(rune('A'+i-1)),
					"guidance": "guidance " + kind, "suits": []string{"product-launch", "social-ads"},
				},
			})
		}
	}
	for i := 1; i <= 3; i++ {
		styleDimensions = append(styleDimensions, map[string]any{
			"kind": "text_kit", "id": "kit-" + string(rune('a'+i-1)), "name": "kit " + string(rune('A'+i-1)),
			"description": "kit description", "payload": map[string]any{
				"id": "kit-" + string(rune('a'+i-1)), "description": "kit description",
				"caption_family": "word-rise-fade", "hook_lockup_family": "stacked-lockup",
			},
		})
	}
	resp, raw := env.req(t, http.MethodPost, "/api/v1/registries/sync", map[string]any{
		"stages": stages, "hooks": hooks, "ad_formats": adFormats, "variant_axes": axes, "adapters": adapters,
		"capabilities": capabilities, "style_dimensions": styleDimensions,
		"caption_kits": []map[string]any{
			{"id": "clean-explainer", "name": "Clean Explainer Captions", "kind": "caption",
				"caption_family": "word-rise-fade", "hook_lockup_family": "stacked-lockup",
				"overlay_roles": []string{"title-reveal-slot", "callout-pointer"}, "reveals": []string{"reveal-per-letter-rise"}},
			{"id": "fast-social", "name": "Fast Social Captions", "kind": "caption",
				"caption_family": "fast-chunk-pop", "hook_lockup_family": "pop-word-caps"},
		},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("registry sync status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestCapabilitiesSyncListShowAndPipelineSnapshot(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)
	resp, raw := env.req(t, http.MethodGet, "/api/v1/capabilities", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"capture"`) || !strings.Contains(string(raw), `"video-capture"`) {
		t.Fatalf("capabilities list status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/capabilities/capture", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"browser-automation-studio"`) {
		t.Fatalf("capability detail status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/pipeline", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"capabilities"`) {
		t.Fatalf("pipeline snapshot status=%d body=%s", resp.StatusCode, raw)
	}
	resp, _ = env.req(t, http.MethodGet, "/api/v1/capabilities/missing", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing capability status=%d", resp.StatusCode)
	}
}

func TestProductionPipelineStyleCardDiversityAndGates(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)

	create := func(title string, seed int64) store.Production {
		t.Helper()
		resp, raw := env.req(t, http.MethodPost, "/api/v1/productions", map[string]any{
			"title": title, "campaign": "aquila-launch", "category": "product-launch", "lane": "launch-films",
			"objective": "Launch Aquila to operators", "audience": "local builders",
			"offer": "self-hosted automation", "success_metric": "50 qualified demos", "seed": seed,
		}, nil)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create production status=%d body=%s", resp.StatusCode, raw)
		}
		return decode[store.Production](t, raw)
	}
	first := create("Aquila Launch A", 7)
	if first.Stage != "brief" || len(first.Stages) != 3 {
		t.Fatalf("unexpected first production: %+v", first)
	}
	card := first.StyleCard
	if card["format"] != "ui-launch-film" || mapString(card, "primary_aesthetic") == "" || mapString(card, "hook_archetype") == "" {
		t.Fatalf("style card incomplete: %+v", card)
	}
	if card["diversity"] == nil {
		t.Fatalf("campaign diversity metadata missing: %+v", card)
	}
	sig1 := styleSignature(card)

	second := create("Aquila Launch B", 7)
	sig2 := styleSignature(second.StyleCard)
	if sig1 == sig2 {
		t.Fatalf("same campaign and seed produced identical style signature %s; diversity guard failed", sig1)
	}

	// Brief gate: all required fields exist, so it passes and advances to format.
	resp, raw := env.req(t, http.MethodPost, "/api/v1/productions/"+first.ID+"/stages/brief", map[string]any{"artifact": map[string]any{"note": "approved"}}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("brief stage status=%d body=%s", resp.StatusCode, raw)
	}
	stageResp := decode[struct {
		Production store.Production      `json:"production"`
		Stage      store.ProductionStage `json:"stage"`
		Gate       map[string]any        `json:"gate"`
	}](t, raw)
	if stageResp.Stage.Status != "passed" || stageResp.Production.Stage != "format" {
		t.Fatalf("brief did not advance: %+v", stageResp)
	}

	// Format gate passes from the style card and advances to script.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+first.ID+"/stages/format", map[string]any{}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("format stage status=%d body=%s", resp.StatusCode, raw)
	}
	formatResp := decode[struct {
		Production store.Production `json:"production"`
	}](t, raw)
	if formatResp.Production.Stage != "script" {
		t.Fatalf("expected script stage, got %s", formatResp.Production.Stage)
	}

	// Script gate blocks without the script/package artifacts and rejects an explicit pass.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+first.ID+"/stages/script", map[string]any{"artifact": map[string]any{"draft": true}}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("script blocked status=%d body=%s", resp.StatusCode, raw)
	}
	blocked := decode[struct {
		Stage store.ProductionStage `json:"stage"`
		Gate  map[string]any        `json:"gate"`
	}](t, raw)
	if blocked.Stage.Status != "blocked" || blocked.Gate["ok"] == true {
		t.Fatalf("expected blocked script stage: %+v", blocked)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+first.ID+"/stages/script", map[string]any{
		"status": "passed", "artifact": map[string]any{"script": map[string]any{"hook": map[string]any{"line": "A chicken builds a road"}}, "package": map[string]any{"titles": []string{"One"}}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("script pass status=%d body=%s", resp.StatusCode, raw)
	}
	// Explicit passed without complete artifact is rejected with gate detail.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+second.ID+"/stages/script", map[string]any{
		"status": "passed", "artifact": map[string]any{},
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 gate_blocked, got %d %s", resp.StatusCode, raw)
	}
	if !strings.Contains(string(raw), "gate_blocked") {
		t.Fatalf("gate response missing code: %s", raw)
	}

	// List and filter productions.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/productions?campaign=aquila-launch&stage=script", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list productions status=%d body=%s", resp.StatusCode, raw)
	}
	list := decode[struct {
		Items []store.Production `json:"items"`
		Total int                `json:"total"`
	}](t, raw)
	found := false
	for _, p := range list.Items {
		if p.ID == first.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("created production missing from filtered list: %+v", list)
	}

	// Re-pick format explicitly.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+first.ID+"/format/pick", map[string]any{
		"seed": 99, "format_key": "ui-launch-film", "pins": map[string]any{"aesthetic": "botanical"},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pick format status=%d body=%s", resp.StatusCode, raw)
	}
	repicked := decode[store.Production](t, raw)
	if repicked.StyleCard["primary_aesthetic"] != "botanical" || repicked.StyleCard["format"] != "ui-launch-film" {
		t.Fatalf("repick did not honor pins: %+v", repicked.StyleCard)
	}
}

func TestProductionVariantsRegistriesAndKitProof(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)

	resp, raw := env.req(t, http.MethodGet, "/api/v1/pipeline", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pipeline status=%d body=%s", resp.StatusCode, raw)
	}
	pipeline := decode[struct {
		Stages    []store.StageDef       `json:"stages"`
		Hooks     []store.HookRecord     `json:"hooks"`
		AdFormats []store.AdFormatRecord `json:"ad_formats"`
		Axes      []store.VariantAxis    `json:"variant_axes"`
	}](t, raw)
	if len(pipeline.Stages) != 3 || len(pipeline.Hooks) != 2 || len(pipeline.AdFormats) != 1 || len(pipeline.Axes) != 2 {
		t.Fatalf("unexpected pipeline snapshot: %+v", pipeline)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/ad-formats?family=demo-teaching", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"demo"`) {
		t.Fatalf("ad formats filter status=%d body=%s", resp.StatusCode, raw)
	}
	for _, qs := range []string{"medium=video", "funnel=mid-bottom", "evidence_grade=primary", "q=performance"} {
		resp, raw = env.req(t, http.MethodGet, "/api/v1/ad-formats?"+qs, nil, nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"demo"`) {
			t.Fatalf("ad formats filter %s status=%d body=%s", qs, resp.StatusCode, raw)
		}
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/ad-formats?medium=static", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"total":0`) {
		t.Fatalf("ad formats medium exclusion status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/ad-formats/demo", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"hit_rate_pct":8.1`) || !strings.Contains(string(raw), `"leaderboard_rank":2`) {
		t.Fatalf("ad format detail status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/adapters?kind=renderer", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ffmpeg"`) || !strings.Contains(string(raw), `"deterministic_seed":true`) {
		t.Fatalf("adapters filter status=%d body=%s", resp.StatusCode, raw)
	}

	// Production with an ad format.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions", map[string]any{
		"title": "UGC Result Ad", "campaign": "ads-q1", "category": "social-ads", "lane": "ads",
		"ad_format": "demo", "format_key": "ugc-native-ad", "objective": "20 signups", "audience": "founders",
		"offer": "14-day trial", "success_metric": "20 signups", "seed": 3,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create ad production status=%d body=%s", resp.StatusCode, raw)
	}
	production := decode[store.Production](t, raw)
	if production.AdFormat != "demo" || production.HookArchetype == "" {
		t.Fatalf("production missing ad/hook: %+v", production)
	}

	// Variants validate axis/value and can be updated with outcomes.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/variants", map[string]any{
		"axis": "hook", "value": "problem-first", "notes": "first test", "status": "planned",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create variant status=%d body=%s", resp.StatusCode, raw)
	}
	variant := decode[store.ProductionVariant](t, raw)
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/variants", map[string]any{
		"axis": "hook", "value": "not-allowed",
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid variant expected 422, got %d %s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/variants/"+variant.ID, map[string]any{
		"status": "published", "outcome": map[string]any{"hook_rate": 0.31, "measured_at": "2026-12-15"},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update variant status=%d body=%s", resp.StatusCode, raw)
	}
	updatedVariant := decode[store.ProductionVariant](t, raw)
	if updatedVariant.Status != "published" || updatedVariant.Outcome["hook_rate"] == nil {
		t.Fatalf("unexpected variant update: %+v", updatedVariant)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/productions/"+production.ID+"/variants", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), variant.ID) {
		t.Fatalf("variant list status=%d body=%s", resp.StatusCode, raw)
	}

	// Generate the remaining planned values for an axis without duplicating existing ones.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/variants/generate", map[string]any{"axes": []string{"hook"}}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("generate variants status=%d body=%s", resp.StatusCode, raw)
	}
	generated := decode[struct {
		Created []store.ProductionVariant `json:"created"`
		Skipped []map[string]any          `json:"skipped"`
	}](t, raw)
	if len(generated.Created) != 1 || generated.Created[0].Value != "result-first" || len(generated.Skipped) != 1 {
		t.Fatalf("unexpected generated variants: %+v", generated)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/variants/generate", map[string]any{"axes": []string{"hook"}}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second generate status=%d body=%s", resp.StatusCode, raw)
	}
	again := decode[struct {
		Created []store.ProductionVariant `json:"created"`
		Skipped []map[string]any          `json:"skipped"`
	}](t, raw)
	if len(again.Created) != 0 || len(again.Skipped) != 2 {
		t.Fatalf("expected idempotent generate: %+v", again)
	}

	// Kit pages exist for every format and start pending without a proof film.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/kits", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "ui-launch-film") {
		t.Fatalf("kits list status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/kits/ugc-native-ad", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("kit status=%d body=%s", resp.StatusCode, raw)
	}
	kit := decode[struct {
		Proof map[string]any `json:"proof"`
	}](t, raw)
	if kit.Proof["status"] != "pending" {
		t.Fatalf("expected pending proof: %+v", kit.Proof)
	}
	resp, raw = env.req(t, http.MethodGet, "/kits/ugc-native-ad", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "Vrooli Video Kit") || !strings.Contains(string(raw), "pending") {
		t.Fatalf("kit HTML status=%d body=%s", resp.StatusCode, raw)
	}

	// Add a work, version and 10/10 review tied to the format; the kit becomes proven.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"title": "Proven UGC Ad", "category": "marketing", "lane": "ads", "format_key": "ugc-native-ad",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create proof work status=%d body=%s", resp.StatusCode, raw)
	}
	work := decode[store.Work](t, raw)
	versionID := work.ID + "-v1"
	resp, raw = env.req(t, http.MethodPost, "/api/v1/works/"+work.ID+"/versions", map[string]any{
		"id": versionID, "version_label": "v1", "role": "master", "status": "review",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create proof version status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/versions/"+versionID+"/reviews", map[string]any{
		"rating": 10, "decision": "publish_as_is", "feedback": "ship it",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create proof review status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/kits/ugc-native-ad", nil, nil)
	kit = decode[struct {
		Proof map[string]any `json:"proof"`
	}](t, raw)
	if kit.Proof["status"] != "proven" {
		t.Fatalf("expected proven proof: %+v", kit.Proof)
	}
	// URL-escaped key path check via direct API route.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/kits/"+url.PathEscape("ugc-native-ad"), nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "ugc-native-ad") {
		t.Fatalf("escaped kit status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestProductionDirectionsAreMateriallyDistinctAndSelectable(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)

	resp, raw := env.req(t, http.MethodPost, "/api/v1/productions", map[string]any{
		"title": "Aquila Flagship", "campaign": "aquila-launch", "category": "product-launch",
		"format_key": "ui-launch-film", "lane": "launch-films", "seed": 17,
		"objective": "Explain the workspace loop", "audience": "local builders",
		"offer": "self-hosted automation", "success_metric": "operator 10/10 publishable",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create production status=%d body=%s", resp.StatusCode, raw)
	}
	production := decode[store.Production](t, raw)

	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/directions", map[string]any{
		"count": 3, "seed": 17,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("directions status=%d body=%s", resp.StatusCode, raw)
	}
	generated := decode[struct {
		Production store.Production `json:"production"`
		Directions []map[string]any `json:"directions"`
		Warnings   []string         `json:"warnings"`
	}](t, raw)
	if len(generated.Directions) != 3 {
		t.Fatalf("expected 3 directions, got %d: %s", len(generated.Directions), raw)
	}
	seen := map[string]bool{}
	roles := map[string]bool{}
	for _, direction := range generated.Directions {
		key := mapString(direction, "style_key")
		if key == "" || seen[key] {
			t.Fatalf("direction style keys must be unique and present: %+v", generated.Directions)
		}
		seen[key] = true
		roles[mapString(direction, "direction_role")] = true
		for _, field := range []string{"story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette"} {
			if _, ok := direction[field].(map[string]any); !ok {
				t.Fatalf("direction %v missing %s: %+v", direction["direction_index"], field, direction)
			}
		}
		if mapString(direction, "direction_name") == "" {
			t.Fatalf("direction has no display name: %+v", direction)
		}
	}
	if !roles["anchor"] || !roles["contrast"] || !roles["bold"] {
		t.Fatalf("expected anchor/contrast/bold roles, got %+v", roles)
	}
	if len(generated.Production.Plan["directions"].([]any)) != 3 {
		t.Fatalf("directions were not persisted on the production: %+v", generated.Production.Plan)
	}

	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/directions/select", map[string]any{"index": 2}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("select direction status=%d body=%s", resp.StatusCode, raw)
	}
	selected := decode[struct {
		Production store.Production `json:"production"`
	}](t, raw)
	if selected.Production.StyleCard["direction_index"].(float64) != 2 || selected.Production.Plan["selected_direction"].(float64) != 2 {
		t.Fatalf("selected direction not applied: %+v", selected.Production.StyleCard)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/directions/select", map[string]any{"index": 9}, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("out-of-range select expected 404, got %d %s", resp.StatusCode, raw)
	}
}

func syncReviewStage(t *testing.T, env *testEnv) {
	t.Helper()
	review := map[string]any{
		"id": "review", "order": 80, "name": "Review", "description": "Exact-version review",
		"required": []string{"artifact.review.version_id", "artifact.review.operator_rating", "artifact.review.decision"},
		"checks": []map[string]any{{
			"type": "review_record", "version_path": "artifact.review.version_id",
			"rating_path": "artifact.review.operator_rating", "decision_path": "artifact.review.decision",
			"min_rating": 9.5, "allowed_decisions": []string{"publish_as_is", "publishable"},
			"flagship_min_rating": 10, "flagship_decisions": []string{"publish_as_is"},
		}},
		"gate": "Only exact-version operator approval counts; flagship requires 10/10 and publish_as_is.",
	}
	resp, raw := env.req(t, http.MethodPost, "/api/v1/registries/sync", map[string]any{"stages": []any{review}}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("review stage sync status=%d body=%s", resp.StatusCode, raw)
	}
}

func createReviewedVersion(t *testing.T, env *testEnv, workID, versionID string, rating float64, decision string) {
	t.Helper()
	if versionID == "" {
		versionID = workID + "-v1"
	}
	resp, raw := env.req(t, http.MethodPost, "/api/v1/works/"+workID+"/versions", map[string]any{
		"id": versionID, "version_label": versionID, "role": "master", "status": "review",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create version status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/versions/"+versionID+"/reviews", map[string]any{
		"rating": rating, "decision": decision, "feedback": "exact-version review",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create review status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestReviewGateRequiresMatchingExactVersionAndFlagshipTen(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)
	syncReviewStage(t, env)

	resp, raw := env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"title": "Review Gate Film", "format_key": "ui-launch-film", "category": "product-launch",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create work status=%d body=%s", resp.StatusCode, raw)
	}
	work := decode[store.Work](t, raw)
	createReviewedVersion(t, env, work.ID, work.ID+"-good", 9.5, "publish_as_is")
	createReviewedVersion(t, env, work.ID, work.ID+"-weak", 8, "revise")
	createReviewedVersion(t, env, work.ID, work.ID+"-nine", 9.8, "publish_as_is")
	createReviewedVersion(t, env, work.ID, work.ID+"-ten", 10, "publish_as_is")

	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions", map[string]any{
		"id": work.ID, "title": "Review Gate Production", "campaign": "review-gate", "format_key": "ui-launch-film", "seed": 3,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create production status=%d body=%s", resp.StatusCode, raw)
	}
	production := decode[store.Production](t, raw)

	stageURL := "/api/v1/productions/" + production.ID + "/stages/review"
	resp, raw = env.req(t, http.MethodPost, stageURL, map[string]any{"status": "passed", "artifact": map[string]any{"review": map[string]any{
		"version_id": work.ID + "-weak", "operator_rating": 8, "decision": "revise",
	}}}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "below required") {
		t.Fatalf("weak review expected blocked gate, got %d %s", resp.StatusCode, raw)
	}

	resp, raw = env.req(t, http.MethodPost, stageURL, map[string]any{"artifact": map[string]any{"review": map[string]any{
		"version_id": work.ID + "-good", "operator_rating": 9.5, "decision": "publish_as_is",
	}}}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("matching review status=%d body=%s", resp.StatusCode, raw)
	}

	// An artifact can claim a rating, but the referenced version must carry a matching review.
	resp, raw = env.req(t, http.MethodPost, stageURL, map[string]any{"status": "passed", "artifact": map[string]any{"review": map[string]any{
		"version_id": work.ID + "-weak", "operator_rating": 9.9, "decision": "publish_as_is",
	}}}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "no matching exact-version review") {
		t.Fatalf("mismatched review expected blocked gate, got %d %s", resp.StatusCode, raw)
	}

	resp, raw = env.req(t, http.MethodPatch, "/api/v1/productions/"+production.ID, map[string]any{
		"plan": map[string]any{"flagship": true},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set flagship status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, stageURL, map[string]any{"status": "passed", "artifact": map[string]any{"review": map[string]any{
		"version_id": work.ID + "-nine", "operator_rating": 9.8, "decision": "publish_as_is",
	}}}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "below required 10.00") {
		t.Fatalf("flagship nine expected blocked gate, got %d %s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, stageURL, map[string]any{"artifact": map[string]any{"review": map[string]any{
		"version_id": work.ID + "-ten", "operator_rating": 10, "decision": "publish_as_is",
	}}}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("flagship ten status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestOutcomeLedgerAndDerivedFormatProof(t *testing.T) {
	env := newTestEnv(t)
	syncProductionRegistries(t, env)

	resp, raw := env.req(t, http.MethodPost, "/api/v1/productions", map[string]any{
		"title": "Measured UGC Test", "campaign": "outcome-q1", "format_key": "ugc-native-ad", "seed": 5,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create production status=%d body=%s", resp.StatusCode, raw)
	}
	production := decode[store.Production](t, raw)
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/variants", map[string]any{
		"axis": "hook", "value": "problem-first", "status": "planned",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create variant status=%d body=%s", resp.StatusCode, raw)
	}
	variant := decode[store.ProductionVariant](t, raw)
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/variants/"+variant.ID, map[string]any{
		"status": "published", "outcome": map[string]any{"hook_rate": 0.31, "measured_at": "2026-12-15"},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update variant status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/outcomes?format=ugc-native-ad", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("outcomes status=%d body=%s", resp.StatusCode, raw)
	}
	outcomes := decode[struct {
		Items []store.OutcomeRecord `json:"items"`
		Total int                   `json:"total"`
	}](t, raw)
	if outcomes.Total != 1 || outcomes.Items[0].Outcome["hook_rate"] != 0.31 {
		t.Fatalf("unexpected outcome ledger: %+v", outcomes)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/kits/ugc-native-ad", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"outcome_count":1`) {
		t.Fatalf("kit missing outcome count: %d %s", resp.StatusCode, raw)
	}

	resp, raw = env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"title": "Proof Film", "format_key": "ugc-native-ad",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create proof work status=%d body=%s", resp.StatusCode, raw)
	}
	work := decode[store.Work](t, raw)
	createReviewedVersion(t, env, work.ID, work.ID+"-v1", 9.5, "publish_as_is")
	resp, raw = env.req(t, http.MethodGet, "/api/v1/formats", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("formats status=%d", resp.StatusCode)
	}
	formats := decode[struct {
		Items []store.FormatRecord `json:"items"`
	}](t, raw)
	found := false
	for _, format := range formats.Items {
		if format.Key == "ugc-native-ad" && format.ProofStatus == "proven" && format.ProofCount == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("derived proof status missing: %+v", formats.Items)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/formats/pick?category=social-ads&proof=proven&seed=1", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proven-only pick status=%d body=%s", resp.StatusCode, raw)
	}
}
