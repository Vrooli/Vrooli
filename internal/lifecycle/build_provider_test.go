package lifecycle

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/scenario"
)

func multiOutputFixture(t testing.TB) (string, scenario.Component) {
	t.Helper()
	root := t.TempDir()
	for path, body := range map[string]string{
		"worker/go.mod":        "module example.com/worker\n\ngo 1.24\n",
		"worker/main.go":       "package main\nfunc main(){}\n",
		"worker/check/main.go": "package main\nfunc main(){}\n",
	} {
		name := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root, scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "worker", Entry: ".", Output: "worker/run", Outputs: []scenario.ComponentBuildOutput{{Entry: "./check", Output: "worker/validate"}}}}
}

func BenchmarkWarmMultiOutputFreshness(b *testing.B) {
	root, c := multiOutputFixture(b)
	item := scenario.Scenario{Path: root, Slug: "fixture"}
	deps := defaultHostProbeDeps()
	check := func() {
		arts, err := componentFreshnessArtifactsForItemWithBuildEnv(context.Background(), root, item, "worker", c, deps, nil)
		if err != nil || len(arts) != 2 {
			b.Fatalf("artifacts %d error %v", len(arts), err)
		}
	}
	check()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		check()
	}
}
