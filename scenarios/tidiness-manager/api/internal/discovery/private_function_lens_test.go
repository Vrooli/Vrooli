package discovery

import "testing"

func TestUnreferencedPrivateTopLevelFunctionsRequireSourceReview(t *testing.T) {
	candidates := []symbol{
		{name: "deadHelper", language: "go", path: "api/helpers.go", start: 10, end: 18, bodyLines: 7, nameOccurrences: 1, signature: "func() error"},
		{name: "exported", language: "go", path: "api/helpers.go", start: 20, end: 28, bodyLines: 7, nameOccurrences: 1, signature: "func() error", exported: true},
		{name: "usedHelper", language: "go", path: "api/helpers.go", start: 30, end: 38, bodyLines: 7, nameOccurrences: 2, signature: "func() error"},
		{name: "method", language: "go", path: "api/helpers.go", receiver: "Store", start: 40, end: 48, bodyLines: 7, nameOccurrences: 1, signature: "func() error"},
		{name: "init", language: "go", path: "api/helpers.go", start: 50, end: 55, bodyLines: 4, nameOccurrences: 1, signature: "func()"},
		{name: "main", language: "go", path: "api/main.go", start: 1, end: 8, bodyLines: 6, nameOccurrences: 1, signature: "func()"},
		{name: "tiny", language: "go", path: "api/helpers.go", start: 60, end: 62, bodyLines: 2, nameOccurrences: 1, signature: "func()"},
		{name: "tsHelper", language: "typescript", path: "ui/helper.ts", start: 4, end: 12, bodyLines: 7, nameOccurrences: 1, signature: "() => void"},
	}
	got := unreferencedPrivateTopLevelFunctions(candidates)
	if len(got) != 1 {
		t.Fatalf("candidate count = %d, want 1: %+v", len(got), got)
	}
	if got[0].Locations[0].Path != "api/helpers.go" || got[0].Locations[0].StartLine != 10 || got[0].RemovableLines != 9 || got[0].ReplacementLines != 0 {
		t.Fatalf("unexpected candidate: %+v", got[0])
	}
	if got[0].Action == "" || got[0].Reason == "" {
		t.Fatalf("candidate must retain review limits and action: %+v", got[0])
	}
}
