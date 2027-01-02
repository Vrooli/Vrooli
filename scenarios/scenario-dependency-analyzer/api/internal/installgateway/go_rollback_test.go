package installgateway

import (
	"context"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalGoInstallRestoresInputsBeforeReplaceSeeding(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "demo")
	root := fixture.Root
	const manifest = "module github.com/vrooli/vrooli/scenarios/demo/api\n\ngo 1.25.0\n"
	const library = "github.com/vrooli/vrooli/packages/golib"
	const checksum = "// original lock bytes\n"
	mkSurface(t, root, "demo", "api", map[string]string{"go.mod": manifest, "go.sum": checksum})
	dir := filepath.Join(root, "packages", "golib")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+library+"\n\ngo 1.25.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/vrooli/vrooli\n\ngo 1.25.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	r, err := Resolve(root, "demo", "api", "go", library, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	// Real Go performs pre-seeding. The controlled main command verifies that
	// it ran, then hands the gateway a failed child after touching the lock.
	r.Argv = []string{"sh", "-c", "grep -q '^replace .*golib' go.mod || exit 12; echo seed-observed; echo changed >go.sum; exit 19"}
	output, installErr := (ExecInstaller{}).Install(context.Background(), r)
	if installErr == nil || !strings.Contains(output, "seed-observed") {
		t.Fatalf("output=%q err=%v", output, installErr)
	}
	for file, want := range map[string]string{"go.mod": manifest, "go.sum": checksum} {
		got, err := os.ReadFile(filepath.Join(r.SurfaceRoot, file))
		if err != nil || string(got) != want {
			t.Errorf("%s retained attempted changes despite %v: %q, read error %v", file, installErr, got, err)
		}
	}
}

func TestGoInstallRefusesAnUnsnapshottableLockfile(t *testing.T) {
	dir := t.TempDir()
	const manifest = "module example.com/test\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "go.sum"), 0755); err != nil {
		t.Fatal(err)
	}
	_, err := (ExecInstaller{}).Install(context.Background(), Resolution{
		PackageManager: "go", SurfaceRoot: dir,
		Argv: []string{"sh", "-c", "echo changed >go.mod"},
	})
	if err == nil || !strings.Contains(err.Error(), "snapshot") {
		t.Fatalf("want snapshot refusal, got %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || string(got) != manifest {
		t.Fatalf("manifest = %q, %v", got, err)
	}
}
