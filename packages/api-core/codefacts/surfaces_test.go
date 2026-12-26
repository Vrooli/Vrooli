package codefacts

import (
	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	"testing"
)

func TestProjectSurfacesResolvesPathsAndUsesNearestContainedParseUnit(t *testing.T) {
	report := &factsv1.CodeFactsReport{
		Target: &factsv1.TargetContext{Scenario: "demo", RootPath: "/repo/scenarios/demo"},
		ParseUnits: []*factsv1.ParseUnit{
			{RootPath: ".", Language: "Go", ConfigPath: "go.mod"},
			{RootPath: "api", Language: "TypeScript", ConfigPath: "api/tsconfig.json"},
		},
		Surfaces: []*factsv1.Surface{
			{Id: "api", Kind: factsv1.SurfaceKind_SURFACE_KIND_API, Path: "api", Status: factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN, Evidence: []*factsv1.Evidence{{Confidence: 0.9}}},
			{Id: "api2", Kind: factsv1.SurfaceKind_SURFACE_KIND_API, Path: "api2", Status: factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN},
		},
	}
	got := ProjectSurfaces(report, "/ignored")
	if got.RootPath != "/repo/scenarios/demo" || got.Scenario != "demo" {
		t.Fatalf("target projection = %+v", got)
	}
	if len(got.Surfaces) != 2 {
		t.Fatalf("surfaces = %+v", got.Surfaces)
	}
	if s := got.Surfaces[0]; s.Path != "/repo/scenarios/demo/api" || s.Language != "typescript" || s.ParseUnitRoot != "/repo/scenarios/demo/api" || s.Confidence != 0.9 {
		t.Fatalf("nested surface = %+v", s)
	}
	if s := got.Surfaces[1]; s.Language != "go" || s.ParseUnitRoot != "/repo/scenarios/demo" || s.Confidence != 0.8 {
		t.Fatalf("sibling-prefix surface incorrectly matched nested unit: %+v", s)
	}
}
