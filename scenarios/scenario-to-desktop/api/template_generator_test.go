package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-desktop-api/generation"
)

func TestTemplateGeneratorInterpolatesPlaceholders(t *testing.T) {
	// [REQ:STD-TEMPLATE-BASIC] [REQ:STD-E2E-GENERATION]
	// [REQ:STD-NATIVE-MENUS] [REQ:STD-NATIVE-NOTIFICATIONS]
	// [REQ:SCENARIO-P0-007]
	cleanup := setupTestLogger()
	defer cleanup()

	tempDir := t.TempDir()
	outputDir := filepath.Join(tempDir, "desktop-output")

	config := &generation.DesktopConfig{
		AppName:          "test-scenario",
		AppDisplayName:   "Test Scenario",
		AppDescription:   "Integration test",
		Version:          "1.0.0",
		Author:           "Test",
		License:          "MIT",
		AppID:            "com.vrooli.test",
		Framework:        "electron",
		TemplateType:     "basic",
		OutputPath:       outputDir,
		ServerType:       "external",
		ServerPath:       "https://example.com/apps/test/",
		APIEndpoint:      "https://example.com/apps/test/api",
		DeploymentMode:   "external-server",
		ScenarioName:     "test-scenario",
		AutoManageVrooli: true,
		VrooliBinaryPath: "vrooli",
		Features:         map[string]interface{}{},
		Window:           map[string]interface{}{},
		Platforms:        []string{"win"},
	}

	payload, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("failed to marshal config: %v", err)
	}

	configPath := filepath.Join(tempDir, "config.json")
	if err := os.WriteFile(configPath, payload, 0o644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	generatorPath := filepath.Clean(filepath.Join("..", "templates", "build-tools", "dist", "template-generator.js"))
	cmd := exec.Command("node", generatorPath, configPath)
	cmd.Env = append(os.Environ(), "SKIP_DESKTOP_DEPENDENCY_INSTALL=1")

	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("template generator failed: %v\n%s", err, string(output))
	}

	mainContentBytes, err := os.ReadFile(filepath.Join(outputDir, "src", "main.ts"))
	if err != nil {
		t.Fatalf("failed to read generated main.ts: %v", err)
	}
	mainContent := string(mainContentBytes)
	assertGeneratedFilesAreHonest(t, outputDir)

	if strings.Contains(mainContent, "{{") {
		t.Fatalf("generated main.ts still contains template tokens: %s", mainContent)
	}
	if !strings.Contains(mainContent, `DEPLOYMENT_MODE: "external-server"`) {
		t.Fatalf("deployment mode placeholder missing from generated file: %s", mainContent)
	}
	if !strings.Contains(mainContent, `SCENARIO_NAME: "test-scenario"`) {
		t.Fatalf("scenario name placeholder missing from generated file")
	}
	if !strings.Contains(mainContent, "createDesktopUpdater({") || !strings.Contains(mainContent, "getUpdater: () => autoUpdater") || !strings.Contains(mainContent, "desktopUpdater.beforeQuit(event)") {
		t.Fatal("generated main.ts must route updates and normal quit through the desktop updater")
	}
	if !strings.Contains(mainContent, "createUpdateReceiptHandlers({") {
		t.Fatal("generated main.ts does not bind the release receipt owner")
	}
	receiptBytes, err := os.ReadFile(filepath.Join(outputDir, "src", "storage", "update-receipt.ts"))
	if err != nil {
		t.Fatalf("failed to read generated update receipt handler: %v", err)
	}
	receipts := string(receiptBytes)
	if !strings.Contains(receipts, "DEPLOYMENT_MANAGER_RECEIPT_TOKEN") {
		t.Fatal("generated release reporter does not use the receipt credential")
	}
	for _, source := range []string{mainContent, receipts} {
		if strings.Contains(source, "DEPLOYMENT_MANAGER_AUTH_TOKEN") || strings.Contains(source, "DEPLOYMENT_MANAGER_SERVICE_TOKEN") {
			t.Fatal("generated desktop must not consume an owner or publisher service credential")
		}
	}
	if !strings.Contains(receipts, "release-bound client update receipt configuration is incomplete") {
		t.Fatal("generated release reporter must fail closed for incomplete release-bound receipt reporting")
	}
	if !strings.Contains(receipts, "update_receipt_report_failed") {
		t.Fatal("generated release reporter must distinguish receipt transport failure from local persistence failure")
	}
	if !strings.Contains(mainContent, "await stopLaunchProfiler();\n    await shutdownRuntime();\n    app.quit();") || !strings.Contains(mainContent, "child.kill(\"SIGKILL\")") {
		t.Fatal("generated main.ts does not await bounded bundled-runtime shutdown before demo quit")
	}
}

