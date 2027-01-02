package server

import (
	"net/http"
	"strings"
	"testing"

	"video-studio/internal/store"
)

func syncQualityRegistries(t *testing.T, env *testEnv) {
	t.Helper()
	syncProductionRegistries(t, env)
	stages := []map[string]any{
		{"id": "review", "order": 40, "name": "Review", "description": "Exact-version review", "gate": "review gate",
			"required": []string{}, "checks": []map[string]any{}, "outputs": []string{"review"}},
	}
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/registries/sync", map[string]any{"stages": stages}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("review stage sync status=%d body=%s", resp.StatusCode, raw)
	}
}

func createQualityProduction(t *testing.T, env *testEnv, payload map[string]any) store.Production {
	t.Helper()
	body := map[string]any{
		"title": "Quality Test Film", "campaign": "quality-campaign", "category": "product-launch",
		"lane": "launch-films", "format_key": "ui-launch-film", "objective": "Prove the loop",
		"audience": "operators", "offer": "self-hosted automation", "success_metric": "operator 10/10",
		"seed": 7,
	}
	for key, value := range payload {
		body[key] = value
	}
	resp, raw := env.req(t, http.MethodPost, "/api/v1/productions", body, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create production status=%d body=%s", resp.StatusCode, raw)
	}
	return decode[store.Production](t, raw)
}

