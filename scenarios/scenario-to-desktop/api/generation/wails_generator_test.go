package generation

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestWailsGeneratorConcurrentSameBuildIDKeepsSnapshotsIsolated(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	foreign := filepath.Join(os.TempDir(), "desktop-wails-template-shared-id")
	if err := os.MkdirAll(foreign, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(foreign, "sentinel")
	if err := os.WriteFile(sentinel, []byte("foreign-owned"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(foreign) })

	names := []string{"alpha-desktop", "beta-desktop"}
	roots := make([]string, len(names))
	uiDirs := make([]string, len(names))
	outputs := make([]string, len(names))
	for i, name := range names {
		root := t.TempDir()
		roots[i] = root
		scenarioRoot := filepath.Join(root, "scenarios", name)
		apiRoot := filepath.Join(scenarioRoot, "api")
		if err := os.MkdirAll(filepath.Join(apiRoot, "desktop"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(apiRoot, "go.mod"), []byte("module example.test/"+name+"/api\n\ngo 1.25.0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(apiRoot, "desktop", "embed.go"), []byte("package desktop\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		uiDirs[i] = filepath.Join(scenarioRoot, "ui", "dist")
		if err := os.MkdirAll(uiDirs[i], 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(uiDirs[i], "index.html"), []byte("<main>"+name+"</main>"), 0o644); err != nil {
			t.Fatal(err)
		}
		outputs[i] = filepath.Join(scenarioRoot, "platforms", WailsStrategyID)
	}

	var wg sync.WaitGroup
	statuses := make([]*BuildStatus, len(names))
	for i := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			store := newMockBuildStore()
			store.Create("shared-id")
			service := &DefaultService{vrooliRoot: roots[i], templateDir: filepath.Join("..", "..", "templates"), builds: store}
			service.runWailsProjectGenerator("shared-id", &DesktopConfig{
				ScenarioName: names[i], AppName: names[i], AppDisplayName: names[i], AppDescription: "fixture",
				ScenarioPath: uiDirs[i], OutputPath: outputs[i],
			})
			statuses[i], _ = store.Get("shared-id")
		}()
	}
	wg.Wait()
	for i, status := range statuses {
		if status == nil || status.Status != "ready" || status.Artifacts["template_snapshot_hash"] == "" {
			t.Fatalf("concurrent Wails generation %d status = %#v", i, status)
		}
		if _, err := os.Stat(filepath.Join(outputs[i], "main.go")); err != nil {
			t.Fatalf("concurrent Wails output %d missing: %v", i, err)
		}
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "foreign-owned" {
		t.Fatalf("foreign Wails snapshot path changed: %q, %v", data, err)
	}
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != filepath.Base(foreign) && strings.HasPrefix(entry.Name(), "desktop-wails-template-") {
			t.Fatalf("Wails snapshot retained: %s", entry.Name())
		}
	}
}

func TestWailsGeneratorCreatesInProcessProjectAndCopiesAssets(t *testing.T) {
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "hello-desktop")
	apiRoot := filepath.Join(scenarioRoot, "api")
	if err := os.MkdirAll(filepath.Join(apiRoot, "desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiRoot, "go.mod"), []byte("module example.test/hello/api\n\ngo 1.25.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiRoot, "desktop", "embed.go"), []byte("package desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	uiDist := filepath.Join(scenarioRoot, "ui", "dist")
	if err := os.MkdirAll(uiDist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiDist, "index.html"), []byte("<main>fixture</main>"), 0o644); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(scenarioRoot, "platforms", WailsStrategyID)
	store := newMockBuildStore()
	store.Create("wails-test")
	service := &DefaultService{vrooliRoot: root, templateDir: filepath.Join("..", "..", "templates"), builds: store}
	service.runWailsProjectGenerator("wails-test", &DesktopConfig{AppName: "hello-desktop", AppDisplayName: "Hello Desktop", AppDescription: "Embedded reference app", ScenarioPath: uiDist, OutputPath: output})
	status, ok := store.Get("wails-test")
	if !ok || status.Status != "ready" {
		t.Fatalf("generation status = %#v, want ready", status)
	}
	mainSource, err := os.ReadFile(filepath.Join(output, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"example.test/hello/api/desktop", "lifecycle.Start(ctx)", "application.AssetOptions{Handler: assetHandler}", "app.Window.NewWithOptions", "events.Common.WindowShow", "packaged-launch.v1", "/__s2d/launch-mark", "validRendererMark", "isAPIRequest(r)", "AppInteractiveSource: r.appInteractiveSource"} {
		if !strings.Contains(string(mainSource), expected) {
			t.Errorf("generated main.go missing %q", expected)
		}
	}
	if strings.Contains(string(mainSource), "net.Listen") || strings.Contains(string(mainSource), "http.ListenAndServe") {
		t.Fatal("Wails project must not create a TCP API listener")
	}
	goMod, err := os.ReadFile(filepath.Join(output, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(goMod), "replace example.test/hello/api => ../../api") {
		t.Fatalf("generated go.mod does not point at the scenario API: %s", goMod)
	}
	if _, err := os.Stat(filepath.Join(output, "assets", "index.html")); err != nil {
		t.Fatalf("expected copied UI asset: %v", err)
	}
	index, err := os.ReadFile(filepath.Join(output, "assets", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), `<script src="/__s2d/launch-observer.js"></script>`) {
		t.Fatalf("Wails UI entry point does not load the launch observer: %s", index)
	}
	observer, err := os.ReadFile(filepath.Join(output, "assets", "__s2d", "launch-observer.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"first-contentful-paint", "app-interactive", "500", "longtask", "__s2d/launch-mark"} {
		if !strings.Contains(string(observer), expected) {
			t.Errorf("Wails renderer observer missing %q", expected)
		}
	}
	taskfile, err := os.ReadFile(filepath.Join(output, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(taskfile), "production,{{.EXTRA_TAGS | default \"gtk3\"}}") || !strings.Contains(string(taskfile), "go build -tags") {
		t.Fatalf("Wails build task does not preserve the GTK3 build tag: %s", taskfile)
	}
	if _, err := os.Stat(filepath.Join(output, "build", "config.yml")); err != nil {
		t.Fatalf("expected Wails app config: %v", err)
	}
}

func TestWailsGeneratorCombinesDeclaredRuntimeHomeFlag(t *testing.T) {
	root := t.TempDir()
	working, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(working, "..", "..", "..", ".."))
	contract, err := os.ReadFile(filepath.Join(repoRoot, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), contract, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/repo\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"templates", "scenarios", "resources", "packages", "cmd", "internal"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	scenarioRoot := filepath.Join(root, "scenarios", "hello-desktop")
	apiRoot := filepath.Join(scenarioRoot, "api")
	if err := os.MkdirAll(filepath.Join(apiRoot, "desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiRoot, "go.mod"), []byte("module example.test/hello/api\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiRoot, "desktop", "embed.go"), []byte("package desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(scenarioRoot, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenarioRoot, ".vrooli", "runtime-release.json"), []byte(`{"version":1,"paths":["api"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	uiDist := filepath.Join(scenarioRoot, "ui", "dist")
	if err := os.MkdirAll(uiDist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uiDist, "index.html"), []byte("<main>fixture</main>"), 0o644); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(scenarioRoot, "platforms", WailsStrategyID)
	store := newMockBuildStore()
	store.Create("wails-home")
	service := &DefaultService{vrooliRoot: root, templateDir: filepath.Join("..", "..", "templates"), builds: store}
	service.runWailsProjectGenerator("wails-home", &DesktopConfig{AppName: "hello-desktop", ScenarioName: "hello-desktop", AppDisplayName: "Hello Desktop", AppDescription: "Embedded reference app", ScenarioPath: uiDist, OutputPath: output})
	status, ok := store.Get("wails-home")
	if !ok || status.Status != "ready" {
		t.Fatalf("generation status = %#v, want ready", status)
	}
	taskfile, err := os.ReadFile(filepath.Join(output, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	flag, err := repocontract.RuntimeHomeBuildFlag(root)
	if err != nil {
		t.Fatal(err)
	}
	content := string(taskfile)
	if strings.Count(content, "-ldflags") != 1 || !strings.Contains(content, `-ldflags="-w -s `+flag+`"`) {
		t.Fatalf("Wails build did not combine the declared runtime home flag: %s", content)
	}
}

func TestInstallWailsLaunchObserverPreservesPageAndIsIdempotent(t *testing.T) {
	assetsDir := t.TempDir()
	indexPath := filepath.Join(assetsDir, "index.html")
	index := `<!doctype html><html><head><title>Fixture</title></head><body><main>hello</main></body></html>`
	if err := os.WriteFile(indexPath, []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	templateRoot := filepath.Join("..", "..", "templates")
	for range 2 {
		if err := installWailsLaunchObserver(templateRoot, assetsDir); err != nil {
			t.Fatal(err)
		}
	}
	updated, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(updated), `<script src="/__s2d/launch-observer.js"></script>`) != 1 {
		t.Fatalf("launch observer injection is not idempotent: %s", updated)
	}
	for _, preserved := range []string{"<title>Fixture</title>", "<main>hello</main>"} {
		if !strings.Contains(string(updated), preserved) {
			t.Errorf("launch observer injection removed %q: %s", preserved, updated)
		}
	}
}

func TestWailsGeneratorRequiresEmbeddingContract(t *testing.T) {
	root := t.TempDir()
	apiRoot := filepath.Join(root, "scenarios", "fixture", "api")
	if err := os.MkdirAll(apiRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiRoot, "go.mod"), []byte("module example.test/fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := newMockBuildStore()
	store.Create("missing-embed")
	service := &DefaultService{vrooliRoot: root, builds: store}
	service.runWailsProjectGenerator("missing-embed", &DesktopConfig{AppName: "fixture", OutputPath: filepath.Join(root, "out")})
	status, _ := store.Get("missing-embed")
	if status.Status != "failed" || !strings.Contains(strings.Join(status.ErrorLog, "\n"), "api/desktop/embed.go") {
		t.Fatalf("missing embed contract status = %#v, want explicit failure", status)
	}
}
