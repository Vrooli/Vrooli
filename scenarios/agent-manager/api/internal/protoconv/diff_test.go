package protoconv

import (
	"testing"

	"github.com/google/uuid"
)

// =============================================================================
// DIFF CONVERSION TESTS
// =============================================================================

func TestDiffResultToProto_PatchSuffixMatch(t *testing.T) {
	// Regression test: workspace-sandbox returns scope-relative file paths
	// (e.g. "api/main.go") but the unified diff uses project-root-relative
	// paths (e.g. "scenarios/foo/api/main.go"). DiffResultToProto must match
	// them via suffix so that per-file patches are populated.
	runID := uuid.New()
	fileID := uuid.New()

	unified := `diff --git a/scenarios/my-app/api/main.go b/scenarios/my-app/api/main.go
--- a/scenarios/my-app/api/main.go
+++ b/scenarios/my-app/api/main.go
@@ -1,3 +1,3 @@
 package main
-// old
+// new
 func main() {}
`
	dr := &DiffResult{
		SandboxID:   uuid.New(),
		UnifiedDiff: unified,
		Files: []FileChange{
			{
				ID:         fileID,
				FilePath:   "api/main.go", // scope-relative
				ChangeType: "modified",
				LinesAdded: 1,
			},
		},
	}

	proto := DiffResultToProto(runID, dr)
	if proto == nil {
		t.Fatal("expected non-nil RunDiff")
	}
	if len(proto.Files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(proto.Files))
	}
	if proto.Files[0].Patch == "" {
		t.Error("expected non-empty patch for suffix-matched file, got empty string")
	}
}

func TestDiffResultToProto_ExactPathMatch(t *testing.T) {
	runID := uuid.New()
	unified := `diff --git a/api/main.go b/api/main.go
--- a/api/main.go
+++ b/api/main.go
@@ -1 +1 @@
-old
+new
`
	dr := &DiffResult{
		UnifiedDiff: unified,
		Files: []FileChange{
			{FilePath: "api/main.go", ChangeType: "modified"},
		},
	}

	proto := DiffResultToProto(runID, dr)
	if proto.Files[0].Patch == "" {
		t.Error("expected non-empty patch for exact-matched file")
	}
}

func TestDiffResultToProto_ProjectsVerifiedFileCount(t *testing.T) {
	proto := DiffResultToProto(uuid.New(), &DiffResult{FileCountVerified: true})
	if proto == nil || !proto.FileCountVerified {
		t.Fatal("expected verified file-count evidence to reach RunDiff")
	}
	proto = DiffResultToProto(uuid.New(), &DiffResult{})
	if proto == nil || proto.FileCountVerified {
		t.Fatal("missing verification must remain false for older or incomplete data")
	}
}

func TestDiffResultToProto_NilResult(t *testing.T) {
	if DiffResultToProto(uuid.New(), nil) != nil {
		t.Error("expected nil for nil DiffResult")
	}
}

func TestDiffResultToProto_EmptyDiff(t *testing.T) {
	dr := &DiffResult{
		UnifiedDiff: "",
		Files: []FileChange{
			{FilePath: "api/main.go", ChangeType: "modified"},
		},
	}
	proto := DiffResultToProto(uuid.New(), dr)
	if proto.Files[0].Patch != "" {
		t.Error("expected empty patch when unified diff is empty")
	}
}

func TestDiffResultIdentifiesBinaryFilesAndAmbiguousPreviews(t *testing.T) {
	const unified = "diff --git a/a/item b/a/item\nGIT binary patch\nliteral 10\n" +
		"diff --git a/b/item b/b/item\nBinary files a/b/item and b/b/item differ\n" +
		"diff --git a/c/item b/c/item\n@@ -1 +1 @@\n-normal\n+GIT binary patch\n"
	out := DiffResultToProto(uuid.New(), &DiffResult{UnifiedDiff: unified, Files: []FileChange{
		{FilePath: "a/item"}, {FilePath: "b/item"}, {FilePath: "c/item"}, {FilePath: "item"},
	}})
	if !out.Files[0].IsBinary || !out.Files[1].IsBinary || out.Files[2].IsBinary {
		t.Fatal("binary markers should be read from diff metadata only")
	}
	if out.Files[3].Patch != "" {
		t.Fatal("ambiguous path was associated with a different file")
	}
}

func TestLookupPatch(t *testing.T) {
	m := map[string]string{
		"scenarios/foo/api/main.go":     "patch-a",
		"scenarios/foo/api/handlers.go": "patch-b",
	}

	tests := []struct {
		name     string
		filePath string
		want     string
	}{
		{"suffix match", "api/main.go", "patch-a"},
		{"exact match", "scenarios/foo/api/main.go", "patch-a"},
		{"no match", "api/other.go", ""},
		{"root-level file suffix match", "main.go", "patch-a"}, // /main.go suffix matches
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lookupPatch(m, tt.filePath)
			if got != tt.want {
				t.Errorf("lookupPatch(%q) = %q, want %q", tt.filePath, got, tt.want)
			}
		})
	}
}
