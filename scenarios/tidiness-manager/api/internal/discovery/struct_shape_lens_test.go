package discovery

import "testing"

func TestIdenticalPackageStructShapesStayWithinPackageAndPreserveBoundaryReview(t *testing.T) {
	base := symbol{language: "go", pkg: "package:demo", typeExpression: "struct {\n\tName string `json:\"name\"`\n\tCount int `json:\"count\"`\n}", start: 4, end: 8}
	a := base
	a.name, a.path = "RequestA", "api/a.go"
	b := base
	b.name, b.path, b.start, b.end = "RequestB", "api/b.go", 12, 16
	c := base
	c.name, c.path, c.pkg = "RequestC", "api/c.go", "package:other"
	d := base
	d.name, d.path, d.typeExpression = "Status", "api/status.go", "string"

	got := identicalPackageStructShapes([]symbol{a, b, c, d})
	if len(got) != 1 {
		t.Fatalf("group count = %d, want 1: %+v", len(got), got)
	}
	if len(got[0].Locations) != 2 || got[0].RemovableLines != 5 || got[0].ReplacementLines != 1 {
		t.Fatalf("unexpected duplicate-shape accounting: %+v", got[0])
	}
	if got[0].Action == "" || got[0].Reason == "" {
		t.Fatalf("candidate must preserve contract review obligations: %+v", got[0])
	}
}
