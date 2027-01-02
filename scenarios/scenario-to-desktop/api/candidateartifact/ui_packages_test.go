package candidateartifact

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type pinnedUIRunner struct {
	root     string
	commands []string
}

func (r *pinnedUIRunner) Run(_ context.Context, root, dir string, args ...string) ([]byte, error) {
	cmd := strings.Join(args, " ")
	r.commands = append(r.commands, filepath.Base(dir)+" "+cmd)
	if r.root != root {
		return nil, fmt.Errorf("runner used %q instead of snapshot", root)
	}
	if filepath.Base(dir) != "ui" && filepath.Dir(dir) != filepath.Join(root, "packages") {
		return nil, fmt.Errorf("wrong package root %s", dir)
	}
	switch cmd {
	case "pnpm --version":
		return []byte("10.34.9"), nil
	case "pnpm run build":
		return nil, os.Mkdir(filepath.Join(dir, "dist"), 0700)
	}
	return nil, nil
}

func TestCandidatePinnedUIBuildsSharedPackagesInSnapshot(t *testing.T) {
	root := t.TempDir()
	write := func(name, value string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("scenarios/"+LPBSScenario+"/ui/package.json", `{"packageManager":"pnpm@10.34.9+sha512.test","dependencies":{"ui":"file:../../../packages/react-component-library","selectors":"file:../../../packages/ui-selectors","proto":"file:../../../packages/proto/gen/typescript"},"devDependencies":{"other":"file:../../../packages/ui-selectors"}}`)
	write("packages/proto/gen/typescript/package.json", "{}")
	write("packages/react-component-library/.vrooli/package.json", `{"package":{"name":"react-component-library","lifecycle":{"requires":["audio-capture-browser"],"build":[{"run":["pnpm","build","--runtime"]}]}}}`)
	write("packages/audio-capture-browser/.vrooli/package.json", `{"package":{"name":"audio-capture-browser","lifecycle":{"build":[{"run":["pnpm","install","--frozen-lockfile","--ignore-workspace"]},{"run":["pnpm","build"]}]}}}`)
	write("packages/ui-selectors/.vrooli/package.json", `{"package":{"name":"ui-selectors","lifecycle":{"build":[{"run":["node","scripts/build.mjs"]}]}}}`)
	runner := &pinnedUIRunner{root: root}
	builder := PinnedUIBuilder{Runner: runner}
	app := filepath.Join(root, "scenarios", LPBSScenario)
	if err := builder.Build(t.Context(), app); err == nil || len(runner.commands) != 0 {
		t.Fatalf("started shared builds before validating desktop icon: %v", err)
	}
	icon := image.NewRGBA(image.Rect(0, 0, 512, 512))
	icon.Set(10, 10, color.White)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, icon); err != nil {
		t.Fatal(err)
	}
	write("scenarios/"+LPBSScenario+"/platforms/electron/assets/icon.png", encoded.String())
	if err := builder.Build(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	want := []string{"ui pnpm --version", "audio-capture-browser pnpm install --frozen-lockfile --ignore-workspace", "audio-capture-browser pnpm build", "react-component-library pnpm build --runtime", "ui-selectors node scripts/build.mjs", "ui pnpm install --frozen-lockfile", "ui pnpm run build"}
	if !reflect.DeepEqual(runner.commands, want) {
		t.Fatalf("unexpected build order %q", runner.commands)
	}
	if _, err := (ExecCommandRunner{}).Run(t.Context(), root, t.TempDir(), "pnpm", "--version"); err == nil || !strings.Contains(err.Error(), "outside the pinned source") {
		t.Errorf("external package directory = %v", err)
	}
}
