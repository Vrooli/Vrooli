//go:build desktop_integration

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	runtimeManifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"

	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/bundle"
	"scenario-to-desktop-api/generation"
	"scenario-to-desktop-api/pipeline"
	"scenario-to-desktop-api/preflight"
)

// TestIsolatedDesktopJourney starts the extracted bundle through the same
// supervisor as the installer and runs the scenario's own contract via its UI.
func TestIsolatedDesktopJourney(t *testing.T) {
	manifest, probe := os.Getenv("DESKTOP_TEST_MANIFEST"), os.Getenv("DESKTOP_TEST_PROBE")
	if manifest == "" || probe == "" {
		t.Skip("set DESKTOP_TEST_MANIFEST and DESKTOP_TEST_PROBE for a local package")
	}
	svc := preflight.NewService()
	resp, err := svc.RunBundlePreflight(preflight.Request{BundleManifestPath: manifest, StartServices: true, TimeoutSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := svc.RunBundlePreflight(preflight.Request{BundleManifestPath: manifest, SessionStop: true, SessionID: resp.SessionID}); err != nil {
			t.Error(err)
		}
	}()
	port := resp.Ports["ui"]["ui"]
	if resp.Ready == nil || !resp.Ready.Ready || port == 0 || resp.Runtime == nil || !filepath.IsAbs(resp.Runtime.AppDataDir) {
		t.Fatalf("UI unavailable: errors %v ports %v", resp.Errors, resp.Ports)
	}
	cmd := exec.CommandContext(t.Context(), probe, "-test.run=^TestPackagedDesktop$", "-test.v")
	cmd.Env = append(os.Environ(), "DESKTOP_TEST_URL=http://127.0.0.1:"+strconv.Itoa(port), "DESKTOP_TEST_DATA="+resp.Runtime.AppDataDir)
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil || !strings.Contains(string(output), "--- PASS: TestPackagedDesktop") {
		t.Fatalf("packaged desktop probe did not pass: %v", err)
	}
}

// TestIsolatedDesktopBuild exercises the production stages against a freshly
// staged source tree and an explicit bundle manifest. It never contacts the
// live deployment manager, persists a profile, signs, publishes or deploys.
func TestIsolatedDesktopBuild(t *testing.T) {
	app := os.Getenv("DESKTOP_TEST_APP")
	if app == "" {
		t.Skip("set DESKTOP_TEST_APP to a staged scenario directory")
	}
	root := filepath.Dir(filepath.Dir(app))
	if !filepath.IsAbs(app) || filepath.Base(filepath.Dir(app)) != "scenarios" {
		t.Fatal("expected an isolated <root>/scenarios/<name>")
	}
	if _, err := os.Stat(filepath.Join(app, "platforms")); !os.IsNotExist(err) {
		t.Fatal("use fresh staging with no platforms directory")
	}
	targets := strings.Split(os.Getenv("DESKTOP_TEST_TARGETS"), ",")
	manifest := filepath.Join(app, "bundle.json")
	m, err := runtimeManifest.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		goos, goarch, _ := strings.Cut(target, "-")
		if err := m.Validate(goos, goarch); err != nil {
			t.Fatal(target, err)
		}
	}
	input := &pipeline.StageInput{PipelineID: uuid.NewString(), ScenarioPath: app, Config: &pipeline.PipelineConfig{
		ScenarioName: filepath.Base(app), Platforms: targets, DeploymentMode: "bundled", ArtifactTrustMode: "development-local",
		LocationMode: "proper", BundleManifestPath: manifest, UpdateConfig: &generation.UpdateConfig{Provider: "none"},
	}}
	t.Logf("Isolated build %s for %v", input.PipelineID, targets)
	store := build.NewStore()
	adapter := &generationBuildStoreAdapter{store: store}
	templates, err := filepath.Abs("../templates")
	if err != nil {
		t.Fatal(err)
	}
	generator := generation.NewService(generation.WithVrooliRoot(root), generation.WithTemplateDir(templates), generation.WithBuildStore(adapter))
	analyzer := generation.NewAnalyzer(root)
	stages := []pipeline.Stage{
		pipeline.NewResolveDeploymentStage(),
		pipeline.NewBundleStage(pipeline.WithBundlePackager(bundle.NewPackager())),
		pipeline.NewPreflightStage(pipeline.WithPreflightService(preflight.NewService()), pipeline.WithBundleabilityChecker(analyzer)),
		pipeline.NewGenerateStage(pipeline.WithGenerateService(generator), pipeline.WithGenerateBuildStore(adapter), pipeline.WithScenarioAnalyzer(analyzer)),
		pipeline.NewBuildStage(pipeline.WithBuildService(build.NewService(build.WithStore(store))), pipeline.WithBuildStore(store)),
	}
	for _, stage := range stages {
		t.Log("Starting", stage.Name())
		result := stage.Execute(t.Context(), input)
		t.Log(strings.Join(result.Logs, "\n"))
		if result.Status == pipeline.StatusSkipped && stage.Name() == pipeline.StagePreflight && pipeline.ShouldDeferPreflightForTarget(input.Config) {
			continue
		}
		if result.Status != pipeline.StatusCompleted {
			t.Fatalf("%s %s %s", stage.Name(), result.Status, result.Error)
		}
	}
	for _, target := range targets {
		row := input.BuildResult.PlatformResults[target]
		if row == nil || row.Status != "ready" || row.Artifact == "" {
			t.Fatalf("missing installer for %s: %+v", target, row)
		}
	}
}
