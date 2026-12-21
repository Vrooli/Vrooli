package server

import (
	"net/http"
	"strings"
	"testing"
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
