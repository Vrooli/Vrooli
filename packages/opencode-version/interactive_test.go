package opencodeversion

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMergeInteractiveModel(t *testing.T) {
	const existing = `{"provider":{"counter":9007199254740993},"model":"old"}`
	got, err := MergeInteractiveModel(existing, "fixture/local")
	if err != nil || got != `{"model":"fixture/local","provider":{"counter":9007199254740993}}` {
		t.Fatalf("model merge: %s %v", got, err)
	}
	for _, invalid := range []string{"null", "[]", `{"secret":private}`} {
		if got, err := MergeInteractiveModel(invalid, "fixture/local"); err == nil || got != "" || strings.Contains(err.Error(), "private") {
			t.Error("expected a redacted configuration error")
		}
	}
}

func TestMergeInteractiveModelAppliesToEffectiveDefaultAgent(t *testing.T) {
	const existing = `{"provider":{"key":"keep"},"agent":{"local":{"prompt":"keep"}}}`
	got, err := MergeInteractiveModelForAgent(existing, "openrouter/deepseek/deepseek-v4.1-flash-1214", "local")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Model    string                    `json:"model"`
		Provider map[string]string         `json:"provider"`
		Agent    map[string]map[string]any `json:"agent"`
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Model != "openrouter/deepseek/deepseek-v4.1-flash-1214" || doc.Provider["key"] != "keep" ||
		doc.Agent["local"]["model"] != "openrouter/deepseek/deepseek-v4.1-flash-1214" || doc.Agent["local"]["prompt"] != "keep" {
		t.Fatalf("merged config lost the selected model or existing fields: %s", got)
	}
	for _, invalid := range []string{`{"agent":null}`, `{"agent":{"local":null}}`} {
		if _, err := MergeInteractiveModelForAgent(invalid, "fixture/local", "local"); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
}

func TestAdaptInteractiveResolvesDefaultAgentModel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode")
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo 'opencode v2.3.2'; elif [ \"$1\" = \"debug\" ]; then printf '%s' '[{\"info\":{\"default_agent\":\"local\"}}]'; fi\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	args, env := AdaptInteractive("opencode", path, dir, []string{"-m", "openrouter/deepseek/deepseek-v4.1-flash-1214"}, nil)
	if len(args) != 1 || args[0] != "--standalone" {
		t.Fatalf("args = %q, want --standalone", args)
	}
	var doc struct {
		Model string                    `json:"model"`
		Agent map[string]map[string]any `json:"agent"`
	}
	if err := json.Unmarshal([]byte(environmentValue(env, "OPENCODE_CONFIG_CONTENT")), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Model != "openrouter/deepseek/deepseek-v4.1-flash-1214" || doc.Agent["local"]["model"] != "openrouter/deepseek/deepseek-v4.1-flash-1214" {
		t.Fatalf("default agent model was not selected: %s", environmentValue(env, "OPENCODE_CONFIG_CONTENT"))
	}
}
