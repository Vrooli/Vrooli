package ops

import (
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

// TestRunFamilyHandlesGeneratedSpecs checks the production manifest dispatcher
// resolves every generated operation; the manifest owns the command names.
func TestRunFamilyHandlesGeneratedSpecs(t *testing.T) {
	h := newHandlers(nil)
	for _, spec := range generatedRunSpecs {
		if handler, ok := h.runFamily(spec.Op); !ok || handler == nil {
			t.Errorf("generated operation %q has no CLI handler", spec.Op)
		}
	}
	if handler, ok := h.runFamily("not-an-operation"); ok || handler != nil {
		t.Error("unknown operation unexpectedly resolved to a CLI handler")
	}

	g, err := Register(nil, readManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"composite", "parallax"} {
		found := false
		for _, cmd := range g.Subcommands {
			if cmd.Name == name && cmd.RunCtx != nil {
				found = true
			}
		}
		if !found {
			t.Errorf("no layered command %s", name)
		}
	}
}

// Use the installed CLI's public argument declarations.
func TestFlagDescriptionsCoverGeneratedFlags(t *testing.T) {
	group, err := Register(nil, readManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range group.Subcommands {
		for _, flag := range command.Args.Flags {
			if flag.Description == "" {
				t.Errorf("%s --%s has no help", command.Name, flag.Name)
			}
		}
	}
}

// TestBuildParamsBindsFlagsToWireFields drives the descriptor-driven binder for
// three shapes — plain scalars, booleans and doubles, and repeated values — so a
// wrong flag→field binding fails here rather than as a rejected render.
func TestBuildParamsBindsFlagsToWireFields(t *testing.T) {
	resize := specFor(t, "resize")
	params, err := readWire(t, resize, cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema:    commandArgs(t, resize),
		Flags:     map[string]string{"width": "640", "height": "480", "fit": "fill"},
		BoolFlags: map[string]bool{},
	}))
	if err != nil {
		t.Fatalf("readWire(t, resize): %v", err)
	}
	got := params.GetResize()
	if got == nil {
		t.Fatalf("resize params are unset: %s", params)
	}
	if got.GetWidth() != 640 || got.GetHeight() != 480 || got.GetFit() != "fill" {
		t.Errorf("resize params = %v, want width=640 height=480 fit=fill", got)
	}

	canny := specFor(t, "canny")
	params, err = readWire(t, canny, cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema:    commandArgs(t, canny),
		Flags:     map[string]string{"amount": "1.5", "high-threshold": "200"},
		BoolFlags: map[string]bool{},
	}))
	if err != nil {
		t.Fatalf("readWire(t, canny): %v", err)
	}
	if got := params.GetCanny(); got == nil || got.GetAmount() != 1.5 || got.GetHighThreshold() != 200 {
		t.Errorf("canny params = %v, want amount=1.5 high_threshold=200", got)
	}

	vectorize := specFor(t, "vectorize")
	params, err = readWire(t, vectorize, cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema:    commandArgs(t, vectorize),
		Flags:     map[string]string{"colors": "6", "smoothing": ""},
		FlagLists: map[string][]string{"keep-colors": {"#ffffff", "#22d3ee"}},
		BoolFlags: map[string]bool{"smoothing": true},
	}))
	if err != nil {
		t.Fatalf("readWire(t, vectorize): %v", err)
	}
	vec := params.GetVectorize()
	if vec == nil {
		t.Fatalf("vectorize params are unset: %s", params)
	}
	if vec.GetColors() != 6 || !vec.GetSmoothing() {
		t.Errorf("vectorize params = %v, want colors=6 smoothing=true", vec)
	}
	if want := []string{"#ffffff", "#22d3ee"}; len(vec.GetKeepColors()) != len(want) ||
		vec.GetKeepColors()[0] != want[0] || vec.GetKeepColors()[1] != want[1] {
		t.Errorf("vectorize keep_colors = %v, want %v", vec.GetKeepColors(), want)
	}
}

func specFor(t *testing.T, op string) runSpec {
	t.Helper()
	for _, spec := range generatedRunSpecs {
		if spec.Op == op {
			return spec
		}
	}
	t.Fatalf("no generated spec for %q", op)
	return runSpec{}
}

func commandArgs(t *testing.T, spec runSpec) cliapp.ArgSchema {
	t.Helper()
	group, err := Register(nil, readManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range group.Subcommands {
		if cmd.Name == strings.ReplaceAll(spec.Op, "_", "-") {
			return cmd.Args
		}
	}
	t.Fatalf("manifest missing %s", spec.Op)
	return cliapp.ArgSchema{}
}

func TestExtToFormat(t *testing.T) {
	cases := map[string]string{
		"out.png": "png", "out.JPG": "jpeg", "a/b.jpeg": "jpeg", "x.webp": "webp",
		"y.tif": "tiff", "z.avif": "avif", "n.bmp": "bmp", "g.gif": "gif",
		"noext": "", "x.heic": "", "x.svg": "",
	}
	for in, want := range cases {
		if got := extToFormat(in); got != want {
			t.Errorf("extToFormat(%q) = %q, want %q", in, got, want)
		}
	}
}

// Read actual request bytes through a caller's existing proto descriptor.
func readWire(t *testing.T, spec runSpec, ctx cliapp.RunContext) (*opsv1.OpParams, error) {
	t.Helper()
	data, err := buildParams(spec, ctx)
	if err != nil {
		return nil, err
	}
	var p opsv1.OpParams
	return &p, protojson.Unmarshal(data, &p)
}