func createQualityVersion(t *testing.T, env *testEnv, workID, versionID, status string, duration float64, sha string) store.Version {
	t.Helper()
	resp, raw := env.req(t, http.MethodPost, "/api/v1/works", map[string]any{
		"id": workID, "title": "Film " + workID, "format_key": "ui-launch-film", "category": "product",
		"lane": "launch-films", "campaign": "quality-campaign", "status": "active",
	}, nil)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("create work status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/works/"+workID+"/versions", map[string]any{
		"id": versionID, "version_label": "v1", "role": "master", "status": status,
		"duration_seconds": duration, "width": 1920, "height": 1080, "fps": 30,
		"video_codec": "h264", "audio_codec": "aac", "has_audio": true, "size_bytes": 1024,
		"sha256": sha,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create version status=%d body=%s", resp.StatusCode, raw)
	}
	return decode[store.Version](t, raw)
}

func passingFloorReport() map[string]any {
	return map[string]any{
		"schema":  "vrooli.video.floor-report/v1",
		"summary": map[string]any{"pass": 2, "fail": 0, "warn": 0, "na": 0, "total": 2},
		"results": []any{
			map[string]any{"rule_id": "audio-loudness", "severity": "error", "verdict": "pass"},
			map[string]any{"rule_id": "caption-reading-speed", "severity": "error", "verdict": "pass"},
		},
	}
}

func syncQualitySnapshots(t *testing.T, env *testEnv, scope string) map[string]any {
	t.Helper()
	body := map[string]any{}
	if scope != "" {
		body["scope"] = scope
	}
	resp, raw := env.req(t, http.MethodPost, "/api/v1/quality/sync", body, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("snapshot sync status=%d body=%s", resp.StatusCode, raw)
	}
	return decode[map[string]any](t, raw)
}

func TestQualityConfigExposesVocabularyAndPostures(t *testing.T) {
	env := newTestEnv(t)
	resp, raw := env.req(t, http.MethodGet, "/api/v1/quality/config", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("quality config status=%d body=%s", resp.StatusCode, raw)
	}
	config := decode[map[string]any](t, raw)
	if config["default_posture"] != "adaptive" {
		t.Fatalf("expected adaptive default posture, got %v", config["default_posture"])
	}
	for _, key := range []string{"facets", "finding_kinds", "severities", "decisions", "statuses", "flag_statuses", "postures", "invariants", "trust_states", "propagation", "auto_flag"} {
		if config[key] == nil {
			t.Fatalf("quality config missing %s: %s", key, raw)
		}
	}
	postures := config["postures"].(map[string]any)
	for _, name := range []string{"strict", "adaptive", "open", "unrecorded"} {
		posture, ok := postures[name].(map[string]any)
		if !ok || !strings.Contains(strings.ToLower(mapString(posture, "directive")), "destination") && mapString(posture, "directive") == "" {
			t.Fatalf("posture %s missing directive: %v", name, postures[name])
		}
		if mapString(posture, "prompt_template") == "" {
			t.Fatalf("posture %s missing prompt_template", name)
		}
	}
	if len(config["invariants"].([]any)) == 0 {
		t.Fatal("expected hard invariants in quality config")
	}
}

func TestQualitySnapshotsCaptureSupplyChainAndSetVsSeeded(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	production := createQualityProduction(t, env, map[string]any{
		"id": "supply-film", "campaign": "supply-campaign", "posture": "open",
		"pins": map[string]any{"aesthetic": "botanical", "hook_archetype": "contrarian"},
		"guidance": map[string]any{
			"ambition":   "Make the sharpest launch film in this format",
			"deviations": []any{map[string]any{"note": "used a custom paper ground", "owner": "operator", "why": "stronger contrast"}},
		},
	})
	if production.Posture != "open" || production.Guidance["recorded"] != true || production.Guidance["ambition"] != "Make the sharpest launch film in this format" {
		t.Fatalf("production guidance not stored: %+v", production)
	}
	version := createQualityVersion(t, env, production.ID, "supply-film-v1", "draft", 30, "apply-sha-1")
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/stages/script", map[string]any{
		"artifact": map[string]any{
			"script":      map[string]any{"beats": []any{map[string]any{"text": "Watch the loop close."}}},
			"package":     map[string]any{"titles": []string{"One", "Two", "Three"}},
			"lint_report": map[string]any{"floor_report": passingFloorReport()},
		},
	}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("record script stage status=%d body=%s", resp.StatusCode, raw)
	}
	result := syncQualitySnapshots(t, env, "project")
	if result["count"].(float64) < 1 {
		t.Fatalf("expected at least one snapshot: %+v", result)
	}
	resp, raw := env.req(t, http.MethodGet, "/api/v1/quality/snapshots/"+version.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get snapshot status=%d body=%s", resp.StatusCode, raw)
	}
	snapshot := decode[map[string]any](t, raw)
	if len(mapString(snapshot, "snapshot_id")) != 64 {
		t.Fatalf("expected 64-char snapshot id, got %v", snapshot["snapshot_id"])
	}
	recipe := snapshot["recipe"].(map[string]any)
	guidance := recipe["guidance"].(map[string]any)
	if guidance["posture"] != "open" || guidance["recorded"] != true {
		t.Fatalf("snapshot guidance missing posture/recorded: %+v", guidance)
	}
	if mapString(guidance, "directive") == "" {
		t.Fatalf("open posture directive missing from snapshot: %+v", guidance)
	}
	deviations, _ := guidance["deviations"].([]any)
	if len(deviations) != 1 || !strings.Contains(mapString(deviations[0].(map[string]any), "note"), "paper") {
		t.Fatalf("snapshot lost deviation: %+v", guidance)
	}
	skills := guidance["skills"].([]any)
	skillIDs := map[string]bool{}
	for _, rawSkill := range skills {
		skillIDs[mapString(rawSkill.(map[string]any), "id")] = true
	}
	for _, expected := range []string{"video-production", "video-capture", "video-format-ui-launch-film"} {
		if !skillIDs[expected] {
			t.Fatalf("snapshot guidance missing default skill %s: %+v", expected, skillIDs)
		}
	}
	setVsSeeded := recipe["set_vs_seeded"].(map[string]any)
	sources := setVsSeeded["sources"].(map[string]any)
	if sources["seed"] != "set" || sources["pin:aesthetic"] != "set" {
		t.Fatalf("set vs seeded did not record pins/seed: %+v", sources)
	}
	if sources["primary_aesthetic"] != "seeded" || sources["story_device"] != "seeded" {
		t.Fatalf("set vs seeded mislabelled seeded fields: %+v", sources)
	}
	features := snapshot["features"].(map[string]any)
	if features["format_key"] != "ui-launch-film" || features["aesthetic"] != "botanical" || features["hook_archetype"] != "contrarian" {
		t.Fatalf("features missing style card axes: %+v", features)
	}
	if features["posture"] != "open" {
		t.Fatalf("features posture = %v", features["posture"])
	}
	evidence := snapshot["evidence"].(map[string]any)
	audit := evidence["audit"].(map[string]any)
	if audit["passed"] != true || audit["report_count"].(float64) != 1 {
		t.Fatalf("snapshot audit evidence wrong: %+v", audit)
	}
	reports := evidence["floor_reports"].([]any)
	if len(reports) != 1 || reports[0].(map[string]any)["passed"] != true {
		t.Fatalf("floor reports wrong: %+v", reports)
	}
	execution := snapshot["execution"].(map[string]any)
	if execution["version_created_at"] == nil || execution["production_created_at"] == nil {
		t.Fatalf("snapshot missing creation dates: %+v", execution)
	}
	unknowns := snapshot["unknowns"].([]any)
	foundReviewUnknown := false
	for _, item := range unknowns {
		if strings.Contains(item.(string), "reviews:") {
			foundReviewUnknown = true
		}
		if strings.Contains(item.(string), "production: no linked") || strings.Contains(item.(string), "guidance: posture") {
			t.Fatalf("linked snapshot should not report missing production/guidance: %v", unknowns)
		}
	}
	if !foundReviewUnknown {
		t.Fatalf("expected honest unrated review unknown: %+v", unknowns)
	}
	// Re-syncing with unchanged data does not claim a content change.
	again := syncQualitySnapshots(t, env, "project")
	if again["changed"].(float64) != 0 {
		t.Fatalf("snapshot sync was not idempotent: %+v", again)
	}
}

func TestQualitySnapshotHistoricalUnlinkedIsHonest(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	createQualityVersion(t, env, "historical-work", "historical-work-v1", "deliverable", 12, "historical-sha")
	resp, raw := env.req(t, http.MethodGet, "/api/v1/quality/snapshots/historical-work-v1", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("historical snapshot status=%d body=%s", resp.StatusCode, raw)
	}
	snapshot := decode[map[string]any](t, raw)
	if snapshot["production"] != nil {
		t.Fatalf("expected nil production for unlinked version, got %v", snapshot["production"])
	}
	recipe := snapshot["recipe"].(map[string]any)
	guidance := recipe["guidance"].(map[string]any)
	if guidance["posture"] != "unrecorded" || guidance["recorded"] != false {
		t.Fatalf("historical guidance should be unrecorded: %+v", guidance)
	}
	if recipe["format"] == nil || mapString(recipe["format"].(map[string]any), "key") != "ui-launch-film" {
		t.Fatalf("historical snapshot should still capture work format: %+v", recipe["format"])
	}
	unknownStrings := []string{}
	for _, item := range snapshot["unknowns"].([]any) {
		unknownStrings = append(unknownStrings, item.(string))
	}
	joined := strings.Join(unknownStrings, " | ")
	for _, needle := range []string{"production: no linked production", "guidance:", "reviews:"} {
		if !strings.Contains(joined, needle) {
			t.Fatalf("historical snapshot missing honest unknown %q: %s", needle, joined)
		}
	}
}

