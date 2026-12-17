package opencodeversion

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStepLimitResolvesDefaultAndPreservesConfig(t *testing.T) {
	for _, tc := range []struct{ data, want string }{
		{`{"default_agent":"local"}`, "local"},
		{`{}`, "build"},
		{`[{"info":{"default_agent":"build"}},{"info":{"default_agent":"local"}}]`, "local"},
	} {
		got, err := openCodeDefaultAgent([]byte(tc.data))
		if err != nil || got != tc.want {
			t.Fatalf("default = %q, %v; want %q", got, err, tc.want)
		}
	}
	raw, err := mergeOpenCodeSteps(`{"provider":{"key":"secret"},"agent":{"local":{"prompt":"keep","steps":4},"build":{"steps":9}}}`, "local", 7)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Provider map[string]string         `json:"provider"`
		Agent    map[string]map[string]any `json:"agent"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Provider["key"] != "secret" || doc.Agent["local"]["prompt"] != "keep" || doc.Agent["local"]["steps"] != float64(7) || doc.Agent["build"]["steps"] != float64(9) {
		t.Fatalf("lost configuration: %s", raw)
	}
	for _, invalid := range []string{"null", `{"agent":null}`, `{"agent":{"local":null}}`} {
		if _, err := mergeOpenCodeSteps(invalid, "local", 7); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
}

func TestApplyStepLimitUsesTargetDirectoryAndExplicitAgent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode")
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'opencode v2.3.2'; else [ \"$PWD\" = \"$EXPECTED_DIR\" ] || exit 1; printf '%s' '[{\"info\":{\"default_agent\":\"local\"}}]'; fi\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"EXPECTED_DIR=" + dir, `OPENCODE_CONFIG_CONTENT={"agent":{"local":{"prompt":"keep"}}}`}
	for _, tc := range []struct {
		args  []string
		agent string
	}{{nil, "local"}, {[]string{"--agent", "build"}, "build"}} {
		_, out, err := ApplyStepLimit(path, dir, tc.args, env, 7)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Agent map[string]map[string]any `json:"agent"`
		}
		if err := json.Unmarshal([]byte(environmentValue(out, "OPENCODE_CONFIG_CONTENT")), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Agent[tc.agent]["steps"] != float64(7) || doc.Agent["local"]["prompt"] != "keep" {
			t.Fatalf("unexpected config: %+v", doc)
		}
	}
}
