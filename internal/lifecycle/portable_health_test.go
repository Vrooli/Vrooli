package lifecycle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestPortlessWorkerReadinessBoundToRuntimeLaunch(t *testing.T) {
	r := &Runner{Home: t.TempDir()}
	worker := scenario.Component{Role: "worker", Run: scenario.ComponentRun{Argv: []string{"transform"}}}
	item := scenario.Scenario{Slug: "export", Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{"transform": worker}}}
	view := registryRuntimeView{Authoritative: true, Instance: scenarioruntime.Instance{InstanceID: "selected", Generation: 2}}
	id, err := process.Incarnation(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	record := process.Record{PID: os.Getpid(), Step: "start-transform", Generation: "launch", RuntimeInstanceID: "selected", RuntimeGeneration: 2, Incarnation: id}
	env := map[string]string{runtimeRegistryInstanceEnv: "selected", runtimeRegistryGenerationEnv: "2"}
	for _, tc := range []struct {
		name   string
		mutate func(*process.Record)
	}{
		{"current", nil},
		{"previous generation", func(rec *process.Record) { rec.RuntimeGeneration-- }},
		{"other instance", func(rec *process.Record) { rec.RuntimeInstanceID = "old" }},
		{"recycled pid", func(rec *process.Record) { rec.Incarnation = "old" }},
		{"missing launch", func(rec *process.Record) { rec.Generation = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := record
			if tc.mutate != nil {
				tc.mutate(&candidate)
			}
			if err := process.WriteScenarioRecord(r.Home, item.Slug, candidate.Step, candidate); err != nil {
				t.Fatal(err)
			}
			current := tc.mutate == nil
			if err := r.checkComponentReadinessNamed(item.Slug, item.Manifest, "transform", worker, env); (err == nil) != current {
				t.Fatalf("startup err=%v current=%v", err, current)
			}
			if got := r.registryRuntimeServingHealthy(t.Context(), item, view, false); got != current {
				t.Fatalf("reuse=%v current=%v", got, current)
			}
			if r.registryRuntimeServingHealthy(t.Context(), item, view, true) {
				t.Fatal("liveness accepted as served identity")
			}
		})
	}
}

func TestRestartRejectsUnknownArtifactCheckBeforeStopping(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	m := lifecycleFixtureManifest("alpha")
	c := m.Components["api"]
	c.Run.ArtifactHealthCheck = "unknown"
	m.Components["api"] = c
	writeLifecycleFixtureManifest(t, root, m)
	r := newLifecycleRunnerForTest(t, root, home, nil)
	if err := r.prepareRestartBeforeStop("alpha", &StartOptions{}); err == nil || !strings.Contains(err.Error(), "artifact health before replacement") {
		t.Fatalf("invalid replacement accepted: %v", err)
	}
}

func TestPortlessWorkerRunnerJourney(t *testing.T) {
	root, home := filepath.Join(t.TempDir(), "portable project"), filepath.Join(t.TempDir(), "clean home")
	const slug = "batch-transform"
	m := lifecycleFixtureManifest(slug)
	m.Ports = nil
	m.Lifecycle.Health = nil
	m.Components = map[string]scenario.Component{
		"transform": {Role: "worker", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "engine", Output: "engine/transform"}, Run: scenario.ComponentRun{Argv: []string{"{{bin.transform}}"}}},
	}
	writeLifecycleFixtureManifest(t, root, m)
	dir := filepath.Join(root, "scenarios", slug, "engine")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"go.mod": "module transform\n\ngo 1.25.0\n", "main.go": "package main\nimport \"time\"\nfunc main(){time.Sleep(time.Minute)}\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := newLifecycleRunnerForTest(t, root, home, nil)
	cleanupRunner(t, r, slug, StopOptions{})
	if _, err := r.Start(slug, StartOptions{}); err != nil {
		t.Fatal(err)
	}
	pid := liveScenarioPID(t, home, slug)
	if _, err := r.Start(slug, StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := liveScenarioPID(t, home, slug); got != pid {
		t.Fatalf("replaced worker %d with %d", pid, got)
	}
	if err := r.Stop(slug, StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if process.IsPIDRunning(pid) {
		t.Fatalf("worker %d survived stop", pid)
	}
}

func TestWorkersShareOneProcessScanPerReadinessPass(t *testing.T) {
	var scans int
	r := &Runner{deps: lifecycleDeps{readScenarioRecords: func(home, slug string) ([]process.Record, error) {
		scans++
		return []process.Record{{Step: "start-render", PID: os.Getpid()}, {Step: "start-encode", PID: os.Getpid()}}, nil
	}}}
	item := scenario.Scenario{Slug: "media", Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{"render": {}, "encode": {}}}}
	for pass := 1; pass <= 2; pass++ {
		if err := r.awaitScenarioReadiness(t.Context(), item, nil); err != nil {
			t.Fatal(err)
		}
		if scans != pass {
			t.Fatalf("pass %d used %d cumulative process scans", pass, scans)
		}
	}
}
