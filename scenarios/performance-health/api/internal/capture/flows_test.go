package capture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// [REQ:PH-CAPTURE-005] FileFlowResolver reads <repo>/scenarios/<scn>/bas/flows/<slug>.json.
func TestFileFlowResolverReadsFlow(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "demo", "bas", "flows")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := []byte(`{"nodes":[{"id":"scroll","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":120}}}]}`)
	if err := os.WriteFile(filepath.Join(dir, "scroll-list.json"), want, 0o644); err != nil {
		t.Fatal(err)
	}
	r := &FileFlowResolver{RepoRoot: root}
	got, err := r.Resolve("demo", "scroll-list")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("got %s want %s", got, want)
	}
}

// [REQ:PH-CAPTURE-005] A missing flow file is a typed error (FAILED audit upstream).
func TestFileFlowResolverMissingFile(t *testing.T) {
	r := &FileFlowResolver{RepoRoot: t.TempDir()}
	if _, err := r.Resolve("demo", "nope"); err == nil {
		t.Fatal("expected error for a missing flow file")
	}
}

// A slug that could traverse the filesystem is rejected before any read.
func TestFileFlowResolverRejectsUnsafeSlug(t *testing.T) {
	r := &FileFlowResolver{RepoRoot: t.TempDir()}
	for _, bad := range []string{"../secret", "a/b", "Foo", ""} {
		if _, err := r.Resolve("demo", bad); err == nil {
			t.Fatalf("expected rejection of unsafe slug %q", bad)
		}
	}
}

// [REQ:PH-CAPTURE-006] A perf-capture flow must be assertion-free; an ASSERT
// node belongs in bas/cases/**, not a perf trace.
func TestValidatePerfFlowRejectsAsserts(t *testing.T) {
	withAssert := []byte(`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_ASSERT","assert":{}}}]}`)
	if err := ValidatePerfFlow(withAssert, "demo"); err == nil {
		t.Fatal("expected an assertion-bearing flow to be rejected")
	}
	clean := []byte(`{"nodes":[{"id":"s","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":100}}}]}`)
	if err := ValidatePerfFlow(clean, "demo"); err != nil {
		t.Fatalf("assertion-free flow should validate: %v", err)
	}
}

func TestValidatePerfFlowRejectsFromToEdges(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"a"},{"id":"b"}],"edges":[{"from":"a","to":"b"}]}`)
	err := ValidatePerfFlow(raw, "demo")
	if err == nil {
		t.Fatal("expected from/to edge shape to be rejected")
	}
	if !strings.Contains(err.Error(), "source/target") {
		t.Fatalf("expected source/target guidance, got %v", err)
	}
}

func TestValidatePerfFlowAcceptsSourceTargetEdges(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":10}}},{"id":"b","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":120}}}],"edges":[{"source":"a","target":"b"}]}`)
	if err := ValidatePerfFlow(raw, "demo"); err != nil {
		t.Fatalf("expected source/target edge shape to validate: %v", err)
	}
}

// The template's seeded perf example flow follows the convention (intent marker,
// assertion-free) so detemplated scenarios inherit a valid starting point.
func TestTemplatePerfExampleFlowIsConformant(t *testing.T) {
	// internal/capture → api → performance-health → scenarios → repo root.
	repoRoot := filepath.Join("..", "..", "..", "..", "..")
	path := filepath.Join(repoRoot, "templates", "scenarios", "react-vite", "bas", "flows", "perf-example-scroll.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("template perf example not found (%v)", err)
	}
	if err := ValidatePerfFlow(data, "demo"); err != nil {
		t.Fatalf("template perf example must be assertion-free: %v", err)
	}
	if !strings.Contains(string(data), `"intent": "performance"`) {
		t.Fatal("template perf example must carry metadata.labels.intent:performance")
	}
}

func TestValidatePerfFlowChecksTheTypedAction(t *testing.T) {
	for _, raw := range []string{
		`{"flow_definition":{"nodes":[{"id":"a","action":{"type":5,"assert":{}}}]}}`,
		`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_WAIT","assert":{}}}]}`,
		`{"nodes":[],"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`,
		`{"flow_definition":{"nodes":[]},"definition_v2":{"nodes":[]}}`,
	} {
		if ValidatePerfFlow([]byte(raw), "demo") == nil {
			t.Errorf("ambiguous or asserted flow accepted: %s", raw)
		}
	}
	if err := ValidatePerfFlow([]byte(`{"metadata":{"description":"The ACTION_TYPE_ASSERT enum is prohibited"},"nodes":[{"id":"s","action":{"type":"ACTION_TYPE_SCROLL","scroll":{}}}]}`), "demo"); err != nil {
		t.Fatal(err)
	}
}

func TestFileFlowResolverRejectsScenarioTraversalAndLinks(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "demo", "bas", "flows")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "valid.json")
	if err := os.WriteFile(source, []byte(`{"nodes":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, filepath.Join(dir, "linked.json")); err != nil {
		t.Fatal(err)
	}
	resolver := &FileFlowResolver{RepoRoot: root}
	if _, err := resolver.Resolve("../scenarios/demo", "valid"); err == nil {
		t.Error("scenario traversal accepted")
	}
	if _, err := resolver.Resolve("demo", "linked"); err == nil {
		t.Error("symlinked flow accepted")
	}
}