func TestProductionGuidancePostureValidation(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	adaptive := createQualityProduction(t, env, map[string]any{"title": "Adaptive Default"})
	if adaptive.Posture != "adaptive" || adaptive.Guidance["recorded"] != true {
		t.Fatalf("default posture should be recorded adaptive: %+v", adaptive)
	}
	strict := createQualityProduction(t, env, map[string]any{"title": "Strict Film", "posture": "strict"})
	if strict.Posture != "strict" {
		t.Fatalf("strict posture not stored: %+v", strict)
	}
	resp, raw := env.req(t, http.MethodPost, "/api/v1/productions", map[string]any{
		"title": "Bad Posture", "format_key": "ui-launch-film", "posture": "yolo",
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "posture must be one of") {
		t.Fatalf("invalid posture expected 422, got %d %s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions", map[string]any{
		"title": "Unrecorded Posture", "format_key": "ui-launch-film", "posture": "unrecorded",
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unrecorded posture expected 422, got %d %s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/productions/"+adaptive.ID, map[string]any{
		"posture": "open", "guidance": map[string]any{"ambition": "Surpass the best launch film online"},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update posture status=%d body=%s", resp.StatusCode, raw)
	}
	updated := decode[store.Production](t, raw)
	if updated.Posture != "open" || updated.Guidance["posture"] != "open" || updated.Guidance["ambition"] != "Surpass the best launch film online" {
		t.Fatalf("update posture not applied: %+v", updated)
	}
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/productions/"+adaptive.ID, map[string]any{"posture": "nope"}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid posture patch expected 422, got %d %s", resp.StatusCode, raw)
	}
}

func TestQualityFindingValidationAndStructuredReview(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	production := createQualityProduction(t, env, map[string]any{"id": "finding-film"})
	version := createQualityVersion(t, env, production.ID, "finding-film-v1", "draft", 30, "finding-sha")
	syncQualitySnapshots(t, env, "project")

	resp, raw := env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": version.ID, "facet": "visuals", "kind": "defect", "severity": "high",
		"statement":       "The product capture is too small and looks like a static slide.",
		"desired_outcome": "One readable state change fills the frame every beat.",
		"scope":           map[string]any{"type": "timeline", "start_seconds": 2.5, "end_seconds": 8.0, "shot": "proof-one"},
		"root_cause":      map[string]any{"class": "style-data", "shared_entity": "aesthetic:botanical", "note": "capture scale default"},
		"rating":          7.5, "decision": "revise", "tags": []string{"capture", "scale"},
		"evidence": []string{"t=4.0s frame"},
	}, map[string]string{"X-Actor": "operator-test"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create finding status=%d body=%s", resp.StatusCode, raw)
	}
	created := decode[map[string]any](t, raw)
	finding := created["finding"].(map[string]any)
	if len(mapString(finding, "id")) != 32 || finding["facet"] != "visuals" || finding["severity"] != "high" {
		t.Fatalf("unexpected finding: %+v", finding)
	}
	if finding["actor"] != "operator-test" || finding["rating"].(float64) != 7.5 || finding["decision"] != "revise" {
		t.Fatalf("finding metadata wrong: %+v", finding)
	}
	scope := finding["scope"].(map[string]any)
	if scope["type"] != "timeline" || scope["shot"] != "proof-one" {
		t.Fatalf("scope not stored: %+v", scope)
	}
	if mapString(finding, "snapshot_id") == "" {
		t.Fatalf("finding did not bind snapshot id: %+v", finding)
	}
	findingID := mapString(finding, "id")

	// Validation catches unknown facet, bad severity, out-of-duration scope and bad root cause.
	for name, payload := range map[string]map[string]any{
		"facet":         {"version_id": version.ID, "facet": "vibes", "statement": "bad facet"},
		"severity":      {"version_id": version.ID, "facet": "visuals", "severity": "fatal", "statement": "bad severity"},
		"scope":         {"version_id": version.ID, "facet": "visuals", "statement": "scope too long", "scope": map[string]any{"type": "timeline", "end_seconds": 99.0}},
		"root_cause":    {"version_id": version.ID, "facet": "visuals", "statement": "bad root cause", "root_cause": map[string]any{"class": "cosmic-rays"}},
		"missing_facet": {"version_id": version.ID, "statement": "no facet"},
	} {
		resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings", payload, nil)
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("%s validation expected 422, got %d %s", name, resp.StatusCode, raw)
		}
	}

	// Update appends history and enforces immutable identity fields.
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/quality/findings/"+findingID, map[string]any{
		"status": "investigating", "resolution_note": "Investigating capture route.",
	}, map[string]string{"X-Actor": "operator-test"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update finding status=%d body=%s", resp.StatusCode, raw)
	}
	updated := decode[map[string]any](t, raw)
	if updated["status"] != "investigating" || updated["resolution_note"] != "Investigating capture route." {
		t.Fatalf("finding update wrong: %+v", updated)
	}
	history := updated["history"].([]any)
	if len(history) < 2 {
		t.Fatalf("expected append history, got %+v", history)
	}
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/quality/findings/"+findingID, map[string]any{"version_id": "other"}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("immutable field patch expected 422, got %d %s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/findings?version_id="+version.ID+"&facet=visuals&status=investigating", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), findingID) {
		t.Fatalf("finding filter status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/findings/"+findingID, nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"flags"`) {
		t.Fatalf("finding detail status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestQualityPropagationAutoFlagsAndReviewGates(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	source := createQualityProduction(t, env, map[string]any{
		"id": "source-film", "title": "Source Film", "campaign": "campaign-a",
		"pins": map[string]any{"aesthetic": "botanical", "hook_archetype": "contrarian"},
	})
	related := createQualityProduction(t, env, map[string]any{
		"id": "related-film", "title": "Related Film", "campaign": "campaign-b",
		"pins": map[string]any{"aesthetic": "botanical", "hook_archetype": "contrarian"},
	})
	sourceVersion := createQualityVersion(t, env, source.ID, "source-film-v1", "draft", 30, "source-sha")
	relatedVersion := createQualityVersion(t, env, related.ID, "related-film-v1", "draft", 30, "related-sha")
	// Put the related production under review; it is the automatic propagation target.
	resp, raw := env.req(t, http.MethodPatch, "/api/v1/productions/"+related.ID, map[string]any{"stage": "review"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("move related production to review status=%d body=%s", resp.StatusCode, raw)
	}
	syncQualitySnapshots(t, env, "project")

	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": sourceVersion.ID, "facet": "visuals", "severity": "high",
		"statement":  "The botanical ground makes the product interface muddy and low-contrast.",
		"root_cause": map[string]any{"class": "style-data", "shared_entity": "aesthetic:botanical"},
	}, map[string]string{"X-Actor": "operator-test"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create source finding status=%d body=%s", resp.StatusCode, raw)
	}
	created := decode[map[string]any](t, raw)
	finding := created["finding"].(map[string]any)
	findingID := mapString(finding, "id")
	if created["auto_flags"].(float64) != 1 {
		t.Fatalf("expected one automatic related flag, got %s", raw)
	}
	flags := created["flags"].([]any)
	flag := flags[0].(map[string]any)
	if flag["target_kind"] != "production" || flag["target_id"] != related.ID || flag["status"] != "open" {
		t.Fatalf("unexpected auto flag: %+v", flag)
	}
	if flag["target_version_id"] != relatedVersion.ID {
		t.Fatalf("flag lost target version linkage: %+v", flag)
	}
	if !strings.Contains(mapString(flag, "why"), "primary aesthetic") {
		t.Fatalf("flag why missing matched feature: %+v", flag)
	}
	linked := []string{}
	for _, item := range finding["linked_versions"].([]any) {
		linked = append(linked, item.(string))
	}
	if len(linked) == 0 || linked[0] != relatedVersion.ID {
		t.Fatalf("finding did not link related version: %+v", finding["linked_versions"])
	}

	// The finding is visible on the related production's quality flags and trust summaries.
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/flags?target_kind=production&target_id="+related.ID, nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), findingID) {
		t.Fatalf("flags filter status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/findings/"+findingID+"/propagation", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("propagation status=%d body=%s", resp.StatusCode, raw)
	}
	propagation := decode[map[string]any](t, raw)
	if propagation["count"].(float64) < 1 || propagation["eligible_count"].(float64) != 1 {
		t.Fatalf("propagation candidates wrong: %+v", propagation)
	}
	candidate := propagation["candidates"].([]any)[0].(map[string]any)
	if candidate["target_kind"] != "production" || candidate["target_id"] != related.ID || candidate["eligible"] != true {
		t.Fatalf("unexpected propagation candidate: %+v", candidate)
	}

	// The related production's review gate is blocked while the flag is open.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+related.ID+"/stages/review", map[string]any{
		"artifact": map[string]any{"review": map[string]any{"version_id": relatedVersion.ID}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("related review stage status=%d body=%s", resp.StatusCode, raw)
	}
	stageResp := decode[struct {
		Stage store.ProductionStage `json:"stage"`
		Gate  map[string]any        `json:"gate"`
	}](t, raw)
	if stageResp.Stage.Status != "blocked" || stageResp.Gate["ok"] == true {
		t.Fatalf("related production review should be blocked by open flag: %+v", stageResp)
	}
	if !strings.Contains(strings.Join(toStrings(stageResp.Gate["issues"]), " | "), "open quality flag") {
		t.Fatalf("gate issues did not name the quality flag: %+v", stageResp.Gate)
	}

	// Resolving the flag unblocks the gate.
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/quality/flags/"+mapString(flag, "id"), map[string]any{
		"status": "resolved", "note": "Replaced the ground with a calm paper field and rerendered.",
	}, map[string]string{"X-Actor": "operator-test"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve flag status=%d body=%s", resp.StatusCode, raw)
	}
	resolvedFlag := decode[map[string]any](t, raw)
	if resolvedFlag["status"] != "resolved" || resolvedFlag["note"] != "Replaced the ground with a calm paper field and rerendered." {
		t.Fatalf("flag update wrong: %+v", resolvedFlag)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+related.ID+"/stages/review", map[string]any{
		"artifact": map[string]any{"review": map[string]any{"version_id": relatedVersion.ID}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("related review after resolve status=%d body=%s", resp.StatusCode, raw)
	}
	stageResp = decode[struct {
		Stage store.ProductionStage `json:"stage"`
		Gate  map[string]any        `json:"gate"`
	}](t, raw)
	if stageResp.Gate["ok"] != true || stageResp.Stage.Status != "passed" {
		t.Fatalf("related production review should pass after flag resolution: %+v", stageResp)
	}

	// Blocking findings on the reviewed version also block the review gate.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": relatedVersion.ID, "facet": "audio", "severity": "blocker",
		"statement": "The voice track clips and is unreadable on phone speakers.",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create blocker finding status=%d body=%s", resp.StatusCode, raw)
	}
	blocker := decode[map[string]any](t, raw)["finding"].(map[string]any)
	resp, raw = env.req(t, http.MethodPost, "/api/v1/productions/"+related.ID+"/stages/review", map[string]any{
		"artifact": map[string]any{"review": map[string]any{"version_id": relatedVersion.ID}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("version finding review gate status=%d body=%s", resp.StatusCode, raw)
	}
	stageResp = decode[struct {
		Stage store.ProductionStage `json:"stage"`
		Gate  map[string]any        `json:"gate"`
	}](t, raw)
	if stageResp.Gate["ok"] == true || !strings.Contains(strings.Join(toStrings(stageResp.Gate["issues"]), " | "), "open blocker/high finding") {
		t.Fatalf("blocker finding should block review gate: %+v", stageResp.Gate)
	}
	resp, raw = env.req(t, http.MethodPatch, "/api/v1/quality/findings/"+mapString(blocker, "id"), map[string]any{
		"status": "fixed",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fix blocker finding status=%d body=%s", resp.StatusCode, raw)
	}
}

func toStrings(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, mapString(map[string]any{"v": item}, "v"))
	}
	return out
}

func TestQualityTrustSummarizesEvidenceAndRatings(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	production := createQualityProduction(t, env, map[string]any{"id": "trust-film"})
	version := createQualityVersion(t, env, production.ID, "trust-film-v1", "deliverable", 30, "trust-sha")
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/productions/"+production.ID+"/stages/script", map[string]any{
		"artifact": map[string]any{
			"script":      map[string]any{"beats": []any{map[string]any{"text": "A clean proof."}}},
			"package":     map[string]any{"titles": []string{"One", "Two", "Three"}},
			"lint_report": map[string]any{"floor_report": passingFloorReport()},
		},
	}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("script artifact status=%d body=%s", resp.StatusCode, raw)
	}
	syncQualitySnapshots(t, env, "project")
	trust := func() map[string]any {
		t.Helper()
		resp, raw := env.req(t, http.MethodGet, "/api/v1/quality/trust", nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("trust status=%d body=%s", resp.StatusCode, raw)
		}
		return decode[map[string]any](t, raw)
	}
	findRow := func(trustDoc map[string]any, dimension, id string) map[string]any {
		t.Helper()
		dims := trustDoc["dimensions"].(map[string]any)
		items := dims[dimension].(map[string]any)["items"].([]any)
		for _, raw := range items {
			row := raw.(map[string]any)
			if row["id"] == id {
				return row
			}
		}
		t.Fatalf("trust dimension %s missing id %s: %+v", dimension, id, items)
		return nil
	}
	doc := trust()
	row := findRow(doc, "formats", "ui-launch-film")
	if row["trust_state"] != "audit-passed" {
		t.Fatalf("expected audit-passed format before rating, got %+v", row)
	}
	if doc["totals"].(map[string]any)["versions"].(float64) < 1 {
		t.Fatalf("trust totals missing versions: %+v", doc["totals"])
	}
	// Add an operator rating at 9.5 publish_as_is and refresh the exact version's snapshot.
	resp, raw := env.req(t, http.MethodPost, "/api/v1/versions/"+version.ID+"/reviews", map[string]any{
		"reviewer": "operator", "rating": 9.5, "scale": 10, "decision": "publish_as_is", "feedback": "Ship this exact version.",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("review status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/sync", map[string]any{"version_id": version.ID}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refresh snapshot status=%d body=%s", resp.StatusCode, raw)
	}
	doc = trust()
	row = findRow(doc, "formats", "ui-launch-film")
	if row["trust_state"] != "verified" || row["approved"].(float64) != 1 || row["rated"].(float64) != 1 {
		t.Fatalf("expected verified format after approved rating, got %+v", row)
	}
	// A high finding tied to the format downgrades trust to experimental.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": version.ID, "facet": "visuals", "severity": "high",
		"statement":  "The launch format's default capture framing crops UI labels.",
		"root_cause": map[string]any{"class": "style-data", "shared_entity": "format:ui-launch-film"},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create trust finding status=%d body=%s", resp.StatusCode, raw)
	}
	doc = trust()
	row = findRow(doc, "formats", "ui-launch-film")
	if row["trust_state"] != "experimental" || row["open_blockers"].(float64) != 1 {
		t.Fatalf("expected experimental format after open high finding, got %+v", row)
	}
}

func TestQualityPromptResolvesPostureSkillsAndReviewEvidence(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	production := createQualityProduction(t, env, map[string]any{
		"id": "prompt-film", "posture": "open", "pins": map[string]any{"aesthetic": "japanese-swiss"},
		"guidance": map[string]any{
			"research":   "local",
			"ambition":   "Exceed the best real launch film in this format",
			"deviations": []any{map[string]any{"note": "used a custom paper ground", "why": "stronger contrast"}},
		},
	})
	for query, want := range map[string]string{"": "Research first", "production=" + production.ID: "Local research only", "production=" + production.ID + "&research=none": "Skip new research"} {
		resp, raw := env.req(t, http.MethodGet, "/api/v1/quality/prompt?"+query, nil, nil)
		if resp.StatusCode != 200 || !strings.Contains(mapString(decode[map[string]any](t, raw), "prompt"), want) {
			t.Fatalf("%q expected %q, got %s", query, want, raw)
		}
	}
	if res, _ := env.req(t, http.MethodGet, "/api/v1/quality/prompt?research=invalid", nil, nil); res.StatusCode != 422 {
		t.Fatalf("invalid research status %d", res.StatusCode)
	}
	version := createQualityVersion(t, env, production.ID, "prompt-film-v1", "review", 30, "prompt-sha-1")
	// Build a second production that shares the anchor style and is under
	// review so auto-flagging creates a production-target flag visible in its prompt.
	second := createQualityProduction(t, env, map[string]any{
		"id": "prompt-film-two", "posture": "adaptive", "pins": map[string]any{"aesthetic": "japanese-swiss"},
	})
	if resp, raw := env.req(t, http.MethodPatch, "/api/v1/productions/"+second.ID, map[string]any{"stage": "review"}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("stage patch status=%d body=%s", resp.StatusCode, raw)
	}
	createQualityVersion(t, env, second.ID, "prompt-film-two-v1", "review", 25, "prompt-sha-2")
	syncQualitySnapshots(t, env, "project")
	resp, raw := env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": version.ID, "facet": "visuals", "severity": "high",
		"statement":  "The product capture reads like a small static slide.",
		"root_cause": map[string]any{"class": "style-data", "shared_entity": "aesthetic:japanese-swiss"},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second finding status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/prompt?production="+second.ID+"&skills=custom-skill", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("prompt status=%d body=%s", resp.StatusCode, raw)
	}
	prompt := decode[map[string]any](t, raw)
	if prompt["posture"] != "adaptive" {
		t.Fatalf("expected production posture adaptive, got %v", prompt["posture"])
	}
	text := mapString(prompt, "prompt")
	for _, want := range []string{"Selected skills", "video-production", "video-format-ui-launch-film", "custom-skill", "Hard invariants", "Current review evidence"} {
		if !strings.Contains(text, want) {
			t.Fatalf("prompt missing %q:\n%s", want, text)
		}
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/prompt?posture=open&format=ui-launch-film", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open prompt status=%d body=%s", resp.StatusCode, raw)
	}
	if !strings.Contains(strings.ToLower(mapString(decode[map[string]any](t, raw), "prompt")), "do not let the skill") {
		t.Fatalf("open posture prompt template not applied: %s", raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/prompt?posture=unrecorded", nil, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unrecorded prompt expected 422, got %d %s", resp.StatusCode, raw)
	}
}

func TestHistoricalSharedEntityPropagationAndProvenanceInventory(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	source := createQualityVersion(t, env, "historic-a", "historic-a-v1", "deliverable", 14, "historic-sha-a")
	createQualityVersion(t, env, "historic-b", "historic-b-v1", "deliverable", 12, "historic-sha-b")
	syncQualitySnapshots(t, env, "project")
	resp, raw := env.req(t, http.MethodGet, "/api/v1/quality/snapshots/"+source.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("snapshot status=%d body=%s", resp.StatusCode, raw)
	}
	snapshot := decode[map[string]any](t, raw)
	features := snapshot["features"].(map[string]any)
	entities, _ := features["shared_entities"].([]any)
	found := false
	for _, entity := range entities {
		if entity == "format:ui-launch-film" {
			found = true
		}
	}
	if !found {
		t.Fatalf("historical snapshot missing shared entity format:ui-launch-film: %+v", entities)
	}
	evidence := snapshot["evidence"].(map[string]any)
	if _, ok := evidence["provenance"].(map[string]any); !ok {
		t.Fatalf("snapshot missing provenance inventory: %+v", evidence)
	}
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": source.ID, "facet": "visuals", "severity": "high",
		"statement":  "The shared launch recipe crops the interface at phone width.",
		"root_cause": map[string]any{"class": "style-data", "shared_entity": "format:ui-launch-film"},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("finding status=%d body=%s", resp.StatusCode, raw)
	}
	created := decode[map[string]any](t, raw)
	if created["auto_flags"].(float64) < 1 {
		t.Fatalf("expected explicit shared entity to auto-flag related historical deliverable: %s", raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/flags?target_kind=version&target_id=historic-b-v1", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("flags status=%d body=%s", resp.StatusCode, raw)
	}
	flags := decode[map[string]any](t, raw)
	if flags["count"].(float64) < 1 {
		t.Fatalf("expected historical related version flag through shared entity: %s", raw)
	}
}

func TestReviewQueueSurfacesUnratedRevisedAndFlaggedExactVersions(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	version := createQualityVersion(t, env, "queue-film", "queue-film-v1", "deliverable", 42, "queue-sha-1")
	resp, raw := env.req(t, http.MethodGet, "/api/v1/review/queue", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("review queue status=%d body=%s", resp.StatusCode, raw)
	}
	queue := decode[map[string]any](t, raw)
	items := queue["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 queue item, got %d: %s", len(items), raw)
	}
	first := items[0].(map[string]any)
	if first["version_id"] != version.ID || first["review_state"] != "unrated" {
		t.Fatalf("unexpected queue item: %+v", first)
	}
	if first["content_url"] != "/api/v1/versions/"+version.ID+"/content" {
		t.Fatalf("missing content url: %+v", first)
	}
	// A revise review moves it into needs_revision.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/versions/"+version.ID+"/reviews", map[string]any{
		"reviewer": "operator", "rating": 6.5, "scale": 10, "decision": "revise", "feedback": "Hook works; capture too small.",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("review status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/review/queue?status=needs_revision", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("filtered queue status=%d body=%s", resp.StatusCode, raw)
	}
	queue = decode[map[string]any](t, raw)
	if len(queue["items"].([]any)) != 1 {
		t.Fatalf("expected needs_revision item: %s", raw)
	}
	item := queue["items"].([]any)[0].(map[string]any)
	if item["review_state"] != "needs_revision" || item["latest_decision"] != "revise" {
		t.Fatalf("unexpected revised item: %+v", item)
	}
	// An open high finding surfaces as needs_investigation in the queue.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": version.ID, "facet": "visuals", "severity": "high",
		"statement": "The product capture is unreadable on a phone.",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("finding status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/review/queue?status=needs_investigation", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("investigation queue status=%d body=%s", resp.StatusCode, raw)
	}
	queue = decode[map[string]any](t, raw)
	if len(queue["items"].([]any)) != 1 {
		t.Fatalf("expected needs_investigation item: %s", raw)
	}
	item = queue["items"].([]any)[0].(map[string]any)
	if item["review_state"] != "needs_investigation" || item["open_blocking_count"].(float64) != 1 {
		t.Fatalf("unexpected investigation item: %+v", item)
	}
}

func TestQualityFixQueueAndResolveFindingClosesTheLoop(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	source := createQualityProduction(t, env, map[string]any{
		"id": "fix-film", "title": "Fix Film", "campaign": "fix-campaign",
		"pins": map[string]any{"aesthetic": "botanical", "hook_archetype": "contrarian"},
	})
	related := createQualityProduction(t, env, map[string]any{
		"id": "fix-related", "title": "Related Film", "campaign": "other-campaign",
		"pins": map[string]any{"aesthetic": "botanical", "hook_archetype": "contrarian"},
	})
	if resp, raw := env.req(t, http.MethodPatch, "/api/v1/productions/"+related.ID, map[string]any{"stage": "review"}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("stage related review status=%d body=%s", resp.StatusCode, raw)
	}
	v1 := createQualityVersion(t, env, source.ID, "fix-film-v1", "draft", 30, "fix-sha-1")
	createQualityVersion(t, env, related.ID, "fix-related-v1", "review", 30, "fix-sha-related")
	syncQualitySnapshots(t, env, "project")

	resp, raw := env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": v1.ID, "facet": "visuals", "severity": "high",
		"statement":       "The botanical ground makes the product interface muddy and low-contrast.",
		"desired_outcome": "One readable state change fills the frame every beat on a calm ground.",
		"root_cause":      map[string]any{"class": "style-data", "shared_entity": "aesthetic:botanical"},
	}, map[string]string{"X-Actor": "operator-test"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create finding status=%d body=%s", resp.StatusCode, raw)
	}
	created := decode[map[string]any](t, raw)
	findingID := mapString(created["finding"].(map[string]any), "id")
	if created["auto_flags"].(float64) != 1 {
		t.Fatalf("expected auto-flag for related production: %s", raw)
	}

	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/fix-queue", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fix queue status=%d body=%s", resp.StatusCode, raw)
	}
	queue := decode[map[string]any](t, raw)
	if queue["count"].(float64) < 2 {
		t.Fatalf("expected finding and flag work orders, got %s", raw)
	}
	var findingOrder map[string]any
	for _, rawItem := range queue["items"].([]any) {
		item := rawItem.(map[string]any)
		if item["id"] == "finding:"+findingID {
			findingOrder = item
		}
	}
	if findingOrder == nil {
		t.Fatalf("fix queue missing finding work order: %s", raw)
	}
	if findingOrder["priority"] != "P1" || mapString(findingOrder, "owner") == "" || findingOrder["related_flag_count"].(float64) != 1 {
		t.Fatalf("unexpected finding work order: %+v", findingOrder)
	}
	if !strings.Contains(strings.Join(toStrings(findingOrder["commands"]), " | "), "quality prompt") {
		t.Fatalf("finding work order missing prompt command: %+v", findingOrder["commands"])
	}

	// A fix cannot point at the same exact version.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings/"+findingID+"/resolve", map[string]any{
		"fix_version_id": v1.ID, "status": "fixed", "note": "same version",
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "different exact version") {
		t.Fatalf("same-version resolve expected 422, got %d %s", resp.StatusCode, raw)
	}

	v2 := createQualityVersion(t, env, source.ID, "fix-film-v2", "deliverable", 30, "fix-sha-2")
	// Marking fixed is allowed before audit; verification is gated on a passed floor report.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings/"+findingID+"/resolve", map[string]any{
		"fix_version_id": v2.ID, "status": "fixed", "note": "Rerendered with a calm paper ground.",
	}, map[string]string{"X-Actor": "operator-test"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve fixed status=%d body=%s", resp.StatusCode, raw)
	}
	resolved := decode[map[string]any](t, raw)
	finding := resolved["finding"].(map[string]any)
	if finding["status"] != "fixed" || finding["fix_version_id"] != v2.ID {
		t.Fatalf("finding not resolved to fix version: %+v", finding)
	}
	if resolved["resolved_flag_count"].(float64) != 1 {
		t.Fatalf("expected related flag resolved: %s", raw)
	}
	resp, raw = env.req(t, http.MethodGet, "/api/v1/quality/flags?finding_id="+findingID, nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"status":"resolved"`) {
		t.Fatalf("expected resolved flag in ledger: %d %s", resp.StatusCode, raw)
	}

	// Verification requires a passed audit on the fix version.
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": v1.ID, "facet": "motion", "severity": "medium",
		"statement": "Cut rhythm is flat.",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second finding status=%d body=%s", resp.StatusCode, raw)
	}
	second := decode[map[string]any](t, raw)["finding"].(map[string]any)
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings/"+mapString(second, "id")+"/resolve", map[string]any{
		"fix_version_id": v2.ID, "status": "verified", "note": "Should fail without audit.",
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "passed audit report") {
		t.Fatalf("verified without audit expected 422, got %d %s", resp.StatusCode, raw)
	}
	if resp, raw := env.req(t, http.MethodPost, "/api/v1/productions/"+source.ID+"/stages/script", map[string]any{
		"artifact": map[string]any{
			"script":      map[string]any{"beats": []any{map[string]any{"text": "A clean proof."}}},
			"package":     map[string]any{"titles": []string{"One", "Two", "Three"}},
			"lint_report": map[string]any{"floor_report": passingFloorReport()},
		},
	}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("script artifact status=%d body=%s", resp.StatusCode, raw)
	}
	syncQualitySnapshots(t, env, "project")
	resp, raw = env.req(t, http.MethodPost, "/api/v1/quality/findings/"+mapString(second, "id")+"/resolve", map[string]any{
		"fix_version_id": v2.ID, "status": "verified", "note": "Audit and operator check pass.",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve verified status=%d body=%s", resp.StatusCode, raw)
	}
	verified := decode[map[string]any](t, raw)["finding"].(map[string]any)
	if verified["status"] != "verified" || verified["verified_at"] == nil {
		t.Fatalf("finding not verified: %+v", verified)
	}
	if strings.Join(toStrings(verified["linked_versions"]), ",") == "" || !strings.Contains(strings.Join(toStrings(verified["linked_versions"]), ","), v2.ID) {
		t.Fatalf("verified finding did not link fix version: %+v", verified["linked_versions"])
	}
}

