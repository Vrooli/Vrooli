package generation

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWriteConfigFileIsolatesConcurrentCallsSharingBuildID(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	builds := newMockBuildStore()
	builds.Create("shared-id")
	service := NewService(WithBuildStore(builds))

	foreign := filepath.Join(os.TempDir(), "desktop-config-shared-id.json")
	if err := os.WriteFile(foreign, []byte("foreign-owned"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(foreign) })

	configs := []*DesktopConfig{
		{AppName: "first", Features: map[string]interface{}{"call": "first"}},
		{AppName: "second", Features: map[string]interface{}{"call": "second"}},
	}
	paths := make([]string, len(configs))
	errs := make([]error, len(configs))
	var wg sync.WaitGroup
	for i := range configs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paths[i], errs[i] = service.writeConfigFile("shared-id", configs[i])
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("write config %d: %v", i, err)
		}
		t.Cleanup(func() { _ = os.Remove(paths[i]) })
	}
	if paths[0] == paths[1] {
		t.Fatalf("concurrent calls reused config path %q", paths[0])
	}
	for i, path := range paths {
		if filepath.Dir(path) != os.TempDir() || !filepath.IsLocal(filepath.Base(path)) || strings.Contains(filepath.Base(path), "shared-id") {
			t.Fatalf("config %d escaped isolated temporary naming: %q", i, path)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("config %d mode = %v, %v; want 0600", i, info, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var decoded DesktopConfig
		if err := json.Unmarshal(data, &decoded); err != nil || decoded.AppName != configs[i].AppName {
			t.Fatalf("config %d content = %s, %v", i, data, err)
		}
	}
	if err := os.Remove(paths[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths[1]); err != nil {
		t.Fatalf("removing one config affected the other: %v", err)
	}
	if err := os.Remove(paths[1]); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "foreign-owned" {
		t.Fatalf("foreign predictable config path changed: %q, %v", data, err)
	}
}

func TestWriteConfigFileMarshalFailureLeavesNoPartialFile(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	builds := newMockBuildStore()
	builds.Create("broken")
	service := NewService(WithBuildStore(builds))
	_, err := service.writeConfigFile("broken", &DesktopConfig{Features: map[string]interface{}{"bad": make(chan int)}})
	if err == nil {
		t.Fatal("expected marshal failure")
	}
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("marshal failure left partial files: %v", entries)
	}
	status, _ := builds.Get("broken")
	if status.Status != "failed" || !strings.Contains(strings.Join(status.ErrorLog, "\n"), "Failed to marshal config") {
		t.Fatalf("marshal failure not preserved in build status: %#v", status)
	}
}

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