func TestTemplateGeneratorInjectsBundledRuntimeConfig(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	tempDir := t.TempDir()
	outputDir := filepath.Join(tempDir, "desktop-output")

	manifestPath := filepath.Join(tempDir, "bundle.json")
	if err := os.WriteFile(manifestPath, []byte(`{"schema_version":"desktop.v0.1"}`), 0o644); err != nil {
		t.Fatalf("failed to write manifest: %v", err)
	}

	config := &generation.DesktopConfig{
		AppName:                  "bundled-scenario",
		AppDisplayName:           "Bundled Scenario",
		AppDescription:           "Bundled runtime test",
		Version:                  "2.0.0",
		Author:                   "Test",
		License:                  "MIT",
		AppID:                    "com.vrooli.bundled",
		Framework:                "electron",
		TemplateType:             "basic",
		OutputPath:               outputDir,
		ServerType:               "external",
		ServerPath:               "https://example.com/apps/bundled/",
		APIEndpoint:              "https://example.com/apps/bundled/api",
		DeploymentMode:           "bundled",
		ScenarioName:             "bundled-scenario",
		AutoManageVrooli:         false,
		VrooliBinaryPath:         "vrooli",
		Features:                 map[string]interface{}{},
		Window:                   map[string]interface{}{},
		Platforms:                []string{"win"},
		BundleManifestPath:       manifestPath,
		BundleRuntimeRoot:        "custom-bundle-root",
		BundleIPC:                &generation.BundleIPCConfig{Host: "10.0.0.5", Port: 49100, AuthTokenRel: "runtime/custom-token"},
		BundleUISvcID:            "ui-service",
		BundleUIPortName:         "ui-port",
		BundleTelemetryUploadURL: "https://telemetry.example.com/upload",
	}

	payload, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("failed to marshal config: %v", err)
	}

	configPath := filepath.Join(tempDir, "config.json")
	if err := os.WriteFile(configPath, payload, 0o644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	generatorPath := filepath.Clean(filepath.Join("..", "templates", "build-tools", "dist", "template-generator.js"))
	cmd := exec.Command("node", generatorPath, configPath)
	cmd.Env = append(os.Environ(), "SKIP_DESKTOP_DEPENDENCY_INSTALL=1")

	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("template generator failed: %v\n%s", err, string(output))
	}

	mainContentBytes, err := os.ReadFile(filepath.Join(outputDir, "src", "main.ts"))
	if err != nil {
		t.Fatalf("failed to read generated main.ts: %v", err)
	}
	mainContent := string(mainContentBytes)
	assertGeneratedFilesAreHonest(t, outputDir)

	if !strings.Contains(mainContent, `DEPLOYMENT_MODE: "bundled"`) {
		t.Fatalf("deployment mode placeholder missing from generated file: %s", mainContent)
	}
	if !strings.Contains(mainContent, `SUPPORTED: true`) {
		t.Fatalf("bundled runtime flag missing from generated file: %s", mainContent)
	}

	expectedSnippets := []string{
		`ROOT: "custom-bundle-root"`,
		`IPC_HOST: "10.0.0.5"`,
		`TOKEN_REL: "runtime/custom-token"`,
		`UI_SERVICE: "ui-service"`,
		`UI_PORT_NAME: "ui-port"`,
		`TELEMETRY_UPLOAD_URL: "https://telemetry.example.com/upload"`,
	}
	for _, snippet := range expectedSnippets {
		if !strings.Contains(mainContent, snippet) {
			t.Fatalf("expected bundled runtime snippet missing: %q", snippet)
		}
	}

	// The bundle manifest is the only IPC port declaration. Baking one into the
	// generated shell turned a manifest's "0 = allocate" into a fixed number, so
	// the shell must not carry a port constant at all.
	if strings.Contains(mainContent, "IPC_PORT") {
		t.Fatalf("generated shell must not bake an IPC port constant: %s", mainContent)
	}
}

func assertGeneratedFilesAreHonest(t *testing.T, root string) {
	t.Helper()
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(contents), "{{") {
			t.Errorf("generated file %s contains an unresolved template token", path)
		}
		if strings.HasSuffix(path, ".json") && !json.Valid(contents) {
			t.Errorf("generated JSON file %s is invalid", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan generated files: %v", err)
	}
}
