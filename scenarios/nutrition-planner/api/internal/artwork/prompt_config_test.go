package artwork

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromptConfigIsVersionedAndProvidesEveryTheme(t *testing.T) {
	config, snapshot, err := loadPromptConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.Version != "artwork-prompt-v1" || snapshot == "" {
		t.Fatalf("missing prompt version or source snapshot: version=%q", config.Version)
	}
	for _, target := range []Target{
		{Kind: "meal", Appearance: "light"},
		{Kind: "meal", Appearance: "evening"},
		{Kind: "scene", Appearance: "light"},
		{Kind: "scene", Appearance: "evening"},
	} {
		prompt := config.build(target, "A lentil bowl")
		if !strings.Contains(prompt, "A lentil bowl") || strings.TrimSpace(prompt) != prompt {
			t.Fatalf("invalid prompt for %+v: %q", target, prompt)
		}
	}
}

func TestPromptConfigFileIsCreatedLocallyThenCanBeCustomized(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "artwork-prompts.json")
	initial, snapshot, err := loadPromptConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Version != "artwork-prompt-v1" || snapshot == "" {
		t.Fatalf("default prompt config missing: %+v", initial)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("prompt config permissions expose local settings: %o", info.Mode().Perm())
	}
	custom := strings.Replace(string(promptConfigJSON), "Soft natural daylight.", "Bright window light.", 1)
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	config, gotSnapshot, err := loadPromptConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config.build(Target{Kind: "meal", Appearance: "light"}, "bowl"), "Bright window light") || gotSnapshot != custom {
		t.Fatalf("custom JSON did not drive/pin the prompt: %+v", config)
	}
	if err := os.WriteFile(path, []byte(`{"version":"broken"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadPromptConfigFile(path); err == nil {
		t.Fatal("malformed local customization silently fell back to defaults")
	}
}

func TestPromptConfigRejectsUnknownFieldsExtraDocumentsAndMissingThemes(t *testing.T) {
	valid := `{"version":"v1","themes":{"meal.light":["a","b"],"meal.evening":["a","b"],"scene.light":["a","b"],"scene.evening":["a","b"]},"finish":"c"}`
	for name, input := range map[string]string{
		"unknown field":  strings.TrimSuffix(valid, "}") + `,"unexpected":true}`,
		"extra document": valid + ` {}`,
		"missing theme":  strings.Replace(valid, `,"scene.evening":["a","b"]`, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := parsePromptConfig([]byte(input)); err == nil {
				t.Fatal("accepted invalid prompt config")
			}
		})
	}
}
