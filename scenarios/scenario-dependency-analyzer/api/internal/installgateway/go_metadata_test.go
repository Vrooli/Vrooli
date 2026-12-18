package installgateway

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/gomodreconcile"
)

func TestGoMetadataFailedPublicationKeepsExactInputsAndCleansCandidate(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "demo")
	root := fixture.Root
	const pkg = "github.com/vrooli/vrooli/packages/zero"
	const mod = "module demo/api\n\ngo 1.25.0\n"
	const sum = "// captured lock bytes\n"
	mkSurface(t, root, "demo", "api", map[string]string{
		"go.mod": mod, "go.sum": sum,
		"main.go": "package main\nimport _ \"" + pkg + "\"\nfunc main(){}\n",
	})
	owner := filepath.Join(root, "packages", "zero")
	if err := os.MkdirAll(owner, 0755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"go.mod": "module " + pkg + "\n\ngo 1.25.0\n", "one.go": "package zero\nimport _ \"os\"\n"} {
		if err := os.WriteFile(filepath.Join(owner, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Resolve(root, "demo", "api", "go", pkg, "v0.0.0")
	if err != nil {
		t.Fatal(err)
	}
	r.LockOnly = true
	ctx := context.Background()
	plan, err := PlanDiskAdmission(ctx, r)
	if err != nil || plan.GoMetadataStage == nil {
		t.Fatalf("preview %v %v", plan, err)
	}
	fail := errors.New("simulated rename failure")
	called := false
	_, err = plan.GoMetadataStage.publish(ctx, r, func(from, to string) error {
		called = true
		if filepath.Dir(from) != r.SurfaceRoot || to != r.ManifestPath {
			t.Fatalf("bad publication endpoints: %q %q", from, to)
		}
		if data, err := os.ReadFile(from); err != nil || !bytes.Contains(data, []byte(pkg+" v0.0.0")) {
			t.Fatalf("bad private candidate: %q, %v", data, err)
		}
		return fail
	})
	if !called || !errors.Is(err, fail) || errors.Is(err, ErrGoMetadataCleanup) {
		t.Fatalf("publication=%v called=%t", err, called)
	}
	for name, want := range map[string]string{"go.mod": mod, "go.sum": sum} {
		data, err := os.ReadFile(filepath.Join(r.SurfaceRoot, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", name, data, err)
		}
	}
	left, err := filepath.Glob(filepath.Join(r.SurfaceRoot, ".sda-go-mod-*"))
	if err != nil || len(left) != 0 {
		t.Fatalf("scratch residue: %v, %v", left, err)
	}
	for _, input := range []string{r.ManifestPath, filepath.Join(r.SurfaceRoot, "go.sum"), filepath.Join(owner, "one.go")} {
		t.Run("concurrent_"+filepath.Base(input), func(t *testing.T) {
			original, err := os.ReadFile(input)
			if err != nil {
				t.Fatal(err)
			}
			external := append(append([]byte(nil), original...), []byte("// independent change\n")...)
			if err := os.WriteFile(input, external, 0644); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(input, original, 0644); err != nil {
					t.Fatal(err)
				}
			})
			_, err = plan.GoMetadataStage.publish(ctx, r, func(string, string) error {
				t.Fatal("stale candidate attempted publication")
				return nil
			})
			if !errors.Is(err, gomodreconcile.ErrConcurrentEdit) {
				t.Fatalf("stale proof error = %v", err)
			}
			got, err := os.ReadFile(input)
			if err != nil || !bytes.Equal(got, external) {
				t.Fatalf("independent input was not preserved: %q %v", got, err)
			}
		})
	}
	// Platform-specific or test file imports participate in the source proof, even
	// when Go's current default target would leave them outside its graph.
	if err := os.WriteFile(filepath.Join(owner, "one_windows_test.go"), []byte("package zero\nimport _ \"github.com/example/unknown\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	refused, err := PlanDiskAdmission(ctx, r)
	if err != nil || refused.Unsupported == "" || refused.GoMetadataStage != nil {
		t.Fatalf("unknown graph accepted: %v %v", refused, err)
	}
}
