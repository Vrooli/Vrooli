package server

import (
	"net/http"
	"strings"
	"testing"
	"video-studio/internal/store"
)

func TestProductionAssignmentStandsAlone(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	p := createQualityProduction(t, env, map[string]any{
		"id": "agent-film", "pins": map[string]any{"aesthetic": "japanese-swiss"},
		"brief":    map[string]any{"constraint": "no voiceover"},
		"plan":     map[string]any{"opening": "Start on the audit log"},
		"guidance": map[string]any{"references": []any{"take four at 00:05"}, "research": "first"},
	})
	res, raw := env.req(t, http.MethodGet, "/api/v1/quality/prompt?production="+p.ID+"&research=none", nil, nil)
	if res.StatusCode != 200 {
		t.Fatal(string(raw))
	}
	prompt := mapString(decode[map[string]any](t, raw), "prompt")
	for _, want := range []string{"WORK='agent-film'", "video-studio productions show", "Prove the loop", "operators", "self-hosted automation", "operator 10/10", "no voiceover", "Start on the audit log", "take four at 00:05", "japanese-swiss", "Skip new research", "video-studio create-work --purpose concept", "video-studio create-version", "video-studio quality sync --version-id", "video-studio quality snapshot"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, unexpected := range []string{"Research first", "For a showcase batch", "register it as a showcase"} {
		if strings.Contains(prompt, unexpected) {
			t.Errorf("unexpected %q", unexpected)
		}
	}
}

func TestOpenCommissionDistinguishesDrawsFromChoices(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	p := createQualityProduction(t, env, map[string]any{
		"id": "press", "posture": "open", "seed": 106,
		"summary": "Keep the real impression visible.", "objective": "Replace a broken letter in the printing press.",
		"pins":     map[string]any{"story_device": "story_device-b"},
		"guidance": map[string]any{"ambition": "Tell it from the printer’s point of view.", "research": "none"},
	})
	if p.HookArchetype == "" || p.StyleCard["motion_language"] == nil {
		t.Fatal("test needs an automatically drawn hook and motion language")
	}
	prompt := func(query string) string {
		res, raw := env.req(t, http.MethodGet, "/api/v1/quality/prompt?production="+p.ID+query, nil, nil)
		if res.StatusCode != http.StatusOK {
			t.Fatal(string(raw))
		}
		return mapString(decode[map[string]any](t, raw), "prompt")
	}
	open := prompt("")
	for _, want := range []string{"Keep the real impression visible.", "story_device-b", "seed 106", "printer’s point of view", "Skip new research"} {
		if !strings.Contains(open, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(open, p.HookArchetype) || strings.Contains(open, "motion_language =") {
		t.Fatal("open commission elevated automatic choices into the brief")
	}
	if strict := prompt("&posture=strict"); strings.Contains(strict, "motion_language =") || !strings.Contains(strict, "story_device-b") {
		t.Fatal("strict preview must follow pins without inventing choices")
	}
	// A gate can advance on presence of a card alone. The next producer
	// should see the same pins until someone actually picks a direction.
	for _, stage := range []string{"brief", "format"} {
		res, raw := env.req(t, http.MethodPost, "/api/v1/productions/"+p.ID+"/stages/"+stage, map[string]any{}, nil)
		if res.StatusCode != http.StatusOK {
			t.Fatal(string(raw))
		}
		if next := prompt("&posture=strict"); strings.Contains(next, "motion_language =") || !strings.Contains(next, "story_device-b") || strings.Contains(next, p.HookArchetype) {
			t.Fatalf("passing %s changed the creative choices", stage)
		}
	}
	base := "/api/v1/productions/" + p.ID
	if res, raw := env.req(t, http.MethodPost, base+"/format/pick", map[string]any{"format_key": p.FormatKey, "seed": 73}, nil); res.StatusCode != http.StatusOK {
		t.Fatal(string(raw))
	}
	if redrawn := prompt(""); strings.Contains(redrawn, p.HookArchetype) || !strings.Contains(redrawn, "story_device-b") {
		t.Fatal("another draw must keep the pinned story and leave an automatic hook unpinned")
	}
	path := base + "/directions"
	if res, raw := env.req(t, http.MethodPost, path, map[string]any{"count": 1, "format_key": p.FormatKey}, nil); res.StatusCode != http.StatusOK {
		t.Fatal(string(raw))
	}
	if offered := prompt(""); strings.Contains(offered, `"directions":`) {
		t.Fatal("unchosen treatments must stay available outside the assignment")
	}
	if res, raw := env.req(t, http.MethodPost, path+"/select", map[string]any{"index": 0}, nil); res.StatusCode != http.StatusOK {
		t.Fatal(string(raw))
	}
	if selected := prompt(""); !strings.Contains(selected, "motion_language =") || !strings.Contains(selected, "story_device-b") || strings.Contains(selected, "automatic style card") {
		t.Fatal("an explicitly selected direction must reach the director")
	}
}

func TestPreviewDoesNotChooseTheFirstFormat(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	p := createQualityProduction(t, env, map[string]any{"format_key": "", "category": ""})
	res, raw := env.req(t, http.MethodPost, "/api/v1/productions/"+p.ID+"/directions", map[string]any{"count": 1, "format_key": "ui-launch-film"}, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatal(string(raw))
	}
	after := decode[map[string]any](t, raw)["production"].(map[string]any)
	if after["format_key"] != "" || after["plan"].(map[string]any)["selected_direction"] != nil {
		t.Fatal("previewing alternatives committed the first one")
	}
}

func TestPromptFollowsOnlyTheBorrowedCut(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	sum := strings.Repeat("b", 64)
	source := createQualityVersion(t, env, "flight", "flight-b", "review", 21, sum)
	other := createQualityVersion(t, env, "valley", "valley-a", "review", 19, strings.Repeat("c", 64))
	for _, id := range []string{source.ID, other.ID} {
		response, raw := env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
			"version_id": id, "kind": "preference", "severity": "note", "facet": "visuals",
			"statement": "I prefer the choreography in " + id + ".\nCheck the real story.", "status": "accepted",
		}, nil)
		if response.StatusCode != http.StatusCreated {
			t.Fatalf("finding %d %s", response.StatusCode, raw)
		}
	}
	p := createQualityProduction(t, env, map[string]any{"id": "winter", "guidance": map[string]any{
		"references": []any{"take four at 00:05", map[string]any{"version_id": source.ID, "sha256": sum}},
	}})
	get := func() string {
		response, raw := env.req(t, http.MethodGet, "/api/v1/quality/prompt?production="+p.ID+"&research=none", nil, nil)
		if response.StatusCode != 200 {
			t.Fatal(string(raw))
		}
		return mapString(decode[map[string]any](t, raw), "prompt")
	}
	prompt := get()
	if !strings.Contains(prompt, "take four at 00:05") || !strings.Contains(prompt, "preference") || !strings.Contains(prompt, "choreography in flight-b.") || strings.Contains(prompt, "choreography in valley-a.") || strings.Contains(prompt, "\nCheck the real story.") {
		t.Fatalf("expected attributed quoted preference from selected cut only: %s", prompt)
	}
	// The version ID by itself must never silently transfer taste to new bytes.
	for _, digest := range []string{"", strings.Repeat("d", 64)} {
		response, raw := env.req(t, http.MethodPatch, "/api/v1/productions/"+p.ID, map[string]any{
			"guidance": map[string]any{"references": []any{map[string]any{"version_id": source.ID, "sha256": digest}}},
		}, nil)
		if response.StatusCode != 200 {
			t.Fatal(string(raw))
		}
		if next := get(); strings.Contains(next, "choreography in") || !strings.Contains(next, "unverified") {
			t.Fatal(next)
		}
	}
}

func TestRevisionStartsFromRegisteredCut(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	p := createQualityProduction(t, env, map[string]any{"id": "mountain", "posture": "open", "guidance": map[string]any{"note": "Keep the last pause."}})
	current := createQualityVersion(t, env, p.ID, "snowfall", "review", 21, strings.Repeat("b", 64))
	createQualityVersion(t, env, "other", "wrong-cut", "review", 19, strings.Repeat("c", 64))
	response, raw := env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{
		"version_id": current.ID, "kind": "defect", "severity": "high", "facet": "visuals",
		"statement": "The tracks disappear at 00:10.", "status": "open",
	}, nil)
	if response.StatusCode != http.StatusCreated {
		t.Fatal(string(raw))
	}
	get := func() string {
		res, raw := env.req(t, http.MethodGet, "/api/v1/quality/prompt?production="+p.ID, nil, nil)
		if res.StatusCode != http.StatusOK {
			t.Fatal(string(raw))
		}
		return mapString(decode[map[string]any](t, raw), "prompt")
	}
	prompt := get()
	for _, s := range []string{"Watch the existing cut", "snowfall", "1920×1080", current.Sha256, "The tracks disappear", "Keep the last pause.", "video-studio create-version"} {
		if !strings.Contains(prompt, s) {
			t.Errorf("missing %q", s)
		}
	}
	for _, s := range []string{"wrong-cut", "Current stage: brief", "video-studio create-work", "pins = {}", "quality_rules =", "0/0 rated"} {
		if strings.Contains(prompt, s) {
			t.Errorf("extraneous %q", s)
		}
	}
}

func TestRevisionRespectsSeparateWorkBinding(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	if err := env.store.UpsertStageDef(t.Context(), store.StageDef{ID: "master", Order: 33, Name: "Master"}); err != nil {
		t.Fatal(err)
	}
	p := createQualityProduction(t, env, map[string]any{"id": "original-brief"})
	v := createQualityVersion(t, env, "different-work", "actual-film", "review", 18, strings.Repeat("a", 64))
	for _, digest := range []string{v.Sha256, strings.Repeat("c", 64)} {
		_, err := env.store.UpdateProductionStage(t.Context(), p.ID, "master", "in_progress", map[string]any{"master": map[string]any{"version_id": v.ID, "sha256": digest}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, raw := env.req(t, http.MethodGet, "/api/v1/quality/prompt?production="+p.ID, nil, nil)
		if res.StatusCode != 200 {
			t.Fatal(string(raw))
		}
		prompt := mapString(decode[map[string]any](t, raw), "prompt")
		bound := strings.Contains(prompt, "WORK='different-work'") && strings.Contains(prompt, v.ID)
		if bound != (digest == v.Sha256) {
			t.Fatal("incorrect work linked to this revision")
		}
	}
}
