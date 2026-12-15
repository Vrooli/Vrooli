package ops

import (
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

	layered := h.layeredCommands()
	if len(layered) != 2 || layered[0].Name != "composite" || layered[1].Name != "parallax" {
		t.Errorf("layered command surface = %+v, want composite and parallax", layered)
	}
}

// TestFlagDescriptionsCoverGeneratedFlags keeps `--help` complete. The flag set
// is generated from the wire contract, so a new parameter would otherwise reach
// the CLI undocumented.
func TestFlagDescriptionsCoverGeneratedFlags(t *testing.T) {
	for _, spec := range generatedRunSpecs {
		for _, f := range spec.Flags {
			if flagDescriptions[f.Name] == "" {
				t.Errorf("operation %q flag --%s has no description", spec.Op, f.Name)
			}
		}
	}
}

// TestBuildParamsBindsFlagsToWireFields drives the descriptor-driven binder for
// three shapes — plain scalars, booleans and doubles, and repeated values — so a
// wrong flag→field binding fails here rather than as a rejected render.
func TestBuildParamsBindsFlagsToWireFields(t *testing.T) {
	resize := specFor(t, "resize")
	params, err := buildParams(resize, cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema:    resizeArgs(resize),
		Flags:     map[string]string{"width": "640", "height": "480", "fit": "fill"},
		BoolFlags: map[string]bool{},
	}))
	if err != nil {
		t.Fatalf("buildParams(resize): %v", err)
	}
	got := params.GetResize()
	if got == nil {
		t.Fatalf("resize params are unset: %s", params)
	}
	if got.GetWidth() != 640 || got.GetHeight() != 480 || got.GetFit() != "fill" {
		t.Errorf("resize params = %v, want width=640 height=480 fit=fill", got)
	}

	canny := specFor(t, "canny")
	params, err = buildParams(canny, cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema:    resizeArgs(canny),
		Flags:     map[string]string{"amount": "1.5", "high-threshold": "200"},
		BoolFlags: map[string]bool{},
	}))
	if err != nil {
		t.Fatalf("buildParams(canny): %v", err)
	}
	if got := params.GetCanny(); got == nil || got.GetAmount() != 1.5 || got.GetHighThreshold() != 200 {
		t.Errorf("canny params = %v, want amount=1.5 high_threshold=200", got)
	}

	vectorize := specFor(t, "vectorize")
	params, err = buildParams(vectorize, cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema:    resizeArgs(vectorize),
		Flags:     map[string]string{"colors": "6", "smoothing": ""},
		FlagLists: map[string][]string{"keep-colors": {"#ffffff", "#22d3ee"}},
		BoolFlags: map[string]bool{"smoothing": true},
	}))
	if err != nil {
		t.Fatalf("buildParams(vectorize): %v", err)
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

// resizeArgs builds the ArgSchema a spec's command declares, so the test context
// resolves flags exactly as the parser would.
func resizeArgs(spec runSpec) cliapp.ArgSchema {
	flags := make([]cliapp.Flag, 0, len(spec.Flags))
	for _, f := range spec.Flags {
		flags = append(flags, flagConnector(f))
	}
	return cliapp.ArgSchema{Positionals: []cliapp.Positional{inputArg()}, Flags: flags}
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