func TestGameCommission(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	for game, tool := range map[string]string{"minecraft": "board_rehearsal.py", "roblox": "CinematicTake.luau"} {
		p := createQualityProduction(t, env, map[string]any{"id": game, "summary": "A flood on market day", "guidance": map[string]any{"game": game}})
		resp, raw := env.req(t, http.MethodGet, "/api/v1/quality/prompt?production="+p.ID, nil, nil)
		prompt := mapString(decode[map[string]any](t, raw), "prompt")
		for _, want := range []string{"A flood on market day", "video-studio-" + game + "/SKILL.md", tool, "video-production"} {
			if resp.StatusCode != 200 || !strings.Contains(prompt, want) {
				t.Fatalf("missing %s in %s", want, prompt)
			}
		}
	}
}

func TestSnapshotAttributesAutomaticHookToSeed(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	p := createQualityProduction(t, env, map[string]any{"id": "auto-hook", "seed": 106})
	if p.HookArchetype == "" {
		t.Fatal("expected a drawn hook")
	}
	v := createQualityVersion(t, env, p.ID, "auto-hook-v1", "draft", 30, "hook-sha")
	syncQualitySnapshots(t, env, "project")
	res, raw := env.req(t, http.MethodGet, "/api/v1/quality/snapshots/"+v.ID, nil, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatal(string(raw))
	}
	recipe := decode[map[string]any](t, raw)["recipe"].(map[string]any)
	origin := recipe["set_vs_seeded"].(map[string]any)
	if origin["sources"].(map[string]any)["hook_archetype"] != "seeded" || origin["seeded"].(map[string]any)["hook_archetype"] != p.HookArchetype {
		t.Fatalf("expected automatic hook %q in seeded choices, got %+v", p.HookArchetype, origin)
	}
}
