package generation

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateReusedConfigDoesNotLeakScenarioPresentation(t *testing.T) {
	root, output := t.TempDir(), t.TempDir()
	manifest := `{"schema_version":1,"display_name":"Cepheus","styling":{"splashBackgroundStart":"#0B1020","splashBackgroundEnd":"#172A45","splashTextColor":"#FFFFFF","splashAccentColor":"#FFD166"}}`
	putArtwork(t, filepath.Join(root, "scenarios", "branded", "ui", "desktop", "desktop.json"), []byte(manifest))

	bin := t.TempDir()
	capture := filepath.Join(t.TempDir(), "captured-config.json")
	writeNodeFixture(t, bin, `cp "$2" "$CAPTURE"`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CAPTURE", capture)
	t.Setenv("TMPDIR", t.TempDir())

	builds := newMockBuildStore()
	service := &DefaultService{vrooliRoot: root, templateDir: writeGeneratorStampFixture(t), builds: builds}
	config := &DesktopConfig{
		ScenarioName: "branded", AppName: "branded", AppDisplayName: "Branded",
		AppID: "com.example.branded", Version: "1.0.0", OutputPath: output,
		Styling: map[string]interface{}{
			"splashBackgroundStart": defaultDesktopStyling["splashBackgroundStart"],
			"splashBackgroundEnd":   defaultDesktopStyling["splashBackgroundEnd"],
			"splashTextColor":       defaultDesktopStyling["splashTextColor"],
			"splashAccentColor":     defaultDesktopStyling["splashAccentColor"],
		},
		Window:   map[string]interface{}{"background": defaultDesktopStyling["splashBackgroundStart"]},
		Features: map[string]interface{}{"splash": true},
	}
	run := func(id string, cfg *DesktopConfig) []byte {
		t.Helper()
		if err := os.Remove(capture); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		builds.Create(id)
		service.Generate(id, cfg)
		status, _ := builds.Get(id)
		if status.Status != "ready" || status.CompletedAt == nil {
			t.Fatalf("%s generation: status=%s errors=%v log=%v", id, status.Status, status.ErrorLog, status.BuildLog)
		}
		data, err := os.ReadFile(capture)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	beforeBranded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	branded := run("branded", config)
	var brandedConfig DesktopConfig
	if err := json.Unmarshal(branded, &brandedConfig); err != nil {
		t.Fatal(err)
	}
	if brandedConfig.CustomerDisplayName != "Cepheus" || brandedConfig.Styling["splashBackgroundStart"] != "#0b1020" {
		t.Fatalf("branded derived config = %#v", brandedConfig)
	}
	afterBranded, _ := json.Marshal(config)
	if !bytes.Equal(beforeBranded, afterBranded) || config.CustomerDisplayName != "" || config.desktopCustomizationDigest != "" {
		t.Fatalf("Generate mutated reused caller config: %#v", config)
	}

	// Reuse the same config object for another scenario, as callers do when
	// generating multiple apps/platforms from one shared configuration.
	config.ScenarioName = "other"
	config.AppName = "other"
	config.AppDisplayName = "Other App"
	config.AppID = "com.example.other"
	config.Icon = ""
	beforeReused, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	reusedOutput := run("reused", config)
	reusedStatus, _ := builds.Get("reused")
	afterReused, _ := json.Marshal(config)
	if !bytes.Equal(beforeReused, afterReused) || config.CustomerDisplayName != "" || config.desktopCustomizationDigest != "" {
		t.Fatalf("second Generate mutated caller config: %#v", config)
	}
	var reusedConfig DesktopConfig
	if err := json.Unmarshal(reusedOutput, &reusedConfig); err != nil {
		t.Fatal(err)
	}
	if reusedConfig.CustomerDisplayName != "" || strings.Contains(string(reusedOutput), "Cepheus") ||
		reusedConfig.Styling["splashBackgroundStart"] != defaultDesktopStyling["splashBackgroundStart"] ||
		reusedConfig.Window["background"] != defaultDesktopStyling["splashBackgroundStart"] ||
		reusedConfig.Features["splash"] != true {
		t.Fatalf("reused scenario leaked presentation: %#v", reusedConfig)
	}

	fresh := cloneDesktopConfigForExecution(config)
	freshOutput := run("fresh", fresh)
	freshStatus, _ := builds.Get("fresh")
	if !bytes.Equal(reusedOutput, freshOutput) ||
		reusedStatus.Artifacts["derived_config_sha256"] != freshStatus.Artifacts["derived_config_sha256"] ||
		reusedStatus.Artifacts["desktop_customization_sha256"] != freshStatus.Artifacts["desktop_customization_sha256"] {
		t.Fatalf("reused output differs from fresh same-destination identity:\nreused=%s\nfresh=%s", reusedOutput, freshOutput)
	}
	if reusedStatus.Artifacts["desktop_customization_sha256"] != "" {
		t.Fatalf("unrelated scenario carried customization digest: %#v", reusedStatus.Artifacts)
	}

	explicit := &DesktopConfig{
		ScenarioName: "branded", AppName: "branded", AppDisplayName: "Branded",
		AppID: "com.example.branded", Version: "1.0.0", OutputPath: output,
		CustomerDisplayName: "  Orion  ",
	}
	explicitOutput := run("explicit", explicit)
	var explicitConfig DesktopConfig
	if err := json.Unmarshal(explicitOutput, &explicitConfig); err != nil {
		t.Fatal(err)
	}
	if explicitConfig.CustomerDisplayName != "Orion" || explicit.CustomerDisplayName != "  Orion  " {
		t.Fatalf("explicit display name changed: derived=%q caller=%q", explicitConfig.CustomerDisplayName, explicit.CustomerDisplayName)
	}
}
