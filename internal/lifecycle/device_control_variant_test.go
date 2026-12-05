package lifecycle

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/scenario"
)

func TestDeviceControlVariantArtifactsAreDisjointAndSelectedByRunArgv(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	scenarioRoot := filepath.Join(repoRoot, "scenarios", "device-control")
	manifestPath := filepath.Join(scenarioRoot, ".vrooli", "service.json")
	manifest, err := scenario.LoadServiceManifest(manifestPath)
	if err != nil {
		t.Fatalf("LoadServiceManifest(%s): %v", manifestPath, err)
	}
	item := scenario.Scenario{Slug: "device-control", Variant: "dc1-slice", Path: scenarioRoot, Manifest: manifest}

	if !variantOutputsAreDistinct(item, "live") {
		t.Fatal("Device Control does not prove that candidate outputs are staged and separate from live outputs")
	}

	for name, component := range manifest.Components {
		kind := strings.TrimSpace(component.Build.Kind)
		if kind == "" {
			continue
		}
		spec, ok := builderRegistry[kind]
		if !ok || spec.Reserved || !spec.StagedOutput {
			t.Fatalf("component %q uses a builder without staged output isolation: %q", name, kind)
		}
		declared := []string{component.Build.Output}
		for _, extra := range component.Build.Outputs {
			declared = append(declared, extra.Output)
		}
		for _, output := range declared {
			if strings.TrimSpace(output) == "" || !strings.Contains(output, "{variant}") {
				t.Errorf("component %q output %q is not variant-scoped", name, output)
			}
		}
		liveTargets, err := componentBuildTargets(name, scenarioRoot, item.Slug, component, spec, "", "live")
		if err != nil {
			t.Fatalf("componentBuildTargets(%s, live): %v", name, err)
		}
		candidateTargets, err := componentBuildTargets(name, scenarioRoot, item.Slug, component, spec, "", item.Variant)
		if err != nil {
			t.Fatalf("componentBuildTargets(%s, %s): %v", name, item.Variant, err)
		}
		if len(liveTargets) != len(candidateTargets) {
			t.Fatalf("component %q target count differs between live and candidate: %d != %d", name, len(liveTargets), len(candidateTargets))
		}
		for index := range liveTargets {
			if pathUnderRoot(liveTargets[index].Output, candidateTargets[index].Output) || pathUnderRoot(candidateTargets[index].Output, liveTargets[index].Output) {
				t.Errorf("component %q target overlaps across variants: live=%s candidate=%s", name, liveTargets[index].Output, candidateTargets[index].Output)
			}
		}
	}

	api := manifest.Components["api"]
	argv, err := ResolveComponentArgvForVariant(api.Run.Argv, scenarioRoot, item.Slug, item.Variant, manifest.Components)
	if err != nil {
		t.Fatalf("ResolveComponentArgvForVariant(api): %v", err)
	}
	want := filepath.Join(scenarioRoot, "api", "device-control-api-dc1-slice")
	if len(argv) != 1 || argv[0] != want {
		t.Fatalf("candidate API run argv = %v, want [%s]", argv, want)
	}

	// Declared outputs are build products, not authored identity inputs. Verify
	// both variants' concrete artifact paths are excluded from source identity.
	generated, err := scenarioGeneratedOutputs(item)
	if err != nil {
		t.Fatalf("scenarioGeneratedOutputs(): %v", err)
	}
	for _, relative := range []string{
		"api/device-control-api-live",
		"api/device-control-api-dc1-slice",
		"ui/dist-live/index.html",
		"ui/dist-dc1-slice/index.html",
	} {
		if !generated.contains(relative) {
			t.Errorf("generated-output set does not exclude %q from source identity", relative)
		}
	}
}
